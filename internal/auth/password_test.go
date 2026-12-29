package auth_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"app/internal/auth"
)

func TestHashAndVerifyPassword(t *testing.T) {
	h1, err := auth.HashPassword("CorrectHorseBattery1!")
	require.NoError(t, err)
	h2, err := auth.HashPassword("CorrectHorseBattery1!")
	require.NoError(t, err)

	assert.True(t, strings.HasPrefix(h1, "$argon2id$v=19$m=65536,t=3,p=2$"))
	assert.NotEqual(t, h1, h2, "hashes must use unique random salts")

	ok, err := auth.VerifyPassword("CorrectHorseBattery1!", h1)
	require.NoError(t, err)
	assert.True(t, ok)

	ok, err = auth.VerifyPassword("WrongPassword123!", h1)
	require.NoError(t, err)
	assert.False(t, ok)

	ok, err = auth.VerifyPassword("anything", "not-a-valid-hash")
	require.Error(t, err)
	assert.False(t, ok)

	ok, err = auth.VerifyPassword("anything", auth.DummyHash)
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestValidatePasswordPolicy(t *testing.T) {
	assert.NoError(t, auth.ValidatePasswordPolicy("StrongPass1234", 12))
	assert.Error(t, auth.ValidatePasswordPolicy("short1!", 12))
	assert.Error(t, auth.ValidatePasswordPolicy("            ", 12))
	assert.Error(t, auth.ValidatePasswordPolicy(strings.Repeat("a", 129), 12))
}
