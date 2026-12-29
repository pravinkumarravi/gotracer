package feature_test

import (
	"testing"

	"app/tests"
)

func TestAuthGuards_UnauthenticatedAndRegistrationDisabled(t *testing.T) {
	client := tests.New(t)

	client.Get("/admin/users").AssertRedirect("/login")
	client.GetJSON("/api/v1/users").AssertUnauthorized()
	client.GetJSON("/api/v1/me").AssertUnauthorized()
	client.Get("/register").AssertNotFound()
}
