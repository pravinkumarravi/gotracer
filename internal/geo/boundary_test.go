package geo_test

import (
	"encoding/json"
	"math"
	"testing"

	"app/internal/geo"
)

func TestNormalizeToPolygon_MultiPolygonPicksLargest(t *testing.T) {
	raw := json.RawMessage(`{
		"type": "MultiPolygon",
		"coordinates": [
			[[[0,0],[0.1,0],[0.1,0.1],[0,0.1],[0,0]]],
			[[[80,13],[81,13],[81,14],[80,14],[80,13]]]
		]
	}`)

	out, count, simplified, err := geo.NormalizeToPolygon(raw, 800)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if simplified {
		t.Fatalf("expected not simplified")
	}
	if count != 5 {
		t.Fatalf("expected 5 vertices, got %d", count)
	}
	var parsed struct {
		Type        string         `json:"type"`
		Coordinates [][][2]float64 `json:"coordinates"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		t.Fatalf("decode output: %v", err)
	}
	if parsed.Type != "Polygon" {
		t.Fatalf("expected Polygon, got %s", parsed.Type)
	}
	if parsed.Coordinates[0][0][0] != 80 {
		t.Fatalf("expected largest polygon starting at lon 80, got %v", parsed.Coordinates[0][0])
	}
}

func TestNormalizeToPolygon_SimplifiesLargeRing(t *testing.T) {
	const n = 2000
	ring := make([][2]float64, 0, n+1)
	for i := 0; i < n; i++ {
		ang := 2 * math.Pi * float64(i) / float64(n)
		ring = append(ring, [2]float64{80.25 + 0.1*math.Cos(ang), 13.05 + 0.1*math.Sin(ang)})
	}
	ring = append(ring, ring[0])
	raw, _ := json.Marshal(map[string]any{"type": "Polygon", "coordinates": [][][2]float64{ring}})

	out, count, simplified, err := geo.NormalizeToPolygon(raw, 400)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !simplified {
		t.Fatalf("expected simplified=true")
	}
	if count > 400 || count < 4 {
		t.Fatalf("expected 4 <= count <= 400, got %d", count)
	}
	if _, err := geo.ParseAndValidateGeofence("polygon", out, nil); err != nil {
		t.Fatalf("simplified polygon failed geofence validation: %v", err)
	}
}

func TestLevelToNominatimZoom(t *testing.T) {
	if got := geo.LevelToNominatimZoom("area"); got != 14 {
		t.Fatalf("area zoom=%d", got)
	}
	if got := geo.LevelToNominatimZoom("district"); got != 8 {
		t.Fatalf("district zoom=%d", got)
	}
	if got := geo.LevelToNominatimZoom("state"); got != 5 {
		t.Fatalf("state zoom=%d", got)
	}
}
