# 01 — Project Setup, Docker Stack & Base Testing Harness

## 1. Objective

Bootstrap a working, cleanly structured **Laravel Go** + **Inertia (React + TypeScript + Tailwind + shadcn/ui)** monorepo backed by **PostgreSQL 16 + PostGIS 3.4**, **Redis 7**, and **Mailpit**, with:
- Strict typed environment configuration
- Structured `slog` logging and graceful shutdown
- `/health/live` and `/health/ready` diagnostics
- Base Inertia shell & theme toggle
- `Makefile`, linter rules, GitHub Actions CI
- Passing **unit, integration, feature, Vitest, and Playwright smoke tests**

> **Framework API Verification Notice:** Because `laravel/go` evolves rapidly, double-check exact CLI scaffold flags (`laravel new --go`), ORM/DB connection helpers, and `laraveltest` assertion names against your installed `laravel/go` release README before committing. Where this doc uses framework wrappers, keep them inside small adapter functions (`app/http`, `internal/config`, `internal/health`) so upgrades remain painless.

---

## 2. Prerequisites & Version Targets

| Tool | Minimum Version | Check Command |
| :--- | :--- | :--- |
| Go | `1.23+` (match `laravel/go`'s `go.mod`) | `go version` |
| Node.js | `20 LTS` or `22 LTS` | `node -v` |
| pnpm (recommended) or npm | `pnpm 9+` | `pnpm -v` |
| Docker + Compose v2 | Docker `24+`, Compose `2.20+` | `docker compose version` |
| Laravel CLI *(if using installer)* | Latest supporting `--go` | `laravel --version` |
| `golangci-lint` *(optional local)* | `1.61+` | `golangci-lint --version` |
| `make` | GNU Make | `make --version` |

---

## 3. Step 1.1 — Scaffold the Laravel Go Project

```bash
# Option A: Official Laravel CLI (verify exact flags with `laravel new --help`)
laravel new traccar-go --go
cd traccar-go

# Option B: Manual template clone (if CLI flag differs in your environment)
# git clone https://github.com/laravel/go.git traccar-go
# cd traccar-go && rm -rf .git && git init
```

After scaffolding, inspect and record:
1. `go.mod` — note the Go version, `laravel/go` module path, DB driver, Redis driver, Reverb/WS package, and `laraveltest` package.
2. `package.json` — verify React 18/19, TypeScript, Inertia React adapter, Tailwind CSS, and Vite versions.
3. Default starter routes & health route so you extend rather than duplicate them.

Initialize Git and create the Step 01 branch:

```bash
git checkout -b feat/step-01-setup
mkdir -p docs
# Place README.md, 00-master-architecture-and-roadmap.md, and 01-project-setup-and-docker.md inside docs/
```

---

## 4. Step 1.2 — Create Base Directory Layout

Create the directories reserved for upcoming microsteps so module boundaries are explicit from day one (do **not** implement Steps 02–10 code yet):

```bash
mkdir -p \
  cmd/server \
  cmd/simulator \
  internal/config \
  internal/health \
  internal/observability \
  internal/tracking/{protocol/{osmand,gt06,teltonika,h02},server,session,pipeline,storage,alerts,commands} \
  internal/geo \
  internal/reports \
  docker/postgres \
  database/migrations \
  database/seeders \
  tests/{feature,integration,fixtures/packets,e2e} \
  resources/js/{components/{ui,layout,map,devices},hooks,lib,stores,types}
```

---

## 5. Step 1.3 — Install Core Dependencies

### Go Backend Dependencies

```bash
# PostgreSQL driver (if not already bundled by laravel/go)
go get github.com/jackc/pgx/v5

# Redis client (if not already bundled by laravel/go)
go get github.com/redis/go-redis/v9

# Assertions for clean Go tests
go get github.com/stretchr/testify
```

*(Defer `excelize`, Prometheus client, and geocoder helpers until the microsteps that actually use them so `go.mod` stays lean.)*

### Frontend & Test Dependencies

```bash
# Core UI helpers + icons + state + validation
pnpm add lucide-react clsx tailwind-merge zustand zod

# MapLibre GL JS (installed now so Vite/TS configs validate early; used heavily in Step 08)
pnpm add maplibre-gl

# Testing & linting
pnpm add -D vitest @testing-library/react @testing-library/jest-dom jsdom @playwright/test
npx playwright install chromium

# Initialize shadcn/ui (select New York / Neutral / CSS variables = yes)
pnpm dlx shadcn@latest init
pnpm dlx shadcn@latest add button card badge separator toast
```

---

## 6. Step 1.4 — Docker Compose Local Infrastructure

Create `docker/postgres/init.sql`:

```sql
-- Executed automatically once when the Postgres volume is first created
CREATE EXTENSION IF NOT EXISTS postgis;
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";
CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- Verify PostGIS is usable
DO $$
BEGIN
    RAISE NOTICE 'PostGIS version: %', PostGIS_Version();
END $$;
```

Create `docker-compose.yml`:

```yaml
name: traccar-go

services:
  postgres:
    image: postgis/postgis:16-3.4
    container_name: traccar_go_postgres
    restart: unless-stopped
    environment:
      POSTGRES_DB: ${DB_DATABASE:-traccar_go}
      POSTGRES_USER: ${DB_USERNAME:-traccar}
      POSTGRES_PASSWORD: ${DB_PASSWORD:-secret}
      TZ: UTC
    ports:
      - "${DB_PORT:-5432}:5432"
    volumes:
      - pgdata:/var/lib/postgresql/data
      - ./docker/postgres/init.sql:/docker-entrypoint-initdb.d/01-init.sql:ro
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U ${DB_USERNAME:-traccar} -d ${DB_DATABASE:-traccar_go}"]
      interval: 5s
      timeout: 5s
      retries: 10

  # Optional alternative for massive datasets (Step 10):
  # image: timescale/timescaledb-ha:pg16 (includes TimescaleDB + PostGIS)

  redis:
    image: redis:7-alpine
    container_name: traccar_go_redis
    restart: unless-stopped
    command: ["redis-server", "--appendonly", "yes"]
    ports:
      - "${REDIS_PORT:-6379}:6379"
    volumes:
      - redisdata:/data
    healthcheck:
      test: ["CMD", "redis-cli", "ping"]
      interval: 5s
      timeout: 3s
      retries: 10

  mailpit:
    image: axllent/mailpit:latest
    container_name: traccar_go_mailpit
    restart: unless-stopped
    ports:
      - "${MAIL_PORT:-1025}:1025"   # SMTP sink for alert tests (Step 07)
      - "${MAIL_UI_PORT:-8025}:8025" # Web UI
    healthcheck:
      test: ["CMD", "wget", "-qO-", "http://localhost:8025/api/v1/info"]
      interval: 10s
      timeout: 3s
      retries: 5

  # Dedicated isolated DB for integration/CI runs on host (avoids clobbering dev data)
  postgres_test:
    image: postgis/postgis:16-3.4
    profiles: ["test"]
    container_name: traccar_go_postgres_test
    environment:
      POSTGRES_DB: traccar_go_test
      POSTGRES_USER: traccar
      POSTGRES_PASSWORD: secret
      TZ: UTC
    ports:
      - "5433:5432"
    tmpfs:
      - /var/lib/postgresql/data
    volumes:
      - ./docker/postgres/init.sql:/docker-entrypoint-initdb.d/01-init.sql:ro
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U traccar -d traccar_go_test"]
      interval: 3s
      timeout: 3s
      retries: 10

volumes:
  pgdata:
  redisdata:
```

Verify containers come up healthy:

```bash
docker compose up -d
docker compose ps
docker exec traccar_go_postgres psql -U traccar -d traccar_go -c "SELECT PostGIS_Full_Version();"
docker exec traccar_go_redis redis-cli PING
```

---

## 7. Step 1.5 — Environment Configuration & Strict Go Loader

Create `.env.example` (copy to `.env` for local dev and add `.env` to `.gitignore`):

```dotenv
# Application
APP_NAME="Traccar Go"
APP_ENV=local
APP_DEBUG=true
APP_ROLE=all               # all | web | ingest | worker
APP_URL=http://localhost:8000
APP_HTTP_ADDR=:8000
APP_KEY=                   # Set 32-byte random base64 secret via startup generator
APP_SHUTDOWN_TIMEOUT=15s

# Logging
LOG_LEVEL=debug            # debug | info | warn | error
LOG_FORMAT=text            # text | json (always use json in production)

# PostgreSQL + PostGIS
DB_CONNECTION=postgres
DB_HOST=127.0.0.1
DB_PORT=5432
DB_DATABASE=traccar_go
DB_USERNAME=traccar
DB_PASSWORD=secret
DB_SSLMODE=disable
DB_MAX_OPEN_CONNS=25
DB_MAX_IDLE_CONNS=5

# Redis
REDIS_HOST=127.0.0.1
REDIS_PORT=6379
REDIS_PASSWORD=
REDIS_DB=0

# Reverb / WebSockets (adapt variable names if your laravel/go starter differs)
REVERB_HOST=127.0.0.1
REVERB_PORT=8080
REVERB_SCHEME=http
REVERB_APP_ID=traccar-local
REVERB_APP_KEY=local-key
REVERB_APP_SECRET=local-secret

# Maps & Geocoding
MAP_STYLE_URL=https://demotiles.maplibre.org/style.json
GEOCODER_ENABLED=false
GEOCODER_PROVIDER=nominatim
GEOCODER_URL=https://nominatim.openstreetmap.org/reverse
GEOCODER_CACHE_TTL=720h
GEOCODER_USER_AGENT="TraccarGo/0.1 (admin@example.com)"

# GPS Ingestion Engine (activated in Steps 04–05)
INGEST_ENABLED=false
INGEST_MAX_FRAME_BYTES=16384
INGEST_READ_TIMEOUT=5m
INGEST_MAX_CONNECTIONS=10000
INGEST_OSMAND_PORT=5055
INGEST_GT06_PORT=5023
INGEST_TELTONIKA_PORT=5027
INGEST_H02_PORT=5013

# Mail (Mailpit locally)
MAIL_HOST=127.0.0.1
MAIL_PORT=1025
MAIL_FROM_ADDRESS=alerts@traccar-go.local
MAIL_FROM_NAME="Traccar Go Alerts"
```

Create `internal/config/config.go` — zero external dependencies, strict startup validation:

```go
package config

import (
	"fmt"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	AppName         string
	Env             string
	Debug           bool
	Role            string
	HTTPAddr        string
	ShutdownTimeout time.Duration

	LogLevel  string
	LogFormat string

	DBHost         string
	DBPort         int
	DBName         string
	DBUser         string
	DBPassword     string
	DBSSLMode      string
	DBMaxOpenConns int
	DBMaxIdleConns int

	RedisHost     string
	RedisPort     int
	RedisPassword string
	RedisDB       int

	MapStyleURL     string
	GeocoderEnabled bool
	GeocoderURL     string

	IngestEnabled        bool
	IngestMaxFrameBytes  int
	IngestReadTimeout    time.Duration
	IngestMaxConnections int
	OsmAndPort           int
	GT06Port             int
	TeltonikaPort        int
	H02Port              int
}

func Load() (*Config, error) {
	cfg := &Config{
		AppName:         getEnv("APP_NAME", "Traccar Go"),
		Env:             getEnv("APP_ENV", "local"),
		Debug:           getBool("APP_DEBUG", false),
		Role:            getEnv("APP_ROLE", "all"),
		HTTPAddr:        getEnv("APP_HTTP_ADDR", ":8000"),
		ShutdownTimeout: getDuration("APP_SHUTDOWN_TIMEOUT", 15*time.Second),

		LogLevel:  strings.ToLower(getEnv("LOG_LEVEL", "info")),
		LogFormat: strings.ToLower(getEnv("LOG_FORMAT", "json")),

		DBHost:         getEnv("DB_HOST", "127.0.0.1"),
		DBPort:         getInt("DB_PORT", 5432),
		DBName:         getEnv("DB_DATABASE", "traccar_go"),
		DBUser:         getEnv("DB_USERNAME", "traccar"),
		DBPassword:     getEnv("DB_PASSWORD", ""),
		DBSSLMode:      getEnv("DB_SSLMODE", "disable"),
		DBMaxOpenConns: getInt("DB_MAX_OPEN_CONNS", 25),
		DBMaxIdleConns: getInt("DB_MAX_IDLE_CONNS", 5),

		RedisHost:     getEnv("REDIS_HOST", "127.0.0.1"),
		RedisPort:     getInt("REDIS_PORT", 6379),
		RedisPassword: getEnv("REDIS_PASSWORD", ""),
		RedisDB:       getInt("REDIS_DB", 0),

		MapStyleURL:     getEnv("MAP_STYLE_URL", "https://demotiles.maplibre.org/style.json"),
		GeocoderEnabled: getBool("GEOCODER_ENABLED", false),
		GeocoderURL:     getEnv("GEOCODER_URL", ""),

		IngestEnabled:        getBool("INGEST_ENABLED", false),
		IngestMaxFrameBytes:  getInt("INGEST_MAX_FRAME_BYTES", 16384),
		IngestReadTimeout:    getDuration("INGEST_READ_TIMEOUT", 5*time.Minute),
		IngestMaxConnections: getInt("INGEST_MAX_CONNECTIONS", 10000),
		OsmAndPort:           getInt("INGEST_OSMAND_PORT", 5055),
		GT06Port:             getInt("INGEST_GT06_PORT", 5023),
		TeltonikaPort:        getInt("INGEST_TELTONIKA_PORT", 5027),
		H02Port:              getInt("INGEST_H02_PORT", 5013),
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *Config) Validate() error {
	validRoles := []string{"all", "web", "ingest", "worker"}
	if !slices.Contains(validRoles, c.Role) {
		return fmt.Errorf("invalid APP_ROLE %q: must be one of %v", c.Role, validRoles)
	}

	validLogLevels := []string{"debug", "info", "warn", "error"}
	if !slices.Contains(validLogLevels, c.LogLevel) {
		return fmt.Errorf("invalid LOG_LEVEL %q: must be one of %v", c.LogLevel, validLogLevels)
	}

	validLogFormats := []string{"text", "json"}
	if !slices.Contains(validLogFormats, c.LogFormat) {
		return fmt.Errorf("invalid LOG_FORMAT %q: must be one of %v", c.LogFormat, validLogFormats)
	}

	if c.DBPort < 1 || c.DBPort > 65535 {
		return fmt.Errorf("invalid DB_PORT %d", c.DBPort)
	}
	if c.DBName == "" || c.DBUser == "" {
		return fmt.Errorf("DB_DATABASE and DB_USERNAME are required")
	}
	if c.Env == "production" && c.Debug {
		return fmt.Errorf("APP_DEBUG must be false when APP_ENV=production")
	}
	if c.Env == "production" && c.DBPassword == "" {
		return fmt.Errorf("DB_PASSWORD is required when APP_ENV=production")
	}
	if c.RedisPort < 1 || c.RedisPort > 65535 {
		return fmt.Errorf("invalid REDIS_PORT %d", c.RedisPort)
	}
	if c.IngestMaxFrameBytes < 256 || c.IngestMaxFrameBytes > 1048576 {
		return fmt.Errorf("INGEST_MAX_FRAME_BYTES out of safe range (256..1048576): %d", c.IngestMaxFrameBytes)
	}
	if c.IngestEnabled {
		ports := map[string]int{
			"INGEST_OSMAND_PORT":    c.OsmAndPort,
			"INGEST_GT06_PORT":      c.GT06Port,
			"INGEST_TELTONIKA_PORT": c.TeltonikaPort,
			"INGEST_H02_PORT":       c.H02Port,
		}
		seen := map[int]string{}
		for name, p := range ports {
			if p < 1 || p > 65535 {
				return fmt.Errorf("invalid %s: %d", name, p)
			}
			if prev, exists := seen[p]; exists {
				return fmt.Errorf("port collision: %s and %s both use %d", prev, name, p)
			}
			seen[p] = name
		}
	}
	if c.GeocoderEnabled {
		u, err := url.Parse(c.GeocoderURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("invalid GEOCODER_URL %q", c.GeocoderURL)
		}
	}
	return nil
}

func (c *Config) PostgresDSN() string {
	u := &url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(c.DBUser, c.DBPassword),
		Host:   fmt.Sprintf("%s:%d", c.DBHost, c.DBPort),
		Path:   c.DBName,
	}
	q := u.Query()
	q.Set("sslmode", c.DBSSLMode)
	q.Set("timezone", "UTC")
	u.RawQuery = q.Encode()
	return u.String()
}

func (c *Config) RedisAddr() string {
	return fmt.Sprintf("%s:%d", c.RedisHost, c.RedisPort)
}

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
		return v
	}
	return fallback
}

func getInt(key string, fallback int) int {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return fallback
	}
	return n
}

func getBool(key string, fallback bool) bool {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback
	}
	b, err := strconv.ParseBool(strings.TrimSpace(v))
	if err != nil {
		return fallback
	}
	return b
}

func getDuration(key string, fallback time.Duration) time.Duration {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback
	}
	d, err := time.ParseDuration(strings.TrimSpace(v))
	if err != nil {
		return fallback
	}
	return d
}
```

---

## 8. Step 1.6 — Structured Logging, Health Checks & Graceful Shutdown

### `internal/observability/logger.go`

```go
package observability

import (
	"log/slog"
	"os"
)

func NewLogger(levelStr, format string) *slog.Logger {
	var level slog.Level
	switch levelStr {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	default:
		level = slog.LevelInfo
	}

	opts := &slog.HandlerOptions{Level: level}
	var handler slog.Handler
	if format == "text" {
		handler = slog.NewTextHandler(os.Stdout, opts)
	} else {
		handler = slog.NewJSONHandler(os.Stdout, opts)
	}
	return slog.New(handler)
}
```

### `internal/health/health.go`

Dependency-injected checker so unit/feature tests can test healthy and degraded states without real network failure hacks:

```go
package health

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

type CheckFunc func(ctx context.Context) error

type CheckResult struct {
	Status    string `json:"status"`
	LatencyMS int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

type Report struct {
	Status    string                 `json:"status"`
	Timestamp string                 `json:"timestamp"`
	Checks    map[string]CheckResult `json:"checks,omitempty"`
}

type Checker struct {
	timeout time.Duration
	checks  map[string]CheckFunc
}

func NewChecker(timeout time.Duration, checks map[string]CheckFunc) *Checker {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	return &Checker{timeout: timeout, checks: checks}
}

func (c *Checker) LiveHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, Report{
			Status:    "ok",
			Timestamp: time.Now().UTC().Format(time.RFC3339),
		})
	}
}

func (c *Checker) ReadyHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), c.timeout)
		defer cancel()

		results := make(map[string]CheckResult, len(c.checks))
		var mu sync.Mutex
		var wg sync.WaitGroup
		healthy := true

		for name, fn := range c.checks {
			wg.Add(1)
			go func(name string, fn CheckFunc) {
				defer wg.Done()
				start := time.Now()
				err := fn(ctx)
				res := CheckResult{
					Status:    "ok",
					LatencyMS: time.Since(start).Milliseconds(),
				}
				if err != nil {
					res.Status = "fail"
					res.Error = err.Error()
				}
				mu.Lock()
				results[name] = res
				if err != nil {
					healthy = false
				}
				mu.Unlock()
			}(name, fn)
		}
		wg.Wait()

		status := "ok"
		code := http.StatusOK
		if !healthy {
			status = "degraded"
			code = http.StatusServiceUnavailable
		}

		writeJSON(w, code, Report{
			Status:    status,
			Timestamp: time.Now().UTC().Format(time.RFC3339),
			Checks:    results,
		})
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
```

Wire two readiness checks in your application bootstrap:
- `postgres`: runs `SELECT PostGIS_Version();` (proves both TCP connectivity **and** PostGIS availability).
- `redis`: runs `rdb.Ping(ctx).Err()`.

Register routes:
- `GET /health/live` -> `checker.LiveHandler()`
- `GET /health/ready` -> `checker.ReadyHandler()`

### Graceful Shutdown Pattern (`signal.NotifyContext`)

Ensure your HTTP entrypoint (and future ingestion engine in Step 04) shuts down cleanly on `SIGINT`/`SIGTERM`:

```go
ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
defer stop()

// Start HTTP server (and later ingestion listeners + queue workers)
// ...

<-ctx.Done()
logger.Info("shutdown signal received", "timeout", cfg.ShutdownTimeout.String())

shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
defer cancel()
// 1. Stop accepting new tracker packets & HTTP requests
// 2. Drain buffered positions to Postgres (Step 06)
// 3. Close Redis & Postgres pools
```

---

## 9. Step 1.7 — Base Inertia + React + Tailwind + shadcn/ui Shell

Create these foundational frontend files inside `resources/js/`:

1. **`resources/js/types/index.ts`** — Shared DTO contract:
   ```ts
   export interface HealthCheckResult {
     status: 'ok' | 'fail';
     latency_ms: number;
     error?: string;
   }

   export interface AppSharedProps {
     appName: string;
     mapStyleUrl: string;
     version: string;
   }
   ```
2. **`resources/js/components/layout/AppShell.tsx`** — Responsive header + collapsible left navigation slot (`Live Map`, `Devices`, `Geofences`, `Reports`, `Settings` — disabled/stubbed cleanly until their microsteps land) + dark/light theme toggle persisted to `localStorage`.
3. **`resources/js/pages/Welcome.tsx`** (or replace starter Home page) — Minimal smoke page displaying:
   - App name (`Traccar Go`) from Inertia shared props
   - Live client-side fetch badge calling `/health/ready` and rendering `postgres` + `redis` check status
   - Clean empty placeholder card showing where MapLibre GL live tracking will mount in Step 08.
4. **Error Boundary** (`resources/js/components/layout/ErrorBoundary.tsx`) wrapping the Inertia root render so unexpected map/WebGL runtime errors degrade cleanly instead of blank-screening the app.

Confirm `tsconfig.json` enforces `"strict": true` and maps `@/*` -> `./resources/js/*`.

---

## 10. Step 1.8 — `Makefile`

Create `Makefile` in the repo root:

```makefile
.PHONY: up down logs dev test test-unit test-integration test-fuzz test-fe test-e2e lint fmt typecheck build ci

up:
	docker compose up -d

down:
	docker compose down

logs:
	docker compose logs -f

dev:
	go run ./cmd/server --role=all

test-unit:
	go test -race -count=1 ./internal/... ./app/...

test-integration:
	docker compose --profile test up -d postgres_test redis
	TEST_DB_DSN="postgres://traccar:secret@127.0.0.1:5433/traccar_go_test?sslmode=disable&timezone=UTC" \
	TEST_REDIS_ADDR="127.0.0.1:6379" \
	go test -tags=integration -race -count=1 ./tests/integration/...

test-fuzz:
	@echo "Protocol fuzz targets activate in Step 05."

test-fe:
	pnpm vitest run

test-e2e:
	pnpm playwright test

test: test-unit test-fe

typecheck:
	pnpm tsc --noEmit

lint:
	golangci-lint run ./...

fmt:
	gofmt -w .

build:
	pnpm build
	go build -o bin/traccar-go ./cmd/server

ci: fmt lint typecheck test-unit test-fe build
```

---

## 11. Step 1.9 — Microstep 1 Automated Testing Suite

### 11.1 Config Unit Tests (`internal/config/config_test.go`)

```go
package config_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"traccar-go/internal/config" // replace module path with your go.mod module
)

func TestLoad_DefaultsValid(t *testing.T) {
	t.Setenv("APP_ENV", "local")
	t.Setenv("DB_DATABASE", "traccar_go")
	t.Setenv("DB_USERNAME", "traccar")

	cfg, err := config.Load()
	require.NoError(t, err)
	assert.Equal(t, "all", cfg.Role)
	assert.Equal(t, 5432, cfg.DBPort)
	assert.Equal(t, 15*time.Second, cfg.ShutdownTimeout)
	assert.Contains(t, cfg.PostgresDSN(), "timezone=UTC")
}

func TestValidate_ProductionGuards(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*config.Config)
		wantErr string
	}{
		{
			name:    "rejects debug true in production",
			mutate:  func(c *config.Config) { c.Env = "production"; c.Debug = true; c.DBPassword = "pw" },
			wantErr: "APP_DEBUG must be false",
		},
		{
			name:    "rejects empty db password in production",
			mutate:  func(c *config.Config) { c.Env = "production"; c.Debug = false; c.DBPassword = "" },
			wantErr: "DB_PASSWORD is required",
		},
		{
			name:    "rejects invalid role",
			mutate:  func(c *config.Config) { c.Role = "invalid" },
			wantErr: "invalid APP_ROLE",
		},
		{
			name: "rejects ingest port collision",
			mutate: func(c *config.Config) {
				c.IngestEnabled = true
				c.GT06Port = 5055
				c.OsmAndPort = 5055
			},
			wantErr: "port collision",
		},
		{
			name:    "rejects malformed geocoder url",
			mutate:  func(c *config.Config) { c.GeocoderEnabled = true; c.GeocoderURL = "ftp://bad" },
			wantErr: "invalid GEOCODER_URL",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &config.Config{
				Env:                 "local",
				Role:                "all",
				LogLevel:            "info",
				LogFormat:           "json",
				DBPort:              5432,
				DBName:              "traccar_go",
				DBUser:              "traccar",
				RedisPort:           6379,
				IngestMaxFrameBytes: 16384,
				OsmAndPort:          5055,
				GT06Port:            5023,
				TeltonikaPort:       5027,
				H02Port:             5013,
			}
			tc.mutate(cfg)
			err := cfg.Validate()
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}
}
```

### 11.2 Health Handler Feature Tests (`tests/feature/health_test.go`)

```go
package feature_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"traccar-go/internal/health"
)

func TestHealthLive_ReturnsOK(t *testing.T) {
	checker := health.NewChecker(time.Second, nil)
	req := httptest.NewRequest(http.MethodGet, "/health/live", nil)
	rec := httptest.NewRecorder()

	checker.LiveHandler().ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)

	var body health.Report
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, "ok", body.Status)
}

func TestHealthReady_AllHealthy(t *testing.T) {
	checker := health.NewChecker(time.Second, map[string]health.CheckFunc{
		"postgres": func(context.Context) error { return nil },
		"redis":    func(context.Context) error { return nil },
	})
	req := httptest.NewRequest(http.MethodGet, "/health/ready", nil)
	rec := httptest.NewRecorder()

	checker.ReadyHandler().ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)

	var body health.Report
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, "ok", body.Status)
	assert.Equal(t, "ok", body.Checks["postgres"].Status)
	assert.Equal(t, "ok", body.Checks["redis"].Status)
}

func TestHealthReady_DependencyDownReturns503(t *testing.T) {
	checker := health.NewChecker(time.Second, map[string]health.CheckFunc{
		"postgres": func(context.Context) error { return nil },
		"redis":    func(context.Context) error { return errors.New("connection refused") },
	})
	req := httptest.NewRequest(http.MethodGet, "/health/ready", nil)
	rec := httptest.NewRecorder()

	checker.ReadyHandler().ServeHTTP(rec, req)
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)

	var body health.Report
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, "degraded", body.Status)
	assert.Equal(t, "fail", body.Checks["redis"].Status)
	assert.Contains(t, body.Checks["redis"].Error, "connection refused")
}
```

### 11.3 PostGIS & Redis Integration Tests (`tests/integration/infra_test.go`)

```go
//go:build integration

package integration_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPostgres_PostGISReady(t *testing.T) {
	dsn := os.Getenv("TEST_DB_DSN")
	require.NotEmpty(t, dsn, "TEST_DB_DSN must be set")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err)
	defer conn.Close(ctx)

	var version string
	err = conn.QueryRow(ctx, "SELECT PostGIS_Version()").Scan(&version)
	require.NoError(t, err)
	assert.NotEmpty(t, version)

	// Confirm spatial point-in-polygon works (geofence foundation for Step 06)
	var inside bool
	err = conn.QueryRow(ctx, `
		SELECT ST_Covers(
			ST_GeomFromText('POLYGON((80.20 13.00, 80.30 13.00, 80.30 13.10, 80.20 13.10, 80.20 13.00))', 4326),
			ST_SetSRID(ST_Point(80.25, 13.05), 4326)
		)
	`).Scan(&inside)
	require.NoError(t, err)
	assert.True(t, inside)
}

func TestRedis_RoundTripAndTTL(t *testing.T) {
	addr := os.Getenv("TEST_REDIS_ADDR")
	require.NotEmpty(t, addr, "TEST_REDIS_ADDR must be set")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	rdb := redis.NewClient(&redis.Options{Addr: addr})
	defer rdb.Close()

	require.NoError(t, rdb.Ping(ctx).Err())
	key := "traccar:test:ping"
	require.NoError(t, rdb.Set(ctx, key, "pong", 30*time.Second).Err())

	val, err := rdb.Get(ctx, key).Result()
	require.NoError(t, err)
	assert.Equal(t, "pong", val)
	_ = rdb.Del(ctx, key).Err()
}
```

*(Also add a starter `laraveltest` Inertia test checking `GET /` returns HTTP 200 and renders the `Welcome` Inertia component with `appName` and `mapStyleUrl` shared props, using your installed `laravel/go` test helper signature.)*

### 11.4 Playwright Smoke Test (`tests/e2e/smoke.spec.ts`)

```ts
import { expect, test } from '@playwright/test';

test('app loads cleanly and reports healthy dependencies', async ({ page }) => {
  const consoleErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });

  await page.goto('http://127.0.0.1:8000/');
  await expect(page.getByText('Traccar Go')).toBeVisible();
  await expect(page.getByTestId('health-status')).toContainText(/ok/i);
  expect(consoleErrors).toEqual([]);
});
```

---

## 12. Step 1.10 — Linting Config (`.golangci.yml`)

```yaml
run:
  timeout: 3m

linters:
  enable:
    - errcheck
    - govet
    - ineffassign
    - staticcheck
    - unused
    - misspell
    - gosec
    - revive

linters-settings:
  gosec:
    excludes:
      - G115 # review manually when decoding binary GPS protocols in Step 05

issues:
  exclude-use-default: false
```

---

## 13. Step 1.11 — GitHub Actions CI (`.github/workflows/ci.yml`)

```yaml
name: CI

on:
  push:
    branches: [main]
  pull_request:

jobs:
  backend:
    runs-on: ubuntu-latest
    services:
      postgres:
        image: postgis/postgis:16-3.4
        env:
          POSTGRES_DB: traccar_go_test
          POSTGRES_USER: traccar
          POSTGRES_PASSWORD: secret
        ports:
          - 5432:5432
        options: >-
          --health-cmd="pg_isready -U traccar -d traccar_go_test"
          --health-interval=5s --health-timeout=5s --health-retries=10
      redis:
        image: redis:7-alpine
        ports:
          - 6379:6379
        options: >-
          --health-cmd="redis-cli ping"
          --health-interval=5s --health-timeout=3s --health-retries=10
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version-file: go.mod
          cache: true
      - uses: golangci/golangci-lint-action@v6
      - name: Unit & feature tests
        run: go test -race -count=1 ./internal/... ./app/... ./tests/feature/...
      - name: Integration tests (PostGIS + Redis)
        env:
          TEST_DB_DSN: postgres://traccar:secret@127.0.0.1:5432/traccar_go_test?sslmode=disable&timezone=UTC
          TEST_REDIS_ADDR: 127.0.0.1:6379
        run: go test -tags=integration -race -count=1 ./tests/integration/...

  frontend:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: pnpm/action-setup@v4
        with:
          version: 9
      - uses: actions/setup-node@v4
        with:
          node-version: 22
          cache: pnpm
      - run: pnpm install --frozen-lockfile
      - run: pnpm tsc --noEmit
      - run: pnpm vitest run
      - run: pnpm build
```

---

## 14. Troubleshooting Playbook

| Symptom | Likely Cause | Fix |
| :--- | :--- | :--- |
| `extension "postgis" does not exist` | Used `postgres:16` instead of `postgis/postgis:16-3.4`, or reused an old volume | Switch image, then `docker compose down -v && docker compose up -d` |
| `port is already allocated` (`5432`, `6379`, `8000`) | Local host service running | Stop host service or override `DB_PORT` / `REDIS_PORT` in `.env` |
| `/health/ready` hangs then returns 503 | Wrong `DB_HOST` or firewall | Confirm `docker compose ps` shows `(healthy)` and test with `psql`/`redis-cli` |
| Blank Inertia page or missing CSS | Vite dev server not running or asset manifest stale | Run `pnpm dev` alongside Go server (or `pnpm build` for production bundle) |
| WebSocket / Reverb fails with CORS | Host/origin mismatch (`localhost` vs `127.0.0.1`) | Keep `APP_URL`, browser URL, and `REVERB_HOST` consistent |

---

## 15. Microstep 1 Exit Criteria Checklist

Complete every item before starting **Microstep 02 (`02-auth-users-and-rbac.md`)**:

- [ ] Repository initialized with base directory layout and `.gitignore` protecting `.env`
- [ ] `docker compose up -d` starts `postgres` (PostGIS verified), `redis`, and `mailpit` healthy
- [ ] `.env` copied from `.env.example` and validated by `internal/config`
- [ ] `GET /health/live` returns `200 OK`
- [ ] `GET /health/ready` returns `200 OK` when dependencies are up and `503` when Redis/Postgres stops
- [ ] Inertia root page renders React + Tailwind + shadcn/ui shell with dark mode toggle and zero console errors
- [ ] `make test-unit`, `make test-integration`, `make test-fe`, and `make typecheck` all pass green
- [ ] `tests/e2e/smoke.spec.ts` passes against the running local stack
- [ ] `.github/workflows/ci.yml` committed and passing on pull request
