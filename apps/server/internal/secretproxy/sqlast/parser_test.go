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

func TestMaskRowsWithProvenanceAliasesCTEAndRowJSON(t *testing.T) {
	t.Parallel()

	t.Run("alias masking via sourceColumns and SQL CTE provenance", func(t *testing.T) {
		t.Parallel()

		sqlQuery := "WITH u AS (SELECT id, api_key AS k FROM users) SELECT id, k AS safe_alias FROM u"
		cols := []string{"id", "safe_alias"}
		rows := [][]any{{int64(7), "sk-secret-value"}}

		_, outRows, masked := sqlast.MaskRowsWithProvenance(cols, nil, rows, nil, sqlQuery)
		if !slices.Equal(masked, []string{"safe_alias"}) {
			t.Fatalf("masked = %v, want [safe_alias]", masked)
		}
		if outRows[0][1] != "***" {
			t.Fatalf("aliased sensitive column = %v, want ***", outRows[0][1])
		}

		// Also verify pg_attribute sourceColumns provenance even with opaque expressions
		_, outRows2, masked2 := sqlast.MaskRowsWithProvenance([]string{"x"}, []string{"password_hash"}, [][]any{{"pw-hash-9"}}, nil, "SELECT col FROM users")
		if !slices.Equal(masked2, []string{"x"}) || outRows2[0][0] != "***" {
			t.Fatalf("sourceColumns masking failed: rows=%v masked=%v", outRows2, masked2)
		}
	})

	t.Run("whole-row serializer row_to_json and to_jsonb are masked", func(t *testing.T) {
		t.Parallel()

		sqlQuery := "SELECT id, row_to_json(users) AS payload FROM users"
		cols := []string{"id", "payload"}
		rows := [][]any{{int64(1), `{"id":1,"password_hash":"secret"}`}}

		_, outRows, masked := sqlast.MaskRowsWithProvenance(cols, nil, rows, nil, sqlQuery)
		if !slices.Equal(masked, []string{"payload"}) || outRows[0][1] != "***" {
			t.Fatalf("row_to_json masking failed: rows=%v masked=%v", outRows, masked)
		}
	})

	t.Run("CTE and derived table positional column alias lists propagate taint", func(t *testing.T) {
		t.Parallel()

		cteSQL := "WITH c(a, b) AS (SELECT id, lower(password_hash) FROM users) SELECT a, b FROM c"
		_, cteRows, cteMasked := sqlast.MaskRowsWithProvenance([]string{"a", "b"}, nil, [][]any{{int64(1), "leaked-hash"}}, nil, cteSQL)
		if !slices.Equal(cteMasked, []string{"b"}) || cteRows[0][0] != int64(1) || cteRows[0][1] != "***" {
			t.Fatalf("CTE column list masking failed: rows=%v masked=%v", cteRows, cteMasked)
		}

		derivedSQL := "SELECT a, b FROM (SELECT id, lower(password_hash) FROM users) AS t(a, b)"
		_, drvRows, drvMasked := sqlast.MaskRowsWithProvenance([]string{"a", "b"}, nil, [][]any{{int64(1), "leaked-hash"}}, nil, derivedSQL)
		if !slices.Equal(drvMasked, []string{"b"}) || drvRows[0][0] != int64(1) || drvRows[0][1] != "***" {
			t.Fatalf("derived table column list masking failed: rows=%v masked=%v", drvRows, drvMasked)
		}

		multiHopSQL := "WITH c1(x, y) AS (SELECT id, password_hash FROM users), c2(m, n) AS (SELECT x, y FROM c1) SELECT m, n FROM c2"
		_, hopRows, hopMasked := sqlast.MaskRowsWithProvenance([]string{"m", "n"}, nil, [][]any{{int64(1), "leaked-hash"}}, nil, multiHopSQL)
		if !slices.Equal(hopMasked, []string{"n"}) || hopRows[0][0] != int64(1) || hopRows[0][1] != "***" {
			t.Fatalf("multi-hop CTE column list masking failed: rows=%v masked=%v", hopRows, hopMasked)
		}
	})

	t.Run("wildcard with trailing unnamed computed sensitive expression right-aligns cleanly", func(t *testing.T) {
		t.Parallel()

		sqlQuery := "SELECT *, lower(password_hash) FROM users"
		cols := []string{"id", "email", "password_hash", "phone", "lower"}
		rows := [][]any{{int64(1), "alice@hymn.dev", "hash1", "13800138000", "hash1"}}

		_, outRows, masked := sqlast.MaskRowsWithProvenance(cols, nil, rows, nil, sqlQuery)
		wantMasked := []string{"password_hash", "phone", "lower"}
		if !slices.Equal(masked, wantMasked) {
			t.Fatalf("wildcard trailing expr masked = %v, want %v", masked, wantMasked)
		}
		if outRows[0][1] != "alice@hymn.dev" {
			t.Fatalf("non-sensitive email column was wrongly masked: %v", outRows[0][1])
		}
		if outRows[0][4] != "***" {
			t.Fatalf("computed lower(password_hash) leaked: %v", outRows[0][4])
		}

		// Multiple wildcards with sensitive expression in ambiguous middle region fail closed.
		multiWild := "SELECT *, lower(password_hash), * FROM users"
		_, multiRows, multiMasked := sqlast.MaskRowsWithProvenance(
			[]string{"id", "email", "lower", "id", "email"},
			nil,
			[][]any{{int64(1), "a@hymn.dev", "leaked", int64(1), "a@hymn.dev"}},
			nil,
			multiWild,
		)
		if multiRows[0][2] != "***" || len(multiMasked) < 3 {
			t.Fatalf("multi-wildcard fail-closed masking failed: rows=%v masked=%v", multiRows, multiMasked)
		}
	})

	t.Run("whole-row serializers and bare table alias references are masked without false positives", func(t *testing.T) {
		t.Parallel()

		wholeRowQueries := []struct {
			name string
			sql  string
			cols []string
			rows [][]any
		}{
			{
				name: "bare table alias",
				sql:  "SELECT u FROM users u",
				cols: []string{"u"},
				rows: [][]any{{"(1,alice@hymn.dev,secret)"}},
			},
			{
				name: "table alias cast to text",
				sql:  "SELECT u::text AS x FROM users u",
				cols: []string{"x"},
				rows: [][]any{{"(1,alice@hymn.dev,secret)"}},
			},
			{
				name: "CAST table alias as text",
				sql:  "SELECT CAST(u AS text) AS x FROM users u",
				cols: []string{"x"},
				rows: [][]any{{"(1,alice@hymn.dev,secret)"}},
			},
			{
				name: "json_agg whole row",
				sql:  "SELECT json_agg(u) AS x FROM users u",
				cols: []string{"x"},
				rows: [][]any{{`[{"password_hash":"secret"}]`}},
			},
			{
				name: "jsonb_agg whole row",
				sql:  "SELECT jsonb_agg(u) AS x FROM users u",
				cols: []string{"x"},
				rows: [][]any{{`[{"password_hash":"secret"}]`}},
			},
			{
				name: "json_build_object whole row",
				sql:  "SELECT json_build_object('r', u) AS x FROM users u",
				cols: []string{"x"},
				rows: [][]any{{`{"r":{"password_hash":"secret"}}`}},
			},
		}

		for _, tc := range wholeRowQueries {
			_, outRows, masked := sqlast.MaskRowsWithProvenance(tc.cols, nil, tc.rows, nil, tc.sql)
			if len(masked) != 1 || outRows[0][0] != "***" {
				t.Fatalf("%s was not masked: rows=%v masked=%v", tc.name, outRows, masked)
			}
		}

		// Non-sensitive qualified/unqualified columns with EXTRACT(... FROM ...) must NOT be falsely masked.
		safeSQL := "SELECT u.id, u.email, EXTRACT(EPOCH FROM u.created_at) AS ts FROM users u"
		_, safeRows, safeMasked := sqlast.MaskRowsWithProvenance(
			[]string{"id", "email", "ts"},
			nil,
			[][]any{{int64(1), "alice@hymn.dev", float64(1700000000)}},
			nil,
			safeSQL,
		)
		if len(safeMasked) != 0 || safeRows[0][1] != "alice@hymn.dev" {
			t.Fatalf("safe query falsely masked: rows=%v masked=%v", safeRows, safeMasked)
		}
	})

	t.Run("schema-qualified wildcards, parenthesized unions, and VALUES subqueries are masked", func(t *testing.T) {
		t.Parallel()

		// 1. Schema-qualified wildcard + trailing computed expression.
		schemaWildSQL := "SELECT public.users.*, lower(password_hash) FROM public.users"
		_, swRows, swMasked := sqlast.MaskRowsWithProvenance(
			[]string{"id", "email", "password_hash", "phone", "lower"},
			nil,
			[][]any{{int64(1), "alice@hymn.dev", "hash1", "13800138000", "hash1"}},
			nil,
			schemaWildSQL,
		)
		if !slices.Equal(swMasked, []string{"password_hash", "phone", "lower"}) || swRows[0][1] != "alice@hymn.dev" || swRows[0][4] != "***" {
			t.Fatalf("schema-qualified wildcard masking failed: rows=%v masked=%v", swRows, swMasked)
		}

		// 2. Parenthesized composite wildcard (u).* + trailing computed expression.
		parenWildSQL := "SELECT (u).*, lower(password_hash) FROM users u"
		_, pwRows, pwMasked := sqlast.MaskRowsWithProvenance(
			[]string{"id", "email", "password_hash", "phone", "lower"},
			nil,
			[][]any{{int64(1), "alice@hymn.dev", "hash1", "13800138000", "hash1"}},
			nil,
			parenWildSQL,
		)
		if !slices.Equal(pwMasked, []string{"password_hash", "phone", "lower"}) || pwRows[0][1] != "alice@hymn.dev" || pwRows[0][4] != "***" {
			t.Fatalf("parenthesized wildcard masking failed: rows=%v masked=%v", pwRows, pwMasked)
		}

		// 3. Parenthesized UNION ALL branches where branch 2 exposes sensitive column under non-sensitive branch-1 name.
		unionBothParens := "(SELECT email FROM users) UNION ALL (SELECT lower(password_hash) FROM users)"
		_, u1Rows, u1Masked := sqlast.MaskRowsWithProvenance(
			[]string{"email"},
			nil,
			[][]any{{"alice@hymn.dev"}, {"leaked-hash"}},
			nil,
			unionBothParens,
		)
		if !slices.Equal(u1Masked, []string{"email"}) || u1Rows[1][0] != "***" {
			t.Fatalf("parenthesized UNION ALL (both) leaked: rows=%v masked=%v", u1Rows, u1Masked)
		}

		unionSecondParen := "SELECT email FROM users UNION ALL (SELECT lower(password_hash) FROM users)"
		_, u2Rows, u2Masked := sqlast.MaskRowsWithProvenance(
			[]string{"email"},
			nil,
			[][]any{{"alice@hymn.dev"}, {"leaked-hash"}},
			nil,
			unionSecondParen,
		)
		if !slices.Equal(u2Masked, []string{"email"}) || u2Rows[1][0] != "***" {
			t.Fatalf("parenthesized UNION ALL (second) leaked: rows=%v masked=%v", u2Rows, u2Masked)
		}

		// 4. Top-level VALUES with scalar subquery referencing sensitive column.
		valuesSQL := "VALUES ('ok', (SELECT lower(password_hash) FROM users LIMIT 1))"
		_, vRows, vMasked := sqlast.MaskRowsWithProvenance(
			[]string{"column1", "column2"},
			nil,
			[][]any{{"ok", "leaked-hash"}},
			nil,
			valuesSQL,
		)
		if !slices.Equal(vMasked, []string{"column2"}) || vRows[0][0] != "ok" || vRows[0][1] != "***" {
			t.Fatalf("VALUES scalar subquery leaked: rows=%v masked=%v", vRows, vMasked)
		}

		// Non-sensitive VALUES scalar subquery should NOT be falsely masked.
		safeValuesSQL := "VALUES ('ok', (SELECT id FROM users LIMIT 1))"
		_, svRows, svMasked := sqlast.MaskRowsWithProvenance(
			[]string{"column1", "column2"},
			nil,
			[][]any{{"ok", int64(42)}},
			nil,
			safeValuesSQL,
		)
		if len(svMasked) != 0 || svRows[0][1] != int64(42) {
			t.Fatalf("safe VALUES scalar subquery falsely masked: rows=%v masked=%v", svRows, svMasked)
		}
	})

	t.Run("unaliased derived expressions, CASE END, inner UNION, and DML RETURNING are masked", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			sql  string
			cols []string
			src  []string
			rows [][]any
		}{
			{
				name: "unaliased LOWER(password) in derived table",
				sql:  "SELECT * FROM (SELECT LOWER(password) FROM users) sub",
				cols: []string{"lower"},
				src:  []string{""},
				rows: [][]any{{"secret-pw"}},
			},
			{
				name: "unaliased COALESCE(password, '') in CTE",
				sql:  "WITH c AS (SELECT COALESCE(password, '') FROM users) SELECT * FROM c",
				cols: []string{"coalesce"},
				src:  []string{""},
				rows: [][]any{{"secret-pw"}},
			},
			{
				name: "unaliased CASE ... END in CTE",
				sql:  "WITH c AS (SELECT CASE WHEN true THEN password ELSE '' END FROM users) SELECT * FROM c",
				cols: []string{"case"},
				src:  []string{""},
				rows: [][]any{{"secret-pw"}},
			},
			{
				name: "inner UNION ALL inheriting benign first-branch alias in derived table",
				sql:  "SELECT * FROM (SELECT '' AS benign UNION ALL SELECT password FROM users) sub",
				cols: []string{"benign"},
				src:  []string{""},
				rows: [][]any{{"secret-pw"}},
			},
			{
				name: "inner UNION ALL inheriting benign first-branch alias in CTE",
				sql:  "WITH c AS (SELECT '' AS benign UNION ALL SELECT password FROM users) SELECT benign FROM c",
				cols: []string{"benign"},
				src:  []string{""},
				rows: [][]any{{"secret-pw"}},
			},
			{
				name: "UPDATE RETURNING ROW_TO_JSON whole-row serializer",
				sql:  "UPDATE users SET updated_at = NOW() RETURNING ROW_TO_JSON(users) AS info",
				cols: []string{"info"},
				src:  []string{""},
				rows: [][]any{{`{"password":"secret"}`}},
			},
			{
				name: "UPDATE RETURNING computed sensitive expression",
				sql:  "UPDATE users SET updated_at = NOW() RETURNING LOWER(password) AS x",
				cols: []string{"x"},
				src:  []string{""},
				rows: [][]any{{"secret-pw"}},
			},
		}

		for _, tc := range cases {
			_, outRows, masked := sqlast.MaskRowsWithProvenance(tc.cols, tc.src, tc.rows, nil, tc.sql)
			if len(masked) == 0 || outRows[0][0] != "***" {
				t.Fatalf("%s leaked plaintext: rows=%v masked=%v", tc.name, outRows, masked)
			}
		}
	})
}
