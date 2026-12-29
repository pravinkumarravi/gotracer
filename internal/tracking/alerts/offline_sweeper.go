package alerts

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"app/internal/tracking/pipeline"
)

// OfflineDevice describes a device that crossed the offline threshold.
type OfflineDevice struct {
	OrganizationID uuid.UUID
	DeviceID       uuid.UUID
	LastUpdate     time.Time
}

// OfflineStore finds and marks newly offline devices atomically (once per offline episode).
type OfflineStore interface {
	MarkOfflineDevices(ctx context.Context, cutoff time.Time) ([]OfflineDevice, error)
}

// OfflineSweeper periodically emits deviceOffline events when devices exceed AlertsOfflineTimeout.
type OfflineSweeper struct {
	store    OfflineStore
	engine   *Engine
	interval time.Duration
	timeout  time.Duration
	logger   *slog.Logger
}

func NewOfflineSweeper(store OfflineStore, engine *Engine, interval, timeout time.Duration, logger *slog.Logger) *OfflineSweeper {
	if interval <= 0 {
		interval = time.Minute
	}
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &OfflineSweeper{
		store:    store,
		engine:   engine,
		interval: interval,
		timeout:  timeout,
		logger:   logger,
	}
}

func (s *OfflineSweeper) RunOnce(ctx context.Context, now time.Time) (int, error) {
	cutoff := now.UTC().Add(-s.timeout)
	devices, err := s.store.MarkOfflineDevices(ctx, cutoff)
	if err != nil {
		return 0, err
	}
	for _, dev := range devices {
		_ = s.engine.HandleEvent(ctx, pipeline.TransitionEvent{
			OrganizationID: dev.OrganizationID,
			DeviceID:       dev.DeviceID,
			Type:           "deviceOffline",
			EventTime:      now.UTC(),
			Attributes:     map[string]any{"last_update": dev.LastUpdate.UTC().Format(time.RFC3339)},
		})
	}
	return len(devices), nil
}

func (s *OfflineSweeper) Run(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if n, err := s.RunOnce(ctx, now); err != nil {
				s.logger.Warn("offline sweep failed", "err", err)
			} else if n > 0 {
				s.logger.Info("offline sweep marked devices offline", "count", n)
			}
		}
	}
}
