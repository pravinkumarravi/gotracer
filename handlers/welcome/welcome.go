package welcome

import (
	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/authhttp"
	"app/repositories"
	"app/services"
)

func Show(r *web.Request) *web.Response {
	p, ok := authhttp.PrincipalFrom(r)
	if !ok {
		return inertia.Render("Welcome", inertia.Props{"laravelVersion": laravel.Version})
	}

	payload, err := repositories.NewDashboardRepo(db.From(r).Pool()).Load(r, p)
	if err != nil {
		return web.Fail(err)
	}

	cfg := services.From(r).Config
	mapStyleURL := "https://demotiles.maplibre.org/style.json"
	if cfg != nil && cfg.MapStyleURL != "" {
		mapStyleURL = cfg.MapStyleURL
	}

	return inertia.Render("Dashboard/Index", inertia.Props{
		"dashboard":      payload,
		"map_style_url":  mapStyleURL,
		"laravelVersion": laravel.Version,
	})
}
