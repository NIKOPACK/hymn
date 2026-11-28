package crypto_test

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/crypto"
)

func TestAESGCMSealer(t *testing.T) {
	t.Parallel()

	keyBytes := make([]byte, 32)
	for i := range keyBytes {
		keyBytes[i] = byte(i + 1)
	}
	validKey := base64.StdEncoding.EncodeToString(keyBytes)

	t.Run("seal and open roundtrip", func(t *testing.T) {
		t.Parallel()
		sealer, err := crypto.NewAESGCMSealer(validKey)
		if err != nil {
			t.Fatalf("NewAESGCMSealer() error = %v", err)
		}

		sealed1, err := sealer.Seal("ghp_super_secret_token")
		if err != nil {
			t.Fatalf("Seal() error = %v", err)
		}
		sealed2, err := sealer.Seal("ghp_super_secret_token")
		if err != nil {
			t.Fatalf("Seal() second error = %v", err)
		}
		if sealed1 == sealed2 {
			t.Fatal("expected distinct nonces per Seal() call")
		}
		if strings.Contains(sealed1, "ghp_super_secret_token") {
			t.Fatal("sealed ciphertext contains plaintext")
		}

		plain, err := sealer.Open(sealed1)
		if err != nil {
			t.Fatalf("Open() error = %v", err)
		}
		if plain != "ghp_super_secret_token" {
			t.Fatalf("Open() = %q, want original token", plain)
		}
	})

	t.Run("tampered ciphertext fails closed", func(t *testing.T) {
		t.Parallel()
		sealer, err := crypto.NewAESGCMSealer(validKey)
		if err != nil {
			t.Fatalf("NewAESGCMSealer() error = %v", err)
		}
		sealed, _ := sealer.Seal("secret")
		tampered := sealed[:len(sealed)-2] + "AA"
		if _, err := sealer.Open(tampered); !errors.Is(err, crypto.ErrInvalidCiphertext) {
			t.Fatalf("Open(tampered) err = %v, want ErrInvalidCiphertext", err)
		}
		if _, err := sealer.Open("raw-plaintext"); !errors.Is(err, crypto.ErrInvalidCiphertext) {
			t.Fatalf("Open(raw-plaintext) err = %v, want ErrInvalidCiphertext", err)
		}
	})

	t.Run("empty key fails closed on seal and open", func(t *testing.T) {
		t.Parallel()
		sealer, err := crypto.NewAESGCMSealer("")
		if err != nil {
			t.Fatalf("NewAESGCMSealer(\"\") error = %v", err)
		}
		if _, err := sealer.Seal("secret"); !errors.Is(err, crypto.ErrMasterKeyNotConfigured) {
			t.Fatalf("Seal() err = %v, want ErrMasterKeyNotConfigured", err)
		}
		if _, err := sealer.Open("v1:AAAA"); !errors.Is(err, crypto.ErrMasterKeyNotConfigured) {
			t.Fatalf("Open() err = %v, want ErrMasterKeyNotConfigured", err)
		}
	})

	t.Run("invalid key length rejected", func(t *testing.T) {
		t.Parallel()
		shortKey := base64.StdEncoding.EncodeToString([]byte("too-short"))
		if _, err := crypto.NewAESGCMSealer(shortKey); !errors.Is(err, crypto.ErrInvalidMasterKey) {
			t.Fatalf("NewAESGCMSealer(short) err = %v, want ErrInvalidMasterKey", err)
		}
	})
}
