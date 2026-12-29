# 07 — Events Engine, Alert Rules, Cooldowns & Notifications

## 1. Objective & Scope

Build the **events & alerting subsystem** that consumes `TransitionEvent`s from Step 06 (`traccar:events:pending` or in-process `TransitionSink`), evaluates **overspeed**, **alarm**, **geofence enter/exit**, **ignition on/off**, **moving/stopped**, **driver change**, and **maintenance due** rules (respecting optional `calendars` schedules), persists immutable `events` rows idempotently, deduplicates/throttles alerts with Redis cooldowns, and delivers **Email (SMTP/Mailpit)** and **SSRF-safe signed Webhooks** asynchronously.

### In Scope (Microstep 07)
- Migration `000004_notifications_and_rules.{up,down}.sql`:
  - `notification_rules` (org-scoped rules: `type`, `enabled`, `calendar_id`, `device_id` / `group_id` optional scope, `geofence_id` optional, `speed_limit_kph` optional, `channels` JSONB array `["email","webhook","web"]`, `webhook_url`, `webhook_secret_enc`, `cooldown_seconds`, `attributes`)
  - `notification_deliveries` (delivery audit/retry log: `event_id`, `rule_id`, `channel`, `status`, `attempts`, `next_retry_at`, `last_error`, `response_code`, `created_at`)
- Offline sweep worker (`internal/tracking/alerts/offline_sweeper.go`): detects devices whose `last_update` crossed `ALERT_OFFLINE_TIMEOUT` (default `5m`) and emits `deviceOffline` (once per offline episode).
- Maintenance due evaluator (`internal/tracking/alerts/maintenance_eval.go`): checks `device_maintenances` against `totalDistance` / `odometer` / `hours` and emits `maintenance` events with cooldowns.
- Rule engine (`internal/tracking/alerts/engine.go`):
  - Evaluates `TransitionEvent`s + live `overspeed` (against `device.attributes.speedLimit` or rule `speed_limit_kph`) + `alarm` (`sos`, `powerCut`, `vibration`, `lowBattery`).
  - Optional iCalendar (`calendars.ical_data`) active-window check (UTC/org timezone).
  - Redis atomic cooldown key `alert:cd:<rule_id>:<device_id>:<event_type>` (`SET NX EX <cooldown>`).
- Delivery workers (`internal/tracking/alerts/notifiers/`):
  - **Mail (`smtp.go`)**: connects to `MAIL_HOST:MAIL_PORT` (Mailpit locally), HTML/text alert templates, TLS/STARTTLS support, zero credential logging.
  - **Webhook (`webhook.go`)**: **SSRF protection** (blocks loopback, RFC1918, link-local/cloud-metadata `169.254.169.254`, multicast unless `WEBHOOK_ALLOW_PRIVATE_CIDRS` explicitly set for internal dev), HMAC-SHA256 `X-Traccar-Signature-256` header, `10s` timeout, bounded retries with exponential backoff.
  - **Web / In-App (`web_push.go`)**: publishes `traccar:events:live` Redis Pub/Sub for Step 08 toast/bell updates.
- REST API (`/api/v1/notification-rules`, `/api/v1/notification-deliveries`, `/api/v1/events`, `/api/v1/events/:id/acknowledge`, `/api/v1/events/acknowledge-bulk`) + Inertia `Alerts/Index.tsx` & enhanced `Events/Index.tsx`.

### Explicitly Out of Scope (Deferred)
- MapLibre live alert map markers & WebSocket toast UI (**Step 08** — consumes `traccar:events:live`)
- Native mobile APNs/FCM push SDK integration (extensible via `Notifier` interface)
- Scheduled report emails (PDF/CSV digests belong in **Step 09**)

## 2. Config Additions & `.env.example`

```dotenv
# Events & Alerting Engine (Step 07)
ALERTS_ENABLED=true
ALERTS_WORKERS=2
ALERTS_OFFLINE_SWEEP_INTERVAL=60s
ALERTS_OFFLINE_TIMEOUT=5m
ALERTS_DEFAULT_COOLDOWN_SECONDS=300
ALERTS_WEBHOOK_TIMEOUT=10s
ALERTS_WEBHOOK_MAX_RETRIES=3
WEBHOOK_ALLOW_PRIVATE_CIDRS=          # Comma-separated CIDRs only for internal dev/test
WEBHOOK_SECRET_KEY=                   # AES-256-GCM key (base64) for encrypting webhook secrets at rest
```

## 3. Core Architecture & Security Controls

1. **At-least-once event consumer:** reads `traccar:events:pending` consumer group `alerts-workers`, inserts into `events` (deduped by `(device_id, type, position_id)` / cooldown bucket), enqueues channel deliveries, then `XACK`s.
2. **Webhook SSRF guard:** resolve target host IP(s) before dialing; reject `netip.Addr.IsLoopback()`, `IsPrivate()`, `IsLinkLocalUnicast()`, `IsLinkLocalMulticast()`, `IsUnspecified()` unless explicitly whitelisted in `WEBHOOK_ALLOW_PRIVATE_CIDRS`.
3. **HMAC signing:** `X-Traccar-Signature-256: sha256=<hex(HMAC_SHA256(secret, timestamp+"."+body))>` plus `X-Traccar-Timestamp`.
4. **RBAC scoping:** all rule/delivery/event endpoints enforce Step 03's `VisibleDeviceFilter` and permissions (`events:read`, `events:acknowledge`, `notifications:read`/`manage`).

## 4. Microstep 7 Exit Criteria Checklist

- [ ] Migration `000004_notifications_and_rules.{up,down}.sql` applies cleanly
- [ ] Rule engine evaluates `overspeed`, `alarm`, `geofenceEnter`/`Exit`, `ignitionOn`/`Off`, `driverChanged`, `maintenance`, and `deviceOffline` sweep
- [ ] Redis cooldowns suppress duplicate alert storms under `-race` tests
- [ ] Mailpit SMTP delivery verified in integration tests; Webhook SSRF blocks metadata/RFC1918 targets and signs payloads with HMAC-SHA256
- [ ] Event acknowledge & bulk-acknowledge endpoints and `Alerts/Index.tsx` pass feature + Playwright tests
