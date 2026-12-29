package feature_test

import (
	"testing"

	"app/tests"
)

func TestIngestStatus_RequiresAuth(t *testing.T) {
	client := tests.New(t)
	client.GetJSON("/api/v1/ingest/status").AssertUnauthorized()
}
