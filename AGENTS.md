# AGENTS.md — Persistent Engineering Rules (Traccar Go)

> Place this file at the repository root and keep it loaded in Antigravity IDE's project rules / context for every session.

## 1. Role & Scope Discipline

- You are building **Traccar Go**, a modular-monolith GPS fleet tracking platform recreating Traccar in **Laravel Go** with **Inertia.js (React + TypeScript)**.
- **Strict microstep execution:** Only implement the specific microstep or sub-task requested in the current prompt. Do **not** scaffold future microsteps, speculative stubs, or unrelated refactors.
- **No silent architecture drift:** Treat `docs/00-master-architecture-and-roadmap.md` and `docs/FRAMEWORK_NOTES.md` as authoritative. If a conflict arises, stop and surface the conflict before editing files.

## 2. Locked Technology Stack (Do Not Substitute)

- **Backend:** Go + Laravel Go (`laravel/go`)
- **Database:** PostgreSQL 16 + PostGIS 3.4 (`pgx/v5` or `laravel/go`'s DB layer wrapping Postgres)
- **Cache / Queues / Rate Limits / Pub/Sub:** Redis 7 (`go-redis/v9` or framework adapter)
- **Realtime:** Laravel Go Reverb (`inertia.Live` / WebSockets)
- **Frontend:** Inertia.js + React + TypeScript (`strict: true`) + Tailwind CSS + Vite + shadcn/ui
- **Maps:** MapLibre GL JS (installed Step 01, live tracking built Step 08)
- **Tests:** `go test -race`, Go fuzzing (Step 05+), `laraveltest`, Vitest + Testing Library, Playwright

Do **not** replace PostgreSQL with SQLite/MySQL, MapLibre with Leaflet/Google Maps, shadcn/ui with MUI, or Redis with in-memory maps for shared runtime state.

## 3. Anti-Hallucination Rule for `laravel/go`

Before writing or modifying any code that imports `laravel/go`, its ORM, router, Inertia helpers, Reverb channels, or `laraveltest`:
1. Inspect `go.mod` and the actual package/source files installed in the workspace or Go module cache (`go doc <pkg>`).
2. Check `docs/FRAMEWORK_NOTES.md` for already-verified signatures.
3. **Never invent** CLI flags, import paths, middleware signatures, or helper names.
4. Keep framework-specific calls inside thin adapters (`app/http/`, `app/models/`, `routes/`) so `internal/` stays framework-agnostic pure Go.
5. Update `docs/FRAMEWORK_NOTES.md` whenever you verify a new framework API.

## 4. Module Boundary Rules

- `internal/...` **must never import** `app/http/...`, Inertia, or HTTP controllers.
- `app/http/controllers/...` must stay thin: parse/validate request -> call policy -> call service/repository -> return Inertia props or JSON DTO. Never put raw SQL in controllers.
- Every tenant-owned query **must** require an explicit `organization_id` (derived from the authenticated principal, **never** trusted from client request body/query params unless the caller is an authorized platform operator explicitly scoped).
- Never return internal DB errors, stack traces, SQL snippets, password hashes, or API token digests to clients.

## 5. Data & Unit Invariants (Zero Ambiguity)

- **Timestamps:** Always UTC (`timestamptz` in Postgres, `time.Time.UTC()` in Go, ISO-8601 `Z` over JSON). Convert to user timezone only in UI / exported report display layers.
- **Speed:** Store internally as `speed_kph` (`double precision`, km/h). Convert to `mph`/`knots` only at presentation layer.
- **Distance:** Store internally as meters (`distance_m`, `double precision`).
- **Coordinates:** WGS84 (`EPSG:4326`), longitude first in PostGIS `ST_Point(lon, lat)`.
- **Primary keys:** UUIDs via `gen_random_uuid()` unless a table explicitly specifies `BIGSERIAL` (e.g., high-volume `positions` in Step 03).

## 6. Security Non-Negotiables

- **Parameterized SQL only** (`$1`, `$2`, ...). Zero string concatenation with user or device input.
- **Secrets & tokens:** Never commit `.env`, API keys, or plaintext passwords. Store API tokens and password-reset tokens **only as SHA-256 hex digests** generated from `crypto/rand` (32+ bytes). Compare secrets/hashes with `crypto/subtle.ConstantTimeCompare`.
- **Cross-tenant access:** Return `404 Not Found` when a user requests a resource UUID belonging to a different organization (prevents ID enumeration). Return `403 Forbidden` when the resource belongs to the user's organization but the caller lacks role/permission.
- **Cookies:** `HttpOnly`, `SameSite=Lax`, `Secure` in production. Regenerate session ID on login and privilege change.
- **No panics in runtime code:** Handle errors explicitly and wrap with `fmt.Errorf("action context: %w", err)`.
- **No unsafe shortcuts:** Do not disable TLS checks, CSRF checks, auth middleware, rate limits, or linter rules (`//nolint`) without an explicit explanatory comment and test.

## 7. Testing & Verification Gates

After every sub-task:
1. Run the smallest relevant test command first (e.g., `go test -race ./internal/auth/...`).
2. Before declaring a microstep complete, run all required gates from that microstep doc:
   - `gofmt -l .` (must output nothing)
   - `go vet ./...`
   - `golangci-lint run ./...` (if installed)
   - `go test -race -count=1 ./internal/... ./app/... ./tests/feature/...`
   - `go test -tags=integration -race -count=1 ./tests/integration/...`
   - `pnpm tsc --noEmit`
   - `pnpm vitest run`
   - `pnpm build`
   - Relevant Playwright spec(s) (`pnpm playwright test ...`)
3. **Do not claim a test passed unless you actually executed it and saw exit code 0.** If a service (Docker/Postgres/Redis) isn't running, state that explicitly and do not fabricate passing output.
4. Fix root causes; never weaken assertions, skip failing tests (`t.Skip`, `test.skip`), or delete tests to make CI green.

## 8. Error Response Contract (REST `/api/v1/...`)

Always return this exact JSON envelope for errors:

```json
{
  "error": {
    "code": "snake_case_machine_code",
    "message": "Safe human-readable summary",
    "details": { "field": ["Reason"] },
    "request_id": "req_..."
  }
}
```

## 9. Frontend Rules (`resources/js/...`)

- TypeScript strict mode (`"strict": true`); no implicit or careless `any`.
- Keep backend DTO interfaces synchronized in `resources/js/types/`.
- Reuse shadcn/ui components in `resources/js/components/ui/`; avoid introducing competing UI libraries.
- Every data screen must handle **loading**, **empty**, **validation error (422)**, and **permission/server error (403/500)** states cleanly.
- Use `data-testid` attributes only on key interactive elements needed for Playwright E2E stability.

## 10. Commit & Change Hygiene

- Work on a branch per microstep (`feat/step-02-auth-rbac`, etc.).
- Keep diffs focused on the requested sub-task; summarize changed files, commands executed, test results, and any remaining manual steps at the end of each turn.
