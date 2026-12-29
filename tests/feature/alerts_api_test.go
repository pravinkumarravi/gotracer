package feature_test

import (
	"testing"

	"app/tests"
)

func TestAlertsAPI_RequiresAuth(t *testing.T) {
	client := tests.New(t)
	client.GetJSON("/api/v1/notification-rules").AssertUnauthorized()
	client.GetJSON("/api/v1/notification-deliveries").AssertUnauthorized()
	client.PostJSON("/api/v1/events/acknowledge-bulk", map[string]any{"ids": []int64{1}}).AssertUnauthorized()
}
