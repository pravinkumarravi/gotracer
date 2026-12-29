package repositories

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"app/models"
)

var (
	ErrNotFound = errors.New("record not found")
	ErrConflict = errors.New("record conflict")
)

// Executor matches *sql.DB and *sql.Tx so repository methods work standalone or
// inside transactions.
type Executor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// OrganizationRepo handles tenant organization persistence.
type OrganizationRepo struct {
	db Executor
}

func NewOrganizationRepo(db Executor) *OrganizationRepo {
	return &OrganizationRepo{db: db}
}

func (r *OrganizationRepo) Create(ctx context.Context, org *models.Organization) error {
	if org.Timezone == "" {
		org.Timezone = "UTC"
	}
	if org.DistanceUnit == "" {
		org.DistanceUnit = "km"
	}
	if org.SpeedUnit == "" {
		org.SpeedUnit = "kph"
	}
	if len(org.Attributes) == 0 {
		org.Attributes = json.RawMessage(`{}`)
	}

	err := r.db.QueryRowContext(ctx, `
		INSERT INTO organizations (name, slug, timezone, distance_unit, speed_unit, attributes)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, created_at, updated_at
	`, org.Name, org.Slug, org.Timezone, org.DistanceUnit, org.SpeedUnit, org.Attributes).
		Scan(&org.ID, &org.CreatedAt, &org.UpdatedAt)
	if err != nil {
		return fmt.Errorf("create organization: %w", err)
	}
	return nil
}

func (r *OrganizationRepo) FindByID(ctx context.Context, id uuid.UUID) (*models.Organization, error) {
	var o models.Organization
	err := r.db.QueryRowContext(ctx, `
		SELECT id, name, slug, timezone, distance_unit, speed_unit, attributes, created_at, updated_at
		FROM organizations
		WHERE id = $1
	`, id).Scan(&o.ID, &o.Name, &o.Slug, &o.Timezone, &o.DistanceUnit, &o.SpeedUnit, &o.Attributes, &o.CreatedAt, &o.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find organization by id: %w", err)
	}
	return &o, nil
}

func (r *OrganizationRepo) FindBySlug(ctx context.Context, slug string) (*models.Organization, error) {
	var o models.Organization
	err := r.db.QueryRowContext(ctx, `
		SELECT id, name, slug, timezone, distance_unit, speed_unit, attributes, created_at, updated_at
		FROM organizations
		WHERE slug = $1
	`, slug).Scan(&o.ID, &o.Name, &o.Slug, &o.Timezone, &o.DistanceUnit, &o.SpeedUnit, &o.Attributes, &o.CreatedAt, &o.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find organization by slug: %w", err)
	}
	return &o, nil
}

// UserListFilter configures paginated, tenant-scoped user queries.
type UserListFilter struct {
	Search string
	Role   string
	Limit  int
	Offset int
}

// UserRepo handles tenant-scoped user persistence.
type UserRepo struct {
	db Executor
}

func NewUserRepo(db Executor) *UserRepo {
	return &UserRepo{db: db}
}

const userSelectCols = `
	id, organization_id, name, email, password_hash, remember_token, role,
	timezone, distance_unit, speed_unit, email_verified_at, disabled_at,
	last_login_at, password_changed_at, auth_version, attributes, created_at, updated_at
`

func scanUser(scanner interface{ Scan(dest ...any) error }) (*models.User, error) {
	var u models.User
	err := scanner.Scan(
		&u.ID, &u.OrganizationID, &u.Name, &u.Email, &u.PasswordHash, &u.RememberToken, &u.Role,
		&u.Timezone, &u.DistanceUnit, &u.SpeedUnit, &u.EmailVerifiedAt, &u.DisabledAt,
		&u.LastLoginAt, &u.PasswordChangedAt, &u.AuthVersion, &u.Attributes, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *UserRepo) Create(ctx context.Context, u *models.User) error {
	if len(u.Attributes) == 0 {
		u.Attributes = json.RawMessage(`{}`)
	}
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO users (organization_id, name, email, password_hash, role, timezone, distance_unit, speed_unit, email_verified_at, attributes)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING id, auth_version, password_changed_at, created_at, updated_at
	`, u.OrganizationID, u.Name, strings.TrimSpace(u.Email), u.PasswordHash, u.Role, u.Timezone, u.DistanceUnit, u.SpeedUnit, u.EmailVerifiedAt, u.Attributes).
		Scan(&u.ID, &u.AuthVersion, &u.PasswordChangedAt, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		return fmt.Errorf("create user: %w", err)
	}
	return nil
}

func (r *UserRepo) FindByID(ctx context.Context, orgID, id uuid.UUID) (*models.User, error) {
	u, err := scanUser(r.db.QueryRowContext(ctx, `
		SELECT `+userSelectCols+`
		FROM users
		WHERE organization_id = $1 AND id = $2
	`, orgID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find user by id: %w", err)
	}
	return u, nil
}

func (r *UserRepo) FindByEmail(ctx context.Context, email string) (*models.User, error) {
	u, err := scanUser(r.db.QueryRowContext(ctx, `
		SELECT `+userSelectCols+`
		FROM users
		WHERE LOWER(email) = LOWER($1)
	`, strings.TrimSpace(email)))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find user by email: %w", err)
	}
	return u, nil
}

func (r *UserRepo) ListByOrg(ctx context.Context, orgID uuid.UUID, filter UserListFilter) ([]models.User, int, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 25
	}
	offset := max(filter.Offset, 0)

	args := []any{orgID}
	clauses := []string{"organization_id = $1"}
	if s := strings.TrimSpace(filter.Search); s != "" {
		args = append(args, "%"+s+"%")
		clauses = append(clauses, fmt.Sprintf("(name ILIKE $%d OR email ILIKE $%d)", len(args), len(args)))
	}
	if role := strings.TrimSpace(filter.Role); role != "" {
		args = append(args, role)
		clauses = append(clauses, fmt.Sprintf("role = $%d", len(args)))
	}
	where := strings.Join(clauses, " AND ")

	var total int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM users WHERE "+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count users: %w", err)
	}

	args = append(args, limit, offset)
	query := fmt.Sprintf(
		"SELECT %s FROM users WHERE %s ORDER BY created_at DESC LIMIT $%d OFFSET $%d",
		userSelectCols, where, len(args)-1, len(args),
	)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()

	out := make([]models.User, 0, limit)
	for rows.Next() {
		u, scanErr := scanUser(rows)
		if scanErr != nil {
			return nil, 0, fmt.Errorf("scan user row: %w", scanErr)
		}
		out = append(out, *u)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate users: %w", err)
	}
	return out, total, nil
}

func (r *UserRepo) UpdatePassword(ctx context.Context, orgID, userID uuid.UUID, passwordHash string) error {
	res, err := r.db.ExecContext(ctx, `
		UPDATE users
		SET password_hash = $3, password_changed_at = NOW(), auth_version = auth_version + 1
		WHERE organization_id = $1 AND id = $2
	`, orgID, userID, passwordHash)
	if err != nil {
		return fmt.Errorf("update password: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *UserRepo) SetDisabled(ctx context.Context, orgID, userID uuid.UUID, disabled bool) error {
	var q string
	if disabled {
		q = `UPDATE users SET disabled_at = NOW(), auth_version = auth_version + 1 WHERE organization_id = $1 AND id = $2`
	} else {
		q = `UPDATE users SET disabled_at = NULL, auth_version = auth_version + 1 WHERE organization_id = $1 AND id = $2`
	}
	res, err := r.db.ExecContext(ctx, q, orgID, userID)
	if err != nil {
		return fmt.Errorf("set user disabled=%v: %w", disabled, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *UserRepo) CountActiveOwners(ctx context.Context, orgID uuid.UUID) (int, error) {
	var count int
	err := r.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM (
			SELECT id FROM users
			WHERE organization_id = $1 AND role = 'owner' AND disabled_at IS NULL
			FOR UPDATE
		) AS owners
	`, orgID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count active owners: %w", err)
	}
	return count, nil
}

func (r *UserRepo) UpdateProfile(ctx context.Context, orgID, userID uuid.UUID, name string, timezone, distanceUnit, speedUnit *string) error {
	res, err := r.db.ExecContext(ctx, `
		UPDATE users
		SET name = $3, timezone = $4, distance_unit = $5, speed_unit = $6
		WHERE organization_id = $1 AND id = $2
	`, orgID, userID, strings.TrimSpace(name), timezone, distanceUnit, speedUnit)
	if err != nil {
		return fmt.Errorf("update user profile: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *UserRepo) UpdateAdminFields(ctx context.Context, orgID, userID uuid.UUID, name, role string, bumpAuthVersion bool) error {
	var (
		res sql.Result
		err error
	)
	if bumpAuthVersion {
		res, err = r.db.ExecContext(ctx, `
			UPDATE users
			SET name = $3, role = $4, auth_version = auth_version + 1
			WHERE organization_id = $1 AND id = $2
		`, orgID, userID, strings.TrimSpace(name), role)
	} else {
		res, err = r.db.ExecContext(ctx, `
			UPDATE users
			SET name = $3, role = $4
			WHERE organization_id = $1 AND id = $2
		`, orgID, userID, strings.TrimSpace(name), role)
	}
	if err != nil {
		return fmt.Errorf("update user admin fields: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *UserRepo) UpdateLastLogin(ctx context.Context, orgID, userID uuid.UUID) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE users SET last_login_at = NOW()
		WHERE organization_id = $1 AND id = $2
	`, orgID, userID)
	if err != nil {
		return fmt.Errorf("update last login: %w", err)
	}
	return nil
}

func (r *UserRepo) Delete(ctx context.Context, orgID, userID uuid.UUID) error {
	res, err := r.db.ExecContext(ctx, `
		DELETE FROM users WHERE organization_id = $1 AND id = $2
	`, orgID, userID)
	if err != nil {
		return fmt.Errorf("delete user: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// GroupRepo handles hierarchical tenant-scoped fleet groups and memberships.
type GroupRepo struct {
	db Executor
}

func NewGroupRepo(db Executor) *GroupRepo {
	return &GroupRepo{db: db}
}

func (r *GroupRepo) Create(ctx context.Context, g *models.Group) error {
	if len(g.Attributes) == 0 {
		g.Attributes = json.RawMessage(`{}`)
	}
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO groups (organization_id, parent_id, name, description, attributes)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, created_at, updated_at
	`, g.OrganizationID, g.ParentID, strings.TrimSpace(g.Name), g.Description, g.Attributes).
		Scan(&g.ID, &g.CreatedAt, &g.UpdatedAt)
	if err != nil {
		return fmt.Errorf("create group: %w", err)
	}
	return nil
}

func (r *GroupRepo) FindByID(ctx context.Context, orgID, id uuid.UUID) (*models.Group, error) {
	var g models.Group
	err := r.db.QueryRowContext(ctx, `
		SELECT id, organization_id, parent_id, name, description, attributes, created_at, updated_at
		FROM groups
		WHERE organization_id = $1 AND id = $2
	`, orgID, id).Scan(&g.ID, &g.OrganizationID, &g.ParentID, &g.Name, &g.Description, &g.Attributes, &g.CreatedAt, &g.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find group by id: %w", err)
	}
	return &g, nil
}

func (r *GroupRepo) WouldCreateCycle(ctx context.Context, orgID, groupID, newParentID uuid.UUID) (bool, error) {
	if groupID == newParentID {
		return true, nil
	}
	var createsCycle bool
	err := r.db.QueryRowContext(ctx, `
		WITH RECURSIVE descendants AS (
			SELECT id FROM groups WHERE organization_id = $1 AND parent_id = $2
			UNION ALL
			SELECT g.id FROM groups g
			INNER JOIN descendants d ON g.parent_id = d.id
			WHERE g.organization_id = $1
		)
		SELECT EXISTS (SELECT 1 FROM descendants WHERE id = $3)
	`, orgID, groupID, newParentID).Scan(&createsCycle)
	if err != nil {
		return false, fmt.Errorf("check group cycle: %w", err)
	}
	return createsCycle, nil
}

func (r *GroupRepo) GetAccessibleGroupIDs(ctx context.Context, orgID, userID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := r.db.QueryContext(ctx, `
		WITH RECURSIVE tree AS (
			SELECT g.id
			FROM groups g
			INNER JOIN group_memberships gm ON gm.group_id = g.id AND gm.organization_id = g.organization_id
			WHERE g.organization_id = $1 AND gm.user_id = $2
			UNION
			SELECT child.id
			FROM groups child
			INNER JOIN tree t ON child.parent_id = t.id
			WHERE child.organization_id = $1
		)
		SELECT id FROM tree
	`, orgID, userID)
	if err != nil {
		return nil, fmt.Errorf("get accessible group ids: %w", err)
	}
	defer rows.Close()

	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan group id: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate accessible groups: %w", err)
	}
	return ids, nil
}

func (r *GroupRepo) ListByOrg(ctx context.Context, orgID uuid.UUID) ([]models.Group, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, organization_id, parent_id, name, description, attributes, created_at, updated_at
		FROM groups
		WHERE organization_id = $1
		ORDER BY name ASC
	`, orgID)
	if err != nil {
		return nil, fmt.Errorf("list groups: %w", err)
	}
	defer rows.Close()

	out := make([]models.Group, 0)
	for rows.Next() {
		var g models.Group
		if err := rows.Scan(&g.ID, &g.OrganizationID, &g.ParentID, &g.Name, &g.Description, &g.Attributes, &g.CreatedAt, &g.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan group: %w", err)
		}
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate groups: %w", err)
	}
	return out, nil
}

func (r *GroupRepo) Update(ctx context.Context, orgID, id uuid.UUID, parentID *uuid.UUID, name, description string) error {
	res, err := r.db.ExecContext(ctx, `
		UPDATE groups
		SET parent_id = $3, name = $4, description = $5
		WHERE organization_id = $1 AND id = $2
	`, orgID, id, parentID, strings.TrimSpace(name), description)
	if err != nil {
		return fmt.Errorf("update group: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *GroupRepo) Delete(ctx context.Context, orgID, id uuid.UUID) error {
	res, err := r.db.ExecContext(ctx, `
		DELETE FROM groups WHERE organization_id = $1 AND id = $2
	`, orgID, id)
	if err != nil {
		return fmt.Errorf("delete group: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *GroupRepo) ReplaceUserMemberships(ctx context.Context, orgID, userID uuid.UUID, groupIDs []uuid.UUID) error {
	if _, err := r.db.ExecContext(ctx, `
		DELETE FROM group_memberships WHERE organization_id = $1 AND user_id = $2
	`, orgID, userID); err != nil {
		return fmt.Errorf("clear group memberships: %w", err)
	}
	for _, gid := range groupIDs {
		if _, err := r.db.ExecContext(ctx, `
			INSERT INTO group_memberships (organization_id, user_id, group_id)
			SELECT $1, $2, g.id FROM groups g
			WHERE g.organization_id = $1 AND g.id = $3
			ON CONFLICT DO NOTHING
		`, orgID, userID, gid); err != nil {
			return fmt.Errorf("insert group membership: %w", err)
		}
	}
	return nil
}

func (r *GroupRepo) GetDirectUserGroupIDs(ctx context.Context, orgID, userID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT group_id FROM group_memberships
		WHERE organization_id = $1 AND user_id = $2
	`, orgID, userID)
	if err != nil {
		return nil, fmt.Errorf("get user group ids: %w", err)
	}
	defer rows.Close()

	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan user group id: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// ActiveTokenRecord joins an active API token with its owning user summary.
type ActiveTokenRecord struct {
	Token models.APIToken
	User  models.User
}

// TokenRepo handles hashed API token persistence.
type TokenRepo struct {
	db Executor
}

func NewTokenRepo(db Executor) *TokenRepo {
	return &TokenRepo{db: db}
}

func (r *TokenRepo) Create(ctx context.Context, t *models.APIToken) error {
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO api_tokens (organization_id, user_id, name, token_prefix, token_hash, scopes, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, created_at
	`, t.OrganizationID, t.UserID, t.Name, t.TokenPrefix, t.TokenHash, t.Scopes, t.ExpiresAt).
		Scan(&t.ID, &t.CreatedAt)
	if err != nil {
		return fmt.Errorf("create api token: %w", err)
	}
	return nil
}

func (r *TokenRepo) FindActiveByHash(ctx context.Context, hash string) (*ActiveTokenRecord, error) {
	var rec ActiveTokenRecord
	err := r.db.QueryRowContext(ctx, `
		SELECT
			t.id, t.organization_id, t.user_id, t.name, t.token_prefix, t.token_hash,
			t.scopes, t.last_used_at, t.last_used_ip, t.expires_at, t.revoked_at, t.created_at,
			u.id, u.organization_id, u.name, u.email, u.role, u.disabled_at, u.auth_version
		FROM api_tokens t
		INNER JOIN users u ON u.id = t.user_id AND u.organization_id = t.organization_id
		WHERE t.token_hash = $1
		  AND t.revoked_at IS NULL
		  AND (t.expires_at IS NULL OR t.expires_at > NOW())
		  AND u.disabled_at IS NULL
	`, hash).Scan(
		&rec.Token.ID, &rec.Token.OrganizationID, &rec.Token.UserID, &rec.Token.Name,
		&rec.Token.TokenPrefix, &rec.Token.TokenHash, &rec.Token.Scopes,
		&rec.Token.LastUsedAt, &rec.Token.LastUsedIP, &rec.Token.ExpiresAt,
		&rec.Token.RevokedAt, &rec.Token.CreatedAt,
		&rec.User.ID, &rec.User.OrganizationID, &rec.User.Name, &rec.User.Email,
		&rec.User.Role, &rec.User.DisabledAt, &rec.User.AuthVersion,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find active api token: %w", err)
	}
	return &rec, nil
}

func (r *TokenRepo) Revoke(ctx context.Context, orgID, tokenID uuid.UUID, userFilter *uuid.UUID) error {
	var (
		res sql.Result
		err error
	)
	if userFilter != nil {
		res, err = r.db.ExecContext(ctx, `
			UPDATE api_tokens SET revoked_at = NOW()
			WHERE organization_id = $1 AND id = $2 AND user_id = $3 AND revoked_at IS NULL
		`, orgID, tokenID, *userFilter)
	} else {
		res, err = r.db.ExecContext(ctx, `
			UPDATE api_tokens SET revoked_at = NOW()
			WHERE organization_id = $1 AND id = $2 AND revoked_at IS NULL
		`, orgID, tokenID)
	}
	if err != nil {
		return fmt.Errorf("revoke api token: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *TokenRepo) TouchLastUsed(ctx context.Context, tokenID uuid.UUID, ip string) error {
	var ipVal any
	if strings.TrimSpace(ip) != "" {
		ipVal = strings.TrimSpace(ip)
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE api_tokens
		SET last_used_at = NOW(), last_used_ip = $2
		WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < NOW() - INTERVAL '5 minutes')
	`, tokenID, ipVal)
	if err != nil {
		return fmt.Errorf("touch api token last_used_at: %w", err)
	}
	return nil
}

func (r *TokenRepo) ListByUser(ctx context.Context, orgID, userID uuid.UUID) ([]models.APIToken, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, organization_id, user_id, name, token_prefix, scopes, last_used_at, last_used_ip, expires_at, revoked_at, created_at
		FROM api_tokens
		WHERE organization_id = $1 AND user_id = $2
		ORDER BY created_at DESC
	`, orgID, userID)
	if err != nil {
		return nil, fmt.Errorf("list api tokens: %w", err)
	}
	defer rows.Close()

	out := make([]models.APIToken, 0)
	for rows.Next() {
		var tok models.APIToken
		if err := rows.Scan(
			&tok.ID, &tok.OrganizationID, &tok.UserID, &tok.Name, &tok.TokenPrefix,
			&tok.Scopes, &tok.LastUsedAt, &tok.LastUsedIP, &tok.ExpiresAt,
			&tok.RevokedAt, &tok.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan api token: %w", err)
		}
		out = append(out, tok)
	}
	return out, rows.Err()
}

func (r *TokenRepo) CountActiveByUser(ctx context.Context, orgID, userID uuid.UUID) (int, error) {
	var count int
	err := r.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM api_tokens
		WHERE organization_id = $1 AND user_id = $2 AND revoked_at IS NULL
		  AND (expires_at IS NULL OR expires_at > NOW())
	`, orgID, userID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count active tokens: %w", err)
	}
	return count, nil
}

// PasswordResetRepo handles single-use hashed password reset tokens.
type PasswordResetRepo struct {
	db Executor
}

func NewPasswordResetRepo(db Executor) *PasswordResetRepo {
	return &PasswordResetRepo{db: db}
}

func (r *PasswordResetRepo) Create(ctx context.Context, userID uuid.UUID, hash string, expiresAt time.Time, ip string) error {
	var ipVal any
	if strings.TrimSpace(ip) != "" {
		ipVal = strings.TrimSpace(ip)
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO password_reset_tokens (user_id, token_hash, expires_at, requested_ip)
		VALUES ($1, $2, $3, $4)
	`, userID, hash, expiresAt.UTC(), ipVal)
	if err != nil {
		return fmt.Errorf("create password reset token: %w", err)
	}
	return nil
}

func (r *PasswordResetRepo) ConsumeByHash(ctx context.Context, hash string) (uuid.UUID, error) {
	var userID uuid.UUID
	err := r.db.QueryRowContext(ctx, `
		UPDATE password_reset_tokens
		SET used_at = NOW()
		WHERE token_hash = $1 AND used_at IS NULL AND expires_at > NOW()
		RETURNING user_id
	`, hash).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("consume password reset token: %w", err)
	}
	return userID, nil
}

func (r *PasswordResetRepo) InvalidateUnusedForUser(ctx context.Context, userID uuid.UUID) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE password_reset_tokens
		SET used_at = NOW()
		WHERE user_id = $1 AND used_at IS NULL
	`, userID)
	if err != nil {
		return fmt.Errorf("invalidate reset tokens: %w", err)
	}
	return nil
}

// AuditFilter filters paginated audit log queries.
type AuditFilter struct {
	Action      string
	ActorUserID *uuid.UUID
	Limit       int
	Offset      int
}

// AuditRepo appends security and administrative audit entries.
type AuditRepo struct {
	db Executor
}

func NewAuditRepo(db Executor) *AuditRepo {
	return &AuditRepo{db: db}
}

func (r *AuditRepo) Append(ctx context.Context, entry *models.AuditLog) error {
	if len(entry.Metadata) == 0 {
		entry.Metadata = json.RawMessage(`{}`)
	}
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO audit_logs (organization_id, actor_user_id, action, target_type, target_id, ip_address, user_agent, request_id, metadata)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id, created_at
	`, entry.OrganizationID, entry.ActorUserID, entry.Action, entry.TargetType, entry.TargetID, entry.IPAddress, entry.UserAgent, entry.RequestID, entry.Metadata).
		Scan(&entry.ID, &entry.CreatedAt)
	if err != nil {
		return fmt.Errorf("append audit log: %w", err)
	}
	return nil
}

func (r *AuditRepo) ListByOrg(ctx context.Context, orgID uuid.UUID, filter AuditFilter) ([]models.AuditLog, int, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	offset := max(filter.Offset, 0)

	args := []any{orgID}
	clauses := []string{"organization_id = $1"}
	if a := strings.TrimSpace(filter.Action); a != "" {
		args = append(args, a)
		clauses = append(clauses, fmt.Sprintf("action = $%d", len(args)))
	}
	if filter.ActorUserID != nil {
		args = append(args, *filter.ActorUserID)
		clauses = append(clauses, fmt.Sprintf("actor_user_id = $%d", len(args)))
	}
	where := strings.Join(clauses, " AND ")

	var total int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_logs WHERE "+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count audit logs: %w", err)
	}

	args = append(args, limit, offset)
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT id, organization_id, actor_user_id, action, target_type, target_id, ip_address, user_agent, request_id, metadata, created_at
		FROM audit_logs
		WHERE %s
		ORDER BY created_at DESC
		LIMIT $%d OFFSET $%d
	`, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, fmt.Errorf("list audit logs: %w", err)
	}
	defer rows.Close()

	out := make([]models.AuditLog, 0, limit)
	for rows.Next() {
		var a models.AuditLog
		if err := rows.Scan(&a.ID, &a.OrganizationID, &a.ActorUserID, &a.Action, &a.TargetType, &a.TargetID, &a.IPAddress, &a.UserAgent, &a.RequestID, &a.Metadata, &a.CreatedAt); err != nil {
			return nil, 0, fmt.Errorf("scan audit log: %w", err)
		}
		out = append(out, a)
	}
	return out, total, rows.Err()
}
