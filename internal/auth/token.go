package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
)

const TokenPrefixLive = "trc_live_"

// ValidScopes enumerates every scope accepted on personal/API tokens.
var ValidScopes = []string{
	"devices:read",
	"devices:write",
	"positions:read",
	"geofences:read",
	"geofences:write",
	"events:read",
	"reports:read",
	"commands:send",
	"groups:read",
	"users:read",
	"admin:*",
}

// GeneratedToken holds a newly minted opaque token. Plaintext must be shown
// once to the user and never persisted or logged.
type GeneratedToken struct {
	Plaintext string
	Prefix    string
	Hash      string
}

// GenerateAPIToken mints a CSPRNG opaque bearer token with a non-secret display
// prefix and lowercase hex SHA-256 digest.
func GenerateAPIToken() (GeneratedToken, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return GeneratedToken{}, fmt.Errorf("generate token entropy: %w", err)
	}
	encoded := base64.RawURLEncoding.EncodeToString(raw)

	prefixBytes := make([]byte, 4)
	if _, err := rand.Read(prefixBytes); err != nil {
		return GeneratedToken{}, fmt.Errorf("generate token prefix: %w", err)
	}
	prefix := TokenPrefixLive + hex.EncodeToString(prefixBytes)
	plaintext := prefix + "_" + encoded

	return GeneratedToken{
		Plaintext: plaintext,
		Prefix:    prefix,
		Hash:      HashToken(plaintext),
	}, nil
}

// GenerateResetToken mints a single-use password reset token and its SHA-256 hash.
func GenerateResetToken() (plaintext, hash string, err error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", fmt.Errorf("generate reset token: %w", err)
	}
	plaintext = base64.RawURLEncoding.EncodeToString(raw)
	return plaintext, HashToken(plaintext), nil
}

// HashToken returns the lowercase hex SHA-256 digest of plaintext.
func HashToken(plaintext string) string {
	sum := sha256.Sum256([]byte(plaintext))
	return hex.EncodeToString(sum[:])
}

// ConstantTimeHashEqual compares two non-empty hash strings in constant time.
func ConstantTimeHashEqual(a, b string) bool {
	if len(a) != len(b) || len(a) == 0 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// ExtractBearerToken parses an HTTP Authorization header for a Bearer token.
func ExtractBearerToken(authHeader string) (string, bool) {
	scheme, token, ok := strings.Cut(strings.TrimSpace(authHeader), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return "", false
	}
	return token, true
}

// ValidateScopes deduplicates and validates requested API token scopes.
func ValidateScopes(scopes []string) ([]string, error) {
	if len(scopes) == 0 {
		return nil, errors.New("at least one scope is required")
	}
	seen := make(map[string]struct{}, len(scopes))
	out := make([]string, 0, len(scopes))
	for _, s := range scopes {
		s = strings.TrimSpace(s)
		if !slices.Contains(ValidScopes, s) {
			return nil, fmt.Errorf("unknown token scope %q", s)
		}
		if _, dup := seen[s]; !dup {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	return out, nil
}

// HasScope reports whether granted contains required or the wildcard admin:* scope.
func HasScope(granted []string, required string) bool {
	return slices.Contains(granted, "admin:*") || slices.Contains(granted, required)
}
