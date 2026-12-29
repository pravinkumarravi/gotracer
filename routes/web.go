package routes

import (
	"context"
	"net/http"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/redis"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/authhttp"
	"app/handlers/admin"
	authhandler "app/handlers/auth"
	"app/handlers/fleet"
	"app/handlers/settings"
	"app/handlers/welcome"
	"app/internal/health"
	"app/internal/metrics"
	"app/policies"
	"app/services"
)

func Web(route *routing.Router, _ *config.Config) {
	route.Get("/", welcome.Show)

	guest := route.Middleware(authhttp.RequireGuest{})
	guest.Get("/login", authhandler.ShowLogin)
	guest.Post("/login", authhandler.Login)
	guest.Get("/register", authhandler.ShowRegister)
	guest.Post("/register", authhandler.Register)
	guest.Get("/forgot-password", authhandler.ShowForgotPassword)
	guest.Post("/forgot-password", authhandler.ForgotPassword)
	guest.Get("/reset-password/{token}", authhandler.ShowResetPassword)
	guest.Post("/reset-password", authhandler.ResetPassword)

	authed := route.Middleware(authhttp.RequireAuth{})
	authed.Post("/logout", authhandler.Logout)

	authed.Get("/settings/profile", settings.Profile)
	authed.Put("/settings/profile", settings.UpdateProfile)
	authed.Get("/settings/security", settings.Security)
	authed.Put("/settings/password", settings.UpdatePassword)
	authed.Get("/settings/tokens", settings.Tokens)
	authed.Post("/settings/tokens", settings.StoreToken)
	authed.Delete("/settings/tokens/{id}", settings.DestroyToken)

	authed.Middleware(authhttp.RequirePermission{Permission: policies.PermUsersRead}).Get("/admin/users", admin.Users)
	authed.Middleware(authhttp.RequirePermission{Permission: policies.PermUsersCreate}).Post("/admin/users", admin.StoreUser)
	authed.Middleware(authhttp.RequirePermission{Permission: policies.PermUsersUpdate}).Put("/admin/users/{id}", admin.UpdateUser)
	authed.Middleware(authhttp.RequirePermission{Permission: policies.PermUsersDisable}).Post("/admin/users/{id}/disable", admin.DisableUser)
	authed.Middleware(authhttp.RequirePermission{Permission: policies.PermUsersDisable}).Post("/admin/users/{id}/enable", admin.EnableUser)

	authed.Middleware(authhttp.RequirePermission{Permission: policies.PermGroupsRead}).Get("/admin/groups", admin.Groups)
	authed.Middleware(authhttp.RequirePermission{Permission: policies.PermGroupsManage}).Post("/admin/groups", admin.StoreGroup)
	authed.Middleware(authhttp.RequirePermission{Permission: policies.PermGroupsManage}).Put("/admin/groups/{id}", admin.UpdateGroup)
	authed.Middleware(authhttp.RequirePermission{Permission: policies.PermGroupsManage}).Delete("/admin/groups/{id}", admin.DestroyGroup)

	authed.Middleware(authhttp.RequirePermission{Permission: policies.PermDevicesRead}).Get("/map", fleet.Map)
	authed.Middleware(authhttp.RequirePermission{Permission: policies.PermDevicesRead}).Get("/devices", fleet.Devices)
	authed.Middleware(authhttp.RequirePermission{Permission: policies.PermGeofencesRead}).Get("/geofences", fleet.Geofences)
	authed.Middleware(authhttp.RequirePermission{Permission: policies.PermDriversRead}).Get("/drivers", fleet.Drivers)
	authed.Middleware(authhttp.RequirePermission{Permission: policies.PermMaintenancesRead}).Get("/maintenances", fleet.Maintenances)
	authed.Middleware(authhttp.RequirePermission{Permission: policies.PermEventsRead}).Get("/events", fleet.Events)
	authed.Middleware(authhttp.RequirePermission{Permission: policies.PermNotificationsRead}).Get("/alerts", fleet.Alerts)
	authed.Middleware(authhttp.RequirePermission{Permission: policies.PermReportsRead}).Get("/reports", fleet.Reports)
	authed.Middleware(authhttp.RequirePermission{Permission: policies.PermCommandsRead}).Get("/commands", fleet.Commands)

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}

// Bare registers infrastructure endpoints that skip session, CSRF, and Inertia
// middleware. The starter framework liveness probe remains at GET /up.
func Bare(route *routing.Router, _ *config.Config) {
	checker := health.NewChecker(2*time.Second, map[string]health.CheckFunc{
		"postgres": func(ctx context.Context) error {
			pool := db.From(ctx).Pool()
			if pool == nil {
				return http.ErrServerClosed
			}
			var version string
			return pool.QueryRowContext(ctx, "SELECT PostGIS_Version()").Scan(&version)
		},
		"redis": func(ctx context.Context) error {
			client := redis.From(ctx)
			if client == nil {
				return http.ErrServerClosed
			}
			return client.Ping(ctx).Err()
		},
	})

	route.Get("/health/live", web.WrapHandler(checker.LiveHandler()))
	route.Get("/health/ready", web.WrapHandler(checker.ReadyHandler()))

	promReg := metrics.NewRegistry()
	route.Get("/metrics", func(r *web.Request) *web.Response {
		cfg := services.From(r).Config
		isProd := cfg.Env == "production"
		handler := promReg.Handler(cfg.MetricsBearerToken, isProd)
		return web.WrapHandler(handler)(r)
	})
}
