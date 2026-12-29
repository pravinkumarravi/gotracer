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
