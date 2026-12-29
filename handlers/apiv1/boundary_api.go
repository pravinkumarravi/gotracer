package apiv1

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/web"

	"app/authhttp"
	"app/internal/geo"
	"app/services"
)

func newBoundaryClient(r *web.Request) *geo.BoundaryClient {
	cfg := services.From(r).Config
	origin := ""
	ua := "TraccarGo/0.1 (geofence-studio)"
	timeout := 10 * time.Second
	if cfg != nil {
		origin = cfg.GeocoderURL
		if strings.TrimSpace(cfg.GeocoderUserAgent) != "" {
			ua = cfg.GeocoderUserAgent
		}
		if cfg.GeocoderTimeout > 0 && cfg.GeocoderTimeout > timeout {
			timeout = cfg.GeocoderTimeout
		}
	}
	return geo.NewBoundaryClient(origin, ua, timeout)
}

// SearchBoundaryGeofences proxies Nominatim boundary search so users can pick
// real area, city, district, or state polygons without CORS/CSP issues.
func SearchBoundaryGeofences(r *web.Request) *web.Response {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(q) < 2 {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "invalid_query", "Enter at least 2 characters to search.", nil)
	}
	results, err := newBoundaryClient(r).SearchBoundaries(r, q, 6)
	if err != nil {
		return authhttp.JSONError(r, http.StatusBadGateway, "boundary_lookup_failed", "Unable to fetch boundary polygons right now.", nil)
	}
	return web.JSON(map[string]any{"data": results})
}

// ReverseBoundaryGeofence looks up the administrative area, city, district, or
// state polygon containing the clicked map coordinate.
func ReverseBoundaryGeofence(r *web.Request) *web.Response {
	lat, errLat := strconv.ParseFloat(r.URL.Query().Get("lat"), 64)
	lon, errLon := strconv.ParseFloat(r.URL.Query().Get("lon"), 64)
	if errLat != nil || errLon != nil {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "invalid_coordinates", "Valid numeric lat and lon query params are required.", nil)
	}
	level := r.URL.Query().Get("level")
	result, err := newBoundaryClient(r).ReverseBoundary(r, lat, lon, level)
	if err != nil {
		return authhttp.JSONError(r, http.StatusNotFound, "boundary_not_found", "No administrative polygon found at this point for the selected level.", nil)
	}
	return web.JSON(map[string]any{"data": result})
}
