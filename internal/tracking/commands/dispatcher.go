package commands

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"app/internal/tracking/protocol"
)

const DispatchChannel = "traccar:commands:dispatch"

// Command represents an outbound command record moving through pending -> queued -> sent -> acked/failed/expired.
type Command struct {
	ID             uuid.UUID      `json:"id"`
	OrganizationID uuid.UUID      `json:"organization_id"`
	DeviceID       uuid.UUID      `json:"device_id"`
	Type           string         `json:"type"`
	TextChannel    bool           `json:"text_channel"`
	Payload        map[string]any `json:"payload"`
	Protocol       string         `json:"protocol"`
	ExpiresAt      *time.Time     `json:"expires_at,omitempty"`
}

// Store persists command state transitions and expiry sweeps.
type Store interface {
	MarkSent(ctx context.Context, orgID, id uuid.UUID) error
	MarkFailed(ctx context.Context, orgID, id uuid.UUID, reason string) error
	ExpireStale(ctx context.Context, now time.Time) ([]Command, error)
	RecordCommandResultEvent(ctx context.Context, cmd Command, status, message string) error
}

// Sender writes encoded command bytes to an active device session.
type Sender interface {
	SendToDevice(deviceID uuid.UUID, data []byte) error
}

// Dispatcher encodes outbound commands via protocol.Registry and delivers them via Sender
// (or receives cross-node dispatch requests via Redis Pub/Sub).
type Dispatcher struct {
	registry *protocol.Registry
	store    Store
	sender   Sender
	rdb      redis.UniversalClient
	logger   *slog.Logger
}

func NewDispatcher(registry *protocol.Registry, store Store, sender Sender, rdb redis.UniversalClient, logger *slog.Logger) *Dispatcher {
	if logger == nil {
		logger = slog.Default()
	}
	return &Dispatcher{
		registry: registry,
		store:    store,
		sender:   sender,
		rdb:      rdb,
		logger:   logger,
	}
}

// PublishRelay publishes a command request over Redis so APP_ROLE=web reaches APP_ROLE=ingest.
func (d *Dispatcher) PublishRelay(ctx context.Context, cmd Command) error {
	if d.rdb == nil {
		return d.Dispatch(ctx, cmd)
	}
	b, err := json.Marshal(cmd)
	if err != nil {
		return err
	}
	return d.rdb.Publish(ctx, DispatchChannel, b).Err()
}

// Dispatch encodes cmd and writes it to the device's active session.
func (d *Dispatcher) Dispatch(ctx context.Context, cmd Command) error {
	proto, ok := d.registry.Get(cmd.Protocol)
	if !ok {
		err := protocol.ErrUnsupportedCommand
		if d.store != nil {
			_ = d.store.MarkFailed(ctx, cmd.OrganizationID, cmd.ID, "protocol not registered")
			_ = d.store.RecordCommandResultEvent(ctx, cmd, "failed", "protocol not registered")
		}
		return err
	}
	frame, err := proto.EncodeCommand(protocol.OutboundCommand{
		Type:        cmd.Type,
		TextChannel: cmd.TextChannel,
		Payload:     cmd.Payload,
	})
	if err != nil {
		if d.store != nil {
			_ = d.store.MarkFailed(ctx, cmd.OrganizationID, cmd.ID, err.Error())
			_ = d.store.RecordCommandResultEvent(ctx, cmd, "failed", err.Error())
		}
		return err
	}
	if err := d.sender.SendToDevice(cmd.DeviceID, frame); err != nil {
		if d.store != nil {
			_ = d.store.MarkFailed(ctx, cmd.OrganizationID, cmd.ID, err.Error())
			_ = d.store.RecordCommandResultEvent(ctx, cmd, "failed", err.Error())
		}
		return err
	}
	if d.store != nil {
		_ = d.store.MarkSent(ctx, cmd.OrganizationID, cmd.ID)
		_ = d.store.RecordCommandResultEvent(ctx, cmd, "sent", "command written to device session")
	}
	return nil
}

// SweepExpired marks stale pending/queued/sent commands past expires_at as expired.
func (d *Dispatcher) SweepExpired(ctx context.Context, now time.Time) (int, error) {
	if d.store == nil {
		return 0, nil
	}
	expired, err := d.store.ExpireStale(ctx, now.UTC())
	if err != nil {
		return 0, err
	}
	for _, cmd := range expired {
		_ = d.store.RecordCommandResultEvent(ctx, cmd, "expired", "command timed out before ACK")
	}
	return len(expired), nil
}

// RunRelay subscribes to traccar:commands:dispatch and forwards commands to Dispatch.
func (d *Dispatcher) RunRelay(ctx context.Context) {
	if d.rdb == nil {
		return
	}
	sub := d.rdb.Subscribe(ctx, DispatchChannel)
	defer func() { _ = sub.Close() }()
	ch := sub.Channel()
	for {
		select {
		case <-ctx.Done():
			return
		case msg, ok := <-ch:
			if !ok {
				return
			}
			var cmd Command
			if json.Unmarshal([]byte(msg.Payload), &cmd) == nil {
				_ = d.Dispatch(ctx, cmd)
			}
		}
	}
}
