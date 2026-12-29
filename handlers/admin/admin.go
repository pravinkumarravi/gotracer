package admin

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/authhttp"
	"app/internal/auth"
	"app/models"
	"app/policies"
	"app/repositories"
	"app/services"
)

func Users(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))

	pool := db.From(r).Pool()
	users, total, err := repositories.NewUserRepo(pool).ListByOrg(r, p.OrgID, repositories.UserListFilter{
		Search: r.URL.Query().Get("search"),
		Role:   r.URL.Query().Get("role"),
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return web.Fail(err)
	}
	groups, _ := repositories.NewGroupRepo(pool).ListByOrg(r, p.OrgID)

	return inertia.Render("Admin/Users", inertia.Props{
		"users":  users,
		"total":  total,
		"groups": groups,
		"filters": map[string]string{
			"search": r.URL.Query().Get("search"),
			"role":   r.URL.Query().Get("role"),
		},
	})
}

type adminUserInput struct {
	Name     string   `json:"name"`
	Email    string   `json:"email"`
	Password string   `json:"password"`
	Role     string   `json:"role"`
	GroupIDs []string `json:"group_ids"`
}

func StoreUser(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	in, err := r.Bind[adminUserInput]()
	if err != nil {
		return web.Back().WithError("email", "Invalid user payload.")
	}
	svc := services.From(r)
	role := policies.Role(strings.TrimSpace(in.Role))
	if !policies.CanAssignRole(p.Role, role) {
		return web.Abort(http.StatusForbidden)
	}
	if strings.TrimSpace(in.Name) == "" || !strings.Contains(in.Email, "@") {
		return web.Back().WithError("email", "Valid name and email are required.")
	}
	if err := auth.ValidatePasswordPolicy(in.Password, svc.Config.PasswordMinLength); err != nil {
		return web.Back().WithError("password", err.Error())
	}
	hash, err := svc.Hasher.Hash(in.Password)
	if err != nil {
		return web.Fail(err)
	}

	pool := db.From(r).Pool()
	u := &models.User{
		OrganizationID: p.OrgID,
		Name:           strings.TrimSpace(in.Name),
		Email:          strings.ToLower(strings.TrimSpace(in.Email)),
		PasswordHash:   hash,
		Role:           string(role),
	}
	if err := repositories.NewUserRepo(pool).Create(r, u); err != nil {
		if services.IsUniqueViolation(err) {
			return web.Back().WithError("email", "Email address is already registered.")
		}
		return web.Fail(err)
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
	inertia.Flash(r, "success", "User created.")
	return web.Back()
}

func UpdateUser(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	in, err := r.Bind[adminUserInput]()
	if err != nil {
		return web.Back().WithError("name", "Invalid user payload.")
	}

	pool := db.From(r).Pool()
	tx, err := pool.BeginTx(r, nil)
	if err != nil {
		return web.Fail(err)
	}
	defer func() { _ = tx.Rollback() }()

	userRepo := repositories.NewUserRepo(tx)
	target, err := userRepo.FindByID(r, p.OrgID, id)
	if errors.Is(err, repositories.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}
	if allowed, status := policies.CanManageUser(p, policies.Role(target.Role), target.OrganizationID, target.ID); !allowed {
		return web.Abort(status)
	}
	newRole := policies.Role(strings.TrimSpace(in.Role))
	if newRole == "" {
		newRole = policies.Role(target.Role)
	}
	if !policies.CanAssignRole(p.Role, newRole) {
		return web.Abort(http.StatusForbidden)
	}
	if target.Role == string(policies.RoleOwner) && newRole != policies.RoleOwner {
		owners, countErr := userRepo.CountActiveOwners(r, p.OrgID)
		if countErr != nil {
			return web.Fail(countErr)
		}
		if owners <= 1 {
			inertia.Flash(r, "error", services.ErrLastOwner.Error())
			return web.Back()
		}
	}

	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = target.Name
	}
	if err := userRepo.UpdateAdminFields(r, p.OrgID, id, name, string(newRole), string(newRole) != target.Role); err != nil {
		return web.Fail(err)
	}
	var gids []uuid.UUID
	for _, s := range in.GroupIDs {
		if gid, parseErr := uuid.Parse(s); parseErr == nil {
			gids = append(gids, gid)
		}
	}
	if err := repositories.NewGroupRepo(tx).ReplaceUserMemberships(r, p.OrgID, id, gids); err != nil {
		return web.Fail(err)
	}
	services.AppendAudit(r, tx, &p.OrgID, &p.UserID, "user.updated", "user", id.String(), authhttp.AuditMeta(r), map[string]any{"role": newRole})
	if err := tx.Commit(); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "success", "User updated.")
	return web.Back()
}

func DisableUser(r *web.Request) *web.Response {
	return setUserDisabled(r, true)
}

func EnableUser(r *web.Request) *web.Response {
	return setUserDisabled(r, false)
}

func setUserDisabled(r *web.Request, disabled bool) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	if disabled && p.UserID == id {
		inertia.Flash(r, "error", services.ErrSelfAction.Error())
		return web.Back()
	}

	pool := db.From(r).Pool()
	tx, err := pool.BeginTx(r, nil)
	if err != nil {
		return web.Fail(err)
	}
	defer func() { _ = tx.Rollback() }()

	userRepo := repositories.NewUserRepo(tx)
	target, err := userRepo.FindByID(r, p.OrgID, id)
	if errors.Is(err, repositories.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}
	if allowed, status := policies.CanManageUser(p, policies.Role(target.Role), target.OrganizationID, target.ID); !allowed {
		return web.Abort(status)
	}
	if disabled && target.Role == string(policies.RoleOwner) && target.DisabledAt == nil {
		owners, countErr := userRepo.CountActiveOwners(r, p.OrgID)
		if countErr != nil {
			return web.Fail(countErr)
		}
		if owners <= 1 {
			inertia.Flash(r, "error", services.ErrLastOwner.Error())
			return web.Back()
		}
	}

	if err := userRepo.SetDisabled(r, p.OrgID, id, disabled); err != nil {
		return web.Fail(err)
	}
	action := "user.enabled"
	msg := "User enabled."
	if disabled {
		action = "user.disabled"
		msg = "User disabled and active sessions invalidated."
	}
	services.AppendAudit(r, tx, &p.OrgID, &p.UserID, action, "user", id.String(), authhttp.AuditMeta(r), nil)
	if err := tx.Commit(); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "success", msg)
	return web.Back()
}

func Groups(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	all, err := repositories.NewGroupRepo(db.From(r).Pool()).ListByOrg(r, p.OrgID)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Admin/Groups", inertia.Props{
		"groups": all,
	})
}

type adminGroupInput struct {
	ParentID    *string `json:"parent_id"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
}

func StoreGroup(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	in, err := r.Bind[adminGroupInput]()
	if err != nil || strings.TrimSpace(in.Name) == "" {
		return web.Back().WithError("name", "Group name is required.")
	}
	pool := db.From(r).Pool()
	groupRepo := repositories.NewGroupRepo(pool)
	var parentID *uuid.UUID
	if in.ParentID != nil && strings.TrimSpace(*in.ParentID) != "" {
		pid, parseErr := uuid.Parse(strings.TrimSpace(*in.ParentID))
		if parseErr != nil {
			return web.Back().WithError("parent_id", "Invalid parent group.")
		}
		if _, findErr := groupRepo.FindByID(r, p.OrgID, pid); findErr != nil {
			return web.Abort(http.StatusNotFound)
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
			return web.Back().WithError("name", "A group with that name already exists under this parent.")
		}
		return web.Fail(err)
	}
	inertia.Flash(r, "success", "Group created.")
	return web.Back()
}

func UpdateGroup(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	in, err := r.Bind[adminGroupInput]()
	if err != nil {
		return web.Back().WithError("name", "Invalid group payload.")
	}
	pool := db.From(r).Pool()
	groupRepo := repositories.NewGroupRepo(pool)
	existing, err := groupRepo.FindByID(r, p.OrgID, id)
	if errors.Is(err, repositories.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	parentID := existing.ParentID
	if in.ParentID != nil {
		if strings.TrimSpace(*in.ParentID) == "" {
			parentID = nil
		} else {
			pid, parseErr := uuid.Parse(strings.TrimSpace(*in.ParentID))
			if parseErr != nil {
				return web.Back().WithError("parent_id", "Invalid parent group.")
			}
			if _, findErr := groupRepo.FindByID(r, p.OrgID, pid); findErr != nil {
				return web.Abort(http.StatusNotFound)
			}
			cycle, cycleErr := groupRepo.WouldCreateCycle(r, p.OrgID, id, pid)
			if cycleErr != nil {
				return web.Fail(cycleErr)
			}
			if cycle {
				return web.Back().WithError("parent_id", services.ErrGroupCycle.Error())
			}
			parentID = &pid
		}
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = existing.Name
	}
	if err := groupRepo.Update(r, p.OrgID, id, parentID, name, strings.TrimSpace(in.Description)); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "success", "Group updated.")
	return web.Back()
}

func DestroyGroup(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	if err := repositories.NewGroupRepo(db.From(r).Pool()).Delete(r, p.OrgID, id); err != nil {
		return web.Abort(http.StatusNotFound)
	}
	inertia.Flash(r, "success", "Group deleted.")
	return web.Back()
}
