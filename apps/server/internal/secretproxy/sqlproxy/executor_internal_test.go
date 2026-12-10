package sqlproxy

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestSanitizePGErrorRedactsRowDetailAndPreservesSQLSTATE(t *testing.T) {
	t.Parallel()

	wrapped := fmt.Errorf("exec failed: %w", &pgconn.PgError{
		Code:    "23505",
		Message: `duplicate key value violates unique constraint "users_email_key"`,
		Detail:  "Key (email)=(alice-secret@example.com) already exists.",
		Hint:    "sensitive hint",
	})
	got := sanitizePGError(wrapped)
	want := "target database rejected query (SQLSTATE 23505)"
	if got != want {
		t.Fatalf("sanitizePGError() = %q, want %q", got, want)
	}
	for _, sensitive := range []string{"alice-secret@example.com", "sensitive hint", "users_email_key"} {
		if strings.Contains(got, sensitive) {
			t.Fatalf("sanitizePGError() leaked %q in %q", sensitive, got)
		}
	}

	unknownCode := sanitizePGError(&pgconn.PgError{Detail: "secret value"})
	if unknownCode != "target database rejected query (SQLSTATE UNKNOWN)" {
		t.Fatalf("empty SQLSTATE sanitizePGError() = %q", unknownCode)
	}
}
