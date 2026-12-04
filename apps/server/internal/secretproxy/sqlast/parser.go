package sqlast

import (
	"fmt"
	"strconv"
	"strings"
)

// DefaultMaxRows caps SELECT result sizes when no smaller LIMIT is specified.
const DefaultMaxRows = 200

// AnalysisResult describes the classified SQL statement and any safety rewrite.
type AnalysisResult struct {
	StatementKind string
	IsReadOnly    bool
	ActionClass   string // "read" | "write"
	Rewritten     bool
	RewrittenSQL  string
}

// AnalyzeAndRewrite parses SQL, detects multi-statements/writable CTEs/DML/DDL, and enforces LIMIT <= maxRows on read-only SELECTs.
func AnalyzeAndRewrite(sql string, maxRows int, readOnly bool) (AnalysisResult, error) {
	if maxRows <= 0 {
		maxRows = DefaultMaxRows
	}

	tokens, err := Lex(sql)
	if err != nil {
		return AnalysisResult{}, err
	}

	// Exclude trailing TokEOF.
	if len(tokens) <= 1 {
		return AnalysisResult{}, fmt.Errorf("%w: empty SQL statement", ErrInvalidSQL)
	}
	toks := tokens[:len(tokens)-1]

	// Enforce single statement: optional single trailing semicolon only.
	endTrim := len(sql)
	for i, t := range toks {
		if t.Kind == TokSemicolon {
			if i != len(toks)-1 {
				return AnalysisResult{}, fmt.Errorf("%w: multi-statement SQL is forbidden", ErrPolicyBlocked)
			}
			endTrim = t.Start
			toks = toks[:i]
			break
		}
	}
	if len(toks) == 0 {
		return AnalysisResult{}, fmt.Errorf("%w: empty SQL statement", ErrInvalidSQL)
	}

	cleanSQL := strings.TrimSpace(sql[:endTrim])
	res, err := analyzeStatementTokens(sql, cleanSQL, toks, maxRows, true)
	if err != nil {
		return AnalysisResult{}, err
	}
	if readOnly && !res.IsReadOnly {
		return AnalysisResult{}, fmt.Errorf("%w: statement %s is not permitted in read-only mode", ErrPolicyBlocked, res.StatementKind)
	}
	return res, nil
}

func analyzeStatementTokens(fullSQL, cleanSQL string, toks []Token, maxRows int, allowLimitRewrite bool) (AnalysisResult, error) {
	if len(toks) == 0 {
		return AnalysisResult{}, fmt.Errorf("%w: empty SQL statement", ErrInvalidSQL)
	}

	idx := 0
	hasWritableCTE := false

	// Parse optional WITH [RECURSIVE] CTEs.
	if toks[idx].Kind == TokWord && toks[idx].Upper == "WITH" {
		nextIdx, writable, err := parseWithClause(fullSQL, toks, idx, maxRows)
		if err != nil {
			return AnalysisResult{}, err
		}
		idx = nextIdx
		hasWritableCTE = writable
		if idx >= len(toks) {
			return AnalysisResult{}, fmt.Errorf("%w: missing main statement after WITH clause", ErrInvalidSQL)
		}
	}

	mainToks := toks[idx:]
	first := mainToks[0]

	// Handle parenthesized SELECT e.g. (SELECT 1) UNION (SELECT 2)
	if first.Kind == TokLParen {
		return analyzeSelectFamily(fullSQL, cleanSQL, mainToks, maxRows, hasWritableCTE, allowLimitRewrite)
	}

	if first.Kind != TokWord {
		return AnalysisResult{}, fmt.Errorf("%w: unexpected leading token %q", ErrInvalidSQL, first.Raw)
	}

	switch first.Upper {
	case "SELECT", "VALUES":
		return analyzeSelectFamily(fullSQL, cleanSQL, mainToks, maxRows, hasWritableCTE, allowLimitRewrite)

	case "SHOW":
		if hasWritableCTE {
			return AnalysisResult{}, fmt.Errorf("%w: invalid WITH before SHOW", ErrInvalidSQL)
		}
		return AnalysisResult{
			StatementKind: "SHOW",
			IsReadOnly:    true,
			ActionClass:   "read",
			Rewritten:     false,
			RewrittenSQL:  cleanSQL,
		}, nil

	case "EXPLAIN":
		if hasWritableCTE {
			return AnalysisResult{}, fmt.Errorf("%w: invalid WITH before EXPLAIN", ErrInvalidSQL)
		}
		innerIdx := skipExplainOptions(mainToks, 1)
		if innerIdx >= len(mainToks) {
			return AnalysisResult{}, fmt.Errorf("%w: EXPLAIN missing target statement", ErrInvalidSQL)
		}
		innerToks := mainToks[innerIdx:]
		innerClean := strings.TrimSpace(fullSQL[innerToks[0].Start:innerToks[len(innerToks)-1].End])
		innerRes, err := analyzeStatementTokens(fullSQL, innerClean, innerToks, maxRows, false)
		if err != nil {
			return AnalysisResult{}, err
		}
		if !innerRes.IsReadOnly {
			return AnalysisResult{
				StatementKind: "EXPLAIN_" + innerRes.StatementKind,
				IsReadOnly:    false,
				ActionClass:   "write",
				Rewritten:     false,
				RewrittenSQL:  cleanSQL,
			}, nil
		}
		return AnalysisResult{
			StatementKind: "EXPLAIN",
			IsReadOnly:    true,
			ActionClass:   "read",
			Rewritten:     false,
			RewrittenSQL:  cleanSQL,
		}, nil

	default:
		return AnalysisResult{
			StatementKind: first.Upper,
			IsReadOnly:    false,
			ActionClass:   "write",
			Rewritten:     false,
			RewrittenSQL:  cleanSQL,
		}, nil
	}
}

func parseWithClause(fullSQL string, toks []Token, start int, maxRows int) (int, bool, error) {
	i := start + 1
	if i < len(toks) && toks[i].Kind == TokWord && toks[i].Upper == "RECURSIVE" {
		i++
	}
	hasWritable := false

	for {
		if i >= len(toks) {
			return 0, false, fmt.Errorf("%w: incomplete WITH clause", ErrInvalidSQL)
		}
		if toks[i].Kind != TokWord && toks[i].Kind != TokQuotedIdent {
			return 0, false, fmt.Errorf("%w: expected CTE name", ErrInvalidSQL)
		}
		i++

		// Optional CTE column list: (col1, col2, ...)
		if i < len(toks) && toks[i].Kind == TokLParen {
			closeCol, err := findMatchingRParen(toks, i)
			if err != nil {
				return 0, false, err
			}
			i = closeCol + 1
		}

		if i >= len(toks) || toks[i].Kind != TokWord || toks[i].Upper != "AS" {
			return 0, false, fmt.Errorf("%w: expected AS in CTE definition", ErrInvalidSQL)
		}
		i++

		// Optional [NOT] MATERIALIZED
		if i < len(toks) && toks[i].Kind == TokWord && toks[i].Upper == "NOT" {
			i++
		}
		if i < len(toks) && toks[i].Kind == TokWord && toks[i].Upper == "MATERIALIZED" {
			i++
		}

		if i >= len(toks) || toks[i].Kind != TokLParen {
			return 0, false, fmt.Errorf("%w: expected parenthesized CTE query", ErrInvalidSQL)
		}
		closeBody, err := findMatchingRParen(toks, i)
		if err != nil {
			return 0, false, err
		}
		cteBody := toks[i+1 : closeBody]
		if len(cteBody) == 0 {
			return 0, false, fmt.Errorf("%w: empty CTE query", ErrInvalidSQL)
		}
		cteClean := strings.TrimSpace(fullSQL[cteBody[0].Start:cteBody[len(cteBody)-1].End])
		cteRes, err := analyzeStatementTokens(fullSQL, cteClean, cteBody, maxRows, false)
		if err != nil {
			return 0, false, err
		}
		if !cteRes.IsReadOnly {
			hasWritable = true
		}

		i = closeBody + 1
		if i < len(toks) && toks[i].Kind == TokComma {
			i++
			continue
		}
		break
	}

	return i, hasWritable, nil
}

func analyzeSelectFamily(fullSQL, cleanSQL string, mainToks []Token, maxRows int, hasWritableCTE, allowLimitRewrite bool) (AnalysisResult, error) {
	if hasWritableCTE {
		return AnalysisResult{
			StatementKind: "WITH_DML",
			IsReadOnly:    false,
			ActionClass:   "write",
			Rewritten:     false,
			RewrittenSQL:  cleanSQL,
		}, nil
	}

	if hasSelectIntoOrLocking(mainToks) {
		return AnalysisResult{
			StatementKind: "SELECT_MUTATING",
			IsReadOnly:    false,
			ActionClass:   "write",
			Rewritten:     false,
			RewrittenSQL:  cleanSQL,
		}, nil
	}

	if !allowLimitRewrite {
		return AnalysisResult{
			StatementKind: "SELECT",
			IsReadOnly:    true,
			ActionClass:   "read",
			Rewritten:     false,
			RewrittenSQL:  cleanSQL,
		}, nil
	}

	rewrittenSQL, rewritten := rewriteOuterSelectLimit(fullSQL, cleanSQL, mainToks, maxRows)
	return AnalysisResult{
		StatementKind: "SELECT",
		IsReadOnly:    true,
		ActionClass:   "read",
		Rewritten:     rewritten,
		RewrittenSQL:  rewrittenSQL,
	}, nil
}

func hasSelectIntoOrLocking(toks []Token) bool {
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t.Kind != TokWord {
			continue
		}
		if t.Upper == "INTO" {
			return true
		}
		if t.Upper == "FOR" && i+1 < len(toks) && toks[i+1].Kind == TokWord {
			next := toks[i+1].Upper
			if next == "UPDATE" || next == "SHARE" {
				return true
			}
			if next == "NO" && i+3 < len(toks) && toks[i+2].Upper == "KEY" && toks[i+3].Upper == "UPDATE" {
				return true
			}
			if next == "KEY" && i+2 < len(toks) && toks[i+2].Upper == "SHARE" {
				return true
			}
		}
		// Inspect nested subqueries too if someone placed DML verbs inside parens.
		if t.Upper == "INSERT" || t.Upper == "UPDATE" || t.Upper == "DELETE" || t.Upper == "DROP" || t.Upper == "ALTER" || t.Upper == "TRUNCATE" || t.Upper == "CREATE" || t.Upper == "GRANT" || t.Upper == "REVOKE" || t.Upper == "COPY" {
			if i == 0 || toks[i-1].Kind == TokLParen {
				return true
			}
		}
	}
	return false
}

func rewriteOuterSelectLimit(fullSQL, cleanSQL string, mainToks []Token, maxRows int) (string, bool) {
	depth := 0
	limitTokIdx := -1
	fetchCountIdx := -1

	for i := 0; i < len(mainToks); i++ {
		t := mainToks[i]
		switch t.Kind {
		case TokLParen:
			depth++
			continue
		case TokRParen:
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth != 0 || t.Kind != TokWord {
			continue
		}
		if t.Upper == "LIMIT" {
			limitTokIdx = i
		}
		if t.Upper == "FETCH" && i+2 < len(mainToks) && mainToks[i+1].Kind == TokWord && (mainToks[i+1].Upper == "FIRST" || mainToks[i+1].Upper == "NEXT") {
			if mainToks[i+2].Kind == TokNumber {
				fetchCountIdx = i + 2
			}
		}
	}

	if limitTokIdx >= 0 {
		if limitTokIdx+1 >= len(mainToks) {
			return cleanSQL + " " + strconv.Itoa(maxRows), true
		}
		valTok := mainToks[limitTokIdx+1]
		if valTok.Kind == TokNumber {
			n, err := strconv.ParseInt(valTok.Raw, 10, 64)
			if err == nil && n >= 0 && n <= int64(maxRows) {
				return cleanSQL, false
			}
			return replaceSpan(fullSQL, mainToks, valTok.Start, valTok.End, strconv.Itoa(maxRows)), true
		}
		// Non-numeric LIMIT (e.g. LIMIT ALL, LIMIT NULL, LIMIT $1) -> clamp deterministically.
		endIdx := limitTokIdx + 1
		for endIdx+1 < len(mainToks) {
			nxt := mainToks[endIdx+1]
			if nxt.Kind == TokWord && (nxt.Upper == "OFFSET" || nxt.Upper == "FOR" || nxt.Upper == "UNION" || nxt.Upper == "INTERSECT" || nxt.Upper == "EXCEPT") {
				break
			}
			endIdx++
		}
		return replaceSpan(fullSQL, mainToks, valTok.Start, mainToks[endIdx].End, strconv.Itoa(maxRows)), true
	}

	if fetchCountIdx >= 0 {
		valTok := mainToks[fetchCountIdx]
		n, err := strconv.ParseInt(valTok.Raw, 10, 64)
		if err == nil && n >= 0 && n <= int64(maxRows) {
			return cleanSQL, false
		}
		return replaceSpan(fullSQL, mainToks, valTok.Start, valTok.End, strconv.Itoa(maxRows)), true
	}

	return cleanSQL + " LIMIT " + strconv.Itoa(maxRows), true
}

func replaceSpan(fullSQL string, mainToks []Token, spanStart, spanEnd int, replacement string) string {
	stmtEnd := mainToks[len(mainToks)-1].End
	if spanStart < 0 || spanEnd > stmtEnd || spanStart > spanEnd {
		return fullSQL[:stmtEnd]
	}
	return strings.TrimSpace(fullSQL[:spanStart] + replacement + fullSQL[spanEnd:stmtEnd])
}

func findMatchingRParen(toks []Token, openIdx int) (int, error) {
	depth := 0
	for i := openIdx; i < len(toks); i++ {
		switch toks[i].Kind {
		case TokLParen:
			depth++
		case TokRParen:
			depth--
			if depth == 0 {
				return i, nil
			}
		}
	}
	return 0, fmt.Errorf("%w: unclosed parenthesis", ErrInvalidSQL)
}

func skipExplainOptions(toks []Token, start int) int {
	i := start
	if i < len(toks) && toks[i].Kind == TokLParen {
		if closeIdx, err := findMatchingRParen(toks, i); err == nil {
			return closeIdx + 1
		}
	}
	for i < len(toks) && toks[i].Kind == TokWord {
		switch toks[i].Upper {
		case "ANALYZE", "ANALYSE", "VERBOSE", "COSTS", "SETTINGS", "BUFFERS", "WAL", "TIMING", "SUMMARY", "MEMORY":
			i++
		case "FORMAT":
			i++
			if i < len(toks) {
				i++
			}
		default:
			return i
		}
	}
	return i
}
