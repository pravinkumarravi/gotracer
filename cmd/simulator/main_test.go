package main

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"app/internal/tracking/protocol"
	"app/internal/tracking/protocol/gt06"
	"app/internal/tracking/protocol/h02"
	"app/internal/tracking/protocol/teltonika"
)

type fakeSess struct {
	dev   protocol.DeviceIdentity
	bound bool
	state map[string]any
}

func newFakeSess() *fakeSess {
	return &fakeSess{
		dev:   protocol.DeviceIdentity{ID: uuid.New(), OrganizationID: uuid.New()},
		state: make(map[string]any),
	}
}

func (s *fakeSess) SessionID() string                          { return "sim-sess" }
func (s *fakeSess) RemoteIP() string                           { return "127.0.0.1" }
func (s *fakeSess) Protocol() string                           { return "sim" }
func (s *fakeSess) Transport() protocol.Transport              { return protocol.TransportTCP }
func (s *fakeSess) GetDevice() (protocol.DeviceIdentity, bool) { return s.dev, s.bound }
func (s *fakeSess) BindDevice(_ context.Context, uid string) (protocol.DeviceIdentity, error) {
	s.dev.UniqueID = uid
	s.bound = true
	return s.dev, nil
}
func (s *fakeSess) GetState(k string) (any, bool) { v, ok := s.state[k]; return v, ok }
func (s *fakeSess) SetState(k string, v any)      { s.state[k] = v }
func (s *fakeSess) DeleteState(k string)          { delete(s.state, k) }

func TestFormatIMEIAndRoutePoint(t *testing.T) {
	imei, err := FormatIMEI("860000000000001", 4)
	require.NoError(t, err)
	assert.Equal(t, "860000000000005", imei)

	lat, lon, course := RoutePoint(13.0827, 80.2707, 45.0, 0, 1)
	assert.InDelta(t, 13.0827, lat, 0.02)
	assert.InDelta(t, 80.2707, lon, 0.02)
	assert.GreaterOrEqual(t, course, 0.0)
	assert.Less(t, course, 360.0)
}

func TestBuilders_RoundTripThroughDecoders(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)

	// GT06 round-trip
	gp := gt06.New(5023, 16384, 0)
	gSess := newFakeSess()
	login, err := BuildGT06Login("860000000000001", 1)
	require.NoError(t, err)
	_, err = gp.NewDecoder().Decode(context.Background(), gSess, login)
	require.NoError(t, err)
	loc := BuildGT06Location(now, 13.0827, 80.2707, 45.0, 180.0, 2)
	res, err := gp.NewDecoder().Decode(context.Background(), gSess, loc)
	require.NoError(t, err)
	require.Len(t, res.Positions, 1)
	assert.InDelta(t, 13.0827, res.Positions[0].Latitude, 0.0001)

	// Teltonika Codec 8 & 8E round-trip
	for _, codec := range []string{"8", "8e"} {
		tp := teltonika.New(5027, 16384)
		tSess := newFakeSess()
		hs := BuildTeltonikaHandshake("860000000000001")
		_, err := tp.NewDecoder().Decode(context.Background(), tSess, hs)
		require.NoError(t, err)
		avl := BuildTeltonikaAVL(codec, now, 13.0827, 80.2707, 50.0, 90.0)
		res, err := tp.NewDecoder().Decode(context.Background(), tSess, avl)
		require.NoError(t, err)
		require.Len(t, res.Positions, 1)
		assert.Equal(t, 50.0, res.Positions[0].SpeedKPH)
	}

	// H02 round-trip
	hp := h02.NewTCP(5013, 16384, true)
	hFrame := BuildH02V1("356123456789012", now, 13.0827, 80.2707, 46.3, 180.0)
	res, err = hp.NewDecoder().Decode(context.Background(), newFakeSess(), hFrame)
	require.NoError(t, err)
	require.Len(t, res.Positions, 1)
	assert.InDelta(t, 46.3, res.Positions[0].SpeedKPH, 0.2)
}
