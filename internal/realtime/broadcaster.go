package realtime

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// PositionUpdate is the minimal live coordinate payload pushed to authorized browsers.
type PositionUpdate struct {
	DeviceID       uuid.UUID      `json:"device_id"`
	OrganizationID uuid.UUID      `json:"organization_id"`
	GroupID        *uuid.UUID     `json:"group_id,omitempty"`
	Protocol       string         `json:"protocol"`
	FixTime        time.Time      `json:"fix_time"`
	ServerTime     time.Time      `json:"server_time"`
	Valid          bool           `json:"valid"`
	Latitude       float64        `json:"latitude"`
	Longitude      float64        `json:"longitude"`
	AltitudeM      float64        `json:"altitude_m"`
	SpeedKPH       float64        `json:"speed_kph"`
	Course         float64        `json:"course"`
	Address        string         `json:"address,omitempty"`
	Attributes     map[string]any `json:"attributes,omitempty"`
}

// AlertUpdate is the live alert notification payload broadcast to authorized users.
type AlertUpdate struct {
	EventID        int64          `json:"event_id"`
	OrganizationID uuid.UUID      `json:"organization_id"`
	GroupID        *uuid.UUID     `json:"group_id,omitempty"`
	DeviceID       uuid.UUID      `json:"device_id"`
	DeviceName     string         `json:"device_name,omitempty"`
	Type           string         `json:"type"`
	EventTime      time.Time      `json:"event_time"`
	Attributes     map[string]any `json:"attributes,omitempty"`
}

// Publisher abstracts Reverb / WebSocket delivery so Broadcaster stays framework-agnostic.
type Publisher interface {
	PublishPrivate(ctx context.Context, channel, event string, payload any) error
}

// GroupResolver returns the org/group ancestry for a device so updates reach scoped group channels.
type GroupResolver interface {
	DeviceGroupChain(ctx context.Context, orgID, deviceID uuid.UUID) ([]uuid.UUID, error)
}

// Broadcaster subscribes to traccar:positions:live and traccar:events:live,
// coalesces high-frequency position updates over flushInterval (default 250ms),
// and fans out strictly to org- and group-scoped private channels.
type Broadcaster struct {
	rdb           redis.UniversalClient
	posChannel    string
	eventsChannel string
	flushInterval time.Duration
	pub           Publisher
	groups        GroupResolver
	logger        *slog.Logger

	mu      sync.Mutex
	pending map[uuid.UUID]PositionUpdate // keyed by device_id to coalesce bursts
}

func NewBroadcaster(rdb redis.UniversalClient, posChannel, eventsChannel string, flushInterval time.Duration, pub Publisher, groups GroupResolver, logger *slog.Logger) *Broadcaster {
	if posChannel == "" {
		posChannel = "traccar:positions:live"
	}
	if eventsChannel == "" {
		eventsChannel = "traccar:events:live"
	}
	if flushInterval <= 0 {
		flushInterval = 250 * time.Millisecond
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Broadcaster{
		rdb:           rdb,
		posChannel:    posChannel,
		eventsChannel: eventsChannel,
		flushInterval: flushInterval,
		pub:           pub,
		groups:        groups,
		logger:        logger,
		pending:       make(map[uuid.UUID]PositionUpdate),
	}
}

// IngestPosition queues a position update for the next coalesced flush window.
// Only the newest FixTime per device inside the window is retained.
func (b *Broadcaster) IngestPosition(u PositionUpdate) {
	b.mu.Lock()
	if prev, exists := b.pending[u.DeviceID]; !exists || !u.FixTime.Before(prev.FixTime) {
		b.pending[u.DeviceID] = u
	}
	b.mu.Unlock()
}

// Flush immediately publishes all coalesced position updates grouped by organization and group.
func (b *Broadcaster) Flush(ctx context.Context) int {
	b.mu.Lock()
	if len(b.pending) == 0 {
		b.mu.Unlock()
		return 0
	}
	batch := b.pending
	b.pending = make(map[uuid.UUID]PositionUpdate)
	b.mu.Unlock()

	if b.pub == nil {
		return len(batch)
	}

	byOrg := make(map[uuid.UUID][]PositionUpdate)
	byGroup := make(map[uuid.UUID][]PositionUpdate)

	for _, u := range batch {
		byOrg[u.OrganizationID] = append(byOrg[u.OrganizationID], u)
		if b.groups != nil {
			if gids, err := b.groups.DeviceGroupChain(ctx, u.OrganizationID, u.DeviceID); err == nil {
				for _, gid := range gids {
					byGroup[gid] = append(byGroup[gid], u)
				}
			}
		} else if u.GroupID != nil {
			byGroup[*u.GroupID] = append(byGroup[*u.GroupID], u)
		}
	}

	for orgID, items := range byOrg {
		if err := b.pub.PublishPrivate(ctx, "org."+orgID.String()+".positions", "positions.batch", map[string]any{"positions": items}); err != nil {
			b.logger.Debug("broadcast org positions failed", "org_id", orgID, "err", err)
		}
	}
	for gid, items := range byGroup {
		if err := b.pub.PublishPrivate(ctx, "group."+gid.String()+".positions", "positions.batch", map[string]any{"positions": items}); err != nil {
			b.logger.Debug("broadcast group positions failed", "group_id", gid, "err", err)
		}
	}
	return len(batch)
}

// BroadcastAlert publishes a live alert event to the owning org/group channel immediately.
func (b *Broadcaster) BroadcastAlert(ctx context.Context, a AlertUpdate) error {
	if b.pub == nil {
		return nil
	}
	return b.pub.PublishPrivate(ctx, "org."+a.OrganizationID.String()+".positions", "alert.created", a)
}

// Run subscribes to Redis Pub/Sub channels and flushes coalesced position batches until ctx is cancelled.
func (b *Broadcaster) Run(ctx context.Context) {
	if b.rdb == nil {
		return
	}
	sub := b.rdb.Subscribe(ctx, b.posChannel, b.eventsChannel)
	defer func() { _ = sub.Close() }()

	ch := sub.Channel()
	ticker := time.NewTicker(b.flushInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			b.Flush(context.Background())
			return
		case <-ticker.C:
			b.Flush(ctx)
		case msg, ok := <-ch:
			if !ok {
				return
			}
			switch msg.Channel {
			case b.posChannel:
				var u PositionUpdate
				if json.Unmarshal([]byte(msg.Payload), &u) == nil {
					b.IngestPosition(u)
				}
			case b.eventsChannel:
				var a AlertUpdate
				if json.Unmarshal([]byte(msg.Payload), &a) == nil {
					_ = b.BroadcastAlert(ctx, a)
				}
			}
		}
	}
}
