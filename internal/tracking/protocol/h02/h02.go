package h02

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"app/internal/geo"
	"app/internal/tracking/protocol"
	"app/internal/tracking/protocol/binutil"
)

const (
	TCPProtocolName = "h02"
	UDPProtocolName = "h02-udp"

	binaryFrameLen = 32
)

// Protocol implements the H02 / SinoTrack protocol over TCP or UDP.
type Protocol struct {
	name          string
	transport     protocol.Transport
	port          int
	maxFrameBytes int
	ackEnabled    bool
	nowFunc       func() time.Time
}

// NewTCP constructs the H02 TCP protocol listener sharing port with NewUDP.
func NewTCP(port, maxFrameBytes int, ackEnabled bool) *Protocol {
	return &Protocol{
		name:          TCPProtocolName,
		transport:     protocol.TransportTCP,
		port:          port,
		maxFrameBytes: maxFrameBytes,
		ackEnabled:    ackEnabled,
		nowFunc:       time.Now,
	}
}

// NewUDP constructs the H02 UDP protocol listener sharing port with NewTCP.
func NewUDP(port, maxFrameBytes int, ackEnabled bool) *Protocol {
	return &Protocol{
		name:          UDPProtocolName,
		transport:     protocol.TransportUDP,
		port:          port,
		maxFrameBytes: maxFrameBytes,
		ackEnabled:    ackEnabled,
		nowFunc:       time.Now,
	}
}

func (p *Protocol) Name() string                  { return p.name }
func (p *Protocol) Transport() protocol.Transport { return p.transport }
func (p *Protocol) Port() int                     { return p.port }
func (p *Protocol) MaxFrameBytes() int            { return p.maxFrameBytes }
func (p *Protocol) NewFrameDecoder() protocol.FrameDecoder {
	return &FrameDecoder{maxBytes: p.maxFrameBytes}
}
func (p *Protocol) NewDecoder() protocol.Decoder {
	return &decoder{name: p.name, ackEnabled: p.ackEnabled, nowFunc: p.nowFunc}
}
func (p *Protocol) NewHTTPDecoder() protocol.HTTPDecoder { return nil }

func (p *Protocol) EncodeCommand(_ protocol.OutboundCommand) ([]byte, error) {
	return nil, protocol.ErrUnsupportedCommand
}

// FrameDecoder handles both ASCII (*...#) and fixed 32-byte binary ($) H02 frames.
type FrameDecoder struct {
	maxBytes int
}

// ExtractFrame extracts a complete H02 ASCII or 32-byte binary frame.
func (d *FrameDecoder) ExtractFrame(buf []byte) ([]byte, int, error) {
	if len(buf) == 0 {
		return nil, 0, nil
	}
	switch buf[0] {
	case '*':
		end := bytes.IndexByte(buf, '#')
		if end < 0 {
			if d.maxBytes > 0 && len(buf) > d.maxBytes {
				return nil, 0, protocol.ErrFrameTooLarge
			}
			return nil, 0, nil
		}
		frameLen := end + 1
		if d.maxBytes > 0 && frameLen > d.maxBytes {
			return nil, 0, protocol.ErrFrameTooLarge
		}
		out := make([]byte, frameLen)
		copy(out, buf[:frameLen])
		return out, frameLen, nil
	case '$':
		if len(buf) < binaryFrameLen {
			return nil, 0, nil
		}
		out := make([]byte, binaryFrameLen)
		copy(out, buf[:binaryFrameLen])
		return out, binaryFrameLen, nil
	default:
		return nil, 0, protocol.ErrInvalidFrame
	}
}

type decoder struct {
	name       string
	ackEnabled bool
	nowFunc    func() time.Time
}

func (d *decoder) Decode(ctx context.Context, sess protocol.SessionAccessor, frame []byte) (protocol.DecodeResult, error) {
	if len(frame) == 0 {
		return protocol.DecodeResult{}, protocol.ErrInvalidFrame
	}
	now := d.nowFunc().UTC()
	switch frame[0] {
	case '*':
		return d.decodeASCII(ctx, sess, frame, now)
	case '$':
		return d.decodeBinary(ctx, sess, frame, now)
	default:
		return protocol.DecodeResult{}, protocol.ErrInvalidFrame
	}
}

func (d *decoder) decodeASCII(ctx context.Context, sess protocol.SessionAccessor, frame []byte, now time.Time) (protocol.DecodeResult, error) {
	raw := strings.TrimSpace(string(frame))
	if !strings.HasPrefix(raw, "*") || !strings.HasSuffix(raw, "#") {
		return protocol.DecodeResult{}, protocol.ErrInvalidFrame
	}
	trimmed := strings.TrimSuffix(strings.TrimPrefix(raw, "*"), "#")
	fields := strings.Split(trimmed, ",")
	if len(fields) < 3 {
		return protocol.DecodeResult{}, fmt.Errorf("%w: h02 ascii frame too few fields", protocol.ErrInvalidFrame)
	}

	prefix := fields[0]
	uid, err := geo.ValidateUniqueID(fields[1])
	if err != nil {
		return protocol.DecodeResult{}, fmt.Errorf("%w: h02 %v", protocol.ErrInvalidFrame, err)
	}
	dev, err := sess.BindDevice(ctx, uid)
	if err != nil {
		return protocol.DecodeResult{UniqueID: uid}, err
	}

	msgType := strings.ToUpper(strings.TrimSpace(fields[2]))
	switch msgType {
	case "V4", "HTBT", "LINK", "NBR":
		res := protocol.DecodeResult{
			UniqueID:      uid,
			KeepAliveOnly: true,
		}
		if d.ackEnabled {
			ackPrefix := "HQ"
			if prefix != "" {
				ackPrefix = prefix
			}
			res.Response = []byte(fmt.Sprintf("*%s,%s,R12,%s#", ackPrefix, uid, now.Format("150405")))
		}
		return res, nil
	case "V1":
		if len(fields) < 13 {
			return protocol.DecodeResult{}, fmt.Errorf("%w: h02 V1 requires at least 13 fields", protocol.ErrInvalidFrame)
		}
		fixTime, err := parseH02DateTime(fields[3], fields[11])
		if err != nil {
			return protocol.DecodeResult{}, fmt.Errorf("%w: h02 %v", protocol.ErrInvalidFrame, err)
		}
		fixTime, timeValid := binutil.ValidateFixTime(fixTime, now)

		fixValid := strings.EqualFold(fields[4], "A")
		lat, err := parseDMM(fields[5], 2, fields[6], "N", "S")
		if err != nil {
			return protocol.DecodeResult{}, fmt.Errorf("%w: h02 lat: %v", protocol.ErrInvalidFrame, err)
		}
		lon, err := parseDMM(fields[7], 3, fields[8], "E", "W")
		if err != nil {
			return protocol.DecodeResult{}, fmt.Errorf("%w: h02 lon: %v", protocol.ErrInvalidFrame, err)
		}
		if err := geo.ValidateLatLon(lat, lon); err != nil {
			return protocol.DecodeResult{}, fmt.Errorf("%w: h02 %v", protocol.ErrInvalidFrame, err)
		}

		knots, err := strconv.ParseFloat(strings.TrimSpace(fields[9]), 64)
		if err != nil || knots < 0 {
			return protocol.DecodeResult{}, fmt.Errorf("%w: h02 invalid speed", protocol.ErrInvalidFrame)
		}
		speedKPH := binutil.KnotsToKPH(knots)

		courseRaw, err := strconv.ParseFloat(strings.TrimSpace(fields[10]), 64)
		if err != nil {
			return protocol.DecodeResult{}, fmt.Errorf("%w: h02 invalid course", protocol.ErrInvalidFrame)
		}
		course := geo.NormalizeCourse(courseRaw)

		attrs := make(map[string]any)
		statusHex := strings.TrimSpace(fields[12])
		if statusHex != "" {
			binutil.SetBoundedAttr(attrs, "statusHex", statusHex, binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
			if mask, pErr := strconv.ParseUint(statusHex, 16, 32); pErr == nil {
				// Common active-low ACC bit (bit 10 / 0x0400).
				binutil.SetBoundedAttr(attrs, "ignition", (mask&0x0400) == 0, binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
			}
		}

		return protocol.DecodeResult{
			UniqueID: uid,
			Positions: []protocol.RawPosition{{
				OrganizationID: dev.OrganizationID,
				DeviceID:       dev.ID,
				UniqueID:       dev.UniqueID,
				Protocol:       d.name,
				RemoteIP:       sess.RemoteIP(),
				ServerTime:     now,
				DeviceTime:     fixTime,
				FixTime:        fixTime,
				Valid:          fixValid && timeValid,
				Latitude:       lat,
				Longitude:      lon,
				SpeedKPH:       speedKPH,
				Course:         course,
				Attributes:     attrs,
			}},
		}, nil
	default:
		return protocol.DecodeResult{
			UniqueID:      uid,
			KeepAliveOnly: true,
		}, nil
	}
}

func (d *decoder) decodeBinary(ctx context.Context, sess protocol.SessionAccessor, frame []byte, now time.Time) (protocol.DecodeResult, error) {
	if len(frame) != binaryFrameLen || frame[0] != '$' {
		return protocol.DecodeResult{}, protocol.ErrInvalidFrame
	}

	uid, err := binutil.DecodeBCD(frame[1:6])
	if err != nil {
		return protocol.DecodeResult{}, fmt.Errorf("%w: h02 binary id: %v", protocol.ErrInvalidFrame, err)
	}
	hhmmss, err := binutil.DecodeBCD(frame[6:9])
	if err != nil {
		return protocol.DecodeResult{}, fmt.Errorf("%w: h02 binary time: %v", protocol.ErrInvalidFrame, err)
	}
	ddmmyy, err := binutil.DecodeBCD(frame[9:12])
	if err != nil {
		return protocol.DecodeResult{}, fmt.Errorf("%w: h02 binary date: %v", protocol.ErrInvalidFrame, err)
	}
	latBCD, err := binutil.DecodeBCD(frame[12:16])
	if err != nil {
		return protocol.DecodeResult{}, fmt.Errorf("%w: h02 binary lat: %v", protocol.ErrInvalidFrame, err)
	}
	battRaw := frame[16]
	lonBCD, err := binutil.DecodeBCDNibbles(frame[17:22], 9)
	if err != nil {
		return protocol.DecodeResult{}, fmt.Errorf("%w: h02 binary lon: %v", protocol.ErrInvalidFrame, err)
	}
	flags := frame[21] & 0x0F
	spdCourseBCD, err := binutil.DecodeBCD(frame[22:25])
	if err != nil {
		return protocol.DecodeResult{}, fmt.Errorf("%w: h02 binary speed/course: %v", protocol.ErrInvalidFrame, err)
	}

	fixTime, err := parseH02DateTime(hhmmss, ddmmyy)
	if err != nil {
		return protocol.DecodeResult{}, fmt.Errorf("%w: h02 binary %v", protocol.ErrInvalidFrame, err)
	}
	fixTime, timeValid := binutil.ValidateFixTime(fixTime, now)

	latDeg, _ := strconv.Atoi(latBCD[:2])
	latMinRaw, _ := strconv.Atoi(latBCD[2:])
	lat := float64(latDeg) + float64(latMinRaw)/10000.0/60.0
	if flags&0x04 == 0 {
		lat = -lat
	}

	lonDeg, _ := strconv.Atoi(lonBCD[:3])
	lonMinRaw, _ := strconv.Atoi(lonBCD[3:])
	lon := float64(lonDeg) + float64(lonMinRaw)/10000.0/60.0
	if flags&0x08 == 0 {
		lon = -lon
	}

	if err := geo.ValidateLatLon(lat, lon); err != nil {
		return protocol.DecodeResult{}, fmt.Errorf("%w: h02 binary %v", protocol.ErrInvalidFrame, err)
	}

	knots, _ := strconv.Atoi(spdCourseBCD[:3])
	courseInt, _ := strconv.Atoi(spdCourseBCD[3:6])
	speedKPH := binutil.KnotsToKPH(float64(knots))
	course := geo.NormalizeCourse(float64(courseInt))
	fixValid := flags&0x02 != 0

	dev, err := sess.BindDevice(ctx, uid)
	if err != nil {
		return protocol.DecodeResult{UniqueID: uid}, err
	}

	attrs := make(map[string]any)
	battPct := binutil.ClampFloat(float64(battRaw)*100.0/6.0, 0, 100)
	binutil.SetBoundedAttr(attrs, "batteryLevel", battPct, binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
	binutil.SetBoundedAttr(attrs, "statusHex", strings.ToUpper(hex.EncodeToString(frame[25:29])), binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)

	return protocol.DecodeResult{
		UniqueID: uid,
		Positions: []protocol.RawPosition{{
			OrganizationID: dev.OrganizationID,
			DeviceID:       dev.ID,
			UniqueID:       dev.UniqueID,
			Protocol:       d.name,
			RemoteIP:       sess.RemoteIP(),
			ServerTime:     now,
			DeviceTime:     fixTime,
			FixTime:        fixTime,
			Valid:          fixValid && timeValid,
			Latitude:       lat,
			Longitude:      lon,
			SpeedKPH:       speedKPH,
			Course:         course,
			Attributes:     attrs,
		}},
	}, nil
}

func parseH02DateTime(hhmmss, ddmmyy string) (time.Time, error) {
	if len(hhmmss) != 6 || len(ddmmyy) != 6 {
		return time.Time{}, fmt.Errorf("invalid datetime length")
	}
	hour, err := strconv.Atoi(hhmmss[0:2])
	if err != nil {
		return time.Time{}, err
	}
	minute, err := strconv.Atoi(hhmmss[2:4])
	if err != nil {
		return time.Time{}, err
	}
	sec, err := strconv.Atoi(hhmmss[4:6])
	if err != nil {
		return time.Time{}, err
	}
	day, err := strconv.Atoi(ddmmyy[0:2])
	if err != nil {
		return time.Time{}, err
	}
	month, err := strconv.Atoi(ddmmyy[2:4])
	if err != nil {
		return time.Time{}, err
	}
	year, err := strconv.Atoi(ddmmyy[4:6])
	if err != nil {
		return time.Time{}, err
	}
	if month < 1 || month > 12 || day < 1 || day > 31 || hour > 23 || minute > 59 || sec > 59 {
		return time.Time{}, fmt.Errorf("datetime out of range")
	}
	return time.Date(2000+year, time.Month(month), day, hour, minute, sec, 0, time.UTC), nil
}

func parseDMM(raw string, degDigits int, hemi, posHemi, negHemi string) (float64, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) <= degDigits+2 {
		return 0, fmt.Errorf("coordinate too short: %q", raw)
	}
	deg, err := strconv.ParseFloat(raw[:degDigits], 64)
	if err != nil {
		return 0, err
	}
	mins, err := strconv.ParseFloat(raw[degDigits:], 64)
	if err != nil {
		return 0, err
	}
	if mins < 0 || mins >= 60 {
		return 0, fmt.Errorf("minutes out of range: %v", mins)
	}
	val := deg + mins/60.0
	switch strings.ToUpper(strings.TrimSpace(hemi)) {
	case posHemi:
		return val, nil
	case negHemi:
		return -val, nil
	default:
		return 0, fmt.Errorf("invalid hemisphere %q", hemi)
	}
}
