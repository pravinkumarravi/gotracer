package repositories

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"app/models"
)

// DriverRepo manages tenant-scoped drivers.
type DriverRepo struct{ db Executor }

func NewDriverRepo(db Executor) *DriverRepo { return &DriverRepo{db: db} }

func (r *DriverRepo) Create(ctx context.Context, d *models.Driver) error {
	if len(d.Attributes) == 0 {
		d.Attributes = json.RawMessage(`{}`)
	}
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO drivers (organization_id, name, unique_id, phone, license_number, attributes)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, created_at, updated_at
	`, d.OrganizationID, strings.TrimSpace(d.Name), strings.TrimSpace(d.UniqueID), d.Phone, d.LicenseNumber, d.Attributes).
		Scan(&d.ID, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		return fmt.Errorf("create driver: %w", err)
	}
	return nil
}

func (r *DriverRepo) ListByOrg(ctx context.Context, orgID uuid.UUID) ([]models.Driver, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, organization_id, name, unique_id, phone, license_number, attributes, created_at, updated_at
		FROM drivers WHERE organization_id = $1 ORDER BY LOWER(name) ASC
	`, orgID)
	if err != nil {
		return nil, fmt.Errorf("list drivers: %w", err)
	}
	defer rows.Close()

	out := make([]models.Driver, 0)
	for rows.Next() {
		var d models.Driver
		if err := rows.Scan(&d.ID, &d.OrganizationID, &d.Name, &d.UniqueID, &d.Phone, &d.LicenseNumber, &d.Attributes, &d.CreatedAt, &d.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (r *DriverRepo) Update(ctx context.Context, d *models.Driver) error {
	res, err := r.db.ExecContext(ctx, `
		UPDATE drivers SET name = $3, unique_id = $4, phone = $5, license_number = $6
		WHERE organization_id = $1 AND id = $2
	`, d.OrganizationID, d.ID, strings.TrimSpace(d.Name), strings.TrimSpace(d.UniqueID), d.Phone, d.LicenseNumber)
	if err != nil {
		return fmt.Errorf("update driver: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *DriverRepo) Delete(ctx context.Context, orgID, id uuid.UUID) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM drivers WHERE organization_id = $1 AND id = $2`, orgID, id)
	if err != nil {
		return fmt.Errorf("delete driver: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// MaintenanceRepo manages tenant-scoped maintenance plans.
type MaintenanceRepo struct{ db Executor }

func NewMaintenanceRepo(db Executor) *MaintenanceRepo { return &MaintenanceRepo{db: db} }

func (r *MaintenanceRepo) Create(ctx context.Context, m *models.Maintenance) error {
	if len(m.Attributes) == 0 {
		m.Attributes = json.RawMessage(`{}`)
	}
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO maintenances (organization_id, name, type, start_value, period_value, attributes)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, created_at, updated_at
	`, m.OrganizationID, strings.TrimSpace(m.Name), m.Type, m.StartValue, m.PeriodValue, m.Attributes).
		Scan(&m.ID, &m.CreatedAt, &m.UpdatedAt)
	if err != nil {
		return fmt.Errorf("create maintenance: %w", err)
	}
	return nil
}

func (r *MaintenanceRepo) ListByOrg(ctx context.Context, orgID uuid.UUID) ([]models.Maintenance, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, organization_id, name, type, start_value, period_value, attributes, created_at, updated_at
		FROM maintenances WHERE organization_id = $1 ORDER BY LOWER(name) ASC
	`, orgID)
	if err != nil {
		return nil, fmt.Errorf("list maintenances: %w", err)
	}
	defer rows.Close()

	out := make([]models.Maintenance, 0)
	for rows.Next() {
		var m models.Maintenance
		if err := rows.Scan(&m.ID, &m.OrganizationID, &m.Name, &m.Type, &m.StartValue, &m.PeriodValue, &m.Attributes, &m.CreatedAt, &m.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (r *MaintenanceRepo) Update(ctx context.Context, m *models.Maintenance) error {
	res, err := r.db.ExecContext(ctx, `
		UPDATE maintenances SET name = $3, type = $4, start_value = $5, period_value = $6
		WHERE organization_id = $1 AND id = $2
	`, m.OrganizationID, m.ID, strings.TrimSpace(m.Name), m.Type, m.StartValue, m.PeriodValue)
	if err != nil {
		return fmt.Errorf("update maintenance: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *MaintenanceRepo) Delete(ctx context.Context, orgID, id uuid.UUID) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM maintenances WHERE organization_id = $1 AND id = $2`, orgID, id)
	if err != nil {
		return fmt.Errorf("delete maintenance: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// CalendarRepo manages iCalendar schedule definitions.
type CalendarRepo struct{ db Executor }

func NewCalendarRepo(db Executor) *CalendarRepo { return &CalendarRepo{db: db} }

func (r *CalendarRepo) Create(ctx context.Context, c *models.Calendar) error {
	if len(c.Attributes) == 0 {
		c.Attributes = json.RawMessage(`{}`)
	}
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO calendars (organization_id, name, description, ical_data, attributes)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, created_at, updated_at
	`, c.OrganizationID, strings.TrimSpace(c.Name), c.Description, c.ICalData, c.Attributes).
		Scan(&c.ID, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return fmt.Errorf("create calendar: %w", err)
	}
	return nil
}

func (r *CalendarRepo) ListByOrg(ctx context.Context, orgID uuid.UUID) ([]models.Calendar, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, organization_id, name, description, ical_data, attributes, created_at, updated_at
		FROM calendars WHERE organization_id = $1 ORDER BY LOWER(name) ASC
	`, orgID)
	if err != nil {
		return nil, fmt.Errorf("list calendars: %w", err)
	}
	defer rows.Close()

	out := make([]models.Calendar, 0)
	for rows.Next() {
		var c models.Calendar
		if err := rows.Scan(&c.ID, &c.OrganizationID, &c.Name, &c.Description, &c.ICalData, &c.Attributes, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *CalendarRepo) Delete(ctx context.Context, orgID, id uuid.UUID) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM calendars WHERE organization_id = $1 AND id = $2`, orgID, id)
	if err != nil {
		return fmt.Errorf("delete calendar: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// SavedCommandRepo manages reusable command templates.
type SavedCommandRepo struct{ db Executor }

func NewSavedCommandRepo(db Executor) *SavedCommandRepo { return &SavedCommandRepo{db: db} }

func (r *SavedCommandRepo) Create(ctx context.Context, sc *models.SavedCommand) error {
	if len(sc.Attributes) == 0 {
		sc.Attributes = json.RawMessage(`{}`)
	}
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO saved_commands (organization_id, description, type, text_channel, attributes)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, created_at, updated_at
	`, sc.OrganizationID, strings.TrimSpace(sc.Description), strings.TrimSpace(sc.Type), sc.TextChannel, sc.Attributes).
		Scan(&sc.ID, &sc.CreatedAt, &sc.UpdatedAt)
	if err != nil {
		return fmt.Errorf("create saved command: %w", err)
	}
	return nil
}

func (r *SavedCommandRepo) ListByOrg(ctx context.Context, orgID uuid.UUID) ([]models.SavedCommand, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, organization_id, description, type, text_channel, attributes, created_at, updated_at
		FROM saved_commands WHERE organization_id = $1 ORDER BY LOWER(description) ASC
	`, orgID)
	if err != nil {
		return nil, fmt.Errorf("list saved commands: %w", err)
	}
	defer rows.Close()

	out := make([]models.SavedCommand, 0)
	for rows.Next() {
		var sc models.SavedCommand
		if err := rows.Scan(&sc.ID, &sc.OrganizationID, &sc.Description, &sc.Type, &sc.TextChannel, &sc.Attributes, &sc.CreatedAt, &sc.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, sc)
	}
	return out, rows.Err()
}

func (r *SavedCommandRepo) FindByID(ctx context.Context, orgID, id uuid.UUID) (*models.SavedCommand, error) {
	var sc models.SavedCommand
	err := r.db.QueryRowContext(ctx, `
		SELECT id, organization_id, description, type, text_channel, attributes, created_at, updated_at
		FROM saved_commands WHERE organization_id = $1 AND id = $2
	`, orgID, id).Scan(&sc.ID, &sc.OrganizationID, &sc.Description, &sc.Type, &sc.TextChannel, &sc.Attributes, &sc.CreatedAt, &sc.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &sc, nil
}

func (r *SavedCommandRepo) Delete(ctx context.Context, orgID, id uuid.UUID) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM saved_commands WHERE organization_id = $1 AND id = $2`, orgID, id)
	if err != nil {
		return fmt.Errorf("delete saved command: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
