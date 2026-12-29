package osmand

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/internal/geo"
	"app/internal/tracking/protocol"
	"app/internal/tracking/protocol/binutil"
)

const ProtocolName = "osmand"

// Protocol implements the OsmAnd HTTP tracking protocol (classic query/form and Traccar Client JSON).
type Protocol struct {
	port          int
	maxBodyBytes  int
	requireSecret bool
	sharedSecret  string
	nowFunc       func() time.Time
}

// New constructs an OsmAnd HTTP protocol instance.
func New(port, maxBodyBytes int, requireSecret bool, sharedSecret string) *Protocol {
	return &Protocol{
		port:          port,
		maxBodyBytes:  maxBodyBytes,
		requireSecret: requireSecret,
		sharedSecret:  sharedSecret,
		nowFunc:       time.Now,
	}
}

func (p *Protocol) Name() string                           { return ProtocolName }
func (p *Protocol) Transport() protocol.Transport          { return protocol.TransportHTTP }
func (p *Protocol) Port() int                              { return p.port }
func (p *Protocol) MaxFrameBytes() int                     { return p.maxBodyBytes }
func (p *Protocol) NewFrameDecoder() protocol.FrameDecoder { return nil }
func (p *Protocol) NewDecoder() protocol.Decoder           { return nil }
func (p *Protocol) NewHTTPDecoder() protocol.HTTPDecoder   { return p }

func (p *Protocol) EncodeCommand(_ protocol.OutboundCommand) ([]byte, error) {
	return nil, protocol.ErrUnsupportedCommand
}

// DecodeHTTP parses classic OsmAnd query/form requests or modern Traccar Client JSON payloads.
func (p *Protocol) DecodeHTTP(ctx context.Context, sess protocol.SessionAccessor, req protocol.HTTPRequestData) (protocol.DecodeResult, error) {
	if p.requireSecret {
		got := headerValue(req.Headers, "X-OsmAnd-Secret")
		if got == "" {
			got = firstQuery(req.Query, "secret")
		}
		if len(got) != len(p.sharedSecret) || subtle.ConstantTimeCompare([]byte(got), []byte(p.sharedSecret)) != 1 {
			return protocol.DecodeResult{
				HTTPStatus:      http.StatusUnauthorized,
				HTTPContentType: "text/plain; charset=utf-8",
				Response:        []byte("Unauthorized"),
			}, fmt.Errorf("%w: invalid osmand secret", protocol.ErrInvalidFrame)
		}
	}

	now := p.nowFunc().UTC()
	var (
		uniqueID string
		pos      protocol.RawPosition
		err      error
	)

	ct := strings.ToLower(strings.TrimSpace(headerValue(req.Headers, "Content-Type")))
	if strings.Contains(ct, "application/json") || (len(req.Body) > 0 && req.Body[0] == '{' && firstQuery(req.Query, "id") == "" && firstQuery(req.Query, "deviceid") == "") {
		uniqueID, pos, err = decodeJSON(req.Body, now)
	} else {
		uniqueID, pos, err = decodeQueryOrForm(req.Query, req.Body, ct, now)
	}
	if err != nil {
		return protocol.DecodeResult{
			HTTPStatus:      http.StatusBadRequest,
			HTTPContentType: "text/plain; charset=utf-8",
			Response:        []byte("Bad Request"),
		}, err
	}

	validID, err := geo.ValidateUniqueID(uniqueID)
	if err != nil {
		return protocol.DecodeResult{
			HTTPStatus:      http.StatusBadRequest,
			HTTPContentType: "text/plain; charset=utf-8",
			Response:        []byte("Invalid device id"),
		}, fmt.Errorf("%w: %v", protocol.ErrInvalidFrame, err)
	}

	dev, err := sess.BindDevice(ctx, validID)
	if err != nil {
		return protocol.DecodeResult{
			UniqueID:        validID,
			HTTPStatus:      http.StatusNotFound,
			HTTPContentType: "text/plain; charset=utf-8",
			Response:        []byte("Unknown device"),
		}, err
	}

	pos.OrganizationID = dev.OrganizationID
	pos.DeviceID = dev.ID
	pos.UniqueID = dev.UniqueID
	pos.Protocol = ProtocolName
	pos.RemoteIP = req.RemoteIP
	pos.ServerTime = now

	return protocol.DecodeResult{
		UniqueID:        validID,
		Positions:       []protocol.RawPosition{pos},
		Response:        []byte("OK"),
		HTTPStatus:      http.StatusOK,
		HTTPContentType: "text/plain; charset=utf-8",
		EnqueueFirst:    true,
	}, nil
}

type jsonPayload struct {
	DeviceID string       `json:"device_id"`
	Location jsonLocation `json:"location"`
}

type jsonLocation struct {
	Timestamp string      `json:"timestamp"`
	Coords    jsonCoords  `json:"coords"`
	IsMoving  *bool       `json:"is_moving,omitempty"`
	Battery   jsonBattery `json:"battery,omitempty"`
}

type jsonCoords struct {
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
	Accuracy  *float64 `json:"accuracy,omitempty"`
	Speed     *float64 `json:"speed,omitempty"`
	Heading   *float64 `json:"heading,omitempty"`
	Altitude  *float64 `json:"altitude,omitempty"`
}

type jsonBattery struct {
	Level      *float64 `json:"level,omitempty"`
	IsCharging *bool    `json:"is_charging,omitempty"`
}

func decodeJSON(body []byte, now time.Time) (string, protocol.RawPosition, error) {
	if len(body) == 0 {
		return "", protocol.RawPosition{}, errors.New("empty json body")
	}
	var payload jsonPayload
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&payload); err != nil {
		return "", protocol.RawPosition{}, fmt.Errorf("%w: invalid json: %v", protocol.ErrInvalidFrame, err)
	}
	if payload.DeviceID == "" {
		return "", protocol.RawPosition{}, fmt.Errorf("%w: missing device_id", protocol.ErrInvalidFrame)
	}
	if payload.Location.Coords.Latitude == nil || payload.Location.Coords.Longitude == nil {
		return "", protocol.RawPosition{}, fmt.Errorf("%w: missing coordinates", protocol.ErrInvalidFrame)
	}

	lat := *payload.Location.Coords.Latitude
	lon := *payload.Location.Coords.Longitude
	if err := geo.ValidateLatLon(lat, lon); err != nil {
		return "", protocol.RawPosition{}, fmt.Errorf("%w: %v", protocol.ErrInvalidFrame, err)
	}

	fixTime := now
	if payload.Location.Timestamp != "" {
		parsed, err := parseTimestamp(payload.Location.Timestamp)
		if err != nil {
			return "", protocol.RawPosition{}, fmt.Errorf("%w: invalid timestamp", protocol.ErrInvalidFrame)
		}
		fixTime = parsed
	}
	fixTime, timeValid := binutil.ValidateFixTime(fixTime, now)

	var speedKPH float64
	if payload.Location.Coords.Speed != nil {
		rawSpeed := *payload.Location.Coords.Speed
		if !math.IsNaN(rawSpeed) && !math.IsInf(rawSpeed, 0) && rawSpeed > 0 {
			speedKPH = binutil.MPSToKPH(rawSpeed)
		}
	}

	var course float64
	if payload.Location.Coords.Heading != nil {
		course = geo.NormalizeCourse(*payload.Location.Coords.Heading)
	}

	var alt float64
	if payload.Location.Coords.Altitude != nil && isFinite(*payload.Location.Coords.Altitude) {
		alt = *payload.Location.Coords.Altitude
	}

	var accuracy *float64
	if payload.Location.Coords.Accuracy != nil && isFinite(*payload.Location.Coords.Accuracy) && *payload.Location.Coords.Accuracy >= 0 {
		v := *payload.Location.Coords.Accuracy
		accuracy = &v
	}

	attrs := make(map[string]any)
	if payload.Location.IsMoving != nil {
		binutil.SetBoundedAttr(attrs, "motion", *payload.Location.IsMoving, binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
	}
	if payload.Location.Battery.Level != nil && isFinite(*payload.Location.Battery.Level) {
		level := binutil.ClampFloat(*payload.Location.Battery.Level*100.0, 0, 100)
		binutil.SetBoundedAttr(attrs, "batteryLevel", level, binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
	}
	if payload.Location.Battery.IsCharging != nil {
		binutil.SetBoundedAttr(attrs, "charge", *payload.Location.Battery.IsCharging, binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
	}

	return payload.DeviceID, protocol.RawPosition{
		DeviceTime: fixTime,
		FixTime:    fixTime,
		Valid:      timeValid,
		Latitude:   lat,
		Longitude:  lon,
		AltitudeM:  alt,
		SpeedKPH:   speedKPH,
		Course:     course,
		AccuracyM:  accuracy,
		Attributes: attrs,
	}, nil
}

func decodeQueryOrForm(query map[string][]string, body []byte, contentType string, now time.Time) (string, protocol.RawPosition, error) {
	params := make(url.Values, len(query))
	for k, vals := range query {
		for _, v := range vals {
			params.Add(k, v)
		}
	}
	if len(body) > 0 && (strings.Contains(contentType, "application/x-www-form-urlencoded") || contentType == "") {
		if form, err := url.ParseQuery(string(body)); err == nil {
			for k, vals := range form {
				for _, v := range vals {
					params.Add(k, v)
				}
			}
		}
	}

	uniqueID := params.Get("id")
	if uniqueID == "" {
		uniqueID = params.Get("deviceid")
	}
	if uniqueID == "" {
		return "", protocol.RawPosition{}, fmt.Errorf("%w: missing device id", protocol.ErrInvalidFrame)
	}

	lat, err := parseFiniteFloat(params.Get("lat"))
	if err != nil {
		return "", protocol.RawPosition{}, fmt.Errorf("%w: invalid lat", protocol.ErrInvalidFrame)
	}
	lon, err := parseFiniteFloat(params.Get("lon"))
	if err != nil {
		return "", protocol.RawPosition{}, fmt.Errorf("%w: invalid lon", protocol.ErrInvalidFrame)
	}
	if err := geo.ValidateLatLon(lat, lon); err != nil {
		return "", protocol.RawPosition{}, fmt.Errorf("%w: %v", protocol.ErrInvalidFrame, err)
	}

	fixTime := now
	if rawTS := params.Get("timestamp"); rawTS != "" {
		parsed, tsErr := parseTimestamp(rawTS)
		if tsErr != nil {
			return "", protocol.RawPosition{}, fmt.Errorf("%w: invalid timestamp", protocol.ErrInvalidFrame)
		}
		fixTime = parsed
	}
	fixTime, timeValid := binutil.ValidateFixTime(fixTime, now)

	var speedKPH float64
	if rawSpeed := params.Get("speed"); rawSpeed != "" {
		kn, sErr := parseFiniteFloat(rawSpeed)
		if sErr == nil && kn > 0 {
			speedKPH = binutil.KnotsToKPH(kn)
		}
	}

	var course float64
	if rawCourse := params.Get("bearing"); rawCourse != "" {
		if c, cErr := parseFiniteFloat(rawCourse); cErr == nil {
			course = geo.NormalizeCourse(c)
		}
	} else if rawHeading := params.Get("heading"); rawHeading != "" {
		if c, cErr := parseFiniteFloat(rawHeading); cErr == nil {
			course = geo.NormalizeCourse(c)
		}
	}

	var alt float64
	if rawAlt := params.Get("altitude"); rawAlt != "" {
		if a, aErr := parseFiniteFloat(rawAlt); aErr == nil {
			alt = a
		}
	} else if rawAlt = params.Get("alt"); rawAlt != "" {
		if a, aErr := parseFiniteFloat(rawAlt); aErr == nil {
			alt = a
		}
	}

	var accuracy *float64
	if rawAcc := params.Get("accuracy"); rawAcc != "" {
		if a, aErr := parseFiniteFloat(rawAcc); aErr == nil && a >= 0 {
			accuracy = &a
		}
	}

	valid := timeValid
	if rawValid := params.Get("valid"); rawValid != "" {
		if b, bErr := strconv.ParseBool(rawValid); bErr == nil {
			valid = valid && b
		}
	}

	attrs := make(map[string]any)
	for k, vals := range params {
		if len(vals) == 0 {
			continue
		}
		v := vals[0]
		switch k {
		case "id", "deviceid", "lat", "lon", "timestamp", "speed", "bearing", "heading", "altitude", "alt", "accuracy", "valid", "secret":
			continue
		case "batt":
			if f, fErr := parseFiniteFloat(v); fErr == nil {
				binutil.SetBoundedAttr(attrs, "batteryLevel", binutil.ClampFloat(f, 0, 100), binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
			}
		case "charge", "motion", "ignition":
			if b, bErr := strconv.ParseBool(v); bErr == nil {
				binutil.SetBoundedAttr(attrs, k, b, binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
			}
		case "hdop", "odometer":
			if f, fErr := parseFiniteFloat(v); fErr == nil {
				binutil.SetBoundedAttr(attrs, k, f, binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
			}
		case "sat":
			if i, iErr := strconv.Atoi(v); iErr == nil {
				binutil.SetBoundedAttr(attrs, k, i, binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
			}
		default:
			binutil.SetBoundedAttr(attrs, k, v, binutil.DefaultMaxAttrs, binutil.DefaultMaxAttrStrBytes)
		}
	}

	return uniqueID, protocol.RawPosition{
		DeviceTime: fixTime,
		FixTime:    fixTime,
		Valid:      valid,
		Latitude:   lat,
		Longitude:  lon,
		AltitudeM:  alt,
		SpeedKPH:   speedKPH,
		Course:     course,
		AccuracyM:  accuracy,
		Attributes: attrs,
	}, nil
}

func headerValue(h http.Header, key string) string {
	if h == nil {
		return ""
	}
	if v := h.Get(key); v != "" {
		return v
	}
	for k, vals := range h {
		if strings.EqualFold(k, key) && len(vals) > 0 {
			return vals[0]
		}
	}
	return ""
}

func firstQuery(q map[string][]string, key string) string {
	if q == nil {
		return ""
	}
	vals := q[key]
	if len(vals) == 0 {
		return ""
	}
	return vals[0]
}

func parseTimestamp(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if f, err := strconv.ParseFloat(raw, 64); err == nil {
		if !isFinite(f) {
			return time.Time{}, errors.New("non-finite timestamp")
		}
		// Reject values outside int64 nanosecond-safe range.
		if f < -6.2e13 || f > 2.5e14 {
			return time.Time{}, errors.New("timestamp out of range")
		}
		if math.Abs(f) >= 1e12 {
			ms := int64(f)
			return time.UnixMilli(ms).UTC(), nil
		}
		sec := int64(f)
		nsec := int64((f - float64(sec)) * 1e9)
		return time.Unix(sec, nsec).UTC(), nil
	}
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UTC(), nil
	}
	return time.Time{}, errors.New("unrecognized timestamp format")
}

func parseFiniteFloat(raw string) (float64, error) {
	f, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || !isFinite(f) {
		return 0, errors.New("invalid float")
	}
	return f, nil
}

func isFinite(f float64) bool {
	return !math.IsNaN(f) && !math.IsInf(f, 0)
}
