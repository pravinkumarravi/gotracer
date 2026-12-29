package gt06

import (
	"context"
	"encoding/binary"
	"fmt"
	"time"

	"app/internal/geo"
	"app/internal/tracking/protocol"
	"app/internal/tracking/protocol/binutil"
)

const (
	ProtocolName = "gt06"

	protoLogin       byte = 0x01
	protoLocation    byte = 0x12
	protoHeartbeat   byte = 0x13
	protoAlarm       byte = 0x16
	protoLocationExt byte = 0x22
	protoAlarmExt    byte = 0x26
	protoCommand     byte = 0x80
	protoLocationA0  byte = 0xA0

	stateIgnitionKey = "gt06_ignition"
)

// Protocol implements the GT06 / Concox TCP tracking protocol.
type Protocol struct {
	port          int
	maxFrameBytes int
	tzOffset      time.Duration
	nowFunc       func() time.Time
}

// New constructs a GT06 protocol instance.
func New(port, maxFrameBytes int, tzOffset time.Duration) *Protocol {
	return &Protocol{
		port:          port,
		maxFrameBytes: maxFrameBytes,
		tzOffset:      tzOffset,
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
func (p *Protocol) NewDecoder() protocol.Decoder {
	return &decoder{tzOffset: p.tzOffset, nowFunc: p.nowFunc}
}
func (p *Protocol) NewHTTPDecoder() protocol.HTTPDecoder { return nil }

// EncodeCommand builds a CRC-ITU-protected GT06 0x80 server command frame.
func (p *Protocol) EncodeCommand(cmd protocol.OutboundCommand) ([]byte, error) {
	var text string
	switch cmd.Type {
	case "engineStop":
		text = "Relay,1#"
	case "engineResume":
		text = "Relay,0#"
	case "positionSingle":
		text = "WHERE#"
	case "custom":
		raw, ok := cmd.Payload["data"].(string)
		if !ok || raw == "" {
			return nil, fmt.Errorf("%w: custom command requires non-empty payload.data string", protocol.ErrUnsupportedCommand)
		}
		text = raw
	default:
		return nil, fmt.Errorf("%w: %s", protocol.ErrUnsupportedCommand, cmd.Type)
	}

	if len(text) > 240 {
		return nil, fmt.Errorf("%w: command text too long", protocol.ErrUnsupportedCommand)
	}

	// [len][0x80][cmdLen+4][serverFlag:4][cmdASCII][lang:2][serial:2][crc:2][0D 0A]
	payload := make([]byte, 0, 1+4+len(text)+2)
	payload = append(payload, byte(4+len(text)))
	payload = append(payload, 0x00, 0x00, 0x00, 0x00) // server flag
	payload = append(payload, []byte(text)...)
	payload = append(payload, 0x00, 0x02) // English language

	return BuildFrame(false, protoCommand, payload, 1), nil
}

// BuildFrame assembles a GT06 short (0x7878) or extended (0x7979) frame with CRC-16/ITU.
func BuildFrame(extended bool, proto byte, payload []byte, serial uint16) []byte {
	contentLen := 1 + len(payload) + 2 + 2 // proto + payload + serial + crc
	if !extended && contentLen > 255 {
		extended = true
	}

	var frame []byte
	if extended {
		frame = make([]byte, 0, 6+contentLen)
		frame = append(frame, 0x79, 0x79, byte(contentLen>>8), byte(contentLen))
	} else {
		frame = make([]byte, 0, 5+contentLen)
		frame = append(frame, 0x78, 0x78, byte(contentLen))
	}
	frame = append(frame, proto)
	frame = append(frame, payload...)
	frame = append(frame, byte(serial>>8), byte(serial))

	crc := binutil.CRC16ITU(frame[2:])
	frame = append(frame, byte(crc>>8), byte(crc), 0x0D, 0x0A)
	return frame
}

// BuildAck builds the standard 10-byte GT06 short ACK frame.
func BuildAck(proto byte, serial uint16) []byte {
	return BuildFrame(false, proto, nil, serial)
}

// FrameDecoder extracts short (0x7878) and extended (0x7979) GT06 frames from a stream buffer.
type FrameDecoder struct {
	maxBytes int
}

// ExtractFrame validates start/stop markers and frame length bounds before copying a complete frame.
func (d *FrameDecoder) ExtractFrame(buf []byte) ([]byte, int, error) {
	if len(buf) < 5 {
		return nil, 0, nil
	}

	var (
		contentLen int
		totalLen   int
	)
	switch {
	case buf[0] == 0x78 && buf[1] == 0x78:
		contentLen = int(buf[2])
		totalLen = contentLen + 5
	case buf[0] == 0x79 && buf[1] == 0x79:
		contentLen = int(binary.BigEndian.Uint16(buf[2:4]))
		totalLen = contentLen + 6
	default:
		return nil, 0, protocol.ErrInvalidFrame
	}

	if contentLen < 5 {
		return nil, 0, protocol.ErrInvalidFrame
	}
	if d.maxBytes > 0 && totalLen > d.maxBytes {
		return nil, 0, protocol.ErrFrameTooLarge
	}
	if len(buf) < totalLen {
		return nil, 0, nil
	}
	if buf[totalLen-2] != 0x0D || buf[totalLen-1] != 0x0A {
		return nil, 0, protocol.ErrInvalidFrame
	}

	out := make([]byte, totalLen)
	copy(out, buf[:totalLen])
	return out, totalLen, nil
}

type decoder struct {
	tzOffset time.Duration
	nowFunc  func() time.Time
}

func (d *decoder) Decode(ctx context.Context, sess protocol.SessionAccessor, frame []byte) (protocol.DecodeResult, error) {
	if len(frame) < 10 {
		return protocol.DecodeResult{}, protocol.ErrInvalidFrame
	}

	var protoIdx int
	switch {
	case frame[0] == 0x78 && frame[1] == 0x78:
		protoIdx = 3
		if int(frame[2])+5 != len(frame) {
			return protocol.DecodeResult{}, protocol.ErrInvalidFrame
		}
	case frame[0] == 0x79 && frame[1] == 0x79:
		protoIdx = 4
		if int(binary.BigEndian.Uint16(frame[2:4]))+6 != len(frame) {
			return protocol.DecodeResult{}, protocol.ErrInvalidFrame
		}
	default:
		return protocol.DecodeResult{}, protocol.ErrInvalidFrame
	}
	if frame[len(frame)-2] != 0x0D || frame[len(frame)-1] != 0x0A {
		return protocol.DecodeResult{}, protocol.ErrInvalidFrame
	}

	// Verify CRC-16/X-25 over [length .. serial].
	wantCRC := binary.BigEndian.Uint16(frame[len(frame)-4 : len(frame)-2])
	gotCRC := binutil.CRC16ITU(frame[2 : len(frame)-4])
	if gotCRC != wantCRC {
		return protocol.DecodeResult{}, fmt.Errorf("%w: gt06 crc mismatch (got 0x%04X want 0x%04X)", protocol.ErrInvalidFrame, gotCRC, wantCRC)
	}

	protoNum := frame[protoIdx]
	payload := frame[protoIdx+1 : len(frame)-6]
	serial := binary.BigEndian.Uint16(frame[len(frame)-6 : len(frame)-4])
	now := d.nowFunc().UTC()

	switch protoNum {
	case protoLogin:
		return d.decodeLogin(ctx, sess, payload, serial)
	case protoHeartbeat:
		return d.decodeHeartbeat(sess, payload, serial)
	case protoLocation:
		return d.decodeLocation(sess, protoNum, payload, serial, now)
	case protoAlarm, protoAlarmExt:
		return d.decodeAlarm(sess, protoNum, payload, serial, now)
	case protoLocationExt, protoLocationA0:
		return d.decodeExtendedLocation(sess, protoNum, payload, serial, now)
	default:
		return protocol.DecodeResult{
			Response:      BuildAck(protoNum, serial),
			KeepAliveOnly: true,
		}, nil
	}
}

func (d *decoder) decodeLogin(ctx context.Context, sess protocol.SessionAccessor, payload []byte, serial uint16) (protocol.DecodeResult, error) {
	if len(payload) < 8 {
		return protocol.DecodeResult{}, fmt.Errorf("%w: gt06 login payload too short", protocol.ErrInvalidFrame)
	}
	digits, err := binutil.DecodeBCD(payload[:8])
	if err != nil {
		return protocol.DecodeResult{}, fmt.Errorf("%w: gt06 invalid login bcd: %v", protocol.ErrInvalidFrame, err)
	}
	imei := binutil.StripLeadingZeros(digits, 15)
	if _, err := sess.BindDevice(ctx, imei); err != nil {
		return protocol.DecodeResult{UniqueID: imei}, err
	}
	return protocol.DecodeResult{
		UniqueID:      imei,
		Response:      BuildAck(protoLogin, serial),
		KeepAliveOnly: true,
	}, nil
}

func (d *decoder) decodeHeartbeat(sess protocol.SessionAccessor, payload []byte, serial uint16) (protocol.DecodeResult, error) {
	if _, ok := sess.GetDevice(); !ok {
		return protocol.DecodeResult{}, fmt.Errorf("%w: gt06 heartbeat before login", protocol.ErrInvalidFrame)
	}
	if len(payload) >= 1 {
		acc := payload[0]&0x02 != 0
		sess.SetState(stateIgnitionKey, acc)
	}
	return protocol.DecodeResult{
		Response:      BuildAck(protoHeartbeat, serial),
		KeepAliveOnly: true,
	}, nil
}

func (d *decoder) decodeLocation(sess protocol.SessionAccessor, protoNum byte, payload []byte, serial uint16, now time.Time) (protocol.DecodeResult, error) {
	dev, ok := sess.GetDevice()
	if !ok {
		return protocol.DecodeResult{}, fmt.Errorf("%w: gt06 location before login", protocol.ErrInvalidFrame)
	}
	pos, rest, err := parseGPSBlock(payload, d.tzOffset, now)
	if err != nil {
		return protocol.DecodeResult{}, err
	}
	pos.OrganizationID = dev.OrganizationID
	pos.DeviceID = dev.ID
	pos.UniqueID = dev.UniqueID
	pos.Protocol = ProtocolName
	pos.RemoteIP = sess.RemoteIP()
	pos.ServerTime = now

	if ig, ok := sess.GetState(stateIgnitionKey); ok {
		if b, ok := ig.(bool); ok {
			binutil.SetBoundedAttr(pos.Attributes, "ignition", b, binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
		}
	}
	if len(rest) >= 8 {
		pos.Network = parseLBS(rest[:8])
	}

	return protocol.DecodeResult{
		UniqueID:  dev.UniqueID,
		Positions: []protocol.RawPosition{pos},
		Response:  BuildAck(protoNum, serial),
	}, nil
}

func (d *decoder) decodeAlarm(sess protocol.SessionAccessor, protoNum byte, payload []byte, serial uint16, now time.Time) (protocol.DecodeResult, error) {
	dev, ok := sess.GetDevice()
	if !ok {
		return protocol.DecodeResult{}, fmt.Errorf("%w: gt06 alarm before login", protocol.ErrInvalidFrame)
	}
	pos, rest, err := parseGPSBlock(payload, d.tzOffset, now)
	if err != nil {
		return protocol.DecodeResult{}, err
	}
	pos.OrganizationID = dev.OrganizationID
	pos.DeviceID = dev.ID
	pos.UniqueID = dev.UniqueID
	pos.Protocol = ProtocolName
	pos.RemoteIP = sess.RemoteIP()
	pos.ServerTime = now

	// Alarm layout after 18B GPS block: [lbsLen:1][lbs:8][terminalInfo:1][voltage:1][gsm:1][alarm:1][lang:1?]
	if len(rest) >= 1 {
		offset := 1
		if len(rest) >= offset+8 {
			pos.Network = parseLBS(rest[offset : offset+8])
			offset += 8
		}
		if len(rest) >= offset+3 {
			applyTerminalInfo(pos.Attributes, rest[offset], rest[offset+1], rest[offset+2])
			acc := rest[offset]&0x02 != 0
			sess.SetState(stateIgnitionKey, acc)
			offset += 3
		}
		if len(rest) >= offset+1 {
			if name := mapAlarm(rest[offset]); name != "" {
				binutil.SetBoundedAttr(pos.Attributes, "alarm", name, binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
			}
		}
	}

	return protocol.DecodeResult{
		UniqueID:  dev.UniqueID,
		Positions: []protocol.RawPosition{pos},
		Response:  BuildAck(protoNum, serial),
	}, nil
}

func (d *decoder) decodeExtendedLocation(sess protocol.SessionAccessor, protoNum byte, payload []byte, serial uint16, now time.Time) (protocol.DecodeResult, error) {
	dev, ok := sess.GetDevice()
	if !ok {
		return protocol.DecodeResult{}, fmt.Errorf("%w: gt06 extended location before login", protocol.ErrInvalidFrame)
	}
	pos, rest, err := parseGPSBlock(payload, d.tzOffset, now)
	if err != nil {
		return protocol.DecodeResult{}, err
	}
	pos.OrganizationID = dev.OrganizationID
	pos.DeviceID = dev.ID
	pos.UniqueID = dev.UniqueID
	pos.Protocol = ProtocolName
	pos.RemoteIP = sess.RemoteIP()
	pos.ServerTime = now

	offset := 0
	if len(rest) >= 8 {
		pos.Network = parseLBS(rest[:8])
		offset = 8
	}
	if len(rest) >= offset+1 {
		acc := rest[offset] == 0x01
		binutil.SetBoundedAttr(pos.Attributes, "ignition", acc, binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
		sess.SetState(stateIgnitionKey, acc)
		offset++
	}
	// Upload mode (1B) + optional real-time/re-upload byte (1B) + optional 4B mileage.
	if len(rest) >= offset+1 {
		binutil.SetBoundedAttr(pos.Attributes, "uploadMode", int(rest[offset]), binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
		offset++
	}
	if len(rest) >= offset+1 {
		offset++ // realtime flag
	}
	if len(rest) >= offset+4 {
		mileage := binary.BigEndian.Uint32(rest[offset : offset+4])
		binutil.SetBoundedAttr(pos.Attributes, "odometer", float64(mileage), binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
	}

	return protocol.DecodeResult{
		UniqueID:  dev.UniqueID,
		Positions: []protocol.RawPosition{pos},
		Response:  BuildAck(protoNum, serial),
	}, nil
}

func parseGPSBlock(payload []byte, tzOffset time.Duration, now time.Time) (protocol.RawPosition, []byte, error) {
	if len(payload) < 18 {
		return protocol.RawPosition{}, nil, fmt.Errorf("%w: gt06 gps block too short", protocol.ErrInvalidFrame)
	}
	year := 2000 + int(payload[0])
	month := time.Month(payload[1])
	day := int(payload[2])
	hour := int(payload[3])
	minute := int(payload[4])
	second := int(payload[5])
	if month < 1 || month > 12 || day < 1 || day > 31 || hour > 23 || minute > 59 || second > 59 {
		return protocol.RawPosition{}, nil, fmt.Errorf("%w: gt06 invalid datetime", protocol.ErrInvalidFrame)
	}
	fixTime := time.Date(year, month, day, hour, minute, second, 0, time.UTC).Add(-tzOffset)
	fixTime, timeValid := binutil.ValidateFixTime(fixTime, now)

	sat := int(payload[6] & 0x0F)
	rawLat := float64(binary.BigEndian.Uint32(payload[7:11])) / 1800000.0
	rawLon := float64(binary.BigEndian.Uint32(payload[11:15])) / 1800000.0
	speedKPH := float64(payload[15])
	cs := binary.BigEndian.Uint16(payload[16:18])

	course := geo.NormalizeCourse(float64(cs & 0x03FF))
	east := cs&0x0400 != 0
	north := cs&0x0800 != 0
	gpsValid := cs&0x1000 != 0

	if !east {
		rawLon = -rawLon
	}
	if !north {
		rawLat = -rawLat
	}
	if err := geo.ValidateLatLon(rawLat, rawLon); err != nil {
		return protocol.RawPosition{}, nil, fmt.Errorf("%w: gt06 %v", protocol.ErrInvalidFrame, err)
	}

	attrs := make(map[string]any)
	binutil.SetBoundedAttr(attrs, "sat", sat, binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)

	return protocol.RawPosition{
		DeviceTime: fixTime,
		FixTime:    fixTime,
		Valid:      gpsValid && timeValid,
		Latitude:   rawLat,
		Longitude:  rawLon,
		SpeedKPH:   speedKPH,
		Course:     course,
		Attributes: attrs,
	}, payload[18:], nil
}

func parseLBS(b []byte) map[string]any {
	mcc := binary.BigEndian.Uint16(b[0:2])
	mnc := b[2]
	lac := binary.BigEndian.Uint16(b[3:5])
	cid := uint32(b[5])<<16 | uint32(b[6])<<8 | uint32(b[7])
	return map[string]any{
		"mcc":     int(mcc),
		"mnc":     int(mnc),
		"lac":     int(lac),
		"cell_id": int(cid),
	}
}

func applyTerminalInfo(attrs map[string]any, termInfo, voltage, gsm byte) {
	binutil.SetBoundedAttr(attrs, "ignition", termInfo&0x02 != 0, binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
	binutil.SetBoundedAttr(attrs, "charge", termInfo&0x04 != 0, binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
	binutil.SetBoundedAttr(attrs, "blocked", termInfo&0x80 != 0, binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
	battPct := binutil.ClampFloat(float64(voltage)*100.0/6.0, 0, 100)
	binutil.SetBoundedAttr(attrs, "batteryLevel", battPct, binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
	binutil.SetBoundedAttr(attrs, "rssi", int(gsm), binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
}

func mapAlarm(code byte) string {
	switch code {
	case 0x01:
		return "sos"
	case 0x02:
		return "powerCut"
	case 0x03:
		return "vibration"
	case 0x04:
		return "geofenceEnter"
	case 0x05:
		return "geofenceExit"
	case 0x06:
		return "overspeed"
	default:
		return ""
	}
}
