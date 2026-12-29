package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"app/internal/auth"
	appconfig "app/internal/config"
	"app/models"
	"app/policies"
	"app/repositories"
)

var (
	ErrInvalidCredentials = errors.New("invalid email or password")
	ErrUserDisabled       = errors.New("user account is disabled")
	ErrEmailTaken         = errors.New("email address is already registered")
	ErrLastOwner          = errors.New("organization must retain at least one active owner")
	ErrGroupCycle         = errors.New("group cannot be reparented under itself or a descendant")
	ErrInvalidResetToken  = errors.New("invalid or expired password reset token")
	ErrSelfAction         = errors.New("you cannot perform this action on your own account")
	ErrTokenLimitReached  = errors.New("maximum number of active API tokens reached")
	ErrForbidden          = errors.New("forbidden")
	ErrNotFound           = repositories.ErrNotFound
	ErrValidation         = errors.New("validation failed")
)

var slugSanitizer = regexp.MustCompile(`[^a-z0-9]+`)

// ValidationError carries field-level messages for the REST error envelope.
type ValidationError struct {
	Message string
	Details map[string][]string
}

func (e *ValidationError) Error() string { return e.Message }
func (e *ValidationError) Unwrap() error { return ErrValidation }

// AuditMeta carries safe HTTP metadata recorded alongside audit entries.
type AuditMeta struct {
	IPAddress string
	UserAgent string
	RequestID string
}

func AppendAudit(ctx context.Context, exec repositories.Executor, orgID, actorID *uuid.UUID, action, targetType, targetID string, meta AuditMeta, extra map[string]any) {
	var ipPtr, targetTypePtr, targetIDPtr *string
	if strings.TrimSpace(meta.IPAddress) != "" {
		ip := strings.TrimSpace(meta.IPAddress)
		ipPtr = &ip
	}
	if targetType != "" {
		t := targetType
		targetTypePtr = &t
	}
	if targetID != "" {
		t := targetID
		targetIDPtr = &t
	}
	raw := json.RawMessage(`{}`)
	if len(extra) > 0 {
		if b, err := json.Marshal(extra); err == nil {
			raw = b
		}
	}
	_ = repositories.NewAuditRepo(exec).Append(ctx, &models.AuditLog{
		OrganizationID: orgID,
		ActorUserID:    actorID,
		Action:         action,
		TargetType:     targetTypePtr,
		TargetID:       targetIDPtr,
		IPAddress:      ipPtr,
		UserAgent:      meta.UserAgent,
		RequestID:      meta.RequestID,
		Metadata:       raw,
	})
}

func Slugify(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = slugSanitizer.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		return "fleet-" + uuid.NewString()[:8]
	}
	if len(s) > 72 {
		s = s[:72]
	}
	return s
}

func IsUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "23505") || strings.Contains(strings.ToLower(msg), "duplicate key")
}

// BuildPrincipal loads a Principal including accessible descendant group IDs.
func BuildPrincipal(ctx context.Context, exec repositories.Executor, u *models.User, authMethod string, scopes []string) (policies.Principal, error) {
	groupIDs, err := repositories.NewGroupRepo(exec).GetAccessibleGroupIDs(ctx, u.OrganizationID, u.ID)
	if err != nil {
		return policies.Principal{}, fmt.Errorf("load accessible groups: %w", err)
	}
	return policies.Principal{
		UserID:      u.ID,
		OrgID:       u.OrganizationID,
		Role:        policies.Role(u.Role),
		AuthMethod:  authMethod,
		TokenScopes: scopes,
		AuthVersion: u.AuthVersion,
		GroupIDs:    groupIDs,
	}, nil
}

// AuthenticatePassword verifies credentials with timing equalization via DummyHash.
func AuthenticatePassword(ctx context.Context, exec repositories.Executor, hasher auth.PasswordHasher, email, password string, meta AuditMeta) (*models.User, error) {
	users := repositories.NewUserRepo(exec)
	u, err := users.FindByEmail(ctx, email)
	if errors.Is(err, repositories.ErrNotFound) {
		_, _ = hasher.Verify(password, auth.DummyHash)
		AppendAudit(ctx, exec, nil, nil, "auth.login.failed", "user", "", meta, map[string]any{"reason": "not_found"})
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, err
	}

	ok, verifyErr := hasher.Verify(password, u.PasswordHash)
	if verifyErr != nil || !ok {
		AppendAudit(ctx, exec, &u.OrganizationID, &u.ID, "auth.login.failed", "user", u.ID.String(), meta, map[string]any{"reason": "bad_password"})
		return nil, ErrInvalidCredentials
	}
	if u.DisabledAt != nil {
		AppendAudit(ctx, exec, &u.OrganizationID, &u.ID, "auth.login.failed", "user", u.ID.String(), meta, map[string]any{"reason": "disabled"})
		return nil, ErrInvalidCredentials
	}

	_ = users.UpdateLastLogin(ctx, u.OrganizationID, u.ID)
	AppendAudit(ctx, exec, &u.OrganizationID, &u.ID, "auth.login.succeeded", "user", u.ID.String(), meta, nil)
	return u, nil
}

// RegisterOrgAndOwner creates a new organization, root group, and owner user inside tx.
func RegisterOrgAndOwner(ctx context.Context, db *sql.DB, cfg *appconfig.Config, hasher auth.PasswordHasher, orgName, name, email, password string, meta AuditMeta) (*models.Organization, *models.User, error) {
	orgName = strings.TrimSpace(orgName)
	name = strings.TrimSpace(name)
	email = strings.TrimSpace(strings.ToLower(email))

	details := map[string][]string{}
	if orgName == "" {
		details["organization_name"] = []string{"Organization name is required."}
	}
	if name == "" {
		details["name"] = []string{"Name is required."}
	}
	if !strings.Contains(email, "@") {
		details["email"] = []string{"A valid email address is required."}
	}
	if err := auth.ValidatePasswordPolicy(password, cfg.PasswordMinLength); err != nil {
		details["password"] = []string{err.Error()}
	}
	if len(details) > 0 {
		return nil, nil, &ValidationError{Message: "Invalid registration fields.", Details: details}
	}

	pwHash, err := hasher.Hash(password)
	if err != nil {
		return nil, nil, err
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("begin registration tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	org := &models.Organization{
		Name: orgName,
		Slug: Slugify(orgName) + "-" + uuid.NewString()[:6],
	}
	if err := repositories.NewOrganizationRepo(tx).Create(ctx, org); err != nil {
		return nil, nil, err
	}

	user := &models.User{
		OrganizationID: org.ID,
		Name:           name,
		Email:          email,
		PasswordHash:   pwHash,
		Role:           string(policies.RoleOwner),
	}
	if err := repositories.NewUserRepo(tx).Create(ctx, user); err != nil {
		if IsUniqueViolation(err) {
			return nil, nil, ErrEmailTaken
		}
		return nil, nil, err
	}

	rootGroup := &models.Group{
		OrganizationID: org.ID,
		Name:           "Default Fleet",
		Description:    "Default root fleet group",
	}
	groupRepo := repositories.NewGroupRepo(tx)
	if err := groupRepo.Create(ctx, rootGroup); err != nil {
		return nil, nil, err
	}
	if err := groupRepo.ReplaceUserMemberships(ctx, org.ID, user.ID, []uuid.UUID{rootGroup.ID}); err != nil {
		return nil, nil, err
	}

	AppendAudit(ctx, tx, &org.ID, &user.ID, "user.registered", "user", user.ID.String(), meta, map[string]any{"org_slug": org.Slug})

	if err := tx.Commit(); err != nil {
		return nil, nil, fmt.Errorf("commit registration tx: %w", err)
	}
	return org, user, nil
}

// CompletePasswordReset atomically consumes the reset token, updates password hash,
// bumps auth_version, and invalidates any other unused reset tokens for the user.
func CompletePasswordReset(ctx context.Context, db *sql.DB, cfg *appconfig.Config, hasher auth.PasswordHasher, plaintextToken, newPassword string, meta AuditMeta) error {
	if err := auth.ValidatePasswordPolicy(newPassword, cfg.PasswordMinLength); err != nil {
		return &ValidationError{
			Message: err.Error(),
			Details: map[string][]string{"password": {err.Error()}},
		}
	}
	newHash, err := hasher.Hash(newPassword)
	if err != nil {
		return err
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin reset tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	resets := repositories.NewPasswordResetRepo(tx)
	userID, err := resets.ConsumeByHash(ctx, auth.HashToken(plaintextToken))
	if errors.Is(err, repositories.ErrNotFound) {
		return ErrInvalidResetToken
	}
	if err != nil {
		return err
	}

	var orgID uuid.UUID
	if err := tx.QueryRowContext(ctx, `SELECT organization_id FROM users WHERE id = $1`, userID).Scan(&orgID); err != nil {
		return fmt.Errorf("lookup reset user org: %w", err)
	}

	if err := repositories.NewUserRepo(tx).UpdatePassword(ctx, orgID, userID, newHash); err != nil {
		return err
	}
	if err := resets.InvalidateUnusedForUser(ctx, userID); err != nil {
		return err
	}

	AppendAudit(ctx, tx, &orgID, &userID, "password.reset_completed", "user", userID.String(), meta, nil)
	return tx.Commit()
}

// CreateAPIToken validates scopes, checks per-user token limits, stores only the
// SHA-256 hash, and returns the plaintext secret once.
func CreateAPIToken(ctx context.Context, exec repositories.Executor, cfg *appconfig.Config, actor policies.Principal, name string, scopes []string, expiresAt *time.Time, meta AuditMeta) (*models.APIToken, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 {
		return nil, "", &ValidationError{
			Message: "Token name must be between 1 and 100 characters.",
			Details: map[string][]string{"name": {"Token name must be between 1 and 100 characters."}},
		}
	}
	validScopes, err := auth.ValidateScopes(scopes)
	if err != nil {
		return nil, "", &ValidationError{
			Message: err.Error(),
			Details: map[string][]string{"scopes": {err.Error()}},
		}
	}

	tokens := repositories.NewTokenRepo(exec)
	count, err := tokens.CountActiveByUser(ctx, actor.OrgID, actor.UserID)
	if err != nil {
		return nil, "", err
	}
	if count >= cfg.MaxTokensPerUser {
		return nil, "", ErrTokenLimitReached
	}

	generated, err := auth.GenerateAPIToken()
	if err != nil {
		return nil, "", err
	}

	tok := &models.APIToken{
		OrganizationID: actor.OrgID,
		UserID:         actor.UserID,
		Name:           name,
		TokenPrefix:    generated.Prefix,
		TokenHash:      generated.Hash,
		Scopes:         validScopes,
		ExpiresAt:      expiresAt,
	}
	if err := tokens.Create(ctx, tok); err != nil {
		return nil, "", err
	}
	AppendAudit(ctx, exec, &actor.OrgID, &actor.UserID, "token.created", "api_token", tok.ID.String(), meta, map[string]any{
		"token_prefix": tok.TokenPrefix,
		"scopes":       tok.Scopes,
	})
	return tok, generated.Plaintext, nil
}
