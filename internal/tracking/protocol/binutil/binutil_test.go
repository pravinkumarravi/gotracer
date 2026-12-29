package binutil

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCRC16ITU(t *testing.T) {
	assert.Equal(t, uint16(0xD9DC), CRC16ITU([]byte{0x05, 0x01, 0x00, 0x01}))
	assert.Equal(t, uint16(0x8CDD), CRC16ITU([]byte{0x0D, 0x01, 0x01, 0x23, 0x45, 0x67, 0x89, 0x01, 0x23, 0x45, 0x00, 0x01}))
}

func TestCRC16IBM(t *testing.T) {
	assert.Equal(t, uint16(0xBB3D), CRC16IBM([]byte("123456789")))
}

func TestDecodeBCD(t *testing.T) {
	got, err := DecodeBCD([]byte{0x08, 0x60, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01})
	require.NoError(t, err)
	assert.Equal(t, "0860000000000001", got)
	assert.Equal(t, "860000000000001", StripLeadingZeros(got, 15))
	assert.Equal(t, "0001", StripLeadingZeros("000001", 4))

	nib, err := DecodeBCDNibbles([]byte{0x08, 0x01, 0x62, 0x42, 0x0E}, 9)
	require.NoError(t, err)
	assert.Equal(t, "080162420", nib)

	for _, bad := range [][]byte{{0x0A}, {0xFF}, {0x9F}} {
		_, err := DecodeBCD(bad)
		require.Error(t, err)
	}
	_, err = DecodeBCDNibbles([]byte{0x12}, 3)
	require.Error(t, err)
}

func TestValidateFixTime(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

	ft, ok := ValidateFixTime(now, now)
	assert.True(t, ok)
	assert.Equal(t, time.UTC, ft.Location())

	_, ok = ValidateFixTime(time.Date(1999, 12, 31, 23, 59, 59, 0, time.UTC), now)
	assert.False(t, ok)

	_, ok = ValidateFixTime(now.Add(48*time.Hour), now)
	assert.False(t, ok)

	_, ok = ValidateFixTime(now.Add(23*time.Hour), now)
	assert.True(t, ok)
}

func TestSetBoundedAttr(t *testing.T) {
	attrs := make(map[string]any)
	SetBoundedAttr(attrs, "nan", math.NaN(), 64, 128)
	SetBoundedAttr(attrs, "inf", math.Inf(1), 64, 128)
	assert.Empty(t, attrs)

	SetBoundedAttr(attrs, "long", strings.Repeat("a", 200), 64, 128)
	assert.Len(t, attrs["long"], 128)

	for i := range 80 {
		SetBoundedAttr(attrs, "k"+string(rune('A'+i%26))+string(rune('0'+i/26)), i, 64, 128)
	}
	assert.Len(t, attrs, 64)
}

func TestSpeedConversions(t *testing.T) {
	assert.InDelta(t, 45.0036, KnotsToKPH(24.3), 0.0001)
	assert.InDelta(t, 45.0, MPSToKPH(12.5), 0.0001)
}
