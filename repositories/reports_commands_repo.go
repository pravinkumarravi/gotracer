package repositories

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"app/internal/reports"
	"app/internal/tracking/commands"
	"app/models"
)

const MaxReportPositions = 50000

// LoadPositionsRange fetches chronologically ordered positions for a device within [from, to].
func LoadPositionsRange(ctx context.Context, db Executor, orgID, deviceID uuid.UUID, from, to time.Time, limit int) ([]reports.PositionPoint, error) {
	if limit <= 0 || limit > MaxReportPositions {
		limit = MaxReportPositions
	}
	rows, err := db.QueryContext(ctx, `
		SELECT id, device_id, fix_time, latitude, longitude, altitude_m, speed_kph, course, valid, COALESCE(address, ''), attributes
		FROM positions
		WHERE organization_id = $1 AND device_id = $2 AND fix_time >= $3 AND fix_time <= $4
		ORDER BY fix_time ASC, id ASC
		LIMIT $5
	`, orgID, deviceID, from.UTC(), to.UTC(), limit)
	if err != nil {
		return nil, fmt.Errorf("load positions range: %w", err)
	}
	defer rows.Close()

	out := make([]reports.PositionPoint, 0)
	for rows.Next() {
		var (
			pt       reports.PositionPoint
			rawAttrs []byte
		)
		if err := rows.Scan(&pt.ID, &pt.DeviceID, &pt.FixTime, &pt.Latitude, &pt.Longitude,
			&pt.AltitudeM, &pt.SpeedKPH, &pt.Course, &pt.Valid, &pt.Address, &rawAttrs); err != nil {
			return nil, err
		}
		pt.FixTime = pt.FixTime.UTC()
		if len(rawAttrs) > 0 {
			_ = json.Unmarshal(rawAttrs, &pt.Attributes)
			if m, ok := pt.Attributes["motion"].(bool); ok {
				pt.Motion = &m
			}
			if h, ok := pt.Attributes["hours"].(float64); ok {
				pt.HoursMS = int64(h)
			}
		}
		out = append(out, pt)
	}
	return out, rows.Err()
}

// CommandRepo persists outbound commands and implements commands.Store.
type CommandRepo struct {
	db Executor
}

func NewCommandRepo(db Executor) *CommandRepo {
	return &CommandRepo{db: db}
}

func (r *CommandRepo) Create(ctx context.Context, cmd *models.Command) error {
	if len(cmd.Payload) == 0 {
		cmd.Payload = json.RawMessage(`{}`)
	}
	if cmd.Status == "" {
		cmd.Status = "queued"
	}
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO commands (
			organization_id, device_id, saved_command_id, created_by, type, text_channel, payload, status, expires_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8,$9)
		RETURNING id, created_at, updated_at
	`, cmd.OrganizationID, cmd.DeviceID, cmd.SavedCommandID, cmd.CreatedBy, cmd.Type,
		cmd.TextChannel, string(cmd.Payload), cmd.Status, cmd.ExpiresAt).
		Scan(&cmd.ID, &cmd.CreatedAt, &cmd.UpdatedAt)
	if err != nil {
		return fmt.Errorf("create command: %w", err)
	}
	return nil
}

func (r *CommandRepo) ListByOrg(ctx context.Context, orgID uuid.UUID, limit int) ([]models.Command, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, organization_id, device_id, saved_command_id, created_by, type, text_channel,
		       payload, status, attempts, error_message, sent_at, acked_at, expires_at, created_at, updated_at
		FROM commands
		WHERE organization_id = $1
		ORDER BY created_at DESC
		LIMIT $2
	`, orgID, limit)
	if err != nil {
		return nil, fmt.Errorf("list commands: %w", err)
	}
	defer rows.Close()
	var out []models.Command
	for rows.Next() {
		var c models.Command
		if err := rows.Scan(&c.ID, &c.OrganizationID, &c.DeviceID, &c.SavedCommandID, &c.CreatedBy,
			&c.Type, &c.TextChannel, &c.Payload, &c.Status, &c.Attempts, &c.ErrorMessage,
			&c.SentAt, &c.AckedAt, &c.ExpiresAt, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *CommandRepo) MarkSent(ctx context.Context, orgID, id uuid.UUID) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE commands SET status = 'sent', attempts = attempts + 1, sent_at = NOW(), updated_at = NOW()
		WHERE organization_id = $1 AND id = $2
	`, orgID, id)
	return err
}

func (r *CommandRepo) MarkFailed(ctx context.Context, orgID, id uuid.UUID, reason string) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE commands SET status = 'failed', attempts = attempts + 1, error_message = $3, updated_at = NOW()
		WHERE organization_id = $1 AND id = $2
	`, orgID, id, reason)
	return err
}

func (r *CommandRepo) ExpireStale(ctx context.Context, now time.Time) ([]commands.Command, error) {
	rows, err := r.db.QueryContext(ctx, `
		UPDATE commands
		SET status = 'expired', error_message = 'expired before ack', updated_at = NOW()
		WHERE status IN ('pending', 'queued', 'sent') AND expires_at IS NOT NULL AND expires_at < $1
		RETURNING organization_id, id, device_id, type
	`, now.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []commands.Command
	for rows.Next() {
		var c commands.Command
		if err := rows.Scan(&c.OrganizationID, &c.ID, &c.DeviceID, &c.Type); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *CommandRepo) RecordCommandResultEvent(ctx context.Context, cmd commands.Command, status, message string) error {
	attrs, _ := json.Marshal(map[string]any{"command_id": cmd.ID.String(), "command_type": cmd.Type, "status": status, "message": message})
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO events (organization_id, device_id, type, event_time, attributes)
		VALUES ($1, $2, 'commandResult', NOW(), $3::jsonb)
	`, cmd.OrganizationID, cmd.DeviceID, string(attrs))
	return err
}
