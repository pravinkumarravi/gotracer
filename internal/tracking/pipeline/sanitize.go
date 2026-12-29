package pipeline

import (
	"math"
	"time"

	"app/internal/geo"
	"app/internal/tracking/protocol"
)

// Sanitize normalizes timestamps to UTC, validates coordinates, strips non-finite floats,
// and detects out-of-order historical replays relative to state.LastFixTime.
func Sanitize(raw protocol.RawPosition, state DeviceState, now time.Time, futureSkew time.Duration) (EnrichedPosition, error) {
	if err := geo.ValidateLatLon(raw.Latitude, raw.Longitude); err != nil {
		return EnrichedPosition{}, err
	}
	if futureSkew <= 0 {
		futureSkew = 24 * time.Hour
	}

	nowUTC := now.UTC()
	serverTime := raw.ServerTime.UTC()
	if serverTime.IsZero() {
		serverTime = nowUTC
	}
	fixTime := raw.FixTime.UTC()
	if fixTime.IsZero() {
		fixTime = serverTime
	}
	deviceTime := raw.DeviceTime.UTC()
	if deviceTime.IsZero() {
		deviceTime = fixTime
	}

	valid := raw.Valid
	if fixTime.After(nowUTC.Add(futureSkew)) || fixTime.Year() < 2000 {
		valid = false
	}

	speed := raw.SpeedKPH
	if math.IsNaN(speed) || math.IsInf(speed, 0) || speed < 0 {
		speed = 0
	}
	alt := raw.AltitudeM
	if math.IsNaN(alt) || math.IsInf(alt, 0) {
		alt = 0
	}
	course := geo.NormalizeCourse(raw.Course)

	var acc *float64
	if raw.AccuracyM != nil && !math.IsNaN(*raw.AccuracyM) && !math.IsInf(*raw.AccuracyM, 0) && *raw.AccuracyM >= 0 {
		v := *raw.AccuracyM
		acc = &v
	}

	attrs := make(map[string]any, len(raw.Attributes)+2)
	for k, v := range raw.Attributes {
		switch fv := v.(type) {
		case float64:
			if math.IsNaN(fv) || math.IsInf(fv, 0) {
				continue
			}
		case float32:
			if math.IsNaN(float64(fv)) || math.IsInf(float64(fv), 0) {
				continue
			}
		}
		attrs[k] = v
	}

	outOfOrder := !state.LastFixTime.IsZero() && fixTime.Before(state.LastFixTime)
	if outOfOrder {
		attrs["outOfOrder"] = true
	}

	return EnrichedPosition{
		OrganizationID:  raw.OrganizationID,
		DeviceID:        raw.DeviceID,
		UniqueID:        raw.UniqueID,
		Protocol:        raw.Protocol,
		ServerTime:      serverTime,
		DeviceTime:      deviceTime,
		FixTime:         fixTime,
		Valid:           valid,
		Latitude:        raw.Latitude,
		Longitude:       raw.Longitude,
		AltitudeM:       alt,
		SpeedKPH:        speed,
		Course:          course,
		AccuracyM:       acc,
		Network:         raw.Network,
		Attributes:      attrs,
		OutOfOrder:      outOfOrder,
		TotalDistanceM:  state.TotalDistanceM,
		EngineHoursMS:   state.EngineHoursMS,
		CurrentDriverID: state.CurrentDriverID,
	}, nil
}
