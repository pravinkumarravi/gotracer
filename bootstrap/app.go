package bootstrap

import (
	"fmt"
	"mime"
	"net/url"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/inertia"
	"go.laravel.com/middleware"
	"go.laravel.com/web"

	"app/authhttp"
	"app/commands"
	"app/database/migrations"
	"app/database/schema"
	"app/database/seeders"
	appconfig "app/internal/config"
	"app/jobs"
	"app/listeners"
	"app/models"
	"app/policies"
	"app/repositories"
	"app/resources"
	"app/routes"
	"app/services"
)

const defaultMapStyleURL = "https://demotiles.maplibre.org/style.json"

func init() {
	// Windows registries often omit .mjs or map it to text/plain, which causes
	// browsers to reject ES module Web Workers (e.g. maplibre-gl-worker.mjs)
	// when X-Content-Type-Options: nosniff is enabled.
	_ = mime.AddExtensionType(".mjs", "text/javascript; charset=utf-8")
}

func Options() laravel.Options {
	var appCfg *appconfig.Config

	return laravel.Options{
		Register: func(app *laravel.Registrar) error {
			loaded, err := appconfig.LoadFrom(app.Env().Lookup)
			if err != nil {
				return fmt.Errorf("validate application config: %w", err)
			}
			appCfg = loaded
			return nil
		},
		Routes: laravel.Routes{
			Web:      routes.Web,
			API:      routes.API,
			Bare:     routes.Bare,
			Channels: routes.Channels,
			Health:   "/up",
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.StatefulAPI = true
			m.Remove(middleware.SecurityHeaders{})
			m.Global.Append(securityHeaders{
				debug:       cfg.App.Debug,
				mapStyleURL: resolvedMapStyleURL(appCfg),
			})

			m.Web.Append(auth.Session[models.User]{})
			m.Web.Append(authhttp.Authenticate{})

			m.Web.Append(inertia.Middleware{
				Share: func(r *web.Request) (inertia.Props, error) {
					return share(r, appCfg)
				},
				ErrorPage: "Error",
			})
		},
		Views: resources.Views,

		Drivers:    []db.Driver{postgres.Driver},
		Migrations: migrations.All,
		Schema:     schema.Dumps,
		Seeders:    seeders.All,

		Commands:  commands.All,
		Schedule:  commands.Schedule,
		Listeners: listeners.All,
		Jobs:      jobs.All,

		Services: laravel.BuildServices(services.New),
	}
}

func share(r *web.Request, appCfg *appconfig.Config) (inertia.Props, error) {
	var authUser any
	if p, ok := authhttp.PrincipalFrom(r); ok {
		pool := db.From(r).Pool()
		if u, err := repositories.NewUserRepo(pool).FindByID(r, p.OrgID, p.UserID); err == nil {
			org, orgErr := repositories.NewOrganizationRepo(pool).FindByID(r, p.OrgID)
			orgName := ""
			tz := "UTC"
			dist := "km"
			spd := "kph"
			if orgErr == nil {
				orgName = org.Name
				tz = org.Timezone
				dist = org.DistanceUnit
				spd = org.SpeedUnit
			}
			if u.Timezone != nil && *u.Timezone != "" {
				tz = *u.Timezone
			}
			if u.DistanceUnit != nil && *u.DistanceUnit != "" {
				dist = *u.DistanceUnit
			}
			if u.SpeedUnit != nil && *u.SpeedUnit != "" {
				spd = *u.SpeedUnit
			}
			authUser = map[string]any{
				"id":                u.ID,
				"organization_id":   u.OrganizationID,
				"organization_name": orgName,
				"name":              u.Name,
				"email":             u.Email,
				"role":              u.Role,
				"timezone":          tz,
				"distance_unit":     dist,
				"speed_unit":        spd,
				"permissions":       policies.PermissionsFor(p),
			}
		}
	}

	regEnabled := false
	if appCfg != nil {
		regEnabled = appCfg.RegistrationEnabled
	}

	return inertia.Props{
		"name":        config.From(r).App.Name,
		"appName":     config.From(r).App.Name,
		"status":      r.Session().Get("status"),
		"mapStyleUrl": resolvedMapStyleURL(appCfg),
		"version":     laravel.Version,
		"auth":        map[string]any{"user": authUser},
		"flash": map[string]any{
			"success":  r.Session().Get("success"),
			"error":    r.Session().Get("error"),
			"newToken": r.Session().Get("newToken"),
		},
		"features": map[string]any{
			"registrationEnabled": regEnabled,
		},
	}, nil
}

func resolvedMapStyleURL(cfg *appconfig.Config) string {
	if cfg != nil && strings.TrimSpace(cfg.MapStyleURL) != "" {
		return cfg.MapStyleURL
	}
	return defaultMapStyleURL
}

// securityHeaders replaces middleware.SecurityHeaders so responses enforce
// X-Frame-Options: DENY, nosniff, Referrer-Policy, and a baseline CSP.
type securityHeaders struct {
	debug       bool
	mapStyleURL string
}

func (s securityHeaders) Handle(r *web.Request, next web.Next) *web.Response {
	res := next(r)
	if res.Header.Get("X-Frame-Options") == "" {
		res = res.WithHeader("X-Frame-Options", "DENY")
	}
	if res.Header.Get("X-Content-Type-Options") == "" {
		res = res.WithHeader("X-Content-Type-Options", "nosniff")
	}
	if res.Header.Get("Referrer-Policy") == "" {
		res = res.WithHeader("Referrer-Policy", "strict-origin-when-cross-origin")
	}
	if !s.debug && res.Header.Get("Content-Security-Policy") == "" {
		res = res.WithHeader("Content-Security-Policy", buildCSP(s.mapStyleURL))
	}
	return res
}

func buildCSP(mapStyleURL string) string {
	connectSrc := []string{"'self'", "ws:", "wss:"}
	seen := map[string]bool{}
	addOrigin := func(raw string) {
		if u, err := url.Parse(raw); err == nil && u.Scheme != "" && u.Host != "" {
			origin := u.Scheme + "://" + u.Host
			if !seen[origin] {
				seen[origin] = true
				connectSrc = append(connectSrc, origin)
			}
		}
	}
	addOrigin(mapStyleURL)
	addOrigin("https://tiles.openfreemap.org")
	addOrigin("https://demotiles.maplibre.org")
	return strings.Join([]string{
		"default-src 'self'",
		"base-uri 'self'",
		"frame-ancestors 'none'",
		"object-src 'none'",
		"script-src 'self'",
		"style-src 'self' 'unsafe-inline' https://fonts.bunny.net",
		"font-src 'self' https://fonts.bunny.net data:",
		"img-src 'self' data: blob: https:",
		"worker-src 'self' blob:",
		"connect-src " + strings.Join(connectSrc, " "),
	}, "; ")
}
