# Antigravity IDE Workflow & Prompt Playbook

This playbook explains how to drive **Antigravity IDE** cleanly through each microstep Markdown specification so generated code stays faithful to `laravel/go`, respects architecture boundaries, and passes every test before moving forward.

---

## 1. One-Time Workspace Setup

1. Create/scaffold your repo folder (`traccar-go`).
2. Copy files from this ZIP:
   - `AGENTS.md` -> `<repo-root>/AGENTS.md`
   - `README.md`, `ANTIGRAVITY_WORKFLOW.md`, `FRAMEWORK_NOTES.md`, `00-*.md` through `10-*.md` -> `<repo-root>/docs/`
3. Open `<repo-root>` in Antigravity IDE.
4. Load `AGENTS.md` into your IDE's persistent project rules / instructions (or reference `@AGENTS.md` at the top of new agent conversations).
5. **Golden Rule:** Start a **fresh agent conversation/task per microstep** (or every 3–4 sub-tasks) to avoid stale context drift, while always attaching `AGENTS.md`, `docs/FRAMEWORK_NOTES.md`, and the active microstep doc.

---

## 2. Execution Loop (Repeat for Every Microstep)

```text
  [1. Plan / Inspect]   Agent reads doc + FRAMEWORK_NOTES + existing repo files; outputs exact file list (no edits yet).
           │
           ▼
  [2. Implement Chunk]  Execute 2–3 numbered sub-tasks at a time (e.g., 2.1–2.3, then 2.4–2.6).
           │
           ▼
  [3. Test & Verify]    Agent runs unit/integration/feature/typecheck/UI tests and pastes exact pass/fail summaries.
           │
           ▼
  [4. Review Diff]      You verify git diff, security invariants, and zero stray future-step files.
           │
           ▼
  [5. Exit Gate]        Confirm every checkbox in the doc's Exit Criteria Checklist -> git commit -> move to Step N+1.
```

---

## 3. Ready-to-Paste Prompts

### Prompt A — Framework Discovery Pass (Run ONCE right after Step 01 scaffold)

```text
Read @AGENTS.md and @docs/FRAMEWORK_NOTES.md.

Do NOT write application features yet. Inspect our repository (go.mod, package.json,
routes, bootstrap/cmd files, migrations setup, Inertia setup, Reverb/WebSocket config,
and test helpers) and inspect installed Go package docs using `go doc` as needed.

Populate every blank table row in @docs/FRAMEWORK_NOTES.md with the EXACT verified
module paths, CLI flags, router/middleware signatures, DB/ORM helpers, password hashing
helpers, session/CSRF APIs, Reverb channel APIs, and test helpers installed in this repo.
Mark anything not present in our installed version as "NOT AVAILABLE — use adapter".

Output only the updated docs/FRAMEWORK_NOTES.md and a short summary of any differences
from docs/00-master-architecture-and-roadmap.md.
```

---

### Prompt B — Execute Microstep 01 (Project Setup & Docker)

```text
Read @AGENTS.md, @docs/FRAMEWORK_NOTES.md, @docs/00-master-architecture-and-roadmap.md,
and @docs/01-project-setup-and-docker.md.

Plan first: list every file you will create or update for Step 01 and any discrepancies
with our scaffolded laravel/go version. Wait for my "go" only if there is a breaking
conflict; otherwise implement Steps 1.2 through 1.11 in order.

Rules:
- Adapt framework-specific wiring strictly to verified signatures in FRAMEWORK_NOTES.md.
- Do NOT implement auth, models, or GPS ingestion yet (Steps 02–05).
- Start Docker services if available, run all unit/integration/feature/frontend/typecheck
  commands in the Makefile, and run tests/e2e/smoke.spec.ts if the app server can run.
- Finish with a checklist showing each Step 01 Exit Criterion as [PASS], [FAIL], or
  [BLOCKED] with the exact command output summary.
```

---

### Prompt C — Execute Microstep 02 in 3 Focused Passes (Recommended)

Splitting Step 02 into **3 focused passes** produces much cleaner diffs and higher test quality in agentic IDEs:

#### Pass 1 — Backend Schema, Domain Core & Config (Sub-tasks 2.1–2.4)
```text
Read @AGENTS.md, @docs/FRAMEWORK_NOTES.md, and @docs/02-auth-users-and-rbac.md.

Implement ONLY sub-tasks 2.1 through 2.4 (config additions, SQL migrations up/down,
models/repositories, password/token crypto utilities, RBAC policies, and unit +
integration tests for those layers).

Do NOT create HTTP controllers or React pages yet.
Verify migrations apply cleanly up -> down -> up against postgres_test, and run:
  go test -race -count=1 ./internal/... ./app/policies/...
  go test -tags=integration -race -count=1 ./tests/integration/...
Report exact changed files and test results.
```

#### Pass 2 — Services, Middleware, Routes, REST API & Feature Tests (Sub-tasks 2.5–2.8)
```text
Continue Step 02 using @AGENTS.md, @docs/FRAMEWORK_NOTES.md, and @docs/02-auth-users-and-rbac.md.

Implement sub-tasks 2.5 through 2.8 (Redis rate limiter, Auth/Token/Audit services,
auth/tenant/CSRF/security-header middleware, Reverb channel auth, Inertia + /api/v1
controllers, dev admin seeder, and all HTTP feature tests in tests/feature/auth_flow_test.go).

Enforce 404 for cross-org resource UUIDs and 403 for same-org permission denials.
Run all Go unit, integration, and feature tests with -race. Report exact results.
```

#### Pass 3 — Inertia React + shadcn/ui Pages, Vitest & Playwright E2E (Sub-tasks 2.9–2.12)
```text
Finish Step 02 using @AGENTS.md, @docs/FRAMEWORK_NOTES.md, and @docs/02-auth-users-and-rbac.md.

Implement sub-tasks 2.9 through 2.12 (shadcn components, TS DTOs, Zod schemas,
Auth pages, Settings/Profile + Security + ApiTokens pages, Admin/Users + Groups pages,
auth-aware AppShell sidebar, Vitest unit tests, and Playwright tests/e2e/auth.spec.ts).

Run:
  pnpm tsc --noEmit
  pnpm vitest run
  pnpm build
  pnpm playwright test tests/e2e/auth.spec.ts
  make test-unit && make test-integration
Finish by checking off every item in Step 02's Exit Criteria Checklist with real status.
```

---

### Prompt C2 — Execute Microstep 03 in 3 Focused Passes (Recommended)

Splitting Step 03 keeps PostgreSQL partitioning, PostGIS validation, RBAC scoping, and Inertia CRUD pages clean and easy to review:

#### Pass 1 — Migration `000003`, Pure Geo Core, Factories & Integration Tests (Sub-tasks 3.1–3.4)
```text
Read @AGENTS.md, @docs/FRAMEWORK_NOTES.md, @docs/02-auth-users-and-rbac.md, and
@docs/03-database-schema-and-models.md.

Implement ONLY sub-tasks 3.1 through 3.4:
- 000003_fleet_domain_schema.{up,down}.sql (including monthly partition helper + default partition)
- internal/geo/ validation, geodesic math, unit conversions, and GeoJSON geofence parser
- app/models/ fleet domain structs and typed enums
- database/factories/fleet_factory.go (for test suites)
- Unit tests (internal/geo/geo_test.go) and DB integration tests (tests/integration/fleet_db_test.go)

Do NOT create HTTP controllers or React pages yet.
Verify migrations apply cleanly up -> down -> up against postgres_test, and run:
  go test -race -count=1 ./internal/geo/...
  go test -tags=integration -race -count=1 ./tests/integration/...
Report exact changed files and test results.
```

#### Pass 2 — Fleet RBAC, Repositories, Services, Seeder, REST API & Feature Tests (Sub-tasks 3.5–3.8)
```text
Continue Step 03 using @AGENTS.md, @docs/FRAMEWORK_NOTES.md, and @docs/03-database-schema-and-models.md.

Implement sub-tasks 3.5 through 3.8:
- Extend app/policies/ with fleet permissions + device/geofence/driver visibility scopes
- Implement parameterized repositories in app/repositories/ (including cursor pagination & monotonic upsert for device_latest_positions)
- Implement services in app/services/ (transactional tenant & assignment checks)
- Implement database/seeders/fleet_seeder.go (idempotent dev sample fleet)
- Wire /api/v1 REST + Inertia GET/POST/PUT/DELETE routes and controllers
- Write and run tests/feature/fleet_crud_test.go (including cross-org 404 & viewer 403 checks)

Do NOT implement TCP GPS ingestion (Step 04), pipeline workers (Step 06), or MapLibre UI (Step 08).
Run all Go unit, integration, and feature tests with -race. Report exact results.
```

#### Pass 3 — Inertia Fleet CRUD Pages, Vitest & Playwright E2E (Sub-tasks 3.9–3.12)
```text
Finish Step 03 using @AGENTS.md, @docs/FRAMEWORK_NOTES.md, and @docs/03-database-schema-and-models.md.

Implement sub-tasks 3.9 through 3.12:
- Shared TS DTOs, unit formatters (resources/js/lib/units.ts), and Zod validation schemas
- Inertia CRUD pages: Devices/Index, Geofences/Index, Drivers/Index, Maintenances/Index, Events/Index
  (keep GeoJSON/coordinate modal clean — MapLibre draw tool attaches in Step 08)
- Update AppShell navigation links for active Step 03 sections
- Write Vitest unit tests and Playwright tests/e2e/fleet_crud.spec.ts

Run:
  pnpm tsc --noEmit
  pnpm vitest run
  pnpm build
  pnpm playwright test tests/e2e/fleet_crud.spec.ts
  make test-unit && make test-integration
Finish by checking off every item in Step 03's Exit Criteria Checklist with real status.
```

---

### Prompt C3 — Execute Microstep 04 in 3 Focused Passes (Recommended)

Splitting Step 04 keeps protocol contracts, session/cache state, and concurrent socket listeners cleanly isolated and thoroughly race-tested:

#### Pass 1 — Config, Protocol Contracts, Registry & Frame Helpers (Sub-tasks 4.1–4.3)
```text
Read @AGENTS.md, @docs/FRAMEWORK_NOTES.md, @docs/03-database-schema-and-models.md, and
@docs/04-gps-ingestion-engine.md.

Implement ONLY sub-tasks 4.1 through 4.3:
- Extend internal/config/config.go + .env.example with Step 04 ingestion fields & validation
- Install golang.org/x/time/rate (only if approved; or verify go.mod)
- Implement internal/tracking/protocol/types.go, registry.go, and frames.go
- Write unit tests for config additions, protocol registry, and all reusable FrameDecoders

Do NOT implement real GPS protocols (OsmAnd/GT06/Teltonika/H02 belong in Step 05),
TCP/UDP listeners yet, or pipeline DB writers (Step 06).
Run:
  go test -race -count=1 ./internal/config/... ./internal/tracking/protocol/...
Report exact changed files and test results.
```

#### Pass 2 — Session Manager, Device Cache, Unknown Recorder, Sink & Metrics (Sub-tasks 4.4–4.7)
```text
Continue Step 04 using @AGENTS.md, @docs/FRAMEWORK_NOTES.md, and @docs/04-gps-ingestion-engine.md.

Implement sub-tasks 4.4 through 4.7:
- internal/tracking/session/ (ConnSession, SessionManager with compare-and-delete reconnect
  takeover, CachedDeviceResolver L1+Redis+Postgres with negative cache & Pub/Sub invalidation,
  and UnknownDeviceRecorder batched upserter)
- Hook DeviceService mutations (create/update/delete/disable/unique_id change) to publish
  invalidation events
- internal/tracking/server/queue.go (PositionSink, BufferedSink, LogSink)
- internal/tracking/server/metrics.go (atomic counters & snapshot DTO)
- Unit tests + tests/integration/ingest_session_test.go against postgres_test & redis

Run:
  go test -race -count=1 ./internal/tracking/...
  go test -tags=integration -race -count=1 ./tests/integration/...
Report exact changed files and test results.
```

#### Pass 3 — TCP/UDP/HTTP Listeners, Limiter, Bootstrap, Status API & Stress Tests (Sub-tasks 4.8–4.11)
```text
Finish Step 04 using @AGENTS.md, @docs/FRAMEWORK_NOTES.md, and @docs/04-gps-ingestion-engine.md.

Implement sub-tasks 4.8 through 4.11:
- internal/tracking/server/limiter.go (global sem, per-IP conn cap, token bucket + TTL sweep)
- internal/tracking/server/tcp.go, udp.go, http.go, manager.go
- Wire cmd/server role matrix (all | ingest | web | worker), graceful shutdown drain,
  and /health/ready ingest check
- Add GET /api/v1/ingest/status (owner/admin only) + feature test
- Build test-only linejson/echo protocol inside *_test.go and run ALL socket stress,
  fragmented-frame, oversized-frame, reconnect-race, concurrent-command-write, UDP burst,
  HTTP 413/503/XFF-spoof, goroutine-leak, and graceful-drain tests under -race

Run:
  gofmt -l .
  go vet ./...
  go test -race -count=1 ./internal/... ./app/... ./tests/feature/...
  go test -tags=integration -race -count=1 ./tests/integration/...
Finish by checking off every item in Step 04's Exit Criteria Checklist with real status.
```

---

### Prompt C4 — Execute Microstep 05 in 3 Focused Passes (Recommended)

Splitting Step 05 keeps CRC/binary math exact, prevents decoder cross-contamination, and ensures every protocol has verified fixtures and fuzz coverage:

#### Pass 1 — Shared Binary Helpers, OsmAnd HTTP & GT06 TCP Decoders (Sub-tasks 5.1–5.4)
```text
Read @AGENTS.md, @docs/FRAMEWORK_NOTES.md, @docs/04-gps-ingestion-engine.md, and
@docs/05-protocol-decoders-and-fuzz-testing.md.

Implement ONLY sub-tasks 5.1 through 5.4:
- Config additions for Step 05 (OSMAND_SHARED_SECRET, OSMAND_REQUIRE_SECRET, GT06_TZ_OFFSET, H02_ACK_ENABLED, INGEST_PROTOCOLS update)
- internal/tracking/protocol/binutil/ (CRC-16/X-25 ITU, CRC-16/IBM, safe BCD decoder, timestamp validator, attribute sanitizer)
- internal/tracking/protocol/osmand/ (HTTP query/form + JSON format, knots vs m/s conversion, secret check, EnqueueFirst)
- internal/tracking/protocol/gt06/ (0x7878/0x7979 framing, 0x01/0x12/0x13/0x16/0x22/0xA0, CRC-ITU verify, EncodeCommand hook)
- Exact hex fixtures in tests/fixtures/packets/, unit tests, and FuzzGT06* / FuzzOsmAnd* targets

Do NOT implement Teltonika, H02, cmd/simulator, or Step 06 DB pipeline writes yet.
Run:
  go test -race -count=1 ./internal/config/... ./internal/tracking/protocol/binutil/... ./internal/tracking/protocol/osmand/... ./internal/tracking/protocol/gt06/...
  go test -fuzz=FuzzGT06FrameDecoder -fuzztime=5s ./internal/tracking/protocol/gt06/...
  go test -fuzz=FuzzGT06Decode -fuzztime=5s ./internal/tracking/protocol/gt06/...
Report exact changed files and test results.
```

#### Pass 2 — Teltonika Codec 8 / 8E & H02 TCP/UDP Decoders (Sub-tasks 5.5–5.7)
```text
Continue Step 05 using @AGENTS.md, @docs/FRAMEWORK_NOTES.md, and
@docs/05-protocol-decoders-and-fuzz-testing.md.

Implement sub-tasks 5.5 through 5.7:
- internal/tracking/protocol/teltonika/ (per-connection stateful IMEI handshake + Codec 8 / 8E frame & AVL decoder, CRC-16/IBM, IO ID normalization, EnqueueFirst 4B ACK, Codec 12 EncodeCommand hook)
- internal/tracking/protocol/h02/ (ASCII *...# + binary 32B '$' frame/decoder, DDMM.MMMM/DDDMM.MMMM conversion, knots->kph, TCP 'h02' & UDP 'h02-udp' sharing :5013)
- Hex fixtures in tests/fixtures/packets/, unit tests, and FuzzTeltonika* / FuzzH02* targets

Run:
  go test -race -count=1 ./internal/tracking/protocol/teltonika/... ./internal/tracking/protocol/h02/...
  go test -fuzz=FuzzTeltonikaDecode -fuzztime=5s ./internal/tracking/protocol/teltonika/...
  go test -fuzz=FuzzH02Decode -fuzztime=5s ./internal/tracking/protocol/h02/...
Report exact changed files and test results.
```

#### Pass 3 — Registry Wiring, `cmd/simulator`, E2E Integration & CI Fuzz (Sub-tasks 5.8–5.11)
```text
Finish Step 05 using @AGENTS.md, @docs/FRAMEWORK_NOTES.md, and
@docs/05-protocol-decoders-and-fuzz-testing.md.

Implement sub-tasks 5.8 through 5.11:
- Register osmand, gt06, teltonika, h02, and h02-udp inside internal/tracking/protocol/register/ (called by cmd/server)
- Implement cmd/simulator CLI supporting osmand, gt06, teltonika, h02, h02-udp with route generation & latency summary
- Write tests/integration/protocols_e2e_test.go (real TCP/UDP/HTTP listeners + CachedDeviceResolver + Postgres/Redis + unknown_devices verification)
- Update Makefile `test-fuzz` target and add fuzz smoke job to .github/workflows/ci.yml

Run:
  gofmt -l .
  go vet ./...
  go test -race -count=1 ./internal/... ./cmd/simulator/...
  go test -tags=integration -race -count=1 ./tests/integration/...
  make test-fuzz
Finish by checking off every item in Step 05's Exit Criteria Checklist with real status.
```


---

### Prompts C5–C9 — Microsteps 06 through 10 (Managed by Antigravity)

- **Prompt C5 (Step 06 — Pipeline):** Implement `internal/tracking/pipeline/`, `app/repositories/position_batch_repo.go`, `geofence_eval_repo.go`, Redis Streams bridge, `internal/geo/geohash.go` + `nominatim.go`, partition maintenance, and `GET /api/v1/pipeline/status`. Run `-race` unit, integration, and 10k-position load tests.
- **Prompt C6 (Step 07 — Events & Alerts):** Add migration `000004`, rule engine, offline sweeper, Redis cooldowns, Mailpit/SMTP mailer, SSRF-safe HMAC webhooks, and `Alerts/Index.tsx` + event ack tests.
- **Prompt C7 (Step 08 — Live Map UI):** Implement Reverb RBAC-scoped broadcaster, `/api/v1/map/bootstrap`, MapLibre GL `Map/Index.tsx`, interactive geofence drawing, and Playwright `live_map.spec.ts`.
- **Prompt C8 (Step 09 — Reports & Commands):** Implement route/trips/stops/summary calculators, CSV/XLSX exports, animated route replay scrubber, cross-node command dispatcher + expiry sweeper, and `Reports/Index.tsx` / `Commands/Index.tsx`.
- **Prompt C9 (Step 10 — Prod & CI):** Add Prometheus `/metrics`, prod `APP_ROLE` manifests, backup/restore scripts, `govulncheck` + `make test-fuzz` CI matrix, and final `AGENTS.md` audit.
---

### Prompt D — Generic Recovery Prompt (When Tests or Builds Fail)

```text
Do NOT edit unrelated files or weaken/skip tests.
Diagnose the exact root cause of the failure below using the existing stack trace and
@docs/FRAMEWORK_NOTES.md:

<PASTE ERROR OUTPUT>

Propose a minimal fix, apply it, and re-run only the failing test first, then the full
relevant suite for the current microstep. Show exact command outputs.
```

### Prompt E — End-of-Microstep Audit Prompt (Run Before `git commit`)

```text
Review our current `git status` and `git diff` against @AGENTS.md and the Exit Criteria
Checklist in @docs/<CURRENT_STEP_FILE>.md.

Check specifically for:
1. Any SQL string concatenation or missing organization_id scope.
2. Any plaintext tokens, hardcoded secrets, or unhashed reset codes.
3. Any `internal/` file importing HTTP/Inertia packages.
4. Any code belonging to a future microstep that shouldn't exist yet.
5. Missing tests, skipped tests, or unhandled errors.

Report findings by severity (blocker / warning / nit) without modifying files unless asked.
```

---

## 4. Antigravity IDE Tips for Maximum Reliability

- **Approve terminal commands selectively:** Let the agent run `go test`, `pnpm`, `docker compose ps/exec`, and `git diff`, but always review destructive DB commands (`DROP`, `down -v`) and any `go get` adding unapproved dependencies.
- **Keep `FRAMEWORK_NOTES.md` current:** Every time you upgrade `laravel/go`, re-run Prompt A so docs stay truthful.
- **Use small checkpoints:** Commit after each passing pass (`feat(auth): schema, crypto, and RBAC policies`, `feat(auth): API, middleware, and feature tests`, `feat(auth): Inertia UI and E2E tests`). That makes rollbacks instant if an agent pass veers off track.
- **Track deviations in PRs:** If `laravel/go` handles sessions or Reverb slightly differently from the blueprint, document the adapter in `FRAMEWORK_NOTES.md` so future microsteps (03–10) plug straight into your real APIs.
