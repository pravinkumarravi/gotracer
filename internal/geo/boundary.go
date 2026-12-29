package geo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultNominatimOrigin  = "https://nominatim.openstreetmap.org"
	maxBoundaryBodyBytes    = 8 * 1024 * 1024
	defaultMaxBoundaryVerts = 800
)

// BoundaryResult represents a normalized administrative boundary polygon ready
// to preview on MapLibre and persist into PostGIS as an area_type="polygon" geofence.
type BoundaryResult struct {
	Name        string          `json:"name"`
	DisplayName string          `json:"display_name"`
	Category    string          `json:"category"`
	Type        string          `json:"type"`
	AddressType string          `json:"addresstype"`
	Lat         float64         `json:"lat"`
	Lon         float64         `json:"lon"`
	BoundingBox [4]float64      `json:"bbox"` // [minLon, minLat, maxLon, maxLat]
	Geometry    json.RawMessage `json:"geometry"`
	VertexCount int             `json:"vertex_count"`
	Simplified  bool            `json:"simplified"`
}

// BoundaryClient queries a Nominatim-compatible server for administrative boundary GeoJSON.
type BoundaryClient struct {
	baseOrigin string
	userAgent  string
	client     *http.Client
}

// NewBoundaryClient constructs a bounded boundary lookup client.
func NewBoundaryClient(baseOrigin, userAgent string, timeout time.Duration) *BoundaryClient {
	origin := strings.TrimSpace(baseOrigin)
	if origin == "" {
		origin = defaultNominatimOrigin
	}
	if u, err := url.Parse(origin); err == nil && u.Scheme != "" && u.Host != "" {
		origin = u.Scheme + "://" + u.Host
	}
	ua := strings.TrimSpace(userAgent)
	if ua == "" || strings.Contains(strings.ToLower(ua), "example.com") {
		ua = "TraccarGo/0.1 (+https://github.com/pravinkumarravi/gotracer)"
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &BoundaryClient{
		baseOrigin: origin,
		userAgent:  ua,
		client:     &http.Client{Timeout: timeout},
	}
}

type nominatimPlace struct {
	Name        string          `json:"name"`
	DisplayName string          `json:"display_name"`
	Category    string          `json:"category"`
	Type        string          `json:"type"`
	AddressType string          `json:"addresstype"`
	Lat         string          `json:"lat"`
	Lon         string          `json:"lon"`
	BoundingBox []string        `json:"boundingbox"` // [south, north, west, east]
	GeoJSON     json.RawMessage `json:"geojson"`
}

// LevelToNominatimZoom converts a human boundary level into a Nominatim reverse zoom.
func LevelToNominatimZoom(level string) int {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "area", "suburb", "neighbourhood", "locality":
		return 14
	case "city", "town":
		return 10
	case "district", "county":
		return 8
	case "state", "province":
		return 5
	default:
		return 10
	}
}

// SearchBoundaries queries Nominatim for areas, cities, districts, or states with GeoJSON polygons.
func (c *BoundaryClient) SearchBoundaries(ctx context.Context, query string, limit int) ([]BoundaryResult, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, errors.New("search query is required")
	}
	if limit <= 0 || limit > 10 {
		limit = 6
	}
	u, err := url.Parse(c.baseOrigin + "/search")
	if err != nil {
		return nil, fmt.Errorf("parse search url: %w", err)
	}
	params := u.Query()
	params.Set("format", "jsonv2")
	params.Set("polygon_geojson", "1")
	params.Set("polygon_threshold", "0.002")
	params.Set("limit", strconv.Itoa(limit))
	params.Set("q", q)
	u.RawQuery = params.Encode()

	body, err := c.doGET(ctx, u.String())
	if err != nil {
		return nil, err
	}
	var places []nominatimPlace
	if err := json.Unmarshal(body, &places); err != nil {
		return nil, fmt.Errorf("decode boundary search json: %w", err)
	}

	results := make([]BoundaryResult, 0, len(places))
	for _, pl := range places {
		res, ok := placeToBoundary(pl, defaultMaxBoundaryVerts)
		if ok {
			results = append(results, res)
		}
	}
	return results, nil
}

// ReverseBoundary fetches the administrative polygon covering (lat, lon) at the requested level.
func (c *BoundaryClient) ReverseBoundary(ctx context.Context, lat, lon float64, level string) (*BoundaryResult, error) {
	if err := ValidateLatLon(lat, lon); err != nil {
		return nil, err
	}
	zoom := LevelToNominatimZoom(level)
	u, err := url.Parse(c.baseOrigin + "/reverse")
	if err != nil {
		return nil, fmt.Errorf("parse reverse url: %w", err)
	}
	params := u.Query()
	params.Set("format", "jsonv2")
	params.Set("polygon_geojson", "1")
	params.Set("polygon_threshold", "0.002")
	params.Set("zoom", strconv.Itoa(zoom))
	params.Set("lat", strconv.FormatFloat(lat, 'f', 6, 64))
	params.Set("lon", strconv.FormatFloat(lon, 'f', 6, 64))
	u.RawQuery = params.Encode()

	body, err := c.doGET(ctx, u.String())
	if err != nil {
		return nil, err
	}
	var pl nominatimPlace
	if err := json.Unmarshal(body, &pl); err != nil {
		return nil, fmt.Errorf("decode boundary reverse json: %w", err)
	}
	res, ok := placeToBoundary(pl, defaultMaxBoundaryVerts)
	if !ok {
		return nil, errors.New("no polygon boundary found at this location for the selected level")
	}
	return &res, nil
}

func (c *BoundaryClient) doGET(ctx context.Context, targetURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build boundary request: %w", err)
	}
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("boundary lookup failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("boundary provider returned status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBoundaryBodyBytes))
	if err != nil {
		return nil, fmt.Errorf("read boundary response: %w", err)
	}
	return body, nil
}

func placeToBoundary(pl nominatimPlace, maxVerts int) (BoundaryResult, bool) {
	if len(pl.GeoJSON) == 0 {
		return BoundaryResult{}, false
	}
	polyJSON, vertCount, simplified, err := NormalizeToPolygon(pl.GeoJSON, maxVerts)
	if err != nil {
		return BoundaryResult{}, false
	}
	lat, _ := strconv.ParseFloat(pl.Lat, 64)
	lon, _ := strconv.ParseFloat(pl.Lon, 64)
	var bbox [4]float64
	if len(pl.BoundingBox) == 4 {
		south, _ := strconv.ParseFloat(pl.BoundingBox[0], 64)
		north, _ := strconv.ParseFloat(pl.BoundingBox[1], 64)
		west, _ := strconv.ParseFloat(pl.BoundingBox[2], 64)
		east, _ := strconv.ParseFloat(pl.BoundingBox[3], 64)
		bbox = [4]float64{west, south, east, north}
	}
	name := strings.TrimSpace(pl.Name)
	if name == "" {
		if idx := strings.Index(pl.DisplayName, ","); idx > 0 {
			name = strings.TrimSpace(pl.DisplayName[:idx])
		} else {
			name = strings.TrimSpace(pl.DisplayName)
		}
	}
	return BoundaryResult{
		Name:        name,
		DisplayName: strings.TrimSpace(pl.DisplayName),
		Category:    pl.Category,
		Type:        pl.Type,
		AddressType: pl.AddressType,
		Lat:         lat,
		Lon:         lon,
		BoundingBox: bbox,
		Geometry:    polyJSON,
		VertexCount: vertCount,
		Simplified:  simplified,
	}, true
}

// NormalizeToPolygon converts a GeoJSON Polygon or MultiPolygon into a single closed,
// simplified Polygon ring containing at most maxVertices coordinates.
func NormalizeToPolygon(raw json.RawMessage, maxVertices int) (json.RawMessage, int, bool, error) {
	if maxVertices < 8 {
		maxVertices = defaultMaxBoundaryVerts
	}
	var head struct {
		Type        string          `json:"type"`
		Coordinates json.RawMessage `json:"coordinates"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return nil, 0, false, fmt.Errorf("parse geojson: %w", err)
	}

	var outer [][2]float64
	switch head.Type {
	case "Polygon":
		var rings [][][2]float64
		if err := json.Unmarshal(head.Coordinates, &rings); err != nil || len(rings) == 0 {
			return nil, 0, false, errors.New("invalid polygon coordinates")
		}
		outer = rings[0]
	case "MultiPolygon":
		var polys [][][][2]float64
		if err := json.Unmarshal(head.Coordinates, &polys); err != nil || len(polys) == 0 {
			return nil, 0, false, errors.New("invalid multipolygon coordinates")
		}
		bestArea := -1.0
		for _, poly := range polys {
			if len(poly) == 0 || len(poly[0]) < 4 {
				continue
			}
			a := math.Abs(ringArea(poly[0]))
			if a > bestArea {
				bestArea = a
				outer = poly[0]
			}
		}
	default:
		return nil, 0, false, fmt.Errorf("unsupported geometry type %q", head.Type)
	}

	outer = dedupeConsecutive(outer)
	if len(outer) < 4 {
		return nil, 0, false, errors.New("boundary polygon has fewer than 4 points")
	}
	if outer[0][0] != outer[len(outer)-1][0] || outer[0][1] != outer[len(outer)-1][1] {
		outer = append(outer, outer[0])
	}

	simplified := false
	if len(outer) > maxVertices {
		simplified = true
		open := outer[:len(outer)-1]
		eps := 0.0005
		for attempt := 0; attempt < 24 && len(outer) > maxVertices; attempt++ {
			cand := rdpSimplify(open, eps)
			if len(cand) >= 3 {
				cand = append(cand, cand[0])
				if len(cand) <= maxVertices {
					outer = cand
					break
				}
				outer = cand
			}
			eps *= 1.65
		}
		if len(outer) > maxVertices {
			outer = strideSampleClosed(outer, maxVertices)
		}
	}

	// Round coordinates to 6 decimals (~0.1m precision) to keep payloads compact.
	for i := range outer {
		outer[i][0] = math.Round(outer[i][0]*1e6) / 1e6
		outer[i][1] = math.Round(outer[i][1]*1e6) / 1e6
	}
	outer[len(outer)-1] = outer[0]

	b, err := json.Marshal(map[string]any{
		"type":        "Polygon",
		"coordinates": [][][2]float64{outer},
	})
	if err != nil {
		return nil, 0, false, err
	}
	return b, len(outer), simplified, nil
}

func ringArea(ring [][2]float64) float64 {
	sum := 0.0
	for i := 0; i < len(ring)-1; i++ {
		sum += ring[i][0]*ring[i+1][1] - ring[i+1][0]*ring[i][1]
	}
	return 0.5 * sum
}

func dedupeConsecutive(pts [][2]float64) [][2]float64 {
	if len(pts) == 0 {
		return nil
	}
	out := make([][2]float64, 0, len(pts))
	out = append(out, pts[0])
	for i := 1; i < len(pts); i++ {
		prev := out[len(out)-1]
		if pts[i][0] != prev[0] || pts[i][1] != prev[1] {
			out = append(out, pts[i])
		}
	}
	return out
}

func rdpSimplify(pts [][2]float64, epsilon float64) [][2]float64 {
	if len(pts) < 3 {
		return pts
	}
	maxDist := 0.0
	idx := 0
	end := len(pts) - 1
	for i := 1; i < end; i++ {
		d := perpDistance(pts[i], pts[0], pts[end])
		if d > maxDist {
			maxDist = d
			idx = i
		}
	}
	if maxDist > epsilon {
		left := rdpSimplify(pts[:idx+1], epsilon)
		right := rdpSimplify(pts[idx:], epsilon)
		out := make([][2]float64, 0, len(left)+len(right)-1)
		out = append(out, left[:len(left)-1]...)
		out = append(out, right...)
		return out
	}
	return [][2]float64{pts[0], pts[end]}
}

func perpDistance(p, a, b [2]float64) float64 {
	dx := b[0] - a[0]
	dy := b[1] - a[1]
	if dx == 0 && dy == 0 {
		return math.Hypot(p[0]-a[0], p[1]-a[1])
	}
	t := ((p[0]-a[0])*dx + (p[1]-a[1])*dy) / (dx*dx + dy*dy)
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return math.Hypot(p[0]-(a[0]+t*dx), p[1]-(a[1]+t*dy))
}

func strideSampleClosed(ring [][2]float64, maxVerts int) [][2]float64 {
	if maxVerts < 4 || len(ring) <= maxVerts {
		return ring
	}
	targetOpen := maxVerts - 1
	open := ring[:len(ring)-1]
	out := make([][2]float64, 0, maxVerts)
	step := float64(len(open)) / float64(targetOpen)
	for i := 0; i < targetOpen; i++ {
		idx := int(math.Floor(float64(i) * step))
		if idx >= len(open) {
			idx = len(open) - 1
		}
		out = append(out, open[idx])
	}
	out = append(out, out[0])
	return out
}
