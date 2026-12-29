# 02 — Authentication, Organizations, Groups, RBAC & API Tokens

## 1. Objective & Scope

Implement complete, multi-tenant-safe authentication, authorization, group scoping, API token management, and audit logging on top of the Step 01 foundation — covering **both** Inertia browser sessions and `/api/v1` bearer tokens.

### In Scope (Microstep 02)
- Multi-tenant **Organizations** (every user, group, and future fleet entity belongs to an `organization_id`)
- **Users** with login, logout, optional self-registration (`AUTH_REGISTRATION_ENABLED`), profile editing, password change, forgot/reset password via SMTP/Mailpit, and admin disable/enable
- **Groups** (hierarchical fleet folders mirroring Traccar Groups) + user-to-group assignments (foundation for device permissions in Step 03)
- **RBAC** roles (`owner`, `admin`, `manager`, `operator`, `viewer`) enforced via centralized Go policy structs + middleware
- **API Tokens** (`trc_live_<prefix>_<secret>`) stored strictly as **SHA-256 hashes** with scopes, expiration, `last_used_at`, and instant revocation
- **Redis login rate limiting** & account-enumeration-safe password resets
- **Security headers**, **CSRF protection** on Inertia mutations, **session fixation protection**
- **Audit log** table recording authentication and privilege events
- **Reverb private channel authorization** hook (`private-org.{org_id}.positions`, `private-user.{user_id}.notifications`)
- **Inertia React + shadcn/ui pages** for Auth, Settings (Profile, Security, API Tokens), and Admin (Users, Groups)
- **Unit, integration, feature, Vitest, and Playwright E2E tests**

### Explicitly Out of Scope (Deferred)
- Devices, Positions, Geofences, Events tables & CRUD (**Step 03**)
- TOTP/2FA & SSO/OIDC (future hardening extension — leave nullable hooks clean, do not implement yet)
- Outbound tracker auth/IMEI session handling (**Step 04**)
- User-configurable email/webhook alert rules (**Step 07**)

### Prerequisites
- Step 01 Exit Criteria 100% passing (`postgres` with PostGIS, `redis`, `mailpit` running; `internal/config` and `/health/ready` green)
- `docs/FRAMEWORK_NOTES.md` populated with verified `laravel/go` router, session, CSRF, DB, mailer, and test helper APIs

---

## 2. Traccar-to-Laravel-Go Auth & Permission Mapping

| Traccar Concept | Traccar Go Equivalent | Notes |
| :--- | :--- | :--- |
| `User.administrator` (`bool`) | Role `owner` / `admin` inside `organization_id` | Eliminates single global super-flag; supports clean multi-tenant orgs |
| `User.deviceReadonly` / `limitCommands` | Role permissions (`manager` / `operator` / `viewer`) | Centralized matrix in `app/policies/rbac.go` |
| `User` -> `Group` link (`tc_user_group`) | `group_memberships` (`user_id`, `group_id`, `access_level`) | Step 03 joins devices -> `group_id` against this table |
| `User` -> `Device` link | Added in Step 03 (`device_assignments`) | Allows direct per-device overrides when needed |
| `Session` cookie (`JSESSIONID`) | Laravel Go HTTP session stored in Redis | `HttpOnly`, `SameSite=Lax`, `Secure` in prod, rotated on login |
| Bearer JWT token (`POST /api/session/token`) | Opaque CSPRNG API Token stored as SHA-256 digest | Supports instant DB revocation without key-rotation gymnastics |
| `PermissionsService` | `app/policies` (`UserPolicy`, `GroupPolicy`, `ApiTokenPolicy`) | Single source of truth for Inertia props, REST API, and Reverb auth |
| `Server.registration` | `AUTH_REGISTRATION_ENABLED` env flag | Default `false` in production; first user created via seeder or CLI |

---

## 3. Roles & RBAC Permission Matrix

Each user holds exactly one role inside their organization.

| Permission Constant | `owner` | `admin` | `manager` | `operator` | `viewer` |
| :--- | :---: | :---: | :---: | :---: | :---: |
| `org:update` | Yes | Yes | No | No | No |
| `org:transfer_owner` | Yes | No | No | No | No |
| `users:read` | Yes | Yes | Assigned Groups | No | No |
| `users:create` / `users:update` | Yes | Yes (non-owner) | No | No | No |
| `users:disable` / `users:delete` | Yes | Yes (non-owner) | No | No | No |
| `groups:read` | All in org | All in org | Assigned + children | Assigned + children | Assigned + children |
| `groups:manage` (create/edit/delete/assign) | Yes | Yes | No | No | No |
| `tokens:manage_self` | Yes | Yes | Yes | Yes | Yes |
| `tokens:revoke_any` | Yes | Yes | No | No | No |
| `audit:read` | Yes | Yes | No | No | No |
| *Future Step 03/09:* `devices:read` | All | All | Assigned groups | Assigned groups | Assigned groups |
| *Future Step 03:* `devices:write` | Yes | Yes | Assigned groups | No | No |
| *Future Step 03:* `geofences:write` | Yes | Yes | Assigned groups | No | No |
| *Future Step 09:* `commands:send` | Yes | Yes | Assigned groups | Assigned groups | No |
| *Future Step 09:* `reports:read` | All | All | Assigned groups | Assigned groups | Assigned groups |

### Non-Negotiable Privilege Rules
1. An `admin` **cannot** demote, disable, delete, or change the password of an `owner`, nor assign the `owner` role.
2. No user can disable or delete **themselves** via `/admin/users` (prevents accidental lockout).
3. An organization **must always retain at least one active `owner`** (checked inside a DB transaction).
4. **Cross-tenant rule:** Requests targeting a UUID that belongs to another `organization_id` return **`404 Not Found`** (never `403`, to prevent UUID probing). Same-org unauthorized actions return **`403 Forbidden`**.
5. **Disabled user rule:** Setting `disabled_at IS NOT NULL` immediately invalidates active sessions (checked on every request against Redis/DB) and rejects all API tokens belonging to that user.

### Valid API Token Scopes

```text
devices:read      devices:write
positions:read    geofences:read    geofences:write
events:read       reports:read      commands:send
groups:read       users:read        admin:*
```

**Effective API Token Authority = `intersection(user role permissions, token scopes)`.**
A `viewer` creating a token with `admin:*` (which validation rejects anyway) could never elevate privileges above their own role.

---

## 4. Step 2.1 — Environment & Config Additions

Append to `.env.example` (and update local `.env`):

```dotenv
# Auth & Sessions (Step 02)
AUTH_REGISTRATION_ENABLED=false
SESSION_COOKIE_NAME=traccar_session
SESSION_TTL=24h
SESSION_REMEMBER_TTL=720h          # 30 days
SESSION_SECURE_COOKIE=false        # MUST be true in production (HTTPS)
AUTH_LOGIN_RATE_LIMIT=10           # max attempts per window per (IP + email)
AUTH_LOGIN_RATE_WINDOW=15m
AUTH_PASSWORD_MIN_LENGTH=12
AUTH_RESET_TOKEN_TTL=1h
AUTH_MAX_TOKENS_PER_USER=20

# Initial Admin Seeder (local/staging only — never hardcode real prod passwords in repo)
SEED_ORG_NAME="Demo Fleet"
SEED_ORG_SLUG="demo-fleet"
SEED_ADMIN_NAME="Fleet Owner"
SEED_ADMIN_EMAIL="admin@traccar-go.local"
SEED_ADMIN_PASSWORD="ChangeMeLocally123!"
```

Extend `internal/config/config.go` with these fields (preserving defaults so existing Step 01 `config_test.go` tests continue passing unchanged):
- `RegistrationEnabled bool` (`AUTH_REGISTRATION_ENABLED`, default `false`)
- `SessionCookieName string` (`SESSION_COOKIE_NAME`, default `"traccar_session"`)
- `SessionTTL time.Duration` (`SESSION_TTL`, default `24h`)
- `SessionRememberTTL time.Duration` (`SESSION_REMEMBER_TTL`, default `720h`)
- `SessionSecureCookie bool` (`SESSION_SECURE_COOKIE`, default `false`)
- `LoginRateLimit int` (`AUTH_LOGIN_RATE_LIMIT`, default `10`)
- `LoginRateWindow time.Duration` (`AUTH_LOGIN_RATE_WINDOW`, default `15m`)
- `PasswordMinLength int` (`AUTH_PASSWORD_MIN_LENGTH`, default `12`)
- `ResetTokenTTL time.Duration` (`AUTH_RESET_TOKEN_TTL`, default `1h`)
- `MaxTokensPerUser int` (`AUTH_MAX_TOKENS_PER_USER`, default `20`)

Add production guards in `Config.Validate()`:
- If `c.Env == "production" && !c.SessionSecureCookie` -> return error (`SESSION_SECURE_COOKIE must be true in production`)
- If `c.PasswordMinLength < 8 || c.PasswordMinLength > 128` -> return error
- If `c.LoginRateLimit < 1` -> return error
- If `c.MaxTokensPerUser < 1 || c.MaxTokensPerUser > 200` -> return error

---

## 5. Step 2.2 — Database Schema Migrations (`database/migrations/`)

Adapt filenames/wrappers to your migration runner recorded in `docs/FRAMEWORK_NOTES.md`, preserving exact column types, constraints, and indexes.

### `000002_auth_orgs_users_rbac.up.sql`

```sql
-- Reusable trigger helper for updated_at
CREATE OR REPLACE FUNCTION set_updated_at()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = NOW();
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

-- 1. Organizations (tenant root)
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

-- 2. Users
CREATE TABLE users (
    id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id      UUID         NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name                 VARCHAR(120) NOT NULL,
    email                VARCHAR(255) NOT NULL,
    password_hash        TEXT         NOT NULL,
    role                 VARCHAR(20)  NOT NULL CHECK (role IN ('owner', 'admin', 'manager', 'operator', 'viewer')),
    timezone             VARCHAR(64)  NULL, -- overrides org timezone when set
    distance_unit        VARCHAR(8)   NULL CHECK (distance_unit IN ('km', 'mi', 'nmi')),
    speed_unit           VARCHAR(8)   NULL CHECK (speed_unit IN ('kph', 'mph', 'kn')),
    email_verified_at    TIMESTAMPTZ  NULL,
    disabled_at          TIMESTAMPTZ  NULL,
    last_login_at        TIMESTAMPTZ  NULL,
    password_changed_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    auth_version         INTEGER      NOT NULL DEFAULT 1, -- increment to invalidate all live sessions
    attributes           JSONB        NOT NULL DEFAULT '{}'::jsonb,
    created_at           TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at           TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

-- Case-insensitive email uniqueness (global for clean email+password login)
CREATE UNIQUE INDEX uq_users_email_lower ON users (LOWER(email));
CREATE INDEX idx_users_org_role ON users (organization_id, role) WHERE disabled_at IS NULL;

CREATE TRIGGER trg_users_updated_at
    BEFORE UPDATE ON users
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 3. Hierarchical Fleet Groups (mirrored by Traccar Groups)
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

-- 4. Group Memberships (scoping manager/operator/viewer access)
CREATE TABLE group_memberships (
    organization_id  UUID        NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id          UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    group_id         UUID        NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, group_id)
);

CREATE INDEX idx_group_memberships_org_group ON group_memberships (organization_id, group_id);

-- 5. API Tokens (opaque CSPRNG secret stored ONLY as SHA-256 hex digest)
CREATE TABLE api_tokens (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id  UUID         NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id          UUID         NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name             VARCHAR(100) NOT NULL,
    token_prefix     VARCHAR(24)  NOT NULL, -- e.g. trc_live_9f2a1c4b (non-secret display)
    token_hash       CHAR(64)     NOT NULL, -- lowercase hex SHA-256 of full token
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

-- 6. Password Reset Tokens (single-use, SHA-256 hashed)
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

-- 7. Security & Admin Audit Logs (append-only)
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
    metadata         JSONB        NOT NULL DEFAULT '{}'::jsonb, -- never store passwords/tokens!
    created_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_audit_logs_org_created ON audit_logs (organization_id, created_at DESC);
CREATE INDEX idx_audit_logs_action_created ON audit_logs (action, created_at DESC);
```

### `000002_auth_orgs_users_rbac.down.sql`

```sql
DROP TABLE IF EXISTS audit_logs;
DROP TABLE IF EXISTS password_reset_tokens;
DROP TABLE IF EXISTS api_tokens;
DROP TABLE IF EXISTS group_memberships;
DROP TABLE IF EXISTS groups;
DROP TABLE IF EXISTS users;
DROP TABLE IF EXISTS organizations;
DROP FUNCTION IF EXISTS set_updated_at();
```

### Group Cycle Protection Note
When updating `groups.parent_id`, check via a recursive CTE inside a transaction that the new `parent_id` is **in the same `organization_id`** and is **not a descendant of `group.id`**. Otherwise reject with `422 validation_failed` (`"group_cycle"`). Also verify in `group_memberships` inserts that `user.organization_id == group.organization_id`.

---

## 6. Step 2.3 — Crypto Utilities & RBAC Core (Pure Go, `internal/auth/` & `app/policies/`)

Add `golang.org/x/crypto` if not already in `go.mod`:
```bash
go get golang.org/x/crypto
```

### 6.1 `internal/auth/password.go` — Argon2id Password Hashing

*(If `laravel/go` already ships an Argon2id hasher confirmed in `FRAMEWORK_NOTES.md`, wrap it behind this same `PasswordHasher` interface; otherwise use this stdlib + `x/crypto/argon2` implementation.)*

Format stored in `users.password_hash`:
`$argon2id$v=19$m=65536,t=3,p=2$<base64-salt>$<base64-hash>`

Required functions:
- `HashPassword(plain string) (string, error)` — 16-byte `crypto/rand` salt, `m=65536`, `t=3`, `p=2`, `keyLen=32`.
- `VerifyPassword(plain, encoded string) (bool, error)` — parses parameters, derives key, compares with `subtle.ConstantTimeCompare`.
- `ValidatePasswordPolicy(plain string, minLen int) error` — rejects empty, `< minLen`, or `> 128` bytes (DoS protection). Rejects whitespace-only strings.
- Expose a precomputed `DummyHash` constant at startup so login checks against nonexistent emails run Argon2id anyway (prevents timing-based email enumeration).

### 6.2 `internal/auth/token.go` — Opaque API & Reset Tokens

```go
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
)

const TokenPrefixLive = "trc_live_"

var ValidScopes = []string{
	"devices:read",
	"devices:write",
	"positions:read",
	"geofences:read",
	"geofences:write",
	"events:read",
	"reports:read",
	"commands:send",
	"groups:read",
	"users:read",
	"admin:*",
}

type GeneratedToken struct {
	Plaintext string // Returned ONCE to caller; never logged or stored
	Prefix    string // Safe display identifier, e.g. "trc_live_ab12cd34"
	Hash      string // Lowercase hex SHA-256 stored in DB
}

func GenerateAPIToken() (GeneratedToken, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return GeneratedToken{}, fmt.Errorf("generate token entropy: %w", err)
	}
	encoded := base64.RawURLEncoding.EncodeToString(raw)
	prefixBytes := make([]byte, 4)
	if _, err := rand.Read(prefixBytes); err != nil {
		return GeneratedToken{}, fmt.Errorf("generate token prefix: %w", err)
	}
	shortID := hex.EncodeToString(prefixBytes)
	prefix := TokenPrefixLive + shortID
	plaintext := prefix + "_" + encoded

	return GeneratedToken{
		Plaintext: plaintext,
		Prefix:    prefix,
		Hash:      HashToken(plaintext),
	}, nil
}

func GenerateResetToken() (plaintext, hash string, err error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", fmt.Errorf("generate reset token: %w", err)
	}
	plaintext = base64.RawURLEncoding.EncodeToString(raw)
	return plaintext, HashToken(plaintext), nil
}

func HashToken(plaintext string) string {
	sum := sha256.Sum256([]byte(plaintext))
	return hex.EncodeToString(sum[:])
}

func ConstantTimeHashEqual(a, b string) bool {
	if len(a) != len(b) || len(a) == 0 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func ExtractBearerToken(authHeader string) (string, bool) {
	scheme, token, ok := strings.Cut(strings.TrimSpace(authHeader), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return "", false
	}
	return token, true
}

func ValidateScopes(scopes []string) ([]string, error) {
	if len(scopes) == 0 {
		return nil, errors.New("at least one scope is required")
	}
	seen := make(map[string]struct{}, len(scopes))
	out := make([]string, 0, len(scopes))
	for _, s := range scopes {
		s = strings.TrimSpace(s)
		if !slices.Contains(ValidScopes, s) {
			return nil, fmt.Errorf("unknown token scope %q", s)
		}
		if _, dup := seen[s]; !dup {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	return out, nil
}

func HasScope(granted []string, required string) bool {
	return slices.Contains(granted, "admin:*") || slices.Contains(granted, required)
}
```

### 6.3 `app/policies/rbac.go` — Role & Principal Policy Engine

Define:
- `type Role string` with constants `RoleOwner`, `RoleAdmin`, `RoleManager`, `RoleOperator`, `RoleViewer`
- `type Permission string` matching the table in Section 3
- `type Principal struct { UserID, OrgID uuid.UUID; Role Role; AuthMethod string; TokenScopes []string; AuthVersion int; GroupIDs []uuid.UUID }`
- `Can(p Principal, perm Permission) bool`:
  1. Verify `roleAllows(p.Role, perm)`.
  2. If `p.AuthMethod == "token"`, also verify `tokenAllows(p.TokenScopes, perm)`.
  3. Return `true` only when **both** allow.
- `CanManageUser(actor Principal, targetRole Role, targetOrgID uuid.UUID, targetUserID uuid.UUID) (allowed bool, status int)`:
  - If `actor.OrgID != targetOrgID` -> `(false, http.StatusNotFound)`
  - If `actor.Role == RoleOwner` -> `(true, http.StatusOK)` *(block self-disable separately in service)*
  - If `actor.Role == RoleAdmin && targetRole != RoleOwner` -> `(true, http.StatusOK)`
  - Otherwise -> `(false, http.StatusForbidden)`
- `CanAssignRole(actorRole, newRole Role) bool`
  - Only `owner` may assign `owner`. `admin` may assign `admin|manager|operator|viewer`. Others: `false`.
- `CanAccessGroup(actor Principal, groupOrgID, groupID uuid.UUID) (allowed bool, status int)`:
  - Different org -> `(false, 404)`
  - `owner` / `admin` -> `(true, 200)`
  - Others -> check `slices.Contains(actor.GroupIDs, groupID)` (note: load **descendant** group IDs too via recursive CTE when building `Principal.GroupIDs`!).
- `CanAuthorizeChannel(actor Principal, channelName string) bool`:
  - `private-org.<uuid>.positions` -> allowed iff `actor.OrgID == uuid`
  - `private-user.<uuid>.notifications` -> allowed iff `actor.UserID == uuid`
  - `private-group.<uuid>.positions` -> allowed iff group is in actor's accessible groups in same org
  - All other channels -> `false` (default deny).

---

## 7. Step 2.4 — Repositories & Services

Create clean interfaces inside `app/repositories/` and `app/services/` using parameterized SQL (`$1, $2...`):

- `OrganizationRepo`: `Create`, `FindByID`, `FindBySlug`, `UpdateSettings`
- `UserRepo`: `Create`, `FindByID`, `FindByEmail` (uses `LOWER(email)`), `ListByOrg` (paginated + search + role filter), `UpdateProfile`, `UpdateAdminFields`, `UpdatePassword` (increments `auth_version`), `Disable`/`Enable` (increments `auth_version`), `CountActiveOwnersTx`
- `GroupRepo`: `Create`, `FindByID`, `ListTreeByOrg`, `Update`, `Delete`, `GetAccessibleGroupIDs` (recursive CTE returning assigned groups + all descendants), `WouldCreateCycleTx`, `ReplaceUserMembershipsTx`
- `TokenRepo`: `Create`, `FindActiveByHash` (joins `users`, rejects revoked, expired, or disabled user), `ListByUser`, `Revoke` (scoped to `org_id` + optional `user_id`), `TouchLastUsed` (debounced: update only if `last_used_at IS NULL OR last_used_at < NOW() - INTERVAL '5 minutes'`)
- `PasswordResetRepo`: `Create`, `ConsumeByHashTx` (atomic `UPDATE ... WHERE used_at IS NULL AND expires_at > NOW() RETURNING user_id`)
- `AuditRepo`: `Append` (never fails the user's primary flow only if explicitly documented; for security mutations prefer transactional append or warn-logged fallback)

### Key Transactional Rules
1. **Register (`AUTH_REGISTRATION_ENABLED=true` only):** inside one DB transaction create `organization` -> create first `user` with `role = 'owner'` -> emit `audit_logs` (`user.registered`).
2. **Disable / Delete / Demote User:** `SELECT` active owner count with `FOR UPDATE` on org's owner rows -> reject with `422 last_owner` if this would drop active owners to `0`.
3. **Password Reset Complete:** atomically consume token -> update `users.password_hash`, `password_changed_at = NOW()`, `auth_version = auth_version + 1` -> invalidate all other unused reset tokens for that user -> log `password.reset_completed`.
4. **Admin Password Reset / Role Change:** increment `auth_version` so stale browser sessions immediately re-authenticate on next request.

---

## 8. Step 2.5 — Redis Login Rate Limiter & Auth Middleware

### Redis Rate Limiter (`internal/auth/ratelimit.go`)
- Key: `rl:login:<sha256(lower(email)|client_ip)>` (avoid raw emails in Redis keys)
- Also track per-IP ceiling: `rl:login:ip:<client_ip>` (e.g., `5 * AUTH_LOGIN_RATE_LIMIT` per window) so password-spraying across many emails from one IP is blocked too.
- Atomic Lua script (or `MULTI` `INCR` + `EXPIRE` on count==1) returning `(allowed bool, remaining int, retryAfter time.Duration)`.
- On login success, clear the `(email, ip)` failure bucket.
- If exceeded, respond `429 Too Many Requests` with `Retry-After` header and JSON code `rate_limited`.
- Also rate-limit `POST /forgot-password` (5 requests / 15m per IP) and `POST /register` (5 requests / hour per IP).

### Middleware Stack (`app/http/middleware/`)
1. **`RequestID`**: reads safe `X-Request-ID` or generates UUID/ULID; sets response header & request context.
2. **`SecurityHeaders`**:
   - `X-Content-Type-Options: nosniff`
   - `X-Frame-Options: DENY`
   - `Referrer-Policy: strict-origin-when-cross-origin`
   - `Permissions-Policy: geolocation=(), camera=(), microphone=()`
   - Baseline `Content-Security-Policy` allowing `'self'`, configured `MAP_STYLE_URL` origin, and `REVERB_*` WS origin (`ws:`/`wss:`).
3. **`AuthenticateSession`**: reads Redis session cookie, loads user (cached briefly in Redis `auth:user:<id>` with 30s TTL, evicted on update/disable/role/password change!), verifies `user.DisabledAt == nil` and `session.AuthVersion == user.AuthVersion`. Attaches `Principal` to context.
4. **`AuthenticateToken`** (for `/api/v1/*` routes, accepts **either** valid Bearer token **or** authenticated browser session so UI/API share seamlessly): hashes Bearer token -> `TokenRepo.FindActiveByHash` -> checks expiry/revocation/user disabled -> attaches `Principal` with `AuthMethod: "token"` & `TokenScopes`.
5. **`RequireAuth` / `RequirePermission(perm)`**: returns Inertia redirect to `/login` (browser) or `401`/`403` JSON envelope (`/api/v1` or `Accept: application/json`).
6. **`CSRF`** (enabled on state-changing web/Inertia cookie routes; skipped **only** when request authenticated strictly via `Authorization: Bearer` header).

---

## 9. Step 2.6 — HTTP, Inertia & REST Route Specification

### Inertia Web Routes (`routes/web.go`)

| Method | Path | Middleware | Action / Inertia Page |
| :--- | :--- | :--- | :--- |
| `GET` | `/login` | `guest` | Render `Auth/Login` |
| `POST` | `/login` | `guest`, `rate_limit` | Authenticate, regenerate session, redirect `/` |
| `POST` | `/logout` | `auth` | Revoke session, clear cookie, redirect `/login` |
| `GET` | `/register` | `guest` | Render `Auth/Register` (`404` if `AUTH_REGISTRATION_ENABLED=false`) |
| `POST` | `/register` | `guest`, `rate_limit` | Create org + owner user, login, redirect `/` |
| `GET` | `/forgot-password` | `guest` | Render `Auth/ForgotPassword` |
| `POST` | `/forgot-password` | `guest`, `rate_limit` | Send reset email (Mailpit locally); always return neutral success |
| `GET` | `/reset-password/:token` | `guest` | Render `Auth/ResetPassword` |
| `POST` | `/reset-password` | `guest`, `rate_limit` | Validate token + new password, rotate `auth_version` |
| `GET` | `/settings/profile` | `auth` | Render `Settings/Profile` |
| `PUT` | `/settings/profile` | `auth` | Update name, timezone, distance/speed units |
| `GET` | `/settings/security` | `auth` | Render `Settings/Security` |
| `PUT` | `/settings/password` | `auth` | Verify current password, update hash, rotate sessions |
| `GET` | `/settings/tokens` | `auth` | Render `Settings/ApiTokens` |
| `POST` | `/settings/tokens` | `auth` | Create token; flash `newToken` plaintext **once** |
| `DELETE` | `/settings/tokens/:id` | `auth` | Revoke own token (or any org token if `tokens:revoke_any`) |
| `GET` | `/admin/users` | `auth`, `users:read` | Render `Admin/Users` (paginated, filterable) |
| `POST` | `/admin/users` | `auth`, `users:create` | Create user inside caller's org |
| `PUT` | `/admin/users/:id` | `auth`, `users:update` | Update role/profile/group assignments |
| `POST` | `/admin/users/:id/disable` | `auth`, `users:disable` | Disable user & invalidate live sessions |
| `POST` | `/admin/users/:id/enable` | `auth`, `users:disable` | Re-enable user |
| `GET` | `/admin/groups` | `auth`, `groups:read` | Render `Admin/Groups` (tree view) |
| `POST` | `/admin/groups` | `auth`, `groups:manage` | Create group |
| `PUT` | `/admin/groups/:id` | `auth`, `groups:manage` | Update group / reparent (cycle-checked) |
| `DELETE` | `/admin/groups/:id` | `auth`, `groups:manage` | Delete group |

### REST API Routes (`/api/v1/...`)

| Method | Path | Scope / Permission | Success Status |
| :--- | :--- | :--- | :--- |
| `GET` | `/api/v1/me` | authenticated | `200` (`id`, `org`, `role`, `permissions[]`, `preferences`) |
| `GET` | `/api/v1/users` | `users:read` | `200` (paginated DTOs — never `password_hash`) |
| `POST` | `/api/v1/users` | `users:create` | `201` |
| `GET` | `/api/v1/users/:id` | `users:read` | `200` / `404` cross-org |
| `PATCH` | `/api/v1/users/:id` | `users:update` | `200` / `403` / `404` |
| `DELETE` | `/api/v1/users/:id` | `users:delete` | `204` / `422 last_owner` |
| `GET` | `/api/v1/groups` | `groups:read` | `200` (scoped tree list) |
| `POST` | `/api/v1/groups` | `groups:manage` | `201` |
| `PATCH` | `/api/v1/groups/:id` | `groups:manage` | `200` / `422 group_cycle` |
| `DELETE` | `/api/v1/groups/:id` | `groups:manage` | `204` |
| `GET` | `/api/v1/tokens` | `tokens:manage_self` | `200` (prefix/metadata only — never plaintext/hash) |
| `POST` | `/api/v1/tokens` | `tokens:manage_self` | `201` (includes `token` field ONCE) |
| `DELETE` | `/api/v1/tokens/:id` | `tokens:manage_self` | `204` |
| `GET` | `/api/v1/audit-logs` | `audit:read` | `200` (paginated, filter by `action`, `actor_user_id`, date range) |

### Reverb Channel Authorization (`routes/channels.go`)
- `private-org.{orgId}.positions` -> `policies.CanAuthorizeChannel(principal, channel)`
- `private-user.{userId}.notifications` -> `policies.CanAuthorizeChannel(principal, channel)`
- `private-group.{groupId}.positions` -> verify group belongs to `principal.OrgID` and is in `principal.GroupIDs` (or `owner`/`admin`).

### Standard Auth Error Codes

| HTTP | `error.code` | When Returned |
| :--- | :--- | :--- |
| `401` | `unauthenticated` | Missing/expired session or invalid/revoked Bearer token |
| `401` | `invalid_credentials` | Wrong email or password (never distinguish which!) |
| `403` | `forbidden` | Same-org request lacking role permission or token scope |
| `404` | `not_found` | Nonexistent resource **or** cross-organization UUID |
| `409` | `email_taken` | Duplicate email on admin user create / registration |
| `422` | `validation_failed` | Invalid fields, bad scope, password policy failure |
| `422` | `last_owner` | Action would leave org with zero active owners |
| `422` | `group_cycle` | Reparenting group under itself or descendant |
| `422` | `invalid_reset_token` | Expired, used, or unknown reset token |
| `429` | `rate_limited` | Exceeded login/register/reset rate limit |

---

## 10. Step 2.7 — Dev Admin Seeder

Create `database/seeders/auth_seeder.go` (runnable via `make seed`, idempotent via `ON CONFLICT DO NOTHING`):
- Reads `SEED_ORG_NAME`, `SEED_ORG_SLUG`, `SEED_ADMIN_NAME`, `SEED_ADMIN_EMAIL`, `SEED_ADMIN_PASSWORD`.
- Refuses to run when `APP_ENV=production` unless an explicit `--allow-prod` flag is passed.
- Creates default org + `owner` user + one root group `"Default Fleet"` + assigns owner to it.
- Never overwrites an existing user's password on re-run.

---

## 11. Step 2.8 — Inertia React + TypeScript + shadcn/ui Frontend

### Install Additional shadcn/ui Components
```bash
pnpm dlx shadcn@latest add input label dialog alert-dialog dropdown-menu table select checkbox tabs avatar badge sheet
```

### Shared Inertia Props (`resources/js/types/index.ts`)
Extend `AppSharedProps`:
```ts
export type Role = 'owner' | 'admin' | 'manager' | 'operator' | 'viewer';

export interface AuthUserDTO {
  id: string;
  organization_id: string;
  organization_name: string;
  name: string;
  email: string;
  role: Role;
  timezone: string;
  distance_unit: 'km' | 'mi' | 'nmi';
  speed_unit: 'kph' | 'mph' | 'kn';
  permissions: string[];
}

export interface ApiTokenDTO {
  id: string;
  name: string;
  token_prefix: string;
  scopes: string[];
  last_used_at: string | null;
  expires_at: string | null;
  revoked_at: string | null;
  created_at: string;
}

export interface GroupDTO {
  id: string;
  parent_id: string | null;
  name: string;
  description: string;
  children?: GroupDTO[];
}

export interface AppSharedProps {
  appName: string;
  mapStyleUrl: string;
  version: string;
  auth: { user: AuthUserDTO | null };
  flash: {
    success?: string;
    error?: string;
    newToken?: string; // Shown once in dialog, cleared immediately on next visit
  };
  features: {
    registrationEnabled: boolean;
  };
}
```

### Permission Helper (`resources/js/lib/auth.ts`)
```ts
import type { AuthUserDTO } from '@/types';

export function can(user: AuthUserDTO | null | undefined, permission: string): boolean {
  if (!user) return false;
  return user.permissions.includes(permission);
}
```
*(Note: UI hiding is strictly UX convenience — backend policies always enforce real security.)*

### Pages to Build (`resources/js/pages/...`)
1. `Auth/Login.tsx` — email, password, `remember me` checkbox, submit loading state, inline 401/429 error alert, conditional link to `/register` (only if `features.registrationEnabled`), link to `/forgot-password`.
2. `Auth/Register.tsx` — org name, name, email, password, password confirmation.
3. `Auth/ForgotPassword.tsx` — email input, always shows calm confirmation message after submit.
4. `Auth/ResetPassword.tsx` — new password + confirm, handles invalid/expired token error cleanly.
5. `Settings/Profile.tsx` — name, timezone dropdown (IANA list via `Intl.supportedValuesOf('timeZone')`), distance/speed unit selectors.
6. `Settings/Security.tsx` — current password, new password, confirm; clear notice that other active browser sessions will be signed out.
7. `Settings/ApiTokens.tsx` — token table (prefix, scopes badges, last used, expiry, status, revoke confirm dialog), "Create Token" modal with multi-scope checkboxes and expiry picker, **one-time reveal modal** with Copy button & explicit warning `"This token will not be shown again."`
8. `Admin/Users.tsx` — paginated table with search + role filter, Create/Edit User dialog (role selector filtered by caller's role, group checkboxes), Disable/Enable confirmation dialog, clear error toast for `last_owner`.
9. `Admin/Groups.tsx` — indented tree list of groups, Create/Edit/Delete modal with parent group selector (prevent selecting self in dropdown + handle server `422 group_cycle`).
10. Update `components/layout/AppShell.tsx` — show user menu (`Profile`, `Security`, `API Tokens`, `Sign out`), show `Admin -> Users / Groups` nav items only when `can(user, 'users:read')` / `can(user, 'groups:read')`.

---

## 12. Step 2.9 — Ordered Atomic Sub-Tasks for Antigravity IDE

Execute in three clean passes (see `ANTIGRAVITY_WORKFLOW.md` Prompt C):

- **Pass 1 (Backend Foundation)**
  - `2.1` Extend `internal/config/config.go` + `.env.example` + add Step 02 config validation tests
  - `2.2` Add `000002_auth_orgs_users_rbac.{up,down}.sql` migrations
  - `2.3` Implement `internal/auth/password.go`, `internal/auth/token.go`, and `app/policies/rbac.go`
  - `2.4` Implement repositories (`app/repositories/...`) + unit tests + `tests/integration/auth_db_test.go`
- **Pass 2 (HTTP, Security & Feature Tests)**
  - `2.5` Implement `internal/auth/ratelimit.go` (Redis) + `app/services/` (`AuthService`, `UserService`, `GroupService`, `TokenService`, `AuditService`)
  - `2.6` Implement middleware (`RequestID`, `SecurityHeaders`, `AuthenticateSession`, `AuthenticateToken`, `RequirePermission`, `CSRF`) + Reverb channel auth
  - `2.7` Wire Inertia controllers, `/api/v1` REST controllers, `database/seeders/auth_seeder.go`, and routes
  - `2.8` Write & run `tests/feature/auth_flow_test.go`
- **Pass 3 (Frontend & E2E)**
  - `2.9` Install shadcn/ui components, add TS DTOs (`types/index.ts`), `lib/auth.ts`, Zod schemas
  - `2.10` Implement Auth + Settings + Admin Inertia pages & update `AppShell`
  - `2.11` Write Vitest unit tests (`resources/js/lib/__tests__/auth.test.ts` + form validation tests)
  - `2.12` Write & run Playwright `tests/e2e/auth.spec.ts`

---

## 13. Step 2.10 — Automated Testing Suite Blueprint

### 13.1 Unit Tests (`internal/auth/token_test.go`, `password_test.go`, `app/policies/rbac_test.go`)
Must assert:
- `HashPassword` produces unique salted `$argon2id$` strings for identical passwords.
- `VerifyPassword` returns `true` for match, `false` for mismatch, error/false for malformed hash.
- `ValidatePasswordPolicy` enforces min length (`12`), max length (`128`), and rejects whitespace-only strings.
- `GenerateAPIToken` yields `trc_live_` prefix, unique values across 100 calls, 64-char hex SHA-256 digest matching `HashToken(plaintext)`.
- `ExtractBearerToken` handles `Bearer`, `bearer`, extra whitespace, missing scheme, empty token.
- `ValidateScopes` deduplicates valid scopes, rejects empty list and unknown scope strings.
- `rbac_test.go` table-driven test verifying **every role x permission cell** in Section 3, plus:
  - Token scope intersection (a `viewer` token never grants `users:read`, an `owner` token with only `devices:read` denies `users:read`).
  - `CanManageUser`: cross-org returns `(false, 404)`, `admin` vs `owner` returns `(false, 403)`, `owner` vs `admin` returns `(true, 200)`.
  - `CanAuthorizeChannel`: rejects mismatched org, mismatched user, and unknown channel patterns.

### 13.2 Integration Tests (`tests/integration/auth_db_test.go`) — `//go:build integration`
Against real `postgres_test` + `redis`:
- Migrations apply `up`, roll back `down`, and re-apply `up` cleanly with zero orphan tables/triggers.
- Case-insensitive unique email index rejects `Alice@Example.com` when `alice@example.com` exists.
- Creating a group with `parent_id = self` fails DB check constraint.
- `GroupRepo.WouldCreateCycleTx` detects both direct (A -> B -> A) and 3-node (A -> B -> C -> A) cycles.
- `GroupRepo.GetAccessibleGroupIDs` returns assigned root group and all nested child groups, and never leaks sibling or other-org groups.
- `PasswordResetRepo.ConsumeByHashTx` succeeds exactly once even under 2 concurrent goroutines (`sync.WaitGroup` race check).
- `TokenRepo.FindActiveByHash` rejects revoked tokens, expired tokens, and tokens belonging to disabled users.
- Redis `RateLimiter` allows `N` attempts, blocks attempt `N+1` with positive `RetryAfter`, and resets after `Clear`.

### 13.3 HTTP Feature Tests (`tests/feature/auth_flow_test.go`)
Using `laraveltest` / `httptest` against isolated test DB + Redis + Mailpit (or fake mailer):
- `POST /login` valid -> `302`/`200`, cookie has `HttpOnly` & `SameSite=Lax`, session ID changed from pre-login cookie, `audit_logs` has `auth.login.succeeded`.
- `POST /login` wrong password & nonexistent email -> identical `invalid_credentials` message/status (no email enumeration), `audit_logs` records failure.
- `POST /login` repeated failures past limit -> `429 rate_limited` + `Retry-After` header.
- `GET /admin/users` unauthenticated -> redirect `/login` (browser) or `401` (`/api/v1/users`).
- `GET /api/v1/users` with `viewer` session -> `403 forbidden`.
- `GET /api/v1/users/:otherOrgUserID` with `orgA` `owner` -> **`404 not_found`** (tenant isolation!).
- `POST /api/v1/users` by `admin` with `role: "owner"` -> `403 forbidden`.
- `POST /admin/users/:onlyOwnerID/disable` -> `422 last_owner`.
- Disabling an active user -> that user's **existing session cookie AND existing API token** immediately fail with `401` on next request.
- `POST /settings/tokens` -> plaintext returned once; `GET /api/v1/tokens` never contains plaintext or `token_hash`.
- `GET /api/v1/me` with valid Bearer token (`devices:read` scope) -> `200`; `GET /api/v1/users` with same token -> `403`.
- `DELETE /api/v1/tokens/:id` -> immediate `401` on subsequent Bearer request.
- `POST /forgot-password` for real & fake email -> identical `200`/success response; real email sends reset link to Mailpit containing non-logged token; consuming reset token changes password, invalidates old session (`auth_version`), and second use returns `422 invalid_reset_token`.
- Reverb channel auth rejects `private-org.<otherOrg>.positions` and accepts `private-org.<ownOrg>.positions`.
- Security headers (`X-Content-Type-Options`, `X-Frame-Options`, `Referrer-Policy`) present on responses.
- `GET /register` returns `404` when `AUTH_REGISTRATION_ENABLED=false`.

### 13.4 Frontend Unit Tests (Vitest)
- `can()` returns `false` for `null` user, `true`/`false` accurately for permissions array.
- Login & password-reset Zod schemas reject short passwords (< 12 chars), mismatched confirmation, malformed emails.
- API Token creation form prevents submitting zero scopes.

### 13.5 Playwright E2E (`tests/e2e/auth.spec.ts`)
1. Visiting `/admin/users` logged out redirects to `/login`.
2. Logging in with wrong password shows generic error banner (zero stack traces).
3. Logging in with seeded owner credentials lands on app shell showing owner's name & `Admin` links.
4. Creating an API token displays the `trc_live_...` secret in the reveal modal; closing modal and reloading `/settings/tokens` confirms only the short prefix appears, never the full secret.
5. Revoking the token removes its active status cleanly across reload.
6. Creating a `viewer` user via `/admin/users`, logging out, logging in as that viewer -> verifies `Admin` links are hidden and direct navigation to `/admin/users` renders `403`/access denied (not an empty page or crash).
7. Zero browser console errors throughout.

---

## 14. Step 2.11 — Troubleshooting Playbook

| Symptom | Likely Cause | Fix |
| :--- | :--- | :--- |
| Session drops immediately after login on `http://127.0.0.1:8000` | `SESSION_SECURE_COOKIE=true` on plain HTTP | Set `SESSION_SECURE_COOKIE=false` in local `.env` (keep `true` in production) |
| CSRF `419`/`403` on Inertia `POST` forms | Mixed `localhost` vs `127.0.0.1`, or CSRF header missing in Inertia setup | Match `APP_URL` to browser URL; check `laravel/go` CSRF cookie name in `FRAMEWORK_NOTES.md` |
| `last_owner` blocks legitimate demotion | Other owner is disabled (`disabled_at IS NOT NULL`) | Check `WHERE disabled_at IS NULL AND role = 'owner'` |
| `group_memberships` fails silently across orgs | Missing service-layer check | Validate `group.organization_id == user.organization_id` inside transaction before insert |
| Token still works after user disabled | Cached user/auth record in Redis wasn't evicted | Call `authCache.Invalidate(userID)` on disable, role change, and password change |
| Password reset email not arriving locally | Wrong `MAIL_PORT` or Mailpit stopped | Confirm `docker compose ps` shows Mailpit healthy; view inbox at `http://localhost:8025` |

---

## 15. Microstep 2 Exit Criteria Checklist

Complete every item before starting **Microstep 03 (`03-database-schema-and-models.md`)**:

- [ ] `docs/FRAMEWORK_NOTES.md` accurately reflects `laravel/go` session, CSRF, DB, mailer, and test APIs
- [ ] `000002_auth_orgs_users_rbac.{up,down}.sql` migrates cleanly up -> down -> up
- [ ] Dev seeder creates default org, active owner, and root group idempotently
- [ ] Login, logout, disabled-user eviction, session rotation, and login rate limiting work end-to-end
- [ ] Password reset delivers email to Mailpit and token is single-use + SHA-256 hashed
- [ ] API tokens display plaintext once, store only SHA-256 digest, enforce scope intersection, and revoke instantly
- [ ] Cross-org UUID requests return `404`; same-org unauthorized requests return `403`
- [ ] Reverb private channel auth validates org/user/group ownership
- [ ] All Inertia Auth, Settings, and Admin pages work cleanly with dark mode, loading, empty, and error states
- [ ] `make test-unit`, `make test-integration`, feature tests, `pnpm tsc --noEmit`, `pnpm vitest run`, `pnpm build`, and `tests/e2e/auth.spec.ts` all pass green
- [ ] `git diff` audited against `AGENTS.md` (zero plaintext secrets, zero SQL concat, zero future-step code)
