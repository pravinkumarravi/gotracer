package notifiers

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// AlertPayload is the canonical delivery payload handed to every notification channel.
type AlertPayload struct {
	EventID        int64          `json:"event_id"`
	OrganizationID uuid.UUID      `json:"organization_id"`
	RuleID         uuid.UUID      `json:"rule_id"`
	RuleName       string         `json:"rule_name"`
	DeviceID       uuid.UUID      `json:"device_id"`
	DeviceName     string         `json:"device_name,omitempty"`
	Type           string         `json:"type"`
	EventTime      time.Time      `json:"event_time"`
	Attributes     map[string]any `json:"attributes,omitempty"`
	Recipients     []string       `json:"-"`
	WebhookURL     string         `json:"-"`
	WebhookSecret  string         `json:"-"`
}

// Result reports the outcome of a single channel delivery attempt.
type Result struct {
	StatusCode *int
	Err        error
}

// Notifier delivers an AlertPayload over one channel ("email", "webhook", "web").
type Notifier interface {
	Channel() string
	Send(ctx context.Context, payload AlertPayload) Result
}
