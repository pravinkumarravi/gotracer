# Traccar in Laravel Go — Complete Project Documentation

A complete, step-by-step engineering specification for rebuilding [Traccar](https://www.traccar.org/) ([traccar/traccar](https://github.com/traccar/traccar)) using **Laravel Go** ([laravel/go](https://github.com/laravel/go)) with **Inertia.js (React + TypeScript + Tailwind + shadcn/ui)**, **PostgreSQL 16 + PostGIS 3.4**, **Redis 7 + Reverb**, **MapLibre GL JS**, and an embedded concurrent Go GPS ingestion engine.

All operational files and **Microsteps 00–10** are bundled into this single archive so **Antigravity IDE** can manage microstepping, pass execution, and verification directly from the repository.

## Archive Contents

| File | Purpose |
| :--- | :--- |
| `AGENTS.md` | Copy to repo root — persistent IDE rules, boundaries, security invariants, and test gates |
| `ANTIGRAVITY_WORKFLOW.md` | IDE workflow, discovery prompt, microstep prompts (01–10), recovery, and audit prompts |
| `FRAMEWORK_NOTES.md` | Template worksheet for recording verified `laravel/go` imports, CLI flags, and test APIs |
| `00-master-architecture-and-roadmap.md` | System architecture, ADRs, Traccar mapping, directory blueprint, sizing tiers |
| `01-project-setup-and-docker.md` | Repo scaffold, Docker Compose (`postgis`, `redis`, `mailpit`), config loader, health checks, CI |
| `02-auth-users-and-rbac.md` | Auth, orgs/groups, RBAC policy matrix, SHA-256 API tokens, rate limiting, audit logs |
| `03-database-schema-and-models.md` | PostGIS fleet schema, partitioned `positions`, `internal/geo`, repositories, CRUD API & UI |
| `04-gps-ingestion-engine.md` | TCP/UDP/HTTP listener engine, framing, `SessionManager`, `CachedDeviceResolver`, `BufferedSink` |
| `05-protocol-decoders-and-fuzz-testing.md` | `binutil`, OsmAnd, GT06, Teltonika Codec 8/8E, H02 TCP/UDP, fixtures, fuzz targets, `cmd/simulator` |
| `06-position-processing-pipeline.md` | Sharded pipeline, filters, out-of-order safety, PostGIS geofences, `UNNEST` batch writer, geocoder |
| `07-events-alerts-and-notifications.md` | `notification_rules`, offline sweeper, cooldowns, Mailpit/SMTP, SSRF-safe HMAC webhooks |
| `08-inertia-live-map-ui.md` | Reverb RBAC broadcasting, MapLibre GL live map, geofence drawing, live alert toasts |
| `09-reports-replays-and-commands.md` | Route/trips/stops/summary reports, replay scrubber, CSV/XLSX exports, outbound commands |
| `10-testing-ci-and-production-deployment.md` | Prometheus metrics, prod `APP_ROLE` manifests, backup/restore runbooks, full CI & release gates |

## Recommended Repo Placement

```text
traccar-go/
├── AGENTS.md
└── docs/
    ├── README.md
    ├── ANTIGRAVITY_WORKFLOW.md
    ├── FRAMEWORK_NOTES.md
    ├── 00-master-architecture-and-roadmap.md
    ├── 01-project-setup-and-docker.md
    ├── 02-auth-users-and-rbac.md
    ├── 03-database-schema-and-models.md
    ├── 04-gps-ingestion-engine.md
    ├── 05-protocol-decoders-and-fuzz-testing.md
    ├── 06-position-processing-pipeline.md
    ├── 07-events-alerts-and-notifications.md
    ├── 08-inertia-live-map-ui.md
    ├── 09-reports-replays-and-commands.md
    └── 10-testing-ci-and-production-deployment.md
```
