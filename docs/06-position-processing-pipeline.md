# 06 — Position Processing Pipeline, Geofences, Geocoding & Batch Writer

## 1. Objective & Scope

Wire the **async position processing pipeline** behind Step 04's `PositionSink` boundary so every decoded `protocol.RawPosition` from OsmAnd, GT06, Teltonika, and H02 is **validated, filtered, deduplicated, enriched (distance, motion, engine hours, driver resolution), checked against PostGIS geofences, persisted in idempotent batches, cached in Redis, broadcast for Step 08 live maps, and reverse-geocoded off the hot path**.

The design enforces **strict per-device FIFO ordering** via a sharded worker pool, protects `device_latest_positions` and `device_geofence_states` from out-of-order cellular replay packets, and supports both single-binary dev (`APP_ROLE=all`) and split multi-node scale (`APP_ROLE=ingest` + `APP_ROLE=worker` via Redis Streams).

### In Scope (Microstep 06)
- Pipeline, batch-writer, retention, and geocoder configuration additions (`internal/config/config.go` + `.env.example`, keeping Step 01 `GEOCODER_*` keys intact)
- Pure Go `internal/tracking/pipeline/` package with zero HTTP/Inertia imports
- Configurable noise filters & out-of-order / historical replay protection (`outOfOrder: true`)
- Haversine delta `distance`, anti-spike `totalDistance`, `motion` hysteresis, and `hours` (engine hours from `ignition` transitions)
- Org-scoped `driverUniqueId` resolution against `drivers` + updates to `devices.current_driver_id`
- Crash-safe **PostGIS geofence evaluator** (`circle`, `polygon`, `linestring` + direct `device_geofences` + recursive `group_geofences` inheritance + `device_geofence_states`)
- High-throughput **idempotent batch writer** (`app/repositories/position_batch_repo.go`: `UNNEST ... ON CONFLICT DO NOTHING`, omits generated `geom`, monotonic `device_latest_positions`, `devices.last_update`/`status='online'`)
- Redis hot device state cache (`device:state:<device_id>`) with Postgres hydration fallback
- Sharded worker pool + **Redis Streams transport** (`traccar:positions:raw`, consumer group `pipeline-workers`, `XACK`, `XAUTOCLAIM`)
- Downstream handoff contracts (`TransitionSink` -> `traccar:events:pending` for Step 07; Redis Pub/Sub `traccar:positions:live` for Step 08)
- Async non-blocking **Reverse Geocoder** (`internal/geo/geohash.go`, `geocoder.go`, `nominatim.go`, `pipeline/geocode_worker.go`)
- Partition maintenance & retention job (`ensure_positions_partition` + optional `POSITIONS_RETENTION_DAYS`)
- Pipeline metrics snapshot & admin-only `GET /api/v1/pipeline/status`

### Explicitly Out of Scope (Deferred)
- Persisting `events` rows, `notification_rules`, `overspeed`/`alarm`/`offline` sweep alerts, and Email/Webhook delivery (**Step 07**)
- Reverb WebSocket broadcasting & MapLibre GL live UI (**Step 08**)
- Trip/stop segmentation reports, route replay exports, and outbound command execution (**Step 09**)
- Prometheus `/metrics` endpoint, Grafana dashboards, and HA multi-node deployment manifests (**Step 10**)

## 2. Config Additions & `.env.example`

Keep Step 01 `GEOCODER_*` keys intact and append `PIPELINE_*`, `FILTER_*`, `GEOFENCE_*`, `GEOCODER_RATE_LIMIT_RPS`, `GEOCODER_QUEUE_SIZE`, `GEOCODER_TIMEOUT`, `GEOCODER_GEOHASH_PRECISION`, `GEOCODER_MIN_MOVE_M`, and `POSITIONS_*` with strict startup validation in `internal/config/config.go`.

## 3. Pure Pipeline Stages (`internal/tracking/pipeline/`)

- `types.go`: `DeviceState`, `EnrichedPosition`, `TransitionEvent`, `ProcessedBatchItem`, `GeofenceStateChange`, `FilterReason`.
- `sanitize.go`: `geo.ValidateLatLon`, future skew check, UTC normalization, `NaN`/`Inf` stripping, `outOfOrder` detection.
- `filter.go`: zero coords, invalid geo, max speed, max HDOP, max accuracy, duplicate `(fix_time, lat, lon)`, min distance/period, `SkipLimit` heartbeat bypass, SOS/ignition non-suppression.
- `attributes.go`: selective carry-forward (`ignition`, `batteryLevel`, `power`, `odometer`).
- `distance.go`: Haversine delta meters, stationary drift floor, anti-spike jump guard, cumulative `totalDistance`.
- `motion.go`: hardware `motion` override or speed/dwell hysteresis emitting `deviceMoving` / `deviceStopped`.
- `hours.go`: chronological `ignition` runtime accumulation (`<= 6h` gap guard) + `ignitionOn` / `ignitionOff`.
- `driver.go`: org-scoped `driverUniqueId` lookup + `driverChanged`.

## 4. PostGIS Geofence Evaluator & Batch Writer

- `app/repositories/geofence_eval_repo.go`: recursive `group_chain` CTE + `device_geofences` + `ST_DWithin`/`ST_Covers` + `device_geofence_states` upsert (with empty-set Redis/L1 short-circuit).
- `app/repositories/position_batch_repo.go`: `UNNEST ... ON CONFLICT (device_id, fix_time, latitude, longitude) DO NOTHING RETURNING id, ...` (never `COPY FROM`, never lists generated `geom`), monotonic `device_latest_positions` upsert (`WHERE EXCLUDED.fix_time >= device_latest_positions.fix_time`), `devices.last_update` & `status='online'`, partition-pruned address patch (`WHERE id = $2 AND fix_time = $3`).
- `internal/tracking/pipeline/state_store.go`, `runner.go`, `stream_bridge.go`: Redis hot state + Postgres hydration, sharded `PipelineSink`, `RedisStreamSink`, `StreamConsumer`, `RedisTransitionSink`.

## 5. Async Reverse Geocoder, Maintenance, Status API & Testing

- `internal/geo/geohash.go`, `geocoder.go`, `nominatim.go` + `pipeline/geocode_worker.go` (geohash Redis cache, global rate limiter, circuit breaker, `User-Agent`, `64 KB` body limit).
- `pipeline/maintenance.go`: pre-creates monthly `positions_YYYY_MM` partitions via `ensure_positions_partition` and optionally drops expired partitions (never `positions_default`).
- `GET /api/v1/pipeline/status` (owner/admin only) + `/health/ready` `"pipeline"` check + ordered shutdown drain.
- Unit tests, `tests/integration/pipeline_db_test.go` (real Postgres + Redis), `tests/feature/pipeline_status_test.go`, and 10,000-position `-race` load test.

## 6. Microstep 6 Exit Criteria Checklist

- [ ] Config additions validate cleanly with unit tests
- [ ] Pure pipeline stages pass `-race` unit tests (including out-of-order replay & anti-spike odometer)
- [ ] Batch writer uses `UNNEST ... ON CONFLICT DO NOTHING` and updates `device_latest_positions` monotonically
- [ ] PostGIS geofence evaluator handles `circle`, `polygon`, `linestring`, and recursive group inheritance
- [ ] Redis Streams `ingest` -> `worker` round-trip (`XACK` + `XAUTOCLAIM`) verified
- [ ] Async reverse geocoder & partition maintenance verified; `GET /api/v1/pipeline/status` green
