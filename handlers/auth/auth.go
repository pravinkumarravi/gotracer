package authhandler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/mail"
	"go.laravel.com/redis"
	"go.laravel.com/web"

	"app/authhttp"
	"app/internal/auth"
	"app/repositories"
	"app/services"
)

func checkLoginRateLimit(r *web.Request, email string) *web.Response {
	svc := services.From(r)
	client := redis.From(r)
	if client == nil {
		return nil
	}
	lim := auth.NewRateLimiter(client)
	window := svc.Config.LoginRateWindow

	ipRes, err := lim.Allow(r, auth.LoginIPKey(r.IP()), 5*svc.Config.LoginRateLimit, window)
	if err != nil {
		return nil
	}
	if !ipRes.Allowed {
		retrySecs := max(int(ipRes.RetryAfter.Seconds()), 1)
		return authhttp.JSONError(r, http.StatusTooManyRequests, "rate_limited", "Too many login attempts. Please try again later.", nil).
			WithHeader("Retry-After", strconv.Itoa(retrySecs))
	}

	acctRes, err := lim.Allow(r, auth.LoginAccountKey(email, r.IP()), svc.Config.LoginRateLimit, window)
	if err != nil {
		return nil
	}
	if !acctRes.Allowed {
		retrySecs := max(int(acctRes.RetryAfter.Seconds()), 1)
		return authhttp.JSONError(r, http.StatusTooManyRequests, "rate_limited", "Too many login attempts. Please try again later.", nil).
			WithHeader("Retry-After", strconv.Itoa(retrySecs))
	}
	return nil
}

func ShowLogin(_ *web.Request) *web.Response {
	return inertia.Render("Auth/Login")
}

type loginInput struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Remember bool   `json:"remember"`
}

func Login(r *web.Request) *web.Response {
	in, err := r.Bind[loginInput]()
	if err != nil {
		return web.Back().WithError("email", "Invalid email or password.")
	}
	email := strings.ToLower(strings.TrimSpace(in.Email))
	if limited := checkLoginRateLimit(r, email); limited != nil {
		if authhttp.WantsJSON(r) {
			return limited
		}
		return web.Back().WithError("email", "Too many login attempts. Please try again later.")
	}

	svc := services.From(r)
	u, err := services.AuthenticatePassword(r, db.From(r).Pool(), svc.Hasher, email, in.Password, authhttp.AuditMeta(r))
	if err != nil {
		return web.Back().WithError("email", "Invalid email or password.")
	}

	if client := redis.From(r); client != nil {
		_ = auth.NewRateLimiter(client).Clear(r, auth.LoginAccountKey(email, r.IP()))
	}

	authhttp.SetSessionAuth(r, u)
	return web.Redirect("/")
}

func Logout(r *web.Request) *web.Response {
	if p, ok := authhttp.PrincipalFrom(r); ok {
		services.AppendAudit(r, db.From(r).Pool(), &p.OrgID, &p.UserID, "auth.logout", "user", p.UserID.String(), authhttp.AuditMeta(r), nil)
	}
	authhttp.ClearSessionAuth(r)
	return web.Redirect("/login")
}

func ShowRegister(r *web.Request) *web.Response {
	if !services.From(r).Config.RegistrationEnabled {
		return web.Abort(http.StatusNotFound)
	}
	return inertia.Render("Auth/Register")
}

type registerInput struct {
	OrganizationName     string `json:"organization_name"`
	Name                 string `json:"name"`
	Email                string `json:"email"`
	Password             string `json:"password"`
	PasswordConfirmation string `json:"password_confirmation"`
}

func Register(r *web.Request) *web.Response {
	svc := services.From(r)
	if !svc.Config.RegistrationEnabled {
		return web.Abort(http.StatusNotFound)
	}
	in, err := r.Bind[registerInput]()
	if err != nil {
		return web.Back().WithError("email", "Invalid registration submission.")
	}
	if in.Password != in.PasswordConfirmation {
		return web.Back().WithError("password_confirmation", "Passwords do not match.")
	}

	_, u, err := services.RegisterOrgAndOwner(r, db.From(r).Pool(), svc.Config, svc.Hasher, in.OrganizationName, in.Name, in.Email, in.Password, authhttp.AuditMeta(r))
	if err != nil {
		var vErr *services.ValidationError
		if errors.As(err, &vErr) {
			for k, msgs := range vErr.Details {
				if len(msgs) > 0 {
					return web.Back().WithError(k, msgs[0])
				}
			}
		}
		if errors.Is(err, services.ErrEmailTaken) {
			return web.Back().WithError("email", "Email address is already registered.")
		}
		return web.Back().WithError("email", "Unable to create account.")
	}

	authhttp.SetSessionAuth(r, u)
	return web.Redirect("/")
}

func ShowForgotPassword(_ *web.Request) *web.Response {
	return inertia.Render("Auth/ForgotPassword")
}

type forgotInput struct {
	Email string `json:"email"`
}

type resetLinkEmail struct {
	ResetURL string
	AppName  string
}

func (m resetLinkEmail) Build(_ context.Context) mail.Message {
	return mail.Message{
		Subject: m.AppName + " password reset",
		Text:    fmt.Sprintf("Reset your password using this link (valid for 1 hour): %s", m.ResetURL),
		HTML:    fmt.Sprintf("<p>Reset your password using the link below (valid for 1 hour):</p><p><a href=%q>%s</a></p>", m.ResetURL, m.ResetURL),
	}
}

func ForgotPassword(r *web.Request) *web.Response {
	in, err := r.Bind[forgotInput]()
	if err == nil && strings.TrimSpace(in.Email) != "" {
		svc := services.From(r)
		email := strings.ToLower(strings.TrimSpace(in.Email))
		pool := db.From(r).Pool()
		if u, findErr := repositories.NewUserRepo(pool).FindByEmail(r, email); findErr == nil && u.DisabledAt == nil {
			plaintext, hash, genErr := auth.GenerateResetToken()
			if genErr == nil {
				expires := time.Now().UTC().Add(svc.Config.ResetTokenTTL)
				if createErr := repositories.NewPasswordResetRepo(pool).Create(r, u.ID, hash, expires, r.IP()); createErr == nil {
					resetURL := strings.TrimRight(svc.Config.AppURL, "/") + "/reset-password/" + plaintext
					_ = mail.To(mail.Addr(u.Email, u.Name)).Send(r, resetLinkEmail{
						ResetURL: resetURL,
						AppName:  svc.Config.AppName,
					})
					services.AppendAudit(r, pool, &u.OrganizationID, &u.ID, "password.reset_requested", "user", u.ID.String(), authhttp.AuditMeta(r), nil)
				}
			}
		}
	}

	// Neutral response prevents email enumeration.
	inertia.Flash(r, "success", "If an account matches that email, a password reset link has been sent.")
	return web.Back()
}

func ShowResetPassword(r *web.Request) *web.Response {
	return inertia.Render("Auth/ResetPassword", inertia.Props{
		"token": r.PathValue("token"),
	})
}

type resetInput struct {
	Token                string `json:"token"`
	Password             string `json:"password"`
	PasswordConfirmation string `json:"password_confirmation"`
}

func ResetPassword(r *web.Request) *web.Response {
	in, err := r.Bind[resetInput]()
	if err != nil {
		return web.Back().WithError("token", "Invalid password reset request.")
	}
	if in.Password != in.PasswordConfirmation {
		return web.Back().WithError("password_confirmation", "Passwords do not match.")
	}
	svc := services.From(r)
	if err := services.CompletePasswordReset(r, db.From(r).Pool(), svc.Config, svc.Hasher, in.Token, in.Password, authhttp.AuditMeta(r)); err != nil {
		if errors.Is(err, services.ErrInvalidResetToken) {
			return web.Back().WithError("token", "Password reset token is invalid or expired.")
		}
		return web.Back().WithError("password", err.Error())
	}
	inertia.Flash(r, "success", "Your password has been reset. Please sign in.")
	return web.Redirect("/login")
}
