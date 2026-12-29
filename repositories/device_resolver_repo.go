package repositories

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"app/internal/tracking/protocol"
	"app/internal/tracking/session"
)

// DeviceResolverRepo implements session.DeviceStore against PostgreSQL.
type DeviceResolverRepo struct {
	db Executor
}

func NewDeviceResolverRepo(db Executor) *DeviceResolverRepo {
	return &DeviceResolverRepo{db: db}
}

func (r *DeviceResolverRepo) FindByUniqueID(ctx context.Context, uniqueID string) (protocol.DeviceIdentity, bool, error) {
	var id protocol.DeviceIdentity
	err := r.db.QueryRowContext(ctx, `
		SELECT id, organization_id, unique_id, protocol_hint, (disabled_at IS NOT NULL) AS disabled, expiration_time
		FROM devices
		WHERE unique_id = $1
		LIMIT 1
	`, uniqueID).Scan(&id.ID, &id.OrganizationID, &id.UniqueID, &id.ProtocolHint, &id.Disabled, &id.ExpirationTime)
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.DeviceIdentity{}, false, nil
	}
	if err != nil {
		return protocol.DeviceIdentity{}, false, fmt.Errorf("find device identity: %w", err)
	}
	return id, true, nil
}

// UnknownDeviceRepo implements session.UnknownDeviceStore against PostgreSQL.
type UnknownDeviceRepo struct {
	db Executor
}

func NewUnknownDeviceRepo(db Executor) *UnknownDeviceRepo {
	return &UnknownDeviceRepo{db: db}
}

func (r *UnknownDeviceRepo) UpsertBatch(ctx context.Context, batch []session.UnknownSighting) error {
	for _, s := range batch {
		_, err := r.db.ExecContext(ctx, `
			INSERT INTO unknown_devices (unique_id, protocol, last_ip, packet_count, sample_payload, first_seen_at, last_seen_at)
			VALUES ($1, $2, NULLIF($3, '')::inet, $4, $5::jsonb, NOW(), NOW())
			ON CONFLICT (unique_id) DO UPDATE SET
				protocol       = EXCLUDED.protocol,
				last_ip        = EXCLUDED.last_ip,
				packet_count   = unknown_devices.packet_count + EXCLUDED.packet_count,
				sample_payload = EXCLUDED.sample_payload,
				last_seen_at   = NOW()
		`, s.UniqueID, s.Protocol, s.LastIP, s.PacketCount, s.SamplePayload)
		if err != nil {
			return fmt.Errorf("upsert unknown device %s: %w", s.UniqueID, err)
		}
	}
	return nil
}

func (r *UnknownDeviceRepo) Prune(ctx context.Context, maxRows int) error {
	_, err := r.db.ExecContext(ctx, `
		DELETE FROM unknown_devices
		WHERE unique_id IN (
			SELECT unique_id FROM unknown_devices
			ORDER BY last_seen_at DESC
			OFFSET $1
		)
	`, maxRows)
	if err != nil {
		return fmt.Errorf("prune unknown devices: %w", err)
	}
	return nil
}
