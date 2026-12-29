package session

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

const (
	maxUnknownQueue    = 1024
	maxSampleHexBytes  = 64
	unknownFlushPeriod = 5 * time.Second
	unknownBatchSize   = 100
)

// UnknownSighting is an aggregated sighting batch written to unknown_devices.
type UnknownSighting struct {
	UniqueID      string
	Protocol      string
	LastIP        string
	PacketCount   int64
	SamplePayload string // Scrubbed JSON {"hex":"...","len":N}
}

// UnknownDeviceStore persists unknown device sightings and enforces row caps.
type UnknownDeviceStore interface {
	UpsertBatch(ctx context.Context, batch []UnknownSighting) error
	Prune(ctx context.Context, maxRows int) error
}

type unknownEvent struct {
	uniqueID string
	protocol string
	remoteIP string
	sample   string
}

// UnknownDeviceRecorder buffers unrecognized IMEI sightings without blocking reader loops.
type UnknownDeviceRecorder struct {
	enabled bool
	maxRows int
	store   UnknownDeviceStore
	logger  *slog.Logger

	mu     sync.RWMutex
	closed bool
	ch     chan unknownEvent
	done   chan struct{}

	dropped atomic.Int64
}

func NewUnknownDeviceRecorder(enabled bool, maxRows int, store UnknownDeviceStore, logger *slog.Logger) *UnknownDeviceRecorder {
	if logger == nil {
		logger = slog.Default()
	}
	if maxRows < 100 {
		maxRows = 5000
	}
	rec := &UnknownDeviceRecorder{
		enabled: enabled,
		maxRows: maxRows,
		store:   store,
		logger:  logger,
		ch:      make(chan unknownEvent, maxUnknownQueue),
		done:    make(chan struct{}),
	}
	if enabled && store != nil {
		go rec.run()
	} else {
		close(rec.done)
	}
	return rec
}

func (r *UnknownDeviceRecorder) Dropped() int64 {
	return r.dropped.Load()
}

func (r *UnknownDeviceRecorder) Record(uniqueID, proto, remoteIP string, rawSample []byte) {
	if !r.enabled || r.store == nil {
		return
	}
	if len(uniqueID) > 64 {
		uniqueID = uniqueID[:64]
	}
	preview := rawSample
	if len(preview) > maxSampleHexBytes {
		preview = preview[:maxSampleHexBytes]
	}
	payload, _ := json.Marshal(map[string]any{
		"hex": hex.EncodeToString(preview),
		"len": len(rawSample),
	})

	evt := unknownEvent{
		uniqueID: uniqueID,
		protocol: proto,
		remoteIP: remoteIP,
		sample:   string(payload),
	}

	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.closed {
		return
	}
	select {
	case r.ch <- evt:
	default:
		r.dropped.Add(1)
	}
}

func (r *UnknownDeviceRecorder) run() {
	defer close(r.done)
	flushTicker := time.NewTicker(unknownFlushPeriod)
	pruneTicker := time.NewTicker(10 * time.Minute)
	defer flushTicker.Stop()
	defer pruneTicker.Stop()

	agg := make(map[string]*UnknownSighting)
	flush := func() {
		if len(agg) == 0 {
			return
		}
		batch := make([]UnknownSighting, 0, len(agg))
		for _, s := range agg {
			batch = append(batch, *s)
		}
		clear(agg)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := r.store.UpsertBatch(ctx, batch); err != nil {
			r.logger.Warn("unknown device batch upsert failed", "err", err, "count", len(batch))
		}
	}

	for {
		select {
		case evt, ok := <-r.ch:
			if !ok {
				flush()
				return
			}
			if cur, exists := agg[evt.uniqueID]; exists {
				cur.PacketCount++
				cur.Protocol = evt.protocol
				cur.LastIP = evt.remoteIP
				cur.SamplePayload = evt.sample
			} else {
				agg[evt.uniqueID] = &UnknownSighting{
					UniqueID:      evt.uniqueID,
					Protocol:      evt.protocol,
					LastIP:        evt.remoteIP,
					PacketCount:   1,
					SamplePayload: evt.sample,
				}
			}
			if len(agg) >= unknownBatchSize {
				flush()
			}
		case <-flushTicker.C:
			flush()
		case <-pruneTicker.C:
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			if err := r.store.Prune(ctx, r.maxRows); err != nil {
				r.logger.Warn("unknown device prune failed", "err", err)
			}
			cancel()
		}
	}
}

func (r *UnknownDeviceRecorder) Close(ctx context.Context) error {
	r.mu.Lock()
	if !r.closed {
		r.closed = true
		close(r.ch)
	}
	r.mu.Unlock()

	select {
	case <-r.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
