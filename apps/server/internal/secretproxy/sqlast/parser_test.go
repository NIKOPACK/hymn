package sqlast_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/sqlast"
)

func TestAnalyzeAndRewriteReadOnlyAllowAndRewrite(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name          string
		sql           string
		maxRows       int
		wantRewritten bool
		wantSQL       string
		wantKind      string
	}{
		{
			name:          "injects default limit 200",
			sql:           "SELECT id, email FROM users WHERE active = true;",
			maxRows:       200,
			wantRewritten: true,
			wantSQL:       "SELECT id, email FROM users WHERE active = true LIMIT 200",
			wantKind:      "SELECT",
		},
		{
			name:          "clamps limit exceeding maxRows",
			sql:           "SELECT id FROM orders ORDER BY id DESC LIMIT 5000 OFFSET 10",
			maxRows:       200,
			wantRewritten: true,
			wantSQL:       "SELECT id FROM orders ORDER BY id DESC LIMIT 200 OFFSET 10",
			wantKind:      "SELECT",
		},
		{
			name:          "preserves smaller limit",
			sql:           "SELECT id FROM orders LIMIT 25",
			maxRows:       200,
			wantRewritten: false,
			wantSQL:       "SELECT id FROM orders LIMIT 25",
			wantKind:      "SELECT",
		},
		{
			name:          "clamps LIMIT ALL",
			sql:           "SELECT id FROM orders LIMIT ALL",
			maxRows:       200,
			wantRewritten: true,
			wantSQL:       "SELECT id FROM orders LIMIT 200",
			wantKind:      "SELECT",
		},
		{
			name:          "allows semicolon inside single quoted string and dollar quote",
			sql:           "SELECT '; DROP TABLE users;' AS s, $tag$a;b;DROP$tag$ AS d FROM dual",
			maxRows:       200,
			wantRewritten: true,
			wantSQL:       "SELECT '; DROP TABLE users;' AS s, $tag$a;b;DROP$tag$ AS d FROM dual LIMIT 200",
			wantKind:      "SELECT",
		},
		{
			name:          "handles nested block comments and line comments",
			sql:           "/* outer /* inner ; DROP TABLE x */ */ -- line ; DROP\nSELECT \"into\" FROM tbl",
			maxRows:       200,
			wantRewritten: true,
			wantSQL:       "/* outer /* inner ; DROP TABLE x */ */ -- line ; DROP\nSELECT \"into\" FROM tbl LIMIT 200",
			wantKind:      "SELECT",
		},
		{
			name:          "read-only CTE SELECT is allowed and limited",
			sql:           "WITH recent AS (SELECT id FROM orders WHERE total > 10) SELECT * FROM recent",
			maxRows:       200,
			wantRewritten: true,
			wantSQL:       "WITH recent AS (SELECT id FROM orders WHERE total > 10) SELECT * FROM recent LIMIT 200",
			wantKind:      "SELECT",
		},
		{
			name:          "SHOW statement is allowed without LIMIT rewrite",
			sql:           "SHOW server_version;",
			maxRows:       200,
			wantRewritten: false,
			wantSQL:       "SHOW server_version",
			wantKind:      "SHOW",
		},
		{
			name:          "EXPLAIN on read-only SELECT is allowed",
			sql:           "EXPLAIN SELECT id FROM users WHERE id = 1",
			maxRows:       200,
			wantRewritten: false,
			wantSQL:       "EXPLAIN SELECT id FROM users WHERE id = 1",
			wantKind:      "EXPLAIN",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			res, err := sqlast.AnalyzeAndRewrite(tc.sql, tc.maxRows, true)
			if err != nil {
				t.Fatalf("AnalyzeAndRewrite(%q) error = %v", tc.sql, err)
			}
			if !res.IsReadOnly {
				t.Fatalf("IsReadOnly = false, want true")
			}
			if res.StatementKind != tc.wantKind {
				t.Fatalf("StatementKind = %q, want %q", res.StatementKind, tc.wantKind)
			}
			if res.Rewritten != tc.wantRewritten {
				t.Fatalf("Rewritten = %v, want %v", res.Rewritten, tc.wantRewritten)
			}
			if res.RewrittenSQL != tc.wantSQL {
				t.Fatalf("RewrittenSQL = %q, want %q", res.RewrittenSQL, tc.wantSQL)
			}
		})
	}
}

func TestAnalyzeAndRewriteBlocksDangerousStatementsUnderReadOnly(t *testing.T) {
	t.Parallel()

	blocked := []struct {
		name string
		sql  string
	}{
		{"multi-statement injection", "SELECT 1; DROP TABLE users;"},
		{"multi-statement after comment", "SELECT 1 /* ok */; DELETE FROM orders"},
		{"INSERT", "INSERT INTO users (name) VALUES ('x')"},
		{"UPDATE", "UPDATE users SET is_owner = true WHERE id = 1"},
		{"DELETE", "DELETE FROM users WHERE id = 1"},
		{"DROP", "DROP TABLE users"},
		{"ALTER", "ALTER TABLE users ADD COLUMN x TEXT"},
		{"TRUNCATE", "TRUNCATE TABLE orders"},
		{"CREATE", "CREATE TABLE evil (id INT)"},
		{"GRANT", "GRANT ALL PRIVILEGES ON ALL TABLES IN SCHEMA public TO evil"},
		{"REVOKE", "REVOKE ALL ON TABLE users FROM public"},
		{"COPY", "COPY users TO PROGRAM 'id'"},
		{"writable CTE DELETE", "WITH deleted AS (DELETE FROM orders RETURNING *) SELECT * FROM deleted"},
		{"writable CTE second item", "WITH a AS (SELECT 1), b AS (UPDATE users SET name = 'x' RETURNING *) SELECT * FROM a"},
		{"nested writable CTE", "WITH a AS (WITH b AS (INSERT INTO t VALUES (1) RETURNING *) SELECT * FROM b) SELECT * FROM a"},
		{"EXPLAIN ANALYZE DELETE", "EXPLAIN ANALYZE DELETE FROM orders WHERE id = 1"},
		{"EXPLAIN (ANALYZE) writable CTE", "EXPLAIN (ANALYZE, BUFFERS) WITH d AS (DELETE FROM orders RETURNING *) SELECT * FROM d"},
		{"SELECT INTO", "SELECT * INTO evil_copy FROM users"},
		{"FOR UPDATE", "SELECT * FROM users WHERE id = 1 FOR UPDATE"},
		{"FOR SHARE", "SELECT * FROM users WHERE id = 1 FOR SHARE"},
	}

	for _, tc := range blocked {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := sqlast.AnalyzeAndRewrite(tc.sql, 200, true)
			if !errors.Is(err, sqlast.ErrPolicyBlocked) {
				t.Fatalf("AnalyzeAndRewrite(%q) err = %v, want ErrPolicyBlocked", tc.sql, err)
			}
		})
	}
}

func TestAnalyzeAndRewriteInvalidSQL(t *testing.T) {
	t.Parallel()

	invalids := []string{
		"",
		"   -- comment only\n/* nested /* block */ */  ",
		"SELECT 'unclosed",
		"SELECT /* unclosed /* comment */",
		"SELECT $tag$unclosed",
		"SELECT \"unclosed",
	}
	for _, q := range invalids {
		_, err := sqlast.AnalyzeAndRewrite(q, 200, true)
		if !errors.Is(err, sqlast.ErrInvalidSQL) {
			t.Fatalf("AnalyzeAndRewrite(%q) err = %v, want ErrInvalidSQL", q, err)
		}
	}
}

func TestAnalyzeAndRewriteWriteClassification(t *testing.T) {
	t.Parallel()

	// When readOnly=false, single DML statements classify as IsReadOnly=false (ActionClass=write) without error,
	// while multi-statement injection is STILL blocked.
	res, err := sqlast.AnalyzeAndRewrite("UPDATE orders SET status = 'paid' WHERE id = 42", 200, false)
	if err != nil {
		t.Fatalf("AnalyzeAndRewrite(write) err = %v", err)
	}
	if res.IsReadOnly || res.ActionClass != "write" || res.StatementKind != "UPDATE" {
		t.Fatalf("unexpected write analysis: %+v", res)
	}

	if _, err := sqlast.AnalyzeAndRewrite("UPDATE orders SET status = 'paid'; DROP TABLE orders", 200, false); !errors.Is(err, sqlast.ErrPolicyBlocked) {
		t.Fatalf("multi-statement write err = %v, want ErrPolicyBlocked", err)
	}
}

func TestMaskRows(t *testing.T) {
	t.Parallel()

	cols := []string{"id", "email", "user_phone", "password_hash", "ssn", "api_key", "custom_tax_id"}
	rows := [][]any{
		{int64(1), "alice@hymn.dev", "13800138000", "hash123", "123-45-6789", "sk-live-secret", "TAX-999"},
		{int64(2), "bob@hymn.dev", nil, "hash456", nil, nil, nil},
	}

	outCols, outRows, masked := sqlast.MaskRows(cols, rows, []string{"custom_tax_id"})
	if !slices.Equal(outCols, cols) {
		t.Fatalf("outCols = %v, want %v", outCols, cols)
	}
	wantMasked := []string{"user_phone", "password_hash", "ssn", "api_key", "custom_tax_id"}
	if !slices.Equal(masked, wantMasked) {
		t.Fatalf("masked = %v, want %v", masked, wantMasked)
	}
	if outRows[0][1] != "alice@hymn.dev" {
		t.Fatalf("email should not be masked, got %v", outRows[0][1])
	}
	for _, idx := range []int{2, 3, 4, 5, 6} {
		if outRows[0][idx] != "***" {
			t.Fatalf("col %d = %v, want ***", idx, outRows[0][idx])
		}
	}
	if outRows[1][2] != nil {
		t.Fatalf("nil value should stay nil, got %v", outRows[1][2])
	}
}
