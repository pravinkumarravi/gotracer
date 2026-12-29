# 05 — Core GPS Protocol Decoders, Fixtures, Fuzz Testing & Simulator

## 1. Objective & Scope

Implement the 4 foundational Traccar-compatible GPS tracker protocols — **OsmAnd (HTTP)**, **GT06 / Concox (TCP)**, **Teltonika Codec 8 / 8E (TCP)**, and **H02 / SinoTrack (TCP & UDP)** — plugging directly into the Step 04 `protocol.Registry` and `server.Manager` with zero modifications to socket listeners or session locking.

Every binary decoder ships with **mathematically verified hex fixtures**, strict bounds/CRC validation, **Go fuzz targets** proving zero panics or allocation bombs on hostile network bytes, end-to-end wire integration tests against real Postgres + Redis, and a **`cmd/simulator`** load/QA CLI.

### In Scope (Microstep 05)
- Small config additions (`OSMAND_SHARED_SECRET`, `OSMAND_REQUIRE_SECRET`, `GT06_TZ_OFFSET`, `H02_ACK_ENABLED`)
- Shared pure Go helper package `internal/tracking/protocol/binutil/`:
  - **CRC-16/X-25 (CRC-ITU)** for GT06
  - **CRC-16/IBM (ARC/Modbus poly `0xA001`)** for Teltonika
  - Bounds-safe BCD decoder (rejects nibbles `> 9` without panicking)
  - Timestamp sanity validator (UTC, rejects absurd years)
  - Custom attribute sanitizer (caps key count & value sizes against JSONB bloat)
- **OsmAnd (`osmand`, HTTP `:5055`)**: classic query/form (`speed` in knots) + modern JSON (`coords.speed` in m/s), optional constant-time shared secret, `EnqueueFirst: true`
- **GT06 / Concox (`gt06`, TCP `:5023`)**: `0x7878` & `0x7979` framing, CRC-ITU check, `0x01` Login, `0x12` Location, `0x13` Heartbeat, `0x16`/`0x26` Alarm, `0x22`/`0xA0` Extended GPS, `EncodeCommand` hook (`0x80` server command packet for Step 09)
- **Teltonika (`teltonika`, TCP `:5027`)**: stateful per-connection IMEI handshake (`0x01`/`0x00`), Codec 8 (`0x08`) & Codec 8 Extended (`0x8E` incl. variable X-byte IO), CRC-16/IBM check, standardized IO mapping, `EnqueueFirst: true` 4-byte record-count ACK, Codec 12 `EncodeCommand` hook
- **H02 / SinoTrack (`h02` TCP `:5013`, `h02-udp` UDP `:5013`)**: classic ASCII `*HQ,...#` (`DDMM.MMMM` / `DDDMM.MMMM`, speed in knots, status mask) + binary 32-byte `$` frame, optional heartbeat ACK
- Clean registration package `internal/tracking/protocol/register/` wired into `cmd/server`
- Verified hex fixtures stored under `tests/fixtures/packets/`
- Go native fuzz targets (`Fuzz*`) for all 4 protocols + `Makefile` `test-fuzz` + CI fuzz smoke job
- `cmd/simulator` CLI generating multi-device synthetic traffic across all 5 listeners
- End-to-end protocol-to-queue integration tests against real Postgres (`devices`, `unknown_devices`) + Redis

### Explicitly Out of Scope (Deferred)
- Saving decoded `RawPosition` rows into `positions` / `device_latest_positions`, filtering, Haversine distance/motion, geofence checks, or reverse geocoding (**Step 06** — Step 05 still routes into `BufferedSink` + `LogSink` or test capture sink!)
- Alert notification rules (`overspeed`, `sos`, `offline`) & Email/Webhook delivery (**Step 07**)
- Live MapLibre UI & Reverb broadcasts (**Step 08**)
- Command DB queue polling & live command UI (**Step 09** — Step 05 only implements pure `EncodeCommand` byte builders)
- Additional legacy Traccar protocols (Coban/TK103, Queclink, Meitrack, etc. — add incrementally after Step 10 using this exact pattern)

### Prerequisites
- Step 04 Exit Criteria 100% passing (`protocol.Registry`, `FrameDecoder`s, `SessionManager`, `CachedDeviceResolver`, `UnknownDeviceRecorder`, `BufferedSink`, and TCP/UDP/HTTP listeners all green under `-race`)
- Go `1.23+` (native `go test -fuzz` support)

---

## 2. Protocol Summary Matrix & Unit Normalization

| Protocol Name | Transport | Default Port | Framing | Checksum | Native Speed Unit | Conversion to `SpeedKPH` | `EnqueueFirst` |
| :--- | :---: | :---: | :--- | :--- | :--- | :--- | :---: |
| `osmand` | HTTP | `5055` | HTTP GET/POST | Optional shared secret | **knots** (query/form) / **m/s** (JSON) | `× 1.852` / `× 3.6` | `true` |
| `gt06` | TCP | `5023` | `78 78 <len:1> ... 0D 0A` or `79 79 <len:2> ... 0D 0A` | CRC-16/X-25 (ITU) | **km/h** | `× 1.0` | `false` *(or `true` optional)* |
| `teltonika` | TCP | `5027` | 2B-len IMEI handshake, then `00000000 <len:4> <data> <crc:4>` | CRC-16/IBM | **km/h** | `× 1.0` | **`true`** |
| `h02` | TCP | `5013` | ASCII `*...#` or binary 32B `$` | None (syntax/BCD check) | **knots** | `× 1.852` | `false` |
| `h02-udp` | UDP | `5013` | Single datagram (`*...#` or `$` 32B) | None (syntax/BCD check) | **knots** | `× 1.852` | `false` |

> **Canonical Invariants (Zero Exceptions):** Every decoder MUST run `geo.ValidateLatLon`, clamp/verify finite `SpeedKPH >= 0`, normalize heading via `geo.NormalizeCourse(course)`, emit UTC timestamps (`time.Time.UTC()`), and populate standardized keys matching Step 03 (`ignition`, `motion`, `batteryLevel`, `power`, `odometer`, `sat`, `hdop`, `rssi`, `alarm`, `driverUniqueId`, plus raw vendor keys under `io.<id>`).

---

## 3. Step 5.1 — Config Additions & `.env.example`

Append to `.env.example`:

```dotenv
# Protocol-Specific Options (Step 05)
INGEST_PROTOCOLS=osmand,gt06,teltonika,h02,h02-udp
OSMAND_REQUIRE_SECRET=false
OSMAND_SHARED_SECRET=                  # Generate >= 32 random chars if required in prod
GT06_TZ_OFFSET=0s                      # Keep 0s for UTC; some regional clones report local time (e.g. 5h30m)
H02_ACK_ENABLED=true                   # Reply to H02 V4/HTBT heartbeats
```

Add corresponding fields to `internal/config/config.go` with validation:
- If `OSMAND_REQUIRE_SECRET=true` and `len(OSMAND_SHARED_SECRET) < 16` -> fail startup config validation!
- `GT06_TZ_OFFSET` must be between `-12h` and `+14h` (default `0s`).
- Note: update default `IngestProtocols` in `config.go` to `[]string{"osmand", "gt06", "teltonika", "h02", "h02-udp"}` so H02 UDP shares `:5013` cleanly with H02 TCP under Step 04's `(Transport, Port)` uniqueness rule.

---

## 4. Step 5.2 — Shared Binary, CRC & Safety Helpers (`internal/tracking/protocol/binutil/`)

Create pure Go, zero-dependency files:

### `binutil/crc.go`
```go
package binutil

// CRC16ITU computes CRC-16/X-25 (ISO/IEC 13239, reflected poly 0x8408, init 0xFFFF, xorout 0xFFFF).
// Used by GT06/Concox frames over [length byte(s) .. serial number].
// Reference vector: 05 01 00 01 -> 0xD9DC.
func CRC16ITU(data []byte) uint16 {
	var crc uint16 = 0xFFFF
	for _, b := range data {
		crc ^= uint16(b)
		for range 8 {
			if crc&1 != 0 {
				crc = (crc >> 1) ^ 0x8408
			} else {
				crc >>= 1
			}
		}
	}
	return ^crc
}

// CRC16IBM computes CRC-16/IBM (ARC, reflected poly 0xA001, init 0x0000, xorout 0x0000).
// Used by Teltonika Codec 8 / 8E / 12 over the AVL data payload [codecID .. numData2].
// Reference vector: "123456789" -> 0xBB3D.
func CRC16IBM(data []byte) uint16 {
	var crc uint16
	for _, b := range data {
		crc ^= uint16(b)
		for range 8 {
			if crc&1 != 0 {
				crc = (crc >> 1) ^ 0xA001
			} else {
				crc >>= 1
			}
		}
	}
	return crc
}
```

### `binutil/bcd.go`
- `DecodeBCD(src []byte) (string, error)`: converts each nibble `(b>>4)&0x0F` and `b&0x0F` into ASCII `'0'..'9'`; returns error if **any** nibble `> 9` (prevents garbled IMEIs or corrupted dates).
- `DecodeBCDNibbles(src []byte, count int) (string, error)`: decodes exactly `count` high-then-low nibbles (useful for H02's 9-nibble longitude).
- `StripLeadingZeros(s string, keepMinLen int) string`: turns GT06's 16-digit BCD `"0860000000000001"` into 15-digit IMEI `"860000000000001"` while preserving at least `keepMinLen` chars.

### `binutil/sanitize.go`
- `ValidateFixTime(fixTime, now time.Time) (time.Time, bool)`: returns `(fixTime.UTC(), true)` if `fixTime` is between `2000-01-01T00:00:00Z` and `now.UTC().Add(24*time.Hour)`; otherwise returns `(fixTime.UTC(), false)` so callers mark `Valid = false` instead of polluting future partitions!
- `SetBoundedAttr(attrs map[string]any, key string, val any, maxKeys, maxStrBytes int)`: drops new keys past `maxKeys` (default `64`), truncates string values past `maxStrBytes` (default `128`), rejects `NaN`/`Inf` floats (JSON marshal fails on `NaN`/`Inf`!).
- `KnotsToKPH(knots float64) float64`: `knots * 1.852`
- `MPSToKPH(mps float64) float64`: `mps * 3.6`

---

## 5. Step 5.3 — OsmAnd HTTP Decoder (`internal/tracking/protocol/osmand/`)

The OsmAnd protocol lets you test the entire platform immediately using **`curl`** or the official **Traccar Client** iOS/Android app.

### Supported Input Formats
1. **Classic Query / Form-Encoded (`GET /?...` or `POST /` with `application/x-www-form-urlencoded`)**:
   - Device ID: `id` or `deviceid` (required).
   - Coordinates: `lat`, `lon` (required).
   - Timestamp: `timestamp` (Unix seconds if `< 1e12`, Unix ms if `>= 1e12`, or RFC 3339/ISO-8601; defaults to `now` if omitted).
   - Speed: `speed` in **knots** (`× 1.852` -> `SpeedKPH`).
   - Course: `bearing` or `heading` -> `geo.NormalizeCourse`.
   - Altitude: `altitude` or `alt` (meters).
   - Accuracy / HDOP: `accuracy` (`AccuracyM`), `hdop` (`attrs["hdop"]`).
   - Validity: `valid` (optional bool; defaults `true` if `lat/lon` valid).
   - Telemetry keys: `batt` -> `batteryLevel` (`0..100`), `charge` -> `charge` (bool), `motion` -> `motion` (bool), `ignition` -> `ignition` (bool), `alarm` -> `alarm` (string), `odometer` -> `odometer` (meters), `driverUniqueId` -> `driverUniqueId`, `sat` -> `sat` (int).
   - Extra unknown params: capped at 64 keys × 128 bytes via `binutil.SetBoundedAttr`.
2. **Modern Traccar Client JSON (`POST /` with `Content-Type: application/json`)**:
   - Shape:
     ```json
     {
       "device_id": "860000000000001",
       "location": {
         "timestamp": "2026-12-28T10:00:00.000Z",
         "coords": { "latitude": 13.0827, "longitude": 80.2707, "accuracy": 8.5, "speed": 12.5, "heading": 180.0, "altitude": 12.0 },
         "is_moving": true,
         "battery": { "level": 0.87, "is_charging": false }
       }
     }
     ```
   - **Unit traps avoided:**
     - `coords.speed` in JSON is **m/s** -> multiply by `3.6` (`-1` means unknown -> set `0`!).
     - `battery.level` in JSON is **`0.0..1.0`** -> multiply by `100.0` (clamp `0..100`).
   - Guard against unknown JSON fields & oversized bodies (Step 04's `MaxBytesReader` already caps at `64KB`).

### Shared Secret Verification (Optional Hardening)
If `cfg.OsmAndRequireSecret`:
- Read token from header `X-OsmAnd-Secret` (preferred) or fallback query param `secret`.
- Compare using `crypto/subtle.ConstantTimeCompare([]byte(got), []byte(expected))`.
- Mismatch -> return HTTP `401` (`DecodeResult{HTTPStatus: 401, Response: []byte("Unauthorized")}`).

### Bind & Enqueue Contract
- Resolve device via `sess.BindDevice(ctx, uniqueID)`.
  - If `ErrUnknownDevice`: return `DecodeResult{UniqueID: uniqueID}` + error so Step 04 records in `unknown_devices` and answers `400`/`404`.
- Return `DecodeResult{Positions: []RawPosition{pos}, Response: []byte("OK"), HTTPStatus: 200, HTTPContentType: "text/plain; charset=utf-8", EnqueueFirst: true}`.
- **Verify Step 04 behavior:** when `BufferedSink` returns `ErrQueueFull`, HTTP listener returns `503 Service Unavailable` so Traccar Client retains the point in its offline SQLite buffer and retries!

### Sample OsmAnd Test Fixtures
- Query: `GET /?id=860000000000001&lat=13.0827&lon=80.2707&timestamp=1798452000&hdop=1.2&altitude=12&speed=24.3&bearing=180&batt=87&ignition=true`
  - Expected: `SpeedKPH ≈ 45.0036` (`24.3 × 1.852`), `FixTime = 2026-12-28T10:00:00Z`, `Course = 180`, `AltitudeM = 12`, `batteryLevel = 87`, `ignition = true`.
- JSON: `coords.speed = 12.5` -> `SpeedKPH = 45.0`, `battery.level = 0.87` -> `batteryLevel = 87`.

---

## 6. Step 5.4 — GT06 / Concox TCP Decoder (`internal/tracking/protocol/gt06/`)

### Wire Frame Format
- **Short Frame (`0x78 0x78`)**:
  ```text
  [0x78 0x78] [Len:1] [Proto:1] [Payload:N] [Serial:2] [CRC-ITU:2] [0x0D 0x0A]
  ```
  - **CRITICAL:** `Len` = `1 (Proto) + N (Payload) + 2 (Serial) + 2 (CRC)` = **`N + 5`**!
  - Total frame bytes = `2 + 1 + Len + 2` = **`Len + 5`**.
  - CRC-ITU (`binutil.CRC16ITU`) covers `[Len .. Serial]` (i.e., `frame[2 : len(frame)-4]`).
- **Extended Frame (`0x79 0x79`)**:
  ```text
  [0x79 0x79] [Len:2 BE] [Proto:1] [Payload:N] [Serial:2] [CRC-ITU:2] [0x0D 0x0A]
  ```
  - Total frame bytes = `2 + 2 + Len + 2` = **`Len + 6`**.
  - CRC-ITU covers `frame[2 : len(frame)-4]`.

### `GT06FrameDecoder` Rules
1. Wait if `len(buf) < 5`.
2. Verify start marker `0x78 0x78` or `0x79 0x79` (return `ErrInvalidFrame` if mismatch).
3. Parse `contentLen`; verify `contentLen >= 5` (min: proto+serial+crc) and `totalLen <= maxFrameBytes` (reject oversized immediately!).
4. If `len(buf) < totalLen`, return `(nil, 0, nil)`.
5. Verify stop marker `frame[totalLen-2] == 0x0D && frame[totalLen-1] == 0x0A` (else `ErrInvalidFrame`).
6. Return `(copyOfFrame, totalLen, nil)`.

### Packet Types Handled
1. **CRC Check** first on every frame: compare `binutil.CRC16ITU(frame[2 : len(frame)-4])` vs `binary.BigEndian.Uint16(frame[len(frame)-4 : len(frame)-2])`. On mismatch -> return `ErrInvalidFrame` (closes noisy/corrupted stream safely).
2. **`0x01` Login Message**:
   - Payload: 8-byte BCD IMEI -> `binutil.DecodeBCD` -> strip leading zero to 15 digits (`"0860000000000001"` -> `"860000000000001"`).
   - Call `sess.BindDevice(ctx, imei)`.
   - Reply ACK: `78 78 05 01 <serial:2> <crc:2> 0D 0A`.
3. **`0x12` Location Data** (must be bound to device first; ignore/error if unbound):
   - `6B` datetime: `YY MM DD HH MM SS` (year = `2000 + YY`, subtract `cfg.GT06TZOffset` to normalize to UTC!).
   - `1B` GPS info length / satellites: `sat = b & 0x0F`.
   - `4B` uint32 lat / `1800000.0`; `4B` uint32 lon / `1800000.0`.
   - `1B` speed (**km/h**, integer!).
   - `2B` uint16 `courseStatus`:
     - `course = float64(cs & 0x03FF)`
     - `east = cs & 0x0400 != 0` (`!east` -> `lon = -lon`)
     - `north = cs & 0x0800 != 0` (`!north` -> `lat = -lat`)
     - `valid = cs & 0x1000 != 0`
   - Optional LBS (`8B`: MCC `uint16`, MNC `uint8`, LAC `uint16`, CellID `uint24`) stored in `Network`.
   - Reply ACK: `78 78 05 12 <serial:2> <crc:2> 0D 0A`.
4. **`0x13` Heartbeat / Status Information**:
   - `1B` `terminalInfo`: bit `1` (`0x02`) = ACC/ignition, bit `2` (`0x04`) = charging, bit `7` (`0x80`) = oil/power cut.
   - `1B` `voltageLevel` (`0..6` -> approximate `batteryLevel` `voltageLevel * 100 / 6`, clamped `0..100`).
   - `1B` `gsmSignal` (`0..4` -> `rssi`).
   - Store latest `terminalInfo` snapshot in session state (`sess.SetState("gt06_ignition", acc)`) so subsequent `0x12` packets without ACC byte retain known state!
   - **Critical:** Reply ACK `78 78 05 13 <serial:2> <crc:2> 0D 0A` or GT06 trackers disconnect after ~3 minutes!
5. **`0x16` / `0x26` Alarm Data**:
   - Same GPS block as `0x12` (+ `1B` LBS length byte) + LBS + `terminalInfo` + `voltageLevel` + `gsmSignal` + `alarm` byte:
     - `0x01` -> `"sos"`, `0x02` -> `"powerCut"`, `0x03` -> `"vibration"`, `0x04` -> `"geofenceEnter"`, `0x05` -> `"geofenceExit"`, `0x06` -> `"overspeed"`.
   - Reply ACK (`proto` echoed).
6. **`0x22` / `0xA0` Extended Location** (newer GT06N/JM-VL03 clones):
   - Same GPS + LBS block followed by optional `acc` byte (`0x01` -> `ignition: true`), upload mode, and 4-byte mileage (when present).
7. **Outbound `EncodeCommand` Hook (Step 09 Ready)**:
   - Maps `engineStop` -> `"Relay,1#"`, `engineResume` -> `"Relay,0#"`, `positionSingle` -> `"WHERE#"`, `custom` -> `payload["data"]` string.
   - Encodes as GT06 `0x80` Server Command frame (`[len][0x80][cmdLen+4][serverFlag:4][cmdASCII][lang:2][serial:2][crc:2][0D 0A]`).

> **Hardware Clone Note:** Some Concox/GT06 clones invert the `east`/`west` bit (`0x0400`) or omit CRC verification on `0x12` responses. Always test your exact target hardware capture before deploying in production, and document any clone-specific quirk in `tests/fixtures/packets/gt06/README.md`.

### Mathematically Verified GT06 Fixtures (`tests/fixtures/packets/gt06/`)

All generated & checked with CRC-16/X-25 (`0x8408` reflected, init `0xFFFF`, xorout `0xFFFF`):

| Fixture | Hex Bytes | Length Byte | Total Bytes | Expected Result |
| :--- | :--- | :---: | :---: | :--- |
| **Spec Ref Login** | `78780D01012345678901234500018CDD0D0A` | `0x0D` (13) | 18 | IMEI `123456789012345` |
| **Spec Ref ACK** | `787805010001D9DC0D0A` | `0x05` (5) | 10 | Proto `0x01`, Serial `1` |
| **Login (`0x01`)** | `78780D01086000000000000100018CA60D0A` | `0x0D` (13) | 18 | IMEI `860000000000001` |
| **Login ACK** | `787805010001D9DC0D0A` | `0x05` (5) | 10 | Exact bytes returned |
| **Location (`0x12`)** | `78781F121A0C1C0A0000CA016753BC089CB35C2D1CB40194281A2B00123400026A6C0D0A` | `0x1F` (31) | 36 | `2026-12-28T10:00:00Z`, `lat=13.0827`, `lon=80.2707`, `45 km/h`, `course=180`, `sat=10`, `valid=true` |
| **Location ACK** | `78780512000281B60D0A` | `0x05` (5) | 10 | Exact bytes returned |
| **Heartbeat (`0x13`)** | `78780A130605040002000362060D0A` | `0x0A` (10) | 15 | `KeepAliveOnly=true`, `ignition=true`, `voltageLevel=5`, `gsm=4` |
| **Heartbeat ACK** | `787805130003CAE30D0A` | `0x05` (5) | 10 | Exact bytes returned |
| **Alarm (`0x16`)** | `787825161A0C1C0A0500C8016753BC089CB35C3C1C5A090194281A2B0012340A040301020004DEC70D0A` | `0x25` (37) | 42 | `alarm="sos"`, `60 km/h`, `course=90`, `sat=8`, `2026-12-28T10:05:00Z` |
| **Alarm ACK** | `78780516000487E10D0A` | `0x05` (5) | 10 | Exact bytes returned |

---

## 7. Step 5.5 — Teltonika Codec 8 / 8E TCP Decoder (`internal/tracking/protocol/teltonika/`)

### Stateful Per-Connection Handshake
`NewFrameDecoder()` creates a **fresh per-connection** `TeltonikaFrameDecoder` with `handshakeDone = false`:
1. **Handshake Phase (`handshakeDone == false`)**:
   - Expect `[imeiLen:2 BE][imeiASCII:imeiLen]`.
   - Validate `1 <= imeiLen <= 32` (immediately reject invalid lengths like `0` or `> 32` with `ErrInvalidFrame` — zero buffer wait!).
   - Once `len(buf) >= 2+imeiLen`, extract frame, set `handshakeDone = true` **only after decoder validates IMEI** (actually flip state inside `FrameDecoder` on valid handshake frame OR inspect `sess.GetDevice()` — cleanest design: `FrameDecoder` inspects first 2 bytes: `imeiLen` in `1..32` when `!handshakeDone`, switches to AVL mode immediately after emitting that 1 handshake frame; if `Decoder` rejects IMEI it returns `CloseAfterWrite: true`!).
2. **AVL Data Phase (`handshakeDone == true`)**:
   - Expect `[preamble:4 = 0x00000000][dataLen:4 BE][data:dataLen][crc:4 BE]`.
   - Validate `preamble == 0`, `dataLen >= 4` and `12 + dataLen <= maxFrameBytes` (prevents `make([]byte, 4GB)` OOM attacks!).
   - Once `len(buf) >= 12+dataLen`, return `(copyOfFrame, 12+dataLen, nil)`.

### Decoder Rules (`Decode`)
1. **IMEI Handshake Packet** (`!bound` and `len(frame) == 2 + uint16(frame[0:2])`):
   - Validate ASCII digits only (`'0'..'9'`).
   - Call `sess.BindDevice(ctx, imei)`:
     - On `ErrUnknownDevice` / `ErrDeviceDisabled` / `ErrDeviceExpired`: return `DecodeResult{UniqueID: imei, Response: []byte{0x00}, CloseAfterWrite: true}` + error so Step 04 logs `unknown_devices` and disconnects cleanly!
     - On success: return `DecodeResult{Response: []byte{0x01}, KeepAliveOnly: true}`.
2. **AVL Data Packet** (Codec 8 `0x08` or Codec 8 Extended `0x8E`):
   - Verify `crc := binary.BigEndian.Uint32(frame[8+dataLen : 12+dataLen])` equals `uint32(binutil.CRC16IBM(body))` (mismatch -> `ErrInvalidFrame`).
   - Parse `codecID := body[0]`, `numData1 := int(body[1])`, and check trailing `numData2 := int(body[len(body)-1]) == numData1` (reject if mismatched!).
   - Enforce `numData1 <= 255` and strict `offset + needed <= len(body)-1` before **every** field read!
   - Per AVL record:
     - `tsMS` (`uint64` BE) -> `time.UnixMilli(int64(tsMS)).UTC()`, checked with `binutil.ValidateFixTime`.
     - `priority` (`uint8`) -> `attrs["priority"]`.
     - GPS element (`15B`):
       - `lon = float64(int32 BE) / 1e7`
       - `lat = float64(int32 BE) / 1e7`
       - `alt = float64(int16 BE)` (meters)
       - `angle = geo.NormalizeCourse(float64(uint16 BE))`
       - `sat = uint8`
       - `speed = float64(uint16 BE)` (**km/h**!)
       - `valid = (sat > 0) && !(lat == 0 && lon == 0) && geo.ValidateLatLon(lat, lon) == nil && timeValid`
     - IO element:
       - **Codec 8 (`0x08`)**: 1B `eventID`, 1B `totalIO`, then counts (1B each) for `[1B, 2B, 4B, 8B]` entries (`id` = 1B).
       - **Codec 8E (`0x8E`)**: 2B `eventID`, 2B `totalIO`, then counts (2B each) for `[1B, 2B, 4B, 8B]` entries (`id` = 2B) **plus** X-byte variable-length count (2B) where each entry is `[id:2B][xLen:2B][val:xLen]`.
       - Store raw IO as `io.<id>` (hex string for X-byte items, bounded to 128 chars!) and map standard keys:
         - `239` -> `ignition` (`val == 1`)
         - `240` -> `motion` (`val == 1`)
         - `66` -> `power` (`float64(val) / 1000.0`, volts)
         - `67` -> `battery` (`float64(val) / 1000.0`, volts)
         - `113` -> `batteryLevel` (`float64(val)`, clamped `0..100`)
         - `21` -> `rssi` (`int(val)`)
         - `16` -> `odometer` (`float64(val)`, meters)
         - `199` -> `tripOdometer` (`float64(val)`, meters)
         - `78` / `219` -> `driverUniqueId` (hex string)
   - **ACK Response**: 4-byte big-endian `uint32(numData1)` with **`EnqueueFirst: true`**!
     - Critical durability guarantee: Teltonika devices erase flash-buffered records the instant they receive this 4-byte count ACK, so Step 04 MUST enqueue every record before writing it!
3. **Outbound `EncodeCommand` Hook (Step 09 Ready)**:
   - Wraps ASCII command (`getgps`, `setdigout 1`, `setdigout 0`) in Codec 12 (`0x0C`) packet with `CRC-16/IBM`.

### Mathematically Verified Teltonika Fixtures (`tests/fixtures/packets/teltonika/`)

Checked with `CRC-16/IBM("123456789") == 0xBB3D`:

| Fixture | Hex Bytes | Expected Result |
| :--- | :--- | :--- |
| **IMEI Handshake** | `000F383630303030303030303030303031` | IMEI `860000000000001`, ACK `01` |
| **Codec 8 (`0x08`)** | `00000000000000280801000001A2BC17B500002FD8563807CC42F8000C00B409002DEF0302EF01F0010142316A0000010000A716` | `dataLen=40`, `crc=0x0000A716`, `2026-12-28T10:00:00Z`, `lat=13.0827`, `lon=80.2707`, `alt=12`, `course=180`, `sat=9`, `45 km/h`, `ignition=true`, `motion=true`, `power=12.65`, ACK `00000001` |
| **Codec 8E (`0x8E`)** | `00000000000000378E01000001A2BC17B500002FD8563807CC42F8000C005A0B003400EF0003000100EF010001004230D400000000000101810003414243010000F475` | `dataLen=55`, `crc=0x0000F475`, `course=90`, `sat=11`, `52 km/h`, `ignition=true`, `power=12.5`, `io.385="414243"`, ACK `00000001` |

---

## 8. Step 5.6 — H02 / SinoTrack TCP & UDP Decoder (`internal/tracking/protocol/h02/`)

Register **two** `Protocol` entries sharing port `5013` (supported natively by Step 04's `(Transport, Port)` uniqueness rule):
- `h02` (`TransportTCP`, port `cfg.H02Port`)
- `h02-udp` (`TransportUDP`, port `cfg.H02Port`)

### Dual Frame Format (`H02FrameDecoder`)
1. **ASCII Text (`*...#`)**:
   - Example: `*HQ,356123456789012,V1,100000,A,1304.9620,N,08016.2420,E,025.00,180,281226,FFFFFBFF#`
   - Starts with `'*'`, ends with `'#'`, bounded by `maxFrameBytes`.
2. **Binary 32-byte (`0x24` `'$'`)**:
   - Fixed 32-byte frame starting with `0x24`. (Wait until `len(buf) >= 32`; return copy of 32 bytes.)

### ASCII Parsing Rules
Split CSV fields after trimming leading `*` and trailing `#`:
- Minimum fields:
  - `[0]` manufacturer prefix (`*HQ`, `*HT`, `*MF`, etc.)
  - `[1]` `unique_id` (validate via `geo.ValidateUniqueID`) -> `sess.BindDevice(ctx, uid)`
  - `[2]` message type (`V1` location, `V4` ack/heartbeat, `HTBT` heartbeat, `NBR`/`LINK` keepalive)
- For `V1` (minimum 13 fields):
  - `[3]` `HHMMSS`, `[11]` `DDMMYY` -> UTC `20YY-MM-DD HH:MM:SS`
  - `[4]` fix flag: `'A'` = valid, `'V'` = invalid
  - `[5],[6]` latitude `DDMM.MMMM` -> `deg = latStr[:2]`, `min = latStr[2:]`, `lat = deg + min/60.0`; negate if `'S'`
  - `[7],[8]` longitude `DDDMM.MMMM` -> `deg = lonStr[:3]`, `min = lonStr[3:]`, `lon = deg + min/60.0`; negate if `'W'`
  - `[9]` speed in **knots** -> `binutil.KnotsToKPH(knots)` (`25.00 kn` -> `46.3 km/h`)
  - `[10]` course in degrees -> `geo.NormalizeCourse`
  - `[12]` 8-hex-char `statusHex` (active-low bits; store raw `attrs["statusHex"]` and decode common bits: check bit `10` / `0x0400` inverted for `ignition` when clone matches, document clone bitmask differences clearly!).
  - Optional trailing battery/odometer/LBS fields if present.
- For `V4` / `HTBT` / `LINK` heartbeat:
  - Bind device; if `cfg.H02AckEnabled`, reply `*HQ,<id>,R12,<HHMMSS>#` (UTC time) with `KeepAliveOnly: true`.

### Binary 32-Byte (`$`) Parsing Rules
- `[0]` = `0x24` (`$`)
- `[1..5]` = 5-byte BCD `unique_id` (10 digits)
- `[6..8]` = `HHMMSS` BCD; `[9..11]` = `DDMMYY` BCD (UTC)
- `[12..15]` = 4-byte BCD latitude (`DDMM.MMMM` -> `int(s[:2]) + int(s[2:])/10000.0/60.0`)
- `[16]` = battery byte (`0..6` -> approximate `%` clamped `0..100`)
- `[17..20]` + high nibble of `[21]` = 9-nibble BCD longitude (`DDDMM.MMMM`)
- Low nibble of `[21]` = flags (`0x02` valid, `0x04` North, `0x08` East)
- `[22..24]` = 6 BCD nibbles: speed (3 digits, knots -> `× 1.852`) + course (3 digits, degrees)
- `[25..28]` = 4-byte status mask (`statusHex`)
- `[29..31]` = reserved

> **Hardware Clone Note:** SinoTrack ST-901 / H02 hardware varies slightly across firmware revisions (e.g., 32-byte vs 45-byte `$` frames, inverted status bits, and 10- vs 15-digit IDs). Keep real captures from your specific tracker hardware in `tests/fixtures/packets/h02/` before production rollout.

### Verified H02 Fixtures (`tests/fixtures/packets/h02/`)
- **ASCII `V1`:** `*HQ,356123456789012,V1,100000,A,1304.9620,N,08016.2420,E,025.00,180,281226,FFFFFBFF#`
  - Expected: `unique_id=356123456789012`, `2026-12-28T10:00:00Z`, `valid=true`, `lat≈13.0827`, `lon≈80.2707`, `speed_kph≈46.3`, `course=180`.
- **Binary 32B:** `2435612345671000002812261304962005080162420E025180FFFFFBFF000000`
  - Expected: `unique_id=3561234567`, `2026-12-28T10:00:00Z`, `valid=true`, `lat≈13.0827`, `lon≈80.2707`, `speed_kph≈46.3`, `course=180`, `battLevel=83` (5/6).

---

## 9. Step 5.7 — Protocol Registration (`internal/tracking/protocol/register/`)

Create `internal/tracking/protocol/register/register.go`:

```go
package register

import (
	"traccar-go/internal/config"
	"traccar-go/internal/tracking/protocol"
	"traccar-go/internal/tracking/protocol/gt06"
	"traccar-go/internal/tracking/protocol/h02"
	"traccar-go/internal/tracking/protocol/osmand"
	"traccar-go/internal/tracking/protocol/teltonika"
)

func RegisterAll(reg *protocol.Registry, cfg *config.Config) error {
	protos := []protocol.Protocol{
		osmand.New(cfg.OsmAndPort, cfg.IngestMaxHTTPBodyBytes, cfg.OsmAndRequireSecret, cfg.OsmAndSharedSecret),
		gt06.New(cfg.GT06Port, cfg.IngestMaxFrameBytes, cfg.GT06TZOffset),
		teltonika.New(cfg.TeltonikaPort, cfg.IngestMaxFrameBytes),
		h02.NewTCP(cfg.H02Port, cfg.IngestMaxFrameBytes, cfg.H02AckEnabled),
		h02.NewUDP(cfg.H02Port, cfg.IngestMaxFrameBytes, cfg.H02AckEnabled),
	}
	for _, p := range protos {
		if err := reg.Register(p); err != nil {
			return err
		}
	}
	return nil
}
```

Call `register.RegisterAll(registry, cfg)` inside `cmd/server` startup when `cfg.IngestEnabled && (cfg.Role == "all" || cfg.Role == "ingest")`.

---

## 10. Step 5.8 — Protocol Load & QA Simulator (`cmd/simulator/`)

Create `cmd/simulator/main.go` so developers and Step 10 soak tests can drive realistic fleets against live TCP/UDP/HTTP listeners without physical trackers.

### CLI Flags
```text
--protocol     osmand | gt06 | teltonika | h02 | h02-udp   (required)
--host         127.0.0.1
--port         auto-matched default port (5055/5023/5027/5013)
--devices      10          # Concurrent virtual trackers
--start-imei   860000000000001
--count        10          # Fixes per device
--interval     1s          # Delay between fixes (use 0s for burst)
--lat          13.0827     # Starting latitude
--lon          80.2707     # Starting longitude
--speed-kph    45.0
--codec        8           # For teltonika: 8 or 8e
--secret       ""          # Optional OsmAnd X-OsmAnd-Secret
--timeout      5s
```

### Simulator Requirements
- Generates smooth circular/linear route coordinates with accurate heading (`course`) and advancing UTC timestamps (`time.Now().UTC()`).
- Uses the exact framing + CRC helpers from `binutil` (no copy-pasted CRC math!).
- Tracks atomic counters: `sent`, `acked`, `failed`, throughput `msg/s`, and ACK latency **p50 / p95 / max**.
- Returns non-zero exit code if `failed > 0` (usable in CI smoke checks).
- Note: clearly print a reminder that IMEIs `start-imei .. start-imei+N-1` must exist in `devices` (or they will populate `unknown_devices`).

Example local run:
```bash
go run ./cmd/simulator --protocol=teltonika --codec=8e --devices=5 --count=10 --interval=500ms
go run ./cmd/simulator --protocol=osmand --devices=2 --count=5 --interval=200ms
```

---

## 11. Step 5.9 — Go Fuzz Testing Suite & CI Integration

### Required Fuzz Targets (7 Targets)
1. `internal/tracking/protocol/osmand/fuzz_test.go`:
   - `FuzzOsmAndDecodeHTTP(f *testing.F)` — fuzzes query strings & JSON bodies.
2. `internal/tracking/protocol/gt06/fuzz_test.go`:
   - `FuzzGT06FrameDecoder(f *testing.F)`
   - `FuzzGT06Decode(f *testing.F)` — seeds with all 4 verified hex fixtures (`0x01`, `0x12`, `0x13`, `0x16`).
3. `internal/tracking/protocol/teltonika/fuzz_test.go`:
   - `FuzzTeltonikaFrameDecoder(f *testing.F)`
   - `FuzzTeltonikaDecode(f *testing.F)` — seeds with IMEI, Codec 8, and Codec 8E fixtures.
4. `internal/tracking/protocol/h02/fuzz_test.go`:
   - `FuzzH02FrameDecoder(f *testing.F)`
   - `FuzzH02Decode(f *testing.F)` — seeds with ASCII `V1`, `HTBT`, and binary 32B `$` fixture.

### Mandatory Invariants Asserted Inside Every Fuzz Iteration
- **Zero panics / zero slice bounds crashes / zero hangs.**
- FrameDecoder contract:
  - If `frame == nil && err == nil`: `consumed == 0`.
  - If `frame != nil && err == nil`: `consumed > 0 && consumed <= len(data)`.
- Position sanity on `err == nil`:
  - For every `pos` in `res.Positions`:
    - `geo.ValidateLatLon(pos.Latitude, pos.Longitude) == nil` (when `pos.Valid` is `true`)
    - `!math.IsNaN(pos.SpeedKPH) && !math.IsInf(pos.SpeedKPH, 0) && pos.SpeedKPH >= 0`
    - `pos.Course >= 0 && pos.Course < 360`
    - `pos.FixTime.Location() == time.UTC`
    - `json.Marshal(pos.Attributes)` succeeds (guarantees zero `NaN`/`Inf` attributes!).

### Update `Makefile` (`test-fuzz`)
Replace the Step 01 placeholder:
```makefile
test-fuzz:
	go test -fuzz=FuzzOsmAndDecodeHTTP -fuzztime=10s ./internal/tracking/protocol/osmand/...
	go test -fuzz=FuzzGT06FrameDecoder -fuzztime=10s ./internal/tracking/protocol/gt06/...
	go test -fuzz=FuzzGT06Decode -fuzztime=10s ./internal/tracking/protocol/gt06/...
	go test -fuzz=FuzzTeltonikaFrameDecoder -fuzztime=10s ./internal/tracking/protocol/teltonika/...
	go test -fuzz=FuzzTeltonikaDecode -fuzztime=10s ./internal/tracking/protocol/teltonika/...
	go test -fuzz=FuzzH02FrameDecoder -fuzztime=10s ./internal/tracking/protocol/h02/...
	go test -fuzz=FuzzH02Decode -fuzztime=10s ./internal/tracking/protocol/h02/...
```

### Add Fuzz Smoke Job to `.github/workflows/ci.yml`
```yaml
  fuzz-smoke:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version-file: go.mod
          cache: true
      - name: Run protocol fuzz smoke tests
        run: |
          for pkg_target in \
            "./internal/tracking/protocol/osmand:FuzzOsmAndDecodeHTTP" \
            "./internal/tracking/protocol/gt06:FuzzGT06FrameDecoder" \
            "./internal/tracking/protocol/gt06:FuzzGT06Decode" \
            "./internal/tracking/protocol/teltonika:FuzzTeltonikaFrameDecoder" \
            "./internal/tracking/protocol/teltonika:FuzzTeltonikaDecode" \
            "./internal/tracking/protocol/h02:FuzzH02FrameDecoder" \
            "./internal/tracking/protocol/h02:FuzzH02Decode"; do
            pkg="${pkg_target%%:*}"
            target="${pkg_target##*:}"
            go test -fuzz="^${target}$" -fuzztime=10s "$pkg"
          done
```

*(Any crasher Go finds is automatically written to `testdata/fuzz/<TargetName>/`; commit crash files as permanent regression fixtures!)*

---

## 12. Step 5.10 — Ordered Atomic Sub-Tasks for Antigravity IDE

Execute in 3 focused passes (see `ANTIGRAVITY_WORKFLOW.md`, **Prompt C4**):

- **Pass 1 — Shared Helpers, OsmAnd & GT06**
  - `5.1` Config additions (`OSMAND_*`, `GT06_TZ_OFFSET`, `H02_ACK_ENABLED`, `INGEST_PROTOCOLS`) + config tests
  - `5.2` Implement `internal/tracking/protocol/binutil/` (`crc.go`, `bcd.go`, `sanitize.go`) + unit tests
  - `5.3` Implement `internal/tracking/protocol/osmand/` + fixtures + unit & fuzz tests
  - `5.4` Implement `internal/tracking/protocol/gt06/` + fixtures + unit & fuzz tests
- **Pass 2 — Teltonika & H02**
  - `5.5` Implement `internal/tracking/protocol/teltonika/` (handshake + Codec 8 + Codec 8E + IO map + Codec 12 command hook) + fixtures + unit & fuzz tests
  - `5.6` Implement `internal/tracking/protocol/h02/` (ASCII `*...#` + binary 32B `$` + TCP & UDP) + fixtures + unit & fuzz tests
  - `5.7` Verify all fuzz targets run clean locally
- **Pass 3 — Registration, Simulator, E2E Integration & CI**
  - `5.8` Implement `internal/tracking/protocol/register/register.go` and call it from `cmd/server`
  - `5.9` Implement `cmd/simulator/main.go` + unit tests for route/encoder builders
  - `5.10` Implement `tests/integration/protocols_e2e_test.go` (full socket -> resolver -> sink tests against real Postgres + Redis)
  - `5.11` Update `Makefile` `test-fuzz` and `.github/workflows/ci.yml` `fuzz-smoke` job

---

## 13. Step 5.11 — Complete Testing Matrix

### 13.1 Unit Tests (All Run With `-race`)
- **`binutil`**:
  - `CRC16ITU(05 01 00 01) == 0xD9DC` and `CRC16ITU(0D 01 01 23 45 67 89 01 23 45 00 01) == 0x8CDD`.
  - `CRC16IBM("123456789") == 0xBB3D`.
  - `DecodeBCD` rejects `0x0A`, `0xFF`, `0x9F`.
  - `ValidateFixTime` rejects year `1999` and `now + 48h`, accepts `now`.
  - `SetBoundedAttr` caps count at 64, truncates strings at 128B, drops `NaN`/`Inf`.
- **`osmand`**:
  - Query params (Unix sec, Unix ms, ISO-8601), `speed` knots -> `km/h`, form-POST, modern JSON (`m/s` -> `km/h`, `battery.level 0..1` -> `0..100`, `speed: -1` -> `0`).
  - Shared secret: missing/wrong -> `401`, match -> `200`.
  - Missing `id`, invalid `lat=95`, huge extra param map (capped), `EnqueueFirst == true`.
- **`gt06`**:
  - Decode all 4 verified fixtures (`0x01`, `0x12`, `0x13`, `0x16`) and assert **exact** ACK bytes.
  - Bad CRC rejected (`ErrInvalidFrame`), truncated frame returns `(nil, 0, nil)`, extended `0x7979` frame parses cleanly.
  - South/West hemisphere sign bits (`0x0400`/`0x0800` cleared) produce negative `lat`/`lon`.
  - `GT06_TZ_OFFSET = +5h30m` shifts device local time cleanly to UTC.
  - `EncodeCommand` builds valid CRC-checked `0x80` packet for `engineStop` / `engineResume`.
- **`teltonika`**:
  - IMEI handshake valid -> `0x01`, unknown/disabled -> `0x00` + `CloseAfterWrite`.
  - Decode Codec 8 & Codec 8E fixtures; verify `dataLen`, CRC, `lat/lon/alt/course/sat/speed`, IO mappings (`239`, `240`, `66`, `113`, `385` X-byte), `EnqueueFirst == true`, 4-byte ACK `00000001`.
  - Corrupted CRC, mismatched `numData1 != numData2`, malicious `xLen = 0xFFFF`, `dataLen = 100_000_000` rejected safely with zero large allocation.
  - Multi-record AVL packet (e.g., 5 records) returns 5 `RawPosition`s and ACK `00000005`.
  - `EncodeCommand` builds valid Codec 12 frame with matching CRC-16/IBM.
- **`h02`**:
  - ASCII `V1` (`N`/`E`, `S`/`W` hemispheres, `V` invalid fix, `HTBT`/`V4` ACK toggle).
  - Binary 32-byte `$` fixture decode round-trip & truncated 31-byte buffer waits safely.
  - Invalid BCD nibble inside binary frame returns error without panic.

### 13.2 End-to-End Integration Test (`tests/integration/protocols_e2e_test.go`, `//go:build integration`)
Start real `server.Manager` on ephemeral ports (`0`) with `register.RegisterAll`, real `CachedDeviceResolver` (Postgres + Redis), `UnknownDeviceRecorder`, and capture sink:
1. Insert device `860000000000001` & `356123456789012` in `postgres_test`.
2. **OsmAnd HTTP**: send GET query + POST JSON -> `200 OK`, capture sink receives both positions with matching canonical `km/h`.
3. **GT06 TCP**: send login -> verify exact `787805010001D9DC0D0A` ACK -> send `0x12` fragmented 3 bytes at a time -> verify `0x12` ACK + exact position -> send `0x13` heartbeat -> verify ACK.
4. **Teltonika TCP**: send IMEI -> verify `0x01` -> send Codec 8 -> verify `00000001` -> send Codec 8E -> verify `00000001` -> both decoded positions captured.
5. **H02 TCP + UDP**: send ASCII `V1` over TCP and binary 32B over UDP -> verify both captured.
6. **Unknown IMEI**: send GT06 login for `999999999999999` -> flush `UnknownDeviceRecorder` -> assert row exists in `unknown_devices` with `protocol='gt06'`.
7. **Backpressure check**: fill test sink capacity -> send OsmAnd HTTP + Teltonika AVL -> verify OsmAnd returns **`503`** and Teltonika does **NOT** send `00000001` ACK!
8. **Simulator smoke**: invoke simulator runner against ephemeral Teltonika & OsmAnd servers (`devices=5, count=5`), assert `sent=25, acked=25, failed=0`.

---

## 14. Step 5.12 — Troubleshooting Playbook

| Symptom | Likely Cause | Fix |
| :--- | :--- | :--- |
| GT06 tracker connects then drops after login without sending GPS | Length byte off by 2 or CRC-ITU using CCITT-FALSE instead of X-25 | Verify ACK equals `787805010001D9DC0D0A` (`Len` includes 2B CRC; poly `0x8408` reflected, xorout `0xFFFF`) |
| GT06 coordinates appear in the wrong hemisphere | Clone inverted East/West or North/South status bit | Capture raw hex from physical device and compare `courseStatus` bits `0x0400`/`0x0800` |
| Teltonika tracker resends the exact same AVL packet endlessly | Returned 1-byte `0x01` instead of 4-byte `uint32(numData1)` ACK, or CRC mismatch | Ensure ACK is `00 00 00 <count>` (4 bytes BE) and verify `CRC16IBM` covers `[codecID .. numData2]` |
| Teltonika `FuzzDecode` times out or allocates huge RAM | Allocated `make([]byte, xLen)` before verifying `offset+xLen <= len(body)-1` | Bounds-check every variable-length IO slice before copying |
| OsmAnd speed is ~1.85× too low (or ~3.6× too low) | Forgot knots->`km/h` (`×1.852`) on query or m/s->`km/h` (`×3.6`) on JSON | Check unit conversion table in Section 2 & fixture assertions |
| H02 positions appear shifted by tens of kilometers | Parsed `DDMM.MMMM` directly as decimal degrees `13.0496` instead of `13 + 04.9620/60` | Use `deg + min/60.0` (2 digits for lat deg, 3 digits for lon deg) |
| `h02-udp` not registered / ignored at startup | Forgot to add `h02-udp` to `INGEST_PROTOCOLS` | Set `INGEST_PROTOCOLS=osmand,gt06,teltonika,h02,h02-udp` in `.env` |

---

## 15. Microstep 5 Exit Criteria Checklist

Complete every item before starting **Microstep 06 (`06-position-processing-pipeline.md`)**:

- [ ] `binutil` CRC-ITU, CRC-16/IBM, safe BCD, timestamp validator, and attribute sanitizer pass all unit tests
- [ ] **OsmAnd** decodes query/form (`knots->km/h`) and JSON (`m/s->km/h`, `batt 0..1->0..100`), enforces optional constant-time secret, and returns `503` on full queue
- [ ] **GT06** passes all verified hex fixtures (`0x01`, `0x12`, `0x13`, `0x16`), verifies CRC-ITU, returns exact ACKs, and handles `0x7979` extended frames
- [ ] **Teltonika** performs per-conn stateful IMEI handshake, decodes Codec 8 & 8E (incl. X-byte IO), checks CRC-16/IBM & `numData1 == numData2`, and enforces `EnqueueFirst` 4-byte count ACK
- [ ] **H02** decodes ASCII `*...#` and binary 32B `$` across both TCP (`h02`) and UDP (`h02-udp`) sharing port `5013`
- [ ] All 7 Go native fuzz targets pass `make test-fuzz` with zero panics, zero OOMs, and zero invalid-position invariants violated
- [ ] `internal/tracking/protocol/register/` wired into `cmd/server` cleanly
- [ ] `cmd/simulator` completes multi-device smoke runs against OsmAnd, GT06, Teltonika, and H02 with `failed=0`
- [ ] `tests/integration/protocols_e2e_test.go` passes against real `postgres_test` + `redis` (including `unknown_devices` capture and backpressure ACK suppression)
- [ ] `.github/workflows/ci.yml` `fuzz-smoke` job committed and green
- [ ] `git diff` audited against `AGENTS.md` (zero DB/HTTP-app imports inside `internal/tracking/protocol/`, zero unchecked slice indexing)
