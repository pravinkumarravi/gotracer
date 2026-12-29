package fleet

import (
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/authhttp"
	"app/models"
	"app/repositories"
)

func Reports(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	devices, _, err := repositories.NewDeviceRepo(db.From(r).Pool()).ListVisible(r, p, repositories.DeviceFilter{Limit: 200})
	if err != nil {
		return web.Fail(err)
	}
	if devices == nil {
		devices = []models.DeviceWithLatestPosition{}
	}
	return inertia.Render("Reports/Index", inertia.Props{
		"devices": devices,
	})
}

func Commands(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	pool := db.From(r).Pool()
	devices, _, err := repositories.NewDeviceRepo(pool).ListVisible(r, p, repositories.DeviceFilter{Limit: 200})
	if err != nil {
		return web.Fail(err)
	}
	if devices == nil {
		devices = []models.DeviceWithLatestPosition{}
	}
	items, err := repositories.NewCommandRepo(pool).ListByOrg(r, p.OrgID, 100)
	if err != nil {
		return web.Fail(err)
	}
	if items == nil {
		items = []models.Command{}
	}
	return inertia.Render("Commands/Index", inertia.Props{
		"devices":  devices,
		"commands": items,
	})
}
