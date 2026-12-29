package teltonika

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
	dev     protocol.DeviceIdentity
	bound   bool
	bindErr error
	state   map[string]any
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

func (s *fakeSession) SessionID() string                          { return "tel-sess" }
func (s *fakeSession) RemoteIP() string                           { return "127.0.0.1" }
func (s *fakeSession) Protocol() string                           { return ProtocolName }
func (s *fakeSession) Transport() protocol.Transport              { return protocol.TransportTCP }
func (s *fakeSession) GetDevice() (protocol.DeviceIdentity, bool) { return s.dev, s.bound }
func (s *fakeSession) BindDevice(_ context.Context, uid string) (protocol.DeviceIdentity, error) {
	if s.bindErr != nil {
		return protocol.DeviceIdentity{}, s.bindErr
	}
	s.dev.UniqueID = uid
	s.bound = true
	return s.dev, nil
}
func (s *fakeSession) GetState(k string) (any, bool) { v, ok := s.state[k]; return v, ok }
func (s *fakeSession) SetState(k string, v any)      { s.state[k] = v }
func (s *fakeSession) DeleteState(k string)          { delete(s.state, k) }

func TestDecode_VerifiedFixtures(t *testing.T) {
	p := New(5027, 16384)
	p.nowFunc = func() time.Time { return time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC) }
	fd := p.NewFrameDecoder()
	dec := p.NewDecoder()
	sess := newFakeSession()

	// Handshake
	hs := mustHex(t, "000F383630303030303030303030303031")
	frame, consumed, err := fd.ExtractFrame(hs)
	require.NoError(t, err)
	assert.Equal(t, len(hs), consumed)
	res, err := dec.Decode(context.Background(), sess, frame)
	require.NoError(t, err)
	assert.Equal(t, "860000000000001", res.UniqueID)
	assert.Equal(t, []byte{0x01}, res.Response)
	assert.True(t, res.KeepAliveOnly)

	// Codec 8
	c8 := mustHex(t, "00000000000000280801000001A2BC17B500002FD8563807CC42F8000C00B409002DEF0302EF01F0010142316A0000010000A716")
	frame, consumed, err = fd.ExtractFrame(c8)
	require.NoError(t, err)
	assert.Equal(t, len(c8), consumed)
	res, err = dec.Decode(context.Background(), sess, frame)
	require.NoError(t, err)
	assert.True(t, res.EnqueueFirst)
	assert.Equal(t, []byte{0x00, 0x00, 0x00, 0x01}, res.Response)
	require.Len(t, res.Positions, 1)
	pos := res.Positions[0]
	assert.Equal(t, time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC), pos.FixTime)
	assert.InDelta(t, 13.0827, pos.Latitude, 0.0001)
	assert.InDelta(t, 80.2707, pos.Longitude, 0.0001)
	assert.Equal(t, 12.0, pos.AltitudeM)
	assert.Equal(t, 180.0, pos.Course)
	assert.Equal(t, 9, pos.Attributes["sat"])
	assert.Equal(t, 45.0, pos.SpeedKPH)
	assert.Equal(t, true, pos.Attributes["ignition"])
	assert.Equal(t, true, pos.Attributes["motion"])
	assert.InDelta(t, 12.65, pos.Attributes["power"], 0.001)
	assert.True(t, pos.Valid)

	// Codec 8E with X-byte IO 385 = "ABC" ("414243")
	c8e := mustHex(t, "00000000000000378E01000001A2BC17B500002FD8563807CC42F8000C005A0B003400EF0003000100EF010001004230D400000000000101810003414243010000F475")
	frame, consumed, err = fd.ExtractFrame(c8e)
	require.NoError(t, err)
	assert.Equal(t, len(c8e), consumed)
	res, err = dec.Decode(context.Background(), sess, frame)
	require.NoError(t, err)
	assert.True(t, res.EnqueueFirst)
	assert.Equal(t, []byte{0x00, 0x00, 0x00, 0x01}, res.Response)
	require.Len(t, res.Positions, 1)
	pos = res.Positions[0]
	assert.Equal(t, 90.0, pos.Course)
	assert.Equal(t, 11, pos.Attributes["sat"])
	assert.Equal(t, 52.0, pos.SpeedKPH)
	assert.Equal(t, true, pos.Attributes["ignition"])
	assert.InDelta(t, 12.5, pos.Attributes["power"], 0.001)
	assert.Equal(t, "414243", pos.Attributes["io.385"])
}

func TestDecode_UnknownIMEIAndSecurityRejections(t *testing.T) {
	p := New(5027, 16384)
	dec := p.NewDecoder()

	// Unknown device returns 0x00 + CloseAfterWrite
	sess := newFakeSession()
	sess.bindErr = protocol.ErrUnknownDevice
	hs := mustHex(t, "000F383630303030303030303030303031")
	res, err := dec.Decode(context.Background(), sess, hs)
	require.ErrorIs(t, err, protocol.ErrUnknownDevice)
	assert.Equal(t, []byte{0x00}, res.Response)
	assert.True(t, res.CloseAfterWrite)

	// Huge dataLen rejected safely with zero large allocation
	fd := p.NewFrameDecoder()
	_, _, _ = fd.ExtractFrame(hs) // complete handshake
	bomb := []byte{0x00, 0x00, 0x00, 0x00, 0x05, 0xF5, 0xE1, 0x00}
	_, _, err = fd.ExtractFrame(bomb)
	require.ErrorIs(t, err, protocol.ErrFrameTooLarge)

	// Bad CRC & numData mismatch
	boundSess := newFakeSession()
	_, _ = boundSess.BindDevice(context.Background(), "860000000000001")
	c8 := mustHex(t, "00000000000000280801000001A2BC17B500002FD8563807CC42F8000C00B409002DEF0302EF01F0010142316A0000010000A716")
	badCRC := append([]byte(nil), c8...)
	badCRC[len(badCRC)-1] ^= 0xFF
	_, err = dec.Decode(context.Background(), boundSess, badCRC)
	require.ErrorIs(t, err, protocol.ErrInvalidFrame)

	// Mismatched numData1 != numData2 with recomputed CRC
	badCount := append([]byte(nil), c8[8:len(c8)-4]...)
	badCount[len(badCount)-1] = 0x02
	_, err = dec.Decode(context.Background(), boundSess, BuildAVLFrame(badCount))
	require.ErrorIs(t, err, protocol.ErrInvalidFrame)

	// Malicious Codec 8E xLen = 0xFFFF rejected cleanly without allocating
	body := []byte{
		codec8E, 0x01,
		0x00, 0x00, 0x01, 0xA2, 0xBC, 0x17, 0xB5, 0x00, // ts
		0x00,                   // priority
		0x2F, 0xD8, 0x56, 0x38, // lon
		0x07, 0xCC, 0x42, 0xF8, // lat
		0x00, 0x0C, 0x00, 0x5A, 0x0B, 0x00, 0x34, // alt, angle, sat, speed
		0x00, 0x00, 0x00, 0x01, // eventID, totalIO
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, // 1/2/4/8 counts
		0x00, 0x01, 0x01, 0x81, 0xFF, 0xFF, // xCount=1, id=385, xLen=0xFFFF
		0x01, // numData2
	}
	_, err = dec.Decode(context.Background(), boundSess, BuildAVLFrame(body))
	require.ErrorIs(t, err, protocol.ErrInvalidFrame)
}

func TestEncodeCommand_Codec12ValidCRC(t *testing.T) {
	p := New(5027, 16384)
	frame, err := p.EncodeCommand(protocol.OutboundCommand{Type: "positionSingle"})
	require.NoError(t, err)
	dataLen := binary.BigEndian.Uint32(frame[4:8])
	body := frame[8 : 8+dataLen]
	wantCRC := binary.BigEndian.Uint32(frame[8+dataLen:])
	assert.Equal(t, uint32(binutil.CRC16IBM(body)), wantCRC)
	assert.Equal(t, codec12, body[0])
	assert.Contains(t, string(body), "getgps")
}
