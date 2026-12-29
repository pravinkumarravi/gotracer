package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"app/internal/geo"
	"app/internal/tracking/protocol"
)

const (
	DeviceCachePrefix    = "device:uid:"
	DeviceInvalidChannel = "traccar:device:invalidate"
	missingSentinel      = "__MISSING__"
	defaultMaxL1Entries  = 50_000
)

// DeviceStore resolves a tracker unique_id against persistent storage (Postgres).
type DeviceStore interface {
	FindByUniqueID(ctx context.Context, uniqueID string) (protocol.DeviceIdentity, bool, error)
}

// DeviceResolver resolves and validates device identities for ingestion sessions.
type DeviceResolver interface {
	Resolve(ctx context.Context, uniqueID string) (protocol.DeviceIdentity, error)
}

type l1Entry struct {
	missing   bool
	identity  protocol.DeviceIdentity
	expiresAt time.Time
}

// CachedDeviceResolver implements L1 in-memory -> L2 Redis (fail-soft) -> L3 DB
// lookup with negative caching and Pub/Sub invalidation.
type CachedDeviceResolver struct {
	store      DeviceStore
	rdb        redis.UniversalClient
	logger     *slog.Logger
	posTTL     time.Duration
	negTTL     time.Duration
	maxEntries int
	now        func() time.Time

	mu sync.RWMutex
	l1 map[string]l1Entry
}

func NewCachedDeviceResolver(store DeviceStore, rdb redis.UniversalClient, logger *slog.Logger, posTTL, negTTL time.Duration) *CachedDeviceResolver {
	if logger == nil {
		logger = slog.Default()
	}
	if posTTL <= 0 {
		posTTL = 5 * time.Minute
	}
	if negTTL <= 0 {
		negTTL = 60 * time.Second
	}
	return &CachedDeviceResolver{
		store:      store,
		rdb:        rdb,
		logger:     logger,
		posTTL:     posTTL,
		negTTL:     negTTL,
		maxEntries: defaultMaxL1Entries,
		now:        func() time.Time { return time.Now().UTC() },
		l1:         make(map[string]l1Entry),
	}
}

func (r *CachedDeviceResolver) Resolve(ctx context.Context, rawUniqueID string) (protocol.DeviceIdentity, error) {
	uid, err := geo.ValidateUniqueID(rawUniqueID)
	if err != nil {
		return protocol.DeviceIdentity{}, protocol.ErrUnknownDevice
	}
	now := r.now()

	// L1 in-memory cache.
	if entry, ok := r.getL1(uid, now); ok {
		if entry.missing {
			return protocol.DeviceIdentity{}, protocol.ErrUnknownDevice
		}
		return validateIdentity(entry.identity, now)
	}

	// L2 Redis cache (fail-soft on Redis outage).
	if r.rdb != nil {
		val, redisErr := r.rdb.Get(ctx, DeviceCachePrefix+uid).Result()
		if redisErr == nil {
			if val == missingSentinel {
				r.setL1(uid, l1Entry{missing: true, expiresAt: now.Add(r.negTTL)})
				return protocol.DeviceIdentity{}, protocol.ErrUnknownDevice
			}
			var id protocol.DeviceIdentity
			if jsonErr := json.Unmarshal([]byte(val), &id); jsonErr == nil {
				r.setL1(uid, l1Entry{identity: id, expiresAt: now.Add(r.posTTL)})
				return validateIdentity(id, now)
			}
		} else if !errors.Is(redisErr, redis.Nil) {
			r.logger.Warn("redis device cache lookup failed; falling back to db", "err", redisErr)
		}
	}

	// L3 persistent store (Postgres).
	id, found, err := r.store.FindByUniqueID(ctx, uid)
	if err != nil {
		return protocol.DeviceIdentity{}, fmt.Errorf("resolve device %q: %w", uid, err)
	}
	if !found {
		r.setL1(uid, l1Entry{missing: true, expiresAt: now.Add(r.negTTL)})
		if r.rdb != nil {
			_ = r.rdb.Set(ctx, DeviceCachePrefix+uid, missingSentinel, r.negTTL).Err()
		}
		return protocol.DeviceIdentity{}, protocol.ErrUnknownDevice
	}

	r.setL1(uid, l1Entry{identity: id, expiresAt: now.Add(r.posTTL)})
	if r.rdb != nil {
		if b, marshalErr := json.Marshal(id); marshalErr == nil {
			_ = r.rdb.Set(ctx, DeviceCachePrefix+uid, b, r.posTTL).Err()
		}
	}
	return validateIdentity(id, now)
}

func validateIdentity(id protocol.DeviceIdentity, now time.Time) (protocol.DeviceIdentity, error) {
	if id.Disabled {
		return protocol.DeviceIdentity{}, protocol.ErrDeviceDisabled
	}
	if id.IsExpired(now) {
		return protocol.DeviceIdentity{}, protocol.ErrDeviceExpired
	}
	return id, nil
}

// Invalidate drops uid from both L1 and L2 Redis caches.
func (r *CachedDeviceResolver) Invalidate(ctx context.Context, uniqueID string) {
	uid := strings.TrimSpace(uniqueID)
	if uid == "" {
		return
	}
	r.mu.Lock()
	delete(r.l1, uid)
	r.mu.Unlock()
	if r.rdb != nil {
		_ = r.rdb.Del(ctx, DeviceCachePrefix+uid).Err()
	}
}

// StartInvalidationSubscriber listens for cross-node device mutation events.
func (r *CachedDeviceResolver) StartInvalidationSubscriber(ctx context.Context) {
	if r.rdb == nil {
		return
	}
	go func() {
		backoff := 250 * time.Millisecond
		for {
			if ctx.Err() != nil {
				return
			}
			ps := r.rdb.Subscribe(ctx, DeviceInvalidChannel)
			ch := ps.Channel()
			backoff = 250 * time.Millisecond

		readLoop:
			for {
				select {
				case <-ctx.Done():
					_ = ps.Close()
					return
				case msg, ok := <-ch:
					if !ok {
						_ = ps.Close()
						break readLoop
					}
					uid := strings.TrimSpace(msg.Payload)
					if uid != "" {
						r.mu.Lock()
						delete(r.l1, uid)
						r.mu.Unlock()
					}
				}
			}

			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
				backoff = min(backoff*2, 10*time.Second)
			}
		}
	}()
}

// PublishDeviceInvalidation evicts L2 Redis cache and notifies all ingest nodes.
func PublishDeviceInvalidation(ctx context.Context, rdb redis.UniversalClient, uniqueIDs ...string) {
	if rdb == nil {
		return
	}
	for _, raw := range uniqueIDs {
		uid := strings.TrimSpace(raw)
		if uid == "" {
			continue
		}
		_ = rdb.Del(ctx, DeviceCachePrefix+uid).Err()
		_ = rdb.Publish(ctx, DeviceInvalidChannel, uid).Err()
	}
}

func (r *CachedDeviceResolver) getL1(uid string, now time.Time) (l1Entry, bool) {
	r.mu.RLock()
	entry, ok := r.l1[uid]
	r.mu.RUnlock()
	if !ok {
		return l1Entry{}, false
	}
	if !now.Before(entry.expiresAt) {
		r.mu.Lock()
		delete(r.l1, uid)
		r.mu.Unlock()
		return l1Entry{}, false
	}
	return entry, true
}

func (r *CachedDeviceResolver) setL1(uid string, entry l1Entry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.l1) >= r.maxEntries {
		// Evict expired entries first, else clear oldest sample to bound memory.
		now := r.now()
		for k, v := range r.l1 {
			if !now.Before(v.expiresAt) {
				delete(r.l1, k)
			}
		}
		if len(r.l1) >= r.maxEntries {
			for k := range r.l1 {
				delete(r.l1, k)
				break
			}
		}
	}
	r.l1[uid] = entry
}
