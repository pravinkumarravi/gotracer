package pipeline

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"app/internal/tracking/protocol"
)

type staticDriverResolver struct {
	id uuid.UUID
}

func (r staticDriverResolver) ResolveDriverID(_ context.Context, _ uuid.UUID, uid string) (*uuid.UUID, error) {
	if uid == "RFID-001" {
		id := r.id
		return &id, nil
	}
	return nil, nil
}

func TestSanitizeAndOutOfOrderReplay(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	state := DeviceState{
		DeviceID:       uuid.New(),
		OrganizationID: uuid.New(),
		LastFixTime:    now.Add(-5 * time.Minute),
		LastLat:        13.0827,
		LastLon:        80.2707,
		LastValid:      true,
		TotalDistanceM: 1200,
		EngineHoursMS:  3600_000,
	}

	raw := protocol.RawPosition{
		OrganizationID: state.OrganizationID,
		DeviceID:       state.DeviceID,
		UniqueID:       "860000000000001",
		Protocol:       "gt06",
		FixTime:        now.Add(-10 * time.Minute),
		Valid:          true,
		Latitude:       13.0850,
		Longitude:      80.2750,
		SpeedKPH:       40,
		Attributes:     map[string]any{"ignition": true},
	}

	pos, err := Sanitize(raw, state, now, 24*time.Hour)
	require.NoError(t, err)
	assert.True(t, pos.OutOfOrder)
	assert.Equal(t, true, pos.Attributes["outOfOrder"])

	ComputeDistance(&pos, &state, 400)
	assert.Equal(t, 0.0, pos.DistanceDeltaM)
	assert.Equal(t, 1200.0, pos.TotalDistanceM)
	assert.Nil(t, EvaluateMotion(&pos, &state, 2, 60*time.Second))
	assert.Nil(t, EvaluateEngineHours(&pos, &state, 6*time.Hour))
}

func TestFilterRules(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	cfg := FilterConfig{
		Enabled:      true,
		Zero:         true,
		MaxSpeedKPH:  250,
		MaxHDOP:      10,
		MaxAccuracyM: 500,
		Duplicate:    true,
		MinDistanceM: 25,
		SkipLimit:    5 * time.Minute,
	}
	ig := false
	state := DeviceState{
		LastFixTime: now,
		LastLat:     13.0827,
		LastLon:     80.2707,
		Ignition:    &ig,
	}

	assert.Equal(t, FilterZeroCoords, ShouldFilter(cfg, EnrichedPosition{Latitude: 0, Longitude: 0}, state))
	assert.Equal(t, FilterMaxSpeed, ShouldFilter(cfg, EnrichedPosition{Latitude: 13, Longitude: 80, SpeedKPH: 300}, state))
	assert.Equal(t, FilterMaxHDOP, ShouldFilter(cfg, EnrichedPosition{Latitude: 13, Longitude: 80, Attributes: map[string]any{"hdop": 15.0}}, state))
	assert.Equal(t, FilterDuplicate, ShouldFilter(cfg, EnrichedPosition{FixTime: now, Latitude: 13.0827, Longitude: 80.2707}, state))
	assert.Equal(t, FilterMinDistance, ShouldFilter(cfg, EnrichedPosition{FixTime: now.Add(10 * time.Second), Latitude: 13.08271, Longitude: 80.27071}, state))

	// SkipLimit bypass
	assert.Equal(t, FilterNone, ShouldFilter(cfg, EnrichedPosition{FixTime: now.Add(6 * time.Minute), Latitude: 13.08271, Longitude: 80.27071}, state))
	// SOS alarm bypass
	assert.Equal(t, FilterNone, ShouldFilter(cfg, EnrichedPosition{FixTime: now.Add(5 * time.Second), Latitude: 13.08271, Longitude: 80.27071, Attributes: map[string]any{"alarm": "sos"}}, state))
	// Ignition transition bypass
	assert.Equal(t, FilterNone, ShouldFilter(cfg, EnrichedPosition{FixTime: now.Add(5 * time.Second), Latitude: 13.08271, Longitude: 80.27071, Attributes: map[string]any{"ignition": true}}, state))
}

func TestDistanceAntiSpikeMotionHoursDriverAndCarryForward(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	driverID := uuid.New()
	state := DeviceState{
		DeviceID:       uuid.New(),
		OrganizationID: uuid.New(),
		LastFixTime:    now,
		LastLat:        13.0827,
		LastLon:        80.2707,
		LastValid:      true,
		LastAttrs:      map[string]any{"batteryLevel": 85.0, "ignition": true},
	}
	ig := true
	state.Ignition = &ig

	// Carry-forward
	pos := EnrichedPosition{
		OrganizationID: state.OrganizationID,
		DeviceID:       state.DeviceID,
		FixTime:        now.Add(10 * time.Second),
		Valid:          true,
		Latitude:       13.0837,
		Longitude:      80.2717,
		SpeedKPH:       45,
		Attributes:     map[string]any{"driverUniqueId": "RFID-001"},
	}
	CarryForwardAttributes(&pos, state)
	assert.Equal(t, 85.0, pos.Attributes["batteryLevel"])
	assert.Equal(t, true, pos.Attributes["ignition"])

	// Distance + motion + engine hours + driver
	ComputeDistance(&pos, &state, 400)
	assert.Greater(t, pos.DistanceDeltaM, 100.0)
	assert.Equal(t, pos.DistanceDeltaM, pos.TotalDistanceM)
	state.TotalDistanceM = pos.TotalDistanceM

	ev := EvaluateMotion(&pos, &state, 2, 60*time.Second)
	require.NotNil(t, ev)
	assert.Equal(t, "deviceMoving", ev.Type)

	assert.Nil(t, EvaluateEngineHours(&pos, &state, 6*time.Hour))
	assert.Equal(t, int64(10_000), pos.EngineHoursMS)

	dEv := ResolveDriver(context.Background(), staticDriverResolver{id: driverID}, &pos, &state)
	require.NotNil(t, dEv)
	assert.Equal(t, "driverChanged", dEv.Type)
	require.NotNil(t, pos.CurrentDriverID)
	assert.Equal(t, driverID, *pos.CurrentDriverID)

	// Anti-spike jump guard (teleport 500km in 10s)
	state.LastFixTime = pos.FixTime
	jump := EnrichedPosition{
		FixTime:    pos.FixTime.Add(10 * time.Second),
		Valid:      true,
		Latitude:   17.3850,
		Longitude:  78.4867,
		Attributes: map[string]any{},
	}
	ComputeDistance(&jump, &state, 400)
	assert.Equal(t, 0.0, jump.DistanceDeltaM)
	assert.Equal(t, true, jump.Attributes["distanceJumpRejected"])
	assert.Equal(t, state.TotalDistanceM, jump.TotalDistanceM)
}
