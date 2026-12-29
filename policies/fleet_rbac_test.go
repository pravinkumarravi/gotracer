package policies_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"app/policies"
)

func TestCan_FleetRoleMatrix(t *testing.T) {
	cases := []struct {
		perm     policies.Permission
		owner    bool
		admin    bool
		manager  bool
		operator bool
		viewer   bool
	}{
		{policies.PermDriversRead, true, true, true, true, true},
		{policies.PermDriversWrite, true, true, true, false, false},
		{policies.PermEventsAcknowledge, true, true, true, true, false},
		{policies.PermMaintenancesRead, true, true, true, true, true},
		{policies.PermMaintenancesWrite, true, true, true, false, false},
		{policies.PermCalendarsRead, true, true, true, true, true},
		{policies.PermCalendarsWrite, true, true, false, false, false},
		{policies.PermCommandsRead, true, true, true, true, true},
		{policies.PermCommandsManage, true, true, true, false, false},
	}

	for _, tc := range cases {
		assert.Equal(t, tc.owner, policies.Can(policies.Principal{Role: policies.RoleOwner, AuthMethod: "session"}, tc.perm), "owner %s", tc.perm)
		assert.Equal(t, tc.admin, policies.Can(policies.Principal{Role: policies.RoleAdmin, AuthMethod: "session"}, tc.perm), "admin %s", tc.perm)
		assert.Equal(t, tc.manager, policies.Can(policies.Principal{Role: policies.RoleManager, AuthMethod: "session"}, tc.perm), "manager %s", tc.perm)
		assert.Equal(t, tc.operator, policies.Can(policies.Principal{Role: policies.RoleOperator, AuthMethod: "session"}, tc.perm), "operator %s", tc.perm)
		assert.Equal(t, tc.viewer, policies.Can(policies.Principal{Role: policies.RoleViewer, AuthMethod: "session"}, tc.perm), "viewer %s", tc.perm)
	}

	readOnlyToken := policies.Principal{Role: policies.RoleOwner, AuthMethod: "token", TokenScopes: []string{"devices:read"}}
	assert.True(t, policies.Can(readOnlyToken, policies.PermDevicesRead))
	assert.False(t, policies.Can(readOnlyToken, policies.PermDevicesWrite))
	assert.False(t, policies.Can(readOnlyToken, policies.PermGeofencesWrite))
}
