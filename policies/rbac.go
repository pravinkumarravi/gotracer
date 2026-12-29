package policies

import (
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"app/internal/auth"
)

// Role identifies a user's RBAC tier within an organization.
type Role string

const (
	RoleOwner    Role = "owner"
	RoleAdmin    Role = "admin"
	RoleManager  Role = "manager"
	RoleOperator Role = "operator"
	RoleViewer   Role = "viewer"
)

// ValidRoles lists every recognized RBAC role.
var ValidRoles = []Role{RoleOwner, RoleAdmin, RoleManager, RoleOperator, RoleViewer}

// IsValid reports whether r is a recognized Role.
func (r Role) IsValid() bool {
	return slices.Contains(ValidRoles, r)
}

// Permission represents an action gated by RBAC and (for tokens) scope intersection.
type Permission string

const (
	PermOrgUpdate        Permission = "org:update"
	PermOrgTransferOwner Permission = "org:transfer_owner"
	PermUsersRead        Permission = "users:read"
	PermUsersCreate      Permission = "users:create"
	PermUsersUpdate      Permission = "users:update"
	PermUsersDisable     Permission = "users:disable"
	PermUsersDelete      Permission = "users:delete"
	PermGroupsRead       Permission = "groups:read"
	PermGroupsManage     Permission = "groups:manage"
	PermTokensManageSelf Permission = "tokens:manage_self"
	PermTokensRevokeAny  Permission = "tokens:revoke_any"
	PermAuditRead        Permission = "audit:read"

	// Fleet permissions (Step 03 / Step 09).
	PermDevicesRead         Permission = "devices:read"
	PermDevicesWrite        Permission = "devices:write"
	PermGeofencesRead       Permission = "geofences:read"
	PermGeofencesWrite      Permission = "geofences:write"
	PermDriversRead         Permission = "drivers:read"
	PermDriversWrite        Permission = "drivers:write"
	PermEventsRead          Permission = "events:read"
	PermEventsAcknowledge   Permission = "events:acknowledge"
	PermMaintenancesRead    Permission = "maintenances:read"
	PermMaintenancesWrite   Permission = "maintenances:write"
	PermCalendarsRead       Permission = "calendars:read"
	PermCalendarsWrite      Permission = "calendars:write"
	PermPositionsRead       Permission = "positions:read"
	PermCommandsRead        Permission = "commands:read"
	PermCommandsManage      Permission = "commands:manage"
	PermCommandsSend        Permission = "commands:send"
	PermReportsRead         Permission = "reports:read"
	PermNotificationsRead   Permission = "notifications:read"
	PermNotificationsManage Permission = "notifications:manage"
)

// AllPermissions enumerates every defined permission constant.
var AllPermissions = []Permission{
	PermOrgUpdate,
	PermOrgTransferOwner,
	PermUsersRead,
	PermUsersCreate,
	PermUsersUpdate,
	PermUsersDisable,
	PermUsersDelete,
	PermGroupsRead,
	PermGroupsManage,
	PermTokensManageSelf,
	PermTokensRevokeAny,
	PermAuditRead,
	PermDevicesRead,
	PermDevicesWrite,
	PermGeofencesRead,
	PermGeofencesWrite,
	PermDriversRead,
	PermDriversWrite,
	PermEventsRead,
	PermEventsAcknowledge,
	PermMaintenancesRead,
	PermMaintenancesWrite,
	PermCalendarsRead,
	PermCalendarsWrite,
	PermPositionsRead,
	PermCommandsRead,
	PermCommandsManage,
	PermCommandsSend,
	PermReportsRead,
	PermNotificationsRead,
	PermNotificationsManage,
}

// Principal carries the authenticated caller's tenant, role, auth method, token
// scopes, auth version, and accessible group IDs (assigned + descendants).
type Principal struct {
	UserID      uuid.UUID
	OrgID       uuid.UUID
	Role        Role
	AuthMethod  string // "session" or "token"
	TokenScopes []string
	AuthVersion int
	GroupIDs    []uuid.UUID
}

// Can evaluates whether principal holds perm. For Bearer tokens, effective
// authority is intersection(role permissions, token scopes).
func Can(p Principal, perm Permission) bool {
	if !roleAllows(p.Role, perm) {
		return false
	}
	if p.AuthMethod == "token" {
		return tokenAllows(p.TokenScopes, perm)
	}
	return true
}

// HasOrgWideFleetAccess reports whether principal bypasses group/device filters.
func HasOrgWideFleetAccess(p Principal) bool {
	return p.Role == RoleOwner || p.Role == RoleAdmin
}

// PermissionsFor returns every permission granted to principal.
func PermissionsFor(p Principal) []string {
	out := make([]string, 0, len(AllPermissions))
	for _, perm := range AllPermissions {
		if Can(p, perm) {
			out = append(out, string(perm))
		}
	}
	return out
}

func roleAllows(role Role, perm Permission) bool {
	switch role {
	case RoleOwner:
		return true
	case RoleAdmin:
		return perm != PermOrgTransferOwner
	case RoleManager:
		switch perm {
		case PermUsersRead, PermGroupsRead, PermTokensManageSelf,
			PermDevicesRead, PermDevicesWrite,
			PermGeofencesRead, PermGeofencesWrite,
			PermDriversRead, PermDriversWrite,
			PermEventsRead, PermEventsAcknowledge,
			PermMaintenancesRead, PermMaintenancesWrite,
			PermCalendarsRead,
			PermPositionsRead,
			PermCommandsRead, PermCommandsManage, PermCommandsSend,
			PermReportsRead,
			PermNotificationsRead, PermNotificationsManage:
			return true
		}
	case RoleOperator:
		switch perm {
		case PermGroupsRead, PermTokensManageSelf,
			PermDevicesRead, PermGeofencesRead, PermDriversRead,
			PermEventsRead, PermEventsAcknowledge,
			PermMaintenancesRead, PermCalendarsRead,
			PermPositionsRead, PermCommandsRead, PermCommandsSend,
			PermReportsRead,
			PermNotificationsRead:
			return true
		}
	case RoleViewer:
		switch perm {
		case PermGroupsRead, PermTokensManageSelf,
			PermDevicesRead, PermGeofencesRead, PermDriversRead,
			PermEventsRead, PermMaintenancesRead, PermCalendarsRead,
			PermPositionsRead, PermCommandsRead, PermReportsRead,
			PermNotificationsRead:
			return true
		}
	}
	return false
}

func tokenAllows(scopes []string, perm Permission) bool {
	if auth.HasScope(scopes, "admin:*") {
		return true
	}
	switch perm {
	case PermUsersRead:
		return auth.HasScope(scopes, "users:read")
	case PermGroupsRead:
		return auth.HasScope(scopes, "groups:read")
	case PermDevicesRead, PermDriversRead, PermMaintenancesRead, PermCalendarsRead, PermCommandsRead:
		return auth.HasScope(scopes, "devices:read")
	case PermDevicesWrite, PermDriversWrite, PermMaintenancesWrite:
		return auth.HasScope(scopes, "devices:write")
	case PermPositionsRead:
		return auth.HasScope(scopes, "positions:read")
	case PermGeofencesRead:
		return auth.HasScope(scopes, "geofences:read")
	case PermGeofencesWrite:
		return auth.HasScope(scopes, "geofences:write")
	case PermEventsRead, PermEventsAcknowledge, PermNotificationsRead:
		return auth.HasScope(scopes, "events:read")
	case PermReportsRead:
		return auth.HasScope(scopes, "reports:read")
	case PermCommandsSend, PermCommandsManage:
		return auth.HasScope(scopes, "commands:send")
	default:
		return false
	}
}

// CanManageUser enforces cross-org 404 isolation and protects owners from
// non-owner admins. Self-disable/self-delete checks are enforced separately in services.
func CanManageUser(actor Principal, targetRole Role, targetOrgID, _ uuid.UUID) (allowed bool, status int) {
	if actor.OrgID != targetOrgID {
		return false, http.StatusNotFound
	}
	if actor.AuthMethod == "token" && !auth.HasScope(actor.TokenScopes, "admin:*") {
		return false, http.StatusForbidden
	}
	if actor.Role == RoleOwner {
		return true, http.StatusOK
	}
	if actor.Role == RoleAdmin && targetRole != RoleOwner {
		return true, http.StatusOK
	}
	return false, http.StatusForbidden
}

// CanAssignRole ensures only owners may assign the owner role.
func CanAssignRole(actorRole, newRole Role) bool {
	if !newRole.IsValid() {
		return false
	}
	if actorRole == RoleOwner {
		return true
	}
	if actorRole == RoleAdmin && newRole != RoleOwner {
		return true
	}
	return false
}

// CanAccessGroup enforces org isolation (404) and group membership scoping (403).
func CanAccessGroup(actor Principal, groupOrgID, groupID uuid.UUID) (allowed bool, status int) {
	if actor.OrgID != groupOrgID {
		return false, http.StatusNotFound
	}
	if actor.Role == RoleOwner || actor.Role == RoleAdmin {
		return true, http.StatusOK
	}
	if slices.Contains(actor.GroupIDs, groupID) {
		return true, http.StatusOK
	}
	return false, http.StatusForbidden
}

// CanAuthorizeChannel validates Reverb private channel subscriptions (default deny).
func CanAuthorizeChannel(actor Principal, channelName string) bool {
	name := strings.TrimPrefix(strings.TrimSpace(channelName), "private-")
	parts := strings.Split(name, ".")
	if len(parts) != 3 {
		return false
	}
	id, err := uuid.Parse(parts[1])
	if err != nil {
		return false
	}

	switch parts[0] + "." + parts[2] {
	case "org.positions":
		return actor.OrgID == id
	case "user.notifications":
		return actor.UserID == id
	case "group.positions":
		return slices.Contains(actor.GroupIDs, id)
	default:
		return false
	}
}
