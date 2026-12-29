package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	argonMemory      uint32 = 65536
	argonIterations  uint32 = 3
	argonParallelism uint8  = 2
	argonSaltLen            = 16
	argonKeyLen      uint32 = 32
	maxPasswordBytes        = 128
)

// PasswordHasher abstracts password hashing/verification so callers remain
// decoupled from the underlying algorithm.
type PasswordHasher interface {
	Hash(plain string) (string, error)
	Verify(plain, encoded string) (bool, error)
}

// Argon2idHasher implements PasswordHasher using Argon2id (m=65536, t=3, p=2).
type Argon2idHasher struct{}

func (Argon2idHasher) Hash(plain string) (string, error) {
	return HashPassword(plain)
}

func (Argon2idHasher) Verify(plain, encoded string) (bool, error) {
	return VerifyPassword(plain, encoded)
}

// DummyHash is a precomputed valid Argon2id hash used during login when an email
// does not exist, keeping response timing consistent to prevent enumeration.
var DummyHash = mustComputeDummyHash()

func mustComputeDummyHash() string {
	salt := make([]byte, argonSaltLen)
	hash := argon2.IDKey([]byte("dummy-timing-equalization-password"), salt, argonIterations, argonMemory, argonParallelism, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		argonMemory,
		argonIterations,
		argonParallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	)
}

// ValidatePasswordPolicy rejects empty, whitespace-only, too-short, or
// oversized (>128 byte) passwords.
func ValidatePasswordPolicy(plain string, minLen int) error {
	if minLen < 8 {
		minLen = 8
	}
	if strings.TrimSpace(plain) == "" {
		return errors.New("password must not be empty or whitespace")
	}
	if len(plain) > maxPasswordBytes {
		return fmt.Errorf("password must not exceed %d bytes", maxPasswordBytes)
	}
	if len([]rune(plain)) < minLen {
		return fmt.Errorf("password must be at least %d characters", minLen)
	}
	return nil
}

// HashPassword generates a salted Argon2id hash encoded in PHC string format.
func HashPassword(plain string) (string, error) {
	if strings.TrimSpace(plain) == "" {
		return "", errors.New("password must not be empty")
	}
	if len(plain) > maxPasswordBytes {
		return "", fmt.Errorf("password must not exceed %d bytes", maxPasswordBytes)
	}
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}

	hash := argon2.IDKey([]byte(plain), salt, argonIterations, argonMemory, argonParallelism, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		argonMemory,
		argonIterations,
		argonParallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	), nil
}

// VerifyPassword parses a PHC-formatted Argon2id hash and verifies plain using
// constant-time comparison.
func VerifyPassword(plain, encoded string) (bool, error) {
	if len(plain) > maxPasswordBytes {
		return false, nil
	}
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, errors.New("invalid argon2id hash format")
	}

	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, errors.New("unsupported argon2id version")
	}

	var memory, iterations uint32
	var parallelism uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &iterations, &parallelism); err != nil {
		return false, errors.New("invalid argon2id parameters")
	}
	if memory == 0 || iterations == 0 || parallelism == 0 {
		return false, errors.New("invalid argon2id cost parameters")
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) == 0 {
		return false, errors.New("invalid argon2id salt")
	}

	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(expected) == 0 {
		return false, errors.New("invalid argon2id digest")
	}

	derived := argon2.IDKey([]byte(plain), salt, iterations, memory, parallelism, uint32(len(expected)))
	return subtle.ConstantTimeCompare(derived, expected) == 1, nil
}
