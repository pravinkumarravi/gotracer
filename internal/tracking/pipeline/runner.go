package pipeline

import (
	"context"
	"errors"
	"hash/fnv"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"app/internal/geo"
	"app/internal/tracking/protocol"
)

// BatchWriter persists enriched positions idempotently and returns inserted row IDs.
type BatchWriter interface {
	WriteBatch(ctx context.Context, items []EnrichedPosition) (insertedIDs map[int]int64, deduplicated int64, err error)
}

// GeofenceEvaluator evaluates PostGIS geofences for persisted positions and returns enter/exit changes.
type GeofenceEvaluator interface {
	Evaluate(ctx context.Context, pos EnrichedPosition) ([]GeofenceStateChange, error)
}

// RunnerConfig controls sharded FIFO worker execution and enrichment rules.
type RunnerConfig struct {
	Workers         int
	QueueSize       int
	BatchSize       int
	BatchMaxWait    time.Duration
	FutureSkew      time.Duration
	MaxJumpSpeedKPH float64
	MotionSpeedKPH  float64
	MotionStopDelay time.Duration
	HoursMaxGap     time.Duration
	GeocodeMinMoveM float64
	Filter          FilterConfig
}

// Runner implements server.PositionSink with strict per-device FIFO sharding and batched writes.
type Runner struct {
	cfg       RunnerConfig
	states    StateStore
	writer    BatchWriter
	drivers   DriverResolver
	geofences GeofenceEvaluator
	events    TransitionSink
	live      LivePublisher
	geocoder  *GeocodeWorker
	metrics   *Metrics
	logger    *slog.Logger

	shards []chan protocol.RawPosition
	depth  atomic.Int64
	cap    int

	mu     sync.RWMutex
	closed bool
	wg     sync.WaitGroup
}

func NewRunner(
	cfg RunnerConfig,
	states StateStore,
	writer BatchWriter,
	drivers DriverResolver,
	geofences GeofenceEvaluator,
	events TransitionSink,
	live LivePublisher,
	geocoder *GeocodeWorker,
	metrics *Metrics,
	logger *slog.Logger,
) *Runner {
	if cfg.Workers < 1 {
		cfg.Workers = 4
	}
	if cfg.QueueSize < cfg.Workers {
		cfg.QueueSize = 1024
	}
	if cfg.BatchSize < 1 {
		cfg.BatchSize = 100
	}
	if cfg.BatchMaxWait <= 0 {
		cfg.BatchMaxWait = 500 * time.Millisecond
	}
	if cfg.FutureSkew <= 0 {
		cfg.FutureSkew = 24 * time.Hour
	}
	if metrics == nil {
		metrics = NewMetrics()
	}
	if logger == nil {
		logger = slog.Default()
	}
	if states == nil {
		states = NewRedisStateStore(nil, nil, 30*time.Minute)
	}

	perShard := max(16, cfg.QueueSize/cfg.Workers)
	shards := make([]chan protocol.RawPosition, cfg.Workers)
	for i := range shards {
		shards[i] = make(chan protocol.RawPosition, perShard)
	}

	return &Runner{
		cfg:       cfg,
		states:    states,
		writer:    writer,
		drivers:   drivers,
		geofences: geofences,
		events:    events,
		live:      live,
		geocoder:  geocoder,
		metrics:   metrics,
		logger:    logger,
		shards:    shards,
		cap:       perShard * cfg.Workers,
	}
}

func (r *Runner) Metrics() *Metrics { return r.metrics }
func (r *Runner) Depth() int        { return int(r.depth.Load()) }
func (r *Runner) Capacity() int     { return r.cap }

func (r *Runner) HealthCheck(_ context.Context) error {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.closed {
		return errors.New("pipeline runner closed")
	}
	return nil
}

func (r *Runner) Start(ctx context.Context) {
	for i := range r.shards {
		r.wg.Add(1)
		go r.workerLoop(ctx, i)
	}
}

func (r *Runner) Enqueue(ctx context.Context, pos protocol.RawPosition) error {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.closed {
		return protocol.ErrSessionClosed
	}

	idx := shardFor(pos.DeviceID, len(r.shards))
	select {
	case r.shards[idx] <- pos:
		r.depth.Add(1)
		r.metrics.IncReceived()
		return nil
	case <-ctx.Done():
		return ctx.Err()
	default:
		return protocol.ErrQueueFull
	}
}

func (r *Runner) Close(ctx context.Context) error {
	r.mu.Lock()
	if !r.closed {
		r.closed = true
		for _, ch := range r.shards {
			close(ch)
		}
	}
	r.mu.Unlock()

	done := make(chan struct{})
	go func() {
		r.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (r *Runner) workerLoop(ctx context.Context, shardIdx int) {
	defer r.wg.Done()
	ch := r.shards[shardIdx]
	batch := make([]ProcessedBatchItem, 0, r.cfg.BatchSize)
	ticker := time.NewTicker(r.cfg.BatchMaxWait)
	defer ticker.Stop()

	flush := func() {
		if len(batch) == 0 {
			return
		}
		r.flushBatch(ctx, batch)
		batch = batch[:0]
	}

	for {
		select {
		case raw, ok := <-ch:
			if !ok {
				flush()
				return
			}
			r.depth.Add(-1)
			item, keep := r.processOne(ctx, raw)
			if !keep {
				continue
			}
			batch = append(batch, item)
			if len(batch) >= r.cfg.BatchSize {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}

func (r *Runner) processOne(ctx context.Context, raw protocol.RawPosition) (ProcessedBatchItem, bool) {
	state, err := r.states.Load(ctx, raw.OrganizationID, raw.DeviceID)
	if err != nil {
		state = DeviceState{DeviceID: raw.DeviceID, OrganizationID: raw.OrganizationID, LastAttrs: make(map[string]any)}
	}

	now := time.Now().UTC()
	pos, err := Sanitize(raw, state, now, r.cfg.FutureSkew)
	if err != nil {
		r.metrics.IncFiltered()
		return ProcessedBatchItem{}, false
	}

	if reason := ShouldFilter(r.cfg.Filter, pos, state); reason != FilterNone {
		r.metrics.IncFiltered()
		return ProcessedBatchItem{}, false
	}
	if pos.OutOfOrder {
		r.metrics.IncOutOfOrder()
	}

	CarryForwardAttributes(&pos, state)
	ComputeDistance(&pos, &state, r.cfg.MaxJumpSpeedKPH)

	var transitions []TransitionEvent
	if ev := EvaluateMotion(&pos, &state, r.cfg.MotionSpeedKPH, r.cfg.MotionStopDelay); ev != nil {
		transitions = append(transitions, *ev)
	}
	if ev := EvaluateEngineHours(&pos, &state, r.cfg.HoursMaxGap); ev != nil {
		transitions = append(transitions, *ev)
	}
	if ev := ResolveDriver(ctx, r.drivers, &pos, &state); ev != nil {
		transitions = append(transitions, *ev)
	}

	// Update chronological state only for non-out-of-order fixes.
	if !pos.OutOfOrder {
		state.LastFixTime = pos.FixTime
		state.LastServerTime = pos.ServerTime
		state.LastLat = pos.Latitude
		state.LastLon = pos.Longitude
		state.LastValid = pos.Valid
		state.TotalDistanceM = pos.TotalDistanceM
		state.EngineHoursMS = pos.EngineHoursMS
		if state.LastAttrs == nil {
			state.LastAttrs = make(map[string]any)
		}
		for _, k := range carryForwardKeys {
			if v, ok := pos.Attributes[k]; ok {
				state.LastAttrs[k] = v
			}
		}
		if r.geocoder != nil && pos.Valid && r.shouldGeocode(pos, state) {
			state.LastGeocodeLat = pos.Latitude
			state.LastGeocodeLon = pos.Longitude
		}
		_ = r.states.Save(ctx, state)
	}

	return ProcessedBatchItem{Position: pos, Transitions: transitions}, true
}

func (r *Runner) shouldGeocode(pos EnrichedPosition, state DeviceState) bool {
	if state.LastGeocodeLat == 0 && state.LastGeocodeLon == 0 {
		return true
	}
	return geo.HaversineMeters(state.LastGeocodeLat, state.LastGeocodeLon, pos.Latitude, pos.Longitude) >= r.cfg.GeocodeMinMoveM
}

func (r *Runner) flushBatch(ctx context.Context, batch []ProcessedBatchItem) {
	r.metrics.IncBatchFlushes()
	positions := make([]EnrichedPosition, len(batch))
	for i := range batch {
		positions[i] = batch[i].Position
	}

	writeCtx := ctx
	if writeCtx.Err() != nil {
		var cancel context.CancelFunc
		writeCtx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
	}

	if r.writer != nil {
		insertedIDs, dedup, err := r.writer.WriteBatch(writeCtx, positions)
		if err != nil {
			r.metrics.IncBatchErrors()
			r.logger.Warn("pipeline batch write failed", "count", len(batch), "err", err)
			return
		}
		r.metrics.AddPersisted(int64(len(insertedIDs)))
		r.metrics.AddDeduplicated(dedup)
		for idx, id := range insertedIDs {
			batch[idx].Position.ID = id
		}
	} else {
		r.metrics.AddPersisted(int64(len(batch)))
	}

	for i := range batch {
		pos := batch[i].Position
		if r.writer != nil && pos.ID == 0 {
			continue // duplicate skipped by ON CONFLICT DO NOTHING
		}

		// Geofence evaluation (PostGIS)
		if r.geofences != nil && pos.Valid {
			r.metrics.IncGeofenceEvals()
			changes, err := r.geofences.Evaluate(writeCtx, pos)
			if err != nil {
				r.logger.Debug("geofence evaluation failed", "device_id", pos.DeviceID, "err", err)
			} else if len(changes) > 0 {
				r.metrics.AddGeofenceChanges(int64(len(changes)))
				for _, ch := range changes {
					evType := "geofenceExit"
					if ch.Inside {
						evType = "geofenceEnter"
					}
					gfID := ch.GeofenceID
					batch[i].Transitions = append(batch[i].Transitions, TransitionEvent{
						OrganizationID: ch.OrganizationID,
						DeviceID:       ch.DeviceID,
						PositionID:     pos.ID,
						GeofenceID:     &gfID,
						Type:           evType,
						EventTime:      ch.ChangedAt,
						Attributes:     map[string]any{"geofence_name": ch.GeofenceName},
					})
				}
			}
		}

		// Downstream transition fan-out (Step 07)
		if r.events != nil && len(batch[i].Transitions) > 0 {
			for _, ev := range batch[i].Transitions {
				ev.PositionID = pos.ID
				if err := r.events.Emit(writeCtx, ev); err == nil {
					r.metrics.AddTransitionsEmitted(1)
				}
			}
		}

		// Live Pub/Sub fan-out (Step 08)
		if r.live != nil && !pos.OutOfOrder {
			_ = r.live.PublishPosition(writeCtx, pos)
		}

		// Async reverse geocoding off the hot path
		if r.geocoder != nil && pos.Valid && pos.ID > 0 {
			r.geocoder.Enqueue(GeocodeJob{
				OrganizationID: pos.OrganizationID,
				DeviceID:       pos.DeviceID,
				PositionID:     pos.ID,
				FixTime:        pos.FixTime,
				Latitude:       pos.Latitude,
				Longitude:      pos.Longitude,
				UpdateLatest:   !pos.OutOfOrder,
			})
		}
	}
}

func shardFor(deviceID uuid.UUID, numShards int) int {
	h := fnv.New32a()
	_, _ = h.Write(deviceID[:])
	return int(h.Sum32() % uint32(numShards))
}
