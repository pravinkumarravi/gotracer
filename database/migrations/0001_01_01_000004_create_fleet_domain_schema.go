package migrations

import (
	"context"

	"go.laravel.com/db"
)

// createFleetDomainSchema provisions the PostGIS fleet tracking domain tables,
// monthly range-partitioned positions table, hot latest-position snapshot,
// geofences, drivers, calendars, maintenances, events, commands, and
// unknown_devices. Forward-only per go.laravel.com v0.7.0 conventions.
func createFleetDomainSchema(ctx context.Context) error {
	_, err := db.Unprepared(ctx, `
CREATE EXTENSION IF NOT EXISTS postgis;

-- 1. Drivers
CREATE TABLE drivers (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id  UUID         NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name             VARCHAR(120) NOT NULL,
    unique_id        VARCHAR(64)  NOT NULL,
    phone            VARCHAR(40)  NOT NULL DEFAULT '',
    license_number   VARCHAR(64)  NOT NULL DEFAULT '',
    attributes       JSONB        NOT NULL DEFAULT '{}'::jsonb,
    created_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_drivers_org_unique_id UNIQUE (organization_id, unique_id)
);

CREATE INDEX idx_drivers_org_name ON drivers (organization_id, name);

CREATE TRIGGER trg_drivers_updated_at
    BEFORE UPDATE ON drivers
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 2. Calendars (RFC 5545 iCalendar rules consumed in Step 07)
CREATE TABLE calendars (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id  UUID         NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name             VARCHAR(120) NOT NULL,
    description      TEXT         NOT NULL DEFAULT '',
    ical_data        TEXT         NOT NULL,
    attributes       JSONB        NOT NULL DEFAULT '{}'::jsonb,
    created_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_calendars_org_name UNIQUE (organization_id, name)
);

CREATE INDEX idx_calendars_org_id ON calendars (organization_id);

CREATE TRIGGER trg_calendars_updated_at
    BEFORE UPDATE ON calendars
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 3. Devices
CREATE TABLE devices (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id    UUID         NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    group_id           UUID         NULL REFERENCES groups(id) ON DELETE SET NULL,
    current_driver_id  UUID         NULL REFERENCES drivers(id) ON DELETE SET NULL,
    calendar_id        UUID         NULL REFERENCES calendars(id) ON DELETE SET NULL,
    name               VARCHAR(120) NOT NULL,
    unique_id          VARCHAR(64)  NOT NULL,
    status             VARCHAR(16)  NOT NULL DEFAULT 'unknown'
                       CHECK (status IN ('online', 'offline', 'unknown')),
    last_update        TIMESTAMPTZ  NULL,
    protocol_hint      VARCHAR(32)  NOT NULL DEFAULT '',
    category           VARCHAR(32)  NOT NULL DEFAULT 'default'
                       CHECK (category IN (
                           'default', 'car', 'truck', 'van', 'bus', 'motorcycle',
                           'bicycle', 'trailer', 'boat', 'person', 'animal', 'machinery'
                       )),
    model              VARCHAR(80)  NOT NULL DEFAULT '',
    phone              VARCHAR(40)  NOT NULL DEFAULT '',
    contact            VARCHAR(120) NOT NULL DEFAULT '',
    expiration_time    TIMESTAMPTZ  NULL,
    disabled_at        TIMESTAMPTZ  NULL,
    attributes         JSONB        NOT NULL DEFAULT '{}'::jsonb,
    created_at         TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_devices_unique_id UNIQUE (unique_id)
);

CREATE INDEX idx_devices_org_group ON devices (organization_id, group_id);
CREATE INDEX idx_devices_org_status ON devices (organization_id, status) WHERE disabled_at IS NULL;
CREATE INDEX idx_devices_org_name ON devices (organization_id, LOWER(name));

CREATE TRIGGER trg_devices_updated_at
    BEFORE UPDATE ON devices
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 4. Direct User <-> Device permission overrides
CREATE TABLE device_assignments (
    organization_id  UUID        NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id          UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    device_id        UUID        NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, device_id)
);

CREATE INDEX idx_device_assignments_org_device ON device_assignments (organization_id, device_id);

-- 5. Device <-> Driver allowed links
CREATE TABLE device_drivers (
    organization_id  UUID        NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    device_id        UUID        NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    driver_id        UUID        NOT NULL REFERENCES drivers(id) ON DELETE CASCADE,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (device_id, driver_id)
);

CREATE INDEX idx_device_drivers_org_driver ON device_drivers (organization_id, driver_id);

-- 6. Positions (monthly range-partitioned high-volume table)
CREATE TABLE positions (
    id               BIGSERIAL        NOT NULL,
    organization_id  UUID             NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    device_id        UUID             NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    protocol         VARCHAR(32)      NOT NULL,
    server_time      TIMESTAMPTZ      NOT NULL DEFAULT NOW(),
    device_time      TIMESTAMPTZ      NOT NULL,
    fix_time         TIMESTAMPTZ      NOT NULL,
    valid            BOOLEAN          NOT NULL DEFAULT TRUE,
    latitude         DOUBLE PRECISION NOT NULL CHECK (latitude >= -90 AND latitude <= 90),
    longitude        DOUBLE PRECISION NOT NULL CHECK (longitude >= -180 AND longitude <= 180),
    altitude_m       DOUBLE PRECISION NOT NULL DEFAULT 0,
    speed_kph        DOUBLE PRECISION NOT NULL DEFAULT 0 CHECK (speed_kph >= 0),
    course           DOUBLE PRECISION NOT NULL DEFAULT 0 CHECK (course >= 0 AND course < 360),
    accuracy_m       DOUBLE PRECISION NULL CHECK (accuracy_m IS NULL OR accuracy_m >= 0),
    geom             geometry(Point, 4326) GENERATED ALWAYS AS (
                         ST_SetSRID(ST_MakePoint(longitude, latitude), 4326)
                     ) STORED,
    address          TEXT             NULL,
    network          JSONB            NULL,
    attributes       JSONB            NOT NULL DEFAULT '{}'::jsonb,
    CONSTRAINT pk_positions PRIMARY KEY (id, fix_time),
    CONSTRAINT uq_positions_dedup UNIQUE (device_id, fix_time, latitude, longitude)
) PARTITION BY RANGE (fix_time);

CREATE INDEX idx_positions_device_fix_id ON positions (device_id, fix_time DESC, id DESC);
CREATE INDEX idx_positions_org_fix ON positions (organization_id, fix_time DESC);
CREATE INDEX idx_positions_geom_gist ON positions USING GIST (geom);

CREATE OR REPLACE FUNCTION ensure_positions_partition(target_date DATE)
RETURNS TEXT AS $$
DECLARE
    month_start TIMESTAMPTZ;
    month_end   TIMESTAMPTZ;
    part_name   TEXT;
BEGIN
    month_start := date_trunc('month', target_date::timestamp AT TIME ZONE 'UTC');
    month_end   := month_start + INTERVAL '1 month';
    part_name   := format('positions_%s', to_char(month_start AT TIME ZONE 'UTC', 'YYYY_MM'));

    EXECUTE format(
        'CREATE TABLE IF NOT EXISTS %I PARTITION OF positions FOR VALUES FROM (%L) TO (%L)',
        part_name,
        month_start,
        month_end
    );
    RETURN part_name;
END;
$$ LANGUAGE plpgsql;

CREATE TABLE positions_default PARTITION OF positions DEFAULT;

DO $$
DECLARE
    i INT;
BEGIN
    FOR i IN -1..3 LOOP
        PERFORM ensure_positions_partition((date_trunc('month', NOW() AT TIME ZONE 'UTC')::date + make_interval(months => i))::date);
    END LOOP;
END $$;

-- 7. Hot latest position snapshot (1:1 per device)
CREATE TABLE device_latest_positions (
    device_id        UUID             PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
    organization_id  UUID             NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    position_id      BIGINT           NOT NULL,
    protocol         VARCHAR(32)      NOT NULL,
    fix_time         TIMESTAMPTZ      NOT NULL,
    server_time      TIMESTAMPTZ      NOT NULL,
    valid            BOOLEAN          NOT NULL DEFAULT TRUE,
    latitude         DOUBLE PRECISION NOT NULL CHECK (latitude >= -90 AND latitude <= 90),
    longitude        DOUBLE PRECISION NOT NULL CHECK (longitude >= -180 AND longitude <= 180),
    altitude_m       DOUBLE PRECISION NOT NULL DEFAULT 0,
    speed_kph        DOUBLE PRECISION NOT NULL DEFAULT 0 CHECK (speed_kph >= 0),
    course           DOUBLE PRECISION NOT NULL DEFAULT 0 CHECK (course >= 0 AND course < 360),
    geom             geometry(Point, 4326) GENERATED ALWAYS AS (
                         ST_SetSRID(ST_MakePoint(longitude, latitude), 4326)
                     ) STORED,
    address          TEXT             NULL,
    attributes       JSONB            NOT NULL DEFAULT '{}'::jsonb,
    updated_at       TIMESTAMPTZ      NOT NULL DEFAULT NOW()
) WITH (fillfactor = 70);

CREATE INDEX idx_device_latest_pos_org ON device_latest_positions (organization_id);
CREATE INDEX idx_device_latest_pos_geom ON device_latest_positions USING GIST (geom);

-- 8. Geofences (circle, polygon, linestring corridor)
CREATE TABLE geofences (
    id               UUID             PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id  UUID             NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    calendar_id      UUID             NULL REFERENCES calendars(id) ON DELETE SET NULL,
    name             VARCHAR(120)     NOT NULL,
    description      TEXT             NOT NULL DEFAULT '',
    area_type        VARCHAR(16)      NOT NULL CHECK (area_type IN ('circle', 'polygon', 'linestring')),
    geom             geometry(Geometry, 4326) NOT NULL,
    radius_m         DOUBLE PRECISION NULL,
    attributes       JSONB            NOT NULL DEFAULT '{}'::jsonb,
    created_at       TIMESTAMPTZ      NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ      NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_geofences_org_name UNIQUE (organization_id, name),
    CONSTRAINT chk_geofence_geometry_rules CHECK (
        (area_type = 'circle'
            AND GeometryType(geom) = 'POINT'
            AND radius_m IS NOT NULL AND radius_m >= 1 AND radius_m <= 1000000)
        OR
        (area_type = 'linestring'
            AND GeometryType(geom) = 'LINESTRING'
            AND ST_IsValid(geom)
            AND radius_m IS NOT NULL AND radius_m >= 1 AND radius_m <= 50000)
        OR
        (area_type = 'polygon'
            AND GeometryType(geom) = 'POLYGON'
            AND ST_IsValid(geom)
            AND radius_m IS NULL)
    )
);

CREATE INDEX idx_geofences_org_id ON geofences (organization_id);
CREATE INDEX idx_geofences_geom_gist ON geofences USING GIST (geom);
CREATE INDEX idx_geofences_geog_gist ON geofences USING GIST ((geom::geography));

CREATE TRIGGER trg_geofences_updated_at
    BEFORE UPDATE ON geofences
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE device_geofences (
    organization_id  UUID        NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    device_id        UUID        NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    geofence_id      UUID        NOT NULL REFERENCES geofences(id) ON DELETE CASCADE,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (device_id, geofence_id)
);

CREATE INDEX idx_device_geofences_org_fence ON device_geofences (organization_id, geofence_id);

CREATE TABLE group_geofences (
    organization_id  UUID        NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    group_id         UUID        NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    geofence_id      UUID        NOT NULL REFERENCES geofences(id) ON DELETE CASCADE,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (group_id, geofence_id)
);

CREATE INDEX idx_group_geofences_org_fence ON group_geofences (organization_id, geofence_id);

CREATE TABLE device_geofence_states (
    device_id        UUID        NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    geofence_id      UUID        NOT NULL REFERENCES geofences(id) ON DELETE CASCADE,
    organization_id  UUID        NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    inside           BOOLEAN     NOT NULL,
    changed_at       TIMESTAMPTZ NOT NULL,
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (device_id, geofence_id)
);

CREATE INDEX idx_device_geofence_states_org ON device_geofence_states (organization_id);

-- 9. Maintenances
CREATE TABLE maintenances (
    id               UUID             PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id  UUID             NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name             VARCHAR(120)     NOT NULL,
    type             VARCHAR(32)      NOT NULL CHECK (type IN ('totalDistance', 'odometer', 'hours')),
    start_value      DOUBLE PRECISION NOT NULL DEFAULT 0 CHECK (start_value >= 0),
    period_value     DOUBLE PRECISION NOT NULL CHECK (period_value > 0),
    attributes       JSONB            NOT NULL DEFAULT '{}'::jsonb,
    created_at       TIMESTAMPTZ      NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ      NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_maintenances_org_name UNIQUE (organization_id, name)
);

CREATE INDEX idx_maintenances_org_id ON maintenances (organization_id);

CREATE TRIGGER trg_maintenances_updated_at
    BEFORE UPDATE ON maintenances
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE device_maintenances (
    organization_id  UUID        NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    device_id        UUID        NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    maintenance_id   UUID        NOT NULL REFERENCES maintenances(id) ON DELETE CASCADE,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (device_id, maintenance_id)
);

CREATE INDEX idx_device_maintenances_org_maint ON device_maintenances (organization_id, maintenance_id);

-- 10. Events
CREATE TABLE events (
    id               BIGSERIAL    PRIMARY KEY,
    organization_id  UUID         NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    device_id        UUID         NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    type             VARCHAR(48)  NOT NULL,
    event_time       TIMESTAMPTZ  NOT NULL,
    position_id      BIGINT       NULL,
    position_time    TIMESTAMPTZ  NULL,
    geofence_id      UUID         NULL REFERENCES geofences(id) ON DELETE SET NULL,
    maintenance_id   UUID         NULL REFERENCES maintenances(id) ON DELETE SET NULL,
    attributes       JSONB        NOT NULL DEFAULT '{}'::jsonb,
    acknowledged_at  TIMESTAMPTZ  NULL,
    acknowledged_by  UUID         NULL REFERENCES users(id) ON DELETE SET NULL,
    created_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_events_org_time_id ON events (organization_id, event_time DESC, id DESC);
CREATE INDEX idx_events_device_time_id ON events (device_id, event_time DESC, id DESC);
CREATE INDEX idx_events_unacked ON events (organization_id, event_time DESC) WHERE acknowledged_at IS NULL;

-- 11. Saved Command Templates & Outbound Command Queue
CREATE TABLE saved_commands (
    id               UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id  UUID         NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    description      VARCHAR(120) NOT NULL,
    type             VARCHAR(48)  NOT NULL,
    text_channel     BOOLEAN      NOT NULL DEFAULT FALSE,
    attributes       JSONB        NOT NULL DEFAULT '{}'::jsonb,
    created_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_saved_commands_org_desc UNIQUE (organization_id, description)
);

CREATE INDEX idx_saved_commands_org_id ON saved_commands (organization_id);

CREATE TRIGGER trg_saved_commands_updated_at
    BEFORE UPDATE ON saved_commands
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE commands (
    id               UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id  UUID         NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    device_id        UUID         NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    saved_command_id UUID         NULL REFERENCES saved_commands(id) ON DELETE SET NULL,
    created_by       UUID         NULL REFERENCES users(id) ON DELETE SET NULL,
    type             VARCHAR(48)  NOT NULL,
    text_channel     BOOLEAN      NOT NULL DEFAULT FALSE,
    payload          JSONB        NOT NULL DEFAULT '{}'::jsonb,
    status           VARCHAR(16)  NOT NULL DEFAULT 'pending'
                     CHECK (status IN ('pending', 'queued', 'sent', 'acked', 'failed', 'expired')),
    attempts         INTEGER      NOT NULL DEFAULT 0,
    error_message    TEXT         NOT NULL DEFAULT '',
    sent_at          TIMESTAMPTZ  NULL,
    acked_at         TIMESTAMPTZ  NULL,
    expires_at       TIMESTAMPTZ  NULL,
    created_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_commands_org_device_created ON commands (organization_id, device_id, created_at DESC);
CREATE INDEX idx_commands_queued_dispatch ON commands (device_id, created_at ASC)
    WHERE status IN ('pending', 'queued');

CREATE TRIGGER trg_commands_updated_at
    BEFORE UPDATE ON commands
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 12. Unknown / Unregistered Device Sightings
CREATE TABLE unknown_devices (
    unique_id        VARCHAR(64)  PRIMARY KEY,
    protocol         VARCHAR(32)  NOT NULL,
    last_ip          INET         NULL,
    packet_count     BIGINT       NOT NULL DEFAULT 1,
    sample_payload   JSONB        NOT NULL DEFAULT '{}'::jsonb,
    first_seen_at    TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    last_seen_at     TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_unknown_devices_last_seen ON unknown_devices (last_seen_at DESC);
`)
	return err
}
