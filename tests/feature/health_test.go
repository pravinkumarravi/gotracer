package feature_test

import (
	"testing"

	"app/tests"
)

func TestHealthEndpoints(t *testing.T) {
	client := tests.New(t)

	client.Get("/up").AssertOK()
	client.Get("/health/live").
		AssertOK().
		AssertHeader("Cache-Control", "no-store").
		AssertHeader("X-Frame-Options", "DENY").
		AssertHeader("X-Content-Type-Options", "nosniff").
		AssertJSONPath("status", "ok")
}
