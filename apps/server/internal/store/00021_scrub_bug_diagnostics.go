package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/hymn-dev/hymn/apps/server/internal/replay"
	"github.com/hymn-dev/hymn/apps/server/internal/store/sqlcdb"
)

func init() {
	// Redaction cannot be undone. A rerun after interruption safely rechecks earlier rows.
	goose.AddNamedMigrationNoTxContext("00021_scrub_bug_diagnostics.go", scrubStoredBugDiagnostics, nil)
}

func scrubStoredBugDiagnostics(ctx context.Context, db *sql.DB) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	return conn.Raw(func(raw any) error {
		driver, ok := raw.(*stdlib.Conn)
		if !ok {
			return fmt.Errorf("redacting bug diagnostics requires a pgx connection")
		}
		var after pgtype.UUID
		for {
			var seen int
			err := pgx.BeginFunc(ctx, driver.Conn(), func(tx pgx.Tx) error {
				queries := sqlcdb.New(tx)
				rows, err := queries.ListBugDiagnosticsForRedaction(ctx, after)
				if err != nil {
					return err
				}
				seen = len(rows)
				for _, row := range rows {
					clean := sqlcdb.ReplaceBugDiagnosticsParams(row)
					clean.PreviewUrl = replay.ScrubURL(row.PreviewUrl)
					clean.AiFixPreviewUrl = replay.ScrubURL(row.AiFixPreviewUrl)
					clean.ReplaySummary = replay.ScrubLogText(row.ReplaySummary)
					clean.AiFixPromptSummary = replay.ScrubLogText(row.AiFixPromptSummary)
					for _, field := range []*string{&clean.ConsoleErrorsJson, &clean.NetworkErrorsJson, &clean.ReplayEventsJson} {
						*field, err = replay.ScrubJSONArraySecrets(*field)
						if err != nil {
							return fmt.Errorf("invalid stored diagnostics for bug %s: %w", formatUUID(row.ID), err)
						}
					}
					if clean != sqlcdb.ReplaceBugDiagnosticsParams(row) {
						if err := queries.ReplaceBugDiagnostics(ctx, clean); err != nil {
							return err
						}
					}
					after = row.ID
				}
				return nil
			})
			if err != nil || seen == 0 {
				return err
			}
		}
	})
}
