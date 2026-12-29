package apiv1

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/authhttp"
	"app/internal/auth"
	"app/models"
	"app/policies"
	"app/repositories"
	"app/services"
)

func Me(r *web.Request) *web.Response {
	p, ok := authhttp.PrincipalFrom(r)
	if !ok {
		return authhttp.JSONError(r, http.StatusUnauthorized, "unauthenticated", "Authentication is required.", nil)
	}
	pool := db.From(r).Pool()
	org, err := repositories.NewOrganizationRepo(pool).FindByID(r, p.OrgID)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	u, err := repositories.NewUserRepo(pool).FindByID(r, p.OrgID, p.UserID)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}

	tz := org.Timezone
	if u.Timezone != nil && *u.Timezone != "" {
		tz = *u.Timezone
	}
	dist := org.DistanceUnit
	if u.DistanceUnit != nil && *u.DistanceUnit != "" {
		dist = *u.DistanceUnit
	}
	spd := org.SpeedUnit
	if u.SpeedUnit != nil && *u.SpeedUnit != "" {
		spd = *u.SpeedUnit
	}

	return web.JSON(map[string]any{
		"id":          u.ID,
		"name":        u.Name,
		"email":       u.Email,
		"role":        u.Role,
		"org":         org,
		"permissions": policies.PermissionsFor(p),
		"preferences": map[string]string{
			"timezone":      tz,
			"distance_unit": dist,
			"speed_unit":    spd,
		},
	})
}

func ListUsers(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))

	users, total, err := repositories.NewUserRepo(db.From(r).Pool()).ListByOrg(r, p.OrgID, repositories.UserListFilter{
		Search: r.URL.Query().Get("search"),
		Role:   r.URL.Query().Get("role"),
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.JSON(map[string]any{"data": users, "total": total})
}

func ShowUser(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return authhttp.JSONError(r, http.StatusNotFound, "not_found", "User not found.", nil)
	}
	u, err := repositories.NewUserRepo(db.From(r).Pool()).FindByID(r, p.OrgID, id)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.JSON(u)
}

type createUserInput struct {
	Name     string   `json:"name"`
	Email    string   `json:"email"`
	Password string   `json:"password"`
	Role     string   `json:"role"`
	GroupIDs []string `json:"group_ids"`
}

func StoreUser(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	in, err := r.Bind[createUserInput]()
	if err != nil {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", "Invalid JSON payload.", nil)
	}
	svc := services.From(r)
	targetRole := policies.Role(strings.TrimSpace(in.Role))
	if !policies.CanAssignRole(p.Role, targetRole) {
		return authhttp.JSONError(r, http.StatusForbidden, "forbidden", "You cannot assign the requested role.", nil)
	}
	if err := auth.ValidatePasswordPolicy(in.Password, svc.Config.PasswordMinLength); err != nil {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", err.Error(), map[string][]string{"password": {err.Error()}})
	}
	if strings.TrimSpace(in.Name) == "" || !strings.Contains(in.Email, "@") {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", "Valid name and email are required.", nil)
	}

	hash, err := svc.Hasher.Hash(in.Password)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}

	pool := db.From(r).Pool()
	u := &models.User{
		OrganizationID: p.OrgID,
		Name:           strings.TrimSpace(in.Name),
		Email:          strings.ToLower(strings.TrimSpace(in.Email)),
		PasswordHash:   hash,
		Role:           string(targetRole),
	}
	if err := repositories.NewUserRepo(pool).Create(r, u); err != nil {
		if services.IsUniqueViolation(err) {
			return authhttp.ErrorFromService(r, services.ErrEmailTaken)
		}
		return authhttp.ErrorFromService(r, err)
	}
	if len(in.GroupIDs) > 0 {
		var gids []uuid.UUID
		for _, s := range in.GroupIDs {
			if gid, parseErr := uuid.Parse(s); parseErr == nil {
				gids = append(gids, gid)
			}
		}
		_ = repositories.NewGroupRepo(pool).ReplaceUserMemberships(r, p.OrgID, u.ID, gids)
	}
	services.AppendAudit(r, pool, &p.OrgID, &p.UserID, "user.created", "user", u.ID.String(), authhttp.AuditMeta(r), map[string]any{"role": u.Role})
	return web.Created(u)
}

type updateUserInput struct {
	Name string `json:"name"`
	Role string `json:"role"`
}

func UpdateUser(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return authhttp.JSONError(r, http.StatusNotFound, "not_found", "User not found.", nil)
	}
	in, err := r.Bind[updateUserInput]()
	if err != nil {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", "Invalid JSON payload.", nil)
	}

	pool := db.From(r).Pool()
	tx, err := pool.BeginTx(r, nil)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	defer func() { _ = tx.Rollback() }()

	userRepo := repositories.NewUserRepo(tx)
	target, err := userRepo.FindByID(r, p.OrgID, id)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	if allowed, status := policies.CanManageUser(p, policies.Role(target.Role), target.OrganizationID, target.ID); !allowed {
		if status == http.StatusNotFound {
			return authhttp.JSONError(r, http.StatusNotFound, "not_found", "User not found.", nil)
		}
		return authhttp.JSONError(r, http.StatusForbidden, "forbidden", "You cannot modify this user.", nil)
	}

	newRole := policies.Role(strings.TrimSpace(in.Role))
	if newRole == "" {
		newRole = policies.Role(target.Role)
	}
	if !policies.CanAssignRole(p.Role, newRole) {
		return authhttp.JSONError(r, http.StatusForbidden, "forbidden", "You cannot assign the requested role.", nil)
	}
	if target.Role == string(policies.RoleOwner) && newRole != policies.RoleOwner {
		owners, countErr := userRepo.CountActiveOwners(r, p.OrgID)
		if countErr != nil {
			return authhttp.ErrorFromService(r, countErr)
		}
		if owners <= 1 {
			return authhttp.ErrorFromService(r, services.ErrLastOwner)
		}
	}

	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = target.Name
	}
	roleChanged := string(newRole) != target.Role
	if err := userRepo.UpdateAdminFields(r, p.OrgID, id, name, string(newRole), roleChanged); err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	services.AppendAudit(r, tx, &p.OrgID, &p.UserID, "user.updated", "user", id.String(), authhttp.AuditMeta(r), map[string]any{"role": newRole})
	if err := tx.Commit(); err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	updated, _ := repositories.NewUserRepo(pool).FindByID(r, p.OrgID, id)
	return web.JSON(updated)
}

func DeleteUser(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return authhttp.JSONError(r, http.StatusNotFound, "not_found", "User not found.", nil)
	}
	if p.UserID == id {
		return authhttp.ErrorFromService(r, services.ErrSelfAction)
	}

	pool := db.From(r).Pool()
	tx, err := pool.BeginTx(r, nil)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	defer func() { _ = tx.Rollback() }()

	userRepo := repositories.NewUserRepo(tx)
	target, err := userRepo.FindByID(r, p.OrgID, id)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	if allowed, status := policies.CanManageUser(p, policies.Role(target.Role), target.OrganizationID, target.ID); !allowed {
		if status == http.StatusNotFound {
			return authhttp.JSONError(r, http.StatusNotFound, "not_found", "User not found.", nil)
		}
		return authhttp.JSONError(r, http.StatusForbidden, "forbidden", "You cannot delete this user.", nil)
	}
	if target.Role == string(policies.RoleOwner) && target.DisabledAt == nil {
		owners, countErr := userRepo.CountActiveOwners(r, p.OrgID)
		if countErr != nil {
			return authhttp.ErrorFromService(r, countErr)
		}
		if owners <= 1 {
			return authhttp.ErrorFromService(r, services.ErrLastOwner)
		}
	}

	if err := userRepo.Delete(r, p.OrgID, id); err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	services.AppendAudit(r, tx, &p.OrgID, &p.UserID, "user.deleted", "user", id.String(), authhttp.AuditMeta(r), nil)
	if err := tx.Commit(); err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.NoContent()
}

func ListGroups(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	all, err := repositories.NewGroupRepo(db.From(r).Pool()).ListByOrg(r, p.OrgID)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	if p.Role == policies.RoleOwner || p.Role == policies.RoleAdmin {
		return web.JSON(map[string]any{"data": all})
	}
	allowed := make(map[uuid.UUID]struct{}, len(p.GroupIDs))
	for _, gid := range p.GroupIDs {
		allowed[gid] = struct{}{}
	}
	filtered := make([]models.Group, 0)
	for _, g := range all {
		if _, ok := allowed[g.ID]; ok {
			filtered = append(filtered, g)
		}
	}
	return web.JSON(map[string]any{"data": filtered})
}

type groupInput struct {
	ParentID    *string `json:"parent_id"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
}

func StoreGroup(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	in, err := r.Bind[groupInput]()
	if err != nil {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", "Invalid JSON payload.", nil)
	}
	if strings.TrimSpace(in.Name) == "" {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", "Group name is required.", nil)
	}
	var parentID *uuid.UUID
	pool := db.From(r).Pool()
	groupRepo := repositories.NewGroupRepo(pool)
	if in.ParentID != nil && strings.TrimSpace(*in.ParentID) != "" {
		pid, parseErr := uuid.Parse(strings.TrimSpace(*in.ParentID))
		if parseErr != nil {
			return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", "Invalid parent_id.", nil)
		}
		if _, findErr := groupRepo.FindByID(r, p.OrgID, pid); findErr != nil {
			return authhttp.ErrorFromService(r, findErr)
		}
		parentID = &pid
	}
	g := &models.Group{
		OrganizationID: p.OrgID,
		ParentID:       parentID,
		Name:           strings.TrimSpace(in.Name),
		Description:    strings.TrimSpace(in.Description),
	}
	if err := groupRepo.Create(r, g); err != nil {
		if services.IsUniqueViolation(err) {
			return authhttp.JSONError(r, http.StatusConflict, "group_exists", "A group with that name already exists under this parent.", nil)
		}
		return authhttp.ErrorFromService(r, err)
	}
	return web.Created(g)
}

func UpdateGroup(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return authhttp.JSONError(r, http.StatusNotFound, "not_found", "Group not found.", nil)
	}
	in, err := r.Bind[groupInput]()
	if err != nil {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", "Invalid JSON payload.", nil)
	}
	pool := db.From(r).Pool()
	groupRepo := repositories.NewGroupRepo(pool)
	existing, err := groupRepo.FindByID(r, p.OrgID, id)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}

	parentID := existing.ParentID
	if in.ParentID != nil {
		if strings.TrimSpace(*in.ParentID) == "" {
			parentID = nil
		} else {
			pid, parseErr := uuid.Parse(strings.TrimSpace(*in.ParentID))
			if parseErr != nil {
				return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", "Invalid parent_id.", nil)
			}
			if _, findErr := groupRepo.FindByID(r, p.OrgID, pid); findErr != nil {
				return authhttp.ErrorFromService(r, findErr)
			}
			cycle, cycleErr := groupRepo.WouldCreateCycle(r, p.OrgID, id, pid)
			if cycleErr != nil {
				return authhttp.ErrorFromService(r, cycleErr)
			}
			if cycle {
				return authhttp.ErrorFromService(r, services.ErrGroupCycle)
			}
			parentID = &pid
		}
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = existing.Name
	}
	if err := groupRepo.Update(r, p.OrgID, id, parentID, name, strings.TrimSpace(in.Description)); err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	updated, _ := groupRepo.FindByID(r, p.OrgID, id)
	return web.JSON(updated)
}

func DeleteGroup(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return authhttp.JSONError(r, http.StatusNotFound, "not_found", "Group not found.", nil)
	}
	if err := repositories.NewGroupRepo(db.From(r).Pool()).Delete(r, p.OrgID, id); err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.NoContent()
}

func ListTokens(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	tokens, err := repositories.NewTokenRepo(db.From(r).Pool()).ListByUser(r, p.OrgID, p.UserID)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.JSON(map[string]any{"data": tokens})
}

type createTokenInput struct {
	Name      string     `json:"name"`
	Scopes    []string   `json:"scopes"`
	ExpiresAt *time.Time `json:"expires_at"`
}

func StoreToken(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	in, err := r.Bind[createTokenInput]()
	if err != nil {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", "Invalid JSON payload.", nil)
	}
	tok, plaintext, err := services.CreateAPIToken(r, db.From(r).Pool(), services.From(r).Config, p, in.Name, in.Scopes, in.ExpiresAt, authhttp.AuditMeta(r))
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.Created(map[string]any{
		"data":  tok,
		"token": plaintext,
	})
}

func DestroyToken(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return authhttp.JSONError(r, http.StatusNotFound, "not_found", "Token not found.", nil)
	}
	var userFilter *uuid.UUID
	if !policies.Can(p, policies.PermTokensRevokeAny) {
		userFilter = &p.UserID
	}
	pool := db.From(r).Pool()
	if err := repositories.NewTokenRepo(pool).Revoke(r, p.OrgID, id, userFilter); err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return authhttp.JSONError(r, http.StatusNotFound, "not_found", "Token not found.", nil)
		}
		return authhttp.ErrorFromService(r, err)
	}
	services.AppendAudit(r, pool, &p.OrgID, &p.UserID, "token.revoked", "api_token", id.String(), authhttp.AuditMeta(r), nil)
	return web.NoContent()
}

func ListAuditLogs(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	var actorID *uuid.UUID
	if raw := strings.TrimSpace(r.URL.Query().Get("actor_user_id")); raw != "" {
		if id, err := uuid.Parse(raw); err == nil {
			actorID = &id
		}
	}
	logs, total, err := repositories.NewAuditRepo(db.From(r).Pool()).ListByOrg(r, p.OrgID, repositories.AuditFilter{
		Action:      r.URL.Query().Get("action"),
		ActorUserID: actorID,
		Limit:       limit,
		Offset:      offset,
	})
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.JSON(map[string]any{"data": logs, "total": total})
}
