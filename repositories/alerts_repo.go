package repositories

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"app/internal/tracking/alerts"
	"app/internal/tracking/pipeline"
	"app/models"
	"app/policies"
)

// AlertsRepo handles notification_rules, notification_deliveries, alert engine lookups,
// offline sweeps, and bulk event acknowledgement.
type AlertsRepo struct {
	db     *sql.DB
	secret *alerts.SecretBox
}

func NewAlertsRepo(db *sql.DB, secret *alerts.SecretBox) *AlertsRepo {
	return &AlertsRepo{db: db, secret: secret}
}

func (r *AlertsRepo) CreateRule(ctx context.Context, rule *models.NotificationRule, plaintextSecret string) error {
	if len(rule.Channels) == 0 {
		rule.Channels = json.RawMessage(`["web"]`)
	}
	if len(rule.Recipients) == 0 {
		rule.Recipients = json.RawMessage(`[]`)
	}
	if len(rule.Attributes) == 0 {
		rule.Attributes = json.RawMessage(`{}`)
	}
	enc := ""
	if plaintextSecret != "" {
		var err error
		enc, err = r.secret.Encrypt(plaintextSecret)
		if err != nil {
			return err
		}
	}
	rule.WebhookSecret = enc
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO notification_rules (
			organization_id, name, type, enabled, calendar_id, device_id, group_id, geofence_id,
			speed_limit_kph, channels, recipients, webhook_url, webhook_secret_enc, cooldown_seconds, attributes
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb,$11::jsonb,$12,$13,$14,$15::jsonb)
		RETURNING id, created_at, updated_at
	`, rule.OrganizationID, strings.TrimSpace(rule.Name), strings.TrimSpace(rule.Type), rule.Enabled,
		rule.CalendarID, rule.DeviceID, rule.GroupID, rule.GeofenceID, rule.SpeedLimitKPH,
		string(rule.Channels), string(rule.Recipients), strings.TrimSpace(rule.WebhookURL),
		enc, rule.CooldownSeconds, string(rule.Attributes)).
		Scan(&rule.ID, &rule.CreatedAt, &rule.UpdatedAt)
	if err != nil {
		return fmt.Errorf("create notification rule: %w", err)
	}
	rule.HasSecret = enc != ""
	return nil
}

func (r *AlertsRepo) ListRules(ctx context.Context, orgID uuid.UUID) ([]models.NotificationRule, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, organization_id, name, type, enabled, calendar_id, device_id, group_id, geofence_id,
			   speed_limit_kph, channels, recipients, webhook_url, (webhook_secret_enc <> ''),
			   cooldown_seconds, attributes, created_at, updated_at
		FROM notification_rules
		WHERE organization_id = $1
		ORDER BY created_at DESC
	`, orgID)
	if err != nil {
		return nil, fmt.Errorf("list notification rules: %w", err)
	}
	defer rows.Close()
	var out []models.NotificationRule
	for rows.Next() {
		var nr models.NotificationRule
		if err := rows.Scan(&nr.ID, &nr.OrganizationID, &nr.Name, &nr.Type, &nr.Enabled,
			&nr.CalendarID, &nr.DeviceID, &nr.GroupID, &nr.GeofenceID, &nr.SpeedLimitKPH,
			&nr.Channels, &nr.Recipients, &nr.WebhookURL, &nr.HasSecret,
			&nr.CooldownSeconds, &nr.Attributes, &nr.CreatedAt, &nr.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, nr)
	}
	return out, rows.Err()
}

func (r *AlertsRepo) DeleteRule(ctx context.Context, orgID, id uuid.UUID) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM notification_rules WHERE organization_id = $1 AND id = $2`, orgID, id)
	if err != nil {
		return fmt.Errorf("delete notification rule: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *AlertsRepo) ToggleRule(ctx context.Context, orgID, id uuid.UUID, enabled bool) (*models.NotificationRule, error) {
	var nr models.NotificationRule
	err := r.db.QueryRowContext(ctx, `
		UPDATE notification_rules SET enabled = $3, updated_at = NOW()
		WHERE organization_id = $1 AND id = $2
		RETURNING id, organization_id, name, type, enabled, calendar_id, device_id, group_id, geofence_id,
			      speed_limit_kph, channels, recipients, webhook_url, (webhook_secret_enc <> ''),
			      cooldown_seconds, attributes, created_at, updated_at
	`, orgID, id, enabled).Scan(&nr.ID, &nr.OrganizationID, &nr.Name, &nr.Type, &nr.Enabled,
		&nr.CalendarID, &nr.DeviceID, &nr.GroupID, &nr.GeofenceID, &nr.SpeedLimitKPH,
		&nr.Channels, &nr.Recipients, &nr.WebhookURL, &nr.HasSecret,
		&nr.CooldownSeconds, &nr.Attributes, &nr.CreatedAt, &nr.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("toggle notification rule: %w", err)
	}
	return &nr, nil
}

func (r *AlertsRepo) ListDeliveries(ctx context.Context, orgID uuid.UUID, limit int) ([]models.NotificationDelivery, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, organization_id, event_id, rule_id, channel, status, attempts,
			   next_retry_at, last_error, response_code, created_at, updated_at
		FROM notification_deliveries
		WHERE organization_id = $1
		ORDER BY created_at DESC, id DESC
		LIMIT $2
	`, orgID, limit)
	if err != nil {
		return nil, fmt.Errorf("list deliveries: %w", err)
	}
	defer rows.Close()
	var out []models.NotificationDelivery
	for rows.Next() {
		var d models.NotificationDelivery
		if err := rows.Scan(&d.ID, &d.OrganizationID, &d.EventID, &d.RuleID, &d.Channel, &d.Status,
			&d.Attempts, &d.NextRetryAt, &d.LastError, &d.ResponseCode, &d.CreatedAt, &d.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (r *AlertsRepo) AcknowledgeBulk(ctx context.Context, p policies.Principal, ids []int64) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	if policies.HasOrgWideFleetAccess(p) {
		res, err := r.db.ExecContext(ctx, `
			UPDATE events
			SET acknowledged_at = NOW(), acknowledged_by = $2
			WHERE organization_id = $1 AND id = ANY($3::bigint[]) AND acknowledged_at IS NULL
		`, p.OrgID, p.UserID, ids)
		if err != nil {
			return 0, fmt.Errorf("bulk acknowledge events: %w", err)
		}
		return res.RowsAffected()
	}
	groupIDs := p.GroupIDs
	if groupIDs == nil {
		groupIDs = []uuid.UUID{}
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE events e
		SET acknowledged_at = NOW(), acknowledged_by = $2
		FROM devices d
		WHERE e.organization_id = $1
		  AND e.id = ANY($3::bigint[])
		  AND e.acknowledged_at IS NULL
		  AND d.id = e.device_id AND d.organization_id = $1
		  AND (
			d.group_id = ANY($4::uuid[])
			OR EXISTS (
				SELECT 1 FROM device_assignments da
				WHERE da.organization_id = $1 AND da.device_id = d.id AND da.user_id = $2
			)
		  )
	`, p.OrgID, p.UserID, ids, groupIDs)
	if err != nil {
		return 0, fmt.Errorf("bulk acknowledge scoped events: %w", err)
	}
	return res.RowsAffected()
}

// --- alerts.Store & alerts.OfflineStore & alerts.MaintenanceStore ---

func (r *AlertsRepo) ListActiveRules(ctx context.Context, orgID uuid.UUID, eventType string) ([]alerts.Rule, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT nr.id, nr.organization_id, nr.name, nr.type, nr.enabled, COALESCE(c.ical_data, ''),
			   nr.device_id, nr.group_id, nr.geofence_id, nr.speed_limit_kph,
			   nr.channels, nr.recipients, nr.webhook_url, nr.webhook_secret_enc, nr.cooldown_seconds
		FROM notification_rules nr
		LEFT JOIN calendars c ON c.id = nr.calendar_id AND c.organization_id = nr.organization_id
		WHERE nr.organization_id = $1 AND nr.enabled = TRUE AND nr.type = $2
	`, orgID, eventType)
	if err != nil {
		return nil, fmt.Errorf("list active alert rules: %w", err)
	}
	defer rows.Close()
	var out []alerts.Rule
	for rows.Next() {
		var (
			rule      alerts.Rule
			chanJSON  []byte
			rcptJSON  []byte
			encSecret string
		)
		if err := rows.Scan(&rule.ID, &rule.OrganizationID, &rule.Name, &rule.Type, &rule.Enabled,
			&rule.CalendarICal, &rule.DeviceID, &rule.GroupID, &rule.GeofenceID, &rule.SpeedLimitKPH,
			&chanJSON, &rcptJSON, &rule.WebhookURL, &encSecret, &rule.CooldownSeconds); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(chanJSON, &rule.Channels)
		_ = json.Unmarshal(rcptJSON, &rule.Recipients)
		if encSecret != "" && r.secret != nil {
			if pt, err := r.secret.Decrypt(encSecret); err == nil {
				rule.WebhookSecret = pt
			}
		}
		out = append(out, rule)
	}
	return out, rows.Err()
}

func (r *AlertsRepo) InsertEvent(ctx context.Context, ev pipeline.TransitionEvent) (int64, bool, error) {
	ab, _ := json.Marshal(ev.Attributes)
	if len(ab) == 0 {
		ab = []byte("{}")
	}
	var posID *int64
	if ev.PositionID > 0 {
		p := ev.PositionID
		posID = &p
	}
	if posID != nil {
		var exists bool
		_ = r.db.QueryRowContext(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM events
				WHERE organization_id = $1 AND device_id = $2 AND type = $3 AND position_id = $4
			)
		`, ev.OrganizationID, ev.DeviceID, ev.Type, *posID).Scan(&exists)
		if exists {
			return 0, false, nil
		}
	}
	var id int64
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO events (organization_id, device_id, type, event_time, position_id, geofence_id, attributes)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb)
		RETURNING id
	`, ev.OrganizationID, ev.DeviceID, ev.Type, ev.EventTime.UTC(), posID, ev.GeofenceID, string(ab)).Scan(&id)
	if err != nil {
		return 0, false, fmt.Errorf("insert event: %w", err)
	}
	return id, true, nil
}

func (r *AlertsRepo) RecordDelivery(ctx context.Context, orgID uuid.UUID, eventID int64, ruleID uuid.UUID, channel, status, lastErr string, statusCode *int) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO notification_deliveries (organization_id, event_id, rule_id, channel, status, attempts, last_error, response_code)
		VALUES ($1, $2, $3, $4, $5, 1, $6, $7)
	`, orgID, eventID, ruleID, channel, status, lastErr, statusCode)
	return err
}

func (r *AlertsRepo) LookupDeviceNameAndGroups(ctx context.Context, orgID, deviceID uuid.UUID) (string, []uuid.UUID, *float64, error) {
	var (
		name     string
		rawAttrs []byte
		groupID  sql.NullString
	)
	err := r.db.QueryRowContext(ctx, `
		SELECT name, group_id, attributes FROM devices WHERE organization_id = $1 AND id = $2
	`, orgID, deviceID).Scan(&name, &groupID, &rawAttrs)
	if err != nil {
		return "", nil, nil, err
	}
	var speedLimit *float64
	var attrs map[string]any
	if len(rawAttrs) > 0 && json.Unmarshal(rawAttrs, &attrs) == nil {
		if sl, ok := attrs["speedLimit"].(float64); ok && sl > 0 {
			speedLimit = &sl
		}
	}
	var groups []uuid.UUID
	if groupID.Valid {
		rows, qErr := r.db.QueryContext(ctx, `
			WITH RECURSIVE anc AS (
				SELECT id, parent_id FROM groups WHERE organization_id = $1 AND id = $2
				UNION
				SELECT g.id, g.parent_id FROM groups g JOIN anc a ON g.id = a.parent_id WHERE g.organization_id = $1
			)
			SELECT id FROM anc
		`, orgID, groupID.String)
		if qErr == nil {
			defer rows.Close()
			for rows.Next() {
				var gid uuid.UUID
				if rows.Scan(&gid) == nil {
					groups = append(groups, gid)
				}
			}
		}
	}
	return name, groups, speedLimit, nil
}

func (r *AlertsRepo) MarkOfflineDevices(ctx context.Context, cutoff time.Time) ([]alerts.OfflineDevice, error) {
	rows, err := r.db.QueryContext(ctx, `
		UPDATE devices
		SET status = 'offline', updated_at = NOW()
		WHERE status = 'online' AND disabled_at IS NULL AND last_update IS NOT NULL AND last_update < $1
		RETURNING organization_id, id, last_update
	`, cutoff.UTC())
	if err != nil {
		return nil, fmt.Errorf("mark offline devices: %w", err)
	}
	defer rows.Close()
	var out []alerts.OfflineDevice
	for rows.Next() {
		var d alerts.OfflineDevice
		if err := rows.Scan(&d.OrganizationID, &d.DeviceID, &d.LastUpdate); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (r *AlertsRepo) ListDeviceMaintenances(ctx context.Context, orgID, deviceID uuid.UUID) ([]alerts.MaintenanceAssignment, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT m.id, m.organization_id, dm.device_id, m.name, m.type, m.start_value, m.period_value
		FROM device_maintenances dm
		JOIN maintenances m ON m.id = dm.maintenance_id AND m.organization_id = dm.organization_id
		WHERE dm.organization_id = $1 AND dm.device_id = $2
	`, orgID, deviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []alerts.MaintenanceAssignment
	for rows.Next() {
		var m alerts.MaintenanceAssignment
		if err := rows.Scan(&m.MaintenanceID, &m.OrganizationID, &m.DeviceID, &m.Name, &m.Type, &m.StartValue, &m.PeriodValue); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
