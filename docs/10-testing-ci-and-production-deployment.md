# 10 — Full-Stack Testing, CI/CD, Observability & Production Hardening

## 1. Objective & Scope

Finalize production readiness across **observability (Prometheus metrics, structured trace correlation, slow-query logging)**, **CI/CD pipelines (unit, race, integration, fuzz smoke, Vitest, Playwright, SBOM/govulncheck)**, **load/soak benchmarks**, **backup/restore & partition runbooks**, and **multi-node deployment manifests**.

### In Scope (Microstep 10)
- Prometheus `/metrics` exporter (`internal/metrics/prom.go`) aggregating Step 04 ingestion, Step 06 pipeline, Step 07 alerts, and Step 09 command counters (protected by metrics auth/network policy, never exposing raw PII).
- Production Dockerfiles & Compose/Kubernetes manifests (`deploy/docker/Dockerfile.server`, `deploy/compose/docker-compose.prod.yml`, `APP_ROLE` replicas for `web`, `ingest`, `worker`).
- PostgreSQL backup/restore & monthly partition drill scripts (`scripts/db_backup.sh`, `scripts/db_restore_check.sh`).
- Expanded GitHub Actions workflow (`.github/workflows/ci.yml`):
  - Go lint/vet/race + `govulncheck`
  - PostGIS + Redis integration suite
  - Native Go fuzz smoke (`make test-fuzz`)
  - Frontend `tsc`, `vitest`, `build`, and Playwright E2E
- Load & soak verification target (`make soak-test` using `cmd/simulator` across OsmAnd, GT06, Teltonika, and H02).
- Final security & release sign-off checklist (TLS termination, secret rotation, rate limits, Redis ACLs, RBAC audit).

## 2. Operational Runbooks

1. **Zero-downtime migration & partition check:** run `ensure_positions_partition` ahead of month rollover; verify `positions_default` stays near 0 rows.
2. **Ingestion saturation recovery:** inspect `/api/v1/ingest/status` & `/api/v1/pipeline/status`; scale `APP_ROLE=worker` replicas or raise `PIPELINE_WORKERS` / `INGEST_QUEUE_SIZE` before dropping ACKs.
3. **Backup & PITR verification:** test `pg_dump --format=custom` + restore into isolated DB on a scheduled cadence.

## 3. Microstep 10 Exit Criteria Checklist

- [ ] `/metrics` exports ingestion, pipeline, alert, and command metrics with zero unbounded label cardinality
- [ ] Production `APP_ROLE` manifests (`web`, `ingest`, `worker`) validate and boot cleanly
- [ ] Backup/restore scripts and partition rollover runbook verified against `postgres_test`
- [ ] Full CI matrix (`go test -race`, integration, `make test-fuzz`, `pnpm` checks, Playwright, `govulncheck`) passes green
- [ ] Final `AGENTS.md` security & boundary audit complete with zero blockers
