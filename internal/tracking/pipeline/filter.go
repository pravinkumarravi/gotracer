package pipeline

import (
	"time"

	"app/internal/geo"
)

// FilterConfig controls noise suppression rules.
type FilterConfig struct {
	Enabled      bool
	Invalid      bool
	Zero         bool
	MaxSpeedKPH  float64
	MaxHDOP      float64
	MaxAccuracyM float64
	Duplicate    bool
	MinDistanceM float64
	MinPeriod    time.Duration
	SkipLimit    time.Duration
}

// ShouldFilter returns a non-empty FilterReason when pos should be dropped.
// Critical packets (alarm or ignition transition) and SkipLimit heartbeats bypass
// distance/period/duplicate throttling.
func ShouldFilter(cfg FilterConfig, pos EnrichedPosition, state DeviceState) FilterReason {
	if !cfg.Enabled {
		return FilterNone
	}
	if err := geo.ValidateLatLon(pos.Latitude, pos.Longitude); err != nil {
		return FilterInvalidGeo
	}
	if cfg.Zero && pos.Latitude == 0 && pos.Longitude == 0 {
		return FilterZeroCoords
	}
	if cfg.Invalid && !pos.Valid {
		return FilterInvalidFlag
	}
	if cfg.MaxSpeedKPH > 0 && pos.SpeedKPH > cfg.MaxSpeedKPH {
		return FilterMaxSpeed
	}
	if cfg.MaxHDOP > 0 {
		if hdop, ok := asFloat(pos.Attributes["hdop"]); ok && hdop > cfg.MaxHDOP {
			return FilterMaxHDOP
		}
	}
	if cfg.MaxAccuracyM > 0 && pos.AccuracyM != nil && *pos.AccuracyM > cfg.MaxAccuracyM {
		return FilterMaxAccuracy
	}

	// Never suppress out-of-order replays on distance/period — only exact duplicates.
	if state.LastFixTime.IsZero() {
		return FilterNone
	}

	if cfg.Duplicate &&
		pos.FixTime.Equal(state.LastFixTime) &&
		pos.Latitude == state.LastLat &&
		pos.Longitude == state.LastLon {
		return FilterDuplicate
	}

	if pos.OutOfOrder || hasCriticalAttribute(pos, state) {
		return FilterNone
	}

	elapsed := pos.FixTime.Sub(state.LastFixTime)
	if cfg.SkipLimit > 0 && elapsed >= cfg.SkipLimit {
		return FilterNone
	}

	if cfg.MinPeriod > 0 && elapsed >= 0 && elapsed < cfg.MinPeriod {
		return FilterMinPeriod
	}
	if cfg.MinDistanceM > 0 {
		dist := geo.HaversineMeters(state.LastLat, state.LastLon, pos.Latitude, pos.Longitude)
		if dist < cfg.MinDistanceM {
			return FilterMinDistance
		}
	}
	return FilterNone
}

func hasCriticalAttribute(pos EnrichedPosition, state DeviceState) bool {
	if alarm, ok := pos.Attributes["alarm"].(string); ok && alarm != "" {
		return true
	}
	if curIg, ok := asBool(pos.Attributes["ignition"]); ok {
		if state.Ignition == nil || *state.Ignition != curIg {
			return true
		}
	}
	return false
}

func asFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint64:
		return float64(x), true
	default:
		return 0, false
	}
}

func asBool(v any) (bool, bool) {
	b, ok := v.(bool)
	return b, ok
}
