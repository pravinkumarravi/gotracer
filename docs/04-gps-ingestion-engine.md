# 04 — Embedded GPS Ingestion Engine (TCP / UDP / HTTP)

## 1. Objective & Scope

Build the concurrent, fault-isolated, pluggable **GPS ingestion engine** embedded inside the Laravel Go binary — mirroring Traccar's Netty `ServerManager` / `TrackerServer` / `ConnectionManager` core using idiomatic Go networking, strict bounds checking, bounded backpressure, race-safe session management, cached device resolution, and clean shutdown draining.

At the end of Step 04, the entire wire-to-queue runtime path is **proven under `-race` load and fault tests** using a lightweight **test-only** framed protocol inside `*_test.go`, so Step 05 only needs to drop in the 4 real protocol decoders (**OsmAnd, GT06, Teltonika, H02**) without touching a single line of listener or session infrastructure.

### In Scope (Microstep 04)
- Extended ingestion configuration & strict validation in `internal/config/config.go`
- Pluggable protocol contracts (`Protocol`, `FrameDecoder`, `Decoder`, `SessionAccessor`, `RawPosition`, `DecodeResult`) & `Registry` in `internal/tracking/protocol/`
- Reusable framing helpers (`DelimiterFrameDecoder`, `LineFrameDecoder`, `LengthPrefixFrameDecoder`) ready for Step 05 binary/text protocols
- Race-safe `SessionManager` (`internal/tracking/session/`) with:
  - Per-connection `ConnSession` + mutex-serialized outbound writes (ACKs + Step 09 commands never interleave)
  - Compare-and-delete **reconnect takeover** (stale socket cleanup never evicts a newly connected socket!)
  - Logical UDP responder tuple tracking with idle reaping
- `CachedDeviceResolver`: **L1 in-memory TTL -> L2 Redis -> L3 PostgreSQL `devices`**, negative caching against unknown-IMEI floods, and **Redis Pub/Sub invalidation** wired to `DeviceService` mutations
- Non-blocking batched `UnknownDeviceRecorder` upserting into `unknown_devices` (Step 03 schema) with payload scrubbing & row caps
- Bounded `PositionSink` interface & `BufferedSink` (backpressure policies: `block_with_timeout` vs `drop_newest`) + `LogSink` dev adapter
- Connection protection limiter (`limiter.go`): global semaphore, per-IP active TCP cap, per-IP token-bucket connect rate limiter with TTL eviction
- Concurrent **TCP**, **UDP** (bounded worker pool), and **HTTP** (dedicated `net/http` device listener) servers orchestrated by `server.Manager`
- Atomic ingestion metrics snapshot (`internal/tracking/server/metrics.go`), `/health/ready` check, and admin-only `GET /api/v1/ingest/status`
- `APP_ROLE` (`all | web | ingest | worker`) wiring & ordered graceful shutdown drain in `cmd/server`
- Comprehensive unit, DB/Redis integration, HTTP feature, socket fragmentation, reconnect-race, DoS/limit, and goroutine-leak tests

### Explicitly Out of Scope (Deferred)
- Real protocol decoders: **OsmAnd, GT06, Teltonika, H02** and `cmd/simulator` (**Step 05**)
- Position filtering, dedup, Haversine distance/motion, PostGIS geofence intersection, reverse geocoding, and `positions` batch writer (**Step 06**)
- Event rules (`overspeed`, `online`/`offline` sweep job, SOS) and Email/Webhook notifications (**Step 07**)
- Reverb live map broadcasting & MapLibre UI (**Step 08**)
- Outbound command encoders, DB command queue polling, and ACK tracking (**Step 09** — Step 04 only provides the active socket `SendToDevice` transport hook!)
- Prometheus `/metrics` HTTP scraping endpoint & multi-node HA deploy manifests (**Step 10**)

### Boundary Reminder (`AGENTS.md`)
`internal/tracking/server/http.go` uses **only Go stdlib `net/http`** to accept HTTP tracker protocols (like OsmAnd/Traccar Client on `:5055`). It must **never** import `app/http/`, Inertia, session cookies, or CSRF middleware.

### Prerequisites
- Step 03 Exit Criteria 100% passing (`devices`, `unknown_devices`, `positions`, `device_latest_positions` migrated in Postgres+PostGIS; Redis healthy)
- `docs/FRAMEWORK_NOTES.md` up to date

---

## 2. Architecture & Packet Runtime Flow

```mermaid
flowchart TB
    subgraph Net["Network Layer (Device Ports)"]
        TCP["TCP Listener\n(e.g. :5023, :5027, :5013)"]
        UDP["UDP Listener\n(e.g. :5013 + Worker Pool)"]
        HTTP["HTTP Device Server\n(e.g. :5055 OsmAnd)"]
    end

    subgraph Guard["Ingress Guardrails"]
        LIM["Limiter\n(Global Sem + Per-IP Cap + Rate Bucket)"]
    end

    subgraph Core["Protocol & Session Core"]
        FD["FrameDecoder\n(Bounded Buffer + ExtractFrame)"]
        DEC["Protocol Decoder\n(Stateless/Session Parsing)"]
        SM["SessionManager\n(byID, byDeviceID, byUniqueID, writeMu)"]
        RES["CachedDeviceResolver\n(L1 TTL -> Redis -> Postgres + Neg Cache)"]
        UNK["UnknownDeviceRecorder\n(Buffered Batch Upsert -> unknown_devices)"]
    end

    subgraph Out["Downstream Boundary"]
        SINK["PositionSink / BufferedSink\n(Bounded chan, Drop/Block Policy)"]
        MET["Atomic Metrics Snapshot\n(/api/v1/ingest/status + Step 10 Prom)"]
        LOG["Step 04: LogSink\n(Step 06 plugs Pipeline Sink)"]
    end

    subgraph Web["Control Plane (Step 03/09)"]
        DEV["DeviceService Mutations\n(Redis Pub/Sub Invalidate)"]
        CMD["Step 09 Command Dispatcher\n(SendToDevice)"]
    end

    TCP & UDP & HTTP --> LIM
    LIM --> FD
    FD --> DEC
    DEC <--> SM
    SM <--> RES
    DEC -->|"unknown unique_id"| UNK
    DEC -->|"1..N RawPosition"| SINK
    SINK --> LOG
    SINK -->|"ACK gate (if enabled)"| SM
    DEV -.->|"traccar:device:invalidate"| RES
    CMD -.->|"active net.Conn write"| SM
    TCP & UDP & HTTP & SINK & SM --> MET
```

---

## 3. Traccar (Netty) to Laravel Go Ingestion Mapping

| Traccar (Java / Netty) | Traccar Go Equivalent | Key Upgrade / Difference |
| :--- | :--- | :--- |
| `ServerManager` | `internal/tracking/server.Manager` | Supports `APP_ROLE`, atomic startup rollback on port collision, health checks |
| `TrackerServer` / `TrackerConnector` | `tcpServer`, `udpServer`, `httpServer` | Native Go goroutines + bounded UDP worker pool, explicit read/write/frame deadlines |
| `BaseFrameDecoder` | `protocol.FrameDecoder` | Pure byte-slice interface (`ExtractFrame`) — zero Netty `ByteBuf` coupling, trivially fuzzable |
| `BaseProtocolDecoder` | `protocol.Decoder` | Returns explicit `DecodeResult` (positions + ACK bytes + close flag) instead of mutating hidden channels |
| `DeviceSession` | `session.ConnSession` | Mutex-guarded `Write`, typed session metadata map, atomic `LastSeen` timestamp |
| `ConnectionManager` | `session.SessionManager` | Compare-and-delete reconnect takeover prevents stale-disconnect map corruption |
| `CacheManager` (devices) | `session.CachedDeviceResolver` | Multi-tier L1 + Redis + Postgres + negative caching + Pub/Sub invalidation |
| `NetworkMessage` | `protocol.RawPosition` + `net.Addr` | Explicit canonical units (`km/h`, meters, UTC, `[0,360)` course) |
| `Unknown` IMEI warning logs | `session.UnknownDeviceRecorder` | Rate-limited, capped, scrubbed batch upsert into `unknown_devices` table |
| Netty `EventLoopGroup` pipeline | `server.BufferedSink` -> Step 06 worker pool | Explicit backpressure policy (`block_with_timeout` vs `drop_newest`) with drop metrics |

---

## 4. Step 4.1 — Dependencies, Environment & Config Additions

### Install Optional Rate-Limit Helper
```bash
go get golang.org/x/time/rate
```
*(Standard Go extended library — lightweight, race-safe token bucket.)*

### Append to `.env.example` (Keep all Step 01 `INGEST_*` keys intact!)

```dotenv
# Ingestion Engine Tuning (Step 04)
INGEST_BIND_ADDR=0.0.0.0
INGEST_PROTOCOLS=osmand,gt06,teltonika,h02  # Allowlist (Step 05 registers matching decoders)
INGEST_WRITE_TIMEOUT=10s
INGEST_FRAME_TIMEOUT=30s                    # Max time allowed to finish a partial TCP frame (anti-slowloris)
INGEST_MAX_HTTP_BODY_BYTES=65536            # 64 KB cap for HTTP tracker payloads (OsmAnd)
INGEST_MAX_CONNS_PER_IP=200                 # Raise carefully if fleet shares carrier CG-NAT IPs
INGEST_CONN_RATE_PER_SEC=50                 # New TCP connections/sec/IP
INGEST_CONN_RATE_BURST=100
INGEST_UDP_WORKERS=4
INGEST_UDP_QUEUE_SIZE=4096
INGEST_QUEUE_SIZE=8192                      # Buffered RawPosition channel capacity
INGEST_QUEUE_POLICY=block_with_timeout      # block_with_timeout | drop_newest
INGEST_QUEUE_ENQUEUE_TIMEOUT=2s
INGEST_DEVICE_CACHE_TTL=5m
INGEST_UNKNOWN_CACHE_TTL=60s                # Negative cache TTL for unknown IMEIs
INGEST_LOG_UNKNOWN=true                     # Set false in locked-down multi-tenant prod if desired
INGEST_UNKNOWN_MAX_ROWS=5000
INGEST_DRAIN_TIMEOUT=10s
INGEST_TRUSTED_PROXIES=                     # Comma-separated CIDRs allowed to supply X-Forwarded-For (e.g. 127.0.0.1/32,10.0.0.0/8)
```

### Extend `internal/config/config.go`
Preserve all existing Step 01–03 fields (`IngestEnabled`, `IngestMaxFrameBytes`, `IngestReadTimeout`, `IngestMaxConnections`, `OsmAndPort`, `GT06Port`, `TeltonikaPort`, `H02Port`) and add:

| Field | Env Var | Default | Validation Rule |
| :--- | :--- | :--- | :--- |
| `IngestBindAddr` | `INGEST_BIND_ADDR` | `"0.0.0.0"` | Non-empty IP/host |
| `IngestProtocols` | `INGEST_PROTOCOLS` | `["osmand","gt06","teltonika","h02"]` | Lowercased trimmed slice |
| `IngestWriteTimeout` | `INGEST_WRITE_TIMEOUT` | `10s` | `> 0 && <= 2m` |
| `IngestFrameTimeout` | `INGEST_FRAME_TIMEOUT` | `30s` | `> 0 && <= IngestReadTimeout` |
| `IngestMaxHTTPBodyBytes` | `INGEST_MAX_HTTP_BODY_BYTES` | `65536` | `1024..1048576` |
| `IngestMaxConnsPerIP` | `INGEST_MAX_CONNS_PER_IP` | `200` | `>= 1 && <= IngestMaxConnections` |
| `IngestConnRatePerSec` | `INGEST_CONN_RATE_PER_SEC` | `50` | `> 0` |
| `IngestConnRateBurst` | `INGEST_CONN_RATE_BURST` | `100` | `>= 1` |
| `IngestUDPWorkers` | `INGEST_UDP_WORKERS` | `4` | `1..64` |
| `IngestUDPQueueSize` | `INGEST_UDP_QUEUE_SIZE` | `4096` | `64..1000000` |
| `IngestQueueSize` | `INGEST_QUEUE_SIZE` | `8192` | `64..1000000` |
| `IngestQueuePolicy` | `INGEST_QUEUE_POLICY` | `"block_with_timeout"` | `block_with_timeout` or `drop_newest` |
| `IngestQueueEnqueueTimeout` | `INGEST_QUEUE_ENQUEUE_TIMEOUT` | `2s` | `10ms..30s` |
| `IngestDeviceCacheTTL` | `INGEST_DEVICE_CACHE_TTL` | `5m` | `5s..1h` |
| `IngestUnknownCacheTTL` | `INGEST_UNKNOWN_CACHE_TTL` | `60s` | `5s..15m` |
| `IngestLogUnknown` | `INGEST_LOG_UNKNOWN` | `true` | bool |
| `IngestUnknownMaxRows` | `INGEST_UNKNOWN_MAX_ROWS` | `5000` | `100..100000` |
| `IngestDrainTimeout` | `INGEST_DRAIN_TIMEOUT` | `10s` | `1s..60s` |
| `IngestTrustedProxies` | `INGEST_TRUSTED_PROXIES` | `[]string{}` | Each entry must parse cleanly via `net/netip.ParsePrefix` |

---

## 5. Step 4.2 — Pluggable Protocol Contracts & Registry (`internal/tracking/protocol/`)

### 5.1 `internal/tracking/protocol/types.go`

```go
package protocol

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
)

type Transport string

const (
	TransportTCP  Transport = "tcp"
	TransportUDP  Transport = "udp"
	TransportHTTP Transport = "http"
)

var (
	ErrUnknownDevice       = errors.New("unknown device")
	ErrDeviceDisabled      = errors.New("device disabled")
	ErrDeviceExpired       = errors.New("device expired")
	ErrInvalidFrame        = errors.New("invalid frame")
	ErrFrameTooLarge       = errors.New("frame exceeds maximum allowed size")
	ErrUnsupportedCommand  = errors.New("outbound command not supported by protocol")
	ErrQueueFull           = errors.New("ingestion queue saturated")
	ErrSessionClosed       = errors.New("session closed")
	ErrDeviceNotConnected  = errors.New("device has no active session")
)

// RawPosition uses canonical Traccar Go units everywhere:
// - Latitude/Longitude: WGS84 degrees
// - SpeedKPH: km/h (>= 0)
// - AltitudeM: meters
// - Course: degrees [0, 360) clockwise from true North
// - All timestamps: UTC
type RawPosition struct {
	OrganizationID uuid.UUID
	DeviceID       uuid.UUID
	UniqueID       string
	Protocol       string
	RemoteIP       string
	ServerTime     time.Time
	DeviceTime     time.Time
	FixTime        time.Time
	Valid          bool
	Latitude       float64
	Longitude      float64
	AltitudeM      float64
	SpeedKPH       float64
	Course         float64
	AccuracyM      *float64
	Network        map[string]any
	Attributes     map[string]any
}

// DeviceIdentity is the minimal auth/routing projection returned by DeviceResolver.
type DeviceIdentity struct {
	ID             uuid.UUID  `json:"id"`
	OrganizationID uuid.UUID  `json:"organization_id"`
	UniqueID       string     `json:"unique_id"`
	ProtocolHint   string     `json:"protocol_hint"`
	Disabled       bool       `json:"disabled"`
	ExpirationTime *time.Time `json:"expiration_time,omitempty"`
}

func (d DeviceIdentity) IsExpired(now time.Time) bool {
	return d.ExpirationTime != nil && !now.UTC().Before(d.ExpirationTime.UTC())
}

// SessionAccessor isolates protocol decoders from concrete session storage & DB pools.
type SessionAccessor interface {
	SessionID() string
	RemoteIP() string
	Protocol() string
	Transport() Transport
	GetDevice() (DeviceIdentity, bool)
	BindDevice(ctx context.Context, uniqueID string) (DeviceIdentity, error)
	GetState(key string) (any, bool)
	SetState(key string, val any)
	DeleteState(key string)
}

// FrameDecoder is pure & deterministic so Step 05 fuzzers can feed arbitrary mutated slices.
// Contract:
//   - Complete frame found: return (copyOrSliceFrame, consumedBytes, nil) with consumedBytes > 0.
//   - Need more bytes:      return (nil, 0, nil).
//   - Malformed framing:    return (nil, skipBytesOr0, err). Returning err closes TCP conn cleanly.
type FrameDecoder interface {
	ExtractFrame(buf []byte) (frame []byte, consumed int, err error)
}

type DecodeResult struct {
	UniqueID        string        // Optional; set when unknown device sighting should be recorded
	Positions       []RawPosition // 0..N decoded fixes (0 for login/heartbeat packets)
	Response        []byte        // Optional ACK bytes written back to tracker socket/HTTP body
	HTTPStatus      int           // Optional HTTP status override (defaults to 200)
	HTTPContentType string        // Optional MIME type (defaults to "text/plain; charset=utf-8")
	KeepAliveOnly   bool          // Heartbeat / login packet without GPS fix
	CloseAfterWrite bool          // True for fatal protocol errors after sending error ACK
	EnqueueFirst    bool          // When true, server MUST enqueue Positions before sending Response ACK
}

type Decoder interface {
	Decode(ctx context.Context, sess SessionAccessor, frame []byte) (DecodeResult, error)
}

type HTTPRequestData struct {
	Method  string
	Path    string
	Query   map[string][]string
	Headers http.Header
	Body    []byte
	RemoteIP string
}

// HTTPDecoder is implemented by HTTP protocols such as OsmAnd (Step 05).
type HTTPDecoder interface {
	DecodeHTTP(ctx context.Context, sess SessionAccessor, req HTTPRequestData) (DecodeResult, error)
}

// OutboundCommand mirrors Step 09 command dispatch inputs without importing app/models.
type OutboundCommand struct {
	Type        string
	TextChannel bool
	Payload     map[string]any
}

type Protocol interface {
	Name() string
	Transport() Transport
	Port() int
	MaxFrameBytes() int
	NewFrameDecoder() FrameDecoder // nil for UDP datagram or HTTP protocols
	NewDecoder() Decoder           // nil for HTTP protocols
	NewHTTPDecoder() HTTPDecoder   // nil for TCP/UDP protocols
	EncodeCommand(cmd OutboundCommand) ([]byte, error)
}
```

### 5.2 `internal/tracking/protocol/frames.go` — Reusable Frame Decoders

Implement 3 battle-tested, zero-allocation-friendly decoders ready for Step 05:
1. **`LineFrameDecoder`**: splits on `\n` (strips optional trailing `\r`). Rejects lines exceeding `MaxBytes` with `ErrFrameTooLarge`. Used by test harness & ASCII trackers.
2. **`DelimiterFrameDecoder`**: matches configurable `StartSeq` and `EndSeq` (e.g., H02 `*...#` or GT06 `\x78\x78...\x0d\x0a`). Drops leading garbage bytes cleanly only if `DropLeadingNoise=true` (capped at `MaxNoiseBytes` so garbage floods disconnect!), enforces `MaxBytes`.
3. **`LengthPrefixFrameDecoder`**: supports big-endian uint16/uint32 length prefixes at configurable `LengthOffset` + `HeaderOverhead` (e.g., Teltonika Codec 8 sends 4-byte zero preamble + 4-byte big-endian data length + data + 4-byte CRC!). Rejects lengths `> MaxBytes` immediately before waiting for more data (prevents memory exhaustion!).

### 5.3 `internal/tracking/protocol/registry.go`

- `Registry` guarded by `sync.RWMutex`:
  - `Register(p Protocol) error`: validates non-nil, lowercased non-empty `Name()`, valid transport (`tcp`/`udp`/`http`), port `1..65535` (allow `0` **only** in tests for ephemeral port binding!), rejects duplicate names, rejects duplicate `(Transport, Port)` pairs (note: TCP `:5013` and UDP `:5013` for H02 are **both allowed** because transport differs!).
  - `Get(name string) (Protocol, bool)`
  - `All() []Protocol` (sorted deterministically by name)
  - `FilterEnabled(allowlist []string) ([]Protocol, error)` (returns error if allowlist names an unregistered protocol **only** when strict mode is requested; in Step 04 before Step 05 registers `osmand/gt06/teltonika/h02`, gracefully log a warning for unimplemented names unless `INGEST_STRICT_PROTOCOLS=true` — OR register nothing until Step 05 and let `server.Manager` start cleanly with 0 listeners if none registered!).
  - Clean design: `FilterRegistered(allowlist []string) []Protocol` logs any allowlisted-but-not-yet-registered protocol names during Step 04 transition, keeping startup honest without fake placeholders.

---

## 6. Step 4.3 — Session Manager, Cached Device Resolver & Unknown Recorder (`internal/tracking/session/`)

### 6.1 `internal/tracking/session/resolver.go` — L1 + Redis + Postgres Device Lookup

Define:
```go
type DeviceStore interface {
	FindByUniqueID(ctx context.Context, uniqueID string) (protocol.DeviceIdentity, bool, error)
}
```
*(Adapter in `app/repositories/device_resolver_repo.go` runs parameterized SQL against `devices`:)*
```sql
SELECT id, organization_id, unique_id, protocol_hint,
       (disabled_at IS NOT NULL) AS disabled,
       expiration_time
FROM devices
WHERE unique_id = $1
LIMIT 1;
```

`CachedDeviceResolver` lookup path:
1. Validate/normalize `uniqueID` via `geo.ValidateUniqueID(uniqueID)` — invalid strings return `ErrUnknownDevice` **without touching Redis or Postgres**!
2. **L1 in-memory cache** (`sync.RWMutex` map with expiry + max entry cap, e.g. `50,000` entries):
   - Hit positive -> return identity
   - Hit negative sentinel -> return `ErrUnknownDevice`
3. **L2 Redis cache** key `device:uid:<unique_id>`:
   - Value `"__MISSING__"` (TTL `INGEST_UNKNOWN_CACHE_TTL`) -> cache locally as negative, return `ErrUnknownDevice`
   - JSON `DeviceIdentity` (TTL `INGEST_DEVICE_CACHE_TTL`) -> cache locally as positive, return identity
   - **Redis error handling (fail-soft):** log rate-limited warning and fall through to Postgres! A brief Redis hiccup must not blind every tracker in the fleet.
4. **L3 Postgres (`DeviceStore`)**:
   - Found -> populate L2 + L1, check `Disabled` -> `ErrDeviceDisabled`, check `IsExpired(now)` -> `ErrDeviceExpired`, return identity.
   - Not found -> write `"__MISSING__"` negative marker to L2 + L1, return `ErrUnknownDevice`.
5. **Instant Invalidation (Multi-Node Safe):**
   - Pub/Sub channel: `traccar:device:invalidate` (payload = `unique_id` string; on device `unique_id` rename publish **both** old and new IDs!).
   - Helper `PublishDeviceInvalidation(ctx, rdb, uniqueIDs...)` called by Step 03 `DeviceService` on `Create`, `Update`, `Delete`, `Disable`, `Enable`.
   - `CachedDeviceResolver.StartInvalidationSubscriber(ctx, rdb)` deletes matching key from L1 & Redis on receipt (and re-subscribes with exponential backoff if Redis restarts!).

### 6.2 `internal/tracking/session/manager.go` — Active Socket Registry & Race-Safe Takeover

Key struct `ConnSession`:
- Immutable fields: `id`, `proto`, `transport`, `remoteIP`, `connectedAt`
- Atomic field: `lastSeenNano atomic.Int64`
- Mutex-guarded (`mu sync.Mutex`): `bound bool`, `device protocol.DeviceIdentity`, `state map[string]any`
- Mutex-guarded (`writeMu sync.Mutex`): `writer func([]byte) error`, `closer func() error`, `closed bool`
  - **CRITICAL:** TCP `Write` sets `conn.SetWriteDeadline(time.Now().Add(writeTimeout))` inside `writeMu`. Never hold `mu` while calling `writeMu` (strict lock ordering: `writeMu` never acquires `mu`, eliminating deadlocks!).

`SessionManager` methods:
- `Register(s *ConnSession)` -> adds to `byID`
- `BindDevice(ctx, s *ConnSession, uniqueID string) (protocol.DeviceIdentity, error)`:
  1. Resolve via `DeviceResolver`.
  2. Attach identity to `s`.
  3. Acquire `mgr.mu.Lock()`:
     - Look up existing `prev := mgr.byDeviceID[dev.ID]`.
     - Overwrite `mgr.byDeviceID[dev.ID] = s` and `mgr.byUniqueID[dev.UniqueID] = s`.
     - Release `mgr.mu.Unlock()`.
     - **Outside the lock**, if `prev != nil && prev.id != s.id && prev.transport == protocol.TransportTCP`: call `prev.Close()` (disconnects zombie half-open cellular socket!).
- `Unregister(s *ConnSession)` (**compare-and-delete!**):
  - Always `delete(mgr.byID, s.id)`.
  - Only delete `mgr.byDeviceID[dev.ID]` if `mgr.byDeviceID[dev.ID] == s`!
  - Only delete `mgr.byUniqueID[dev.UniqueID]` if `mgr.byUniqueID[dev.UniqueID] == s`!
  - *(Guarantees a slow-closing zombie socket can NEVER wipe out the replacement live session!)*
- `SendToDevice(ctx context.Context, deviceID uuid.UUID, payload []byte) error`:
  - Looks up `byDeviceID[deviceID]`. Returns `ErrDeviceNotConnected` if absent. Calls `s.Write(payload)`. (Direct hook for Step 09!)
- `ReapIdleUDP(maxIdle time.Duration)`:
  - Sweeps `byID` entries where `transport == TransportUDP` and `now - lastSeen > maxIdle`, unregistering them cleanly.
- `Snapshot() SessionSnapshot`:
  - Returns total active sessions, bound devices count, and per-protocol counts (`map[string]int`).

### 6.3 `internal/tracking/session/unknown.go` — Batched Unknown Device Recorder

Protects Postgres from rogue scanners sending millions of fake IMEIs:
- `Record(uniqueID, proto, remoteIP string, sample []byte)`:
  - If `!enabled` -> no-op.
  - Validate/truncate `uniqueID` (max 64 ASCII safe chars) and scrub `sample` (store JSON `{"hex":"<first 64 bytes>","len":<total>}` — never raw unescaped binary or HTTP Authorization headers!).
  - Non-blocking send into bounded channel (size `1024`); if full, increment `unknown_dropped_total` and return immediately.
- Background flusher (runs every `5s` or `100` unique sightings):
  - Aggregates counts in-memory per `unique_id` inside the batch (reduces DB round-trips during reconnect storms).
  - Upserts into `unknown_devices` (Step 03 schema):
    ```sql
    INSERT INTO unknown_devices (unique_id, protocol, last_ip, packet_count, sample_payload, first_seen_at, last_seen_at)
    VALUES ($1, $2, NULLIF($3, '')::inet, $4, $5::jsonb, NOW(), NOW())
    ON CONFLICT (unique_id) DO UPDATE SET
        protocol       = EXCLUDED.protocol,
        last_ip        = EXCLUDED.last_ip,
        packet_count   = unknown_devices.packet_count + EXCLUDED.packet_count,
        sample_payload = EXCLUDED.sample_payload,
        last_seen_at   = NOW();
    ```
  - Periodic prune (every 10 minutes) deletes oldest rows exceeding `INGEST_UNKNOWN_MAX_ROWS` so disk usage is strictly bounded.
- Clean `Close(ctx)` flushes pending batch once before shutdown completes.

---

## 7. Step 4.4 — Bounded Ingestion Queue & Sink (`internal/tracking/server/queue.go`)

```go
type PositionSink interface {
	Enqueue(ctx context.Context, pos protocol.RawPosition) error
	Depth() int
	Capacity() int
	Close(ctx context.Context) error
}
```

Implement:
1. **`BufferedSink`**:
   - Backed by `ch chan protocol.RawPosition` of size `cfg.IngestQueueSize`.
   - `Policy`:
     - `"drop_newest"`: `select { case ch <- pos: ... default: incDropped(); return protocol.ErrQueueFull }`
     - `"block_with_timeout"`: `select` with `time.NewTimer(cfg.IngestQueueEnqueueTimeout)` and `ctx.Done()` -> on timeout increments `positions_dropped_total` and returns `protocol.ErrQueueFull`.
   - `mu sync.RWMutex` + `closed bool` prevents send-on-closed-channel panics during concurrent shutdown!
   - Consumer goroutine reads from `ch` and forwards to a `func(context.Context, protocol.RawPosition) error` handler.
   - `Close(ctx)`: sets `closed = true`, closes `ch`, waits for consumer drain until `ctx.Done()`.
2. **`LogSink`** (default wired in Step 04 when Step 06 isn't built yet): logs received positions at `DEBUG` level (with `device_id`, `protocol`, `lat`, `lon`, `speed_kph`, `fix_time`) — zero DB writes in Step 04!
3. **ACK Durability Rule (`DecodeResult.EnqueueFirst`):**
   - If `res.EnqueueFirst == true` (used by Step 05 Teltonika/OsmAnd so hardware/mobile retries on outage), enqueue **every** decoded `RawPosition` **before** writing the ACK response.
   - If `Enqueue` returns `ErrQueueFull`, do **not** send success ACK (HTTP returns `503 Service Unavailable`; TCP closes or skips ACK so tracker keeps data in its flash buffer and retries later!).

---

## 8. Step 4.5 — Ingress Limiter & Listeners (`internal/tracking/server/`)

### 8.1 `limiter.go` — Connection Guards & Anti-Leak Sweeper
- Global concurrency semaphore: `sem chan struct{}` sized to `cfg.IngestMaxConnections`.
- Per-IP tracking (`map[string]*ipEntry`):
  - `activeTCP int` (capped at `cfg.IngestMaxConnsPerIP`)
  - `rateLimiter *rate.Limiter` (`rate.NewLimiter(rate.Limit(rps), burst)`)
  - `lastSeen time.Time`
- `AcquireTCP(ip string) (release func(), err error)`:
  - Checks global semaphore (non-blocking), checks rate limiter, checks per-IP active cap. Returns specific reason (`global_limit`, `rate_limit`, `ip_limit`) for metrics!
  - `release()` decrements `activeTCP` and releases global semaphore exactly once (`sync.Once`).
- Background sweep every `60s` removes entries where `activeTCP == 0 && time.Since(lastSeen) > 5*time.Minute` (prevents unbounded RAM growth from IP scan bots!).

### 8.2 `tcp.go` — Concurrent TCP Tracker Server
Per accepted `net.Conn`:
1. Extract `remoteIP` via `net.SplitHostPort(conn.RemoteAddr().String())`.
2. Call `limiter.AcquireTCP(remoteIP)` — if rejected, increment `connections_rejected_total`, log at `debug`/`warn` (sampled), close immediately.
3. Enable TCP KeepAlive (`30s` period) and `SetNoDelay(true)` on `*net.TCPConn`.
4. Create `ConnSession` with `writeMu`-protected `Write` (using `cfg.IngestWriteTimeout`) and `Close`. Register with `SessionManager`; `defer sessMgr.Unregister(sess)` and `defer conn.Close()`.
5. Maintain rolling byte slice buffer bounded by `maxBuf = max(proto.MaxFrameBytes(), cfg.IngestMaxFrameBytes)`.
   - Also keep a reusable temp read buffer (`sync.Pool` of `4KB` slices).
6. Read loop:
   - Set read deadline:
     - If buffer is empty (waiting for next packet): `time.Now().Add(cfg.IngestReadTimeout)`.
     - If buffer is **non-empty** (mid-frame): `time.Now().Add(cfg.IngestFrameTimeout)` (stops slowloris trickle attacks!).
   - Read bytes; on `io.EOF`, `net.ErrClosed`, or timeout -> exit cleanly.
   - If `len(accum) + n > maxBuf` -> increment `frame_overflow_total`, log safe warning (IP, proto, limit), close conn!
   - Append bytes; inner extraction loop calls `frameDecoder.ExtractFrame(accum)`:
     - Loop allows **coalesced multi-frame TCP reads** in a single syscall!
     - If `err != nil` -> increment `frames_error_total`, log debug snippet (max 64 bytes hex), close conn.
     - If `frame == nil` -> break inner loop (need more bytes).
     - Else advance buffer (copy remaining unread tail to front so underlying backing array never leaks capacity!), invoke `decoder.Decode(connCtx, sess, frame)`:
       - Note on unknown device (`errors.Is(err, protocol.ErrUnknownDevice)`): record sighting via `unknownRecorder`, increment `unknown_devices_total`, optionally send protocol error ACK or close cleanly (avoid hammering reconnect loops if needed — configurable; default close cleanly).
       - Note on disabled/expired device: log warn (rate-limited), close cleanly — never enqueue positions!
       - Enqueue positions (`EnqueueFirst` ordering respected).
       - Write `res.Response` ACK via `sess.Write(res.Response)` if non-empty.
       - Update `sess.Touch()` & metrics.
       - If `res.CloseAfterWrite` -> exit loop.
7. Graceful shutdown:
   - `Close` listener -> cancel `srvCtx` -> call `SetReadDeadline(time.Now())` on every active TCP conn owned by this server (or `conn.Close()` after short drain grace) -> `wg.Wait()` bounded by `cfg.IngestDrainTimeout`.

### 8.3 `udp.go` — Bounded Worker-Pool UDP Tracker Server
1. `net.ListenPacket("udp", addr)`.
2. Fixed channel `jobs := make(chan udpPacket, cfg.IngestUDPQueueSize)` using pooled byte slices (`sync.Pool`, capped at `maxFrameBytes`).
3. Reader goroutine: reads datagram into pooled buffer, drops with `frames_error_total` / `positions_dropped_total` if queue full (returns buffer to pool immediately — zero unbounded goroutines under UDP amplification floods!).
4. `cfg.IngestUDPWorkers` worker goroutines:
   - Look up or create logical `ConnSession` keyed by `udp:<proto>:<addr.String()>` (sets `writer` calling `pc.WriteTo(data, addr)`).
   - Check per-IP rate bucket (soft throttle on UDP floods).
   - Invoke `decoder.Decode(ctx, sess, pkt.data)` -> enqueue -> send ACK via `sess.Write`.
   - Always return buffer to `sync.Pool`.
5. Periodically invoke `sessMgr.ReapIdleUDP(cfg.IngestReadTimeout)`.
6. Shutdown: close `pc`, wait reader exit, close `jobs`, wait worker `wg.Wait()`.

### 8.4 `http.go` — Dedicated HTTP Device Server (OsmAnd Ready)
1. Dedicated `http.Server` (separate from web/Inertia router — no cookies, no CSRF, no web sessions!).
2. Timeouts: `ReadHeaderTimeout: 5s`, `ReadTimeout: cfg.IngestFrameTimeout`, `WriteTimeout: cfg.IngestWriteTimeout`, `IdleTimeout: cfg.IngestReadTimeout`.
3. `MaxBytesReader(w, r.Body, int64(cfg.IngestMaxHTTPBodyBytes))` -> return `413 Request Entity Too Large` if exceeded!
4. **Safe client IP extraction (`extractClientIP`):**
   - Parse `r.RemoteAddr`.
   - **Only** read `X-Forwarded-For` / `X-Real-IP` when `remoteIP` falls inside `cfg.IngestTrustedProxies` CIDRs! Walk `X-Forwarded-For` from **right to left** and pick the first non-trusted IP. (Prevents IP spoofing rate-limit bypasses!)
5. Enforce per-IP limiter check -> `429 Too Many Requests` if over burst.
6. Build ephemeral `ConnSession` (not stored in TCP `byDeviceID` table), invoke `httpDecoder.DecodeHTTP(...)`:
   - `ErrUnknownDevice` -> record in `UnknownDeviceRecorder`, return `404` or `400` (OsmAnd client handles `400`/`404` cleanly).
   - `ErrDeviceDisabled` / `ErrDeviceExpired` -> return `403`.
   - Enqueue positions -> if `ErrQueueFull`, return **`503 Service Unavailable`** with `Retry-After: 5` so mobile clients buffer & resend!
   - Write `res.HTTPStatus` (default `200`), `res.HTTPContentType`, `res.Response`.

### 8.5 `manager.go` — Lifecycle Coordinator & Startup Rollback
- Accepts `(cfg, logger, registry, sessMgr, sink, unknownRec, metrics)`.
- `Start(ctx) error`:
  - Filters registered protocols via `cfg.IngestProtocols`.
  - Starts each TCP / UDP / HTTP listener.
  - **Atomic rollback:** if listener `k` fails to bind (e.g., port collision), stops listeners `0..k-1` immediately and returns the wrapped error.
- `HealthCheck(ctx) error`:
  - Returns `nil` iff started, not shutting down, all expected listeners bound, and sink not closed.
- `Stop(ctx) error`:
  - Stops accepting on all listeners concurrently -> waits active loops up to `cfg.IngestDrainTimeout` -> drains `sink` -> flushes `unknownRec`.

---

## 9. Step 4.6 — Metrics, Logging & Admin Status API

### Atomic Metrics (`internal/tracking/server/metrics.go`)
Per-protocol atomic counters (`sync/atomic` + `sync.Map` keyed by protocol name):
- `connections_active`, `connections_accepted_total`, `connections_rejected_total` (sub-labeled `global_limit`/`rate_limit`/`ip_limit`)
- `frames_decoded_total`, `frames_error_total`, `frame_overflow_total`
- `positions_enqueued_total`, `positions_dropped_total`
- `unknown_devices_total`, `acks_sent_total`, `commands_sent_total`

Exposes `Snapshot() MetricsSnapshot` (clean JSON DTO containing `uptime_seconds`, `queue_depth`, `queue_capacity`, `sessions` snapshot, and `protocols` map).

### Structured Logging Rules
- Include keys: `protocol`, `transport`, `session_id`, `remote_ip`, `unique_id`, `device_id`.
- **Never** log full raw payloads at `info` or `warn`. At `debug` level only, cap hex previews to **64 bytes**.
- Sample/rate-limit repetitive disconnect/unknown warnings so a misconfigured tracker reconnecting every 100 ms cannot blow up disk logs.

### Health Check & Status API
1. Register `"ingest"` check inside Step 01's `health.Checker` **only** when `cfg.IngestEnabled && (cfg.Role == "all" || cfg.Role == "ingest")`.
2. Add read-only endpoint:
   - `GET /api/v1/ingest/status` — gated to `owner` / `admin` (permission `audit:read` or `admin:*` token scope).
   - Returns `{ enabled, role, healthy, uptime_seconds, queue_depth, queue_capacity, sessions, protocols }`.
   - Zero IMEIs, client IPs, or device telemetry leaked in this endpoint!

---

## 10. Step 4.7 — `APP_ROLE` Bootstrap & Ordered Shutdown (`cmd/server`)

| `APP_ROLE` | Web/Inertia HTTP | Reverb WS | Ingestion Engine | Health Endpoint |
| :--- | :---: | :---: | :---: | :---: |
| `all` *(default dev)* | Yes (`APP_HTTP_ADDR`) | Yes | Yes *(if `INGEST_ENABLED=true`)* | On `APP_HTTP_ADDR` |
| `ingest` *(scale node)* | No | No | Yes | Minimal `/health/live` + `/health/ready` on `APP_HTTP_ADDR` |
| `web` *(scale node)* | Yes | Yes | No *(still publishes Redis invalidations!)* | On `APP_HTTP_ADDR` |
| `worker` *(Step 06/07)* | No | No | No *(starts queue workers in Step 06/07)* | Optional probe port |

### Ordered Shutdown Sequence on `SIGINT` / `SIGTERM`
1. Mark readiness probe `draining` (returns `503` so proxies stop routing new traffic).
2. Stop accepting new tracker TCP/UDP/HTTP packets and new web HTTP requests.
3. Cancel listener contexts & wake idle TCP reads; wait up to `INGEST_DRAIN_TIMEOUT`.
4. Drain `BufferedSink` (Step 06 will flush remaining batches to Postgres here).
5. Flush `UnknownDeviceRecorder` final batch.
6. Close Pub/Sub subscriber, Redis pool, Postgres pool.

---

## 11. Step 4.8 — Test-Only Protocol Harness (`internal/tracking/server/testproto_test.go`)

Do **not** ship a fake tracker port in production code! Define a compact `lineJSONProtocol` strictly inside `*_test.go`:
- Transport: TCP (and UDP variant for UDP pool tests) + `httpTestProtocol` for HTTP tests.
- Framing: `protocol.NewLineFrameDecoder(maxBytes)`.
- Wire format (newline-terminated JSON):
  - Login: `{"type":"login","id":"860000000000001"}\n` -> binds device via `sess.BindDevice`, responds `{"ok":true,"type":"login"}\n`.
  - Fix: `{"type":"pos","lat":13.0827,"lon":80.2707,"speed":42.5,"ts":"2026-12-28T10:00:00Z"}\n` -> emits `RawPosition`, responds `{"ok":true,"seq":...}\n` (supports `EnqueueFirst: true` flag to test backpressure!).
  - Supports sending raw outbound command payload back over `SessionManager.SendToDevice` to prove concurrent ACK + command safety!

*(In Step 05, real `osmand`, `gt06`, `teltonika`, and `h02` decoders replace this strictly inside tests — the test harness remains useful for generic listener regression tests.)*

---

## 12. Step 4.9 — Ordered Atomic Sub-Tasks for Antigravity IDE

Execute in 3 focused passes (see `ANTIGRAVITY_WORKFLOW.md`, **Prompt C3**):

- **Pass 1 — Config, Protocol Contracts, Registry & Framing**
  - `4.1` Extend `internal/config/config.go` + `.env.example` + add Step 04 config tests
  - `4.2` Implement `internal/tracking/protocol/types.go`, `frames.go`, `registry.go`
  - `4.3` Write & run unit tests for config, registry, and all 3 reusable `FrameDecoder`s
- **Pass 2 — Sessions, Device Cache, Unknown Recorder, Sink & Metrics**
  - `4.4` Implement `internal/tracking/session/resolver.go` + `app/repositories/device_resolver_repo.go` + Redis Pub/Sub invalidation hook in `DeviceService`
  - `4.5` Implement `internal/tracking/session/manager.go` + `unknown.go`
  - `4.6` Implement `internal/tracking/server/queue.go` (`BufferedSink`, `LogSink`) + `metrics.go`
  - `4.7` Write unit tests + `tests/integration/ingest_session_test.go` (real Postgres + Redis)
- **Pass 3 — TCP/UDP/HTTP Listeners, Limiter, Bootstrap & Stress Tests**
  - `4.8` Implement `internal/tracking/server/limiter.go`, `tcp.go`, `udp.go`, `http.go`, `manager.go`
  - `4.9` Wire `cmd/server` `APP_ROLE` matrix, graceful shutdown drain, and `/health/ready` `"ingest"` check
  - `4.10` Add `GET /api/v1/ingest/status` (`owner`/`admin`) + feature test
  - `4.11` Implement test-only `testproto_test.go` and run full `-race` socket, fault, limiter, reconnect, and goroutine-leak tests

---

## 13. Step 4.10 — Automated Testing Suite Blueprint

### 13.1 Pure Unit Tests (`internal/tracking/protocol/`, `internal/tracking/session/`, `internal/tracking/server/`)
- **Config tests:** reject invalid `INGEST_QUEUE_POLICY`, `INGEST_FRAME_TIMEOUT > INGEST_READ_TIMEOUT`, `INGEST_MAX_CONNS_PER_IP > INGEST_MAX_CONNECTIONS`, invalid CIDR in `INGEST_TRUSTED_PROXIES`, invalid `INGEST_UDP_WORKERS`.
- **FrameDecoder tests:**
  - `LineFrameDecoder`: partial chunks, `\r\n` vs `\n`, multiple coalesced lines, overflow returns `ErrFrameTooLarge`.
  - `DelimiterFrameDecoder`: start/end markers, split mid-delimiter, leading garbage dropped up to cap, oversize rejected.
  - `LengthPrefixFrameDecoder`: incomplete header, exact frame, back-to-back frames, malicious `length = 65535` rejected **immediately** before buffering.
- **Registry tests:** duplicate name rejected, duplicate `(tcp, 5023)` rejected, `tcp:5013` + `udp:5013` **both allowed**, deterministic `All()` order.
- **SessionManager tests:**
  - Reconnect takeover: bind `sess1` -> bind `sess2` (same `deviceID`) -> `sess1` gets closed -> `sess1` calls `Unregister()` -> verify `byDeviceID[deviceID]` **still points to `sess2`!**
  - `SendToDevice` returns `ErrDeviceNotConnected` for unknown device and delivers exact bytes to bound session.
  - `ReapIdleUDP` evicts only expired UDP sessions and leaves active UDP + TCP sessions intact.
- **Limiter tests:** enforces global cap, per-IP active cap, token-bucket burst/rate, `release()` is idempotent (`sync.Once`), TTL sweeper drops stale idle IP entries.
- **BufferedSink tests:** `drop_newest` drops immediately with `ErrQueueFull` and increments counter; `block_with_timeout` waits until timeout or consumer frees slot; concurrent `Enqueue` + `Close` never panics!

### 13.2 Integration Tests (`tests/integration/ingest_session_test.go`, `//go:build integration`)
Against real `postgres_test` + `redis`:
- `CachedDeviceResolver` hits Postgres once, serves 2nd lookup from cache (even after temporarily counting DB calls = `1`), caches unknown IMEI as negative marker (`"__MISSING__"`).
- Invalid IMEI syntax (`"bad;id"`) returns `ErrUnknownDevice` with **0 DB queries and 0 Redis writes**.
- Publishing invalidation on `traccar:device:invalidate` immediately evicts L1 + Redis so a newly disabled device returns `ErrDeviceDisabled` on the very next lookup!
- Redis down simulation (point test resolver at unreachable port): resolver **fails soft** to Postgres without crashing or rejecting valid devices.
- `UnknownDeviceRecorder` batches multiple sightings for same IMEI -> single `unknown_devices` row with summed `packet_count`, scrubbed JSON `sample_payload` (`hex` capped), and prune job respects `INGEST_UNKNOWN_MAX_ROWS`.

### 13.3 Socket, Fault & Concurrency Stress Tests (`internal/tracking/server/*_test.go`, run with `-race`)
All bind ephemeral port `0` (never clash with host services!):
1. **Fragmented TCP stream:** write a valid login + position **1 byte at a time** with `1ms` pauses -> exact frame decoded & ACKed.
2. **Coalesced TCP burst:** write 10 newline frames in one single `conn.Write` -> all 10 decoded in order, 10 ACKs returned.
3. **Oversized frame attack:** send `MaxFrameBytes + 1` bytes without delimiter -> server closes socket cleanly and increments `frame_overflow_total == 1`.
4. **Slowloris / partial-frame timeout:** send half a frame and sleep past `IngestFrameTimeout` (`150ms` in test) -> server closes connection promptly.
5. **Idle read timeout:** connect, send nothing past `IngestReadTimeout` (`150ms` in test) -> server closes connection cleanly.
6. **Flapping reconnect race:** 20 rapid concurrent reconnects for the same device ID -> final live session stays registered, zero data races under `-race`, zero panics.
7. **Concurrent ACK + outbound command write:** send 50 fix packets while another goroutine blasts 50 `SendToDevice` commands simultaneously -> every JSON line arrives intact and valid (zero interleaved bytes!).
8. **UDP worker pool & ACK round-trip:** fire 100 datagrams -> ACKs received, bounded worker pool does not spawn unbounded goroutines, logical session reaped after idle TTL.
9. **HTTP guardrails:**
   - Body exceeding `IngestMaxHTTPBodyBytes` -> `413`.
   - Saturated sink with `EnqueueFirst: true` -> **`503`** + `Retry-After` header.
   - Untrusted peer sending `X-Forwarded-For: 1.2.3.4` -> ignored (uses real `RemoteAddr`); trusted proxy CIDR -> extracts right-most non-trusted client IP accurately.
10. **Startup rollback:** occupy port `P` with dummy listener, configure 2 protocols (1st on ephemeral `0`, 2nd on `P`) -> `Manager.Start` returns error **and** closes the 1st ephemeral listener cleanly!
11. **Load & goroutine leak test:** 200 concurrent TCP clients × 50 frames = **10,000 exact positions** delivered to sink, zero drops under `block_with_timeout`, `Manager.Stop` drains cleanly, and `runtime.NumGoroutine()` settles back to baseline (`±5`).

### 13.4 HTTP Feature Test (`tests/feature/ingest_status_test.go`)
- `GET /api/v1/ingest/status` unauthenticated -> `401`.
- `viewer`, `operator`, `manager` -> `403`.
- `owner` / `admin` -> `200` with exact JSON shape (`enabled`, `role`, `healthy`, `queue_depth`, `queue_capacity`, `sessions`, `protocols`) and zero IMEIs/IPs leaked.
- Bearer token with only `devices:read` -> `403`; token with `admin:*` -> `200`.

---

## 14. Step 4.11 — Troubleshooting Playbook

| Symptom | Likely Cause | Fix |
| :--- | :--- | :--- |
| `bind: address already in use` on `:5023`/`:5027`/`:5055` | Existing container/Traccar instance or stale dev run | Check `ss -tulpn` / `lsof -i :5027` or adjust port in `.env` |
| Trackers from same mobile carrier blocked with `ip_limit` / `rate_limit` | Shared carrier CG-NAT puts hundreds of trackers behind 1 public IP | Raise `INGEST_MAX_CONNS_PER_IP` and `INGEST_CONN_RATE_PER_SEC` after verifying hardware fleet size |
| Newly created/disabled device still rejected/accepted for 5 min | `DeviceService` didn't call `PublishDeviceInvalidation` or subscriber exited | Confirm Redis Pub/Sub subscriber is started in `cmd/server` and verify channel name `traccar:device:invalidate` |
| Reconnecting tracker intermittently fails `SendToDevice` | Missing compare-and-delete check in `SessionManager.Unregister` | Verify `if mgr.byDeviceID[dev.ID] == s { delete(...) }` guard |
| `send on closed channel` panic during `SIGTERM` | `BufferedSink.Enqueue` didn't synchronize close vs send | Guard `ch <- pos` vs `close(ch)` with `sync.RWMutex` or separate `done` stop channel |
| High RAM growth after running internet-facing port overnight | Idle per-IP limiter map entries never swept | Verify the 60s TTL eviction goroutine runs and stops on `ctx.Done()` |
| Queue fills to 100% during Step 04 dev soak | Step 06 worker pipeline isn't attached yet | Expected unless `LogSink` consumer goroutine is running to drain `BufferedSink` |

---

## 15. Microstep 4 Exit Criteria Checklist

Complete every item before starting **Microstep 05 (`05-protocol-decoders-and-fuzz-testing.md`)**:

- [ ] `internal/config/config.go` & `.env.example` include all Step 04 ingestion fields with passing validation unit tests
- [ ] `internal/tracking/protocol/` contracts, `Registry`, and all 3 reusable `FrameDecoder`s pass unit tests
- [ ] `SessionManager` reconnect takeover (`compare-and-delete`) & concurrent `Write` safety pass `-race` tests
- [ ] `CachedDeviceResolver` passes L1/Redis/Postgres integration tests including negative cache, Redis fail-soft, and Pub/Sub invalidation from `DeviceService`
- [ ] `UnknownDeviceRecorder` batches upserts cleanly into `unknown_devices` with scrubbed hex previews and row capping
- [ ] `BufferedSink` handles `block_with_timeout`, `drop_newest`, and concurrent shutdown drain with zero panics
- [ ] TCP, UDP (bounded worker pool), and HTTP listeners enforce size limits, idle/frame timeouts, per-IP caps, and safe `X-Forwarded-For` parsing
- [ ] `Manager.Start` rolls back bound listeners cleanly on port collision; `Manager.Stop` drains cleanly with no goroutine leaks
- [ ] `APP_ROLE` (`all | ingest | web | worker`), `/health/ready` `"ingest"` check, and `GET /api/v1/ingest/status` (owner/admin only) verified
- [ ] All unit, integration, feature, and 200-client `-race` socket stress tests pass green
- [ ] `git diff` audited against `AGENTS.md` (zero `app/http` or Inertia imports in `internal/`, zero hardcoded fake protocol listeners in prod, zero raw binary payload logs)
