package h02

import (
	"context"
	"encoding/hex"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"app/internal/tracking/protocol"
)

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	require.NoError(t, err)
	return b
}

type fakeSession struct {
	dev   protocol.DeviceIdentity
	bound bool
	state map[string]any
}

func newFakeSession() *fakeSession {
	return &fakeSession{
		dev: protocol.DeviceIdentity{
			ID:             uuid.New(),
			OrganizationID: uuid.New(),
		},
		state: make(map[string]any),
	}
}

func (s *fakeSession) SessionID() string                          { return "h02-sess" }
func (s *fakeSession) RemoteIP() string                           { return "127.0.0.1" }
func (s *fakeSession) Protocol() string                           { return TCPProtocolName }
func (s *fakeSession) Transport() protocol.Transport              { return protocol.TransportTCP }
func (s *fakeSession) GetDevice() (protocol.DeviceIdentity, bool) { return s.dev, s.bound }
func (s *fakeSession) BindDevice(_ context.Context, uid string) (protocol.DeviceIdentity, error) {
	s.dev.UniqueID = uid
	s.bound = true
	return s.dev, nil
}
func (s *fakeSession) GetState(k string) (any, bool) { v, ok := s.state[k]; return v, ok }
func (s *fakeSession) SetState(k string, v any)      { s.state[k] = v }
func (s *fakeSession) DeleteState(k string)          { delete(s.state, k) }

func TestDecodeASCII_V1HemispheresAndHeartbeat(t *testing.T) {
	p := NewTCP(5013, 16384, true)
	p.nowFunc = func() time.Time { return time.Date(2026, 12, 28, 10, 0, 5, 0, time.UTC) }
	fd := p.NewFrameDecoder()
	dec := p.NewDecoder()

	// Verified fixture V1 (N/E)
	raw := []byte("*HQ,356123456789012,V1,100000,A,1304.9620,N,08016.2420,E,025.00,180,281226,FFFFFBFF#")
	frame, consumed, err := fd.ExtractFrame(raw)
	require.NoError(t, err)
	assert.Equal(t, len(raw), consumed)

	res, err := dec.Decode(context.Background(), newFakeSession(), frame)
	require.NoError(t, err)
	assert.Equal(t, "356123456789012", res.UniqueID)
	require.Len(t, res.Positions, 1)
	pos := res.Positions[0]
	assert.Equal(t, time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC), pos.FixTime)
	assert.True(t, pos.Valid)
	assert.InDelta(t, 13.0827, pos.Latitude, 0.0001)
	assert.InDelta(t, 80.2707, pos.Longitude, 0.0001)
	assert.InDelta(t, 46.3, pos.SpeedKPH, 0.05)
	assert.Equal(t, 180.0, pos.Course)
	assert.Equal(t, true, pos.Attributes["ignition"])

	// S/W hemisphere and invalid 'V'
	rawSW := []byte("*HQ,356123456789012,V1,100000,V,1304.9620,S,08016.2420,W,000.00,000,281226,FFFFFFFF#")
	res, err = dec.Decode(context.Background(), newFakeSession(), rawSW)
	require.NoError(t, err)
	assert.False(t, res.Positions[0].Valid)
	assert.Less(t, res.Positions[0].Latitude, 0.0)
	assert.Less(t, res.Positions[0].Longitude, 0.0)
	assert.Equal(t, false, res.Positions[0].Attributes["ignition"])

	// Heartbeat ACK enabled
	res, err = dec.Decode(context.Background(), newFakeSession(), []byte("*HQ,356123456789012,HTBT#"))
	require.NoError(t, err)
	assert.True(t, res.KeepAliveOnly)
	assert.Equal(t, "*HQ,356123456789012,R12,100005#", string(res.Response))

	// Heartbeat ACK disabled
	pNoAck := NewUDP(5013, 16384, false)
	assert.Equal(t, UDPProtocolName, pNoAck.Name())
	assert.Equal(t, protocol.TransportUDP, pNoAck.Transport())
	res, err = pNoAck.NewDecoder().Decode(context.Background(), newFakeSession(), []byte("*HQ,356123456789012,V4#"))
	require.NoError(t, err)
	assert.True(t, res.KeepAliveOnly)
	assert.Empty(t, res.Response)
}

func TestDecodeBinary32B_FixtureAndErrors(t *testing.T) {
	p := NewUDP(5013, 16384, true)
	p.nowFunc = func() time.Time { return time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC) }
	fd := p.NewFrameDecoder()
	dec := p.NewDecoder()

	bin := mustHex(t, "2435612345671000002812261304962005080162420E025180FFFFFBFF000000")
	// Truncated 31-byte buffer waits safely
	frame, consumed, err := fd.ExtractFrame(bin[:31])
	require.NoError(t, err)
	assert.Nil(t, frame)
	assert.Zero(t, consumed)

	frame, consumed, err = fd.ExtractFrame(bin)
	require.NoError(t, err)
	assert.Equal(t, 32, consumed)

	res, err := dec.Decode(context.Background(), newFakeSession(), frame)
	require.NoError(t, err)
	assert.Equal(t, "3561234567", res.UniqueID)
	require.Len(t, res.Positions, 1)
	pos := res.Positions[0]
	assert.Equal(t, time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC), pos.FixTime)
	assert.True(t, pos.Valid)
	assert.InDelta(t, 13.0827, pos.Latitude, 0.0001)
	assert.InDelta(t, 80.2707, pos.Longitude, 0.0001)
	assert.InDelta(t, 46.3, pos.SpeedKPH, 0.05)
	assert.Equal(t, 180.0, pos.Course)
	assert.InDelta(t, 83.333, pos.Attributes["batteryLevel"], 0.1)

	// Invalid BCD nibble returns error without panic
	bad := append([]byte(nil), bin...)
	bad[1] = 0xFA
	_, err = dec.Decode(context.Background(), newFakeSession(), bad)
	require.ErrorIs(t, err, protocol.ErrInvalidFrame)
}
