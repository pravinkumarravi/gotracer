package server

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"app/internal/tracking/protocol"
)

// PositionSink receives decoded RawPosition fixes from TCP/UDP/HTTP listeners.
type PositionSink interface {
	Enqueue(ctx context.Context, pos protocol.RawPosition) error
	Depth() int
	Capacity() int
	Close(ctx context.Context) error
}

// BufferedSink decouples listener goroutines from downstream processing with
// explicit backpressure policies ("block_with_timeout" or "drop_newest").
type BufferedSink struct {
	policy         string
	enqueueTimeout time.Duration
	handler        func(context.Context, protocol.RawPosition) error
	metrics        *Metrics
	logger         *slog.Logger

	mu      sync.RWMutex
	closed  bool
	ch      chan protocol.RawPosition
	done    chan struct{}
	dropped atomic.Int64
}

func NewBufferedSink(capacity int, policy string, enqueueTimeout time.Duration, handler func(context.Context, protocol.RawPosition) error, metrics *Metrics, logger *slog.Logger) *BufferedSink {
	if capacity < 1 {
		capacity = 1024
	}
	if policy != "drop_newest" {
		policy = "block_with_timeout"
	}
	if enqueueTimeout <= 0 {
		enqueueTimeout = 2 * time.Second
	}
	if logger == nil {
		logger = slog.Default()
	}
	s := &BufferedSink{
		policy:         policy,
		enqueueTimeout: enqueueTimeout,
		handler:        handler,
		metrics:        metrics,
		logger:         logger,
		ch:             make(chan protocol.RawPosition, capacity),
		done:           make(chan struct{}),
	}
	go s.run()
	return s
}

func (s *BufferedSink) Enqueue(ctx context.Context, pos protocol.RawPosition) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return protocol.ErrQueueFull
	}

	if s.policy == "drop_newest" {
		select {
		case s.ch <- pos:
			if s.metrics != nil {
				s.metrics.IncPositionsEnqueued(pos.Protocol)
			}
			return nil
		default:
			s.dropped.Add(1)
			if s.metrics != nil {
				s.metrics.IncPositionsDropped(pos.Protocol)
			}
			return protocol.ErrQueueFull
		}
	}

	timer := time.NewTimer(s.enqueueTimeout)
	defer timer.Stop()

	select {
	case s.ch <- pos:
		if s.metrics != nil {
			s.metrics.IncPositionsEnqueued(pos.Protocol)
		}
		return nil
	case <-ctx.Done():
		s.dropped.Add(1)
		if s.metrics != nil {
			s.metrics.IncPositionsDropped(pos.Protocol)
		}
		return protocol.ErrQueueFull
	case <-timer.C:
		s.dropped.Add(1)
		if s.metrics != nil {
			s.metrics.IncPositionsDropped(pos.Protocol)
		}
		return protocol.ErrQueueFull
	}
}

func (s *BufferedSink) run() {
	defer close(s.done)
	for pos := range s.ch {
		if s.handler != nil {
			if err := s.handler(context.Background(), pos); err != nil {
				s.logger.Warn("position sink handler error", "protocol", pos.Protocol, "device_id", pos.DeviceID, "err", err)
			}
		}
	}
}

func (s *BufferedSink) Depth() int    { return len(s.ch) }
func (s *BufferedSink) Capacity() int { return cap(s.ch) }
func (s *BufferedSink) Dropped() int64 {
	return s.dropped.Load()
}

func (s *BufferedSink) Close(ctx context.Context) error {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.ch)
	}
	s.mu.Unlock()

	select {
	case <-s.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// LogSink logs decoded positions at DEBUG level (default Step 04 consumer until Step 06).
func LogSink(logger *slog.Logger) func(context.Context, protocol.RawPosition) error {
	if logger == nil {
		logger = slog.Default()
	}
	return func(_ context.Context, pos protocol.RawPosition) error {
		logger.Debug("ingested position",
			"protocol", pos.Protocol,
			"device_id", pos.DeviceID,
			"lat", pos.Latitude,
			"lon", pos.Longitude,
			"speed_kph", pos.SpeedKPH,
			"fix_time", pos.FixTime.UTC().Format(time.RFC3339),
		)
		return nil
	}
}
