package repositories

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"app/models"
	"app/policies"
)

// Cursor encodes a keyset pagination position (UTC timestamp + monotonic BIGINT id).
type Cursor struct {
	Time time.Time `json:"t"`
	ID   int64     `json:"id"`
}

func EncodeCursor(t time.Time, id int64) string {
	b, _ := json.Marshal(Cursor{Time: t.UTC(), ID: id})
	return base64.RawURLEncoding.EncodeToString(b)
}

func DecodeCursor(raw string) (*Cursor, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("decode cursor: %w", err)
	}
	var c Cursor
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("parse cursor: %w", err)
	}
	if c.Time.IsZero() {
		return nil, errors.New("cursor missing timestamp")
	}
	c.Time = c.Time.UTC()
	return &c, nil
}

// DeviceFilter controls paginated device listing queries.
type DeviceFilter struct {
	Query    string
	GroupID  *uuid.UUID
	Status   string
	Category string
	Disabled *bool
	Limit    int
	Offset   int
}

// DeviceRepo manages devices, latest position snapshots, and link tables.
type DeviceRepo struct {
	db Executor
}

func NewDeviceRepo(db Executor) *DeviceRepo {
	return &DeviceRepo{db: db}
}

func (r *DeviceRepo) Create(ctx context.Context, d *models.Device) error {
	if d.Status == "" {
		d.Status = models.DeviceStatusUnknown
	}
	if d.Category == "" {
		d.Category = "default"
	}
	if len(d.Attributes) == 0 {
		d.Attributes = json.RawMessage(`{}`)
	}
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO devices (
			organization_id, group_id, current_driver_id, calendar_id, name, unique_id,
			status, protocol_hint, category, model, phone, contact, expiration_time, disabled_at, attributes
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
		RETURNING id, created_at, updated_at
	`, d.OrganizationID, d.GroupID, d.CurrentDriverID, d.CalendarID, strings.TrimSpace(d.Name),
		strings.TrimSpace(d.UniqueID), d.Status, d.ProtocolHint, d.Category, d.Model, d.Phone,
		d.Contact, d.ExpirationTime, d.DisabledAt, d.Attributes).
		Scan(&d.ID, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		return fmt.Errorf("create device: %w", err)
	}
	return nil
}

func (r *DeviceRepo) FindOrgID(ctx context.Context, id uuid.UUID) (uuid.UUID, error) {
	var orgID uuid.UUID
	err := r.db.QueryRowContext(ctx, `SELECT organization_id FROM devices WHERE id = $1`, id).Scan(&orgID)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("find device org: %w", err)
	}
	return orgID, nil
}

func (r *DeviceRepo) CanUserAccess(ctx context.Context, p policies.Principal, deviceID uuid.UUID) (bool, error) {
	if policies.HasOrgWideFleetAccess(p) {
		return true, nil
	}
	groupIDs := p.GroupIDs
	if groupIDs == nil {
		groupIDs = []uuid.UUID{}
	}
	var allowed bool
	err := r.db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM devices d
			WHERE d.organization_id = $1
			  AND d.id = $2
			  AND (
				d.group_id = ANY($3::uuid[])
				OR EXISTS (
					SELECT 1 FROM device_assignments da
					WHERE da.organization_id = $1 AND da.device_id = d.id AND da.user_id = $4
				)
			  )
		)
	`, p.OrgID, deviceID, groupIDs, p.UserID).Scan(&allowed)
	if err != nil {
		return false, fmt.Errorf("check device visibility: %w", err)
	}
	return allowed, nil
}

func (r *DeviceRepo) FindByID(ctx context.Context, orgID, id uuid.UUID) (*models.DeviceWithLatestPosition, error) {
	var (
		res models.DeviceWithLatestPosition
		lp  models.LatestPosition
		pid sql.NullInt64
		ft  sql.NullTime
		st  sql.NullTime
		val sql.NullBool
		lat sql.NullFloat64
		lon sql.NullFloat64
		alt sql.NullFloat64
		spd sql.NullFloat64
		crs sql.NullFloat64
		pro sql.NullString
		adr sql.NullString
		att []byte
		lut sql.NullTime
	)
	err := r.db.QueryRowContext(ctx, `
		SELECT
			d.id, d.organization_id, d.group_id, d.current_driver_id, d.calendar_id, d.name, d.unique_id,
			d.status, d.last_update, d.protocol_hint, d.category, d.model, d.phone, d.contact,
			d.expiration_time, d.disabled_at, d.attributes, d.created_at, d.updated_at,
			lp.position_id, lp.protocol, lp.fix_time, lp.server_time, lp.valid, lp.latitude, lp.longitude,
			lp.altitude_m, lp.speed_kph, lp.course, lp.address, lp.attributes, lp.updated_at
		FROM devices d
		LEFT JOIN device_latest_positions lp ON lp.device_id = d.id AND lp.organization_id = d.organization_id
		WHERE d.organization_id = $1 AND d.id = $2
	`, orgID, id).Scan(
		&res.ID, &res.OrganizationID, &res.GroupID, &res.CurrentDriverID, &res.CalendarID, &res.Name, &res.UniqueID,
		&res.Status, &res.LastUpdate, &res.ProtocolHint, &res.Category, &res.Model, &res.Phone, &res.Contact,
		&res.ExpirationTime, &res.DisabledAt, &res.Attributes, &res.CreatedAt, &res.UpdatedAt,
		&pid, &pro, &ft, &st, &val, &lat, &lon, &alt, &spd, &crs, &adr, &att, &lut,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find device by id: %w", err)
	}
	if pid.Valid {
		lp.DeviceID = res.ID
		lp.OrganizationID = res.OrganizationID
		lp.PositionID = pid.Int64
		lp.Protocol = pro.String
		lp.FixTime = ft.Time.UTC()
		lp.ServerTime = st.Time.UTC()
		lp.Valid = val.Bool
		lp.Latitude = lat.Float64
		lp.Longitude = lon.Float64
		lp.AltitudeM = alt.Float64
		lp.SpeedKPH = spd.Float64
		lp.Course = crs.Float64
		if adr.Valid {
			lp.Address = &adr.String
		}
		if len(att) > 0 {
			lp.Attributes = json.RawMessage(att)
		} else {
			lp.Attributes = json.RawMessage(`{}`)
		}
		lp.UpdatedAt = lut.Time.UTC()
		res.LatestPosition = &lp
	}
	return &res, nil
}

func (r *DeviceRepo) ListVisible(ctx context.Context, p policies.Principal, filter DeviceFilter) ([]models.DeviceWithLatestPosition, int, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	offset := max(filter.Offset, 0)

	args := []any{p.OrgID}
	clauses := []string{"d.organization_id = $1"}

	if !policies.HasOrgWideFleetAccess(p) {
		groupIDs := p.GroupIDs
		if groupIDs == nil {
			groupIDs = []uuid.UUID{}
		}
		args = append(args, groupIDs, p.UserID)
		clauses = append(clauses, fmt.Sprintf(`(
			d.group_id = ANY($%d::uuid[])
			OR EXISTS (
				SELECT 1 FROM device_assignments da
				WHERE da.organization_id = $1 AND da.device_id = d.id AND da.user_id = $%d
			)
		)`, len(args)-1, len(args)))
	}

	if q := strings.TrimSpace(filter.Query); q != "" {
		args = append(args, "%"+q+"%")
		clauses = append(clauses, fmt.Sprintf("(d.name ILIKE $%d OR d.unique_id ILIKE $%d)", len(args), len(args)))
	}
	if filter.GroupID != nil {
		args = append(args, *filter.GroupID)
		clauses = append(clauses, fmt.Sprintf("d.group_id = $%d", len(args)))
	}
	if s := strings.TrimSpace(filter.Status); s != "" {
		args = append(args, s)
		clauses = append(clauses, fmt.Sprintf("d.status = $%d", len(args)))
	}
	if c := strings.TrimSpace(filter.Category); c != "" {
		args = append(args, c)
		clauses = append(clauses, fmt.Sprintf("d.category = $%d", len(args)))
	}
	if filter.Disabled != nil {
		if *filter.Disabled {
			clauses = append(clauses, "d.disabled_at IS NOT NULL")
		} else {
			clauses = append(clauses, "d.disabled_at IS NULL")
		}
	}

	where := strings.Join(clauses, " AND ")
	var total int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM devices d WHERE "+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count devices: %w", err)
	}

	args = append(args, limit, offset)
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT
			d.id, d.organization_id, d.group_id, d.current_driver_id, d.calendar_id, d.name, d.unique_id,
			d.status, d.last_update, d.protocol_hint, d.category, d.model, d.phone, d.contact,
			d.expiration_time, d.disabled_at, d.attributes, d.created_at, d.updated_at,
			lp.position_id, lp.protocol, lp.fix_time, lp.server_time, lp.valid, lp.latitude, lp.longitude,
			lp.altitude_m, lp.speed_kph, lp.course, lp.address, lp.attributes, lp.updated_at
		FROM devices d
		LEFT JOIN device_latest_positions lp ON lp.device_id = d.id AND lp.organization_id = d.organization_id
		WHERE %s
		ORDER BY LOWER(d.name) ASC
		LIMIT $%d OFFSET $%d
	`, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, fmt.Errorf("list devices: %w", err)
	}
	defer rows.Close()

	out := make([]models.DeviceWithLatestPosition, 0, limit)
	for rows.Next() {
		var (
			res models.DeviceWithLatestPosition
			lp  models.LatestPosition
			pid sql.NullInt64
			ft  sql.NullTime
			st  sql.NullTime
			val sql.NullBool
			lat sql.NullFloat64
			lon sql.NullFloat64
			alt sql.NullFloat64
			spd sql.NullFloat64
			crs sql.NullFloat64
			pro sql.NullString
			adr sql.NullString
			att []byte
			lut sql.NullTime
		)
		if err := rows.Scan(
			&res.ID, &res.OrganizationID, &res.GroupID, &res.CurrentDriverID, &res.CalendarID, &res.Name, &res.UniqueID,
			&res.Status, &res.LastUpdate, &res.ProtocolHint, &res.Category, &res.Model, &res.Phone, &res.Contact,
			&res.ExpirationTime, &res.DisabledAt, &res.Attributes, &res.CreatedAt, &res.UpdatedAt,
			&pid, &pro, &ft, &st, &val, &lat, &lon, &alt, &spd, &crs, &adr, &att, &lut,
		); err != nil {
			return nil, 0, fmt.Errorf("scan device row: %w", err)
		}
		if pid.Valid {
			lp.DeviceID = res.ID
			lp.OrganizationID = res.OrganizationID
			lp.PositionID = pid.Int64
			lp.Protocol = pro.String
			lp.FixTime = ft.Time.UTC()
			lp.ServerTime = st.Time.UTC()
			lp.Valid = val.Bool
			lp.Latitude = lat.Float64
			lp.Longitude = lon.Float64
			lp.AltitudeM = alt.Float64
			lp.SpeedKPH = spd.Float64
			lp.Course = crs.Float64
			if adr.Valid {
				lp.Address = &adr.String
			}
			if len(att) > 0 {
				lp.Attributes = json.RawMessage(att)
			} else {
				lp.Attributes = json.RawMessage(`{}`)
			}
			lp.UpdatedAt = lut.Time.UTC()
			res.LatestPosition = &lp
		}
		out = append(out, res)
	}
	return out, total, rows.Err()
}

func (r *DeviceRepo) Update(ctx context.Context, d *models.Device) error {
	res, err := r.db.ExecContext(ctx, `
		UPDATE devices
		SET group_id = $3, calendar_id = $4, name = $5, category = $6, model = $7,
		    phone = $8, contact = $9, expiration_time = $10, disabled_at = $11, attributes = $12
		WHERE organization_id = $1 AND id = $2
	`, d.OrganizationID, d.ID, d.GroupID, d.CalendarID, strings.TrimSpace(d.Name), d.Category,
		d.Model, d.Phone, d.Contact, d.ExpirationTime, d.DisabledAt, d.Attributes)
	if err != nil {
		return fmt.Errorf("update device: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *DeviceRepo) Delete(ctx context.Context, orgID, id uuid.UUID) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM devices WHERE organization_id = $1 AND id = $2`, orgID, id)
	if err != nil {
		return fmt.Errorf("delete device: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *DeviceRepo) ReplaceLinks(ctx context.Context, table, fkCol string, orgID, deviceID uuid.UUID, refTable string, ids []uuid.UUID) error {
	allowedTables := map[string]struct {
		fk  string
		ref string
	}{
		"device_assignments":  {fk: "user_id", ref: "users"},
		"device_geofences":    {fk: "geofence_id", ref: "geofences"},
		"device_drivers":      {fk: "driver_id", ref: "drivers"},
		"device_maintenances": {fk: "maintenance_id", ref: "maintenances"},
	}
	spec, ok := allowedTables[table]
	if !ok || spec.fk != fkCol || spec.ref != refTable {
		return errors.New("unsupported device link table")
	}

	if _, err := r.db.ExecContext(ctx, fmt.Sprintf(`DELETE FROM %s WHERE organization_id = $1 AND device_id = $2`, table), orgID, deviceID); err != nil {
		return fmt.Errorf("clear %s: %w", table, err)
	}
	for _, targetID := range ids {
		q := fmt.Sprintf(`
			INSERT INTO %s (organization_id, device_id, %s)
			SELECT $1, $2, r.id FROM %s r
			WHERE r.organization_id = $1 AND r.id = $3
			ON CONFLICT DO NOTHING
		`, table, spec.fk, spec.ref)
		if _, err := r.db.ExecContext(ctx, q, orgID, deviceID, targetID); err != nil {
			return fmt.Errorf("insert %s: %w", table, err)
		}
	}
	return nil
}

// PositionRepo manages partitioned positions and monotonic device_latest_positions.
type PositionRepo struct {
	db Executor
}

func NewPositionRepo(db Executor) *PositionRepo {
	return &PositionRepo{db: db}
}

func (r *PositionRepo) UpsertLatest(ctx context.Context, lp *models.LatestPosition) error {
	if len(lp.Attributes) == 0 {
		lp.Attributes = json.RawMessage(`{}`)
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO device_latest_positions (
			device_id, organization_id, position_id, protocol,
			fix_time, server_time, valid, latitude, longitude,
			altitude_m, speed_kph, course, address, attributes, updated_at
		) VALUES (
			$1, $2, $3, $4,
			$5, $6, $7, $8, $9,
			$10, $11, $12, $13, $14, NOW()
		)
		ON CONFLICT (device_id) DO UPDATE SET
			position_id = EXCLUDED.position_id,
			protocol    = EXCLUDED.protocol,
			fix_time    = EXCLUDED.fix_time,
			server_time = EXCLUDED.server_time,
			valid       = EXCLUDED.valid,
			latitude    = EXCLUDED.latitude,
			longitude   = EXCLUDED.longitude,
			altitude_m  = EXCLUDED.altitude_m,
			speed_kph   = EXCLUDED.speed_kph,
			course      = EXCLUDED.course,
			address     = EXCLUDED.address,
			attributes  = EXCLUDED.attributes,
			updated_at  = NOW()
		WHERE EXCLUDED.fix_time >= device_latest_positions.fix_time
	`, lp.DeviceID, lp.OrganizationID, lp.PositionID, lp.Protocol,
		lp.FixTime.UTC(), lp.ServerTime.UTC(), lp.Valid, lp.Latitude, lp.Longitude,
		lp.AltitudeM, lp.SpeedKPH, lp.Course, lp.Address, lp.Attributes)
	if err != nil {
		return fmt.Errorf("upsert latest position: %w", err)
	}
	return nil
}

func (r *PositionRepo) ListByDeviceCursor(ctx context.Context, orgID, deviceID uuid.UUID, from, to time.Time, validOnly *bool, cursor *Cursor, limit int) ([]models.Position, *string, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	args := []any{orgID, deviceID, from.UTC(), to.UTC()}
	clauses := []string{"organization_id = $1", "device_id = $2", "fix_time >= $3", "fix_time <= $4"}
	if validOnly != nil {
		args = append(args, *validOnly)
		clauses = append(clauses, fmt.Sprintf("valid = $%d", len(args)))
	}
	if cursor != nil {
		args = append(args, cursor.Time.UTC(), cursor.ID)
		clauses = append(clauses, fmt.Sprintf("(fix_time, id) < ($%d::timestamptz, $%d::bigint)", len(args)-1, len(args)))
	}
	args = append(args, limit+1)

	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT id, organization_id, device_id, protocol, server_time, device_time, fix_time, valid,
		       latitude, longitude, altitude_m, speed_kph, course, accuracy_m, address, network, attributes
		FROM positions
		WHERE %s
		ORDER BY fix_time DESC, id DESC
		LIMIT $%d
	`, strings.Join(clauses, " AND "), len(args)), args...)
	if err != nil {
		return nil, nil, fmt.Errorf("list positions: %w", err)
	}
	defer rows.Close()

	out := make([]models.Position, 0, limit+1)
	for rows.Next() {
		var p models.Position
		if err := rows.Scan(
			&p.ID, &p.OrganizationID, &p.DeviceID, &p.Protocol, &p.ServerTime, &p.DeviceTime,
			&p.FixTime, &p.Valid, &p.Latitude, &p.Longitude, &p.AltitudeM, &p.SpeedKPH,
			&p.Course, &p.AccuracyM, &p.Address, &p.Network, &p.Attributes,
		); err != nil {
			return nil, nil, fmt.Errorf("scan position: %w", err)
		}
		p.ServerTime = p.ServerTime.UTC()
		p.DeviceTime = p.DeviceTime.UTC()
		p.FixTime = p.FixTime.UTC()
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("iterate positions: %w", err)
	}

	var next *string
	if len(out) > limit {
		out = out[:limit]
		last := out[len(out)-1]
		tok := EncodeCursor(last.FixTime, last.ID)
		next = &tok
	}
	return out, next, nil
}

// GeofenceRepo handles PostGIS geofence CRUD.
type GeofenceRepo struct {
	db Executor
}

func NewGeofenceRepo(db Executor) *GeofenceRepo {
	return &GeofenceRepo{db: db}
}

func (r *GeofenceRepo) Create(ctx context.Context, g *models.Geofence) error {
	if len(g.Attributes) == 0 {
		g.Attributes = json.RawMessage(`{}`)
	}
	var geomText string
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO geofences (organization_id, calendar_id, name, description, area_type, geom, radius_m, attributes)
		VALUES ($1, $2, $3, $4, $5, ST_SetSRID(ST_GeomFromGeoJSON($6), 4326), $7, $8)
		RETURNING id, ST_AsGeoJSON(geom)::text, created_at, updated_at
	`, g.OrganizationID, g.CalendarID, strings.TrimSpace(g.Name), g.Description, g.AreaType, string(g.Geometry), g.RadiusM, g.Attributes).
		Scan(&g.ID, &geomText, &g.CreatedAt, &g.UpdatedAt)
	if err != nil {
		return fmt.Errorf("create geofence: %w", err)
	}
	g.Geometry = json.RawMessage(geomText)
	return nil
}

func (r *GeofenceRepo) FindByID(ctx context.Context, orgID, id uuid.UUID) (*models.Geofence, error) {
	var (
		g        models.Geofence
		geomText string
	)
	err := r.db.QueryRowContext(ctx, `
		SELECT id, organization_id, calendar_id, name, description, area_type, ST_AsGeoJSON(geom)::text, radius_m, attributes, created_at, updated_at
		FROM geofences
		WHERE organization_id = $1 AND id = $2
	`, orgID, id).Scan(&g.ID, &g.OrganizationID, &g.CalendarID, &g.Name, &g.Description, &g.AreaType, &geomText, &g.RadiusM, &g.Attributes, &g.CreatedAt, &g.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find geofence: %w", err)
	}
	g.Geometry = json.RawMessage(geomText)
	return &g, nil
}

func (r *GeofenceRepo) ListByOrg(ctx context.Context, orgID uuid.UUID) ([]models.Geofence, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, organization_id, calendar_id, name, description, area_type, ST_AsGeoJSON(geom)::text, radius_m, attributes, created_at, updated_at
		FROM geofences
		WHERE organization_id = $1
		ORDER BY LOWER(name) ASC
	`, orgID)
	if err != nil {
		return nil, fmt.Errorf("list geofences: %w", err)
	}
	defer rows.Close()

	out := make([]models.Geofence, 0)
	for rows.Next() {
		var (
			g        models.Geofence
			geomText string
		)
		if err := rows.Scan(&g.ID, &g.OrganizationID, &g.CalendarID, &g.Name, &g.Description, &g.AreaType, &geomText, &g.RadiusM, &g.Attributes, &g.CreatedAt, &g.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan geofence: %w", err)
		}
		g.Geometry = json.RawMessage(geomText)
		out = append(out, g)
	}
	return out, rows.Err()
}

func (r *GeofenceRepo) Update(ctx context.Context, g *models.Geofence) error {
	var geomText string
	err := r.db.QueryRowContext(ctx, `
		UPDATE geofences
		SET calendar_id = $3, name = $4, description = $5, area_type = $6,
		    geom = ST_SetSRID(ST_GeomFromGeoJSON($7), 4326), radius_m = $8, attributes = $9
		WHERE organization_id = $1 AND id = $2
		RETURNING ST_AsGeoJSON(geom)::text, updated_at
	`, g.OrganizationID, g.ID, g.CalendarID, strings.TrimSpace(g.Name), g.Description, g.AreaType, string(g.Geometry), g.RadiusM, g.Attributes).
		Scan(&geomText, &g.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("update geofence: %w", err)
	}
	g.Geometry = json.RawMessage(geomText)
	return nil
}

func (r *GeofenceRepo) Delete(ctx context.Context, orgID, id uuid.UUID) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM geofences WHERE organization_id = $1 AND id = $2`, orgID, id)
	if err != nil {
		return fmt.Errorf("delete geofence: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// EventFilter configures cursor-paginated event queries.
type EventFilter struct {
	DeviceID    *uuid.UUID
	Type        string
	UnackedOnly bool
	Cursor      *Cursor
	Limit       int
}

// EventRepo handles fleet domain events and acknowledgements.
type EventRepo struct {
	db Executor
}

func NewEventRepo(db Executor) *EventRepo {
	return &EventRepo{db: db}
}

func (r *EventRepo) ListCursor(ctx context.Context, p policies.Principal, filter EventFilter) ([]models.Event, *string, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	args := []any{p.OrgID}
	clauses := []string{"e.organization_id = $1"}

	if !policies.HasOrgWideFleetAccess(p) {
		groupIDs := p.GroupIDs
		if groupIDs == nil {
			groupIDs = []uuid.UUID{}
		}
		args = append(args, groupIDs, p.UserID)
		clauses = append(clauses, fmt.Sprintf(`EXISTS (
			SELECT 1 FROM devices d
			WHERE d.organization_id = $1 AND d.id = e.device_id
			  AND (d.group_id = ANY($%d::uuid[]) OR EXISTS (
				SELECT 1 FROM device_assignments da WHERE da.organization_id = $1 AND da.device_id = d.id AND da.user_id = $%d
			  ))
		)`, len(args)-1, len(args)))
	}
	if filter.DeviceID != nil {
		args = append(args, *filter.DeviceID)
		clauses = append(clauses, fmt.Sprintf("e.device_id = $%d", len(args)))
	}
	if t := strings.TrimSpace(filter.Type); t != "" {
		args = append(args, t)
		clauses = append(clauses, fmt.Sprintf("e.type = $%d", len(args)))
	}
	if filter.UnackedOnly {
		clauses = append(clauses, "e.acknowledged_at IS NULL")
	}
	if filter.Cursor != nil {
		args = append(args, filter.Cursor.Time.UTC(), filter.Cursor.ID)
		clauses = append(clauses, fmt.Sprintf("(e.event_time, e.id) < ($%d::timestamptz, $%d::bigint)", len(args)-1, len(args)))
	}
	args = append(args, limit+1)

	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT e.id, e.organization_id, e.device_id, e.type, e.event_time, e.position_id,
		       e.position_time, e.geofence_id, e.maintenance_id, e.attributes,
		       e.acknowledged_at, e.acknowledged_by, e.created_at
		FROM events e
		WHERE %s
		ORDER BY e.event_time DESC, e.id DESC
		LIMIT $%d
	`, strings.Join(clauses, " AND "), len(args)), args...)
	if err != nil {
		return nil, nil, fmt.Errorf("list events: %w", err)
	}
	defer rows.Close()

	out := make([]models.Event, 0, limit+1)
	for rows.Next() {
		var e models.Event
		if err := rows.Scan(
			&e.ID, &e.OrganizationID, &e.DeviceID, &e.Type, &e.EventTime, &e.PositionID,
			&e.PositionTime, &e.GeofenceID, &e.MaintenanceID, &e.Attributes,
			&e.AcknowledgedAt, &e.AcknowledgedBy, &e.CreatedAt,
		); err != nil {
			return nil, nil, fmt.Errorf("scan event: %w", err)
		}
		e.EventTime = e.EventTime.UTC()
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	var next *string
	if len(out) > limit {
		out = out[:limit]
		last := out[len(out)-1]
		tok := EncodeCursor(last.EventTime, last.ID)
		next = &tok
	}
	return out, next, nil
}

func (r *EventRepo) Acknowledge(ctx context.Context, orgID, userID uuid.UUID, eventID int64) (*models.Event, error) {
	var e models.Event
	err := r.db.QueryRowContext(ctx, `
		UPDATE events
		SET acknowledged_at = COALESCE(acknowledged_at, NOW()),
		    acknowledged_by = COALESCE(acknowledged_by, $3)
		WHERE organization_id = $1 AND id = $2
		RETURNING id, organization_id, device_id, type, event_time, position_id, position_time,
		          geofence_id, maintenance_id, attributes, acknowledged_at, acknowledged_by, created_at
	`, orgID, eventID, userID).Scan(
		&e.ID, &e.OrganizationID, &e.DeviceID, &e.Type, &e.EventTime, &e.PositionID,
		&e.PositionTime, &e.GeofenceID, &e.MaintenanceID, &e.Attributes,
		&e.AcknowledgedAt, &e.AcknowledgedBy, &e.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("acknowledge event: %w", err)
	}
	return &e, nil
}
