package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
)

const (
	sessionTokenBytes = 32
	inviteAlphabet    = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
	inviteGroupCount  = 3
	inviteGroupLen    = 4
)

// GenerateSessionToken creates an opaque session token and its SHA-256 hex digest.
func GenerateSessionToken() (raw string, hash string, err error) {
	buf := make([]byte, sessionTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("auth: generate session token: %w", err)
	}

	raw = base64.RawURLEncoding.EncodeToString(buf)
	return raw, HashSessionToken(raw), nil
}

// HashSessionToken returns the SHA-256 hex digest for a raw session token.
func HashSessionToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// GenerateInviteCode generates an unambiguous human-readable team invite code.
func GenerateInviteCode() (string, error) {
	alphabetLen := big.NewInt(int64(len(inviteAlphabet)))
	var groups [inviteGroupCount]string

	for g := range inviteGroupCount {
		var b strings.Builder
		b.Grow(inviteGroupLen)
		for range inviteGroupLen {
			n, err := rand.Int(rand.Reader, alphabetLen)
			if err != nil {
				return "", fmt.Errorf("auth: generate invite code: %w", err)
			}
			b.WriteByte(inviteAlphabet[n.Int64()])
		}
		groups[g] = b.String()
	}

	return "HYMN-" + strings.Join(groups[:], "-"), nil
}
