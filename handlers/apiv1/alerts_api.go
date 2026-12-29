package apiv1

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/authhttp"
	"app/internal/tracking/alerts"
	"app/internal/tracking/alerts/notifiers"
	"app/models"
	"app/policies"
	"app/repositories"
	"app/services"
)

var validRuleTypes = []string{
	"alarm", "overspeed", "geofenceEnter", "geofenceExit",
	"ignitionOn", "ignitionOff", "deviceMoving", "deviceStopped",
	"deviceOffline", "driverChanged", "maintenance",
}

func newAlertsRepo(r *web.Request) (*repositories.AlertsRepo, error) {
	cfg := services.From(r).Config
	box, err := alerts.NewSecretBox(cfg.WebhookSecretKey)
	if err != nil {
		return nil, err
	}
	return repositories.NewAlertsRepo(db.From(r).Pool(), box), nil
}

func ListNotificationRules(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	repo, err := newAlertsRepo(r)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	items, err := repo.ListRules(r, p.OrgID)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	if items == nil {
		items = []models.NotificationRule{}
	}
	return web.JSON(map[string]any{"data": items})
}

type storeRuleInput struct {
	Name            string   `json:"name"`
	Type            string   `json:"type"`
	Enabled         *bool    `json:"enabled"`
	CalendarID      *string  `json:"calendar_id"`
	DeviceID        *string  `json:"device_id"`
	GroupID         *string  `json:"group_id"`
	GeofenceID      *string  `json:"geofence_id"`
	SpeedLimitKPH   *float64 `json:"speed_limit_kph"`
	Channels        []string `json:"channels"`
	Recipients      []string `json:"recipients"`
	WebhookURL      string   `json:"webhook_url"`
	WebhookSecret   string   `json:"webhook_secret"`
	CooldownSeconds *int     `json:"cooldown_seconds"`
}

func StoreNotificationRule(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	var in storeRuleInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		return authhttp.JSONError(r, http.StatusBadRequest, "invalid_json", "Invalid JSON payload.", nil)
	}
	name := strings.TrimSpace(in.Name)
	ruleType := strings.TrimSpace(in.Type)
	if name == "" || !slices.Contains(validRuleTypes, ruleType) {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_error", "Name and valid rule type are required.", map[string][]string{
			"type": {"Must be one of: " + strings.Join(validRuleTypes, ", ")},
		})
	}

	channels := in.Channels
	if len(channels) == 0 {
		channels = []string{"web"}
	}
	for _, ch := range channels {
		if ch != "email" && ch != "webhook" && ch != "web" {
			return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_error", "Invalid notification channel.", map[string][]string{
				"channels": {"Allowed values: email, webhook, web"},
			})
		}
	}

	cfg := services.From(r).Config
	if slices.Contains(channels, "webhook") {
		if strings.TrimSpace(in.WebhookURL) == "" {
			return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_error", "webhook_url is required when webhook channel is enabled.", nil)
		}
		wh := notifiers.NewWebhookNotifier(cfg.AlertsWebhookTimeout, 0, cfg.WebhookAllowPrivateCIDRs)
		if _, _, err := wh.ValidateTarget(r, in.WebhookURL); err != nil {
			return authhttp.JSONError(r, http.StatusUnprocessableEntity, "invalid_webhook_url", "Webhook target URL is invalid or blocked by SSRF policy.", nil)
		}
	}

	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	cooldown := cfg.AlertsDefaultCooldownSeconds
	if in.CooldownSeconds != nil && *in.CooldownSeconds >= 0 && *in.CooldownSeconds <= 86400 {
		cooldown = *in.CooldownSeconds
	}

	chJSON, _ := json.Marshal(channels)
	rcptJSON, _ := json.Marshal(in.Recipients)
	if len(in.Recipients) == 0 {
		rcptJSON = []byte("[]")
	}
	rule := &models.NotificationRule{
		OrganizationID:  p.OrgID,
		Name:            name,
		Type:            ruleType,
		Enabled:         enabled,
		CalendarID:      parseOptionalUUID(in.CalendarID),
		DeviceID:        parseOptionalUUID(in.DeviceID),
		GroupID:         parseOptionalUUID(in.GroupID),
		GeofenceID:      parseOptionalUUID(in.GeofenceID),
		SpeedLimitKPH:   in.SpeedLimitKPH,
		Channels:        chJSON,
		Recipients:      rcptJSON,
		WebhookURL:      strings.TrimSpace(in.WebhookURL),
		CooldownSeconds: cooldown,
		Attributes:      json.RawMessage(`{}`),
	}

	repo, err := newAlertsRepo(r)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	if err := repo.CreateRule(r, rule, strings.TrimSpace(in.WebhookSecret)); err != nil {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "rule_create_failed", err.Error(), nil)
	}
	resp := web.JSON(rule)
	resp.Status = http.StatusCreated
	return resp
}

func ToggleNotificationRule(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return authhttp.JSONError(r, http.StatusNotFound, "not_found", "Rule not found.", nil)
	}
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		return authhttp.JSONError(r, http.StatusBadRequest, "invalid_json", "Invalid JSON payload.", nil)
	}
	repo, err := newAlertsRepo(r)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	updated, err := repo.ToggleRule(r, p.OrgID, id, in.Enabled)
	if errors.Is(err, repositories.ErrNotFound) {
		return authhttp.JSONError(r, http.StatusNotFound, "not_found", "Rule not found.", nil)
	}
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.JSON(updated)
}

func DeleteNotificationRule(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return authhttp.JSONError(r, http.StatusNotFound, "not_found", "Rule not found.", nil)
	}
	repo, err := newAlertsRepo(r)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	if err := repo.DeleteRule(r, p.OrgID, id); errors.Is(err, repositories.ErrNotFound) {
		return authhttp.JSONError(r, http.StatusNotFound, "not_found", "Rule not found.", nil)
	} else if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.JSON(map[string]any{"deleted": true})
}

func ListNotificationDeliveries(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	repo, err := newAlertsRepo(r)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	items, err := repo.ListDeliveries(r, p.OrgID, 100)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	if items == nil {
		items = []models.NotificationDelivery{}
	}
	return web.JSON(map[string]any{"data": items})
}

func AcknowledgeEventsBulk(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	if !policies.Can(p, policies.PermEventsAcknowledge) {
		return authhttp.JSONError(r, http.StatusForbidden, "forbidden", "Permission denied.", nil)
	}
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		return authhttp.JSONError(r, http.StatusBadRequest, "invalid_json", "Invalid JSON payload.", nil)
	}
	if len(in.IDs) == 0 || len(in.IDs) > 500 {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_error", "Provide between 1 and 500 event IDs.", nil)
	}
	repo := repositories.NewAlertsRepo(db.From(r).Pool(), nil)
	count, err := repo.AcknowledgeBulk(r, p, in.IDs)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.JSON(map[string]any{"acknowledged": count})
}

func parseOptionalUUID(raw *string) *uuid.UUID {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil
	}
	id, err := uuid.Parse(strings.TrimSpace(*raw))
	if err != nil {
		return nil
	}
	return &id
}
