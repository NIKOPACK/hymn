package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/hymn-dev/hymn/apps/server/internal/crypto"
	"github.com/hymn-dev/hymn/apps/server/internal/store/sqlcdb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func init() {
	goose.AddNamedMigrationNoTxContext("00023_protect_legacy_approvals.go", protectLegacyApprovals, nil)
}

func protectLegacyApprovals(ctx context.Context, db *sql.DB) error {
	sealer, _ := ctx.Value(migrationSealerKey{}).(crypto.Sealer)
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	return conn.Raw(func(raw any) error {
		driver, ok := raw.(*stdlib.Conn)
		if !ok {
			return fmt.Errorf("protecting legacy approvals requires a pgx connection")
		}
		for {
			var count int
			err := pgx.BeginFunc(ctx, driver.Conn(), func(tx pgx.Tx) error {
				q := sqlcdb.New(tx)
				rows, err := q.ListLegacyApprovalPayloads(ctx)
				if err != nil {
					return err
				}
				count = len(rows)
				for _, row := range rows {
					p := sqlcdb.ProtectLegacyApprovalPayloadParams{ID: row.ID, Status: row.Status, RequestPayloadJson: "{}"}
					if row.Status == "pending" || row.Status == "approved" {
						if row.Expired {
							p.Status = "expired"
						} else {
							if sealer == nil {
								return fmt.Errorf("upgrading unexpired legacy approvals: %w", crypto.ErrMasterKeyNotConfigured)
							}
							p.RequestPayloadJson, err = sealer.Seal(row.RequestPayloadJson)
							if err != nil {
								return fmt.Errorf("encrypting legacy approval: %w", err)
							}
						}
					}
					if err := q.ProtectLegacyApprovalPayload(ctx, p); err != nil {
						return err
					}
				}
				return nil
			})
			if err != nil || count == 0 {
				return err
			}
		}
	})
}
