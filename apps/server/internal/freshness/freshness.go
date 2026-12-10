// Package freshness implements pure-Go Context Freshness AST/Markdown evaluation and rule-to-lint distillation.
package freshness

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"regexp"
	"slices"
	"strings"
)

var (
	// ErrInvalidDocPath indicates an invalid or unsafe markdown document path.
	ErrInvalidDocPath = errors.New("freshness: invalid docPath")
	// ErrInvalidDistillInput indicates invalid parameters for rule-to-lint distillation.
	ErrInvalidDistillInput = errors.New("freshness: invalid distillation input")
)

var forbiddenDocSegments = map[string]struct{}{
	".git":    {},
	".ssh":    {},
	".claude": {},
	".codex":  {},
	".env":    {},
	".netrc":  {},
}

// WatchedSymbol represents one file, API route, or code symbol referenced by a document.
type WatchedSymbol struct {
	Kind string `json:"kind"`
	Ref  string `json:"ref"`
}

// EvalInput provides document contents, commit bookmarks, and repository changes for evaluation.
type EvalInput struct {
	DocPath                     string
	DocContent                  string
	VerifiedAtCommitSHA         string
	LatestCommitSHA             string
	LineBudget                  int
	ExistingFiles               []string
	DeletedFilesSinceVerified   []string
	ChangedFilesSinceVerified   []string
	CurrentSymbols              []string
	ChangedSymbolsSinceVerified []string
	CurrentRoutes               []string
	ChangedRoutesSinceVerified  []string
	SourceFiles                 map[string]string
	SourcePackages              []string
}

// EvalResult holds the tri-state freshness evaluation outcome for one document.
type EvalResult struct {
	DocPath         string          `json:"docPath"`
	DocKind         string          `json:"docKind"`
	Status          string          `json:"status"`
	LineCount       int             `json:"lineCount"`
	LineBudget      int             `json:"lineBudget"`
	RulesOverBudget bool            `json:"rulesOverBudget"`
	WatchedSymbols  []WatchedSymbol `json:"watchedSymbols"`
	DriftReasons    []string        `json:"driftReasons"`
}

var (
	backtickSpanPattern = regexp.MustCompile("`([^`\r\n]+)`")
	mdLinkPattern       = regexp.MustCompile(`\[[^\]]*\]\(([^)\s]+)\)`)
	routePattern        = regexp.MustCompile(`\b(GET|POST|PUT|PATCH|DELETE)\s+(/api/[A-Za-z0-9_./{}:-]+)`)
	qualifiedSymPattern = regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_]*\.[A-Z][A-Za-z0-9_]*(?:\.[A-Z][A-Za-z0-9_]*)?)\b`)
	identPattern        = regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_]{2,})\b`)

	knownRepoPrefixes = []string{
		"apps/", "contracts/", "docs/", "deploy/", "scripts/", "src/", "internal/", "cmd/",
	}
	knownCodeExtensions = []string{
		".go", ".ts", ".tsx", ".sql", ".yaml", ".yml", ".md",
	}
)

// ValidateDocPath validates a repository-relative markdown file path.
func ValidateDocPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("%w: docPath is required", ErrInvalidDocPath)
	}
	if len(trimmed) > 256 {
		return "", fmt.Errorf("%w: docPath exceeds 256 characters", ErrInvalidDocPath)
	}
	if strings.ContainsRune(trimmed, '\x00') || strings.ContainsAny(trimmed, " \t\r\n\\") {
		return "", fmt.Errorf("%w: docPath contains whitespace or forbidden characters", ErrInvalidDocPath)
	}
	if strings.HasPrefix(trimmed, "/") {
		return "", fmt.Errorf("%w: docPath must be relative", ErrInvalidDocPath)
	}
	for _, seg := range strings.Split(trimmed, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("%w: docPath contains invalid segment %q", ErrInvalidDocPath, seg)
		}
		lowerSeg := strings.ToLower(seg)
		if _, bad := forbiddenDocSegments[lowerSeg]; bad || strings.HasPrefix(lowerSeg, ".env.") {
			return "", fmt.Errorf("%w: docPath targets forbidden directory %q", ErrInvalidDocPath, seg)
		}
	}
	cleaned := path.Clean(trimmed)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", fmt.Errorf("%w: docPath escapes repository root", ErrInvalidDocPath)
	}
	if !strings.HasSuffix(strings.ToLower(cleaned), ".md") {
		return "", fmt.Errorf("%w: docPath must end with .md", ErrInvalidDocPath)
	}
	return cleaned, nil
}

// ClassifyDocKind classifies a markdown path as "rules", "feature_map", or "doc".
func ClassifyDocKind(docPath string) string {
	base := strings.ToLower(path.Base(strings.TrimSpace(docPath)))
	switch base {
	case "claude.md", "agents.md":
		return "rules"
	case "feature_map.md":
		return "feature_map"
	default:
		return "doc"
	}
}

// ExtractMarkdownReferences extracts unique deterministic file paths, API routes, and code symbols from Markdown.
func ExtractMarkdownReferences(content string) []WatchedSymbol {
	return ExtractMarkdownReferencesForDoc("", content)
}

// ExtractMarkdownReferencesForDoc extracts references and resolves relative ./ and ../ links against docPath.
func ExtractMarkdownReferencesForDoc(docPath, content string) []WatchedSymbol {
	docDir := ""
	if trimmed := strings.TrimSpace(docPath); trimmed != "" {
		docDir = path.Dir(path.Clean(trimmed))
		if docDir == "." {
			docDir = ""
		}
	}

	seen := make(map[string]struct{})
	var out []WatchedSymbol

	add := func(kind, ref string) {
		clean := strings.TrimSpace(ref)
		if clean == "" {
			return
		}
		key := kind + ":" + clean
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		out = append(out, WatchedSymbol{Kind: kind, Ref: clean})
	}

	for _, m := range routePattern.FindAllStringSubmatch(content, -1) {
		if len(m) == 3 {
			add("route", strings.ToUpper(m[1])+" "+strings.TrimRight(m[2], ".,;:"))
		}
	}

	for _, m := range mdLinkPattern.FindAllStringSubmatch(content, -1) {
		if len(m) == 2 {
			if fp, ok := normalizeRepoFileRefForDoc(docDir, m[1], true); ok {
				add("file", fp)
			}
		}
	}

	for _, m := range backtickSpanPattern.FindAllStringSubmatch(content, -1) {
		if len(m) != 2 {
			continue
		}
		span := strings.TrimSpace(m[1])
		if span == "" {
			continue
		}
		if rm := routePattern.FindStringSubmatch(span); len(rm) == 3 {
			add("route", strings.ToUpper(rm[1])+" "+strings.TrimRight(rm[2], ".,;:"))
			continue
		}
		if fp, ok := normalizeRepoFileRefForDoc(docDir, span, false); ok {
			add("file", fp)
			continue
		}
		for _, sm := range qualifiedSymPattern.FindAllStringSubmatch(span, -1) {
			if len(sm) == 2 && !looksLikeFilenameOrVersion(sm[1]) {
				add("symbol", sm[1])
			}
		}
	}

	for _, sm := range qualifiedSymPattern.FindAllStringSubmatch(content, -1) {
		if len(sm) == 2 && !looksLikeFilenameOrVersion(sm[1]) {
			add("symbol", sm[1])
		}
	}

	slices.SortFunc(out, func(a, b WatchedSymbol) int {
		if c := strings.Compare(a.Kind, b.Kind); c != 0 {
			return c
		}
		return strings.Compare(a.Ref, b.Ref)
	})
	return out
}

func hasKnownRepoPrefix(p string) bool {
	for _, pfx := range knownRepoPrefixes {
		if strings.HasPrefix(p, pfx) {
			return true
		}
	}
	return false
}

func normalizeRepoFileRefForDoc(docDir, raw string, isMarkdownLink bool) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.ContainsAny(s, " \t\r\n\\\x00") {
		return "", false
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(s, "#") || strings.HasPrefix(s, "mailto:") {
		return "", false
	}
	if idx := strings.IndexAny(s, "#?"); idx >= 0 {
		s = s[:idx]
	}
	if s == "" {
		return "", false
	}

	isExplicitRel := strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../")
	var cleaned string
	if isExplicitRel {
		base := docDir
		if base == "" {
			base = "."
		}
		cleaned = path.Clean(path.Join(base, s))
	} else {
		trimmedLeading := strings.TrimPrefix(s, "/")
		if strings.HasPrefix(trimmedLeading, "api/") {
			return "", false
		}
		if isMarkdownLink && docDir != "" && !hasKnownRepoPrefix(trimmedLeading) {
			cleaned = path.Clean(path.Join(docDir, trimmedLeading))
		} else {
			cleaned = path.Clean(trimmedLeading)
		}
	}

	if cleaned == "" || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") || strings.HasPrefix(cleaned, "api/") {
		return "", false
	}
	if hasKnownRepoPrefix(cleaned) {
		return cleaned, true
	}
	for _, ext := range knownCodeExtensions {
		if strings.HasSuffix(strings.ToLower(cleaned), ext) && len(cleaned) > len(ext) {
			return cleaned, true
		}
	}
	return "", false
}

func looksLikeFilenameOrVersion(s string) bool {
	lower := strings.ToLower(s)
	for _, ext := range knownCodeExtensions {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return strings.HasSuffix(lower, ".json") ||
		strings.HasSuffix(lower, ".sh") ||
		strings.HasSuffix(lower, ".tf") ||
		strings.HasSuffix(lower, ".css") ||
		strings.HasSuffix(lower, ".html")
}

// ExtractGoSymbols parses Go source code with go/parser + go/ast and returns exported type, function, and method names.
func ExtractGoSymbols(filename, src string) ([]string, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, 0)
	if err != nil {
		return nil, err
	}

	return symbolsFromGoFile(file), nil
}

func symbolsFromGoFile(file *ast.File) []string {
	pkgName := ""
	if file.Name != nil {
		pkgName = file.Name.Name
	}

	seen := make(map[string]struct{})
	add := func(sym string) {
		if sym == "" {
			return
		}
		seen[sym] = struct{}{}
	}

	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Name == nil || !ast.IsExported(d.Name.Name) {
				continue
			}
			if d.Recv != nil && len(d.Recv.List) > 0 {
				recvType := receiverTypeName(d.Recv.List[0].Type)
				if recvType != "" && ast.IsExported(recvType) {
					add(recvType + "." + d.Name.Name)
					if pkgName != "" {
						add(pkgName + "." + recvType + "." + d.Name.Name)
					}
				}
				add(d.Name.Name)
			} else {
				add(d.Name.Name)
				if pkgName != "" {
					add(pkgName + "." + d.Name.Name)
				}
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch sp := spec.(type) {
				case *ast.TypeSpec:
					if sp.Name != nil && ast.IsExported(sp.Name.Name) {
						typeName := sp.Name.Name
						add(typeName)
						if pkgName != "" {
							add(pkgName + "." + typeName)
						}
						switch t := sp.Type.(type) {
						case *ast.InterfaceType:
							if t.Methods != nil {
								for _, field := range t.Methods.List {
									for _, name := range field.Names {
										if name != nil && ast.IsExported(name.Name) {
											add(name.Name)
											add(typeName + "." + name.Name)
											if pkgName != "" {
												add(pkgName + "." + typeName + "." + name.Name)
											}
										}
									}
								}
							}
						case *ast.StructType:
							if t.Fields != nil {
								for _, field := range t.Fields.List {
									for _, name := range field.Names {
										if name != nil && ast.IsExported(name.Name) {
											add(typeName + "." + name.Name)
											if pkgName != "" {
												add(pkgName + "." + typeName + "." + name.Name)
											}
										}
									}
								}
							}
						}
					}
				case *ast.ValueSpec:
					for _, id := range sp.Names {
						if id != nil && ast.IsExported(id.Name) {
							add(id.Name)
							if pkgName != "" {
								add(pkgName + "." + id.Name)
							}
						}
					}
				}
			}
		}
	}

	out := make([]string, 0, len(seen))
	for sym := range seen {
		out = append(out, sym)
	}
	slices.Sort(out)
	return out
}

func receiverTypeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return receiverTypeName(t.X)
	case *ast.IndexExpr:
		return receiverTypeName(t.X)
	case *ast.IndexListExpr:
		return receiverTypeName(t.X)
	default:
		return ""
	}
}

// IndexGoSources parses each source file once for a whole documentation scan.
func IndexGoSources(files map[string]string) (symbols, packages []string, err error) {
	fset := token.NewFileSet()
	for name, src := range files {
		if !strings.HasSuffix(strings.ToLower(name), ".go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid Go source in %q", name)
		}
		packages = append(packages, file.Name.Name)
		symbols = append(symbols, symbolsFromGoFile(file)...)
	}
	return symbols, packages, nil
}

// EvaluateFreshness computes deterministic tri-state freshness ("fresh", "stale", "broken") for a document.
func EvaluateFreshness(in EvalInput) EvalResult {
	docPath := strings.TrimSpace(in.DocPath)
	if cleaned, err := ValidateDocPath(docPath); err == nil {
		docPath = cleaned
	}
	docKind := ClassifyDocKind(docPath)

	budget := in.LineBudget
	if budget <= 0 {
		if docKind == "rules" {
			budget = 100
		} else {
			budget = 500
		}
	}

	lineCount := countLines(in.DocContent)
	rulesOverBudget := docKind == "rules" && lineCount >= budget

	currentSymbolsSet := toNormalizedSet(in.CurrentSymbols)
	repoPrefixes := make(map[string]struct{})
	for _, prefix := range in.SourcePackages {
		repoPrefixes[prefix] = struct{}{}
	}
	if in.SourceFiles != nil {
		symbols, packages, err := IndexGoSources(in.SourceFiles)
		if err != nil {
			return EvalResult{DocPath: docPath, DocKind: docKind, Status: "broken", LineCount: lineCount,
				LineBudget: budget, RulesOverBudget: rulesOverBudget, DriftReasons: []string{err.Error()}}
		}
		for _, symbol := range symbols {
			currentSymbolsSet[symbol] = struct{}{}
		}
		for _, name := range packages {
			repoPrefixes[name] = struct{}{}
		}
	}

	changedSymbolsSet := toNormalizedSet(in.ChangedSymbolsSinceVerified)
	for sym := range currentSymbolsSet {
		if dot := strings.IndexByte(sym, '.'); dot > 0 {
			repoPrefixes[sym[:dot]] = struct{}{}
		}
	}
	for sym := range changedSymbolsSet {
		if dot := strings.IndexByte(sym, '.'); dot > 0 {
			repoPrefixes[sym[:dot]] = struct{}{}
		}
	}

	existingFilesSet := toNormalizedPathSet(in.ExistingFiles)
	deletedFilesSet := toNormalizedPathSet(in.DeletedFilesSinceVerified)
	changedFilesSet := toNormalizedPathSet(in.ChangedFilesSinceVerified)
	currentRoutesSet := toRouteSet(in.CurrentRoutes)
	changedRoutesSet := toRouteSet(in.ChangedRoutesSinceVerified)

	watched := ExtractMarkdownReferencesForDoc(docPath, in.DocContent)
	watchedKeys := make(map[string]struct{}, len(watched))
	for _, w := range watched {
		watchedKeys[w.Kind+":"+w.Ref] = struct{}{}
	}
	// Also bind backtick identifiers that explicitly match provided known/changed symbols.
	for _, m := range backtickSpanPattern.FindAllStringSubmatch(in.DocContent, -1) {
		if len(m) != 2 {
			continue
		}
		for _, idMatch := range identPattern.FindAllStringSubmatch(m[1], -1) {
			if len(idMatch) != 2 {
				continue
			}
			ident := idMatch[1]
			_, inCurrent := currentSymbolsSet[ident]
			_, inChanged := changedSymbolsSet[ident]
			if inCurrent || inChanged {
				key := "symbol:" + ident
				if _, exists := watchedKeys[key]; !exists {
					watchedKeys[key] = struct{}{}
					watched = append(watched, WatchedSymbol{Kind: "symbol", Ref: ident})
				}
			}
		}
	}
	slices.SortFunc(watched, func(a, b WatchedSymbol) int {
		if c := strings.Compare(a.Kind, b.Kind); c != 0 {
			return c
		}
		return strings.Compare(a.Ref, b.Ref)
	})
	if watched == nil {
		watched = []WatchedSymbol{}
	}

	var brokenReasons []string
	var staleReasons []string

	commitsDiverged := strings.TrimSpace(in.VerifiedAtCommitSHA) != "" &&
		strings.TrimSpace(in.LatestCommitSHA) != "" &&
		strings.TrimSpace(in.VerifiedAtCommitSHA) != strings.TrimSpace(in.LatestCommitSHA)

	for _, w := range watched {
		switch w.Kind {
		case "file":
			norm := path.Clean(strings.TrimPrefix(w.Ref, "./"))
			if _, deleted := deletedFilesSet[norm]; deleted {
				brokenReasons = append(brokenReasons, fmt.Sprintf("referenced file %s was deleted since verified commit", norm))
				continue
			}
			if len(existingFilesSet) > 0 {
				if _, exists := existingFilesSet[norm]; !exists {
					brokenReasons = append(brokenReasons, fmt.Sprintf("referenced file %s does not exist in repository", norm))
					continue
				}
			}
			if commitsDiverged {
				if _, changed := changedFilesSet[norm]; changed {
					staleReasons = append(staleReasons, fmt.Sprintf("referenced file %s changed between %s and %s", norm, shortSHA(in.VerifiedAtCommitSHA), shortSHA(in.LatestCommitSHA)))
				}
			}
		case "route":
			if len(currentRoutesSet) > 0 && !routeMatchesSet(w.Ref, currentRoutesSet) {
				brokenReasons = append(brokenReasons, fmt.Sprintf("referenced API route %q is missing from current routes", w.Ref))
				continue
			}
			if commitsDiverged && routeMatchesSet(w.Ref, changedRoutesSet) {
				staleReasons = append(staleReasons, fmt.Sprintf("referenced API route %q changed between %s and %s", w.Ref, shortSHA(in.VerifiedAtCommitSHA), shortSHA(in.LatestCommitSHA)))
			}
		case "symbol":
			if len(currentSymbolsSet) > 0 {
				if _, ok := currentSymbolsSet[w.Ref]; !ok {
					if dot := strings.IndexByte(w.Ref, '.'); dot > 0 {
						prefix := w.Ref[:dot]
						if _, owned := repoPrefixes[prefix]; owned {
							brokenReasons = append(brokenReasons, fmt.Sprintf("referenced symbol %s is missing from current AST/symbols", w.Ref))
							continue
						}
					} else {
						brokenReasons = append(brokenReasons, fmt.Sprintf("referenced symbol %s is missing from current AST/symbols", w.Ref))
						continue
					}
				}
			}
			if commitsDiverged {
				if _, changed := changedSymbolsSet[w.Ref]; changed {
					staleReasons = append(staleReasons, fmt.Sprintf("referenced symbol %s changed between %s and %s", w.Ref, shortSHA(in.VerifiedAtCommitSHA), shortSHA(in.LatestCommitSHA)))
				}
			}
		}
	}

	if rulesOverBudget {
		staleReasons = append(staleReasons, fmt.Sprintf(
			"rules file has %d lines (budget %d); use [Distill to Lint] to enforce repeated rules via lint and keep prompts < 100 lines",
			lineCount,
			budget,
		))
	}

	status := "fresh"
	var driftReasons []string
	if len(brokenReasons) > 0 {
		status = "broken"
		driftReasons = append(driftReasons, brokenReasons...)
		driftReasons = append(driftReasons, staleReasons...)
	} else if len(staleReasons) > 0 {
		status = "stale"
		driftReasons = append(driftReasons, staleReasons...)
	} else {
		driftReasons = []string{}
	}

	return EvalResult{
		DocPath:         docPath,
		DocKind:         docKind,
		Status:          status,
		LineCount:       lineCount,
		LineBudget:      budget,
		RulesOverBudget: rulesOverBudget,
		WatchedSymbols:  watched,
		DriftReasons:    driftReasons,
	}
}

// DistillRule generates deterministic lint guardrail configuration with remediation guidance for repeated rule violations.
func DistillRule(ruleText, targetLinter string, violationCount int) (snippet string, linesSaved int, err error) {
	trimmed := strings.TrimSpace(ruleText)
	if trimmed == "" || len(trimmed) > 1000 {
		return "", 0, fmt.Errorf("%w: ruleText must be 1..1000 characters", ErrInvalidDistillInput)
	}
	if violationCount < 1 {
		return "", 0, fmt.Errorf("%w: violationCount must be >= 1", ErrInvalidDistillInput)
	}

	linesSaved = countLines(trimmed)
	if linesSaved < 1 {
		linesSaved = 1
	}
	oneLineRule := strings.Join(strings.Fields(trimmed), " ")

	switch targetLinter {
	case "golangci_lint":
		snippet = fmt.Sprintf(`# Distilled from CLAUDE.md/AGENTS.md (%d violations) — add to apps/server/.golangci.yml
linters:
  enable:
    - forbidigo
  settings:
    forbidigo:
      forbid:
        - pattern: 'TODO_MATCH_VIOLATION_PATTERN'
          msg: "Rule: %s. Remediation: fix the violation in code and verify with make lint."`, violationCount, escapeDoubleQuotes(oneLineRule))
		return snippet, linesSaved, nil

	case "eslint":
		snippet = fmt.Sprintf(`// Distilled from CLAUDE.md/AGENTS.md (%d violations) — add to apps/web/eslint.config.js
{
  rules: {
    "no-restricted-syntax": [
      "error",
      {
        selector: "Program > ExpressionStatement[expression.value='TODO_MATCH_VIOLATION_PATTERN']",
        message: "Rule: %s. Remediation: refactor to satisfy the guardrail and run pnpm lint.",
      },
    ],
  },
}`, violationCount, escapeDoubleQuotes(oneLineRule))
		return snippet, linesSaved, nil

	case "custom_script":
		snippet = fmt.Sprintf(`#!/usr/bin/env bash
set -euo pipefail
# Distilled from CLAUDE.md/AGENTS.md (%d violations)
RULE_MSG=%s
echo "Checking guardrail: ${RULE_MSG}"
# Remediation: replace the placeholder grep below with the deterministic repository check.
if git grep -n "TODO_MATCH_VIOLATION_PATTERN" -- .; then
  echo "ERROR: Guardrail violated: ${RULE_MSG}" >&2
  echo "REMEDIATION: Update the offending files and re-run make verify." >&2
  exit 1
fi`, violationCount, shellSingleQuote(oneLineRule))
		return snippet, linesSaved, nil

	default:
		return "", 0, fmt.Errorf("%w: unsupported targetLinter %q", ErrInvalidDistillInput, targetLinter)
	}
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

func countLines(s string) int {
	if s == "" {
		return 0
	}
	norm := strings.ReplaceAll(s, "\r\n", "\n")
	norm = strings.TrimSuffix(norm, "\n")
	if norm == "" {
		return 1
	}
	return strings.Count(norm, "\n") + 1
}

func toNormalizedSet(items []string) map[string]struct{} {
	out := make(map[string]struct{}, len(items))
	for _, it := range items {
		t := strings.TrimSpace(it)
		if t != "" {
			out[t] = struct{}{}
		}
	}
	return out
}

func toNormalizedPathSet(items []string) map[string]struct{} {
	out := make(map[string]struct{}, len(items))
	for _, it := range items {
		t := strings.TrimSpace(it)
		if t != "" {
			out[path.Clean(strings.TrimPrefix(t, "./"))] = struct{}{}
		}
	}
	return out
}

func toRouteSet(items []string) map[string]struct{} {
	out := make(map[string]struct{}, len(items))
	for _, it := range items {
		t := strings.TrimSpace(it)
		if t == "" {
			continue
		}
		parts := strings.Fields(t)
		if len(parts) == 2 {
			method := strings.ToUpper(parts[0])
			routePath := strings.TrimRight(parts[1], ".,;:")
			out[method+" "+routePath] = struct{}{}
		} else {
			out[strings.TrimRight(t, ".,;:")] = struct{}{}
		}
	}
	return out
}

func routeMatchesSet(ref string, set map[string]struct{}) bool {
	if _, ok := set[ref]; ok {
		return true
	}
	parts := strings.Fields(ref)
	if len(parts) == 2 {
		if _, ok := set[parts[1]]; ok {
			return true
		}
	}
	return false
}

func shortSHA(sha string) string {
	s := strings.TrimSpace(sha)
	if len(s) > 7 {
		return s[:7]
	}
	return s
}

func escapeDoubleQuotes(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`)
}
