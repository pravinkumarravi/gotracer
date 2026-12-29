package teltonika

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"time"

	"app/internal/geo"
	"app/internal/tracking/protocol"
	"app/internal/tracking/protocol/binutil"
)

const (
	ProtocolName = "teltonika"

	codec8  byte = 0x08
	codec8E byte = 0x8E
	codec12 byte = 0x0C

	maxIMEILen = 32
	maxXHexRaw = 64 // 64 raw bytes -> 128 hex chars
)

// Protocol implements the Teltonika Codec 8 / 8 Extended TCP protocol.
type Protocol struct {
	port          int
	maxFrameBytes int
	nowFunc       func() time.Time
}

// New constructs a Teltonika TCP protocol instance.
func New(port, maxFrameBytes int) *Protocol {
	return &Protocol{
		port:          port,
		maxFrameBytes: maxFrameBytes,
		nowFunc:       time.Now,
	}
}

func (p *Protocol) Name() string                  { return ProtocolName }
func (p *Protocol) Transport() protocol.Transport { return protocol.TransportTCP }
func (p *Protocol) Port() int                     { return p.port }
func (p *Protocol) MaxFrameBytes() int            { return p.maxFrameBytes }
func (p *Protocol) NewFrameDecoder() protocol.FrameDecoder {
	return &FrameDecoder{maxBytes: p.maxFrameBytes}
}
func (p *Protocol) NewDecoder() protocol.Decoder         { return &decoder{nowFunc: p.nowFunc} }
func (p *Protocol) NewHTTPDecoder() protocol.HTTPDecoder { return nil }

// EncodeCommand wraps an ASCII GPRS command in a Teltonika Codec 12 frame with CRC-16/IBM.
func (p *Protocol) EncodeCommand(cmd protocol.OutboundCommand) ([]byte, error) {
	var text string
	switch cmd.Type {
	case "positionSingle":
		text = "getgps"
	case "engineStop":
		text = "setdigout 1"
	case "engineResume":
		text = "setdigout 0"
	case "custom":
		raw, ok := cmd.Payload["data"].(string)
		if !ok || raw == "" {
			return nil, fmt.Errorf("%w: custom command requires non-empty payload.data string", protocol.ErrUnsupportedCommand)
		}
		text = raw
	default:
		return nil, fmt.Errorf("%w: %s", protocol.ErrUnsupportedCommand, cmd.Type)
	}

	body := make([]byte, 0, 8+len(text))
	body = append(body, codec12, 0x01, 0x05)
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(text)))
	body = append(body, lenBuf[:]...)
	body = append(body, []byte(text)...)
	body = append(body, 0x01)

	return BuildAVLFrame(body), nil
}

// BuildAVLFrame wraps an AVL/Codec12 body with 4-byte zero preamble, 4-byte length, and 4-byte CRC-16/IBM.
func BuildAVLFrame(body []byte) []byte {
	frame := make([]byte, 12+len(body))
	// bytes 0..3 are zero preamble
	binary.BigEndian.PutUint32(frame[4:8], uint32(len(body)))
	copy(frame[8:], body)
	crc := binutil.CRC16IBM(body)
	binary.BigEndian.PutUint32(frame[8+len(body):], uint32(crc))
	return frame
}

// FrameDecoder is stateful per connection: it reads one IMEI handshake packet first,
// then switches to preamble+length+CRC AVL framing.
type FrameDecoder struct {
	maxBytes      int
	handshakeDone bool
}

// ExtractFrame extracts either the initial IMEI handshake or subsequent AVL frames.
func (d *FrameDecoder) ExtractFrame(buf []byte) ([]byte, int, error) {
	if !d.handshakeDone {
		if len(buf) < 2 {
			return nil, 0, nil
		}
		imeiLen := int(binary.BigEndian.Uint16(buf[0:2]))
		if imeiLen < 1 || imeiLen > maxIMEILen {
			return nil, 0, protocol.ErrInvalidFrame
		}
		totalLen := 2 + imeiLen
		if len(buf) < totalLen {
			return nil, 0, nil
		}
		out := make([]byte, totalLen)
		copy(out, buf[:totalLen])
		d.handshakeDone = true
		return out, totalLen, nil
	}

	if len(buf) < 8 {
		return nil, 0, nil
	}
	preamble := binary.BigEndian.Uint32(buf[0:4])
	if preamble != 0 {
		return nil, 0, protocol.ErrInvalidFrame
	}
	dataLen := uint64(binary.BigEndian.Uint32(buf[4:8]))
	if dataLen < 4 {
		return nil, 0, protocol.ErrInvalidFrame
	}
	totalLen := 12 + dataLen
	if d.maxBytes > 0 && totalLen > uint64(d.maxBytes) {
		return nil, 0, protocol.ErrFrameTooLarge
	}
	if uint64(len(buf)) < totalLen {
		return nil, 0, nil
	}

	out := make([]byte, totalLen)
	copy(out, buf[:totalLen])
	return out, int(totalLen), nil
}

type decoder struct {
	nowFunc func() time.Time
}

func (d *decoder) Decode(ctx context.Context, sess protocol.SessionAccessor, frame []byte) (protocol.DecodeResult, error) {
	dev, bound := sess.GetDevice()
	if !bound {
		return d.decodeHandshake(ctx, sess, frame)
	}

	if len(frame) < 16 {
		return protocol.DecodeResult{}, protocol.ErrInvalidFrame
	}
	if binary.BigEndian.Uint32(frame[0:4]) != 0 {
		return protocol.DecodeResult{}, protocol.ErrInvalidFrame
	}
	dataLen := uint64(binary.BigEndian.Uint32(frame[4:8]))
	if dataLen < 4 || 12+dataLen != uint64(len(frame)) {
		return protocol.DecodeResult{}, protocol.ErrInvalidFrame
	}

	body := frame[8 : 8+dataLen]
	wantCRC := binary.BigEndian.Uint32(frame[8+dataLen : 12+dataLen])
	gotCRC := uint32(binutil.CRC16IBM(body))
	if gotCRC != wantCRC {
		return protocol.DecodeResult{}, fmt.Errorf("%w: teltonika crc mismatch (got 0x%08X want 0x%08X)", protocol.ErrInvalidFrame, gotCRC, wantCRC)
	}

	codecID := body[0]
	if codecID != codec8 && codecID != codec8E {
		return protocol.DecodeResult{}, fmt.Errorf("%w: unsupported teltonika codec 0x%02X", protocol.ErrInvalidFrame, codecID)
	}
	numData1 := int(body[1])
	numData2 := int(body[len(body)-1])
	if numData1 != numData2 || numData1 > 255 {
		return protocol.DecodeResult{}, fmt.Errorf("%w: teltonika record count mismatch (%d != %d)", protocol.ErrInvalidFrame, numData1, numData2)
	}

	now := d.nowFunc().UTC()
	limit := len(body) - 1
	offset := 2
	positions := make([]protocol.RawPosition, 0, numData1)

	for range numData1 {
		pos, next, err := parseAVLRecord(body, offset, limit, codecID, now)
		if err != nil {
			return protocol.DecodeResult{}, err
		}
		offset = next
		pos.OrganizationID = dev.OrganizationID
		pos.DeviceID = dev.ID
		pos.UniqueID = dev.UniqueID
		pos.Protocol = ProtocolName
		pos.RemoteIP = sess.RemoteIP()
		pos.ServerTime = now
		positions = append(positions, pos)
	}

	ack := make([]byte, 4)
	binary.BigEndian.PutUint32(ack, uint32(numData1))

	return protocol.DecodeResult{
		UniqueID:     dev.UniqueID,
		Positions:    positions,
		Response:     ack,
		EnqueueFirst: true,
	}, nil
}

func (d *decoder) decodeHandshake(ctx context.Context, sess protocol.SessionAccessor, frame []byte) (protocol.DecodeResult, error) {
	if len(frame) < 3 {
		return protocol.DecodeResult{}, protocol.ErrInvalidFrame
	}
	imeiLen := int(binary.BigEndian.Uint16(frame[0:2]))
	if imeiLen < 1 || imeiLen > maxIMEILen || 2+imeiLen != len(frame) {
		return protocol.DecodeResult{}, protocol.ErrInvalidFrame
	}
	rawIMEI := frame[2:]
	for _, b := range rawIMEI {
		if b < '0' || b > '9' {
			return protocol.DecodeResult{}, fmt.Errorf("%w: non-digit byte in teltonika IMEI", protocol.ErrInvalidFrame)
		}
	}
	imei := string(rawIMEI)
	if _, err := sess.BindDevice(ctx, imei); err != nil {
		return protocol.DecodeResult{
			UniqueID:        imei,
			Response:        []byte{0x00},
			CloseAfterWrite: true,
		}, err
	}
	return protocol.DecodeResult{
		UniqueID:      imei,
		Response:      []byte{0x01},
		KeepAliveOnly: true,
	}, nil
}

func parseAVLRecord(body []byte, offset, limit int, codecID byte, now time.Time) (protocol.RawPosition, int, error) {
	// 8B timestamp + 1B priority + 15B GPS = 24 bytes
	if offset+24 > limit {
		return protocol.RawPosition{}, 0, fmt.Errorf("%w: truncated teltonika avl record", protocol.ErrInvalidFrame)
	}
	tsMS := binary.BigEndian.Uint64(body[offset : offset+8])
	offset += 8
	priority := body[offset]
	offset++

	lon := float64(int32(binary.BigEndian.Uint32(body[offset:offset+4]))) / 1e7
	lat := float64(int32(binary.BigEndian.Uint32(body[offset+4:offset+8]))) / 1e7
	alt := float64(int16(binary.BigEndian.Uint16(body[offset+8 : offset+10])))
	angle := geo.NormalizeCourse(float64(binary.BigEndian.Uint16(body[offset+10 : offset+12])))
	sat := int(body[offset+12])
	speedKPH := float64(binary.BigEndian.Uint16(body[offset+13 : offset+15]))
	offset += 15

	var fixTime time.Time
	var timeValid bool
	if tsMS <= uint64(1<<62) {
		fixTime, timeValid = binutil.ValidateFixTime(time.UnixMilli(int64(tsMS)).UTC(), now)
	} else {
		fixTime = now
		timeValid = false
	}

	coordErr := geo.ValidateLatLon(lat, lon)
	valid := sat > 0 && !(lat == 0 && lon == 0) && coordErr == nil && timeValid

	attrs := make(map[string]any)
	binutil.SetBoundedAttr(attrs, "priority", int(priority), binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
	binutil.SetBoundedAttr(attrs, "sat", sat, binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)

	next, err := parseIOElement(body, offset, limit, codecID, attrs)
	if err != nil {
		return protocol.RawPosition{}, 0, err
	}

	return protocol.RawPosition{
		DeviceTime: fixTime,
		FixTime:    fixTime,
		Valid:      valid,
		Latitude:   lat,
		Longitude:  lon,
		AltitudeM:  alt,
		SpeedKPH:   speedKPH,
		Course:     angle,
		Attributes: attrs,
	}, next, nil
}

func parseIOElement(body []byte, offset, limit int, codecID byte, attrs map[string]any) (int, error) {
	idSize := 1
	countSize := 1
	if codecID == codec8E {
		idSize = 2
		countSize = 2
	}

	// eventID + totalIO
	if offset+idSize+countSize > limit {
		return 0, fmt.Errorf("%w: truncated teltonika io header", protocol.ErrInvalidFrame)
	}
	offset += idSize + countSize

	// Fixed-width groups: 1B, 2B, 4B, 8B
	for _, valSize := range []int{1, 2, 4, 8} {
		count, next, err := readUint(body, offset, limit, countSize)
		if err != nil {
			return 0, err
		}
		offset = next
		for range count {
			id, n1, err := readUint(body, offset, limit, idSize)
			if err != nil {
				return 0, err
			}
			offset = n1
			if offset+valSize > limit {
				return 0, fmt.Errorf("%w: truncated teltonika io value", protocol.ErrInvalidFrame)
			}
			raw := body[offset : offset+valSize]
			offset += valSize

			var val uint64
			for _, b := range raw {
				val = (val << 8) | uint64(b)
			}
			mapIO(attrs, int(id), val, raw)
		}
	}

	// Codec 8E variable-length (X-byte) IO entries
	if codecID == codec8E {
		xCount, next, err := readUint(body, offset, limit, 2)
		if err != nil {
			return 0, err
		}
		offset = next
		for range xCount {
			id, n1, err := readUint(body, offset, limit, 2)
			if err != nil {
				return 0, err
			}
			xLen, n2, err := readUint(body, n1, limit, 2)
			if err != nil {
				return 0, err
			}
			offset = n2
			if xLen > uint64(limit-offset) {
				return 0, fmt.Errorf("%w: teltonika x-byte io exceeds frame bounds", protocol.ErrInvalidFrame)
			}
			end := offset + int(xLen)
			sampleEnd := min(end, offset+maxXHexRaw)
			hexStr := hex.EncodeToString(body[offset:sampleEnd])
			binutil.SetBoundedAttr(attrs, fmt.Sprintf("io.%d", id), hexStr, binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
			if id == 78 || id == 219 {
				binutil.SetBoundedAttr(attrs, "driverUniqueId", hexStr, binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
			}
			offset = end
		}
	}

	return offset, nil
}

func readUint(body []byte, offset, limit, size int) (uint64, int, error) {
	if offset+size > limit {
		return 0, 0, fmt.Errorf("%w: truncated teltonika integer", protocol.ErrInvalidFrame)
	}
	var v uint64
	if size == 1 {
		v = uint64(body[offset])
	} else {
		v = uint64(binary.BigEndian.Uint16(body[offset : offset+2]))
	}
	return v, offset + size, nil
}

func mapIO(attrs map[string]any, id int, val uint64, raw []byte) {
	binutil.SetBoundedAttr(attrs, fmt.Sprintf("io.%d", id), val, binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
	switch id {
	case 239:
		binutil.SetBoundedAttr(attrs, "ignition", val == 1, binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
	case 240:
		binutil.SetBoundedAttr(attrs, "motion", val == 1, binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
	case 66:
		binutil.SetBoundedAttr(attrs, "power", float64(val)/1000.0, binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
	case 67:
		binutil.SetBoundedAttr(attrs, "battery", float64(val)/1000.0, binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
	case 113:
		binutil.SetBoundedAttr(attrs, "batteryLevel", binutil.ClampFloat(float64(val), 0, 100), binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
	case 21:
		binutil.SetBoundedAttr(attrs, "rssi", int(val), binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
	case 16:
		binutil.SetBoundedAttr(attrs, "odometer", float64(val), binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
	case 199:
		binutil.SetBoundedAttr(attrs, "tripOdometer", float64(val), binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
	case 78, 219:
		binutil.SetBoundedAttr(attrs, "driverUniqueId", hex.EncodeToString(raw), binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
	}
}
