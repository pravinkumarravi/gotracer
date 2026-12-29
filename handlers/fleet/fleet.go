package fleet

import (
	"strconv"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/authhttp"
	"app/repositories"
	"app/services"
)

func Devices(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	pool := db.From(r).Pool()
	devices, total, err := repositories.NewDeviceRepo(pool).ListVisible(r, p, repositories.DeviceFilter{
		Query:  r.URL.Query().Get("q"),
		Status: r.URL.Query().Get("status"),
		Limit:  100,
	})
	if err != nil {
		return web.Fail(err)
	}
	groups, _ := repositories.NewGroupRepo(pool).ListByOrg(r, p.OrgID)
	return inertia.Render("Devices/Index", inertia.Props{
		"devices": devices,
		"total":   total,
		"groups":  groups,
		"filters": map[string]string{
			"q":      r.URL.Query().Get("q"),
			"status": r.URL.Query().Get("status"),
		},
	})
}

func Geofences(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	items, err := repositories.NewGeofenceRepo(db.From(r).Pool()).ListByOrg(r, p.OrgID)
	if err != nil {
		return web.Fail(err)
	}
	cfg := services.From(r).Config
	mapStyleURL := "https://demotiles.maplibre.org/style.json"
	if cfg != nil && cfg.MapStyleURL != "" {
		mapStyleURL = cfg.MapStyleURL
	}
	return inertia.Render("Geofences/Index", inertia.Props{
		"geofences":     items,
		"map_style_url": mapStyleURL,
	})
}

func Drivers(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	items, err := repositories.NewDriverRepo(db.From(r).Pool()).ListByOrg(r, p.OrgID)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Drivers/Index", inertia.Props{
		"drivers": items,
	})
}

func Maintenances(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	items, err := repositories.NewMaintenanceRepo(db.From(r).Pool()).ListByOrg(r, p.OrgID)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Maintenances/Index", inertia.Props{
		"maintenances": items,
	})
}

func Events(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	unacked, _ := strconv.ParseBool(r.URL.Query().Get("unacked_only"))
	cur, _ := repositories.DecodeCursor(r.URL.Query().Get("cursor"))
	items, next, err := repositories.NewEventRepo(db.From(r).Pool()).ListCursor(r, p, repositories.EventFilter{
		Type:        r.URL.Query().Get("type"),
		UnackedOnly: unacked,
		Cursor:      cur,
		Limit:       50,
	})
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Events/Index", inertia.Props{
		"events":     items,
		"nextCursor": next,
	})
}
