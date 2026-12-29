package protocol_test

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"app/internal/tracking/protocol"
)

type stubProto struct {
	name      string
	transport protocol.Transport
	port      int
}

func (s stubProto) Name() string                           { return s.name }
func (s stubProto) Transport() protocol.Transport          { return s.transport }
func (s stubProto) Port() int                              { return s.port }
func (s stubProto) MaxFrameBytes() int                     { return 1024 }
func (s stubProto) NewFrameDecoder() protocol.FrameDecoder { return nil }
func (s stubProto) NewDecoder() protocol.Decoder           { return nil }
func (s stubProto) NewHTTPDecoder() protocol.HTTPDecoder   { return nil }
func (s stubProto) EncodeCommand(protocol.OutboundCommand) ([]byte, error) {
	return nil, protocol.ErrUnsupportedCommand
}

func TestLineFrameDecoder(t *testing.T) {
	dec := protocol.NewLineFrameDecoder(16)

	frame, consumed, err := dec.ExtractFrame([]byte("hello"))
	require.NoError(t, err)
	assert.Nil(t, frame)
	assert.Equal(t, 0, consumed)

	frame, consumed, err = dec.ExtractFrame([]byte("line1\r\nline2\n"))
	require.NoError(t, err)
	assert.Equal(t, []byte("line1"), frame)
	assert.Equal(t, 7, consumed)

	_, _, err = dec.ExtractFrame(bytes.Repeat([]byte("a"), 20))
	assert.ErrorIs(t, err, protocol.ErrFrameTooLarge)
}

func TestDelimiterFrameDecoder(t *testing.T) {
	dec := &protocol.DelimiterFrameDecoder{
		StartSeq:         []byte("*"),
		EndSeq:           []byte("#"),
		MaxBytes:         32,
		DropLeadingNoise: true,
		MaxNoiseBytes:    4,
	}

	frame, consumed, err := dec.ExtractFrame([]byte("xx*HQ,123#rest"))
	require.NoError(t, err)
	assert.Equal(t, []byte("*HQ,123#"), frame)
	assert.Equal(t, 10, consumed)

	_, _, err = dec.ExtractFrame([]byte("noiseoverflow*HQ#"))
	assert.ErrorIs(t, err, protocol.ErrInvalidFrame)
}

func TestLengthPrefixFrameDecoder(t *testing.T) {
	dec := &protocol.LengthPrefixFrameDecoder{
		LengthOffset:   4,
		LengthBytes:    4,
		HeaderOverhead: 12, // 4 preamble + 4 len + 4 crc (Teltonika-style)
		MaxBytes:       128,
	}

	// Malicious huge declared length rejected immediately before buffering.
	bad := make([]byte, 8)
	binary.BigEndian.PutUint32(bad[4:8], 65535)
	_, _, err := dec.ExtractFrame(bad)
	assert.ErrorIs(t, err, protocol.ErrFrameTooLarge)

	// Valid frame with payload length 3 => total 15 bytes.
	payload := make([]byte, 15)
	binary.BigEndian.PutUint32(payload[4:8], 3)
	copy(payload[8:11], []byte("abc"))
	frame, consumed, err := dec.ExtractFrame(append(payload, []byte("extra")...))
	require.NoError(t, err)
	assert.Len(t, frame, 15)
	assert.Equal(t, 15, consumed)
}

func TestRegistry(t *testing.T) {
	reg := protocol.NewRegistry()
	require.NoError(t, reg.Register(stubProto{name: "h02", transport: protocol.TransportTCP, port: 5013}))
	require.NoError(t, reg.Register(stubProto{name: "h02-udp", transport: protocol.TransportUDP, port: 5013}))
	require.NoError(t, reg.Register(stubProto{name: "gt06", transport: protocol.TransportTCP, port: 5023}))

	assert.Error(t, reg.Register(stubProto{name: "gt06", transport: protocol.TransportTCP, port: 5099}))
	assert.Error(t, reg.Register(stubProto{name: "dup-port", transport: protocol.TransportTCP, port: 5023}))

	all := reg.All()
	require.Len(t, all, 3)
	assert.Equal(t, "gt06", all[0].Name())
	assert.Equal(t, "h02", all[1].Name())
	assert.Equal(t, "h02-udp", all[2].Name())

	enabled, missing := reg.FilterRegistered([]string{"h02", "teltonika"})
	require.Len(t, enabled, 1)
	assert.Equal(t, "h02", enabled[0].Name())
	assert.Equal(t, []string{"teltonika"}, missing)
}
