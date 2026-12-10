// Package store manages PostgreSQL migrations and sqlc-generated queries.
package store

import (
	"context"
	"embed"
	"fmt"

	"github.com/hymn-dev/hymn/apps/server/internal/crypto"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Migrate applies all embedded SQL migrations to the PostgreSQL pool.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	return MigrateWithSealer(ctx, pool, nil)
}

type migrationSealerKey struct{}

// MigrateWithSealer converts legacy active approval payloads using the deployment key.
func MigrateWithSealer(ctx context.Context, pool *pgxpool.Pool, sealer crypto.Sealer) error {
	if pool == nil {
		return fmt.Errorf("store.Migrate: nil pool")
	}

	db := stdlib.OpenDBFromPool(pool)
	defer func() {
		_ = db.Close()
	}()

	goose.SetBaseFS(migrationsFS)
	if err := goose.SetDialect("postgres"); err != nil {
		return fmt.Errorf("store.Migrate: set dialect: %w", err)
	}

	if sealer != nil {
		ctx = context.WithValue(ctx, migrationSealerKey{}, sealer)
	}
	if err := goose.UpContext(ctx, db, "migrations"); err != nil {
		return fmt.Errorf("store.Migrate: apply migrations: %w", err)
	}

	return nil
}
