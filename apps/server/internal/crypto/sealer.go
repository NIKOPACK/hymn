// Package crypto provides AES-256-GCM secret sealing for persisted upstream credentials.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	cipherPrefix = "v1:"
	aes256KeyLen = 32
)

var (
	// ErrMasterKeyNotConfigured indicates HYMN_MASTER_KEY is unset when sealing or opening secrets.
	ErrMasterKeyNotConfigured = errors.New("crypto: HYMN_MASTER_KEY is not configured")
	// ErrInvalidMasterKey indicates HYMN_MASTER_KEY is not a valid 32-byte base64 key.
	ErrInvalidMasterKey = errors.New("crypto: HYMN_MASTER_KEY must decode to 32 bytes")
	// ErrInvalidCiphertext indicates a malformed or tampered secret payload.
	ErrInvalidCiphertext = errors.New("crypto: invalid ciphertext")
)

// Sealer encrypts and decrypts sensitive tokens at rest.
type Sealer interface {
	Seal(plaintext string) (string, error)
	Open(ciphertext string) (string, error)
}

type aesGCMSealer struct {
	key []byte
}

// ValidateBase64MasterKey validates that raw decodes to a 32-byte AES-256 key.
func ValidateBase64MasterKey(raw string) ([]byte, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, ErrMasterKeyNotConfigured
	}
	decoded, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil {
		decoded, err = base64.RawStdEncoding.DecodeString(trimmed)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidMasterKey, err)
		}
	}
	if len(decoded) != aes256KeyLen {
		return nil, fmt.Errorf("%w: got %d bytes", ErrInvalidMasterKey, len(decoded))
	}
	return decoded, nil
}

// NewAESGCMSealer constructs an AES-256-GCM Sealer, or a fail-closed sealer if base64Key is empty.
func NewAESGCMSealer(base64Key string) (Sealer, error) {
	if strings.TrimSpace(base64Key) == "" {
		return &aesGCMSealer{}, nil
	}
	key, err := ValidateBase64MasterKey(base64Key)
	if err != nil {
		return nil, err
	}
	return &aesGCMSealer{key: key}, nil
}

func (s *aesGCMSealer) Seal(plaintext string) (string, error) {
	if len(s.key) != aes256KeyLen {
		return "", ErrMasterKeyNotConfigured
	}
	block, err := aes.NewCipher(s.key)
	if err != nil {
		return "", fmt.Errorf("crypto: new cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("crypto: new gcm: %w", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("crypto: nonce: %w", err)
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return cipherPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

func (s *aesGCMSealer) Open(ciphertext string) (string, error) {
	if len(s.key) != aes256KeyLen {
		return "", ErrMasterKeyNotConfigured
	}
	if !strings.HasPrefix(ciphertext, cipherPrefix) {
		return "", ErrInvalidCiphertext
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(ciphertext, cipherPrefix))
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidCiphertext, err)
	}
	block, err := aes.NewCipher(s.key)
	if err != nil {
		return "", fmt.Errorf("crypto: new cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("crypto: new gcm: %w", err)
	}
	nonceSize := gcm.NonceSize()
	if len(raw) < nonceSize {
		return "", ErrInvalidCiphertext
	}
	nonce, payload := raw[:nonceSize], raw[nonceSize:]
	plain, err := gcm.Open(nil, nonce, payload, nil)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidCiphertext, err)
	}
	return string(plain), nil
}
