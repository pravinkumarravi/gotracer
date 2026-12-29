# 09 — Reports, Route Replays, Exports & Outbound Device Commands

## 1. Objective & Scope

Add **historical telemetry reporting, animated route replays, streaming CSV/XLSX exports, and end-to-end outbound device command execution** (queuing -> TCP/HTTP dispatch via Step 04's `SessionManager.SendToDevice` -> ACK/timeout/retry lifecycle -> `commandResult` event).

### In Scope (Microstep 09)
- **Report Calculators (`internal/reports/`)**:
  - **Route Report**: cursor-paginated `positions` for a device & `[from, to]` UTC range (bounded max window e.g. `31d` / `50,000` points).
  - **Trips & Stops Detector**: deterministic segmentation using `motion` / speed threshold + minimum trip duration & stop dwell gap; computes `startTime`, `endTime`, `durationSec`, `distanceM`, `avgSpeedKPH`, `maxSpeedKPH`, `startAddress`, `endAddress`, `driverID`.
  - **Summary Report**: per-device totals (`distanceM`, `maxSpeedKPH`, `avgSpeedKPH`, `engineHoursMS`, `overspeedCount`, `eventsCount`).
  - **Events Report**: filtered historical `events` + acknowledgement audit fields.
- **Streaming Exports**:
  - `GET /api/v1/reports/route.csv` & `trips.csv` (RFC-4180 CSV with formula-injection neutralization `=,+,-,@` prefixing).
  - `GET /api/v1/reports/summary.xlsx` (server-side XLSX generation with styled headers & unit metadata).
- **Outbound Command Dispatcher (`internal/tracking/commands/dispatcher.go`)**:
  - Uses Step 03's `saved_commands` and `commands` tables (`pending` -> `queued` -> `sent` -> `acked` / `failed` / `expired`).
  - Encodes via Step 05's `Protocol.EncodeCommand` (`gt06` `0x80`, `teltonika` Codec 12).
  - Dispatches over Step 04's `SessionManager.SendToDevice` (or Redis command-relay pub/sub when `APP_ROLE=web` talks to `APP_ROLE=ingest`!).
  - Worker timeout sweeper marks un-ACKed commands past `expires_at` as `expired` and records `commandResult` event.
- **Inertia UI**:
  - `Reports/Index.tsx` (Route/Trips/Stops/Summary/Events tabs, MapLibre animated route replay scrubber with play/pause/speed `1x/2x/4x/8x`, CSV/XLSX download triggers).
  - Command dispatch drawer on `Map/Index.tsx` & `Devices/Index.tsx` + `Commands/Index.tsx` history table.

### Explicitly Out of Scope (Deferred)
- SMS gateway / SMPP provider integration (`text_channel=true` records validation/status clearly)
- Cron-scheduled automated email report digests (optional post-v1)

## 2. Microstep 9 Exit Criteria Checklist

- [ ] Trip/stop segmentation, summary math, and CSV formula-injection escaping pass unit tests
- [ ] Cross-node command dispatch (`web` -> Redis relay -> `ingest` -> `SessionManager.SendToDevice`) verified in integration tests
- [ ] Expired command sweeper transitions stale `sent` rows to `expired` cleanly
- [ ] `Reports/Index.tsx` replay scrubber, CSV/XLSX exports, and `Commands/Index.tsx` pass Playwright tests
