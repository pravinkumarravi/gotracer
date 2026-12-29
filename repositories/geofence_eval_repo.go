package repositories

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"

	"app/internal/tracking/pipeline"
)

// GeofenceEvalRepo evaluates PostGIS geofences (circle, polygon, linestring)
// assigned directly or via recursive group inheritance, with an empty-set short-circuit cache.
type GeofenceEvalRepo struct {
	db       *sql.DB
	emptyTTL time.Duration

	mu         sync.RWMutex
	emptyCache map[uuid.UUID]time.Time
}

func NewGeofenceEvalRepo(db *sql.DB, emptyTTL time.Duration) *GeofenceEvalRepo {
	if emptyTTL <= 0 {
		emptyTTL = 2 * time.Minute
	}
	return &GeofenceEvalRepo{
		db:         db,
		emptyTTL:   emptyTTL,
		emptyCache: make(map[uuid.UUID]time.Time),
	}
}

func (r *GeofenceEvalRepo) Evaluate(ctx context.Context, pos pipeline.EnrichedPosition) ([]pipeline.GeofenceStateChange, error) {
	if pos.OutOfOrder || !pos.Valid {
		return nil, nil
	}

	r.mu.RLock()
	exp, isEmpty := r.emptyCache[pos.DeviceID]
	r.mu.RUnlock()
	if isEmpty && time.Now().Before(exp) {
		return nil, nil
	}

	rows, err := r.db.QueryContext(ctx, `
		WITH RECURSIVE group_chain AS (
			SELECT d.group_id
			FROM devices d
			WHERE d.organization_id = $1 AND d.id = $2 AND d.group_id IS NOT NULL
			UNION
			SELECT g.parent_id
			FROM groups g
			JOIN group_chain gc ON g.id = gc.group_id
			WHERE g.organization_id = $1 AND g.parent_id IS NOT NULL
		),
		applicable AS (
			SELECT gf.id, gf.name, gf.area_type, gf.geom, gf.radius_m
			FROM geofences gf
			WHERE gf.organization_id = $1
			  AND (
				EXISTS (
					SELECT 1 FROM device_geofences dg
					WHERE dg.organization_id = $1 AND dg.device_id = $2 AND dg.geofence_id = gf.id
				)
				OR EXISTS (
					SELECT 1 FROM group_geofences gg
					JOIN group_chain gc ON gc.group_id = gg.group_id
					WHERE gg.organization_id = $1 AND gg.geofence_id = gf.id
				)
			  )
		)
		SELECT
			a.id,
			a.name,
			CASE a.area_type
				WHEN 'circle' THEN ST_DWithin(a.geom::geography, ST_SetSRID(ST_MakePoint($4, $3), 4326)::geography, a.radius_m)
				WHEN 'linestring' THEN ST_DWithin(a.geom::geography, ST_SetSRID(ST_MakePoint($4, $3), 4326)::geography, a.radius_m)
				ELSE ST_Covers(a.geom, ST_SetSRID(ST_MakePoint($4, $3), 4326))
			END AS is_inside,
			s.inside AS prev_inside,
			s.changed_at AS prev_changed_at
		FROM applicable a
		LEFT JOIN device_geofence_states s
			ON s.organization_id = $1 AND s.device_id = $2 AND s.geofence_id = a.id
	`, pos.OrganizationID, pos.DeviceID, pos.Latitude, pos.Longitude)
	if err != nil {
		return nil, fmt.Errorf("evaluate geofences: %w", err)
	}
	defer rows.Close()

	var (
		totalApplicable int
		changes         []pipeline.GeofenceStateChange
	)
	for rows.Next() {
		totalApplicable++
		var (
			gfID          uuid.UUID
			gfName        string
			isInside      bool
			prevInside    sql.NullBool
			prevChangedAt sql.NullTime
		)
		if scanErr := rows.Scan(&gfID, &gfName, &isInside, &prevInside, &prevChangedAt); scanErr != nil {
			return nil, fmt.Errorf("scan geofence eval: %w", scanErr)
		}
		if prevChangedAt.Valid && pos.FixTime.Before(prevChangedAt.Time.UTC()) {
			continue
		}
		if prevInside.Valid && prevInside.Bool == isInside {
			continue
		}
		if !prevInside.Valid && !isInside {
			// Seed initial outside state without emitting a spurious exit event.
			_, _ = r.db.ExecContext(ctx, `
				INSERT INTO device_geofence_states (device_id, geofence_id, organization_id, inside, changed_at, updated_at)
				VALUES ($1, $2, $3, FALSE, $4, NOW())
				ON CONFLICT (device_id, geofence_id) DO NOTHING
			`, pos.DeviceID, gfID, pos.OrganizationID, pos.FixTime.UTC())
			continue
		}
		_, err := r.db.ExecContext(ctx, `
			INSERT INTO device_geofence_states (device_id, geofence_id, organization_id, inside, changed_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, NOW())
			ON CONFLICT (device_id, geofence_id) DO UPDATE SET
				inside     = EXCLUDED.inside,
				changed_at = EXCLUDED.changed_at,
				updated_at = NOW()
			WHERE EXCLUDED.changed_at >= device_geofence_states.changed_at
		`, pos.DeviceID, gfID, pos.OrganizationID, isInside, pos.FixTime.UTC())
		if err != nil {
			return nil, fmt.Errorf("upsert geofence state: %w", err)
		}
		changes = append(changes, pipeline.GeofenceStateChange{
			OrganizationID: pos.OrganizationID,
			DeviceID:       pos.DeviceID,
			GeofenceID:     gfID,
			GeofenceName:   gfName,
			Inside:         isInside,
			ChangedAt:      pos.FixTime.UTC(),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if totalApplicable == 0 {
		r.mu.Lock()
		r.emptyCache[pos.DeviceID] = time.Now().Add(r.emptyTTL)
		r.mu.Unlock()
	}
	return changes, nil
}
