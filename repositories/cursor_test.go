package repositories_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"app/repositories"
)

func TestCursorRoundTrip(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Microsecond)
	tok := repositories.EncodeCursor(now, 48291)
	decoded, err := repositories.DecodeCursor(tok)
	require.NoError(t, err)
	require.NotNil(t, decoded)
	assert.Equal(t, now, decoded.Time)
	assert.Equal(t, int64(48291), decoded.ID)

	empty, err := repositories.DecodeCursor("   ")
	require.NoError(t, err)
	assert.Nil(t, empty)

	_, err = repositories.DecodeCursor("!!!bad!!!")
	assert.Error(t, err)
}
