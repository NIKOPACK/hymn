// Package auth provides password hashing, session token, and invite code primitives.
package auth

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	// DefaultPBKDF2Iterations is the OWASP-aligned iteration count for PBKDF2-HMAC-SHA256.
	DefaultPBKDF2Iterations = 210000
	passwordSaltLen         = 16
	passwordKeyLen          = 32
	passwordScheme          = "pbkdf2_sha256"
)

var (
	// ErrInvalidPassword indicates an empty or malformed password or hash.
	ErrInvalidPassword = errors.New("auth: invalid password")
)

// HashPassword hashes a plaintext password with PBKDF2-HMAC-SHA256 and a random salt.
func HashPassword(password string) (string, error) {
	return HashPasswordWithIterations(password, DefaultPBKDF2Iterations)
}

// HashPasswordWithIterations hashes a plaintext password using the specified iteration count.
func HashPasswordWithIterations(password string, iterations int) (string, error) {
	if len(password) == 0 {
		return "", ErrInvalidPassword
	}
	if iterations < 1 {
		return "", fmt.Errorf("auth: invalid iteration count %d", iterations)
	}

	salt := make([]byte, passwordSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("auth: generate salt: %w", err)
	}

	dk, err := pbkdf2.Key(sha256.New, password, salt, iterations, passwordKeyLen)
	if err != nil {
		return "", fmt.Errorf("auth: derive key: %w", err)
	}

	return fmt.Sprintf(
		"%s$%d$%s$%s",
		passwordScheme,
		iterations,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(dk),
	), nil
}

// VerifyPassword checks whether password matches the encoded PBKDF2-HMAC-SHA256 hash.
func VerifyPassword(password, encodedHash string) bool {
	if password == "" || encodedHash == "" {
		return false
	}

	parts := strings.Split(encodedHash, "$")
	if len(parts) != 4 || parts[0] != passwordScheme {
		return false
	}

	iterations, err := strconv.Atoi(parts[1])
	if err != nil || iterations < 1 {
		return false
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil || len(salt) == 0 {
		return false
	}

	expectedDK, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(expectedDK) == 0 {
		return false
	}

	actualDK, err := pbkdf2.Key(sha256.New, password, salt, iterations, len(expectedDK))
	if err != nil {
		return false
	}

	return subtle.ConstantTimeCompare(actualDK, expectedDK) == 1
}
