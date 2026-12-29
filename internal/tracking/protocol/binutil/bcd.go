package binutil

import "fmt"

// DecodeBCD converts each high-then-low nibble in src into ASCII digits '0'..'9'.
// Any nibble > 9 returns an error.
func DecodeBCD(src []byte) (string, error) {
	return DecodeBCDNibbles(src, len(src)*2)
}

// DecodeBCDNibbles converts exactly count high-then-low nibbles from src into ASCII digits '0'..'9'.
func DecodeBCDNibbles(src []byte, count int) (string, error) {
	if count < 0 {
		return "", fmt.Errorf("negative BCD nibble count: %d", count)
	}
	if count > len(src)*2 {
		return "", fmt.Errorf("BCD buffer too short: need %d nibbles, have %d", count, len(src)*2)
	}
	out := make([]byte, count)
	for i := range count {
		b := src[i/2]
		var nibble byte
		if i%2 == 0 {
			nibble = (b >> 4) & 0x0F
		} else {
			nibble = b & 0x0F
		}
		if nibble > 9 {
			return "", fmt.Errorf("invalid BCD nibble 0x%X at index %d", nibble, i)
		}
		out[i] = '0' + nibble
	}
	return string(out), nil
}

// StripLeadingZeros trims leading '0' bytes while keeping at least keepMinLen characters.
func StripLeadingZeros(s string, keepMinLen int) string {
	if keepMinLen < 0 {
		keepMinLen = 0
	}
	i := 0
	for i < len(s) && len(s)-i > keepMinLen && s[i] == '0' {
		i++
	}
	return s[i:]
}
