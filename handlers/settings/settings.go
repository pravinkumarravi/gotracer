package settings

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/authhttp"
	"app/internal/auth"
	"app/policies"
	"app/repositories"
	"app/services"
)

func Profile(_ *web.Request) *web.Response {
	return inertia.Render("Settings/Profile")
}

type profileInput struct {
	Name         string `json:"name"`
	Timezone     string `json:"timezone"`
	DistanceUnit string `json:"distance_unit"`
	SpeedUnit    string `json:"speed_unit"`
}

func UpdateProfile(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	in, err := r.Bind[profileInput]()
	if err != nil || strings.TrimSpace(in.Name) == "" {
		return web.Back().WithError("name", "Name is required.")
	}

	var tz, dist, spd *string
	if v := strings.TrimSpace(in.Timezone); v != "" {
		tz = &v
	}
	if v := strings.TrimSpace(in.DistanceUnit); v != "" {
		if !slices.Contains([]string{"km", "mi", "nmi"}, v) {
			return web.Back().WithError("distance_unit", "Invalid distance unit.")
		}
		dist = &v
	}
	if v := strings.TrimSpace(in.SpeedUnit); v != "" {
		if !slices.Contains([]string{"kph", "mph", "kn"}, v) {
			return web.Back().WithError("speed_unit", "Invalid speed unit.")
		}
		spd = &v
	}

	pool := db.From(r).Pool()
	if err := repositories.NewUserRepo(pool).UpdateProfile(r, p.OrgID, p.UserID, in.Name, tz, dist, spd); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "success", "Profile updated.")
	return web.Back()
}

func Security(_ *web.Request) *web.Response {
	return inertia.Render("Settings/Security")
}

type passwordInput struct {
	CurrentPassword      string `json:"current_password"`
	Password             string `json:"password"`
	PasswordConfirmation string `json:"password_confirmation"`
}

func UpdatePassword(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	in, err := r.Bind[passwordInput]()
	if err != nil {
		return web.Back().WithError("current_password", "Invalid password update payload.")
	}
	if in.Password != in.PasswordConfirmation {
		return web.Back().WithError("password_confirmation", "Passwords do not match.")
	}

	svc := services.From(r)
	pool := db.From(r).Pool()
	userRepo := repositories.NewUserRepo(pool)
	u, err := userRepo.FindByID(r, p.OrgID, p.UserID)
	if err != nil {
		return web.Fail(err)
	}
	ok, verifyErr := svc.Hasher.Verify(in.CurrentPassword, u.PasswordHash)
	if verifyErr != nil || !ok {
		return web.Back().WithError("current_password", "Current password is incorrect.")
	}
	if err := auth.ValidatePasswordPolicy(in.Password, svc.Config.PasswordMinLength); err != nil {
		return web.Back().WithError("password", err.Error())
	}
	newHash, err := svc.Hasher.Hash(in.Password)
	if err != nil {
		return web.Fail(err)
	}
	if err := userRepo.UpdatePassword(r, p.OrgID, p.UserID, newHash); err != nil {
		return web.Fail(err)
	}

	// Keep the current browser session valid with the incremented auth_version.
	updated, err := userRepo.FindByID(r, p.OrgID, p.UserID)
	if err == nil {
		authhttp.SetSessionAuth(r, updated)
	}
	services.AppendAudit(r, pool, &p.OrgID, &p.UserID, "password.changed", "user", p.UserID.String(), authhttp.AuditMeta(r), nil)
	inertia.Flash(r, "success", "Password updated. Other active sessions have been signed out.")
	return web.Back()
}

func Tokens(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	list, err := repositories.NewTokenRepo(db.From(r).Pool()).ListByUser(r, p.OrgID, p.UserID)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Settings/ApiTokens", inertia.Props{
		"tokens":      list,
		"validScopes": auth.ValidScopes,
	})
}

type storeTokenInput struct {
	Name      string     `json:"name"`
	Scopes    []string   `json:"scopes"`
	ExpiresAt *time.Time `json:"expires_at"`
}

func StoreToken(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	in, err := r.Bind[storeTokenInput]()
	if err != nil {
		return web.Back().WithError("name", "Invalid token payload.")
	}
	_, plaintext, err := services.CreateAPIToken(r, db.From(r).Pool(), services.From(r).Config, p, in.Name, in.Scopes, in.ExpiresAt, authhttp.AuditMeta(r))
	if err != nil {
		var vErr *services.ValidationError
		if errors.As(err, &vErr) {
			for k, msgs := range vErr.Details {
				if len(msgs) > 0 {
					return web.Back().WithError(k, msgs[0])
				}
			}
		}
		return web.Back().WithError("name", err.Error())
	}

	// Flash plaintext ONCE so Settings/ApiTokens reveals it in a one-time modal.
	r.Session().Flash("newToken", plaintext)
	r.Session().Flash("success", "API token created. Copy it now — it will not be shown again.")
	inertia.Flash(r, "newToken", plaintext)
	inertia.Flash(r, "success", "API token created. Copy it now — it will not be shown again.")
	return web.Back()
}

func DestroyToken(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	var userFilter *uuid.UUID
	if !policies.Can(p, policies.PermTokensRevokeAny) {
		userFilter = &p.UserID
	}
	pool := db.From(r).Pool()
	if err := repositories.NewTokenRepo(pool).Revoke(r, p.OrgID, id, userFilter); err != nil {
		return web.Abort(http.StatusNotFound)
	}
	services.AppendAudit(r, pool, &p.OrgID, &p.UserID, "token.revoked", "api_token", id.String(), authhttp.AuditMeta(r), nil)
	inertia.Flash(r, "success", "API token revoked.")
	return web.Back()
}
