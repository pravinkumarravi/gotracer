package fleet

import (
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/authhttp"
	"app/models"
	"app/repositories"
)

func Alerts(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	repo := repositories.NewAlertsRepo(db.From(r).Pool(), nil)
	rules, err := repo.ListRules(r, p.OrgID)
	if err != nil {
		return web.Fail(err)
	}
	deliveries, err := repo.ListDeliveries(r, p.OrgID, 50)
	if err != nil {
		return web.Fail(err)
	}
	if rules == nil {
		rules = []models.NotificationRule{}
	}
	if deliveries == nil {
		deliveries = []models.NotificationDelivery{}
	}
	return inertia.Render("Alerts/Index", inertia.Props{
		"rules":      rules,
		"deliveries": deliveries,
	})
}
