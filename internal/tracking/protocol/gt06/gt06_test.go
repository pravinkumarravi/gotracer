package gt06

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"app/internal/tracking/protocol"
	"app/internal/tracking/protocol/binutil"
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

func (s *fakeSession) SessionID() string                          { return "gt06-sess" }
func (s *fakeSession) RemoteIP() string                           { return "127.0.0.1" }
func (s *fakeSession) Protocol() string                           { return ProtocolName }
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

func TestDecode_VerifiedFixtures(t *testing.T) {
	p := New(5023, 16384, 0)
	p.nowFunc = func() time.Time { return time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC) }
	fd := p.NewFrameDecoder()
	dec := p.NewDecoder()
	sess := newFakeSession()

	// Spec reference login
	specLogin := mustHex(t, "78780D01012345678901234500018CDD0D0A")
	frame, consumed, err := fd.ExtractFrame(specLogin)
	require.NoError(t, err)
	assert.Equal(t, len(specLogin), consumed)
	res, err := dec.Decode(context.Background(), newFakeSession(), frame)
	require.NoError(t, err)
	assert.Equal(t, "123456789012345", res.UniqueID)
	assert.Equal(t, mustHex(t, "787805010001D9DC0D0A"), res.Response)

	// Login 0x01
	login := mustHex(t, "78780D01086000000000000100018CA60D0A")
	frame, consumed, err = fd.ExtractFrame(login)
	require.NoError(t, err)
	assert.Equal(t, len(login), consumed)
	res, err = dec.Decode(context.Background(), sess, frame)
	require.NoError(t, err)
	assert.Equal(t, "860000000000001", res.UniqueID)
	assert.True(t, res.KeepAliveOnly)
	assert.Equal(t, mustHex(t, "787805010001D9DC0D0A"), res.Response)

	// Heartbeat 0x13 (sets gt06_ignition = true)
	hb := mustHex(t, "78780A130605040002000362060D0A")
	frame, consumed, err = fd.ExtractFrame(hb)
	require.NoError(t, err)
	assert.Equal(t, len(hb), consumed)
	res, err = dec.Decode(context.Background(), sess, frame)
	require.NoError(t, err)
	assert.True(t, res.KeepAliveOnly)
	assert.Equal(t, mustHex(t, "787805130003CAE30D0A"), res.Response)
	ig, ok := sess.GetState(stateIgnitionKey)
	assert.True(t, ok)
	assert.Equal(t, true, ig)

	// Location 0x12 (inherits gt06_ignition = true)
	loc := mustHex(t, "78781F121A0C1C0A0000CA016753BC089CB35C2D1CB40194281A2B00123400026A6C0D0A")
	frame, consumed, err = fd.ExtractFrame(loc)
	require.NoError(t, err)
	assert.Equal(t, len(loc), consumed)
	res, err = dec.Decode(context.Background(), sess, frame)
	require.NoError(t, err)
	assert.Equal(t, mustHex(t, "78780512000281B60D0A"), res.Response)
	require.Len(t, res.Positions, 1)
	pos := res.Positions[0]
	assert.Equal(t, time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC), pos.FixTime)
	assert.InDelta(t, 13.0827, pos.Latitude, 0.0001)
	assert.InDelta(t, 80.2707, pos.Longitude, 0.0001)
	assert.Equal(t, 45.0, pos.SpeedKPH)
	assert.Equal(t, 180.0, pos.Course)
	assert.Equal(t, 10, pos.Attributes["sat"])
	assert.Equal(t, true, pos.Attributes["ignition"])
	assert.True(t, pos.Valid)

	// Alarm 0x16
	alarm := mustHex(t, "787825161A0C1C0A0500C8016753BC089CB35C3C1C5A090194281A2B0012340A040301020004DEC70D0A")
	frame, consumed, err = fd.ExtractFrame(alarm)
	require.NoError(t, err)
	assert.Equal(t, len(alarm), consumed)
	res, err = dec.Decode(context.Background(), sess, frame)
	require.NoError(t, err)
	assert.Equal(t, mustHex(t, "78780516000487E10D0A"), res.Response)
	require.Len(t, res.Positions, 1)
	assert.Equal(t, "sos", res.Positions[0].Attributes["alarm"])
	assert.Equal(t, 60.0, res.Positions[0].SpeedKPH)
	assert.Equal(t, 90.0, res.Positions[0].Course)
	assert.Equal(t, 8, res.Positions[0].Attributes["sat"])
	assert.Equal(t, time.Date(2026, 12, 28, 10, 5, 0, 0, time.UTC), res.Positions[0].FixTime)
}

func TestDecode_CRCRejectsCorruptAndTruncatedWaits(t *testing.T) {
	p := New(5023, 16384, 0)
	fd := p.NewFrameDecoder()
	dec := p.NewDecoder()

	valid := mustHex(t, "78780D01086000000000000100018CA60D0A")
	// Truncated waits safely
	frame, consumed, err := fd.ExtractFrame(valid[:10])
	require.NoError(t, err)
	assert.Nil(t, frame)
	assert.Zero(t, consumed)

	// Bad CRC rejected
	corrupt := append([]byte(nil), valid...)
	corrupt[len(corrupt)-3] ^= 0xFF
	_, err = dec.Decode(context.Background(), newFakeSession(), corrupt)
	require.ErrorIs(t, err, protocol.ErrInvalidFrame)
}

func TestDecode_HemispheresTZOffsetAndExtended7979(t *testing.T) {
	// +5h30m device local time -> UTC
	p := New(5023, 16384, 5*time.Hour+30*time.Minute)
	p.nowFunc = func() time.Time { return time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC) }
	fd := p.NewFrameDecoder()
	dec := p.NewDecoder()
	sess := newFakeSession()
	_, _ = sess.BindDevice(context.Background(), "860000000000001")

	// Build 0x7979 extended location packet with South & West cleared (courseStatus = 0x10B4)
	payload := make([]byte, 18)
	payload[0], payload[1], payload[2] = 26, 12, 28
	payload[3], payload[4], payload[5] = 15, 30, 0 // 15:30 local (+5:30) => 10:00 UTC
	payload[6] = 0xC6                              // 6 sats
	binary.BigEndian.PutUint32(payload[7:11], uint32(13.0827*1800000))
	binary.BigEndian.PutUint32(payload[11:15], uint32(80.2707*1800000))
	payload[15] = 30
	binary.BigEndian.PutUint16(payload[16:18], 0x10B4) // valid=1, north=0, east=0, course=180

	extFrame := BuildFrame(true, protoLocationExt, payload, 7)
	assert.Equal(t, []byte{0x79, 0x79}, extFrame[:2])

	frame, consumed, err := fd.ExtractFrame(extFrame)
	require.NoError(t, err)
	assert.Equal(t, len(extFrame), consumed)

	res, err := dec.Decode(context.Background(), sess, frame)
	require.NoError(t, err)
	require.Len(t, res.Positions, 1)
	pos := res.Positions[0]
	assert.Equal(t, time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC), pos.FixTime)
	assert.InDelta(t, -13.0827, pos.Latitude, 0.0001)
	assert.InDelta(t, -80.2707, pos.Longitude, 0.0001)
	assert.Equal(t, 180.0, pos.Course)
	assert.True(t, pos.Valid)
}

func TestEncodeCommand_ValidCRC(t *testing.T) {
	p := New(5023, 16384, 0)
	frame, err := p.EncodeCommand(protocol.OutboundCommand{Type: "engineStop"})
	require.NoError(t, err)
	assert.Equal(t, byte(0x80), frame[3])
	wantCRC := binary.BigEndian.Uint16(frame[len(frame)-4 : len(frame)-2])
	assert.Equal(t, wantCRC, binutil.CRC16ITU(frame[2:len(frame)-4]))
	assert.Contains(t, string(frame), "Relay,1#")

	frame2, err := p.EncodeCommand(protocol.OutboundCommand{Type: "engineResume"})
	require.NoError(t, err)
	assert.Contains(t, string(frame2), "Relay,0#")

	_, err = p.EncodeCommand(protocol.OutboundCommand{Type: "unknownCmd"})
	require.ErrorIs(t, err, protocol.ErrUnsupportedCommand)
}
