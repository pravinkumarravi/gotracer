# 03 — Fleet Database Schema, Domain Models, Geo Core & CRUD

## 1. Objective & Scope

Build the complete core fleet tracking data model in **PostgreSQL 16 + PostGIS 3.4**, pure Go geo/validation utilities, repository & service layers with strict tenant/group visibility scoping, test factories, idempotent dev fleet seed data, `/api/v1` REST CRUD endpoints, and clean Inertia React + shadcn/ui management pages.

### In Scope (Microstep 03)
- Migration `000003_fleet_domain_schema.{up,down}.sql`:
  - `devices` + `device_latest_positions` (MVCC-friendly hot telemetry snapshot table)
  - `device_assignments` (direct user↔device permission overrides)
  - `positions` (**monthly range-partitioned** by `fix_time` with PostGIS generated `Point`, partition helper function, and `positions_default` safety partition)
  - `geofences` (`circle`, `polygon`, `linestring` corridor with PostGIS constraints) + `device_geofences` + `group_geofences` + `device_geofence_states`
  - `drivers` + `device_drivers`
  - `events` (cursor-paginated event log + acknowledgement fields)
  - `calendars` (iCalendar schedule definitions for Step 07 rules)
  - `maintenances` + `device_maintenances`
  - `saved_commands` + `commands` (schema + lifecycle states ready for Step 09 dispatch)
  - `unknown_devices` (rate-limited discovery log ready for Step 04 ingestion)
- Pure Go `internal/geo/` package (coordinate checks, course normalization, Haversine, unit conversions, strict GeoJSON geofence validator, `unique_id` validator)
- Extended RBAC permissions & **group + direct-assignment visibility SQL scoping** in `app/policies/`
- Parameterized Go repositories (`app/repositories/`) with **keyset/cursor pagination** for `positions`/`events` and **monotonic upsert** for `device_latest_positions`
- Deterministic test factories (`database/factories/`) and idempotent dev seeder (`database/seeders/fleet_seeder.go`)
- REST `/api/v1` endpoints + Inertia CRUD pages (`Devices`, `Geofences`, `Drivers`, `Maintenances`, `Events`)
- Complete unit, PostGIS integration, HTTP feature, Vitest, and Playwright E2E test suites

### Explicitly Out of Scope (Deferred)
- TCP/UDP/HTTP GPS tracker socket listeners (**Step 04**)
- Protocol decoders: OsmAnd, GT06, Teltonika, H02 (**Step 05**)
- Async position pipeline, reverse geocoding workers, geofence enter/exit evaluation (**Step 06**)
- Alert rule definitions (`notification_rules`), Email/Webhook dispatching (**Step 07**)
- MapLibre GL live map & interactive polygon/circle drawing tool (**Step 08** — Step 03 uses validated GeoJSON/coordinate forms)
- Trip/stop analytics, CSV/XLSX exports, live outbound TCP command execution (**Step 09**)

### Prerequisites
- Step 02 Exit Criteria 100% passing (`organizations`, `users`, `groups`, `group_memberships`, `api_tokens`, `audit_logs`, and `set_updated_at()` exist)
- `postgis/postgis:16-3.4` verified healthy in both dev and `postgres_test`
- `docs/FRAMEWORK_NOTES.md` populated with verified `laravel/go` DB, migration, router, and test helper APIs

---

## 2. Traccar-to-Laravel-Go Entity Mapping

| Traccar Table (Java) | Traccar Go Table | Key Architectural Upgrade |
| :--- | :--- | :--- |
| `tc_devices` | `devices` + `device_latest_positions` | Splits mutable GPS telemetry updates out of `devices` to eliminate MVCC row bloat & lock contention on metadata edits |
| `tc_user_device` | `device_assignments` | Allows direct per-device access overrides alongside hierarchical `group_memberships` |
| `tc_positions` | `positions` *(partitioned)* | Monthly range partitioning on `fix_time` + stored PostGIS `geometry(Point, 4326)` + `km/h` & `meters` canonical units |
| `tc_geofences` | `geofences` | Native PostGIS `Polygon` / `Point + radius_m` (circle) / `LineString + radius_m` (corridor) with GIST spatial indexing |
| `tc_device_geofence` / `tc_group_geofence` | `device_geofences` / `group_geofences` | Attach fences to individual vehicles or entire fleet groups |
| *(in-memory list)* | `device_geofence_states` | Persisted inside/outside state enables crash-safe geofence enter/exit events in Step 06 |
| `tc_drivers` / `tc_device_driver` | `drivers` / `device_drivers` | Org-scoped driver RFID/iButton IDs linked to vehicles |
| `tc_events` | `events` | Typed event log with acknowledgement audit fields and cursor pagination |
| `tc_calendars` | `calendars` | iCalendar (`RFC 5545`) text storage for future geofence/alert schedules |
| `tc_maintenances` / `tc_device_maintenance` | `maintenances` / `device_maintenances` | Threshold-based maintenance tracking (`totalDistance`, `odometer`, `hours`) |
| `tc_commands` / `tc_commands_queue` | `saved_commands` / `commands` | Separates reusable templates from individual command dispatch state machines |
| *(log line / memory)* | `unknown_devices` | Persistent, capped log of unrecognized tracker IMEIs for fast onboarding |

---

## 3. Entity-Relationship Overview

```mermaid
erDiagram
    organizations ||--o{ groups : owns
    organizations ||--o{ devices : owns
    organizations ||--o{ geofences : owns
    organizations ||--o{ drivers : owns
    organizations ||--o{ calendars : owns
    organizations ||--o{ maintenances : owns
    organizations ||--o{ saved_commands : owns

    groups ||--o{ devices : organizes
    devices ||--o| device_latest_positions : "hot snapshot"
    devices ||--o{ positions : "partitioned history"
    devices ||--o{ events : emits
    devices ||--o{ commands : receives
    devices }o--o{ users : "device_assignments"
    devices }o--o{ geofences : "device_geofences"
    groups }o--o{ geofences : "group_geofences"
    devices }o--o{ drivers : "device_drivers"
    devices }o--o{ maintenances : "device_maintenances"
    devices }o--o{ geofences : "device_geofence_states"
    drivers |o--o{ devices : "current_driver_id"
```

### Critical Design Decisions (Read Before Migrating)
1. **Global uniqueness of `devices.unique_id` (IMEI / client ID):** Raw GPS TCP/UDP packets (Teltonika, GT06, H02, OsmAnd) carry **only** the tracker's `unique_id`, never an `organization_id`. Therefore `unique_id` MUST be globally unique across the entire platform (`uq_devices_unique_id`), normalized via `strings.TrimSpace`. Never reveal which organization owns a colliding `unique_id` — return generic `409 unique_id_taken`.
2. **Why `device_latest_positions` is separate from `devices`:** At 1,000+ msg/sec, updating `devices` directly rewrites the wide metadata row on every GPS ping, bloating indexes and conflicting with user edits. Isolating hot coordinates into a slim 1:1 `device_latest_positions` table with `fillfactor = 70` lets PostgreSQL perform cheap Heap-Only Tuple (HOT) updates and keeps live-map bootstrap fast (`O(fleet size)`).
3. **Why `device_latest_positions.position_id` has NO foreign key to `positions`:** `positions` is monthly-partitioned by `fix_time`, and old partitions are dropped during retention cleanup (Step 10). Omitting a cross-partition FK prevents retention drops from failing or locking live telemetry ingestion. Store `(position_id, fix_time)` together as a logical reference.
4. **Canonical units & SRID invariants:**
   - Lat/Lon: WGS84 (`EPSG:4326`). **PostGIS order is always `ST_MakePoint(longitude, latitude)`!**
   - Speed: `speed_kph >= 0` (km/h). Distance/Altitude/Radius: meters (`_m`).
   - Course/Heading: `[0, 360)` degrees clockwise from true North (normalize `360.0 -> 0.0` before insert).
   - Timestamps: `TIMESTAMPTZ` in UTC.
5. **Partition key safety:** `positions` routes by `fix_time` into `positions_YYYY_MM`. A `positions_default` partition catches backdated or clock-skewed packets so inserts never fail with `no partition of relation found`.

---

## 4. Step 3.1 — Database Migration (`database/migrations/`)

Adapt filenames/wrapper format to match your migration tool recorded in `docs/FRAMEWORK_NOTES.md`.

### `000003_fleet_domain_schema.up.sql`

```sql
-- 1. Drivers (created before devices so devices.current_driver_id can reference it)
CREATE TABLE drivers (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id  UUID         NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name             VARCHAR(120) NOT NULL,
    unique_id        VARCHAR(64)  NOT NULL, -- RFID, iButton, or employee badge ID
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
    unique_id          VARCHAR(64)  NOT NULL, -- IMEI / hardware ID (globally unique for TCP routing)
    status             VARCHAR(16)  NOT NULL DEFAULT 'unknown'
                       CHECK (status IN ('online', 'offline', 'unknown')),
    last_update        TIMESTAMPTZ  NULL,     -- last time ANY valid packet/heartbeat arrived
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

-- 4. Direct User <-> Device permission overrides (supplements group_memberships)
CREATE TABLE device_assignments (
    organization_id  UUID        NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id          UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    device_id        UUID        NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, device_id)
);

CREATE INDEX idx_device_assignments_org_device ON device_assignments (organization_id, device_id);

-- 5. Device <-> Driver allowed/assigned links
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

-- Idempotent helper to create monthly partition positions_YYYY_MM (UTC boundaries)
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

-- Default catch-all partition so clock-skewed/historical GPS fixes never fail insert
CREATE TABLE positions_default PARTITION OF positions DEFAULT;

-- Pre-create partitions: previous month, current month, and next 3 months
DO $$
DECLARE
    i INT;
BEGIN
    FOR i IN -1..3 LOOP
        PERFORM ensure_positions_partition((date_trunc('month', NOW() AT TIME ZONE 'UTC')::date + make_interval(months => i))::date);
    END LOOP;
END $$;

-- 7. Hot latest position snapshot (1:1 per device — prevents MVCC bloat on devices table)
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
    radius_m         DOUBLE PRECISION NULL, -- required for circle & linestring buffer width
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

-- Geofence assignment tables (per device or per group)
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

-- Crash-safe geofence occupancy state (populated by Step 06 pipeline)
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

-- 10. Events (immutable domain log with optional acknowledgement)
CREATE TABLE events (
    id               BIGSERIAL    PRIMARY KEY,
    organization_id  UUID         NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    device_id        UUID         NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    type             VARCHAR(48)  NOT NULL,
    event_time       TIMESTAMPTZ  NOT NULL,
    position_id      BIGINT       NULL, -- logical ref into partitioned positions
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

-- 11. Saved Command Templates & Outbound Command Queue (dispatched in Step 09)
CREATE TABLE saved_commands (
    id               UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id  UUID         NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    description      VARCHAR(120) NOT NULL,
    type             VARCHAR(48)  NOT NULL, -- e.g. engineStop, engineResume, positionSingle, custom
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

-- 12. Unknown / Unregistered Device Sightings (populated by Step 04 listeners)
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
```

### `000003_fleet_domain_schema.down.sql`

```sql
DROP TABLE IF EXISTS unknown_devices;
DROP TABLE IF EXISTS commands;
DROP TABLE IF EXISTS saved_commands;
DROP TABLE IF EXISTS events;
DROP TABLE IF EXISTS device_maintenances;
DROP TABLE IF EXISTS maintenances;
DROP TABLE IF EXISTS device_geofence_states;
DROP TABLE IF EXISTS group_geofences;
DROP TABLE IF EXISTS device_geofences;
DROP TABLE IF EXISTS geofences;
DROP TABLE IF EXISTS device_latest_positions;
DROP TABLE IF EXISTS positions CASCADE; -- drops positions_default and all positions_YYYY_MM partitions
DROP FUNCTION IF EXISTS ensure_positions_partition(DATE);
DROP TABLE IF EXISTS device_drivers;
DROP TABLE IF EXISTS device_assignments;
DROP TABLE IF EXISTS devices;
DROP TABLE IF EXISTS calendars;
DROP TABLE IF EXISTS drivers;
```

> **Note on `unknown_devices` access:** Never expose `unknown_devices` to `manager`/`operator`/`viewer`, and in multi-tenant production gate it strictly to platform operators (or disable via `INGEST_LOG_UNKNOWN=false` in Step 04).

---

## 5. Step 3.2 — Pure Go Geo & Validation Core (`internal/geo/`)

Zero HTTP/Inertia/DB imports allowed inside `internal/geo/`.

### `internal/geo/geo.go`
Required pure functions:
- `ValidateLatLon(lat, lon float64) error`: rejects `math.IsNaN`, `math.IsInf`, `lat < -90 || lat > 90`, `lon < -180 || lon > 180`.
- `NormalizeCourse(course float64) float64`: returns `0` for `NaN`/`Inf`; otherwise wraps `math.Mod(course, 360)` and adds `360` if `< 0` (so `-10 -> 350`, `360 -> 0`).
- `HaversineMeters(lat1, lon1, lat2, lon2 float64) float64`: Earth radius `6371008.8` meters.
- `ConvertSpeedFromKPH(kph float64, unit string) float64`:
  - `"mph"` -> `kph * 0.6213711922`
  - `"kn"` -> `kph * 0.5399568035`
  - default `"kph"` -> `kph`
- `ConvertDistanceFromMeters(meters float64, unit string) float64`:
  - `"mi"` -> `meters / 1609.344`
  - `"nmi"` -> `meters / 1852.0`
  - default `"km"` -> `meters / 1000.0`
- `ValidateUniqueID(raw string) (string, error)`: trims whitespace, validates `^[A-Za-z0-9._:-]{3,64}$`.

### `internal/geo/geofence.go` — Strict GeoJSON Validator

```go
package geo

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
)

const (
	MaxPolygonVertices   = 1000
	MaxLineVertices      = 1000
	MaxCircleRadiusM     = 1_000_000.0
	MaxLineBufferRadiusM = 50_000.0
)

type AreaType string

const (
	AreaCircle     AreaType = "circle"
	AreaPolygon    AreaType = "polygon"
	AreaLineString AreaType = "linestring"
)

type ValidatedGeofence struct {
	AreaType     AreaType
	CanonicalJSON string   // Safe normalized GeoJSON ready for ST_SetSRID(ST_GeomFromGeoJSON($1), 4326)
	RadiusM      *float64 // nil for polygon
}

type rawGeometry struct {
	Type        string          `json:"type"`
	Coordinates json.RawMessage `json:"coordinates"`
}

func ParseAndValidateGeofence(areaType string, geoJSON []byte, radiusM *float64) (ValidatedGeofence, error) {
	if len(geoJSON) == 0 || len(geoJSON) > 256*1024 {
		return ValidatedGeofence{}, errors.New("geojson payload missing or exceeds 256KB")
	}

	var raw rawGeometry
	if err := json.Unmarshal(geoJSON, &raw); err != nil {
		return ValidatedGeofence{}, fmt.Errorf("invalid geojson syntax: %w", err)
	}

	switch AreaType(areaType) {
	case AreaCircle:
		if raw.Type != "Point" {
			return ValidatedGeofence{}, errors.New("circle geofence requires GeoJSON type Point")
		}
		if radiusM == nil || math.IsNaN(*radiusM) || math.IsInf(*radiusM, 0) || *radiusM < 1 || *radiusM > MaxCircleRadiusM {
			return ValidatedGeofence{}, fmt.Errorf("circle radius_m must be between 1 and %.0f", MaxCircleRadiusM)
		}
		var pt [2]float64
		if err := json.Unmarshal(raw.Coordinates, &pt); err != nil {
			return ValidatedGeofence{}, errors.New("invalid Point coordinates [lon, lat]")
		}
		if err := ValidateLatLon(pt[1], pt[0]); err != nil {
			return ValidatedGeofence{}, err
		}
		canon, _ := json.Marshal(map[string]any{"type": "Point", "coordinates": pt})
		r := *radiusM
		return ValidatedGeofence{AreaType: AreaCircle, CanonicalJSON: string(canon), RadiusM: &r}, nil

	case AreaPolygon:
		if raw.Type != "Polygon" {
			return ValidatedGeofence{}, errors.New("polygon geofence requires GeoJSON type Polygon")
		}
		if radiusM != nil {
			return ValidatedGeofence{}, errors.New("polygon geofence must not specify radius_m")
		}
		var rings [][][2]float64
		if err := json.Unmarshal(raw.Coordinates, &rings); err != nil || len(rings) == 0 {
			return ValidatedGeofence{}, errors.New("invalid Polygon coordinates [[[lon, lat], ...]]")
		}
		total := 0
		for ri, ring := range rings {
			if len(ring) < 4 {
				return ValidatedGeofence{}, fmt.Errorf("polygon ring %d must contain at least 4 coordinates", ri)
			}
			total += len(ring)
			if total > MaxPolygonVertices {
				return ValidatedGeofence{}, fmt.Errorf("polygon exceeds max %d vertices", MaxPolygonVertices)
			}
			for _, pt := range ring {
				if err := ValidateLatLon(pt[1], pt[0]); err != nil {
					return ValidatedGeofence{}, fmt.Errorf("ring %d: %w", ri, err)
				}
			}
			first, last := ring[0], ring[len(ring)-1]
			if first[0] != last[0] || first[1] != last[1] {
				return ValidatedGeofence{}, fmt.Errorf("polygon ring %d must be closed (first coordinate equals last)", ri)
			}
		}
		canon, _ := json.Marshal(map[string]any{"type": "Polygon", "coordinates": rings})
		return ValidatedGeofence{AreaType: AreaPolygon, CanonicalJSON: string(canon)}, nil

	case AreaLineString:
		if raw.Type != "LineString" {
			return ValidatedGeofence{}, errors.New("linestring geofence requires GeoJSON type LineString")
		}
		if radiusM == nil || math.IsNaN(*radiusM) || math.IsInf(*radiusM, 0) || *radiusM < 1 || *radiusM > MaxLineBufferRadiusM {
			return ValidatedGeofence{}, fmt.Errorf("linestring buffer radius_m must be between 1 and %.0f", MaxLineBufferRadiusM)
		}
		var pts [][2]float64
		if err := json.Unmarshal(raw.Coordinates, &pts); err != nil || len(pts) < 2 {
			return ValidatedGeofence{}, errors.New("linestring requires at least 2 coordinates")
		}
		if len(pts) > MaxLineVertices {
			return ValidatedGeofence{}, fmt.Errorf("linestring exceeds max %d vertices", MaxLineVertices)
		}
		for _, pt := range pts {
			if err := ValidateLatLon(pt[1], pt[0]); err != nil {
				return ValidatedGeofence{}, err
			}
		}
		canon, _ := json.Marshal(map[string]any{"type": "LineString", "coordinates": pts})
		r := *radiusM
		return ValidatedGeofence{AreaType: AreaLineString, CanonicalJSON: string(canon), RadiusM: &r}, nil

	default:
		return ValidatedGeofence{}, fmt.Errorf("unsupported geofence area_type %q", areaType)
	}
}
```

> **Defense in Depth:** GeoJSON syntax/bounds checks run in Go first; PostGIS `ST_IsValid(geom)` catches self-intersecting ("bowtie") polygons and zero-area rings during SQL insert/update. Translate Postgres `SQLSTATE 23514` (`check_violation`) on `chk_geofence_geometry_rules` into `422 invalid_geofence` — never expose raw SQL constraint errors!

---

## 6. Step 3.3 — Domain Models & Constants (`app/models/`)

Create clean structs (all timestamps UTC, `Attributes map[string]any` defaulting to non-nil empty map on JSON serialization):
- `device.go`: `Device`, `DeviceStatus` (`online`, `offline`, `unknown`), `DeviceCategory`, `DeviceWithLatestPosition`
- `position.go`: `Position`, `LatestPosition`, standardized attribute key constants (`AttrIgnition = "ignition"`, `AttrMotion = "motion"`, `AttrOdometer = "odometer"`, `AttrTotalDistance = "totalDistance"`, `AttrDistance = "distance"`, `AttrSat = "sat"`, `AttrHDOP = "hdop"`, `AttrRSSI = "rssi"`, `AttrBatteryLevel = "batteryLevel"`, `AttrPower = "power"`, `AttrAlarm = "alarm"`)
- `geofence.go`: `Geofence` (exposes `Geometry json.RawMessage` from `ST_AsGeoJSON(geom)::json` + `RadiusM *float64`)
- `driver.go`: `Driver`
- `event.go`: `Event`, standardized Traccar-parity event type constants (`EventDeviceOnline`, `EventDeviceOffline`, `EventDeviceUnknown`, `EventDeviceMoving`, `EventDeviceStopped`, `EventDeviceOverspeed`, `EventGeofenceEnter`, `EventGeofenceExit`, `EventAlarm`, `EventIgnitionOn`, `EventIgnitionOff`, `EventMaintenance`, `EventDriverChanged`, `EventCommandResult`)
- `fleet_extras.go`: `Calendar`, `Maintenance`, `SavedCommand`, `Command`, `CommandStatus` (`pending`, `queued`, `sent`, `acked`, `failed`, `expired`), `UnknownDevice`

---

## 7. Step 3.4 — Test Factories (`database/factories/`)

Create reusable factories in `database/factories/fleet_factory.go` (or `tests/testutil/`) that insert realistic records into a test DB pool with functional options so Steps 03–10 tests stay concise and deterministic:
- `CreateOrg(ctx, db, opts...)`
- `CreateUser(ctx, db, orgID, role, opts...)`
- `CreateGroup(ctx, db, orgID, name, parentID...)`
- `CreateDevice(ctx, db, orgID, opts...)` (auto-generates unique 15-digit IMEI-like `unique_id`)
- `CreatePosition(ctx, db, device, fixTime, lat, lon, opts...)`
- `CreateGeofencePolygon(ctx, db, orgID, name, ring...)`
- `CreateGeofenceCircle(ctx, db, orgID, name, lat, lon, radiusM)`
- `CreateDriver(ctx, db, orgID, name, uniqueID)`

---

## 8. Step 3.5 — Extended Fleet RBAC Policy & Visibility Scoping (`app/policies/`)

Extend `app/policies/rbac.go` (matching Doc 02 scopes cleanly):

| Permission Constant | `owner` | `admin` | `manager` | `operator` | `viewer` |
| :--- | :---: | :---: | :---: | :---: | :---: |
| `devices:read` | All in org | All in org | Assigned groups + direct | Assigned groups + direct | Assigned groups + direct |
| `devices:write` | Yes | Yes | Assigned groups | No | No |
| `positions:read` | All visible | All visible | All visible | All visible | All visible |
| `geofences:read` | All in org | All in org | All in org* | All in org* | All in org* |
| `geofences:write` | Yes | Yes | Yes (non-admin delete restricted*) | No | No |
| `drivers:read` | All in org | All in org | All in org | All in org | All in org |
| `drivers:write` | Yes | Yes | Yes | No | No |
| `events:read` | All visible devices | All visible devices | Visible devices | Visible devices | Visible devices |
| `events:acknowledge` | Yes | Yes | Visible devices | Visible devices | No |
| `maintenances:read` | All in org | All in org | All in org | All in org | All in org |
| `maintenances:write` | Yes | Yes | Yes | No | No |
| `calendars:read` / `write` | All / Yes | All / Yes | Read / No | Read / No | Read / No |
| `commands:read` / `manage` | All / Yes | All / Yes | Read / Write | Read / No | Read / No |

*\*Note: If you later want stricter per-group geofence visibility, filter via `group_geofences`; default org-level read keeps shared depot/hub geofences usable across managers/operators.*

### Authoritative Device Visibility SQL Pattern
Every list or single-device query for non-`owner`/non-`admin` principals MUST apply this predicate:

```sql
WHERE d.organization_id = $1
  AND (
    d.group_id = ANY($2::uuid[]) -- Principal.GroupIDs (assigned + recursive descendants)
    OR EXISTS (
      SELECT 1 FROM device_assignments da
      WHERE da.organization_id = $1
        AND da.device_id = d.id
        AND da.user_id = $3
    )
  )
```

For single-item fetches (`GET/PATCH/DELETE /api/v1/devices/:id`):
1. Look up `organization_id` of `:id` first (or fetch minimal row).
2. If not found OR `row.OrganizationID != principal.OrgID` -> **`404 not_found`**.
3. If same org, check role permission + device visibility -> **`403 forbidden`** if denied.

---

## 9. Step 3.6 — Repositories & Services (`app/repositories/`, `app/services/`)

### Key SQL Patterns Required

#### A. Monotonic Upsert for `device_latest_positions` (Never Move Backward on Delayed Packets!)
```sql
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
WHERE EXCLUDED.fix_time >= device_latest_positions.fix_time;
```

#### B. Keyset / Cursor Pagination for `positions` & `events` (No `OFFSET`!)
Encode cursor as URL-safe base64 JSON `{"t":"2026-12-28T10:15:00.123456Z","id":48291}`:

```sql
SELECT id, device_id, protocol, server_time, device_time, fix_time, valid,
       latitude, longitude, altitude_m, speed_kph, course, accuracy_m,
       address, network, attributes
FROM positions
WHERE organization_id = $1
  AND device_id = $2
  AND fix_time >= $3
  AND fix_time <= $4
  AND ($5::timestamptz IS NULL OR (fix_time, id) < ($5::timestamptz, $6::bigint))
ORDER BY fix_time DESC, id DESC
LIMIT $7; -- fetch limit+1 rows to determine has_more cleanly
```

Enforce `to - from <= 31 days` (and `from <= to`) in the service layer; return `422 range_too_large` otherwise. Limit page size to `1..500` (default `100`).

#### C. Spatial Geofence Insert & Test Query Helpers (Used in Step 06 & Integration Tests)
```sql
-- Insert / Update Geofence using ST_SetSRID(ST_GeomFromGeoJSON($1), 4326)
INSERT INTO geofences (organization_id, calendar_id, name, description, area_type, geom, radius_m, attributes)
VALUES ($1, $2, $3, $4, $5, ST_SetSRID(ST_GeomFromGeoJSON($6), 4326), $7, $8)
RETURNING id, name, area_type, ST_AsGeoJSON(geom)::text, radius_m, created_at, updated_at;

-- Containment check across all 3 geofence types for a given (lon, lat):
SELECT id, name, area_type
FROM geofences
WHERE organization_id = $1
  AND (
    (area_type = 'polygon' AND ST_Covers(geom, ST_SetSRID(ST_MakePoint($2, $3), 4326)))
    OR (area_type IN ('circle', 'linestring')
        AND ST_DWithin(geom::geography, ST_SetSRID(ST_MakePoint($2, $3), 4326)::geography, radius_m))
  );
```

#### D. Transactional Tenant Verification on Link Tables
Before replacing `device_assignments`, `device_geofences`, `group_geofences`, `device_drivers`, or `device_maintenances`, verify **inside a DB transaction** that every referenced `user_id`, `group_id`, `geofence_id`, `driver_id`, `calendar_id`, and `maintenance_id` exists in the **same `organization_id`**. Reject any mismatched ID with `404` or `422`.

#### E. Audit Logging
Append `audit_logs` records (using Step 02's `AuditRepo`) for:
- `device.created`, `device.updated`, `device.deleted`, `device.assignments_updated`
- `geofence.created`, `geofence.updated`, `geofence.deleted`
- `driver.created`, `driver.updated`, `driver.deleted`
- `maintenance.created`, `maintenance.updated`, `maintenance.deleted`
- `event.acknowledged`

---

## 10. Step 3.7 — Idempotent Dev Fleet Seeder (`database/seeders/fleet_seeder.go`)

Runnable via `make seed-fleet` (refuses `APP_ENV=production` unless `--allow-prod`):
- Looks up the seeded org/group from Step 02 (`SEED_ORG_SLUG`).
- Idempotently seeds (`ON CONFLICT DO NOTHING`):
  - **5 Devices** with realistic IMEIs (`860000000000001`–`005`), varied categories (`car`, `truck`, `van`, `motorcycle`, `bus`), models, and Chennai/corridor coordinates.
  - **2 Drivers** (`RFID-1001`, `RFID-1002`), linked to the first two devices.
  - **1 Polygon Geofence** ("Central Depot", closed ring around Chennai sample zone) + **1 Circle Geofence** ("Harbor Gate", `radius_m = 500`) + **1 LineString Corridor** ("Highway Route NH48", `radius_m = 250`).
  - **1 Maintenance Plan** ("Oil Change — 10,000 km", `totalDistance`, `period_value = 10000000` meters).
  - **25 Historical Positions per device** (spaced 2 minutes apart) + upserted `device_latest_positions` row.
  - **10 Sample Events** (mixed `deviceOnline`, `geofenceEnter`, `ignitionOn`, `deviceOverspeed`).
  - **1 Saved Command** ("Request Single Position", `positionSingle`).

---

## 11. Step 3.8 — REST `/api/v1` & Inertia Web Route Specification

### REST API Endpoints (`/api/v1/...`)

| Method | Path | Permission / Scope | Notes |
| :--- | :--- | :--- | :--- |
| `GET` | `/api/v1/devices` | `devices:read` | Paginated; filter `q`, `group_id`, `status`, `category`, `disabled` |
| `POST` | `/api/v1/devices` | `devices:write` | Validates `unique_id`; `409 unique_id_taken` on duplicate |
| `GET` | `/api/v1/devices/:id` | `devices:read` | Includes `latest_position`; `404` cross-org, `403` unassigned |
| `PATCH` | `/api/v1/devices/:id` | `devices:write` | Updates metadata, group, category, expiration, disabled |
| `DELETE` | `/api/v1/devices/:id` | `devices:write` | Cascades positions/events/latest snapshot (`204`) |
| `PUT` | `/api/v1/devices/:id/assignments` | `users:update` | Replace user direct overrides (`{ user_ids: [] }`) |
| `PUT` | `/api/v1/devices/:id/geofences` | `geofences:write` | Replace linked geofences (`{ geofence_ids: [] }`) |
| `PUT` | `/api/v1/devices/:id/drivers` | `drivers:write` | Replace linked drivers (`{ driver_ids: [] }`) |
| `PUT` | `/api/v1/devices/:id/maintenances` | `maintenances:write` | Replace linked maintenance plans (`{ maintenance_ids: [] }`) |
| `GET` | `/api/v1/devices/:id/positions` | `positions:read` | Cursor-paginated; requires `from`, `to` (max 31 days), optional `valid`, `cursor`, `limit` |
| `GET` | `/api/v1/geofences` | `geofences:read` | Returns GeoJSON `geometry`, `area_type`, `radius_m` |
| `POST` | `/api/v1/geofences` | `geofences:write` | Validates GeoJSON + PostGIS `ST_IsValid` |
| `GET` | `/api/v1/geofences/:id` | `geofences:read` | `404` cross-org |
| `PATCH` | `/api/v1/geofences/:id` | `geofences:write` | Re-validates geometry & radius rules |
| `DELETE` | `/api/v1/geofences/:id` | `geofences:write` | `204` |
| `GET`/`POST`/`PATCH`/`DELETE` | `/api/v1/drivers[/:id]` | `drivers:read`/`write` | `409 unique_id_taken` within org |
| `GET`/`POST`/`PATCH`/`DELETE` | `/api/v1/maintenances[/:id]` | `maintenances:read`/`write` | Units documented clearly in meters/hours |
| `GET`/`POST`/`PATCH`/`DELETE` | `/api/v1/calendars[/:id]` | `calendars:read`/`write` | Stores validated non-empty iCal payload |
| `GET`/`POST`/`PATCH`/`DELETE` | `/api/v1/saved-commands[/:id]` | `commands:read`/`manage` | Reusable command templates |
| `GET` | `/api/v1/events` | `events:read` | Cursor-paginated; filter `device_id`, `type`, `from`, `to`, `unacked_only` |
| `POST` | `/api/v1/events/:id/acknowledge` | `events:acknowledge` | Idempotent; sets `acknowledged_at` + `acknowledged_by` |

### Inertia Web Routes (`routes/web.go`)
- `GET /devices` (`devices:read`) -> `Devices/Index`
- `GET /geofences` (`geofences:read`) -> `Geofences/Index`
- `GET /drivers` (`drivers:read`) -> `Drivers/Index`
- `GET /maintenances` (`maintenances:read`) -> `Maintenances/Index`
- `GET /events` (`events:read`) -> `Events/Index`

*(Mutations can submit either to matching Inertia web routes or directly to `/api/v1/...` using the authenticated session cookie + CSRF header — follow the exact convention recorded in `docs/FRAMEWORK_NOTES.md`.)*

### Standard Step 03 Error Codes

| HTTP | `error.code` | When Returned |
| :--- | :--- | :--- |
| `409` | `unique_id_taken` | Device `unique_id` already exists (global) or driver `unique_id` exists in org |
| `409` | `name_taken` | Duplicate geofence / maintenance / calendar / command description in org |
| `422` | `invalid_geofence` | Bad GeoJSON, unclosed ring, wrong radius, or PostGIS `ST_IsValid` failure |
| `422` | `invalid_unique_id` | Invalid tracker/driver ID characters or length |
| `422` | `range_too_large` | Position/event history query exceeds 31-day cap |
| `422` | `invalid_time_range` | `from > to` or malformed ISO-8601 UTC timestamp |

---

## 12. Step 3.9 — Frontend DTOs, Formatters & Inertia CRUD Pages

### Shared Types (`resources/js/types/fleet.ts`)
Define strict interfaces matching Go JSON tags:
`DeviceDTO`, `LatestPositionDTO`, `PositionDTO`, `GeofenceDTO`, `GeoJSONGeometry`, `DriverDTO`, `MaintenanceDTO`, `CalendarDTO`, `EventDTO`, `SavedCommandDTO`, `CursorPage<T>`.

### Unit Formatters (`resources/js/lib/units.ts`)
Reads user's resolved `speed_unit` (`kph`/`mph`/`kn`) and `distance_unit` (`km`/`mi`/`nmi`) from `auth.user`:
- `formatSpeed(kph: number, unit: 'kph' | 'mph' | 'kn'): string`
- `formatDistance(meters: number, unit: 'km' | 'mi' | 'nmi'): string`
- `formatCoord(value: number, axis: 'lat' | 'lon'): string`
- `formatUTCDateTime(iso: string, timezone: string): string`

### Inertia Pages (`resources/js/pages/...`)
1. **`Devices/Index.tsx`**: search input (debounced), group & status filter pills, table showing icon/category, name, `unique_id`, group, status badge (`online` green / `offline` slate / `unknown` amber), last update, latest speed (converted to user unit), create/edit modal (Zod validated), link-geofences & link-drivers drawer/tabs, delete confirmation AlertDialog.
2. **`Geofences/Index.tsx`**: table with type badge (`circle`/`polygon`/`linestring`), radius (formatted distance unit or `—` for polygon), vertex summary, create/edit modal with `area_type` selector + GeoJSON textarea (with Copy Example template buttons per type!) + `radius_m` input (shown only for `circle`/`linestring`), inline 422 errors, subtle notice `"Interactive map drawing arrives in Step 08"`.
3. **`Drivers/Index.tsx`**: CRUD table + RFID/badge ID + phone + license number.
4. **`Maintenances/Index.tsx`**: CRUD table + type (`totalDistance`/`odometer`/`hours`) + start/period fields with unit labels.
5. **`Events/Index.tsx`**: filter by device, event type, unacknowledged toggle, cursor `"Load more"` button, `"Acknowledge"` action button showing ack timestamp/actor.
6. Update **`components/layout/AppShell.tsx`**: enable `Devices`, `Geofences`, `Drivers`, `Maintenances`, `Events` nav items gated cleanly by `can(user, '...')`.

---

## 13. Step 3.10 — Ordered Atomic Sub-Tasks for Antigravity IDE

Execute in 3 focused passes (see `ANTIGRAVITY_WORKFLOW.md`, **Prompt C2**):

- **Pass 1 (Database, Pure Geo Core & Factories)**
  - `3.1` Write `000003_fleet_domain_schema.{up,down}.sql`
  - `3.2` Implement `internal/geo/geo.go` + `internal/geo/geofence.go`
  - `3.3` Create domain structs in `app/models/` + factories in `database/factories/fleet_factory.go`
  - `3.4` Write & run `internal/geo/geo_test.go` and `tests/integration/fleet_db_test.go`
- **Pass 2 (RBAC, Repositories, Services, Seeder, API & Feature Tests)**
  - `3.5` Extend `app/policies/` with fleet permissions + device visibility helper
  - `3.6` Implement repositories (`app/repositories/`) + services (`app/services/`)
  - `3.7` Implement `database/seeders/fleet_seeder.go` + add `make seed-fleet`
  - `3.8` Register REST `/api/v1` + Inertia routes/controllers + write & run `tests/feature/fleet_crud_test.go`
- **Pass 3 (Frontend CRUD UI, Vitest & Playwright E2E)**
  - `3.9` Add `types/fleet.ts`, `lib/units.ts`, Zod schemas
  - `3.10` Build `Devices`, `Geofences`, `Drivers`, `Maintenances`, `Events` Inertia pages + update `AppShell`
  - `3.11` Write Vitest tests (`resources/js/lib/__tests__/units.test.ts` + Zod validation tests)
  - `3.12` Write & run Playwright `tests/e2e/fleet_crud.spec.ts`

---

## 14. Step 3.11 — Automated Testing Suite Blueprint

### 14.1 Unit Tests (`internal/geo/geo_test.go`, `app/policies/fleet_rbac_test.go`)
- `ValidateLatLon`: accepts `(-90,-180)`, `(0,0)`, `(90,180)`; rejects `90.001`, `-180.001`, `NaN`, `+Inf`, `-Inf`.
- `NormalizeCourse`: `0 -> 0`, `359.5 -> 359.5`, `360 -> 0`, `725 -> 5`, `-15 -> 345`, `NaN -> 0`.
- `HaversineMeters`: identical points -> `0`; Chennai `(13.0827, 80.2707)` to Bengaluru `(12.9716, 77.5946)` ≈ `290 km` (±1%).
- `ConvertSpeedFromKPH` & `ConvertDistanceFromMeters`: verify exact conversions for `kph/mph/kn` and `km/mi/nmi`.
- `ValidateUniqueID`: accepts IMEI `860000000000001`, `iphone_01:abc`; rejects `ab`, `bad id`, `id;DROP`, `>64` chars.
- `ParseAndValidateGeofence`:
  - valid circle, polygon (with and without hole), linestring
  - rejects unclosed polygon, `<4` ring coords, polygon with `radius_m`, circle with missing/0/negative/over-limit `radius_m`, mismatched GeoJSON type, `>1000` vertices, invalid lat/lon, payload `>256KB`.
- `fleet_rbac_test.go`: verifies full role × permission matrix from Section 8 + token scope intersection (`devices:read` token cannot write devices).

### 14.2 PostGIS Integration Tests (`tests/integration/fleet_db_test.go`, `//go:build integration`)
Against real `postgres_test`:
- Migrations `000003` apply `up -> down -> up` cleanly with zero leftover tables/functions/partitions.
- Partition routing: `fix_time` in current month lands in `positions_YYYY_MM`; `fix_time = '2020-01-01T00:00:00Z'` lands in `positions_default`.
- `ensure_positions_partition('2028-06-15')` succeeds twice (idempotent).
- Generated `geom` column matches `ST_X(geom) == longitude` and `ST_Y(geom) == latitude` (catches swapped lat/lon immediately!).
- `positions` CHECK constraints reject `latitude = 91`, `speed_kph = -1`, `course = 360`.
- Duplicate insert `(device_id, fix_time, latitude, longitude)` with `ON CONFLICT DO NOTHING` yields row count `1`.
- `device_latest_positions` monotonic upsert: inserting an **older** `fix_time` does NOT overwrite newer coordinates; inserting a **newer** `fix_time` updates cleanly.
- Geofence spatial accuracy:
  - Polygon `ST_Covers`: interior point = `true`, exact edge vertex = `true`, exterior point = `false`.
  - Circle (`radius_m = 500`): point `~450m` away = `true`, point `~550m` away = `false`.
  - LineString (`radius_m = 250`): point `~100m` from corridor = `true`, point `~400m` away = `false`.
  - Self-intersecting bowtie polygon rejected by DB `chk_geofence_geometry_rules` (`SQLSTATE 23514`).
- Keyset pagination over 15 positions sharing only 3 timestamps returns every row **exactly once**, zero skips, zero duplicates.
- Deleting a group sets `devices.group_id = NULL`; deleting a device cascades `positions`, `device_latest_positions`, `events`, and link rows cleanly.
- `devices.unique_id` unique constraint rejects duplicate IMEI across **two different** organizations.

### 14.3 HTTP Feature Tests (`tests/feature/fleet_crud_test.go`)
- Full CRUD round-trip for Devices, Geofences, Drivers, Maintenances, Calendars, Saved Commands.
- Cross-org isolation: `orgA` owner requesting `orgB` UUID returns **`404 not_found`** across all 7 resource types.
- `viewer` role can `GET /api/v1/devices` (only assigned groups/devices!) and gets **`403 forbidden`** on `POST/PATCH/DELETE`.
- `manager` assigned to Parent Group sees both Parent + Child group devices + direct `device_assignments` override, and cannot see Sibling Group devices.
- Duplicate device `unique_id` (even across another org!) returns generic **`409 unique_id_taken`** without leaking owning org name/ID.
- Self-intersecting polygon POST returns **`422 invalid_geofence`** (clean envelope, no SQL error text).
- `GET /api/v1/devices/:id/positions` rejects `>31 day` window (`422 range_too_large`), rejects `from > to` (`422 invalid_time_range`), returns `next_cursor` properly.
- `POST /api/v1/events/:id/acknowledge` sets `acknowledged_at` and is idempotent on repeat calls.
- Bearer token with only `devices:read` succeeds on `GET /api/v1/devices` (`200`), fails on `POST /api/v1/devices` (`403`).
- Mutations append corresponding `audit_logs` actions.

### 14.4 Frontend Unit Tests (Vitest)
- `formatSpeed` (`100 kph` -> `62.1 mph` / `54.0 kn`), `formatDistance` (`1609.344 m` -> `1.00 mi`), `formatCoord` precision.
- Device & Geofence Zod schemas validate required fields, closed polygon JSON hints, circle radius range.

### 14.5 Playwright E2E (`tests/e2e/fleet_crud.spec.ts`)
1. Log in as seeded owner.
2. Navigate to `/devices` -> create device with unique IMEI -> reload verifies persistence -> edit category -> search filters accurately.
3. Submit duplicate IMEI -> clean inline `unique_id_taken` error banner (no stack trace).
4. Navigate to `/geofences` -> create a Circle geofence and a Polygon geofence -> submit unclosed polygon -> verify clear inline validation error.
5. Navigate to `/drivers` -> create a driver.
6. Navigate to `/events` -> acknowledge an unacked event -> verify badge flips to `Acknowledged` across reload.
7. Log in as `viewer` -> verify create/delete buttons are hidden and `/devices` shows only assigned fleet devices.
8. Zero browser console errors throughout.

---

## 15. Troubleshooting Playbook

| Symptom | Likely Cause | Fix |
| :--- | :--- | :--- |
| `generation expression is not immutable` on `positions.geom` | Rare PostGIS build where wrapper isn't marked immutable | Confirm `postgis/postgis:16-3.4` image; inspect `\df+ ST_MakePoint` / `ST_SetSRID`, or fall back to `BEFORE INSERT OR UPDATE` trigger populating `geom` |
| `no partition of relation "positions" found for row` | `positions_default` missing | Ensure migration created `positions_default` + run `SELECT ensure_positions_partition(...)` |
| Geofence `ST_Covers` returns `false` for point clearly inside | Swapped `[lat, lon]` instead of GeoJSON `[lon, lat]` | Check both Go input and PostGIS `ST_MakePoint(longitude, latitude)` order |
| Circle radius matches degrees instead of meters | Cast missing `::geography` in `ST_DWithin` | Always use `ST_DWithin(geom::geography, point::geography, radius_m)` |
| `invalid input syntax for type uuid` on bad URL param | Controller didn't validate UUID param before SQL | Parse `uuid.Parse(id)` first; return `404 not_found` on invalid UUID format |
| Delayed GPS packet drags vehicle backward on table | Missing `WHERE EXCLUDED.fix_time >= device_latest_positions.fix_time` | Verify the monotonic guard clause in `LatestPositionRepo.Upsert` |

---

## 16. Microstep 3 Exit Criteria Checklist

Complete every item before starting **Microstep 04 (`04-gps-ingestion-engine.md`)**:

- [ ] `000003_fleet_domain_schema.{up,down}.sql` migrates cleanly `up -> down -> up` on `postgres_test`
- [ ] `positions` monthly partition routing + `positions_default` + `ensure_positions_partition` verified by integration test
- [ ] `device_latest_positions` monotonic upsert verified (older `fix_time` never overwrites newer state)
- [ ] `geofences` PostGIS constraints reject self-intersecting polygons and verify `circle`/`polygon`/`linestring` math accurately
- [ ] `internal/geo/` passes unit tests covering bounds, course normalization, Haversine, unit conversions, and GeoJSON validation
- [ ] RBAC visibility scoping verified: cross-org UUID -> `404`, same-org denied -> `403`, group descendants + direct `device_assignments` both respected
- [ ] `database/seeders/fleet_seeder.go` runs idempotently and populates sample fleet data locally
- [ ] All Inertia CRUD pages (`Devices`, `Geofences`, `Drivers`, `Maintenances`, `Events`) handle loading, empty, 422, and 403/500 states
- [ ] `make test-unit`, `make test-integration`, feature tests, `pnpm tsc --noEmit`, `pnpm vitest run`, `pnpm build`, and `tests/e2e/fleet_crud.spec.ts` all pass green
- [ ] `git diff` audited against `AGENTS.md` (zero SQL concat, zero future-step socket/pipeline/map code, zero unhashed secrets)
