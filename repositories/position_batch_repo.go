package repositories

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"app/internal/tracking/pipeline"
)

type posDedupKey struct {
	deviceID uuid.UUID
	fixTime  time.Time
	lat      float64
	lon      float64
}

// PositionBatchRepo performs idempotent UNNEST batch writes (omitting generated geom),
// monotonic device_latest_positions upserts, driver updates, and device state hydration.
type PositionBatchRepo struct {
	db *sql.DB
}

func NewPositionBatchRepo(db *sql.DB) *PositionBatchRepo {
	return &PositionBatchRepo{db: db}
}

func (r *PositionBatchRepo) WriteBatch(ctx context.Context, items []pipeline.EnrichedPosition) (map[int]int64, int64, error) {
	if len(items) == 0 {
		return map[int]int64{}, 0, nil
	}

	orgIDs := make([]string, len(items))
	devIDs := make([]string, len(items))
	protocols := make([]string, len(items))
	serverTimes := make([]time.Time, len(items))
	deviceTimes := make([]time.Time, len(items))
	fixTimes := make([]time.Time, len(items))
	valids := make([]bool, len(items))
	lats := make([]float64, len(items))
	lons := make([]float64, len(items))
	alts := make([]float64, len(items))
	speeds := make([]float64, len(items))
	courses := make([]float64, len(items))
	accs := make([]*float64, len(items))
	networks := make([]*string, len(items))
	attrs := make([]string, len(items))

	indexByKey := make(map[posDedupKey]int, len(items))

	for i, p := range items {
		ft := p.FixTime.UTC()
		orgIDs[i] = p.OrganizationID.String()
		devIDs[i] = p.DeviceID.String()
		protocols[i] = p.Protocol
		serverTimes[i] = p.ServerTime.UTC()
		deviceTimes[i] = p.DeviceTime.UTC()
		fixTimes[i] = ft
		valids[i] = p.Valid
		lats[i] = p.Latitude
		lons[i] = p.Longitude
		alts[i] = p.AltitudeM
		speeds[i] = p.SpeedKPH
		courses[i] = p.Course
		accs[i] = p.AccuracyM
		if len(p.Network) > 0 {
			if nb, err := json.Marshal(p.Network); err == nil {
				s := string(nb)
				networks[i] = &s
			}
		}
		ab, err := json.Marshal(p.Attributes)
		if err != nil || len(ab) == 0 {
			attrs[i] = "{}"
		} else {
			attrs[i] = string(ab)
		}
		indexByKey[posDedupKey{deviceID: p.DeviceID, fixTime: ft.Truncate(time.Microsecond), lat: p.Latitude, lon: p.Longitude}] = i
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("begin position batch tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// Omit generated column `geom`.
	rows, err := tx.QueryContext(ctx, `
		INSERT INTO positions (
			organization_id, device_id, protocol, server_time, device_time, fix_time,
			valid, latitude, longitude, altitude_m, speed_kph, course, accuracy_m,
			network, attributes
		)
		SELECT
			u.org_id, u.dev_id, u.protocol, u.server_time, u.device_time, u.fix_time,
			u.valid, u.lat, u.lon, u.alt, u.speed, u.course, u.acc,
			u.network::jsonb, u.attrs::jsonb
		FROM UNNEST(
			$1::uuid[], $2::uuid[], $3::text[], $4::timestamptz[], $5::timestamptz[], $6::timestamptz[],
			$7::boolean[], $8::double precision[], $9::double precision[], $10::double precision[],
			$11::double precision[], $12::double precision[], $13::double precision[],
			$14::text[], $15::text[]
		) AS u(org_id, dev_id, protocol, server_time, device_time, fix_time, valid, lat, lon, alt, speed, course, acc, network, attrs)
		ON CONFLICT (device_id, fix_time, latitude, longitude) DO NOTHING
		RETURNING id, device_id, fix_time, latitude, longitude
	`, orgIDs, devIDs, protocols, serverTimes, deviceTimes, fixTimes,
		valids, lats, lons, alts, speeds, courses, accs, networks, attrs)
	if err != nil {
		return nil, 0, fmt.Errorf("insert positions batch: %w", err)
	}

	insertedIDs := make(map[int]int64, len(items))
	latestByDev := make(map[uuid.UUID]int)
	for rows.Next() {
		var (
			id    int64
			devID uuid.UUID
			ft    time.Time
			lat   float64
			lon   float64
		)
		if scanErr := rows.Scan(&id, &devID, &ft, &lat, &lon); scanErr != nil {
			_ = rows.Close()
			return nil, 0, fmt.Errorf("scan inserted position: %w", scanErr)
		}
		key := posDedupKey{deviceID: devID, fixTime: ft.UTC().Truncate(time.Microsecond), lat: lat, lon: lon}
		if idx, ok := indexByKey[key]; ok {
			insertedIDs[idx] = id
			if prevIdx, exists := latestByDev[devID]; !exists || items[idx].FixTime.After(items[prevIdx].FixTime) {
				latestByDev[devID] = idx
			}
		}
	}
	if err := rows.Close(); err != nil {
		return nil, 0, err
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	// Monotonic device_latest_positions & devices.last_update upserts.
	for devID, idx := range latestByDev {
		p := items[idx]
		posID := insertedIDs[idx]
		ab, _ := json.Marshal(p.Attributes)
		if len(ab) == 0 {
			ab = []byte("{}")
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO device_latest_positions (
				device_id, organization_id, position_id, protocol, fix_time, server_time,
				valid, latitude, longitude, altitude_m, speed_kph, course, attributes, updated_at
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13::jsonb,NOW())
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
				attributes  = EXCLUDED.attributes,
				updated_at  = NOW()
			WHERE EXCLUDED.fix_time >= device_latest_positions.fix_time
		`, devID, p.OrganizationID, posID, p.Protocol, p.FixTime.UTC(), p.ServerTime.UTC(),
			p.Valid, p.Latitude, p.Longitude, p.AltitudeM, p.SpeedKPH, p.Course, string(ab))
		if err != nil {
			return nil, 0, fmt.Errorf("upsert device_latest_positions: %w", err)
		}

		if p.DriverChanged && p.CurrentDriverID != nil {
			_, err = tx.ExecContext(ctx, `
				UPDATE devices
				SET last_update = GREATEST(COALESCE(last_update, $3), $3),
				    status = 'online',
				    current_driver_id = $4
				WHERE organization_id = $1 AND id = $2
			`, p.OrganizationID, devID, p.ServerTime.UTC(), *p.CurrentDriverID)
		} else {
			_, err = tx.ExecContext(ctx, `
				UPDATE devices
				SET last_update = GREATEST(COALESCE(last_update, $3), $3),
				    status = 'online'
				WHERE organization_id = $1 AND id = $2
			`, p.OrganizationID, devID, p.ServerTime.UTC())
		}
		if err != nil {
			return nil, 0, fmt.Errorf("update device heartbeat: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, 0, fmt.Errorf("commit position batch: %w", err)
	}
	dedup := int64(len(items) - len(insertedIDs))
	return insertedIDs, dedup, nil
}

// PatchPositionAddress updates a position's reverse-geocoded address using partition pruning (id + fix_time).
func (r *PositionBatchRepo) PatchPositionAddress(ctx context.Context, orgID, deviceID uuid.UUID, positionID int64, fixTime time.Time, address string, updateLatest bool) error {
	if _, err := r.db.ExecContext(ctx, `
		UPDATE positions
		SET address = $4
		WHERE organization_id = $1 AND id = $2 AND fix_time = $3
	`, orgID, positionID, fixTime.UTC(), address); err != nil {
		return fmt.Errorf("patch position address: %w", err)
	}
	if updateLatest {
		_, err := r.db.ExecContext(ctx, `
			UPDATE device_latest_positions
			SET address = $4, updated_at = NOW()
			WHERE organization_id = $1 AND device_id = $2 AND position_id = $3
		`, orgID, deviceID, positionID, address)
		if err != nil {
			return fmt.Errorf("patch latest position address: %w", err)
		}
	}
	return nil
}

// HydrateDeviceState loads the latest position snapshot from Postgres on cache miss.
func (r *PositionBatchRepo) HydrateDeviceState(ctx context.Context, orgID, deviceID uuid.UUID) (pipeline.DeviceState, bool, error) {
	var (
		st      pipeline.DeviceState
		rawAttr []byte
	)
	err := r.db.QueryRowContext(ctx, `
		SELECT device_id, organization_id, fix_time, server_time, latitude, longitude, valid, attributes
		FROM device_latest_positions
		WHERE organization_id = $1 AND device_id = $2
	`, orgID, deviceID).Scan(&st.DeviceID, &st.OrganizationID, &st.LastFixTime, &st.LastServerTime, &st.LastLat, &st.LastLon, &st.LastValid, &rawAttr)
	if errors.Is(err, sql.ErrNoRows) {
		return pipeline.DeviceState{}, false, nil
	}
	if err != nil {
		return pipeline.DeviceState{}, false, fmt.Errorf("hydrate device state: %w", err)
	}
	st.LastFixTime = st.LastFixTime.UTC()
	st.LastServerTime = st.LastServerTime.UTC()
	st.LastAttrs = make(map[string]any)
	if len(rawAttr) > 0 {
		_ = json.Unmarshal(rawAttr, &st.LastAttrs)
	}
	if td, ok := st.LastAttrs["totalDistance"].(float64); ok {
		st.TotalDistanceM = td
	}
	if h, ok := st.LastAttrs["hours"].(float64); ok {
		st.EngineHoursMS = int64(h)
	}
	if ig, ok := st.LastAttrs["ignition"].(bool); ok {
		st.Ignition = &ig
	}
	if m, ok := st.LastAttrs["motion"].(bool); ok {
		st.Motion = m
	}
	return st, true, nil
}

// ResolveDriverID looks up a driver UUID by organization-scoped unique_id.
func (r *PositionBatchRepo) ResolveDriverID(ctx context.Context, orgID uuid.UUID, uniqueID string) (*uuid.UUID, error) {
	var id uuid.UUID
	err := r.db.QueryRowContext(ctx, `
		SELECT id FROM drivers WHERE organization_id = $1 AND unique_id = $2 LIMIT 1
	`, orgID, uniqueID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("resolve driver unique id: %w", err)
	}
	return &id, nil
}
