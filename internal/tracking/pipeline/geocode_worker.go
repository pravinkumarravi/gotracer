package pipeline

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"golang.org/x/time/rate"

	"app/internal/geo"
)

// AddressPatcher writes a resolved reverse-geocoded address back to a partitioned position row.
type AddressPatcher interface {
	PatchPositionAddress(ctx context.Context, orgID, deviceID uuid.UUID, positionID int64, fixTime time.Time, address string, updateLatest bool) error
}

// GeocodeJob requests an off-hot-path reverse geocode lookup.
type GeocodeJob struct {
	OrganizationID uuid.UUID
	DeviceID       uuid.UUID
	PositionID     int64
	FixTime        time.Time
	Latitude       float64
	Longitude      float64
	UpdateLatest   bool
}

// GeocodeWorker resolves street addresses asynchronously with geohash caching,
// global rate limiting, and a simple circuit breaker.
type GeocodeWorker struct {
	enabled   bool
	geocoder  geo.ReverseGeocoder
	patcher   AddressPatcher
	rdb       redis.UniversalClient
	cacheTTL  time.Duration
	precision int
	minMoveM  float64
	limiter   *rate.Limiter
	metrics   *Metrics
	logger    *slog.Logger

	ch     chan GeocodeJob
	wg     sync.WaitGroup
	mu     sync.RWMutex
	closed bool

	consecutiveFailures atomic.Int32
	openUntilUnix       atomic.Int64
}

func NewGeocodeWorker(enabled bool, geocoder geo.ReverseGeocoder, patcher AddressPatcher, rdb redis.UniversalClient, cacheTTL time.Duration, rps float64, queueSize, precision int, minMoveM float64, metrics *Metrics, logger *slog.Logger) *GeocodeWorker {
	if rps <= 0 {
		rps = 1
	}
	if queueSize < 16 {
		queueSize = 1024
	}
	if cacheTTL <= 0 {
		cacheTTL = 720 * time.Hour
	}
	if precision < 4 || precision > 9 {
		precision = 7
	}
	if logger == nil {
		logger = slog.Default()
	}
	if metrics == nil {
		metrics = NewMetrics()
	}
	return &GeocodeWorker{
		enabled:   enabled && geocoder != nil && patcher != nil,
		geocoder:  geocoder,
		patcher:   patcher,
		rdb:       rdb,
		cacheTTL:  cacheTTL,
		precision: precision,
		minMoveM:  minMoveM,
		limiter:   rate.NewLimiter(rate.Limit(rps), max(1, int(rps))),
		metrics:   metrics,
		logger:    logger,
		ch:        make(chan GeocodeJob, queueSize),
	}
}

func (w *GeocodeWorker) Start(ctx context.Context) {
	if !w.enabled {
		return
	}
	w.wg.Add(1)
	go w.loop(ctx)
}

func (w *GeocodeWorker) Enqueue(job GeocodeJob) bool {
	if !w.enabled {
		return false
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.closed {
		return false
	}
	select {
	case w.ch <- job:
		w.metrics.IncGeocodeEnqueued()
		return true
	default:
		w.metrics.IncGeocodeDropped()
		return false
	}
}

func (w *GeocodeWorker) Close() {
	w.mu.Lock()
	if !w.closed {
		w.closed = true
		close(w.ch)
	}
	w.mu.Unlock()
	w.wg.Wait()
}

func (w *GeocodeWorker) loop(ctx context.Context) {
	defer w.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case job, ok := <-w.ch:
			if !ok {
				return
			}
			w.process(ctx, job)
		}
	}
}

func (w *GeocodeWorker) process(ctx context.Context, job GeocodeJob) {
	gh := geo.EncodeGeohash(job.Latitude, job.Longitude, w.precision)
	cacheKey := "geocode:gh:" + gh

	if w.rdb != nil {
		if cached, err := w.rdb.Get(ctx, cacheKey).Result(); err == nil && cached != "" {
			w.metrics.IncGeocodeHits()
			_ = w.patcher.PatchPositionAddress(ctx, job.OrganizationID, job.DeviceID, job.PositionID, job.FixTime, cached, job.UpdateLatest)
			return
		}
	}

	if time.Now().Unix() < w.openUntilUnix.Load() {
		w.metrics.IncGeocodeDropped()
		return
	}
	if err := w.limiter.Wait(ctx); err != nil {
		return
	}

	w.metrics.IncGeocodeMisses()
	addr, err := w.geocoder.Reverse(ctx, job.Latitude, job.Longitude)
	if err != nil {
		fails := w.consecutiveFailures.Add(1)
		if fails >= 5 {
			w.openUntilUnix.Store(time.Now().Add(60 * time.Second).Unix())
			w.consecutiveFailures.Store(0)
			w.logger.Warn("reverse geocoder circuit breaker opened for 60s", "err", err)
		}
		return
	}
	w.consecutiveFailures.Store(0)

	if w.rdb != nil {
		_ = w.rdb.Set(ctx, cacheKey, addr, w.cacheTTL).Err()
	}
	_ = w.patcher.PatchPositionAddress(ctx, job.OrganizationID, job.DeviceID, job.PositionID, job.FixTime, addr, job.UpdateLatest)
}
