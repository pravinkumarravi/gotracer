package geo

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
)

const earthRadiusMeters = 6371008.8

var uniqueIDPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{3,64}$`)

// ValidateLatLon verifies WGS84 latitude [-90, 90] and longitude [-180, 180].
func ValidateLatLon(lat, lon float64) error {
	if math.IsNaN(lat) || math.IsInf(lat, 0) || lat < -90 || lat > 90 {
		return fmt.Errorf("latitude out of range [-90, 90]: %v", lat)
	}
	if math.IsNaN(lon) || math.IsInf(lon, 0) || lon < -180 || lon > 180 {
		return fmt.Errorf("longitude out of range [-180, 180]: %v", lon)
	}
	return nil
}

// NormalizeCourse wraps any finite heading into [0, 360) degrees clockwise from North.
func NormalizeCourse(course float64) float64 {
	if math.IsNaN(course) || math.IsInf(course, 0) {
		return 0
	}
	c := math.Mod(course, 360)
	if c < 0 {
		c += 360
	}
	if c >= 360 {
		return 0
	}
	return c
}

// HaversineMeters returns the great-circle distance in meters between two WGS84 points.
func HaversineMeters(lat1, lon1, lat2, lon2 float64) float64 {
	toRad := math.Pi / 180.0
	dLat := (lat2 - lat1) * toRad
	dLon := (lon2 - lon1) * toRad
	rLat1 := lat1 * toRad
	rLat2 := lat2 * toRad

	sinLat := math.Sin(dLat / 2)
	sinLon := math.Sin(dLon / 2)
	a := sinLat*sinLat + math.Cos(rLat1)*math.Cos(rLat2)*sinLon*sinLon
	if a > 1 {
		a = 1
	}
	return 2 * earthRadiusMeters * math.Asin(math.Sqrt(a))
}

// ConvertSpeedFromKPH converts canonical km/h into the requested presentation unit.
func ConvertSpeedFromKPH(kph float64, unit string) float64 {
	switch strings.ToLower(strings.TrimSpace(unit)) {
	case "mph":
		return kph * 0.6213711922
	case "kn", "knots":
		return kph * 0.5399568035
	default:
		return kph
	}
}

// ConvertDistanceFromMeters converts canonical meters into the requested presentation unit.
func ConvertDistanceFromMeters(meters float64, unit string) float64 {
	switch strings.ToLower(strings.TrimSpace(unit)) {
	case "mi":
		return meters / 1609.344
	case "nmi":
		return meters / 1852.0
	default:
		return meters / 1000.0
	}
}

// ValidateUniqueID trims whitespace and validates tracker/driver identifier format.
func ValidateUniqueID(raw string) (string, error) {
	id := strings.TrimSpace(raw)
	if !uniqueIDPattern.MatchString(id) {
		return "", errors.New("unique_id must be 3-64 characters matching [A-Za-z0-9._:-]")
	}
	return id, nil
}
