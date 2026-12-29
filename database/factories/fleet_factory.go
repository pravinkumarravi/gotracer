package factories

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"

	"app/models"
)

// CreateDevice inserts a test device with a unique 15-digit IMEI-style unique_id.
func CreateDevice(ctx context.Context, db *sql.DB, orgID uuid.UUID, mutate ...func(*models.Device)) (*models.Device, error) {
	n, _ := rand.Int(rand.Reader, big.NewInt(900000000))
	d := &models.Device{
		OrganizationID: orgID,
		Name:           fmt.Sprintf("Test Device %d", n.Int64()),
		UniqueID:       fmt.Sprintf("860000%09d", n.Int64()+100000000),
		Status:         models.DeviceStatusUnknown,
		Category:       "car",
		Attributes:     json.RawMessage(`{}`),
	}
	for _, fn := range mutate {
		fn(d)
	}
	err := db.QueryRowContext(ctx, `
		INSERT INTO devices (organization_id, group_id, name, unique_id, status, category, model, attributes)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, created_at, updated_at
	`, d.OrganizationID, d.GroupID, d.Name, d.UniqueID, d.Status, d.Category, d.Model, d.Attributes).
		Scan(&d.ID, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("factory create device: %w", err)
	}
	return d, nil
}

// CreatePosition inserts a position fix into the partitioned positions table.
func CreatePosition(ctx context.Context, db *sql.DB, device *models.Device, fixTime time.Time, lat, lon float64, protocol string) (*models.Position, error) {
	if protocol == "" {
		protocol = "osmand"
	}
	p := &models.Position{
		OrganizationID: device.OrganizationID,
		DeviceID:       device.ID,
		Protocol:       protocol,
		ServerTime:     time.Now().UTC(),
		DeviceTime:     fixTime.UTC(),
		FixTime:        fixTime.UTC(),
		Valid:          true,
		Latitude:       lat,
		Longitude:      lon,
		Attributes:     json.RawMessage(`{}`),
	}
	err := db.QueryRowContext(ctx, `
		INSERT INTO positions (organization_id, device_id, protocol, server_time, device_time, fix_time, valid, latitude, longitude, attributes)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING id
	`, p.OrganizationID, p.DeviceID, p.Protocol, p.ServerTime, p.DeviceTime, p.FixTime, p.Valid, p.Latitude, p.Longitude, p.Attributes).
		Scan(&p.ID)
	if err != nil {
		return nil, fmt.Errorf("factory create position: %w", err)
	}
	return p, nil
}

// CreateGeofenceCircle inserts a circle geofence centered at (lat, lon).
func CreateGeofenceCircle(ctx context.Context, db *sql.DB, orgID uuid.UUID, name string, lat, lon, radiusM float64) (*models.Geofence, error) {
	geoJSON := fmt.Sprintf(`{"type":"Point","coordinates":[%f,%f]}`, lon, lat)
	g := &models.Geofence{
		OrganizationID: orgID,
		Name:           name,
		AreaType:       "circle",
		RadiusM:        &radiusM,
		Attributes:     json.RawMessage(`{}`),
	}
	var geomText string
	err := db.QueryRowContext(ctx, `
		INSERT INTO geofences (organization_id, name, area_type, geom, radius_m, attributes)
		VALUES ($1, $2, 'circle', ST_SetSRID(ST_GeomFromGeoJSON($3), 4326), $4, $5)
		RETURNING id, ST_AsGeoJSON(geom)::text, created_at, updated_at
	`, orgID, name, geoJSON, radiusM, g.Attributes).
		Scan(&g.ID, &geomText, &g.CreatedAt, &g.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("factory create circle geofence: %w", err)
	}
	g.Geometry = json.RawMessage(geomText)
	return g, nil
}

// CreateDriver inserts a test driver scoped to orgID.
func CreateDriver(ctx context.Context, db *sql.DB, orgID uuid.UUID, name, uniqueID string) (*models.Driver, error) {
	d := &models.Driver{
		OrganizationID: orgID,
		Name:           name,
		UniqueID:       uniqueID,
		Attributes:     json.RawMessage(`{}`),
	}
	err := db.QueryRowContext(ctx, `
		INSERT INTO drivers (organization_id, name, unique_id, attributes)
		VALUES ($1, $2, $3, $4)
		RETURNING id, created_at, updated_at
	`, orgID, name, uniqueID, d.Attributes).Scan(&d.ID, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("factory create driver: %w", err)
	}
	return d, nil
}
