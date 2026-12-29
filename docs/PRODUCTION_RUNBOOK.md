# Traccar Go — Production Runbook & Release Checklist

## 1. Zero-Downtime Partition Rollover
- Workers invoke `SELECT ensure_positions_partition($1::date)` at startup for the current month plus `POSITIONS_PARTITION_MONTHS_AHEAD` (default `3`).
- Periodically verify `positions_default` remains empty:
  ```sql
  SELECT COUNT(*) FROM positions_default;
  ```
- Optional retention: set `POSITIONS_RETENTION_DAYS > 0`. `positions_default` is never dropped automatically.

## 2. Ingestion Saturation Recovery
1. Inspect `GET /api/v1/ingest/status` and `GET /api/v1/pipeline/status` (owner/admin only) or scrape `GET /metrics` with `Authorization: Bearer $METRICS_BEARER_TOKEN`.
2. If `queue_depth / queue_capacity > 0.80` or Teltonika devices report retransmits:
   - Scale `worker` replicas (`APP_ROLE=worker`) horizontally.
   - Increase `PIPELINE_WORKERS` or `PIPELINE_BATCH_SIZE`.
   - Confirm Redis Stream `traccar:positions:raw` consumer lag (`XPENDING traccar:positions:raw pipeline-workers`) drains.

## 3. Backup & Restore Verification
- Create backup: `DATABASE_URL=... ./scripts/db_backup.sh`
- Verify restore into isolated DB: `TEST_PG_ADMIN_URL=... ./scripts/db_restore_check.sh ./backups/traccar_go_<ts>.dump`

## 4. Production Security Sign-Off Checklist
- [ ] `APP_ENV=production`, `APP_DEBUG=false`, `SESSION_SECURE_COOKIE=true`
- [ ] TLS termination active in front of `web` (`:8000`) and OsmAnd (`:5055`)
- [ ] `OSMAND_REQUIRE_SECRET=true` with >=32-byte random `OSMAND_SHARED_SECRET`
- [ ] `WEBHOOK_SECRET_KEY` set to base64 32-byte key; `WEBHOOK_ALLOW_PRIVATE_CIDRS` empty in production
- [ ] `METRICS_BEARER_TOKEN` configured and `/metrics` restricted to internal Prometheus network
- [ ] PostgreSQL and Redis credentials rotated from defaults and Redis ACLs/TLS enabled
- [ ] `INGEST_TRUSTED_PROXIES` restricted strictly to ingress/LB CIDRs
