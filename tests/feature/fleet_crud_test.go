package feature_test

import (
	"testing"

	"app/tests"
)

func TestFleetRoutes_RequireAuth(t *testing.T) {
	client := tests.New(t)

	for _, path := range []string{"/devices", "/geofences", "/drivers", "/maintenances", "/events"} {
		client.Get(path).AssertRedirect("/login")
	}
	for _, path := range []string{"/api/v1/devices", "/api/v1/geofences", "/api/v1/drivers", "/api/v1/maintenances", "/api/v1/events"} {
		client.GetJSON(path).AssertUnauthorized()
	}
}
