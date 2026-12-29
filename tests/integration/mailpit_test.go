//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"app/internal/tracking/alerts/notifiers"
)

func TestSMTPNotifier_MailpitDelivery(t *testing.T) {
	mailHost := os.Getenv("TEST_MAIL_HOST")
	if mailHost == "" {
		mailHost = "127.0.0.1"
	}
	mailPort := 1025
	if raw := os.Getenv("TEST_MAIL_PORT"); raw != "" {
		if p, err := strconv.Atoi(raw); err == nil {
			mailPort = p
		}
	}
	mailUI := os.Getenv("TEST_MAIL_UI")
	if mailUI == "" {
		mailUI = "http://" + mailHost + ":8025"
	}

	subjectTag := "mailpit-" + uuid.NewString()[:8]
	n := notifiers.NewSMTPNotifier(mailHost, mailPort, "alerts@traccar-go.local", "Traccar Go", 5*time.Second)
	res := n.Send(context.Background(), notifiers.AlertPayload{
		EventID:        77,
		OrganizationID: uuid.New(),
		RuleID:         uuid.New(),
		RuleName:       "Mailpit Smoke",
		DeviceID:       uuid.New(),
		DeviceName:     subjectTag,
		Type:           "alarm",
		EventTime:      time.Now().UTC(),
		Recipients:     []string{"ops@traccar-go.local"},
	})
	require.NoError(t, res.Err)

	resp, err := http.Get(strings.TrimRight(mailUI, "/") + "/api/v1/messages")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var payload struct {
		Messages []struct {
			Subject string `json:"Subject"`
		} `json:"messages"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&payload))
	found := false
	for _, m := range payload.Messages {
		if strings.Contains(m.Subject, subjectTag) {
			found = true
			break
		}
	}
	assert.True(t, found, "expected Mailpit to receive alert email containing %s", subjectTag)
}
