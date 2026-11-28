package auth_test

import (
	"regexp"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/auth"
)

func TestPasswordHashingAndVerification(t *testing.T) {
	t.Parallel()

	hash, err := auth.HashPasswordWithIterations("correct-horse-battery", 1000)
	if err != nil {
		t.Fatalf("HashPasswordWithIterations() error = %v", err)
	}

	tests := []struct {
		name     string
		password string
		encoded  string
		want     bool
	}{
		{
			name:     "valid password",
			password: "correct-horse-battery",
			encoded:  hash,
			want:     true,
		},
		{
			name:     "wrong password",
			password: "wrong-password",
			encoded:  hash,
			want:     false,
		},
		{
			name:     "empty password",
			password: "",
			encoded:  hash,
			want:     false,
		},
		{
			name:     "empty hash",
			password: "correct-horse-battery",
			encoded:  "",
			want:     false,
		},
		{
			name:     "malformed scheme",
			password: "correct-horse-battery",
			encoded:  "bcrypt$10$abc$def",
			want:     false,
		},
		{
			name:     "zero iterations rejected",
			password: "correct-horse-battery",
			encoded:  "pbkdf2_sha256$0$AAAA$BBBB",
			want:     false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := auth.VerifyPassword(tc.password, tc.encoded); got != tc.want {
				t.Fatalf("VerifyPassword() = %v, want %v", got, tc.want)
			}
		})
	}

	if _, emptyErr := auth.HashPasswordWithIterations("", 1000); emptyErr == nil {
		t.Fatal("HashPasswordWithIterations(\"\") expected error, got nil")
	}
}

func TestSessionTokenAndInviteCode(t *testing.T) {
	t.Parallel()

	raw1, hash1, err := auth.GenerateSessionToken()
	if err != nil {
		t.Fatalf("GenerateSessionToken() error = %v", err)
	}
	raw2, hash2, err := auth.GenerateSessionToken()
	if err != nil {
		t.Fatalf("GenerateSessionToken() second call error = %v", err)
	}

	if raw1 == "" || raw1 == raw2 {
		t.Fatalf("expected distinct non-empty session tokens")
	}
	if hash1 != auth.HashSessionToken(raw1) || hash1 == hash2 {
		t.Fatalf("session token hash mismatch or collision")
	}

	invitePattern := regexp.MustCompile(`^HYMN-[23456789A-HJ-NP-Z]{4}-[23456789A-HJ-NP-Z]{4}-[23456789A-HJ-NP-Z]{4}$`)
	code1, err := auth.GenerateInviteCode()
	if err != nil {
		t.Fatalf("GenerateInviteCode() error = %v", err)
	}
	code2, err := auth.GenerateInviteCode()
	if err != nil {
		t.Fatalf("GenerateInviteCode() second call error = %v", err)
	}

	if !invitePattern.MatchString(code1) || !invitePattern.MatchString(code2) {
		t.Fatalf("unexpected invite code format: %q %q", code1, code2)
	}
	if code1 == code2 {
		t.Fatalf("expected unique invite codes, got %q twice", code1)
	}
}
