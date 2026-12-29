# 08 — Inertia Live Map UI, Reverb Realtime & Fleet Telemetry

## 1. Objective & Scope

Deliver the primary **MapLibre GL JS** live tracking workspace inside the Inertia React + TypeScript + Tailwind + shadcn/ui application, subscribed to Step 06's `traccar:positions:live` and Step 07's `traccar:events:live` via **Laravel Go Reverb** (with automatic SSE/polling fallback if WebSockets drop).

### In Scope (Microstep 08)
- Reverb WebSocket broadcaster (`internal/realtime/broadcaster.go`):
  - Subscribes to `traccar:positions:live` and `traccar:events:live`.
  - Coalesces/throttles high-frequency updates (e.g., `250ms`–`500ms` per org/device batch) so browser main threads stay at 60 FPS.
  - Enforces **per-user RBAC visibility scoping** before pushing any device coordinate or alert to a client!
- Fleet snapshot & GeoJSON endpoints:
  - `GET /api/v1/map/bootstrap` (initial visible devices, latest positions, active geofences as GeoJSON, unacked event count, user unit/timezone prefs)
  - `GET /api/v1/geofences/geojson` (supports interactive map overlay)
- Live Map UI (`resources/js/pages/Map/Index.tsx` + modular components):
  - Full-viewport **MapLibre GL JS** canvas with style switcher, zoom/fit-fleet/follow-device controls, cluster/icon rendering by device category, heading rotation, status color (`online`/`offline`/`unknown`), and click/hover telemetry inspector.
  - Collapsible **Fleet Drawer** (search, group filter, status filter, ignition/speed/last-update pills, click-to-center & lock-follow).
  - **Geofence Overlay Layer** (`circle` rendered via turf/polygon approximation, `polygon`, `linestring` corridor) + **interactive Create/Edit Geofence drawing tool** (click-to-draw polygon/line, click+drag circle radius) wired back to Step 03's geofence API.
  - **Live Alerts Bell & Toast Drawer** (acknowledges events inline, jumps map to event device).
  - Connection status badge (`live` / `reconnecting` / `degraded`) + unit conversion (`km/h`, `mph`, `kn`, `km`, `mi`, `nmi`) and user timezone formatting.

### Explicitly Out of Scope (Deferred)
- Historical route scrubber, trips/stops tables, CSV/XLSX export, and outbound command modal (**Step 09**)
- Multi-region CDN/edge WebSocket sharding (**Step 10**)

## 2. Performance & Security Invariants

- **Never leak cross-tenant or unauthorized-group positions** over WebSocket/Reverb channels.
- **Delta throttling:** batch incoming positions over a `250ms` window on the server/client boundary; cap map trail history in memory (e.g., last 50 points per followed device) to prevent browser RAM leaks.
- **Error boundaries:** isolate MapLibre canvas in a React Error Boundary so WebGL context loss shows a clean recovery UI.

## 3. Microstep 8 Exit Criteria Checklist

- [ ] Reverb broadcaster enforces RBAC visibility and throttles bursts cleanly under `-race`
- [ ] `GET /api/v1/map/bootstrap` returns scoped devices, latest positions, and geofences
- [ ] `Map/Index.tsx` renders MapLibre GL, follows selected devices, overlays geofences, draws new geofences, and acknowledges live alerts
- [ ] `pnpm tsc --noEmit`, `pnpm vitest run`, `pnpm build`, and Playwright `live_map.spec.ts` pass green
