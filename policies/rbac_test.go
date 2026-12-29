package policies_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"

	"app/policies"
)

func TestCan_RolePermissionMatrix(t *testing.T) {
	cases := []struct {
		perm     policies.Permission
		owner    bool
		admin    bool
		manager  bool
		operator bool
		viewer   bool
	}{
		{policies.PermOrgUpdate, true, true, false, false, false},
		{policies.PermOrgTransferOwner, true, false, false, false, false},
		{policies.PermUsersRead, true, true, true, false, false},
		{policies.PermUsersCreate, true, true, false, false, false},
		{policies.PermUsersUpdate, true, true, false, false, false},
		{policies.PermUsersDisable, true, true, false, false, false},
		{policies.PermUsersDelete, true, true, false, false, false},
		{policies.PermGroupsRead, true, true, true, true, true},
		{policies.PermGroupsManage, true, true, false, false, false},
		{policies.PermTokensManageSelf, true, true, true, true, true},
		{policies.PermTokensRevokeAny, true, true, false, false, false},
		{policies.PermAuditRead, true, true, false, false, false},
		{policies.PermDevicesRead, true, true, true, true, true},
		{policies.PermDevicesWrite, true, true, true, false, false},
		{policies.PermGeofencesWrite, true, true, true, false, false},
		{policies.PermCommandsSend, true, true, true, true, false},
		{policies.PermReportsRead, true, true, true, true, true},
	}

	for _, tc := range cases {
		assert.Equal(t, tc.owner, policies.Can(policies.Principal{Role: policies.RoleOwner, AuthMethod: "session"}, tc.perm), "owner %s", tc.perm)
		assert.Equal(t, tc.admin, policies.Can(policies.Principal{Role: policies.RoleAdmin, AuthMethod: "session"}, tc.perm), "admin %s", tc.perm)
		assert.Equal(t, tc.manager, policies.Can(policies.Principal{Role: policies.RoleManager, AuthMethod: "session"}, tc.perm), "manager %s", tc.perm)
		assert.Equal(t, tc.operator, policies.Can(policies.Principal{Role: policies.RoleOperator, AuthMethod: "session"}, tc.perm), "operator %s", tc.perm)
		assert.Equal(t, tc.viewer, policies.Can(policies.Principal{Role: policies.RoleViewer, AuthMethod: "session"}, tc.perm), "viewer %s", tc.perm)
	}
}

func TestCan_TokenScopeIntersection(t *testing.T) {
	viewerWithAdminScope := policies.Principal{Role: policies.RoleViewer, AuthMethod: "token", TokenScopes: []string{"admin:*"}}
	assert.False(t, policies.Can(viewerWithAdminScope, policies.PermUsersRead), "token must never elevate role")
	assert.True(t, policies.Can(viewerWithAdminScope, policies.PermDevicesRead))

	ownerDevicesOnly := policies.Principal{Role: policies.RoleOwner, AuthMethod: "token", TokenScopes: []string{"devices:read"}}
	assert.True(t, policies.Can(ownerDevicesOnly, policies.PermDevicesRead))
	assert.False(t, policies.Can(ownerDevicesOnly, policies.PermUsersRead))
}

func TestCanManageUser_AndAssignRole(t *testing.T) {
	orgA, orgB := uuid.New(), uuid.New()
	owner := policies.Principal{UserID: uuid.New(), OrgID: orgA, Role: policies.RoleOwner, AuthMethod: "session"}
	admin := policies.Principal{UserID: uuid.New(), OrgID: orgA, Role: policies.RoleAdmin, AuthMethod: "session"}

	allowed, status := policies.CanManageUser(owner, policies.RoleViewer, orgB, uuid.New())
	assert.False(t, allowed)
	assert.Equal(t, http.StatusNotFound, status)

	allowed, status = policies.CanManageUser(admin, policies.RoleOwner, orgA, uuid.New())
	assert.False(t, allowed)
	assert.Equal(t, http.StatusForbidden, status)

	allowed, status = policies.CanManageUser(owner, policies.RoleAdmin, orgA, uuid.New())
	assert.True(t, allowed)
	assert.Equal(t, http.StatusOK, status)

	assert.True(t, policies.CanAssignRole(policies.RoleOwner, policies.RoleOwner))
	assert.False(t, policies.CanAssignRole(policies.RoleAdmin, policies.RoleOwner))
	assert.True(t, policies.CanAssignRole(policies.RoleAdmin, policies.RoleManager))
}

func TestCanAccessGroupAndAuthorizeChannel(t *testing.T) {
	orgA, orgB := uuid.New(), uuid.New()
	userID, g1, g2 := uuid.New(), uuid.New(), uuid.New()
	viewer := policies.Principal{UserID: userID, OrgID: orgA, Role: policies.RoleViewer, GroupIDs: []uuid.UUID{g1}}

	ok, status := policies.CanAccessGroup(viewer, orgB, g1)
	assert.False(t, ok)
	assert.Equal(t, http.StatusNotFound, status)

	ok, status = policies.CanAccessGroup(viewer, orgA, g1)
	assert.True(t, ok)
	assert.Equal(t, http.StatusOK, status)

	ok, status = policies.CanAccessGroup(viewer, orgA, g2)
	assert.False(t, ok)
	assert.Equal(t, http.StatusForbidden, status)

	assert.True(t, policies.CanAuthorizeChannel(viewer, "private-org."+orgA.String()+".positions"))
	assert.False(t, policies.CanAuthorizeChannel(viewer, "private-org."+orgB.String()+".positions"))
	assert.True(t, policies.CanAuthorizeChannel(viewer, "private-user."+userID.String()+".notifications"))
	assert.False(t, policies.CanAuthorizeChannel(viewer, "private-user."+uuid.NewString()+".notifications"))
	assert.True(t, policies.CanAuthorizeChannel(viewer, "private-group."+g1.String()+".positions"))
	assert.False(t, policies.CanAuthorizeChannel(viewer, "private-group."+g2.String()+".positions"))
	assert.False(t, policies.CanAuthorizeChannel(viewer, "private-unknown."+orgA.String()+".stream"))
}
