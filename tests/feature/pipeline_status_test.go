package feature_test

import (
	"testing"

	"app/tests"
)

func TestPipelineStatus_RequiresAuth(t *testing.T) {
	client := tests.New(t)
	client.GetJSON("/api/v1/pipeline/status").AssertUnauthorized()
}
