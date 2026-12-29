# Traccar Go (`gotracer`)

A modular-monolith GPS fleet tracking platform built with **Go + Laravel Go (`go.laravel.com v0.7.0`)**, **PostgreSQL 16 + PostGIS 3.4**, **Redis 7**, and **Inertia.js v3 + React 19 + TypeScript + Tailwind CSS v4 + MapLibre GL JS**.

## Features

- **Multi-tenant Auth & RBAC:** Organizations, hierarchical groups, Argon2id password hashing, SHA-256 opaque API tokens (`trc_live_...`), Redis rate limiting, and audit logs.
- **Fleet Domain & PostGIS Schema:** Devices, monthly range-partitioned `positions` with generated WGS84 `geom`, monotonic `device_latest_positions`, geofences (`circle`, `polygon`, `linestring`), drivers, calendars, maintenances, events, and commands.
- **Embedded GPS Ingestion Engine:**
  - **OsmAnd** (`HTTP :5055`) — query/form (knots) & modern JSON (m/s), optional constant-time shared secret
  - **GT06 / Concox** (`TCP :5023`) — `0x7878`/`0x7979`, CRC-16/X-25, login/location/heartbeat/alarm/extended + `0x80` command builder
  - **Teltonika** (`TCP :5027`) — IMEI handshake, Codec 8 & 8E (incl. X-byte IO), CRC-16/IBM, `EnqueueFirst` 4-byte count ACK + Codec 12 command builder
  - **H02 / SinoTrack** (`TCP & UDP :5013`) — ASCII `*...#` and binary 32-byte `$` frames
- **Processing Pipeline & Geofencing:** Strict per-device FIFO sharding, noise filters, out-of-order replay protection, Haversine distance & anti-spike odometer, motion hysteresis, engine hours, org-scoped driver resolution, recursive PostGIS geofence evaluation, `UNNEST ... ON CONFLICT DO NOTHING` batch writes, Redis Streams transport (`APP_ROLE=all|ingest|worker`), async Nominatim reverse geocoding, and monthly partition maintenance.
- **Events, Alerts & Notifications:** Rule engine (`overspeed`, `alarm`, `geofenceEnter`/`Exit`, `ignitionOn`/`Off`, `deviceOffline`, `driverChanged`, `maintenance`), Redis cooldowns, iCalendar schedule windows, SMTP/Mailpit email delivery, and IP-pinned SSRF-safe HMAC-SHA256 webhooks.
- **Live Map UI, Reports & Commands:** Full-viewport MapLibre GL live fleet map with geofence drawing and alerts drawer, route replay scrubber, trip/stop segmentation, CSV (formula-safe) & XLSX exports, outbound command relay, and Prometheus `/metrics`.

## Quick Start

```bash
cp .env.example .env
go run . key:generate
docker compose up -d
go run . migrate
go run . db:seed
npm install && npm run build
go run . serve
```

In a second terminal, start the embedded GPS ingestion + pipeline engine:

```bash
INGEST_ENABLED=true go run . ingest:start
```

Run synthetic tracker traffic with the built-in simulator:

```bash
go run ./cmd/simulator --protocol=teltonika --codec=8e --devices=5 --count=10 --interval=500ms
```

## Testing

```bash
go test -race -count=1 ./internal/... ./policies/... ./authhttp/... ./repositories/... ./cmd/simulator/...
go test -race -count=1 ./tests/feature/...
go test -tags=integration -race -count=1 ./tests/integration/...
npm run types:check && npm run check && npm run test && npm run build
npx playwright test
```

See [docs/PRODUCTION_RUNBOOK.md](docs/PRODUCTION_RUNBOOK.md) for deployment manifests, partition rollover, and backup/restore drills.
