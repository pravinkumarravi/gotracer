package apiv1

import (
	"encoding/json"
	"math"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/authhttp"
	"app/models"
	"app/policies"
	"app/repositories"
	"app/services"
)

type geoJSONFeature struct {
	Type       string         `json:"type"`
	ID         string         `json:"id"`
	Geometry   any            `json:"geometry"`
	Properties map[string]any `json:"properties"`
}

type geoJSONFeatureCollection struct {
	Type     string           `json:"type"`
	Features []geoJSONFeature `json:"features"`
}

func circleToPolygonCoords(lon, lat, radiusM float64, steps int) [][][]float64 {
	if steps < 16 {
		steps = 64
	}
	const earthR = 6371008.8
	angDist := radiusM / earthR
	latRad := lat * math.Pi / 180.0
	lonRad := lon * math.Pi / 180.0
	ring := make([][]float64, 0, steps+1)
	for i := 0; i <= steps; i++ {
		bearing := 2.0 * math.Pi * float64(i) / float64(steps)
		pLat := math.Asin(math.Sin(latRad)*math.Cos(angDist) + math.Cos(latRad)*math.Sin(angDist)*math.Cos(bearing))
		pLon := lonRad + math.Atan2(
			math.Sin(bearing)*math.Sin(angDist)*math.Cos(latRad),
			math.Cos(angDist)-math.Sin(latRad)*math.Sin(pLat),
		)
		ring = append(ring, []float64{pLon * 180.0 / math.Pi, pLat * 180.0 / math.Pi})
	}
	return [][][]float64{ring}
}

func geofencesToCollection(items []models.Geofence) geoJSONFeatureCollection {
	features := make([]geoJSONFeature, 0, len(items))
	for _, gf := range items {
		var geom map[string]any
		if len(gf.Geometry) > 0 {
			_ = json.Unmarshal(gf.Geometry, &geom)
		}
		if gf.AreaType == "circle" && gf.RadiusM != nil && geom != nil {
			if rawCoords, ok := geom["coordinates"].([]any); ok && len(rawCoords) == 2 {
				lon, okLon := rawCoords[0].(float64)
				lat, okLat := rawCoords[1].(float64)
				if okLon && okLat {
					geom = map[string]any{
						"type":        "Polygon",
						"coordinates": circleToPolygonCoords(lon, lat, *gf.RadiusM, 64),
					}
				}
			}
		}
		features = append(features, geoJSONFeature{
			Type:     "Feature",
			ID:       gf.ID.String(),
			Geometry: geom,
			Properties: map[string]any{
				"id":          gf.ID.String(),
				"name":        gf.Name,
				"description": gf.Description,
				"area_type":   gf.AreaType,
				"radius_m":    gf.RadiusM,
			},
		})
	}
	return geoJSONFeatureCollection{
		Type:     "FeatureCollection",
		Features: features,
	}
}

// GeofencesGeoJSON returns org-scoped geofences as an RFC 7946 FeatureCollection.
func GeofencesGeoJSON(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	items, err := repositories.NewGeofenceRepo(db.From(r).Pool()).ListByOrg(r, p.OrgID)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.JSON(geofencesToCollection(items))
}

// MapBootstrap returns initial RBAC-scoped devices, latest positions, geofences GeoJSON,
// unacknowledged alert summary, and map style configuration.
func MapBootstrap(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	pool := db.From(r).Pool()
	cfg := services.From(r).Config

	devices, _, err := repositories.NewDeviceRepo(pool).ListVisible(r, p, repositories.DeviceFilter{Limit: 500})
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	if devices == nil {
		devices = []models.DeviceWithLatestPosition{}
	}

	groups, err := repositories.NewGroupRepo(pool).ListByOrg(r, p.OrgID)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	if groups == nil {
		groups = []models.Group{}
	}

	gfs, err := repositories.NewGeofenceRepo(pool).ListByOrg(r, p.OrgID)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}

	var unackedCount int64
	recentEvents := []models.Event{}
	if policies.Can(p, policies.PermEventsRead) {
		_ = pool.QueryRowContext(r, `
			SELECT COUNT(*) FROM events WHERE organization_id = $1 AND acknowledged_at IS NULL
		`, p.OrgID).Scan(&unackedCount)
		evRows, _, qErr := repositories.NewEventRepo(pool).ListCursor(r, p, repositories.EventFilter{Limit: 20})
		if qErr == nil && evRows != nil {
			recentEvents = evRows
		}
	}

	return web.JSON(map[string]any{
		"devices":              devices,
		"groups":               groups,
		"geofences":            geofencesToCollection(gfs),
		"unacked_events_count": unackedCount,
		"recent_events":        recentEvents,
		"map_style_url":        cfg.MapStyleURL,
		"server_time":          time.Now().UTC().Format(time.RFC3339),
	})
}

// MapSnapshotDelta returns a lightweight polling/fallback snapshot of visible device positions
// and unacknowledged alert counts (used when Reverb WebSocket is reconnecting or degraded).
func MapSnapshotDelta(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	pool := db.From(r).Pool()
	devices, _, err := repositories.NewDeviceRepo(pool).ListVisible(r, p, repositories.DeviceFilter{Limit: 500})
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	var unacked int64
	if policies.Can(p, policies.PermEventsRead) {
		_ = pool.QueryRowContext(r, `
			SELECT COUNT(*) FROM events WHERE organization_id = $1 AND acknowledged_at IS NULL
		`, p.OrgID).Scan(&unacked)
	}
	resp := web.JSON(map[string]any{
		"devices":              devices,
		"unacked_events_count": unacked,
		"server_time":          time.Now().UTC().Format(time.RFC3339),
	})
	return resp.WithHeader("Cache-Control", "no-store, max-age=0")
}
