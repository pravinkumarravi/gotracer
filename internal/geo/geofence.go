package geo

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
)

const (
	MaxPolygonVertices   = 1000
	MaxLineVertices      = 1000
	MaxCircleRadiusM     = 1_000_000.0
	MaxLineBufferRadiusM = 50_000.0
	maxGeoJSONBytes      = 256 * 1024
)

type AreaType string

const (
	AreaCircle     AreaType = "circle"
	AreaPolygon    AreaType = "polygon"
	AreaLineString AreaType = "linestring"
)

// ValidatedGeofence holds canonical GeoJSON ready for ST_SetSRID(ST_GeomFromGeoJSON($1), 4326).
type ValidatedGeofence struct {
	AreaType      AreaType
	CanonicalJSON string
	RadiusM       *float64
}

type rawGeometry struct {
	Type        string          `json:"type"`
	Coordinates json.RawMessage `json:"coordinates"`
}

// ParseAndValidateGeofence strictly validates GeoJSON geometry and radius rules.
// PostGIS ST_IsValid provides additional topological validation on write.
func ParseAndValidateGeofence(areaType string, geoJSON []byte, radiusM *float64) (ValidatedGeofence, error) {
	if len(geoJSON) == 0 || len(geoJSON) > maxGeoJSONBytes {
		return ValidatedGeofence{}, errors.New("geojson payload missing or exceeds 256KB")
	}

	var raw rawGeometry
	if err := json.Unmarshal(geoJSON, &raw); err != nil {
		return ValidatedGeofence{}, fmt.Errorf("invalid geojson syntax: %w", err)
	}

	switch AreaType(areaType) {
	case AreaCircle:
		if raw.Type != "Point" {
			return ValidatedGeofence{}, errors.New("circle geofence requires GeoJSON type Point")
		}
		if radiusM == nil || math.IsNaN(*radiusM) || math.IsInf(*radiusM, 0) || *radiusM < 1 || *radiusM > MaxCircleRadiusM {
			return ValidatedGeofence{}, fmt.Errorf("circle radius_m must be between 1 and %.0f", MaxCircleRadiusM)
		}
		var pt [2]float64
		if err := json.Unmarshal(raw.Coordinates, &pt); err != nil {
			return ValidatedGeofence{}, errors.New("invalid Point coordinates [lon, lat]")
		}
		if err := ValidateLatLon(pt[1], pt[0]); err != nil {
			return ValidatedGeofence{}, err
		}
		canon, _ := json.Marshal(map[string]any{"type": "Point", "coordinates": pt})
		r := *radiusM
		return ValidatedGeofence{AreaType: AreaCircle, CanonicalJSON: string(canon), RadiusM: &r}, nil

	case AreaPolygon:
		if raw.Type != "Polygon" {
			return ValidatedGeofence{}, errors.New("polygon geofence requires GeoJSON type Polygon")
		}
		if radiusM != nil {
			return ValidatedGeofence{}, errors.New("polygon geofence must not specify radius_m")
		}
		var rings [][][2]float64
		if err := json.Unmarshal(raw.Coordinates, &rings); err != nil || len(rings) == 0 {
			return ValidatedGeofence{}, errors.New("invalid Polygon coordinates [[[lon, lat], ...]]")
		}
		total := 0
		for ri, ring := range rings {
			if len(ring) < 4 {
				return ValidatedGeofence{}, fmt.Errorf("polygon ring %d must contain at least 4 coordinates", ri)
			}
			total += len(ring)
			if total > MaxPolygonVertices {
				return ValidatedGeofence{}, fmt.Errorf("polygon exceeds max %d vertices", MaxPolygonVertices)
			}
			for _, pt := range ring {
				if err := ValidateLatLon(pt[1], pt[0]); err != nil {
					return ValidatedGeofence{}, fmt.Errorf("ring %d: %w", ri, err)
				}
			}
			first, last := ring[0], ring[len(ring)-1]
			if first[0] != last[0] || first[1] != last[1] {
				return ValidatedGeofence{}, fmt.Errorf("polygon ring %d must be closed (first coordinate equals last)", ri)
			}
		}
		canon, _ := json.Marshal(map[string]any{"type": "Polygon", "coordinates": rings})
		return ValidatedGeofence{AreaType: AreaPolygon, CanonicalJSON: string(canon)}, nil

	case AreaLineString:
		if raw.Type != "LineString" {
			return ValidatedGeofence{}, errors.New("linestring geofence requires GeoJSON type LineString")
		}
		if radiusM == nil || math.IsNaN(*radiusM) || math.IsInf(*radiusM, 0) || *radiusM < 1 || *radiusM > MaxLineBufferRadiusM {
			return ValidatedGeofence{}, fmt.Errorf("linestring buffer radius_m must be between 1 and %.0f", MaxLineBufferRadiusM)
		}
		var pts [][2]float64
		if err := json.Unmarshal(raw.Coordinates, &pts); err != nil || len(pts) < 2 {
			return ValidatedGeofence{}, errors.New("linestring requires at least 2 coordinates")
		}
		if len(pts) > MaxLineVertices {
			return ValidatedGeofence{}, fmt.Errorf("linestring exceeds max %d vertices", MaxLineVertices)
		}
		for _, pt := range pts {
			if err := ValidateLatLon(pt[1], pt[0]); err != nil {
				return ValidatedGeofence{}, err
			}
		}
		canon, _ := json.Marshal(map[string]any{"type": "LineString", "coordinates": pts})
		r := *radiusM
		return ValidatedGeofence{AreaType: AreaLineString, CanonicalJSON: string(canon), RadiusM: &r}, nil

	default:
		return ValidatedGeofence{}, fmt.Errorf("unsupported geofence area_type %q", areaType)
	}
}
