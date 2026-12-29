package geo_test

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"app/internal/geo"
)

func f64(v float64) *float64 { return &v }

func TestValidateLatLon(t *testing.T) {
	assert.NoError(t, geo.ValidateLatLon(-90, -180))
	assert.NoError(t, geo.ValidateLatLon(0, 0))
	assert.NoError(t, geo.ValidateLatLon(90, 180))

	for _, bad := range [][2]float64{
		{90.001, 0},
		{-90.001, 0},
		{0, 180.001},
		{0, -180.001},
		{math.NaN(), 0},
		{0, math.Inf(1)},
		{math.Inf(-1), 0},
	} {
		assert.Error(t, geo.ValidateLatLon(bad[0], bad[1]))
	}
}

func TestNormalizeCourse(t *testing.T) {
	assert.Equal(t, 0.0, geo.NormalizeCourse(0))
	assert.Equal(t, 359.5, geo.NormalizeCourse(359.5))
	assert.Equal(t, 0.0, geo.NormalizeCourse(360))
	assert.Equal(t, 5.0, geo.NormalizeCourse(725))
	assert.Equal(t, 345.0, geo.NormalizeCourse(-15))
	assert.Equal(t, 0.0, geo.NormalizeCourse(math.NaN()))
	assert.Equal(t, 0.0, geo.NormalizeCourse(math.Inf(1)))
}

func TestHaversineAndConversions(t *testing.T) {
	assert.Equal(t, 0.0, geo.HaversineMeters(13.0827, 80.2707, 13.0827, 80.2707))
	dist := geo.HaversineMeters(13.0827, 80.2707, 12.9716, 77.5946)
	assert.InDelta(t, 290_000, dist, 5_000)

	assert.InDelta(t, 62.137, geo.ConvertSpeedFromKPH(100, "mph"), 0.01)
	assert.InDelta(t, 53.996, geo.ConvertSpeedFromKPH(100, "kn"), 0.01)
	assert.Equal(t, 100.0, geo.ConvertSpeedFromKPH(100, "kph"))

	assert.InDelta(t, 1.0, geo.ConvertDistanceFromMeters(1609.344, "mi"), 0.001)
	assert.InDelta(t, 1.0, geo.ConvertDistanceFromMeters(1852.0, "nmi"), 0.001)
	assert.InDelta(t, 1.5, geo.ConvertDistanceFromMeters(1500.0, "km"), 0.001)
}

func TestValidateUniqueID(t *testing.T) {
	id, err := geo.ValidateUniqueID("  860000000000001  ")
	require.NoError(t, err)
	assert.Equal(t, "860000000000001", id)

	_, err = geo.ValidateUniqueID("iphone_01:abc")
	require.NoError(t, err)

	for _, bad := range []string{"ab", "bad id", "id;DROP", strings.Repeat("a", 65)} {
		_, err = geo.ValidateUniqueID(bad)
		assert.Error(t, err, "expected %q to fail", bad)
	}
}

func TestParseAndValidateGeofence(t *testing.T) {
	circle, err := geo.ParseAndValidateGeofence("circle", []byte(`{"type":"Point","coordinates":[80.25,13.05]}`), f64(500))
	require.NoError(t, err)
	assert.Equal(t, geo.AreaCircle, circle.AreaType)
	require.NotNil(t, circle.RadiusM)
	assert.Equal(t, 500.0, *circle.RadiusM)

	poly, err := geo.ParseAndValidateGeofence("polygon", []byte(`{"type":"Polygon","coordinates":[[[80.2,13.0],[80.3,13.0],[80.3,13.1],[80.2,13.1],[80.2,13.0]]]}`), nil)
	require.NoError(t, err)
	assert.Equal(t, geo.AreaPolygon, poly.AreaType)
	assert.Nil(t, poly.RadiusM)

	line, err := geo.ParseAndValidateGeofence("linestring", []byte(`{"type":"LineString","coordinates":[[80.2,13.0],[80.3,13.1]]}`), f64(250))
	require.NoError(t, err)
	assert.Equal(t, geo.AreaLineString, line.AreaType)

	// Invalid cases
	_, err = geo.ParseAndValidateGeofence("polygon", []byte(`{"type":"Polygon","coordinates":[[[80.2,13.0],[80.3,13.0],[80.3,13.1],[80.2,13.1]]]}`), nil)
	assert.ErrorContains(t, err, "closed")

	_, err = geo.ParseAndValidateGeofence("polygon", []byte(`{"type":"Polygon","coordinates":[[[80.2,13.0],[80.3,13.0],[80.2,13.0]]]}`), nil)
	assert.ErrorContains(t, err, "at least 4")

	_, err = geo.ParseAndValidateGeofence("polygon", []byte(`{"type":"Polygon","coordinates":[[[80.2,13.0],[80.3,13.0],[80.3,13.1],[80.2,13.0]]]}`), f64(10))
	assert.ErrorContains(t, err, "must not specify radius_m")

	_, err = geo.ParseAndValidateGeofence("circle", []byte(`{"type":"Point","coordinates":[80.25,13.05]}`), nil)
	assert.Error(t, err)

	_, err = geo.ParseAndValidateGeofence("circle", []byte(`{"type":"Point","coordinates":[80.25,13.05]}`), f64(0))
	assert.Error(t, err)

	_, err = geo.ParseAndValidateGeofence("circle", []byte(`{"type":"Polygon","coordinates":[]}`), f64(100))
	assert.Error(t, err)

	// Over vertex limit
	pts := make([]string, 0, geo.MaxPolygonVertices+2)
	for i := range geo.MaxPolygonVertices + 1 {
		pts = append(pts, fmt.Sprintf("[80.%04d,13.0]", i))
	}
	pts = append(pts, pts[0])
	bigPoly := fmt.Sprintf(`{"type":"Polygon","coordinates":[[%s]]}`, strings.Join(pts, ","))
	_, err = geo.ParseAndValidateGeofence("polygon", []byte(bigPoly), nil)
	assert.ErrorContains(t, err, "exceeds max")

	// Oversized payload
	_, err = geo.ParseAndValidateGeofence("circle", make([]byte, 257*1024), f64(100))
	assert.ErrorContains(t, err, "256KB")
}
