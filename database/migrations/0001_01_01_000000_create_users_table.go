package migrations

import (
	"context"

	"go.laravel.com/db"
)

// createAuthOrgsUsersRBAC creates the UUID-keyed multi-tenant auth, groups,
// API tokens, password reset tokens, and audit log schema. Forward-only per
// go.laravel.com v0.7.0 conventions.
func createAuthOrgsUsersRBAC(ctx context.Context) error {
	_, err := db.Unprepared(ctx, `
CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE OR REPLACE FUNCTION set_updated_at()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = NOW();
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TABLE organizations (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name              VARCHAR(120) NOT NULL,
    slug              VARCHAR(80)  NOT NULL,
    timezone          VARCHAR(64)  NOT NULL DEFAULT 'UTC',
    distance_unit     VARCHAR(8)   NOT NULL DEFAULT 'km'   CHECK (distance_unit IN ('km', 'mi', 'nmi')),
    speed_unit        VARCHAR(8)   NOT NULL DEFAULT 'kph'  CHECK (speed_unit IN ('kph', 'mph', 'kn')),
    attributes        JSONB        NOT NULL DEFAULT '{}'::jsonb,
    created_at        TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_organizations_slug UNIQUE (slug)
);

CREATE TRIGGER trg_organizations_updated_at
    BEFORE UPDATE ON organizations
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE users (
    id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id      UUID         NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name                 VARCHAR(120) NOT NULL,
    email                VARCHAR(255) NOT NULL,
    password_hash        TEXT         NOT NULL,
    remember_token       VARCHAR(100) NULL,
    role                 VARCHAR(20)  NOT NULL CHECK (role IN ('owner', 'admin', 'manager', 'operator', 'viewer')),
    timezone             VARCHAR(64)  NULL,
    distance_unit        VARCHAR(8)   NULL CHECK (distance_unit IN ('km', 'mi', 'nmi')),
    speed_unit           VARCHAR(8)   NULL CHECK (speed_unit IN ('kph', 'mph', 'kn')),
    email_verified_at    TIMESTAMPTZ  NULL,
    disabled_at          TIMESTAMPTZ  NULL,
    last_login_at        TIMESTAMPTZ  NULL,
    password_changed_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    auth_version         INTEGER      NOT NULL DEFAULT 1,
    attributes           JSONB        NOT NULL DEFAULT '{}'::jsonb,
    created_at           TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at           TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX uq_users_email_lower ON users (LOWER(email));
CREATE INDEX idx_users_org_role ON users (organization_id, role) WHERE disabled_at IS NULL;

CREATE TRIGGER trg_users_updated_at
    BEFORE UPDATE ON users
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE groups (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id  UUID         NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    parent_id        UUID         NULL REFERENCES groups(id) ON DELETE SET NULL,
    name             VARCHAR(120) NOT NULL,
    description      TEXT         NOT NULL DEFAULT '',
    attributes       JSONB        NOT NULL DEFAULT '{}'::jsonb,
    created_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_groups_not_self_parent CHECK (parent_id IS NULL OR parent_id <> id),
    CONSTRAINT uq_groups_org_parent_name UNIQUE NULLS NOT DISTINCT (organization_id, parent_id, name)
);

CREATE INDEX idx_groups_org_id ON groups (organization_id);
CREATE INDEX idx_groups_parent_id ON groups (parent_id);

CREATE TRIGGER trg_groups_updated_at
    BEFORE UPDATE ON groups
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE group_memberships (
    organization_id  UUID        NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id          UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    group_id         UUID        NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, group_id)
);

CREATE INDEX idx_group_memberships_org_group ON group_memberships (organization_id, group_id);

CREATE TABLE api_tokens (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id  UUID         NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id          UUID         NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name             VARCHAR(100) NOT NULL,
    token_prefix     VARCHAR(24)  NOT NULL,
    token_hash       CHAR(64)     NOT NULL,
    scopes           TEXT[]       NOT NULL DEFAULT '{}',
    last_used_at     TIMESTAMPTZ  NULL,
    last_used_ip     INET         NULL,
    expires_at       TIMESTAMPTZ  NULL,
    revoked_at       TIMESTAMPTZ  NULL,
    created_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_api_tokens_hash UNIQUE (token_hash)
);

CREATE INDEX idx_api_tokens_user_active ON api_tokens (user_id) WHERE revoked_at IS NULL;
CREATE INDEX idx_api_tokens_org_id ON api_tokens (organization_id);

CREATE TABLE password_reset_tokens (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash   CHAR(64)    NOT NULL,
    expires_at   TIMESTAMPTZ NOT NULL,
    used_at      TIMESTAMPTZ NULL,
    requested_ip INET        NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_password_reset_tokens_hash UNIQUE (token_hash)
);

CREATE INDEX idx_password_reset_tokens_user ON password_reset_tokens (user_id) WHERE used_at IS NULL;

CREATE TABLE audit_logs (
    id               BIGSERIAL PRIMARY KEY,
    organization_id  UUID         NULL REFERENCES organizations(id) ON DELETE SET NULL,
    actor_user_id    UUID         NULL REFERENCES users(id) ON DELETE SET NULL,
    action           VARCHAR(64)  NOT NULL,
    target_type      VARCHAR(40)  NULL,
    target_id        TEXT         NULL,
    ip_address       INET         NULL,
    user_agent       TEXT         NOT NULL DEFAULT '',
    request_id       VARCHAR(64)  NOT NULL DEFAULT '',
    metadata         JSONB        NOT NULL DEFAULT '{}'::jsonb,
    created_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_audit_logs_org_created ON audit_logs (organization_id, created_at DESC);
CREATE INDEX idx_audit_logs_action_created ON audit_logs (action, created_at DESC);
`)
	return err
}
