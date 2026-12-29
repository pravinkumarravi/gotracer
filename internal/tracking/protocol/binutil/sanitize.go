package binutil

import (
	"math"
	"time"
)

const (
	// DefaultMaxAttrs caps custom attribute keys per decoded position to limit JSONB bloat.
	DefaultMaxAttrs = 64
	// DefaultMaxAttrStrBytes caps string attribute lengths in bytes.
	DefaultMaxAttrStrBytes = 128

	knotsToKPHFactor = 1.852
	mpsToKPHFactor   = 3.6
)

var minValidFixTime = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

// ValidateFixTime normalizes fixTime to UTC and returns ok=true only when it falls
// between 2000-01-01T00:00:00Z and now.UTC()+24h.
func ValidateFixTime(fixTime, now time.Time) (time.Time, bool) {
	ft := fixTime.UTC()
	maxValid := now.UTC().Add(24 * time.Hour)
	if ft.Before(minValidFixTime) || ft.After(maxValid) {
		return ft, false
	}
	return ft, true
}

// SetBoundedAttr stores key->val in attrs while enforcing key count, string byte limits,
// and rejecting NaN/Inf floats so JSON marshaling never fails.
func SetBoundedAttr(attrs map[string]any, key string, val any, maxKeys, maxStrBytes int) {
	if attrs == nil || key == "" {
		return
	}
	if maxKeys <= 0 {
		maxKeys = DefaultMaxAttrs
	}
	if maxStrBytes <= 0 {
		maxStrBytes = DefaultMaxAttrStrBytes
	}
	if _, exists := attrs[key]; !exists && len(attrs) >= maxKeys {
		return
	}

	switch v := val.(type) {
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return
		}
		attrs[key] = v
	case float32:
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return
		}
		attrs[key] = f
	case string:
		if len(v) > maxStrBytes {
			v = v[:maxStrBytes]
		}
		attrs[key] = v
	default:
		attrs[key] = val
	}
}

// KnotsToKPH converts knots to canonical km/h.
func KnotsToKPH(knots float64) float64 {
	return knots * knotsToKPHFactor
}

// MPSToKPH converts meters per second to canonical km/h.
func MPSToKPH(mps float64) float64 {
	return mps * mpsToKPHFactor
}

// ClampFloat clamps val into [minVal, maxVal], returning minVal for NaN.
func ClampFloat(val, minVal, maxVal float64) float64 {
	if math.IsNaN(val) {
		return minVal
	}
	if val < minVal {
		return minVal
	}
	if val > maxVal {
		return maxVal
	}
	return val
}
