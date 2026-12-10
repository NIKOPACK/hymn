package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hymn-dev/hymn/apps/server/internal/crypto"
	"github.com/hymn-dev/hymn/apps/server/internal/store/sqlcdb"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func TestPostgresMigration00004DownAndUp(t *testing.T) {
	dbURL := os.Getenv("HYMN_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("HYMN_TEST_DATABASE_URL not set")
	}

	ctx := context.Background()
	pool, db := newIsolatedMigrationDB(t, dbURL)
	defer func() { _ = db.Close() }()

	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("initial Migrate() error = %v", err)
	}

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

func newIsolatedMigrationDB(t *testing.T, dbURL string) (*pgxpool.Pool, *sql.DB) {
	t.Helper()
	poolConfig, err := pgxpool.ParseConfig(dbURL)
	if err != nil {
		t.Fatal(err)
	}
	adminConfig := *poolConfig
	adminConfig.ConnConfig = poolConfig.ConnConfig.Copy()
	adminConfig.MaxConns = 2
	admin, err := pgxpool.NewWithConfig(context.Background(), &adminConfig)
	if err != nil {
		t.Fatal(err)
	}
	databaseName := "hymn_migration_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.Exec(context.Background(), "CREATE DATABASE "+databaseName); err != nil {
		admin.Close()
		t.Fatalf("create isolated migration database: %v", err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = $1", databaseName)
		_, _ = admin.Exec(context.Background(), "DROP DATABASE "+databaseName)
		admin.Close()
	})
	testConfig := *poolConfig
	testConfig.ConnConfig = poolConfig.ConnConfig.Copy()
	testConfig.ConnConfig.Database = databaseName
	testConfig.MaxConns = 8
	testPool, err := pgxpool.NewWithConfig(context.Background(), &testConfig)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(testPool.Close)
	db := stdlib.OpenDBFromPool(testPool)
	return testPool, db
}

func TestPostgresMigration00021ScrubsLegacyDiagnostics(t *testing.T) {
	dbURL := os.Getenv("HYMN_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("HYMN_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, db := newIsolatedMigrationDB(t, dbURL)
	defer func() { _ = db.Close() }()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := goose.DownToContext(ctx, db, "migrations", 20); err != nil {
		t.Fatal(err)
	}

	repo := NewPostgresRepository(pool)
	user, err := repo.RegisterUser(ctx, RegisterUserParams{
		Email: uuid.NewString() + "@example.test", DisplayName: "Migration fixture", PasswordHash: "fixture",
	})
	if err != nil {
		t.Fatal(err)
	}
	team, err := repo.CreateTeam(ctx, CreateTeamParams{
		UserID: user.ID, Name: "Migration fixture", GitProvider: "github",
		ModelAuthMode: "byos", ByosAccountSharing: "strict_personal",
	})
	if err != nil {
		t.Fatal(err)
	}
	const (
		plain   = "synthetic-value"
		url     = "https://example.test/keep?api_key=" + plain + "&view=keep"
		array   = `[{"message":"keep","api_key":"synthetic-value"}]`
		summary = "keep password=" + plain
	)
	var ids []string
	for range 17 { // Cross the migration's 16-record page boundary.
		bug, err := repo.CreateBugReportWithTask(ctx, CreateBugReportParams{
			TeamID: team.ID, ReporterMemberID: team.CurrentMemberID, Title: "keep", Priority: "medium",
		})
		if err != nil {
			t.Fatal(err)
		}
		id, err := parseUUID(bug.ID)
		if err != nil {
			t.Fatal(err)
		}
		err = repo.queries.ReplaceBugDiagnostics(ctx, sqlcdb.ReplaceBugDiagnosticsParams{
			ID: id, PreviewUrl: url, AiFixPreviewUrl: url, ConsoleErrorsJson: array,
			NetworkErrorsJson: array, ReplayEventsJson: array, ReplaySummary: summary, AiFixPromptSummary: summary,
		})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, bug.ID)
	}
	if err := goose.UpToContext(ctx, db, "migrations", 21); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		bug, err := repo.GetBugReport(ctx, team.ID, id)
		if err != nil {
			t.Fatal(err)
		}
		for _, value := range []string{bug.PreviewURL, bug.AIFixPreviewURL, bug.ConsoleErrorsJSON, bug.NetworkErrorsJSON, bug.ReplayEventsJSON, bug.ReplaySummary, bug.AIFixPromptSummary} {
			if strings.Contains(value, plain) || !strings.Contains(value, "keep") {
				t.Fatalf("migration did not scrub and preserve diagnostics for bug %s", id)
			}
		}
		for _, value := range []string{bug.ConsoleErrorsJSON, bug.NetworkErrorsJSON, bug.ReplayEventsJSON} {
			if !json.Valid([]byte(value)) {
				t.Fatalf("migration produced invalid JSON for bug %s", id)
			}
		}
	}
}

func TestPostgresMigrationProtectsOpenApprovals(t *testing.T) {
	dbURL := os.Getenv("HYMN_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("HYMN_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, db := newIsolatedMigrationDB(t, dbURL)
	defer func() { _ = db.Close() }()
	// Empty installations can migrate without a master key.
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := goose.DownToContext(ctx, db, "migrations", 21); err != nil {
		t.Fatal(err)
	}
	repo := NewPostgresRepository(pool)
	user, err := repo.RegisterUser(ctx, RegisterUserParams{
		Email: uuid.NewString() + "@example.test", DisplayName: "Approval fixture", PasswordHash: "fixture",
	})
	if err != nil {
		t.Fatal(err)
	}
	team, err := repo.CreateTeam(ctx, CreateTeamParams{UserID: user.ID, Name: "Approvals", GitProvider: "github", ModelAuthMode: "byos", ByosAccountSharing: "strict_personal"})
	if err != nil {
		t.Fatal(err)
	}
	const raw = `{"sql":"SELECT 'synthetic-fixture'"}`
	now := time.Now().UTC()
	params := CreateApprovalRequestParams{TeamID: team.ID, RequesterMemberID: team.CurrentMemberID, Kind: "sql", ResourceName: "test", PermissionNodePath: "/team/resources", ExpiresAt: now.Add(time.Hour), RequestPayloadJSON: raw}
	create := func(p CreateApprovalRequestParams) string {
		t.Helper()
		r, err := repo.CreateApprovalRequest(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		return r.ID
	}
	load := func(id string) ApprovalRequestRecord {
		t.Helper()
		r, err := repo.GetApprovalRequest(ctx, team.ID, id)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	pending, approved := create(params), create(params)
	_, err = repo.DecideApprovalRequest(ctx, DecideApprovalRequestParams{TeamID: team.ID, ApprovalID: approved, DecidedByMemberID: team.CurrentMemberID, Decision: "approved", Now: now})
	if err != nil {
		t.Fatal(err)
	}
	expiredParams := params
	if err := pool.QueryRow(ctx, "SELECT clock_timestamp() - interval '1 minute'").Scan(&expiredParams.ExpiresAt); err != nil {
		t.Fatal(err)
	}
	expired := create(expiredParams)
	sealer, err := crypto.NewAESGCMSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	if err != nil {
		t.Fatal(err)
	}
	sealedParams := params
	sealedParams.RequestPayloadJSON, err = sealer.Seal(raw)
	if err != nil {
		t.Fatal(err)
	}
	presealed := create(sealedParams)

	if err := Migrate(ctx, pool); !errors.Is(err, crypto.ErrMasterKeyNotConfigured) {
		t.Fatalf("missing key: %v", err)
	}
	if load(pending).RequestPayloadJSON != raw || load(approved).Status != "approved" {
		t.Fatal("missing key changed a live approval")
	}
	if _, err := repo.CreateApprovalRequest(ctx, params); err == nil {
		t.Fatal("new plaintext allowed during transition")
	}
	if err := MigrateWithSealer(ctx, pool, sealer); err != nil {
		t.Fatal(err)
	}
	for id, status := range map[string]string{pending: "pending", approved: "approved"} {
		r := load(id)
		plain, err := sealer.Open(r.RequestPayloadJSON)
		if err != nil || plain != raw || r.Status != status {
			t.Fatalf("failed to preserve %s approval", status)
		}
	}
	if r := load(expired); r.Status != "expired" || r.RequestPayloadJSON != "{}" {
		t.Fatal("expired legacy payload retained")
	}
	if load(presealed).RequestPayloadJSON != sealedParams.RequestPayloadJSON {
		t.Fatal("already sealed approval changed")
	}
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateApprovalRequest(ctx, params); err == nil {
		t.Fatal("new plaintext accepted after upgrade")
	}
	if got := load(create(sealedParams)); got.RequestPayloadJSON != sealedParams.RequestPayloadJSON {
		t.Fatal("sealed approval changed")
	}
}
