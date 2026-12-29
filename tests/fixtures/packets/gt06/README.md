# GT06 / Concox Packet Fixtures

All hex fixtures are validated with CRC-16/X-25 (reflected poly `0x8408`, init `0xFFFF`, xorout `0xFFFF`) over `[length .. serial]`.

| Fixture | Hex | Notes |
| --- | --- | --- |
| Spec Ref Login | `78780D01012345678901234500018CDD0D0A` | IMEI `123456789012345` |
| Spec Ref ACK | `787805010001D9DC0D0A` | Proto `0x01`, Serial `1` |
| Login (`0x01`) | `78780D01086000000000000100018CA60D0A` | IMEI `860000000000001` |
| Location (`0x12`) | `78781F121A0C1C0A0000CA016753BC089CB35C2D1CB40194281A2B00123400026A6C0D0A` | `2026-12-28T10:00:00Z`, `13.0827, 80.2707`, `45 km/h`, `180 deg`, `sat=10` |
| Location ACK | `78780512000281B60D0A` | Proto `0x12`, Serial `2` |
| Heartbeat (`0x13`) | `78780A130605040002000362060D0A` | ACC/ignition=true, voltage=5, gsm=4 |
| Heartbeat ACK | `787805130003CAE30D0A` | Proto `0x13`, Serial `3` |
| Alarm (`0x16`) | `787825161A0C1C0A0500C8016753BC089CB35C3C1C5A090194281A2B0012340A040301020004DEC70D0A` | SOS alarm, `60 km/h`, `90 deg`, `sat=8` |
| Alarm ACK | `78780516000487E10D0A` | Proto `0x16`, Serial `4` |
