package seeders

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/config"
	"go.laravel.com/db"

	"app/models"
	"app/repositories"
)

// seedSampleFleet idempotently populates 5 devices, 2 drivers, 3 geofences
// (polygon, circle, linestring), 1 maintenance plan, sample positions, events,
// and 1 saved command for the seeded dev org. Refuses to run in production.
func seedSampleFleet(ctx context.Context) error {
	if strings.EqualFold(string(config.From(ctx).App.Env), "production") {
		return errors.New("refusing to run dev fleet seeder in production")
	}

	pool := db.From(ctx).Pool()
	orgSlug := envOr("SEED_ORG_SLUG", "demo-fleet")
	org, err := repositories.NewOrganizationRepo(pool).FindBySlug(ctx, orgSlug)
	if err != nil {
		return fmt.Errorf("lookup seed org %q (run auth seeder first): %w", orgSlug, err)
	}

	groups, err := repositories.NewGroupRepo(pool).ListByOrg(ctx, org.ID)
	if err != nil {
		return err
	}
	var rootGroupID any
	for _, g := range groups {
		if g.ParentID == nil {
			rootGroupID = g.ID
			break
		}
	}

	sampleDevices := []struct {
		name     string
		uniqueID string
		category string
		model    string
		lat      float64
		lon      float64
	}{
		{"Van 01", "860000000000001", "van", "Sprinter", 13.0827, 80.2707},
		{"Truck 02", "860000000000002", "truck", "FMB920", 13.0604, 80.2496},
		{"Car 03", "860000000000003", "car", "GT06N", 13.0418, 80.2341},
		{"Bike 04", "860000000000004", "motorcycle", "H02", 13.0102, 80.2150},
		{"Bus 05", "860000000000005", "bus", "FMB130", 13.1067, 80.2206},
	}

	baseTime := time.Now().UTC().Truncate(time.Minute).Add(-60 * time.Minute)
	posRepo := repositories.NewPositionRepo(pool)

	for _, sd := range sampleDevices {
		_, err := pool.ExecContext(ctx, `
			INSERT INTO devices (organization_id, group_id, name, unique_id, status, category, model, attributes)
			VALUES ($1, $2, $3, $4, 'offline', $5, $6, '{}'::jsonb)
			ON CONFLICT (unique_id) DO NOTHING
		`, org.ID, rootGroupID, sd.name, sd.uniqueID, sd.category, sd.model)
		if err != nil {
			return fmt.Errorf("seed device %s: %w", sd.uniqueID, err)
		}

		var devID uuid.UUID
		if err := pool.QueryRowContext(ctx, `SELECT id FROM devices WHERE organization_id = $1 AND unique_id = $2`, org.ID, sd.uniqueID).Scan(&devID); err != nil {
			continue
		}

		var latestPos models.LatestPosition
		for i := range 25 {
			ft := baseTime.Add(time.Duration(i*2) * time.Minute)
			lat := sd.lat + float64(i)*0.0005
			lon := sd.lon + float64(i)*0.0004
			var posID int64
			err := pool.QueryRowContext(ctx, `
				INSERT INTO positions (organization_id, device_id, protocol, server_time, device_time, fix_time, valid, latitude, longitude, speed_kph, course, attributes)
				VALUES ($1, $2, 'osmand', $3, $3, $3, TRUE, $4, $5, 42.5, 90, '{"ignition":true,"motion":true}'::jsonb)
				ON CONFLICT (device_id, fix_time, latitude, longitude) DO NOTHING
				RETURNING id
			`, org.ID, devID, ft, lat, lon).Scan(&posID)
			if err == nil && posID > 0 {
				latestPos = models.LatestPosition{
					DeviceID:       devID,
					OrganizationID: org.ID,
					PositionID:     posID,
					Protocol:       "osmand",
					FixTime:        ft,
					ServerTime:     ft,
					Valid:          true,
					Latitude:       lat,
					Longitude:      lon,
					SpeedKPH:       42.5,
					Course:         90,
					Attributes:     json.RawMessage(`{"ignition":true,"motion":true}`),
				}
				_ = posRepo.UpsertLatest(ctx, &latestPos)
			}
		}
	}

	// Drivers
	for _, dr := range []struct{ name, uid string }{
		{"Arjun Kumar", "RFID-1001"},
		{"Meera Nair", "RFID-1002"},
	} {
		_, _ = pool.ExecContext(ctx, `
			INSERT INTO drivers (organization_id, name, unique_id)
			VALUES ($1, $2, $3)
			ON CONFLICT (organization_id, unique_id) DO NOTHING
		`, org.ID, dr.name, dr.uid)
	}

	// Geofences (polygon, circle, linestring)
	_, _ = pool.ExecContext(ctx, `
		INSERT INTO geofences (organization_id, name, description, area_type, geom, radius_m)
		VALUES
			($1, 'Central Depot', 'Main parking yard', 'polygon',
			 ST_SetSRID(ST_GeomFromGeoJSON('{"type":"Polygon","coordinates":[[[80.26,13.07],[80.28,13.07],[80.28,13.09],[80.26,13.09],[80.26,13.07]]]}'), 4326), NULL),
			($1, 'Harbor Gate', '500m entry perimeter', 'circle',
			 ST_SetSRID(ST_GeomFromGeoJSON('{"type":"Point","coordinates":[80.29,13.09]}'), 4326), 500),
			($1, 'Highway Route NH48', '250m corridor buffer', 'linestring',
			 ST_SetSRID(ST_GeomFromGeoJSON('{"type":"LineString","coordinates":[[80.22,13.02],[80.25,13.05],[80.28,13.08]]}'), 4326), 250)
		ON CONFLICT (organization_id, name) DO NOTHING
	`, org.ID)

	// Maintenance plan
	_, _ = pool.ExecContext(ctx, `
		INSERT INTO maintenances (organization_id, name, type, start_value, period_value)
		VALUES ($1, 'Oil Change — 10,000 km', 'totalDistance', 0, 10000000)
		ON CONFLICT (organization_id, name) DO NOTHING
	`, org.ID)

	// Saved command template
	_, _ = pool.ExecContext(ctx, `
		INSERT INTO saved_commands (organization_id, description, type, text_channel)
		VALUES ($1, 'Request Single Position', 'positionSingle', FALSE)
		ON CONFLICT (organization_id, description) DO NOTHING
	`, org.ID)

	return nil
}
