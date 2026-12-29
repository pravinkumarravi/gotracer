package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// StateHydrator loads the initial DeviceState from PostgreSQL on cold cache misses.
type StateHydrator interface {
	HydrateDeviceState(ctx context.Context, orgID, deviceID uuid.UUID) (DeviceState, bool, error)
}

// StateStore reads and persists hot per-device pipeline state.
type StateStore interface {
	Load(ctx context.Context, orgID, deviceID uuid.UUID) (DeviceState, error)
	Save(ctx context.Context, state DeviceState) error
}

// RedisStateStore caches DeviceState in Redis with L1 in-memory mirror and DB hydration fallback.
type RedisStateStore struct {
	rdb      redis.UniversalClient
	hydrator StateHydrator
	ttl      time.Duration

	mu sync.RWMutex
	l1 map[uuid.UUID]DeviceState
}

func NewRedisStateStore(rdb redis.UniversalClient, hydrator StateHydrator, ttl time.Duration) *RedisStateStore {
	if ttl <= 0 {
		ttl = 30 * time.Minute
	}
	return &RedisStateStore{
		rdb:      rdb,
		hydrator: hydrator,
		ttl:      ttl,
		l1:       make(map[uuid.UUID]DeviceState),
	}
}

func stateKey(deviceID uuid.UUID) string {
	return "device:state:" + deviceID.String()
}

func (s *RedisStateStore) Load(ctx context.Context, orgID, deviceID uuid.UUID) (DeviceState, error) {
	s.mu.RLock()
	if st, ok := s.l1[deviceID]; ok {
		s.mu.RUnlock()
		return cloneState(st), nil
	}
	s.mu.RUnlock()

	if s.rdb != nil {
		raw, err := s.rdb.Get(ctx, stateKey(deviceID)).Bytes()
		if err == nil {
			var st DeviceState
			if json.Unmarshal(raw, &st) == nil {
				s.setL1(deviceID, st)
				return cloneState(st), nil
			}
		} else if !errors.Is(err, redis.Nil) {
			// Fall through to DB hydration on transient Redis errors.
		}
	}

	if s.hydrator != nil {
		if st, found, err := s.hydrator.HydrateDeviceState(ctx, orgID, deviceID); err == nil && found {
			s.setL1(deviceID, st)
			return cloneState(st), nil
		}
	}

	return DeviceState{
		DeviceID:       deviceID,
		OrganizationID: orgID,
		LastAttrs:      make(map[string]any),
	}, nil
}

func (s *RedisStateStore) Save(ctx context.Context, state DeviceState) error {
	cp := cloneState(state)
	s.setL1(state.DeviceID, cp)
	if s.rdb == nil {
		return nil
	}
	b, err := json.Marshal(cp)
	if err != nil {
		return err
	}
	return s.rdb.Set(ctx, stateKey(state.DeviceID), b, s.ttl).Err()
}

func (s *RedisStateStore) setL1(deviceID uuid.UUID, st DeviceState) {
	s.mu.Lock()
	s.l1[deviceID] = cloneState(st)
	s.mu.Unlock()
}

func cloneState(st DeviceState) DeviceState {
	if st.LastAttrs != nil {
		attrs := make(map[string]any, len(st.LastAttrs))
		for k, v := range st.LastAttrs {
			attrs[k] = v
		}
		st.LastAttrs = attrs
	}
	if st.Ignition != nil {
		v := *st.Ignition
		st.Ignition = &v
	}
	if st.CurrentDriverID != nil {
		v := *st.CurrentDriverID
		st.CurrentDriverID = &v
	}
	return st
}
