package store

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func TestPostgresMigration00004DownAndUp(t *testing.T) {
	dbURL := os.Getenv("HYMN_TEST_DATABASE_URL")
	if dbURL == "" || os.Getenv("HYMN_TEST_CLEAN_DB") != "1" {
		t.Skip("HYMN_TEST_DATABASE_URL / HYMN_TEST_CLEAN_DB=1 not set; skipping destructive down/up migration test")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatalf("pgxpool.New() error = %v", err)
	}
	defer pool.Close()

	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("initial Migrate() error = %v", err)
	}

	db := stdlib.OpenDBFromPool(pool)
	defer func() {
		_ = db.Close()
	}()

	goose.SetBaseFS(migrationsFS)
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatalf("goose.SetDialect() error = %v", err)
	}
	if err := goose.DownToContext(ctx, db, "migrations", 3); err != nil {
		t.Fatalf("goose.DownToContext(3) error = %v", err)
	}
	if err := goose.UpContext(ctx, db, "migrations"); err != nil {
		t.Fatalf("goose.UpContext() error = %v", err)
	}
}
