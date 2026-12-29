package models

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/auth"
)

// Organization is the root tenant entity.
type Organization struct {
	ID           uuid.UUID       `json:"id"`
	Name         string          `json:"name"`
	Slug         string          `json:"slug"`
	Timezone     string          `json:"timezone"`
	DistanceUnit string          `json:"distance_unit"`
	SpeedUnit    string          `json:"speed_unit"`
	Attributes   json.RawMessage `json:"attributes"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
}

// User represents a tenant-scoped authenticated user with a UUID primary key.
type User struct {
	ID                uuid.UUID       `json:"id"`
	OrganizationID    uuid.UUID       `json:"organization_id"`
	Name              string          `json:"name"`
	Email             string          `json:"email"`
	PasswordHash      string          `json:"-"`
	RememberToken     *string         `json:"-"`
	Role              string          `json:"role"`
	Timezone          *string         `json:"timezone"`
	DistanceUnit      *string         `json:"distance_unit"`
	SpeedUnit         *string         `json:"speed_unit"`
	EmailVerifiedAt   *time.Time      `json:"email_verified_at"`
	DisabledAt        *time.Time      `json:"disabled_at"`
	LastLoginAt       *time.Time      `json:"last_login_at"`
	PasswordChangedAt time.Time       `json:"password_changed_at"`
	AuthVersion       int             `json:"-"`
	Attributes        json.RawMessage `json:"attributes"`
	CreatedAt         time.Time       `json:"created_at"`
	UpdatedAt         time.Time       `json:"updated_at"`
}

var _ auth.Authenticatable = User{}

func (u User) AuthIdentifier() string {
	return u.ID.String()
}

func (u User) AuthPassword() string {
	return u.PasswordHash
}

func (u User) AuthRememberToken() string {
	if u.RememberToken == nil {
		return ""
	}
	return *u.RememberToken
}

func CurrentUser(ctx context.Context) *User {
	return auth.User[User](ctx)
}

// Group represents a hierarchical fleet folder scoped to an organization.
type Group struct {
	ID             uuid.UUID       `json:"id"`
	OrganizationID uuid.UUID       `json:"organization_id"`
	ParentID       *uuid.UUID      `json:"parent_id"`
	Name           string          `json:"name"`
	Description    string          `json:"description"`
	Attributes     json.RawMessage `json:"attributes"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

// APIToken stores opaque bearer token metadata. Plaintext tokens are never stored
// and TokenHash is excluded from JSON serialization.
type APIToken struct {
	ID             uuid.UUID  `json:"id"`
	OrganizationID uuid.UUID  `json:"organization_id"`
	UserID         uuid.UUID  `json:"user_id"`
	Name           string     `json:"name"`
	TokenPrefix    string     `json:"token_prefix"`
	TokenHash      string     `json:"-"`
	Scopes         []string   `json:"scopes"`
	LastUsedAt     *time.Time `json:"last_used_at"`
	LastUsedIP     *string    `json:"last_used_ip"`
	ExpiresAt      *time.Time `json:"expires_at"`
	RevokedAt      *time.Time `json:"revoked_at"`
	CreatedAt      time.Time  `json:"created_at"`
}

// AuditLog records append-only authentication and privilege events.
type AuditLog struct {
	ID             int64           `json:"id"`
	OrganizationID *uuid.UUID      `json:"organization_id"`
	ActorUserID    *uuid.UUID      `json:"actor_user_id"`
	Action         string          `json:"action"`
	TargetType     *string         `json:"target_type"`
	TargetID       *string         `json:"target_id"`
	IPAddress      *string         `json:"ip_address"`
	UserAgent      string          `json:"user_agent"`
	RequestID      string          `json:"request_id"`
	Metadata       json.RawMessage `json:"metadata"`
	CreatedAt      time.Time       `json:"created_at"`
}
