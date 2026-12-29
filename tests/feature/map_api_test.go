package feature_test

import (
	"testing"

	"app/tests"
)

func TestMapAPI_RequiresAuth(t *testing.T) {
	client := tests.New(t)
	client.GetJSON("/api/v1/map/bootstrap").AssertUnauthorized()
	client.GetJSON("/api/v1/map/delta").AssertUnauthorized()
	client.GetJSON("/api/v1/geofences/geojson").AssertUnauthorized()
}
