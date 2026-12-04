package sqlproxy_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/crypto"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/sqlproxy"
)

func TestPgxExecutorFailClosedWithoutHostOrSealer(t *testing.T) {
	t.Parallel()

	execNoSealer := sqlproxy.NewPgxExecutor(nil)
	_, err := execNoSealer.Query(context.Background(), sqlproxy.QueryRequest{
		Host:            "127.0.0.1",
		Port:            5432,
		Username:        "app",
		Database:        "app",
		EncryptedSecret: "v1:deadbeef",
		SQL:             "SELECT 1 LIMIT 1",
	})
	if !errors.Is(err, sqlproxy.ErrSourceUnavailable) {
		t.Fatalf("Query without sealer err = %v, want ErrSourceUnavailable", err)
	}

	sealer, err := crypto.NewAESGCMSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	if err != nil {
		t.Fatalf("NewAESGCMSealer err = %v", err)
	}
	sealedSecret, err := sealer.Seal("super-secret-db-password")
	if err != nil {
		t.Fatalf("Seal err = %v", err)
	}

	exec := sqlproxy.NewPgxExecutor(sealer)
	_, err = exec.Query(context.Background(), sqlproxy.QueryRequest{
		Host:            "127.0.0.1",
		Port:            1,
		Username:        "app",
		Database:        "app",
		EncryptedSecret: sealedSecret,
		SQL:             "SELECT 1 LIMIT 1",
	})
	if !errors.Is(err, sqlproxy.ErrSourceUnavailable) {
		t.Fatalf("Query unreachable port err = %v, want ErrSourceUnavailable", err)
	}
	if strings.Contains(err.Error(), "super-secret-db-password") {
		t.Fatalf("error leaked plaintext DB password: %v", err)
	}
}
