package fleet

import (
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/authhttp"
	"app/models"
	"app/policies"
	"app/repositories"
	"app/services"
)

func Map(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	pool := db.From(r).Pool()
	cfg := services.From(r).Config

	devices, _, err := repositories.NewDeviceRepo(pool).ListVisible(r, p, repositories.DeviceFilter{Limit: 500})
	if err != nil {
		return web.Fail(err)
	}
	if devices == nil {
		devices = []models.DeviceWithLatestPosition{}
	}
	groups, _ := repositories.NewGroupRepo(pool).ListByOrg(r, p.OrgID)
	if groups == nil {
		groups = []models.Group{}
	}
	geofences, _ := repositories.NewGeofenceRepo(pool).ListByOrg(r, p.OrgID)
	if geofences == nil {
		geofences = []models.Geofence{}
	}

	var unackedCount int64
	recentEvents := []models.Event{}
	if policies.Can(p, policies.PermEventsRead) {
		_ = pool.QueryRowContext(r, `SELECT COUNT(*) FROM events WHERE organization_id = $1 AND acknowledged_at IS NULL`, p.OrgID).Scan(&unackedCount)
		if evs, _, qErr := repositories.NewEventRepo(pool).ListCursor(r, p, repositories.EventFilter{Limit: 20}); qErr == nil && evs != nil {
			recentEvents = evs
		}
	}

	return inertia.Render("Map/Index", inertia.Props{
		"devices":              devices,
		"groups":               groups,
		"geofences":            geofences,
		"unacked_events_count": unackedCount,
		"recent_events":        recentEvents,
		"map_style_url":        cfg.MapStyleURL,
	})
}
