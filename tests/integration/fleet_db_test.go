//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"app/database/factories"
	"app/models"
	"app/repositories"
)

func TestFleetDB_PartitionRoutingAndGeneratedGeom(t *testing.T) {
	ctx := context.Background()
	db := openTestSQL(t)
	orgs := repositories.NewOrganizationRepo(db)

	org := &models.Organization{Name: "Fleet DB Org", Slug: "fleet-db-" + time.Now().Format("150405.000")}
	require.NoError(t, orgs.Create(ctx, org))
	dev, err := factories.CreateDevice(ctx, db, org.ID)
	require.NoError(t, err)

	now := time.Now().UTC().Truncate(time.Second)
	pos, err := factories.CreatePosition(ctx, db, dev, now, 13.0827, 80.2707, "osmand")
	require.NoError(t, err)

	var x, y float64
	require.NoError(t, db.QueryRowContext(ctx, `
		SELECT ST_X(geom), ST_Y(geom) FROM positions WHERE id = $1 AND fix_time = $2
	`, pos.ID, now).Scan(&x, &y))
	assert.InDelta(t, 80.2707, x, 1e-6)
	assert.InDelta(t, 13.0827, y, 1e-6)

	// Old timestamp routes into positions_default without error.
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	_, err = factories.CreatePosition(ctx, db, dev, old, 12.97, 77.59, "gt06")
	require.NoError(t, err)

	var defaultCount int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM positions_default WHERE device_id = $1`, dev.ID).Scan(&defaultCount))
	assert.Equal(t, 1, defaultCount)

	// ensure_positions_partition is idempotent.
	var p1, p2 string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT ensure_positions_partition('2028-06-15')`).Scan(&p1))
	require.NoError(t, db.QueryRowContext(ctx, `SELECT ensure_positions_partition('2028-06-15')`).Scan(&p2))
	assert.Equal(t, "positions_2028_06", p1)
	assert.Equal(t, p1, p2)
}

func TestFleetDB_GeofenceSpatialChecksAndBowtieRejection(t *testing.T) {
	ctx := context.Background()
	db := openTestSQL(t)
	orgs := repositories.NewOrganizationRepo(db)

	org := &models.Organization{Name: "Geo Org", Slug: "geo-org-" + time.Now().Format("150405.000")}
	require.NoError(t, orgs.Create(ctx, org))

	// Circle geofence (500m radius).
	_, err := factories.CreateGeofenceCircle(ctx, db, org.ID, "Harbor Gate", 13.0827, 80.2707, 500)
	require.NoError(t, err)

	var inside bool
	require.NoError(t, db.QueryRowContext(ctx, `
		SELECT ST_DWithin(geom::geography, ST_SetSRID(ST_MakePoint(80.2707, 13.0867), 4326)::geography, radius_m)
		FROM geofences WHERE organization_id = $1 AND name = 'Harbor Gate'
	`, org.ID).Scan(&inside))
	assert.True(t, inside)

	// Self-intersecting bowtie polygon must be rejected by chk_geofence_geometry_rules.
	bowtie := `{"type":"Polygon","coordinates":[[[0,0],[2,2],[2,0],[0,2],[0,0]]]}`
	_, err = db.ExecContext(ctx, `
		INSERT INTO geofences (organization_id, name, area_type, geom, radius_m, attributes)
		VALUES ($1, 'Bad Bowtie', 'polygon', ST_SetSRID(ST_GeomFromGeoJSON($2), 4326), NULL, $3)
	`, org.ID, bowtie, json.RawMessage(`{}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "23514")
}
