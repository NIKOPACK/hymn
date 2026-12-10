package sqlast

import "strings"

var defaultSensitiveColumnPatterns = []string{
	"phone",
	"mobile",
	"id_card",
	"ssn",
	"password",
	"password_hash",
	"token",
	"secret",
	"api_key",
}

var wholeRowSerializerFuncs = map[string]struct{}{
	"ROW_TO_JSON":        {},
	"TO_JSON":            {},
	"TO_JSONB":           {},
	"HSTORE":             {},
	"JSON_AGG":           {},
	"JSONB_AGG":          {},
	"JSON_BUILD_OBJECT":  {},
	"JSONB_BUILD_OBJECT": {},
	"JSON_BUILD_ARRAY":   {},
	"JSONB_BUILD_ARRAY":  {},
	"ARRAY_AGG":          {},
	"RECORD_OUT":         {},
	"XMLFOREST":          {},
	"XMLELEMENT":         {},
	"ROW":                {},
}

var nonAliasKeywords = map[string]struct{}{
	"WHERE": {}, "ON": {}, "USING": {}, "JOIN": {}, "INNER": {}, "LEFT": {}, "RIGHT": {},
	"FULL": {}, "CROSS": {}, "NATURAL": {}, "OUTER": {}, "GROUP": {}, "HAVING": {},
	"WINDOW": {}, "ORDER": {}, "LIMIT": {}, "OFFSET": {}, "FETCH": {}, "FOR": {},
	"UNION": {}, "INTERSECT": {}, "EXCEPT": {}, "SET": {}, "VALUES": {}, "SELECT": {},
	"FROM": {}, "AS": {}, "ONLY": {}, "LATERAL": {}, "AND": {}, "OR": {}, "NOT": {},
	"IS": {}, "IN": {}, "LIKE": {}, "ILIKE": {}, "BETWEEN": {}, "CASE": {}, "WHEN": {},
	"THEN": {}, "ELSE": {}, "END": {}, "INTO": {}, "RETURNING": {}, "TABLESAMPLE": {},
	"WITH": {}, "DISTINCT": {}, "ALL": {},
}

// MaskRows deterministically masks sensitive columns in query results without mutating the input rows slice.
func MaskRows(columns []string, rows [][]any, extraMasked []string) ([]string, [][]any, []string) {
	return MaskRowsWithProvenance(columns, nil, rows, extraMasked, "")
}

// MaskRowsWithProvenance masks sensitive columns using output column names, database pg_attribute source columns,
// and SQL AST projection/alias provenance so renamed, CTE-aliased, wildcard-shifted, or whole-row serialized
// sensitive expressions cannot bypass masking.
func MaskRowsWithProvenance(columns []string, sourceColumns []string, rows [][]any, extraMasked []string, sql string) ([]string, [][]any, []string) {
	patterns := buildSensitivePatterns(extraMasked)
	maskedIdx := make([]bool, len(columns))

	for i, col := range columns {
		if matchesSensitivePattern(col, patterns) {
			maskedIdx[i] = true
		}
		if i < len(sourceColumns) && matchesSensitivePattern(sourceColumns[i], patterns) {
			maskedIdx[i] = true
		}
	}

	if strings.TrimSpace(sql) != "" {
		if toks, err := Lex(sql); err == nil && len(toks) > 1 {
			stmtToks := toks[:len(toks)-1]
			if len(stmtToks) > 0 && stmtToks[len(stmtToks)-1].Kind == TokSemicolon {
				stmtToks = stmtToks[:len(stmtToks)-1]
			}
			taintedAliases, outerMaskPositions, hasWildcard, hasUnaliasedSensitiveInner := analyzeSelectProvenance(stmtToks, patterns, len(columns))
			for i, col := range columns {
				if outerMaskPositions[i] {
					maskedIdx[i] = true
				}
				if hasWildcard && taintedAliases[normalizeIdentName(col)] {
					maskedIdx[i] = true
				}
				if hasWildcard && hasUnaliasedSensitiveInner {
					if i >= len(sourceColumns) || strings.TrimSpace(sourceColumns[i]) == "" {
						maskedIdx[i] = true
					}
				}
				if i < len(sourceColumns) && taintedAliases[normalizeIdentName(sourceColumns[i])] {
					maskedIdx[i] = true
				}
			}
		}
	}

	var maskedNames []string
	for i, col := range columns {
		if maskedIdx[i] {
			maskedNames = append(maskedNames, col)
		}
	}

	outRows := make([][]any, len(rows))
	for rIdx, row := range rows {
		copied := make([]any, len(row))
		for cIdx, val := range row {
			if cIdx < len(maskedIdx) && maskedIdx[cIdx] && val != nil {
				copied[cIdx] = "***"
			} else {
				copied[cIdx] = val
			}
		}
		outRows[rIdx] = copied
	}

	outCols := make([]string, len(columns))
	copy(outCols, columns)
	return outCols, outRows, maskedNames
}

func buildSensitivePatterns(extraMasked []string) []string {
	patterns := make([]string, 0, len(defaultSensitiveColumnPatterns)+len(extraMasked))
	patterns = append(patterns, defaultSensitiveColumnPatterns...)
	for _, col := range extraMasked {
		trimmed := strings.ToLower(strings.TrimSpace(col))
		if trimmed != "" {
			patterns = append(patterns, trimmed)
		}
	}
	return patterns
}

func matchesSensitivePattern(name string, patterns []string) bool {
	lower := normalizeIdentName(name)
	if lower == "" {
		return false
	}
	for _, p := range patterns {
		if lower == p || strings.Contains(lower, p) {
			return true
		}
	}
	return false
}

func normalizeIdentName(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) >= 2 && trimmed[0] == '"' && trimmed[len(trimmed)-1] == '"' {
		trimmed = strings.ReplaceAll(trimmed[1:len(trimmed)-1], `""`, `"`)
	}
	return strings.ToLower(strings.TrimSpace(trimmed))
}

type selectItemInfo struct {
	exprToks   []Token
	alias      string
	isWildcard bool
}

type positionalAliasBinding struct {
	colAliases []string
	innerLists [][]selectItemInfo
}

func analyzeSelectProvenance(toks []Token, patterns []string, numCols int) (map[string]bool, map[int]bool, bool, bool) {
	taintedAliases := make(map[string]bool)
	selectLists := collectAllSelectLists(toks)
	tableRefs := collectFromTableRefs(toks)
	positionalBindings := collectPositionalAliasBindings(toks)
	setOpGroups := collectSetOpGroups(toks)
	hasUnaliasedSensitiveInner := false

	markTaintedOutput := func(item selectItemInfo) bool {
		changed := false
		if item.alias != "" {
			if !taintedAliases[item.alias] {
				taintedAliases[item.alias] = true
				changed = true
			}
			return changed
		}
		inferred, exact := inferDefaultOutputName(item.exprToks)
		if inferred != "" {
			if !taintedAliases[inferred] {
				taintedAliases[inferred] = true
				changed = true
			}
		}
		if !exact {
			hasUnaliasedSensitiveInner = true
		}
		return changed
	}

	// Fixed-point iteration propagates taint through nested CTEs, positional column lists, set operations, and derived tables.
	iterations := len(selectLists) + len(positionalBindings) + len(setOpGroups) + 2
	for range iterations {
		changed := false
		for _, items := range selectLists {
			for _, item := range items {
				if item.isWildcard {
					continue
				}
				if itemIsSensitive(item.exprToks, patterns, taintedAliases, tableRefs) {
					if markTaintedOutput(item) {
						changed = true
					}
				}
			}
		}
		for _, group := range setOpGroups {
			if len(group) < 2 {
				continue
			}
			firstBranch := group[0]
			for _, branch := range group {
				branchHasWildcard := false
				for _, item := range branch {
					if item.isWildcard {
						branchHasWildcard = true
						break
					}
				}
				if branchHasWildcard {
					for _, firstItem := range firstBranch {
						if firstItem.isWildcard {
							hasUnaliasedSensitiveInner = true
							continue
						}
						if markTaintedOutput(firstItem) {
							changed = true
						}
					}
					continue
				}
				for idx, item := range branch {
					if idx >= len(firstBranch) {
						break
					}
					if itemIsSensitive(item.exprToks, patterns, taintedAliases, tableRefs) {
						firstItem := firstBranch[idx]
						if firstItem.isWildcard {
							hasUnaliasedSensitiveInner = true
							continue
						}
						if markTaintedOutput(firstItem) {
							changed = true
						}
					}
				}
			}
		}
		for _, binding := range positionalBindings {
			for _, innerItems := range binding.innerLists {
				hasInnerWildcard := false
				for _, item := range innerItems {
					if item.isWildcard {
						hasInnerWildcard = true
						break
					}
				}
				if hasInnerWildcard {
					for _, colAlias := range binding.colAliases {
						if !taintedAliases[colAlias] {
							taintedAliases[colAlias] = true
							changed = true
						}
					}
					continue
				}
				for idx, item := range innerItems {
					if idx >= len(binding.colAliases) {
						break
					}
					if itemIsSensitive(item.exprToks, patterns, taintedAliases, tableRefs) {
						colAlias := binding.colAliases[idx]
						if !taintedAliases[colAlias] {
							taintedAliases[colAlias] = true
							changed = true
						}
					}
				}
			}
		}
		if !changed {
			break
		}
	}

	outerMask := make(map[int]bool)
	hasWildcard := false
	outerLists := collectOuterSelectLists(toks)
	for _, items := range outerLists {
		firstWildcard := -1
		lastWildcard := -1
		wildcardCount := 0
		for idx, item := range items {
			if item.isWildcard {
				hasWildcard = true
				wildcardCount++
				if firstWildcard == -1 {
					firstWildcard = idx
				}
				lastWildcard = idx
			}
		}

		for idx, item := range items {
			if item.isWildcard {
				continue
			}
			if !itemIsSensitive(item.exprToks, patterns, taintedAliases, tableRefs) {
				continue
			}

			switch {
			case wildcardCount == 0:
				outerMask[idx] = true
			case idx < firstWildcard:
				if idx < numCols {
					outerMask[idx] = true
				} else {
					maskRange(outerMask, 0, numCols)
				}
			case idx > lastWildcard:
				suffixOffset := len(items) - idx
				colIdx := numCols - suffixOffset
				if numCols >= len(items)-wildcardCount && colIdx >= 0 && colIdx < numCols {
					outerMask[colIdx] = true
				} else {
					maskRange(outerMask, 0, numCols)
				}
			default:
				// Sensitive expression between multiple wildcards cannot be mapped to one exact column; fail closed.
				suffixItems := len(items) - 1 - lastWildcard
				end := numCols - suffixItems
				if firstWildcard >= 0 && end > firstWildcard && end <= numCols {
					maskRange(outerMask, firstWildcard, end)
				} else {
					maskRange(outerMask, 0, numCols)
				}
			}
		}
	}
	return taintedAliases, outerMask, hasWildcard, hasUnaliasedSensitiveInner
}

// inferDefaultOutputName mirrors PostgreSQL's default output column naming for unaliased SELECT expressions.
// Returns (name, exact): exact is false when PostgreSQL may pick a dynamic name (e.g. casts or operators),
// prompting wildcard queries to fail closed on computed columns.
func inferDefaultOutputName(exprToks []Token) (string, bool) {
	if len(exprToks) == 0 {
		return "", false
	}
	// Strip outer wrapping parentheses only when balanced around the full expression.
	for len(exprToks) >= 2 && exprToks[0].Kind == TokLParen {
		closeIdx, err := findMatchingRParen(exprToks, 0)
		if err != nil || closeIdx != len(exprToks)-1 {
			break
		}
		exprToks = exprToks[1 : len(exprToks)-1]
	}
	if len(exprToks) == 0 {
		return "", false
	}
	// CASE ... END -> PostgreSQL names the column "case".
	if exprToks[0].Kind == TokWord && exprToks[0].Upper == "CASE" &&
		exprToks[len(exprToks)-1].Kind == TokWord && exprToks[len(exprToks)-1].Upper == "END" {
		return "case", true
	}
	// Top-level function call: [schema.]func(...) -> PostgreSQL names the column "func" (except CAST).
	funcNameIdx := 0
	for funcNameIdx+2 < len(exprToks) &&
		(exprToks[funcNameIdx].Kind == TokWord || exprToks[funcNameIdx].Kind == TokQuotedIdent) &&
		exprToks[funcNameIdx+1].Kind == TokOperator && exprToks[funcNameIdx+1].Raw == "." {
		funcNameIdx += 2
	}
	if funcNameIdx+1 < len(exprToks) &&
		(exprToks[funcNameIdx].Kind == TokWord || exprToks[funcNameIdx].Kind == TokQuotedIdent) &&
		exprToks[funcNameIdx+1].Kind == TokLParen {
		if closeIdx, err := findMatchingRParen(exprToks, funcNameIdx+1); err == nil && closeIdx == len(exprToks)-1 {
			if exprToks[funcNameIdx].Kind == TokWord && exprToks[funcNameIdx].Upper == "CAST" {
				return "", false
			}
			return normalizeIdentName(exprToks[funcNameIdx].Raw), true
		}
	}
	// Bare or table-qualified identifier: [table.]col
	if len(exprToks) == 1 && (exprToks[0].Kind == TokWord || exprToks[0].Kind == TokQuotedIdent) {
		return normalizeIdentName(exprToks[0].Raw), true
	}
	if len(exprToks) == 3 &&
		(exprToks[0].Kind == TokWord || exprToks[0].Kind == TokQuotedIdent) &&
		exprToks[1].Kind == TokOperator && exprToks[1].Raw == "." &&
		(exprToks[2].Kind == TokWord || exprToks[2].Kind == TokQuotedIdent) {
		return normalizeIdentName(exprToks[2].Raw), true
	}
	return "?column?", false
}

// collectSetOpGroups finds UNION/INTERSECT/EXCEPT branch chains at every nesting level so
// sensitive columns in non-first branches taint the first branch's output column names.
func collectSetOpGroups(toks []Token) [][][]selectItemInfo {
	var groups [][][]selectItemInfo
	collectSetOpGroupsInSlice(toks, &groups)
	return groups
}

func collectSetOpGroupsInSlice(toks []Token, groups *[][][]selectItemInfo) {
	// Recurse into parenthesized subqueries first.
	depth := 0
	for i := 0; i < len(toks); i++ {
		if toks[i].Kind == TokLParen {
			if depth == 0 {
				if closeIdx, err := findMatchingRParen(toks, i); err == nil {
					collectSetOpGroupsInSlice(toks[i+1:closeIdx], groups)
					i = closeIdx
					continue
				}
			}
			depth++
		} else if toks[i].Kind == TokRParen && depth > 0 {
			depth--
		}
	}

	idx := skipLeadingWithClause(toks, 0)
	if idx >= len(toks) {
		return
	}
	var branches [][]selectItemInfo
	hasSetOp := false
	d := 0
	for i := idx; i < len(toks); i++ {
		switch toks[i].Kind {
		case TokLParen:
			d++
		case TokRParen:
			if d > 0 {
				d--
			}
		case TokWord:
			if d == 0 {
				switch toks[i].Upper {
				case "UNION", "INTERSECT", "EXCEPT":
					hasSetOp = true
				case "SELECT":
					items, nextIdx := parseSelectProjectionList(toks, i+1)
					if len(items) > 0 {
						branches = append(branches, items)
					}
					if nextIdx > i {
						i = nextIdx - 1
					}
				case "VALUES":
					tupleRows, nextIdx := parseValuesTuples(toks, i+1)
					if len(tupleRows) > 0 {
						branches = append(branches, tupleRows...)
					}
					if nextIdx > i {
						i = nextIdx - 1
					}
				}
			} else if isTopLevelSetOpBranch(toks, idx, i, d) {
				switch toks[i].Upper {
				case "SELECT":
					items, nextIdx := parseSelectProjectionList(toks, i+1)
					if len(items) > 0 {
						branches = append(branches, items)
					}
					if nextIdx > i {
						i = nextIdx - 1
					}
				case "VALUES":
					tupleRows, nextIdx := parseValuesTuples(toks, i+1)
					if len(tupleRows) > 0 {
						branches = append(branches, tupleRows...)
					}
					if nextIdx > i {
						i = nextIdx - 1
					}
				}
			}
		}
	}
	if hasSetOp && len(branches) >= 2 {
		*groups = append(*groups, branches)
	}
}

func maskRange(m map[int]bool, start, end int) {
	if start < 0 {
		start = 0
	}
	for i := start; i < end; i++ {
		m[i] = true
	}
}

func itemIsSensitive(exprToks []Token, patterns []string, taintedAliases map[string]bool, tableRefs map[string]bool) bool {
	for i, t := range exprToks {
		if t.Kind == TokWord {
			if _, isWholeRow := wholeRowSerializerFuncs[t.Upper]; isWholeRow && i+1 < len(exprToks) && exprToks[i+1].Kind == TokLParen {
				return true
			}
		}
		if t.Kind == TokWord || t.Kind == TokQuotedIdent {
			ident := normalizeIdentName(t.Raw)
			if matchesSensitivePattern(ident, patterns) || taintedAliases[ident] {
				return true
			}
			// Detect bare table/alias whole-row references (e.g., SELECT u, SELECT u::text, SELECT CAST(u AS text)).
			if tableRefs[ident] {
				prevDot := i > 0 && exprToks[i-1].Kind == TokOperator && exprToks[i-1].Raw == "."
				nextDot := i+1 < len(exprToks) && exprToks[i+1].Kind == TokOperator && exprToks[i+1].Raw == "."
				nextCall := i+1 < len(exprToks) && exprToks[i+1].Kind == TokLParen
				prevFromOrJoin := i > 0 && exprToks[i-1].Kind == TokWord && (exprToks[i-1].Upper == "FROM" || exprToks[i-1].Upper == "JOIN")
				if !prevDot && !nextDot && !nextCall && !prevFromOrJoin {
					return true
				}
			}
		}
	}
	return false
}

func collectAllSelectLists(toks []Token) [][]selectItemInfo {
	var lists [][]selectItemInfo
	for i := 0; i < len(toks); i++ {
		if toks[i].Kind == TokWord && (toks[i].Upper == "SELECT" || toks[i].Upper == "RETURNING") {
			items, nextIdx := parseSelectProjectionList(toks, i+1)
			if len(items) > 0 {
				lists = append(lists, items)
			}
			if nextIdx > i {
				i = nextIdx - 1
			}
		}
	}
	return lists
}

func collectPositionalAliasBindings(toks []Token) []positionalAliasBinding {
	var bindings []positionalAliasBinding

	// 1. CTE column alias lists: WITH c(a, b) AS (SELECT ...)
	for i := 0; i < len(toks); i++ {
		if toks[i].Kind != TokWord || toks[i].Upper != "WITH" {
			continue
		}
		j := i + 1
		if j < len(toks) && toks[j].Kind == TokWord && toks[j].Upper == "RECURSIVE" {
			j++
		}
		for j < len(toks) {
			if toks[j].Kind != TokWord && toks[j].Kind != TokQuotedIdent {
				break
			}
			j++
			var colAliases []string
			if j < len(toks) && toks[j].Kind == TokLParen {
				closeCol, err := findMatchingRParen(toks, j)
				if err != nil {
					break
				}
				colAliases = parseIdentList(toks[j+1 : closeCol])
				j = closeCol + 1
			}
			if j < len(toks) && toks[j].Kind == TokWord && toks[j].Upper == "AS" {
				j++
			}
			if j < len(toks) && toks[j].Kind == TokWord && toks[j].Upper == "NOT" {
				j++
			}
			if j < len(toks) && toks[j].Kind == TokWord && toks[j].Upper == "MATERIALIZED" {
				j++
			}
			if j >= len(toks) || toks[j].Kind != TokLParen {
				break
			}
			closeBody, err := findMatchingRParen(toks, j)
			if err != nil {
				break
			}
			if len(colAliases) > 0 {
				innerLists := collectOuterSelectLists(toks[j+1 : closeBody])
				if len(innerLists) > 0 {
					bindings = append(bindings, positionalAliasBinding{
						colAliases: colAliases,
						innerLists: innerLists,
					})
				}
			}
			j = closeBody + 1
			if j < len(toks) && toks[j].Kind == TokComma {
				j++
				continue
			}
			break
		}
	}

	// 2. Derived table column alias lists: FROM (SELECT ...) [AS] t(a, b)
	for i := 0; i < len(toks); i++ {
		if toks[i].Kind != TokLParen {
			continue
		}
		closeBody, err := findMatchingRParen(toks, i)
		if err != nil {
			continue
		}
		innerLists := collectOuterSelectLists(toks[i+1 : closeBody])
		if len(innerLists) == 0 {
			continue
		}
		j := closeBody + 1
		if j < len(toks) && toks[j].Kind == TokWord && toks[j].Upper == "AS" {
			j++
		}
		if j < len(toks) && isTableAliasIdent(toks[j]) {
			j++
			if j < len(toks) && toks[j].Kind == TokLParen {
				closeCol, colErr := findMatchingRParen(toks, j)
				if colErr == nil {
					colAliases := parseIdentList(toks[j+1 : closeCol])
					if len(colAliases) > 0 {
						bindings = append(bindings, positionalAliasBinding{
							colAliases: colAliases,
							innerLists: innerLists,
						})
					}
				}
			}
		}
	}

	return bindings
}

func parseIdentList(toks []Token) []string {
	var idents []string
	for _, t := range toks {
		if t.Kind == TokComma {
			continue
		}
		if t.Kind == TokWord || t.Kind == TokQuotedIdent {
			if name := normalizeIdentName(t.Raw); name != "" {
				idents = append(idents, name)
			}
		}
	}
	return idents
}

func collectFromTableRefs(toks []Token) map[string]bool {
	refs := make(map[string]bool)
	for i := 0; i < len(toks); i++ {
		if toks[i].Kind != TokWord {
			continue
		}
		switch toks[i].Upper {
		case "SELECT":
			_, fromIdx := parseSelectProjectionList(toks, i+1)
			if fromIdx >= len(toks) || toks[fromIdx].Kind != TokWord || toks[fromIdx].Upper != "FROM" {
				continue
			}
			parseFromClauseRefs(toks, fromIdx+1, refs)
		case "INTO":
			if i > 0 && toks[i-1].Kind == TokWord && toks[i-1].Upper == "INSERT" {
				parseSingleTargetTableRef(toks, i+1, refs)
			}
		case "UPDATE":
			parseSingleTargetTableRef(toks, i+1, refs)
		case "DELETE":
			j := i + 1
			if j < len(toks) && toks[j].Kind == TokWord && toks[j].Upper == "FROM" {
				j++
			}
			parseSingleTargetTableRef(toks, j, refs)
		}
	}
	return refs
}

func parseSingleTargetTableRef(toks []Token, start int, refs map[string]bool) {
	i := start
	if i < len(toks) && toks[i].Kind == TokWord && toks[i].Upper == "ONLY" {
		i++
	}
	if i >= len(toks) || (toks[i].Kind != TokWord && toks[i].Kind != TokQuotedIdent) {
		return
	}
	tableName := normalizeIdentName(toks[i].Raw)
	i++
	for i+1 < len(toks) && toks[i].Kind == TokOperator && toks[i].Raw == "." &&
		(toks[i+1].Kind == TokWord || toks[i+1].Kind == TokQuotedIdent) {
		tableName = normalizeIdentName(toks[i+1].Raw)
		i += 2
	}
	if tableName != "" {
		refs[tableName] = true
	}
	_ = consumeOptionalTableAlias(toks, i, refs)
}

func parseFromClauseRefs(toks []Token, start int, refs map[string]bool) {
	i := start
	for i < len(toks) {
		t := toks[i]
		if t.Kind == TokSemicolon || t.Kind == TokRParen {
			return
		}
		if t.Kind == TokWord && isFromClauseTerminator(t.Upper) {
			return
		}
		if t.Kind == TokComma {
			i++
			continue
		}
		if t.Kind == TokWord {
			switch t.Upper {
			case "INNER", "LEFT", "RIGHT", "FULL", "CROSS", "NATURAL", "OUTER", "JOIN", "LATERAL", "ONLY":
				i++
				continue
			case "ON":
				i = skipJoinCondition(toks, i+1)
				continue
			case "USING":
				i++
				if i < len(toks) && toks[i].Kind == TokLParen {
					if closeIdx, err := findMatchingRParen(toks, i); err == nil {
						i = closeIdx + 1
					}
				}
				continue
			}
		}

		// Subquery table source: (SELECT ...) [AS] alias [(cols)]
		if t.Kind == TokLParen {
			closeIdx, err := findMatchingRParen(toks, i)
			if err != nil {
				return
			}
			i = closeIdx + 1
			i = consumeOptionalTableAlias(toks, i, refs)
			continue
		}

		// Named table source: [schema.]table[(args)] [AS] [alias] [(cols)]
		if t.Kind == TokWord || t.Kind == TokQuotedIdent {
			tableName := normalizeIdentName(t.Raw)
			i++
			for i+1 < len(toks) && toks[i].Kind == TokOperator && toks[i].Raw == "." &&
				(toks[i+1].Kind == TokWord || toks[i+1].Kind == TokQuotedIdent) {
				tableName = normalizeIdentName(toks[i+1].Raw)
				i += 2
			}
			isFuncSource := false
			if i < len(toks) && toks[i].Kind == TokLParen {
				isFuncSource = true
				if closeIdx, err := findMatchingRParen(toks, i); err == nil {
					i = closeIdx + 1
				}
			}
			if !isFuncSource && tableName != "" {
				refs[tableName] = true
			}
			i = consumeOptionalTableAlias(toks, i, refs)
			continue
		}

		i++
	}
}

func consumeOptionalTableAlias(toks []Token, start int, refs map[string]bool) int {
	i := start
	explicitAS := false
	if i < len(toks) && toks[i].Kind == TokWord && toks[i].Upper == "AS" {
		explicitAS = true
		i++
	}
	if i < len(toks) && (explicitAS && (toks[i].Kind == TokWord || toks[i].Kind == TokQuotedIdent) || isTableAliasIdent(toks[i])) {
		if alias := normalizeIdentName(toks[i].Raw); alias != "" {
			refs[alias] = true
		}
		i++
		if i < len(toks) && toks[i].Kind == TokLParen {
			if closeIdx, err := findMatchingRParen(toks, i); err == nil {
				i = closeIdx + 1
			}
		}
	}
	return i
}

func skipJoinCondition(toks []Token, start int) int {
	depth := 0
	for i := start; i < len(toks); i++ {
		t := toks[i]
		if t.Kind == TokLParen {
			depth++
			continue
		}
		if t.Kind == TokRParen {
			if depth == 0 {
				return i
			}
			depth--
			continue
		}
		if depth == 0 {
			if t.Kind == TokComma || t.Kind == TokSemicolon {
				return i
			}
			if t.Kind == TokWord {
				if isFromClauseTerminator(t.Upper) {
					return i
				}
				switch t.Upper {
				case "JOIN", "INNER", "LEFT", "RIGHT", "FULL", "CROSS", "NATURAL":
					return i
				}
			}
		}
	}
	return len(toks)
}

func isFromClauseTerminator(upper string) bool {
	switch upper {
	case "WHERE", "GROUP", "HAVING", "WINDOW", "ORDER", "LIMIT", "OFFSET", "FETCH", "FOR", "UNION", "INTERSECT", "EXCEPT":
		return true
	default:
		return false
	}
}

func isTableAliasIdent(t Token) bool {
	if t.Kind == TokQuotedIdent {
		return true
	}
	if t.Kind != TokWord {
		return false
	}
	_, blocked := nonAliasKeywords[t.Upper]
	return !blocked
}

func collectOuterSelectLists(toks []Token) [][]selectItemInfo {
	idx := skipLeadingWithClause(toks, 0)
	if idx >= len(toks) {
		return nil
	}
	var lists [][]selectItemInfo
	depth := 0
	for i := idx; i < len(toks); i++ {
		switch toks[i].Kind {
		case TokLParen:
			depth++
		case TokRParen:
			if depth > 0 {
				depth--
			}
		case TokWord:
			if toks[i].Upper == "SELECT" && (depth == 0 || isTopLevelSetOpBranch(toks, idx, i, depth)) {
				items, nextIdx := parseSelectProjectionList(toks, i+1)
				if len(items) > 0 {
					lists = append(lists, items)
				}
				if nextIdx > i {
					i = nextIdx - 1
				}
			} else if toks[i].Upper == "VALUES" && (depth == 0 || isTopLevelSetOpBranch(toks, idx, i, depth)) {
				tupleRows, nextIdx := parseValuesTuples(toks, i+1)
				if len(tupleRows) > 0 {
					lists = append(lists, tupleRows...)
				}
				if nextIdx > i {
					i = nextIdx - 1
				}
			} else if toks[i].Upper == "RETURNING" && depth == 0 {
				items, nextIdx := parseSelectProjectionList(toks, i+1)
				if len(items) > 0 {
					lists = append(lists, items)
				}
				if nextIdx > i {
					i = nextIdx - 1
				}
			}
		}
	}
	return lists
}

// isTopLevelSetOpBranch reports whether a parenthesized SELECT/VALUES at kwIdx is a direct top-level
// query branch (e.g. "(SELECT ...) UNION ALL (SELECT ...)" or "SELECT ... UNION (SELECT ...)"),
// as opposed to a scalar/IN/FROM subquery nested inside a clause.
func isTopLevelSetOpBranch(toks []Token, bodyStart, kwIdx, depth int) bool {
	if depth <= 0 || kwIdx <= bodyStart {
		return false
	}
	k := kwIdx - 1
	openCount := 0
	for k >= bodyStart && toks[k].Kind == TokLParen {
		openCount++
		k--
	}
	if openCount != depth {
		return false
	}
	if k < bodyStart {
		return true
	}
	if toks[k].Kind == TokWord && (toks[k].Upper == "ALL" || toks[k].Upper == "DISTINCT") {
		k--
	}
	if k < bodyStart {
		return false
	}
	if toks[k].Kind == TokWord {
		switch toks[k].Upper {
		case "UNION", "INTERSECT", "EXCEPT":
			return true
		}
	}
	return false
}

func parseValuesTuples(toks []Token, start int) ([][]selectItemInfo, int) {
	i := start
	var rows [][]selectItemInfo
	for i < len(toks) && toks[i].Kind == TokLParen {
		closeIdx, err := findMatchingRParen(toks, i)
		if err != nil {
			return rows, len(toks)
		}
		inner := toks[i+1 : closeIdx]
		var items []selectItemInfo
		exprStart := 0
		d := 0
		for j := 0; j < len(inner); j++ {
			switch inner[j].Kind {
			case TokLParen:
				d++
			case TokRParen:
				if d > 0 {
					d--
				}
			case TokComma:
				if d == 0 {
					if exprStart < j {
						items = append(items, selectItemInfo{exprToks: inner[exprStart:j]})
					}
					exprStart = j + 1
				}
			}
		}
		if exprStart < len(inner) {
			items = append(items, selectItemInfo{exprToks: inner[exprStart:]})
		}
		if len(items) > 0 {
			rows = append(rows, items)
		}
		i = closeIdx + 1
		if i < len(toks) && toks[i].Kind == TokComma {
			i++
			continue
		}
		break
	}
	return rows, i
}

func skipLeadingWithClause(toks []Token, start int) int {
	i := start
	if i >= len(toks) || toks[i].Kind != TokWord || toks[i].Upper != "WITH" {
		return i
	}
	i++
	if i < len(toks) && toks[i].Kind == TokWord && toks[i].Upper == "RECURSIVE" {
		i++
	}
	for i < len(toks) {
		if toks[i].Kind != TokWord && toks[i].Kind != TokQuotedIdent {
			return i
		}
		i++
		if i < len(toks) && toks[i].Kind == TokLParen {
			closeCol, err := findMatchingRParen(toks, i)
			if err != nil {
				return len(toks)
			}
			i = closeCol + 1
		}
		if i < len(toks) && toks[i].Kind == TokWord && toks[i].Upper == "AS" {
			i++
		}
		if i < len(toks) && toks[i].Kind == TokWord && toks[i].Upper == "NOT" {
			i++
		}
		if i < len(toks) && toks[i].Kind == TokWord && toks[i].Upper == "MATERIALIZED" {
			i++
		}
		if i >= len(toks) || toks[i].Kind != TokLParen {
			return i
		}
		closeBody, err := findMatchingRParen(toks, i)
		if err != nil {
			return len(toks)
		}
		i = closeBody + 1
		if i < len(toks) && toks[i].Kind == TokComma {
			i++
			continue
		}
		break
	}
	return i
}

func parseSelectProjectionList(toks []Token, start int) ([]selectItemInfo, int) {
	i := start
	if i < len(toks) && toks[i].Kind == TokWord {
		switch toks[i].Upper {
		case "ALL":
			i++
		case "DISTINCT":
			i++
			if i+1 < len(toks) && toks[i].Kind == TokWord && toks[i].Upper == "ON" && toks[i+1].Kind == TokLParen {
				if closeIdx, err := findMatchingRParen(toks, i+1); err == nil {
					i = closeIdx + 1
				}
			}
		}
	}

	var items []selectItemInfo
	itemStart := i
	depth := 0
	for i < len(toks) {
		t := toks[i]
		if t.Kind == TokLParen {
			depth++
			i++
			continue
		}
		if t.Kind == TokRParen {
			if depth == 0 {
				break
			}
			depth--
			i++
			continue
		}
		if depth == 0 && t.Kind == TokComma {
			items = append(items, classifySelectItem(toks[itemStart:i]))
			i++
			itemStart = i
			continue
		}
		if depth == 0 && isSelectListTerminator(t) {
			break
		}
		i++
	}
	if itemStart < i {
		items = append(items, classifySelectItem(toks[itemStart:i]))
	}
	return items, i
}

func isSelectListTerminator(t Token) bool {
	if t.Kind == TokSemicolon {
		return true
	}
	if t.Kind != TokWord {
		return false
	}
	switch t.Upper {
	case "FROM", "WHERE", "GROUP", "HAVING", "WINDOW", "UNION", "INTERSECT", "EXCEPT", "ORDER", "LIMIT", "FETCH", "FOR", "INTO":
		return true
	default:
		return false
	}
}

func classifySelectItem(itemToks []Token) selectItemInfo {
	if len(itemToks) == 0 {
		return selectItemInfo{}
	}
	last := itemToks[len(itemToks)-1]
	if last.Kind == TokOperator && last.Raw == "*" {
		if len(itemToks) == 1 || (len(itemToks) >= 2 && itemToks[len(itemToks)-2].Kind == TokOperator && itemToks[len(itemToks)-2].Raw == ".") {
			return selectItemInfo{isWildcard: true, exprToks: itemToks}
		}
	}

	exprToks := itemToks
	alias := ""
	if len(itemToks) >= 2 && itemToks[len(itemToks)-2].Kind == TokWord && itemToks[len(itemToks)-2].Upper == "AS" &&
		(last.Kind == TokWord || last.Kind == TokQuotedIdent) {
		alias = normalizeIdentName(last.Raw)
		exprToks = itemToks[:len(itemToks)-2]
	} else if len(itemToks) >= 2 && isTableAliasIdent(last) {
		prev := itemToks[len(itemToks)-2]
		if prev.Kind == TokRParen || prev.Kind == TokWord || prev.Kind == TokQuotedIdent || prev.Kind == TokNumber || prev.Kind == TokString {
			alias = normalizeIdentName(last.Raw)
			exprToks = itemToks[:len(itemToks)-1]
		}
	} else if len(itemToks) == 1 && (last.Kind == TokWord || last.Kind == TokQuotedIdent) {
		alias = normalizeIdentName(last.Raw)
	} else if len(itemToks) >= 3 && itemToks[len(itemToks)-2].Kind == TokOperator && itemToks[len(itemToks)-2].Raw == "." &&
		(last.Kind == TokWord || last.Kind == TokQuotedIdent) {
		alias = normalizeIdentName(last.Raw)
	}

	return selectItemInfo{
		exprToks: exprToks,
		alias:    alias,
	}
}
