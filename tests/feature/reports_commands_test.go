package feature_test

import (
	"testing"

	"app/tests"
)

func TestReportsAndCommands_RequireAuth(t *testing.T) {
	client := tests.New(t)
	client.GetJSON("/api/v1/reports/route").AssertUnauthorized()
	client.GetJSON("/api/v1/reports/trips.csv").AssertUnauthorized()
	client.GetJSON("/api/v1/reports/summary.xlsx").AssertUnauthorized()
	client.GetJSON("/api/v1/commands").AssertUnauthorized()
	client.PostJSON("/api/v1/commands", map[string]any{"type": "positionSingle"}).AssertUnauthorized()
}
