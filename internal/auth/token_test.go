package auth_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"app/internal/auth"
)

func TestGenerateAPIToken_UniqueAndHashed(t *testing.T) {
	seen := make(map[string]struct{}, 100)
	for range 100 {
		tok, err := auth.GenerateAPIToken()
		require.NoError(t, err)
		assert.True(t, strings.HasPrefix(tok.Plaintext, auth.TokenPrefixLive))
		assert.True(t, strings.HasPrefix(tok.Prefix, auth.TokenPrefixLive))
		assert.Len(t, tok.Hash, 64)
		assert.Equal(t, auth.HashToken(tok.Plaintext), tok.Hash)
		assert.True(t, auth.ConstantTimeHashEqual(tok.Hash, auth.HashToken(tok.Plaintext)))
		_, dup := seen[tok.Plaintext]
		assert.False(t, dup)
		seen[tok.Plaintext] = struct{}{}
	}
}

func TestExtractBearerToken(t *testing.T) {
	tok, ok := auth.ExtractBearerToken("Bearer trc_live_abc_123")
	assert.True(t, ok)
	assert.Equal(t, "trc_live_abc_123", tok)

	tok, ok = auth.ExtractBearerToken("  bearer   xyz  ")
	assert.True(t, ok)
	assert.Equal(t, "xyz", tok)

	for _, bad := range []string{"", "Basic abc", "Bearer ", "Bearer"} {
		_, ok = auth.ExtractBearerToken(bad)
		assert.False(t, ok, "expected %q to be rejected", bad)
	}
}

func TestValidateScopesAndHasScope(t *testing.T) {
	got, err := auth.ValidateScopes([]string{"devices:read", " devices:read ", "reports:read"})
	require.NoError(t, err)
	assert.Equal(t, []string{"devices:read", "reports:read"}, got)

	_, err = auth.ValidateScopes(nil)
	require.Error(t, err)

	_, err = auth.ValidateScopes([]string{"nonexistent:scope"})
	require.Error(t, err)

	assert.True(t, auth.HasScope([]string{"devices:read"}, "devices:read"))
	assert.False(t, auth.HasScope([]string{"devices:read"}, "users:read"))
	assert.True(t, auth.HasScope([]string{"admin:*"}, "users:read"))
}
