package models

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// NotificationRule defines an org-scoped alert trigger and delivery configuration.
type NotificationRule struct {
	ID              uuid.UUID       `json:"id"`
	OrganizationID  uuid.UUID       `json:"organization_id"`
	Name            string          `json:"name"`
	Type            string          `json:"type"`
	Enabled         bool            `json:"enabled"`
	CalendarID      *uuid.UUID      `json:"calendar_id,omitempty"`
	DeviceID        *uuid.UUID      `json:"device_id,omitempty"`
	GroupID         *uuid.UUID      `json:"group_id,omitempty"`
	GeofenceID      *uuid.UUID      `json:"geofence_id,omitempty"`
	SpeedLimitKPH   *float64        `json:"speed_limit_kph,omitempty"`
	Channels        json.RawMessage `json:"channels"`
	Recipients      json.RawMessage `json:"recipients"`
	WebhookURL      string          `json:"webhook_url"`
	WebhookSecret   string          `json:"-"` // encrypted at rest, never serialized
	HasSecret       bool            `json:"has_webhook_secret"`
	CooldownSeconds int             `json:"cooldown_seconds"`
	Attributes      json.RawMessage `json:"attributes"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
}

// NotificationDelivery records an alert channel delivery attempt and status.
type NotificationDelivery struct {
	ID             int64      `json:"id"`
	OrganizationID uuid.UUID  `json:"organization_id"`
	EventID        int64      `json:"event_id"`
	RuleID         uuid.UUID  `json:"rule_id"`
	Channel        string     `json:"channel"`
	Status         string     `json:"status"`
	Attempts       int        `json:"attempts"`
	NextRetryAt    *time.Time `json:"next_retry_at,omitempty"`
	LastError      string     `json:"last_error"`
	ResponseCode   *int       `json:"response_code,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}
