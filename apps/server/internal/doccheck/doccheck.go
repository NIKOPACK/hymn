// Package doccheck implements pure-Go Markdown linting, relative/anchor/external
// link validation, and source-to-doc glob mapping checks for F6.4 Doc Check Gate.
package doccheck

import (
	"fmt"
	"net/url"
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/hymn-dev/hymn/apps/server/internal/filelane"
)

// DocInput provides one Markdown document path and content to analyze.
type DocInput struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// Rule defines a source-to-doc synchronization rule.
type Rule struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	SourceGlob       string   `json:"sourceGlob"`
	RequiredDocGlobs []string `json:"requiredDocGlobs"`
	Enforcement      string   `json:"enforcement"` // warn | block
	Enabled          bool     `json:"enabled"`
}

// BrokenLink records an invalid, escaping, missing, or unreachable link.
type BrokenLink struct {
	DocPath string `json:"docPath"`
	Line    int    `json:"line"`
	Target  string `json:"target"`
	Reason  string `json:"reason"`
}

// LintIssue records a Markdown structural or syntax issue.
type LintIssue struct {
	DocPath  string `json:"docPath"`
	Line     int    `json:"line"`
	RuleID   string `json:"ruleId"`
	Severity string `json:"severity"` // warning | error
	Message  string `json:"message"`
}

// MissingDocUpdate records a triggered source-to-doc rule without matching doc changes.
type MissingDocUpdate struct {
	RuleName         string   `json:"ruleName"`
	SourceGlob       string   `json:"sourceGlob"`
	MatchedSources   []string `json:"matchedSources"`
	RequiredDocGlobs []string `json:"requiredDocGlobs"`
	Enforcement      string   `json:"enforcement"`
}

// RunInput captures all inputs for a deterministic Doc Check execution.
type RunInput struct {
	Docs                    []DocInput
	ChangedFiles            []string
	RemovedFiles            []string
	ExistingFiles           []string
	Rules                   []Rule
	Enforcement             string // warn | block
	FreshnessStatus         string // fresh | stale | broken | unknown
	UnreachableExternalURLs []string
}

// RunResult captures the evaluated Doc Check outcome.
type RunResult struct {
	Status            string
	Enforcement       string
	FreshnessStatus   string
	BrokenLinks       []BrokenLink
	LintIssues        []LintIssue
	MissingDocUpdates []MissingDocUpdate
	Summary           string
}

// Run evaluates Markdown lint rules, link integrity, source-to-doc rules, and F7.5 freshness linkage.
func Run(in RunInput) RunResult {
	overallEnforcement := normalizeEnforcement(in.Enforcement)
	freshness := normalizeFreshness(in.FreshnessStatus)

	existingSet := make(map[string]struct{}, len(in.ExistingFiles))
	for _, raw := range in.ExistingFiles {
		if norm, err := filelane.NormalizePath(raw); err == nil {
			existingSet[norm] = struct{}{}
		}
	}

	unreachableSet := make(map[string]struct{}, len(in.UnreachableExternalURLs))
	for _, raw := range in.UnreachableExternalURLs {
		trimmed := strings.TrimSpace(raw)
		if trimmed != "" {
			unreachableSet[trimmed] = struct{}{}
		}
	}

	docsByPath := make(map[string]DocInput, len(in.Docs))
	docSlugsByPath := make(map[string]map[string]struct{}, len(in.Docs))
	orderedDocs := make([]DocInput, 0, len(in.Docs))

	brokenLinks := make([]BrokenLink, 0)
	lintIssues := make([]LintIssue, 0)

	for _, d := range in.Docs {
		rawTrimmed := strings.TrimSpace(d.Path)
		if rawTrimmed == "" {
			continue
		}
		normPath, err := filelane.NormalizePath(d.Path)
		if err != nil {
			lintIssues = append(lintIssues, LintIssue{
				DocPath:  rawTrimmed,
				Line:     1,
				RuleID:   "invalid-path",
				Severity: "error",
				Message:  "document path must be a normalized repository-relative path without traversal",
			})
			continue
		}
		doc := DocInput{Path: normPath, Content: d.Content}
		docsByPath[normPath] = doc
		orderedDocs = append(orderedDocs, doc)
		docSlugsByPath[normPath] = extractHeadingSlugs(d.Content)
	}

	for _, doc := range orderedDocs {
		docBroken, docLint := scanDocument(doc, existingSet, docsByPath, docSlugsByPath, unreachableSet)
		brokenLinks = append(brokenLinks, docBroken...)
		lintIssues = append(lintIssues, docLint...)
	}

	missingUpdates := evaluateRules(in.ChangedFiles, in.RemovedFiles, in.Rules)

	failed := false
	warning := false

	if len(brokenLinks) > 0 {
		if overallEnforcement == "block" {
			failed = true
		} else {
			warning = true
		}
	}

	for _, m := range missingUpdates {
		if m.Enforcement == "block" || overallEnforcement == "block" {
			failed = true
		} else {
			warning = true
		}
	}

	if freshness == "broken" {
		if overallEnforcement == "block" {
			failed = true
		} else {
			warning = true
		}
	}

	if len(lintIssues) > 0 || freshness == "stale" {
		warning = true
	}

	status := "passed"
	switch {
	case failed:
		status = "failed"
	case warning:
		status = "warning"
	}

	return RunResult{
		Status:            status,
		Enforcement:       overallEnforcement,
		FreshnessStatus:   freshness,
		BrokenLinks:       brokenLinks,
		LintIssues:        lintIssues,
		MissingDocUpdates: missingUpdates,
		Summary:           buildSummary(status, brokenLinks, lintIssues, missingUpdates, freshness),
	}
}

func scanDocument(
	doc DocInput,
	existingSet map[string]struct{},
	docsByPath map[string]DocInput,
	docSlugsByPath map[string]map[string]struct{},
	unreachableSet map[string]struct{},
) ([]BrokenLink, []LintIssue) {
	lines := strings.Split(strings.ReplaceAll(doc.Content, "\r\n", "\n"), "\n")
	broken := make([]BrokenLink, 0)
	lint := make([]LintIssue, 0)

	inFence := false
	var fenceChar byte
	fenceLen := 0
	fenceStartLine := 0

	h1Count := 0
	prevHeadingLevel := 0
	ownSlugs := docSlugsByPath[doc.Path]

	// First pass: collect Markdown reference link definitions outside fenced code blocks.
	refDefs := make(map[string]string)
	hasRefDef := make([]bool, len(lines))
	refDefTargets := make([]string, len(lines))
	pass1Fence := false
	var pass1FenceChar byte
	pass1FenceLen := 0
	for idx, rawLine := range lines {
		if !pass1Fence {
			if fc, fl, ok := parseOpeningFence(rawLine); ok {
				pass1Fence = true
				pass1FenceChar = fc
				pass1FenceLen = fl
				continue
			}
		} else {
			if isClosingFence(rawLine, pass1FenceChar, pass1FenceLen) {
				pass1Fence = false
				pass1FenceChar = 0
				pass1FenceLen = 0
			}
			continue
		}
		if label, dest, ok := parseReferenceDefinition(rawLine); ok {
			hasRefDef[idx] = true
			refDefTargets[idx] = dest
			if _, exists := refDefs[label]; !exists {
				refDefs[label] = dest
			}
		}
	}

	for idx, rawLine := range lines {
		lineNo := idx + 1
		if !inFence {
			if fc, fl, ok := parseOpeningFence(rawLine); ok {
				inFence = true
				fenceChar = fc
				fenceLen = fl
				fenceStartLine = lineNo
				continue
			}
		} else {
			if isClosingFence(rawLine, fenceChar, fenceLen) {
				inFence = false
				fenceChar = 0
				fenceLen = 0
				fenceStartLine = 0
			}
			continue
		}

		if hasRefDef[idx] {
			dest := refDefTargets[idx]
			if dest == "" {
				lint = append(lint, LintIssue{
					DocPath:  doc.Path,
					Line:     lineNo,
					RuleID:   "MD042",
					Severity: "warning",
					Message:  "Empty markdown link target",
				})
			} else if bl, isBroken := validateLinkTarget(doc.Path, lineNo, dest, existingSet, docsByPath, docSlugsByPath, ownSlugs, unreachableSet); isBroken {
				broken = append(broken, bl)
			}
			continue
		}

		if level, headingText, isHeading := parseATXHeading(rawLine); isHeading {
			_ = headingText
			if level == 1 {
				h1Count++
				if h1Count > 1 {
					lint = append(lint, LintIssue{
						DocPath:  doc.Path,
						Line:     lineNo,
						RuleID:   "MD025",
						Severity: "warning",
						Message:  "Multiple top-level H1 headings in document",
					})
				}
			}
			if prevHeadingLevel > 0 && level > prevHeadingLevel+1 {
				lint = append(lint, LintIssue{
					DocPath:  doc.Path,
					Line:     lineNo,
					RuleID:   "MD001",
					Severity: "warning",
					Message:  fmt.Sprintf("Heading level jumped from H%d to H%d", prevHeadingLevel, level),
				})
			}
			prevHeadingLevel = level
		}

		cleanLine := maskInlineCode(rawLine)
		targets := extractMarkdownLinkTargets(cleanLine, refDefs)
		for _, target := range targets {
			if target == "" {
				lint = append(lint, LintIssue{
					DocPath:  doc.Path,
					Line:     lineNo,
					RuleID:   "MD042",
					Severity: "warning",
					Message:  "Empty markdown link target",
				})
				continue
			}
			if bl, isBroken := validateLinkTarget(doc.Path, lineNo, target, existingSet, docsByPath, docSlugsByPath, ownSlugs, unreachableSet); isBroken {
				broken = append(broken, bl)
			}
		}
	}

	if inFence {
		lint = append(lint, LintIssue{
			DocPath:  doc.Path,
			Line:     fenceStartLine,
			RuleID:   "MD040",
			Severity: "warning",
			Message:  "Unclosed fenced code block",
		})
	}

	return broken, lint
}

func validateLinkTarget(
	docPath string,
	lineNo int,
	rawTarget string,
	existingSet map[string]struct{},
	docsByPath map[string]DocInput,
	docSlugsByPath map[string]map[string]struct{},
	ownSlugs map[string]struct{},
	unreachableSet map[string]struct{},
) (BrokenLink, bool) {
	target := strings.TrimSpace(rawTarget)
	lower := strings.ToLower(target)

	if strings.HasPrefix(lower, "mailto:") {
		return BrokenLink{}, false
	}

	for _, unsafe := range []string{"javascript:", "data:", "file:", "vbscript:"} {
		if strings.HasPrefix(lower, unsafe) {
			return BrokenLink{
				DocPath: docPath,
				Line:    lineNo,
				Target:  target,
				Reason:  "unsafe link scheme",
			}, true
		}
	}

	if hasExplicitScheme(target) || strings.HasPrefix(target, "//") {
		if strings.ContainsAny(target, " \t\r\n") {
			return BrokenLink{
				DocPath: docPath,
				Line:    lineNo,
				Target:  target,
				Reason:  "malformed URL contains whitespace",
			}, true
		}
		parsed, err := url.Parse(target)
		if err != nil {
			return BrokenLink{
				DocPath: docPath,
				Line:    lineNo,
				Target:  target,
				Reason:  "malformed URL",
			}, true
		}
		scheme := strings.ToLower(parsed.Scheme)
		if scheme != "http" && scheme != "https" {
			return BrokenLink{
				DocPath: docPath,
				Line:    lineNo,
				Target:  target,
				Reason:  "unsupported URL scheme",
			}, true
		}
		if parsed.Host == "" {
			return BrokenLink{
				DocPath: docPath,
				Line:    lineNo,
				Target:  target,
				Reason:  "malformed URL missing host",
			}, true
		}
		if parsed.User != nil {
			return BrokenLink{
				DocPath: docPath,
				Line:    lineNo,
				Target:  target,
				Reason:  "URL must not contain userinfo credentials",
			}, true
		}
		if _, dead := unreachableSet[target]; dead {
			return BrokenLink{
				DocPath: docPath,
				Line:    lineNo,
				Target:  target,
				Reason:  "external URL unreachable",
			}, true
		}
		return BrokenLink{}, false
	}

	if strings.HasPrefix(target, "#") {
		frag := strings.ToLower(strings.TrimPrefix(target, "#"))
		if frag == "" {
			return BrokenLink{
				DocPath: docPath,
				Line:    lineNo,
				Target:  target,
				Reason:  "empty anchor fragment",
			}, true
		}
		if _, ok := ownSlugs[frag]; !ok {
			return BrokenLink{
				DocPath: docPath,
				Line:    lineNo,
				Target:  target,
				Reason:  "missing heading anchor #" + frag,
			}, true
		}
		return BrokenLink{}, false
	}

	relPath := target
	frag := ""
	if hashIdx := strings.IndexByte(target, '#'); hashIdx >= 0 {
		relPath = target[:hashIdx]
		frag = strings.ToLower(strings.TrimSpace(target[hashIdx+1:]))
	}
	if qIdx := strings.IndexByte(relPath, '?'); qIdx >= 0 {
		relPath = relPath[:qIdx]
	}
	relPath = strings.TrimSpace(relPath)
	if relPath == "" {
		if frag != "" {
			if _, ok := ownSlugs[frag]; !ok {
				return BrokenLink{
					DocPath: docPath,
					Line:    lineNo,
					Target:  target,
					Reason:  "missing heading anchor #" + frag,
				}, true
			}
		}
		return BrokenLink{}, false
	}
	if strings.HasPrefix(relPath, "/") || strings.Contains(relPath, "\\") {
		return BrokenLink{
			DocPath: docPath,
			Line:    lineNo,
			Target:  target,
			Reason:  "relative link must stay within repository root",
		}, true
	}

	baseDir := path.Dir(docPath)
	if baseDir == "/" {
		baseDir = "."
	}
	joined := path.Join(baseDir, relPath)
	if joined == ".." || strings.HasPrefix(joined, "../") || strings.HasPrefix(joined, "/") {
		return BrokenLink{
			DocPath: docPath,
			Line:    lineNo,
			Target:  target,
			Reason:  "relative link escapes repository root",
		}, true
	}
	normTarget, normErr := filelane.NormalizePath(joined)
	if normErr != nil {
		return BrokenLink{
			DocPath: docPath,
			Line:    lineNo,
			Target:  target,
			Reason:  "invalid relative path",
		}, true
	}

	if len(existingSet) > 0 {
		_, inExisting := existingSet[normTarget]
		_, inDocs := docsByPath[normTarget]
		if !inExisting && !inDocs {
			return BrokenLink{
				DocPath: docPath,
				Line:    lineNo,
				Target:  target,
				Reason:  "target file not found: " + normTarget,
			}, true
		}
	}

	if frag != "" {
		if targetSlugs, ok := docSlugsByPath[normTarget]; ok {
			if _, hasSlug := targetSlugs[frag]; !hasSlug {
				return BrokenLink{
					DocPath: docPath,
					Line:    lineNo,
					Target:  target,
					Reason:  fmt.Sprintf("missing heading anchor #%s in %s", frag, normTarget),
				}, true
			}
		}
	}

	return BrokenLink{}, false
}

func evaluateRules(rawChangedFiles, rawRemovedFiles []string, rules []Rule) []MissingDocUpdate {
	removedSet := make(map[string]struct{}, len(rawRemovedFiles))
	for _, f := range rawRemovedFiles {
		if norm, err := filelane.NormalizePath(f); err == nil {
			removedSet[norm] = struct{}{}
		}
	}
	changed := make([]string, 0, len(rawChangedFiles))
	seenChanged := make(map[string]struct{}, len(rawChangedFiles))
	for _, f := range rawChangedFiles {
		norm, err := filelane.NormalizePath(f)
		if err != nil {
			continue
		}
		if _, ok := seenChanged[norm]; ok {
			continue
		}
		seenChanged[norm] = struct{}{}
		changed = append(changed, norm)
	}
	slices.Sort(changed)

	missing := make([]MissingDocUpdate, 0)
	for _, rule := range rules {
		if !rule.Enabled {
			continue
		}
		normSource, err := filelane.NormalizePath(rule.SourceGlob)
		if err != nil {
			continue
		}
		matchedSources := make([]string, 0)
		for _, ch := range changed {
			if filelane.PathsOverlap(ch, normSource) {
				matchedSources = append(matchedSources, ch)
			}
		}
		if len(matchedSources) == 0 {
			continue
		}

		docUpdated := false
		normReqDocs := make([]string, 0, len(rule.RequiredDocGlobs))
		for _, req := range rule.RequiredDocGlobs {
			normReq, reqErr := filelane.NormalizePath(req)
			if reqErr != nil {
				continue
			}
			normReqDocs = append(normReqDocs, normReq)
			for _, ch := range changed {
				if _, removed := removedSet[ch]; removed {
					continue
				}
				if filelane.PathsOverlap(ch, normReq) {
					docUpdated = true
					break
				}
			}
		}
		if !docUpdated {
			missing = append(missing, MissingDocUpdate{
				RuleName:         rule.Name,
				SourceGlob:       normSource,
				MatchedSources:   matchedSources,
				RequiredDocGlobs: normReqDocs,
				Enforcement:      normalizeEnforcement(rule.Enforcement),
			})
		}
	}
	return missing
}

func parseOpeningFence(line string) (byte, int, bool) {
	trimmed := trimUpToThreeSpaces(line)
	if len(trimmed) < 3 {
		return 0, 0, false
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0, false
	}
	count := 0
	for count < len(trimmed) && trimmed[count] == ch {
		count++
	}
	if count < 3 {
		return 0, 0, false
	}
	rest := trimmed[count:]
	if ch == '`' && strings.ContainsRune(rest, '`') {
		return 0, 0, false
	}
	return ch, count, true
}

func isClosingFence(line string, fenceChar byte, minLen int) bool {
	trimmed := trimUpToThreeSpaces(line)
	if len(trimmed) < minLen || trimmed[0] != fenceChar {
		return false
	}
	count := 0
	for count < len(trimmed) && trimmed[count] == fenceChar {
		count++
	}
	if count < minLen {
		return false
	}
	return strings.TrimSpace(trimmed[count:]) == ""
}

func trimUpToThreeSpaces(line string) string {
	spaces := 0
	for spaces < len(line) && spaces < 3 && line[spaces] == ' ' {
		spaces++
	}
	return line[spaces:]
}

func parseATXHeading(line string) (int, string, bool) {
	trimmed := trimUpToThreeSpaces(line)
	if !strings.HasPrefix(trimmed, "#") {
		return 0, "", false
	}
	level := 0
	for level < len(trimmed) && trimmed[level] == '#' {
		level++
	}
	if level == 0 || level > 6 {
		return 0, "", false
	}
	rest := trimmed[level:]
	if rest != "" && rest[0] != ' ' && rest[0] != '\t' {
		return 0, "", false
	}
	text := strings.TrimSpace(rest)
	text = strings.TrimRight(text, " \t")
	// Strip optional closing ATX hashes if preceded by space or empty.
	if stripped := strings.TrimRight(text, "#"); stripped != text {
		if stripped == "" || strings.HasSuffix(stripped, " ") || strings.HasSuffix(stripped, "\t") {
			text = strings.TrimSpace(stripped)
		}
	}
	return level, text, true
}

func extractHeadingSlugs(content string) map[string]struct{} {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	slugs := make(map[string]struct{})
	counts := make(map[string]int)

	inFence := false
	var fenceChar byte
	fenceLen := 0

	for _, line := range lines {
		if !inFence {
			if fc, fl, ok := parseOpeningFence(line); ok {
				inFence = true
				fenceChar = fc
				fenceLen = fl
				continue
			}
		} else {
			if isClosingFence(line, fenceChar, fenceLen) {
				inFence = false
				fenceChar = 0
				fenceLen = 0
			}
			continue
		}

		_, headingText, isHeading := parseATXHeading(line)
		if !isHeading || headingText == "" {
			continue
		}
		base := slugifyHeading(headingText)
		if base == "" {
			continue
		}
		idx := counts[base]
		counts[base] = idx + 1
		if idx == 0 {
			slugs[base] = struct{}{}
		} else {
			slugs[fmt.Sprintf("%s-%d", base, idx)] = struct{}{}
		}
	}
	return slugs
}

func slugifyHeading(text string) string {
	// Remove inline code backticks and basic emphasis markers before slugging.
	cleaned := strings.ReplaceAll(text, "`", "")
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(cleaned)) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		case r == ' ' || r == '-':
			b.WriteByte('-')
		case r == '_':
			b.WriteByte('_')
		}
	}
	return strings.Trim(b.String(), "-")
}

func maskInlineCode(line string) string {
	if !strings.ContainsRune(line, '`') {
		return line
	}
	bytes := []byte(line)
	n := len(bytes)
	i := 0
	for i < n {
		if bytes[i] != '`' {
			i++
			continue
		}
		tickStart := i
		for i < n && bytes[i] == '`' {
			i++
		}
		tickLen := i - tickStart
		// Find matching closing backtick run of exact length tickLen.
		closeStart := -1
		j := i
		for j < n {
			if bytes[j] != '`' {
				j++
				continue
			}
			runStart := j
			for j < n && bytes[j] == '`' {
				j++
			}
			if j-runStart == tickLen {
				closeStart = runStart
				break
			}
		}
		if closeStart >= 0 {
			for k := tickStart; k < closeStart+tickLen; k++ {
				bytes[k] = ' '
			}
			i = closeStart + tickLen
		}
	}
	return string(bytes)
}

func isEscaped(s string, idx int) bool {
	bs := 0
	for i := idx - 1; i >= 0 && s[i] == '\\'; i-- {
		bs++
	}
	return bs%2 == 1
}

func normalizeRefLabel(label string) string {
	return strings.ToLower(strings.Join(strings.Fields(label), " "))
}

func parseReferenceDefinition(line string) (string, string, bool) {
	trimmed := trimUpToThreeSpaces(line)
	if len(trimmed) < 4 || trimmed[0] != '[' {
		return "", "", false
	}
	closeIdx := -1
	for i := 1; i < len(trimmed); i++ {
		if trimmed[i] == '\\' {
			i++
			continue
		}
		if trimmed[i] == '[' {
			return "", "", false
		}
		if trimmed[i] == ']' {
			closeIdx = i
			break
		}
	}
	if closeIdx <= 1 || closeIdx+1 >= len(trimmed) || trimmed[closeIdx+1] != ':' {
		return "", "", false
	}
	label := normalizeRefLabel(trimmed[1:closeIdx])
	if label == "" {
		return "", "", false
	}
	rest := strings.TrimLeft(trimmed[closeIdx+2:], " \t")
	if rest == "" {
		return "", "", false
	}
	var dest string
	var afterDest string
	if rest[0] == '<' {
		endAngle := -1
		for i := 1; i < len(rest); i++ {
			if rest[i] == '\\' {
				i++
				continue
			}
			if rest[i] == '<' {
				return "", "", false
			}
			if rest[i] == '>' {
				endAngle = i
				break
			}
		}
		if endAngle < 0 {
			return "", "", false
		}
		dest = strings.TrimSpace(rest[1:endAngle])
		afterDest = rest[endAngle+1:]
	} else {
		endIdx := len(rest)
		for i := 0; i < len(rest); i++ {
			if rest[i] == ' ' || rest[i] == '\t' {
				endIdx = i
				break
			}
		}
		dest = rest[:endIdx]
		afterDest = rest[endIdx:]
	}
	if strings.TrimSpace(afterDest) != "" {
		if len(afterDest) == 0 || (afterDest[0] != ' ' && afterDest[0] != '\t') {
			return "", "", false
		}
		titleRest := strings.TrimLeft(afterDest, " \t")
		if !isValidRefTitleOnly(titleRest) {
			return "", "", false
		}
	}
	return label, dest, true
}

func isValidRefTitleOnly(s string) bool {
	if len(s) < 2 {
		return false
	}
	var closeChar byte
	switch s[0] {
	case '"':
		closeChar = '"'
	case '\'':
		closeChar = '\''
	case '(':
		closeChar = ')'
	default:
		return false
	}
	for i := 1; i < len(s); i++ {
		if s[i] == '\\' {
			i++
			continue
		}
		if s[i] == '(' && closeChar == ')' {
			return false
		}
		if s[i] == closeChar {
			return strings.TrimSpace(s[i+1:]) == ""
		}
	}
	return false
}

func findMatchingCloseBracket(s string, openIdx int) int {
	depth := 1
	for j := openIdx + 1; j < len(s); j++ {
		if s[j] == '\\' {
			j++
			continue
		}
		switch s[j] {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return j
			}
		}
	}
	return -1
}

func findFlatCloseBracket(s string, openIdx int) int {
	for j := openIdx + 1; j < len(s); j++ {
		if s[j] == '\\' {
			j++
			continue
		}
		if s[j] == '[' {
			return -1
		}
		if s[j] == ']' {
			return j
		}
	}
	return -1
}

func extractParenContent(s string, openIdx int) (string, int, bool) {
	depth := 1
	for k := openIdx + 1; k < len(s); k++ {
		if s[k] == '\\' {
			k++
			continue
		}
		switch s[k] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return strings.TrimSpace(s[openIdx+1 : k]), k, true
			}
		}
	}
	return "", -1, false
}

func extractMarkdownLinkTargets(line string, refDefs map[string]string) []string {
	var targets []string
	n := len(line)
	for i := 0; i < n; i++ {
		if line[i] != '[' || isEscaped(line, i) {
			continue
		}
		closeBracket := findMatchingCloseBracket(line, i)
		if closeBracket < 0 {
			continue
		}
		inner := line[i+1 : closeBracket]

		if closeBracket+1 < n && line[closeBracket+1] == '(' {
			if raw, endParen, ok := extractParenContent(line, closeBracket+1); ok {
				targets = append(targets, extractMarkdownLinkTargets(inner, refDefs)...)
				targets = append(targets, parseLinkDestination(raw))
				i = endParen
				continue
			}
		}

		if closeBracket+1 < n && line[closeBracket+1] == '[' {
			if refEnd := findFlatCloseBracket(line, closeBracket+1); refEnd >= 0 {
				rawLabel := line[closeBracket+2 : refEnd]
				label := normalizeRefLabel(rawLabel)
				if strings.TrimSpace(rawLabel) == "" {
					label = normalizeRefLabel(inner)
				}
				targets = append(targets, extractMarkdownLinkTargets(inner, refDefs)...)
				if dest, found := refDefs[label]; found {
					targets = append(targets, dest)
				}
				i = refEnd
				continue
			}
		}

		if len(refDefs) > 0 {
			if label := normalizeRefLabel(inner); label != "" {
				if dest, found := refDefs[label]; found {
					targets = append(targets, extractMarkdownLinkTargets(inner, refDefs)...)
					targets = append(targets, dest)
					i = closeBracket
					continue
				}
			}
		}
	}
	return targets
}

func parseLinkDestination(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "<") {
		if end := strings.IndexByte(trimmed[1:], '>'); end >= 0 {
			return strings.TrimSpace(trimmed[1 : 1+end])
		}
	}
	// Strip optional title separated by whitespace ("title" or 'title').
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] == ' ' || trimmed[i] == '\t' {
			rest := strings.TrimSpace(trimmed[i:])
			if strings.HasPrefix(rest, "\"") || strings.HasPrefix(rest, "'") || strings.HasPrefix(rest, "(") {
				return strings.TrimSpace(trimmed[:i])
			}
		}
	}
	return trimmed
}

func hasExplicitScheme(target string) bool {
	colon := strings.IndexByte(target, ':')
	if colon <= 0 {
		return false
	}
	// If a slash appears before the colon, it's a path, not a scheme.
	if slash := strings.IndexByte(target[:colon], '/'); slash >= 0 {
		return false
	}
	for i := 0; i < colon; i++ {
		c := target[i]
		if i == 0 {
			if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') {
				return false
			}
		} else if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '+' && c != '-' && c != '.' {
			return false
		}
	}
	return true
}

func normalizeEnforcement(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), "block") {
		return "block"
	}
	return "warn"
}

func normalizeFreshness(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "fresh":
		return "fresh"
	case "stale":
		return "stale"
	case "broken":
		return "broken"
	default:
		return "unknown"
	}
}

func buildSummary(
	status string,
	broken []BrokenLink,
	lint []LintIssue,
	missing []MissingDocUpdate,
	freshness string,
) string {
	var parts []string
	if len(broken) > 0 {
		parts = append(parts, fmt.Sprintf("%d broken link(s)", len(broken)))
	}
	if len(lint) > 0 {
		parts = append(parts, fmt.Sprintf("%d lint issue(s)", len(lint)))
	}
	if len(missing) > 0 {
		parts = append(parts, fmt.Sprintf("%d missing doc update(s)", len(missing)))
	}
	if freshness == "stale" || freshness == "broken" {
		parts = append(parts, "context freshness "+freshness)
	}
	if len(parts) == 0 {
		return "Doc Check " + status
	}
	return strings.Join(parts, ", ")
}
