package authhttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/internal/auth"
	"app/models"
	"app/policies"
	"app/repositories"
	"app/services"
)

type ctxKey string

const (
	principalKey   ctxKey = "traccar.principal"
	sessionUserKey string = "traccar.user_id"
	sessionAuthVer string = "traccar.auth_version"
)

// ErrorEnvelope matches the REST error response contract in AGENTS.md Section 8.
type ErrorEnvelope struct {
	Error ErrorBody `json:"error"`
}

type ErrorBody struct {
	Code      string              `json:"code"`
	Message   string              `json:"message"`
	Details   map[string][]string `json:"details,omitempty"`
	RequestID string              `json:"request_id"`
}

// JSONError returns a standardized JSON error response with the request ID.
func JSONError(r *web.Request, status int, code, message string, details map[string][]string) *web.Response {
	body := ErrorEnvelope{
		Error: ErrorBody{
			Code:      code,
			Message:   message,
			Details:   details,
			RequestID: RequestIDFrom(r),
		},
	}
	raw, _ := json.Marshal(body)
	return web.Text(string(raw)).
		WithHeader("Content-Type", "application/json; charset=utf-8").
		WithStatus(status)
}

// RequestIDFrom returns the sanitized request ID or generates a fallback ID.
func RequestIDFrom(r *web.Request) string {
	if r == nil {
		return "req_" + uuid.NewString()
	}
	if id := strings.TrimSpace(web.RequestID(r)); id != "" {
		return id
	}
	if id := strings.TrimSpace(r.Header.Get(web.RequestIDHeader)); id != "" {
		return id
	}
	return "req_" + uuid.NewString()
}

// AuditMeta extracts safe metadata for security audit log entries.
func AuditMeta(r *web.Request) services.AuditMeta {
	if r == nil {
		return services.AuditMeta{}
	}
	return services.AuditMeta{
		IPAddress: r.IP(),
		UserAgent: r.UserAgent(),
		RequestID: RequestIDFrom(r),
	}
}

// WithPrincipal attaches principal to ctx.
func WithPrincipal(ctx context.Context, p policies.Principal) context.Context {
	return context.WithValue(ctx, principalKey, p)
}

// PrincipalFrom reads the authenticated Principal from ctx.
func PrincipalFrom(ctx context.Context) (policies.Principal, bool) {
	p, ok := ctx.Value(principalKey).(policies.Principal)
	return p, ok
}

// SetSessionAuth writes user ID and auth_version to the session after rotating its ID.
func SetSessionAuth(r *web.Request, u *models.User) {
	s := r.Session()
	s.Regenerate()
	s.Put(sessionUserKey, u.ID.String())
	s.Put(sessionAuthVer, u.AuthVersion)
}

// ClearSessionAuth invalidates the browser session cleanly on logout.
func ClearSessionAuth(r *web.Request) {
	if r.HasSession() {
		r.Session().Invalidate()
	}
}

// WantsJSON reports whether the request targets /api/ or explicitly requests JSON.
func WantsJSON(r *web.Request) bool {
	return strings.HasPrefix(r.URL.Path, "/api/") || strings.Contains(r.Header.Get("Accept"), "application/json")
}

// ResolvePrincipal attempts Bearer token authentication first, then session auth.
// Disabled users and stale auth_version sessions are rejected immediately.
func ResolvePrincipal(r *web.Request) (policies.Principal, bool, error) {
	pool := db.From(r).Pool()
	if pool == nil {
		return policies.Principal{}, false, nil
	}

	if rawToken, ok := auth.ExtractBearerToken(r.Header.Get("Authorization")); ok {
		tokens := repositories.NewTokenRepo(pool)
		rec, err := tokens.FindActiveByHash(r, auth.HashToken(rawToken))
		if errors.Is(err, repositories.ErrNotFound) {
			return policies.Principal{}, false, nil
		}
		if err != nil {
			return policies.Principal{}, false, err
		}
		_ = tokens.TouchLastUsed(r, rec.Token.ID, r.IP())
		p, err := services.BuildPrincipal(r, pool, &rec.User, "token", rec.Token.Scopes)
		if err != nil {
			return policies.Principal{}, false, err
		}
		return p, true, nil
	}

	if !r.HasSession() {
		return policies.Principal{}, false, nil
	}
	userIDStr, ok := r.Session().Value[string](sessionUserKey)
	if !ok || userIDStr == "" {
		return policies.Principal{}, false, nil
	}
	userID, err := uuid.Parse(userIDStr)
	if err != nil {
		ClearSessionAuth(r)
		return policies.Principal{}, false, nil
	}
	sessionVer, ok := r.Session().Value[int](sessionAuthVer)
	if !ok {
		if f, okF := r.Session().Value[float64](sessionAuthVer); okF {
			sessionVer = int(f)
			ok = true
		}
	}
	if !ok {
		ClearSessionAuth(r)
		return policies.Principal{}, false, nil
	}

	var orgID uuid.UUID
	if err := pool.QueryRowContext(r, `SELECT organization_id FROM users WHERE id = $1`, userID).Scan(&orgID); err != nil {
		ClearSessionAuth(r)
		return policies.Principal{}, false, nil
	}
	u, err := repositories.NewUserRepo(pool).FindByID(r, orgID, userID)
	if err != nil || u.DisabledAt != nil || u.AuthVersion != sessionVer {
		ClearSessionAuth(r)
		return policies.Principal{}, false, nil
	}

	p, err := services.BuildPrincipal(r, pool, u, "session", nil)
	if err != nil {
		return policies.Principal{}, false, err
	}
	return p, true, nil
}

// Authenticate populates the request context with Principal if valid credentials exist.
type Authenticate struct{}

func (Authenticate) Handle(r *web.Request, next web.Next) *web.Response {
	p, ok, err := ResolvePrincipal(r)
	if err != nil {
		return JSONError(r, http.StatusInternalServerError, "internal_error", "Unable to authenticate request.", nil)
	}
	if ok {
		r = r.WithContext(WithPrincipal(r, p))
	}
	return next(r)
}

// RequireAuth blocks unauthenticated requests (401 JSON for API, redirect /login for browser).
type RequireAuth struct{}

func (RequireAuth) Handle(r *web.Request, next web.Next) *web.Response {
	p, ok, err := ResolvePrincipal(r)
	if err != nil {
		if WantsJSON(r) {
			return JSONError(r, http.StatusInternalServerError, "internal_error", "Unable to authenticate request.", nil)
		}
		return web.Abort(http.StatusInternalServerError)
	}
	if !ok {
		if WantsJSON(r) {
			return JSONError(r, http.StatusUnauthorized, "unauthenticated", "Authentication is required.", nil)
		}
		return web.Redirect("/login")
	}
	return next(r.WithContext(WithPrincipal(r, p)))
}

// RequireGuest redirects already-authenticated browser users to "/".
type RequireGuest struct{}

func (RequireGuest) Handle(r *web.Request, next web.Next) *web.Response {
	if _, ok, err := ResolvePrincipal(r); err == nil && ok {
		return web.Redirect("/")
	}
	return next(r)
}

// RequirePermission enforces a policies.Permission check on an authenticated Principal.
type RequirePermission struct {
	Permission policies.Permission
}

func (m RequirePermission) Handle(r *web.Request, next web.Next) *web.Response {
	p, ok := PrincipalFrom(r)
	if !ok {
		var err error
		p, ok, err = ResolvePrincipal(r)
		if err != nil {
			if WantsJSON(r) {
				return JSONError(r, http.StatusInternalServerError, "internal_error", "Unable to authorize request.", nil)
			}
			return web.Abort(http.StatusInternalServerError)
		}
		if !ok {
			if WantsJSON(r) {
				return JSONError(r, http.StatusUnauthorized, "unauthenticated", "Authentication is required.", nil)
			}
			return web.Redirect("/login")
		}
		r = r.WithContext(WithPrincipal(r, p))
	}
	if !policies.Can(p, m.Permission) {
		if WantsJSON(r) {
			return JSONError(r, http.StatusForbidden, "forbidden", "You do not have permission to perform this action.", nil)
		}
		return web.Abort(http.StatusForbidden)
	}
	return next(r)
}

// ErrorFromService maps domain service errors to the standard AGENTS.md JSON envelope.
func ErrorFromService(r *web.Request, err error) *web.Response {
	var vErr *services.ValidationError
	switch {
	case errors.As(err, &vErr):
		return JSONError(r, http.StatusUnprocessableEntity, "validation_failed", vErr.Message, vErr.Details)
	case errors.Is(err, services.ErrInvalidCredentials):
		return JSONError(r, http.StatusUnauthorized, "invalid_credentials", "Invalid email or password.", nil)
	case errors.Is(err, services.ErrForbidden):
		return JSONError(r, http.StatusForbidden, "forbidden", "You do not have permission to perform this action.", nil)
	case errors.Is(err, services.ErrNotFound):
		return JSONError(r, http.StatusNotFound, "not_found", "Resource not found.", nil)
	case errors.Is(err, services.ErrEmailTaken):
		return JSONError(r, http.StatusConflict, "email_taken", "Email address is already registered.", nil)
	case errors.Is(err, services.ErrLastOwner):
		return JSONError(r, http.StatusUnprocessableEntity, "last_owner", "Organization must retain at least one active owner.", nil)
	case errors.Is(err, services.ErrGroupCycle):
		return JSONError(r, http.StatusUnprocessableEntity, "group_cycle", "Group cannot be reparented under itself or a descendant.", nil)
	case errors.Is(err, services.ErrInvalidResetToken):
		return JSONError(r, http.StatusUnprocessableEntity, "invalid_reset_token", "Password reset token is invalid or expired.", nil)
	case errors.Is(err, services.ErrTokenLimitReached):
		return JSONError(r, http.StatusUnprocessableEntity, "token_limit_reached", "Maximum number of active API tokens reached.", nil)
	case errors.Is(err, services.ErrSelfAction):
		return JSONError(r, http.StatusUnprocessableEntity, "invalid_action", "You cannot perform this action on your own account.", nil)
	default:
		return JSONError(r, http.StatusInternalServerError, "internal_error", "An unexpected error occurred.", nil)
	}
}
