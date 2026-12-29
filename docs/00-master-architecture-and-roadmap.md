# 00 — Master Architecture & Roadmap

## 1. Objective & Parity Scope

This document defines the architecture, conventions, technical decisions, and phased execution plan for rebuilding **Traccar** as a production-ready GPS fleet tracking platform in **Laravel Go** with an **Inertia.js (React + TypeScript)** UI.

### Feature Parity Matrix

| Domain | Traccar Core Feature | Target Scope | Target Microstep |
| :--- | :--- | :--- | :--- |
| **Auth & Access** | Users, login, sessions, admin vs manager vs user, device/group linking, API tokens, TOTP/2FA (phase 2) | Full RBAC, org/group scoping, bearer API tokens, password reset | 02 |
| **Fleet Data Model** | Devices, groups, positions, events, geofences, drivers, calendars, maintenance, attributes | Normalized PostgreSQL + PostGIS schema, soft deletes where safe, JSONB attributes | 03 |
| **Device Ingestion** | Netty TCP/UDP/HTTP listeners, 200+ device protocols | Embedded concurrent Go server with pluggable `ProtocolDecoder` registry; ship 4 core protocols first (**OsmAnd, GT06, Teltonika, H02**), then extend cleanly | 04, 05 |
| **Processing Pipeline** | Filter invalid/duplicate/static fixes, distance/odometer, motion, geofence checks, geocoding, computed attributes | Async buffered Go worker pipeline, pluggable handler chain, PostGIS geofence evaluation, batch inserts | 06 |
| **Events & Alerts** | Online/offline, ignition, overspeed, geofence enter/exit, SOS/alarm, maintenance, driver change | Rule engine + notification dispatcher (Email, Webhook, In-App, extensible SMS/Push) with cooldown/deduplication | 07 |
| **Live Tracking UI** | React/MUI live map, device tree, status badges, popups, follow mode, geofence editor | Inertia React + shadcn/ui + MapLibre GL JS + Reverb live WebSocket stream with throttled delta updates | 08 |
| **Reports & Commands** | Route replay, trips, stops, events, summary, CSV/XLSX export, outbound device commands | Server-side streaming queries, Excel/CSV exports, MapLibre playback scrubber, queued command dispatch | 09 |
| **Operations & QA** | Unit tests, protocol tests, Docker deployment, metrics/logs | `go test -race`, fuzzing, `laraveltest`, Vitest, Playwright, Prometheus metrics, hardened Compose | 01, 05, 10 |

### Non-Goals for v1 (Explicitly Deferred)
- Re-implementing all 200+ legacy Traccar protocols upfront (the decoder registry makes adding protocols incremental).
- Native iOS/Android client apps (v1 supports Traccar Client via the **OsmAnd HTTP protocol** out of the box).
- Billing/SaaS subscription engines (can layer cleanly on top of organizations/groups later).

---

## 2. High-Level System Architecture

```mermaid
flowchart TB
    subgraph Devices["GPS Trackers & Mobile Clients"]
        D1["Teltonika (TCP :5027)"]
        D2["GT06 (TCP :5023)"]
        D3["H02 (TCP/UDP :5013)"]
        D4["OsmAnd / Traccar Client (HTTP :5055)"]
    end

    subgraph App["Laravel Go Modular Monolith (Single Codebase / Binary)"]
        ING["Embedded Ingestion Engine\n(Listeners, Frame Decoders, Session Manager)"]
        DEC["Protocol Decoder Registry\n(OsmAnd, GT06, Teltonika, H02)"]
        PIPE["Position Processing Pipeline\n(Filter -> Enrich -> Geofence -> Rules)"]
        BATCH["Batch Writer\n(Positions & Device State)"]
        CMD["Outbound Command Dispatcher\n(TCP Session Push / Queue)"]
        HTTP["Laravel Go HTTP & API Router\n(Inertia Pages + /api/v1 REST)"]
        AUTH["Auth, Policies & Multi-Tenant Scoping"]
        WS["Reverb Broadcaster\n(Private User/Group Channels)"]
    end

    subgraph Data["Data & Infrastructure"]
        PG[("PostgreSQL 16 + PostGIS\n(Optional TimescaleDB)")]
        RD[("Redis 7\n(Hot Device State, Queues, Rate Limits, Pub/Sub)")]
        GEO["Geocoder Adapter\n(Nominatim / Photon / Cached)"]
        NOTIF["Notification Channels\n(SMTP/Mailpit, Webhook, Push)"]
    end

    subgraph UI["Browser Client (Inertia.js)"]
        REACT["React + TypeScript + shadcn/ui"]
        MAP["MapLibre GL JS\n(Live Fleet, Clusters, Geofences, Replay)"]
    end

    D1 & D2 & D3 & D4 --> ING
    ING <--> DEC
    ING -->|"RawDecodedPosition (buffered chan)"| PIPE
    PIPE <--> RD
    PIPE <--> GEO
    PIPE --> BATCH
    BATCH --> PG
    PIPE -->|"State & Events"| WS
    PIPE -->|"Event Jobs"| RD
    RD --> NOTIF
    CMD <-->|"Active net.Conn lookup"| ING
    HTTP <--> AUTH
    HTTP <--> PG
    HTTP <--> RD
    HTTP --> CMD
    WS <-->|"WebSockets (inertia.Live)"| REACT
    HTTP <-->|"Inertia Props / JSON API"| REACT
    REACT <--> MAP
```

### Runtime Deployment Modes (Same Codebase)
1. **All-in-One Mode (Default Dev & Small/Mid Fleets):** One process runs HTTP/Inertia, Reverb WS, embedded TCP/UDP/HTTP tracker listeners, and background queue workers.
2. **Split Role Mode (Horizontal Scale, Microstep 10):** Same binary launched with role flags (`APP_ROLE=web`, `APP_ROLE=ingest`, `APP_ROLE=worker`, or `APP_ROLE=all`), communicating through Redis + PostgreSQL.

---

## 3. Traccar (Java) to Laravel Go Mapping

| Traccar Concept (Java) | Traccar File / Library | Laravel Go Equivalent | Design Notes |
| :--- | :--- | :--- | :--- |
| `Main.java` / Guice DI | Google Guice | Laravel Go Service Container / `bootstrap` wiring | Keep ingestion engine decoupled from HTTP handlers via interfaces |
| `TrackerServer` / `TrackerConnector` | Netty `ServerBootstrap` | `internal/tracking/server` (`net.Listen` / `net.ListenPacket` + goroutine per conn) | Set read/write deadlines and max frame bytes to bound memory |
| `BaseProtocol` / `BaseProtocolDecoder` | Netty `ChannelInboundHandler` | `internal/tracking/protocol` (`Protocol`, `FrameDecoder`, `Decoder` interfaces) | Stateless parsing where possible; session state kept in `Session` struct |
| `ProtocolData` / `Position` | POJO + `Map<String, Object>` | `model.Position` + typed `Attributes` map (`jsonb`) | Store standardized keys (`ignition`, `motion`, `batteryLevel`, `sat`, `odometer`, `alarm`) |
| `CacheManager` | In-memory Guava/ConcurrentHashMap | Redis-backed `StateStore` with short-TTL local L1 cache | Enables multi-node web/worker/ingest scale while keeping sub-ms reads |
| `ProcessingHandler` chain | Netty handlers (`FilterHandler`, `DistanceHandler`, `GeofenceHandler`, ...) | `internal/tracking/pipeline` (`Processor` interface slice) | Deterministic order, testable independently with pure unit tests |
| `DatabaseModule` / Liquibase | Liquibase XML + JDBC | Laravel Go SQL migrations (`database/migrations/`) | Use PostGIS `geometry(Point, 4326)` and `geometry(Polygon, 4326)` |
| `GeofenceGeometry` | JTS / custom WKT parser | PostGIS (`ST_Covers`, `ST_DWithin`, `ST_GeomFromGeoJSON`) + optional Go fast bounding-box prefilter | Offloads exact math to PostGIS while avoiding unnecessary DB queries |
| `NotificationManager` | `NotificatorMail`, `NotificatorWeb`, etc. | Laravel Go Jobs/Queues + `Notificator` interface | Decoupled from packet ingestion so slow SMTP/webhooks never stall trackers |
| `AsyncSocketServlet` | Jetty WebSocket | Laravel Go Reverb + `inertia.Live` private channels | Authorize channel subscriptions against user device/group permissions |
| `traccar-web` | React + MUI + MapLibre GL | Inertia + React + TS + shadcn/ui + MapLibre GL JS | Shares auth/session cookies, zero manual CORS tokens for browser UI |
| `CommandsManager` | Netty active channel write | `internal/tracking/commands` (DB queue + live session registry) | Supports immediate send if connected, or `queued` until next uplink |
| `ReportUtils` / Excel templates | Apache POI / JXLS | Go streaming query + `excelize` (XLSX) + `encoding/csv` | Stream rows to avoid OOM on multi-month fleet exports |

---

## 4. Target Repository Directory Structure

```text
traccar-go/
├── cmd/
│   ├── server/                 # Entrypoint supporting --role=all|web|ingest|worker
│   └── simulator/              # CLI GPS load & protocol packet simulator (Step 05/10)
├── app/
│   ├── http/
│   │   ├── controllers/        # Inertia page controllers & /api/v1 REST controllers
│   │   ├── middleware/         # Auth, OrgScope, RequestID, RateLimit, SecurityHeaders
│   │   ├── requests/           # Request validation structs & rules
│   │   └── resources/          # JSON / Inertia DTO transformers
│   ├── models/                 # User, Organization, Group, Device, Position, Event, Geofence...
│   ├── policies/               # Authorization checks (RBAC + ownership/group membership)
│   ├── jobs/                   # Async jobs: notifications, reverse geocode, report exports, pruning
│   └── events/                 # Domain events broadcast to Reverb / listeners
├── internal/
│   ├── config/                 # Typed env loading & strict validation (Step 01)
│   ├── health/                 # Readiness & liveness checks (Postgres+PostGIS, Redis, Ingest)
│   ├── tracking/
│   │   ├── protocol/           # Decoder/FrameDecoder/Protocol registry interfaces
│   │   │   ├── osmand/         # HTTP OsmAnd / Traccar Client decoder
│   │   │   ├── gt06/           # Binary TCP GT06/Concox decoder
│   │   │   ├── teltonika/      # Binary TCP Teltonika Codec 8 / 8E decoder
│   │   │   └── h02/            # Text/Binary TCP/UDP H02 decoder
│   │   ├── server/             # TCP/UDP/HTTP listener lifecycle, timeouts, backpressure
│   │   ├── session/            # Device socket registry, uniqueId lookup, heartbeat tracking
│   │   ├── pipeline/           # Filter, Dedup, Distance, Motion, Geofence, Geocoder, Rules
│   │   ├── storage/            # Buffered batch writer & Redis hot state repository
│   │   ├── alerts/             # Alert rule evaluation, cooldown/dedup, notificators
│   │   └── commands/           # Command encoding, queued delivery, ack handling
│   ├── geo/                    # WKT/GeoJSON helpers, Haversine, bbox math, Geocoder interface
│   ├── reports/                # Trips, stops, summary, events calculators & CSV/XLSX writers
│   └── observability/          # Structured slog logger, Prometheus metrics hooks
├── database/
│   ├── migrations/             # Ordered SQL migrations (PostGIS schema, indexes, optional Timescale)
│   └── seeders/                # Dev admin, sample fleet, sample geofences
├── resources/
│   └── js/
│       ├── app.tsx             # Inertia bootstrap + Reverb client setup
│       ├── components/
│       │   ├── ui/             # shadcn/ui generated components
│       │   ├── layout/         # App shell, sidebar, topbar, theme switcher
│       │   ├── map/            # MapLibre wrapper, layers, markers, popups, draw tools
│       │   └── devices/        # Device list, status pills, inspector drawer
│       ├── hooks/              # useLivePositions, useMapSelection, useDebounce, useAuth
│       ├── lib/                # utils, formatters, geojson helpers, ws client
│       ├── pages/              # Inertia pages: Auth, Dashboard/Map, Devices, Geofences, Reports, Settings
│       ├── stores/             # Lightweight Zustand store for map selection & live delta buffer
│       └── types/              # Shared TypeScript interfaces matching Go Inertia DTOs
├── routes/                     # Web (Inertia), API (/api/v1), and Reverb channel authorization
├── docker/
│   ├── postgres/init.sql       # Enables postgis, uuid-ossp, pgcrypto
│   ├── Dockerfile.dev          # Dev container (optional; host Go/Node also supported)
│   └── Dockerfile.prod         # Multi-stage static Go binary + compiled Vite assets
├── tests/
│   ├── feature/                # HTTP & Inertia feature tests (laraveltest pattern)
│   ├── integration/            # PostgreSQL/PostGIS, Redis, pipeline DB tests
│   ├── fixtures/packets/       # Real/anonymized hex & HTTP GPS packet fixtures
│   └── e2e/                    # Playwright browser tests
├── .github/workflows/ci.yml    # Automated lint, race tests, integration, build, E2E
├── docker-compose.yml          # Local dev services (PostGIS, Redis, Mailpit, optional Nominatim)
├── Makefile                    # Standardized developer & CI commands
└── .env.example                # Complete documented environment template
```

> **Boundary Rule:** Code inside `internal/tracking/...` must **not** import Inertia or HTTP controllers. It communicates outward through Go interfaces (repositories, event publishers, command registries). This keeps protocol decoding ultra-fast, easy to fuzz-test, and trivially extractable into a standalone microservice if scale ever demands it.

---

## 5. Architecture Decision Records (ADRs)

| ADR | Decision | Context & Rationale | Trade-offs & Revisit Trigger |
| :--- | :--- | :--- | :--- |
| **ADR-001** | Embedded Go ingestion engine inside the Laravel Go binary (with role flags) | Mirrors Traccar's single-deployment simplicity; avoids extra RPC latency/serialization while preserving clean `internal/` package boundaries. | Single deploy unit can restart tracker sockets during deploys; **mitigate** with graceful drain + `APP_ROLE=ingest` split in Step 10. |
| **ADR-002** | PostgreSQL 16 + PostGIS 3.4 (optional TimescaleDB) | Native `GIST` spatial indexing for geofences, strong ACID semantics, standard Laravel Go default, zero dual-DB sync pain. | Raw tables slow down past ~50M–100M rows; **mitigate** via monthly range partitioning or enabling TimescaleDB hypertables + retention policies. |
| **ADR-003** | Redis 7 for hot device state, queues, rate limits, and pub/sub | Decouples high-frequency GPS reads from Postgres; keeps live map bootstrap fast (`O(N)` from Redis hash instead of scanning `positions`). | Adds Redis dependency; **mitigate** with automatic warm-reload from `devices.last_position_id` on cache miss. |
| **ADR-004** | Pluggable `ProtocolDecoder` registry with 4 starter protocols | Covering OsmAnd (HTTP testing + mobile), GT06, Teltonika, and H02 validates text, HTTP, and framed binary protocols with ACKs. | Doesn't cover niche hardware day 1; adding a new protocol requires only a new package under `internal/tracking/protocol/` + fixtures. |
| **ADR-005** | Buffered channel + batched DB inserts + separate async notifications | Prevents slow SQL commits, geocoder timeouts, or SMTP outages from blocking TCP reader goroutines or causing tracker retries. | Small in-memory loss window on hard `SIGKILL`; **mitigate** with bounded flush interval (e.g., 250ms or 100 rows), graceful shutdown drain, and optional WAL/Redis stream durability if strict zero-loss is required. |
| **ADR-006** | MapLibre GL JS + throttled `inertia.Live` delta pushes | WebGL renders thousands of markers, rotation headings, and polylines smoothly without proprietary tile lock-in; delta batching (e.g., 250–500ms windows) prevents React re-render storms. | Self-hosted map tiles require separate setup for air-gapped networks; use pluggable tile style URL env var (`MAP_STYLE_URL`). |
| **ADR-007** | Mandatory Organization/Group Tenant Scoping | Every device, geofence, event, and report query goes through a policy/scope layer from Step 02 onward rather than bolting permissions on later. | Slightly more boilerplate early; eliminates cross-tenant data leak bugs later. |

---

## 6. End-to-End Packet Lifecycle & Latency Targets

1. **Receive (`0–2 ms`)**: Tracker sends TCP/UDP/HTTP bytes on its protocol port (e.g., `:5027` Teltonika). Listener reads frame respecting `MAX_FRAME_BYTES` and read deadline.
2. **Decode & ACK (`< 2 ms`)**: Protocol decoder validates framing/CRC, extracts IMEI/`unique_id` + 1..N raw position fixes, and returns protocol ACK bytes if required (critical: send ACK only after decode validation — or after enqueue for strict durability).
3. **Authenticate / Lookup (`< 1 ms` cached)**: `SessionManager` resolves `unique_id` -> `device_id` + `organization_id` via Redis/L1 cache (auto-reject unknown devices, or place in optional rate-limited "unknown devices" queue if `INGEST_LOG_UNKNOWN=true`).
4. **Pipeline Processing (`2–15 ms`, async worker pool)**:
   - **Sanity Filter**: drop invalid lat/lon (`(0,0)` unless configured), impossible coordinates, future timestamps > threshold.
   - **Deduplication**: drop exact duplicate `(device_id, fix_time, lat, lon)` packets.
   - **Distance & Motion**: compute delta distance (Haversine) vs previous valid fix; derive `motion` and cumulative `total_distance`.
   - **Outlier Filter**: flag/drop impossible speed jumps (configurable `maxSpeed`).
   - **Geofence Check**: bounding-box prefilter in memory -> PostGIS `ST_Covers` on candidate fences -> emit `geofenceEnter` / `geofenceExit`.
   - **Rule Evaluation**: check overspeed, ignition change, SOS/alarm, low battery -> create `events`.
   - **Reverse Geocoding (non-blocking)**: lookup Redis geohash cache -> rate-limited Nominatim worker -> patch `positions.address`.
5. **Persist (`10–50 ms` batched)**: Flush positions in batches (`pgx.CopyFrom` / bulk insert) and update `devices.last_position_id`, `last_update`, `status = online`.
6. **Fan-Out (`< 100 ms` end-to-end)**:
   - Push coalesced delta update to Redis Pub/Sub -> Reverb broadcasts to `private-org.{id}.positions` / `private-device.{id}`.
   - Enqueue alert notifications to Redis queue worker (Email/Webhook/Push).
7. **Browser Render (`16–250 ms`)**: React `useLivePositions` hook merges delta into MapLibre GeoJSON source directly (avoiding full-tree React re-renders) and smoothly updates sidebar metadata.

### Core Domain Events & Standardized Attribute Keys

All decoders normalize vendor-specific telemetry into shared attribute keys in `positions.attributes` (`jsonb`):

| Key | Type | Unit / Values | Source Example |
| :--- | :--- | :--- | :--- |
| `ignition` | `bool` | `true` / `false` | Teltonika IO 239, GT06 ACC bit |
| `motion` | `bool` | `true` / `false` | Calculated or IO 240 |
| `odometer` | `float64` | meters | Device-reported odometer |
| `totalDistance` | `float64` | meters | Server cumulative distance |
| `distance` | `float64` | meters | Delta from previous valid fix |
| `sat` | `int` | count | Satellite count |
| `hdop` | `float64` | dilution | GPS precision |
| `rssi` | `int` | signal level | GSM/LTE strength |
| `batteryLevel` | `float64` | `0–100` (%) | Tracker backup/phone battery |
| `power` | `float64` | volts | External vehicle voltage |
| `alarm` | `string` | `sos`, `overspeed`, `powerCut`, `vibration`, `geofence`, `lowBattery` | Normalized alarms |
| `io.<id>` | `any` | raw | Preserved vendor-specific IO fields |

---

## 7. Performance & Sizing Targets

| Tier | Connected Devices | Avg Msg Rate | Peak Rate | Suggested Resources | DB Strategy |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **Dev / Small** | 1–100 | 1–10 msg/s | 30 msg/s | 2 vCPU, 4 GB RAM | Single Postgres+PostGIS, all-in-one binary |
| **Medium Fleet** | 100–2,000 | 20–150 msg/s | 500 msg/s | 4–8 vCPU, 8–16 GB RAM | Monthly partitioned `positions`, Redis queues, 2 worker goroutine pools |
| **Large Fleet** | 2,000–10,000+ | 200–1,000 msg/s | 3,000 msg/s | Split roles (`ingest`, `web`, `worker`), 16+ GB RAM DB | TimescaleDB hypertables + compression after 7 days + read replica for reports |

**Unit Consistency Rules (Zero Ambiguity):**
- **Database storage**:
  - Latitude / Longitude: WGS84 degrees (`EPSG:4326`), numeric `double precision` **plus** `geography(Point, 4326)` / `geometry(Point, 4326)`.
  - Speed: stored internally in **knots** (matching Traccar convention) OR explicitly **`km/h`** — **Decision for this repo: store `speed_kph` (`double precision`, km/h) and `distance_m` (meters) internally**, and convert to `mph`/`knots`/`mi` solely at the UI/API presentation layer. This removes Traccar's historic knot-conversion bugs.
  - Timestamps: **UTC (`timestamptz`) everywhere**. Convert to user's timezone only in UI and exported report labels.
  - Course/Heading: degrees `0.0–359.9` clockwise from true North.

---

## 8. Engineering Conventions

- **Go Style**: `gofmt`, `go vet`, `golangci-lint`, errors wrapped with `fmt.Errorf("context: %w", err)`, no bare `panic` in runtime paths, always propagate `context.Context` as first argument for IO/DB calls.
- **Logging**: Structured JSON via Go stdlib `log/slog` in production (`text` handler in local dev). Always include `request_id` (HTTP), `session_id` + `protocol` + `device_id` (ingestion), and never log secrets/tokens/raw passwords.
- **API Conventions**:
  - Browser UI: Inertia routes (`/`, `/map`, `/devices`, `/geofences`, `/reports`, `/settings`).
  - External/REST API: `/api/v1/...` returning consistent JSON error envelope:
    ```json
    {
      "error": {
        "code": "validation_failed",
        "message": "Invalid geofence polygon",
        "details": { "area": ["Polygon must be closed"] },
        "request_id": "req_01J..."
      }
    }
    ```
- **TypeScript / React**: Strict mode (`"strict": true`), no implicit `any`, shared DTO types in `resources/js/types/`, server-driven pagination/filtering on tables exceeding 200 rows.
- **Git & Commits**: Feature branches per microstep (`feat/step-01-setup`, `feat/step-02-auth`), Conventional Commits (`feat:`, `fix:`, `test:`, `docs:`, `chore:`), squash-merge after CI green.

---

## 9. Security Baseline

- **Device Ingestion Security**:
  - Max packet/frame size limits (`MAX_FRAME_BYTES`, default 16 KB for binary, 64 KB for HTTP OsmAnd).
  - Read timeouts (`INGEST_READ_TIMEOUT`, default 5m idle close) and max concurrent connections cap.
  - Per-IP connection rate limiting & optional device-level auth tokens (OsmAnd header/query secret).
  - No raw SQL string concatenation anywhere; strict CRC & bounds checks in binary decoders (enforced via Go fuzz tests).
- **Web & API Security**:
  - Session cookies: `HttpOnly`, `SameSite=Lax`, `Secure` in prod; CSRF protection on Inertia mutations.
  - API tokens stored as **SHA-256 hashes** (never plaintext), revocable, scoped with expiry.
  - Password hashing: Argon2id (or bcrypt cost >= 12, matching `laravel/go` default).
  - Security headers: `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, strict `Content-Security-Policy` allowing tile/WS origins.
  - SSRF protection on user-defined webhook notifications (block RFC1918/loopback/metadata IPs unless explicitly enabled for internal dev).

---

## 10. Testing Strategy (Test Pyramid)

| Layer | Tooling | What Is Tested | Target / Cadence |
| :--- | :--- | :--- | :--- |
| **1. Unit Tests** | `go test -race ./...` | Config validation, geo math, pipeline filters, alert cooldowns, attribute normalization, binary protocol decoders | Run on every save & PR; >85% on `internal/tracking` |
| **2. Fuzz Tests** | `go test -fuzz=...` | All binary decoders (`gt06`, `teltonika`, `h02`) fed mutated/truncated bytes — zero panics, zero OOMs | Short run in CI (15s/target); extended nightly |
| **3. Integration Tests** | `go test -tags=integration` | Real PostgreSQL+PostGIS (`ST_Covers`, spatial indexes, batch inserts), Redis hot state & TTL, queue jobs | Every PR via Docker / CI service containers |
| **4. Feature / HTTP Tests** | `laraveltest` / `httptest` | Inertia component responses, RBAC policy denials (`403`), validation (`422`), REST CRUD, Reverb auth channels | Every PR; isolated DB rollback / `RefreshDatabase` |
| **5. Frontend Unit Tests** | Vitest + Testing Library | Hooks (`useLivePositions` delta merging), formatters (units/timezones), form validation, error states | Every PR |
| **6. End-to-End Tests** | Playwright | Login, live map render, OsmAnd packet -> marker moves in real time, create geofence, run report | Every PR (smoke) + full suite pre-release |
| **7. Load & Soak Tests** | `cmd/simulator` + k6 | 1,000–5,000 simulated trackers, reconnect storms, memory/goroutine leak checks (`pprof`) | Step 10 & before major releases |

---

## 11. Detailed Microstep Delivery Plan

| Step | Deliverable | Dependencies | Key Testing Milestone |
| :--- | :--- | :--- | :--- |
| **00** | Architecture, ADRs, conventions, roadmap *(this doc)* | None | Design review sign-off |
| **01** | Project scaffold, Docker (PostGIS+Redis+Mailpit), config, health, Inertia shell, Makefile, CI | 00 | Config unit tests, DB/Redis integration tests, `/health/ready`, Playwright smoke |
| **02** | Auth, Organizations/Groups, Users, RBAC policies, API tokens, User management UI | 01 | Auth flow, tenant-isolation (`403`) feature tests, token hashing & revocation tests |
| **03** | Full schema migrations (devices, positions, geofences, events, drivers, commands), seeders, CRUD API/UI | 02 | PostGIS migration up/down tests, CRUD + validation + spatial query tests |
| **04** | Embedded TCP/UDP/HTTP listener server, session manager, unknown-device handling, graceful drain | 03 | Concurrent socket stress tests, slowloris/timeout/oversized frame tests |
| **05** | Protocol decoders: **OsmAnd, GT06, Teltonika, H02** + `cmd/simulator` | 04 | Captured hex fixture tests + Go fuzz targets for all binary decoders |
| **06** | Position processing pipeline, filters, distance/motion, PostGIS geofences, geocoder cache, batch writer | 03, 05 | Pure filter unit tests, geofence edge-point tests, batch flush & restart recovery tests |
| **07** | Event rules engine (overspeed, geofence, SOS, offline sweep), cooldowns, Email & Webhook notificators | 06 | Rule state-transition tests, duplicate-alert suppression, SSRF & Mailpit delivery tests |
| **08** | Inertia Live Map UI (MapLibre GL, clustering, device sidebar, status inspector, geofence draw, Reverb) | 02, 06, 07 | Vitest delta-buffer tests, Playwright E2E packet-to-map-marker live test |
| **09** | Route replay scrubber, Trips/Stops/Events/Summary reports, CSV/XLSX export, outbound device commands | 06, 08 | Deterministic trip/stop algorithm tests, large XLSX export test, command ACK lifecycle test |
| **10** | Split-role prod Docker, reverse proxy (TLS/WSS + TCP passthrough), Prometheus/Grafana, load test, hardening | 01–09 | 1,000-device simulator soak test, goroutine/heap leak check, backup/restore drill |
