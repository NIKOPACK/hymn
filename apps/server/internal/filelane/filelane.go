// Package filelane implements pure-Go POSIX path normalization, overlap detection,
// and AI avoidance prompt generation for F3.6 Live File-Lane Guardrails.
package filelane

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	// MaxPathLen is the maximum allowed byte length for a single normalized lane path.
	MaxPathLen = 240
	// MaxPathsPerClaim is the maximum number of paths allowed in one lane claim.
	MaxPathsPerClaim = 64
)

var (
	// ErrInvalidPath indicates a lane path or glob failed strict POSIX validation.
	ErrInvalidPath = errors.New("filelane: invalid lane path")
	// ErrInvalidPathSet indicates an empty or oversized lane path list.
	ErrInvalidPathSet = errors.New("filelane: invalid lane path list")
)

const forbiddenMetaChars = ";|&$`<>(){}'\"\n\r\t"

// NormalizePath validates and normalizes a POSIX relative path or glob pattern.
func NormalizePath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > MaxPathLen {
		return "", ErrInvalidPath
	}
	if strings.HasPrefix(trimmed, "/") || strings.Contains(trimmed, "\\") {
		return "", ErrInvalidPath
	}
	for i := range len(trimmed) {
		b := trimmed[i]
		if b == 0 || b < 0x20 || b == 0x7f {
			return "", ErrInvalidPath
		}
	}
	if strings.ContainsAny(trimmed, forbiddenMetaChars) {
		return "", ErrInvalidPath
	}

	hasTrailingSlash := strings.HasSuffix(trimmed, "/")
	body := strings.TrimSuffix(trimmed, "/")
	if body == "" {
		return "", ErrInvalidPath
	}

	segments := strings.Split(body, "/")
	for _, seg := range segments {
		if seg == "" || seg == "." || seg == ".." {
			return "", ErrInvalidPath
		}
		if seg != "**" {
			if _, err := path.Match(seg, "probe"); err != nil {
				return "", ErrInvalidPath
			}
		}
	}

	cleaned := strings.Join(segments, "/")
	if hasTrailingSlash {
		last := segments[len(segments)-1]
		if last == "**" {
			return cleaned, nil
		}
		return cleaned + "/", nil
	}
	return cleaned, nil
}

// NormalizePaths validates, deduplicates, and deterministically sorts 1..64 lane paths.
func NormalizePaths(raw []string) ([]string, error) {
	if len(raw) == 0 || len(raw) > MaxPathsPerClaim {
		return nil, ErrInvalidPathSet
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		norm, err := NormalizePath(item)
		if err != nil {
			return nil, err
		}
		if _, exists := seen[norm]; exists {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	if len(out) == 0 || len(out) > MaxPathsPerClaim {
		return nil, ErrInvalidPathSet
	}
	slices.Sort(out)
	return out, nil
}

// PathsOverlap returns true when two normalized lane paths or globs can touch the same file.
func PathsOverlap(a, b string) bool {
	normA, errA := NormalizePath(a)
	normB, errB := NormalizePath(b)
	if errA != nil || errB != nil {
		return false
	}
	if normA == normB {
		return true
	}

	// Handle directory prefix semantics: "src/pay/" or plain non-glob "src/pay" vs "src/pay/refund.ts"
	// without falsely matching sibling "src/payment.ts".
	plainA := strings.TrimSuffix(normA, "/")
	plainB := strings.TrimSuffix(normB, "/")
	if !hasGlobMeta(plainA) && strings.HasPrefix(plainB, plainA+"/") {
		return true
	}
	if !hasGlobMeta(plainB) && strings.HasPrefix(plainA, plainB+"/") {
		return true
	}

	segsA, dirA := splitSegments(normA)
	segsB, dirB := splitSegments(normB)

	if segmentsOverlap(segsA, segsB) {
		return true
	}

	// Expanding a literal into a wildcard subtree would also expand regular files.
	if dirA && segmentsOverlap(append(segsA, "**"), segsB) {
		return true
	}
	if dirB && segmentsOverlap(segsA, append(segsB, "**")) {
		return true
	}
	return false
}

// FindOverlaps returns a deterministic sorted slice of overlapping path labels between
// candidatePaths and existingPaths.
func FindOverlaps(candidatePaths, existingPaths []string) []string {
	seen := make(map[string]struct{})
	var overlaps []string
	for _, cand := range candidatePaths {
		normCand, errA := NormalizePath(cand)
		if errA != nil {
			continue
		}
		for _, exist := range existingPaths {
			normExist, errB := NormalizePath(exist)
			if errB != nil {
				continue
			}
			if !PathsOverlap(normCand, normExist) {
				continue
			}
			label := moreSpecificPath(normCand, normExist)
			if _, ok := seen[label]; !ok {
				seen[label] = struct{}{}
				overlaps = append(overlaps, label)
			}
		}
	}
	slices.Sort(overlaps)
	return overlaps
}

// BuildAvoidanceHint formats a concise AI prompt injection warning for a detected file-lane collision.
func BuildAvoidanceHint(otherMemberName, otherHarness, otherBranch, overlapPath, severity string) string {
	member := strings.TrimSpace(otherMemberName)
	if member == "" {
		member = "Teammate"
	}
	harness := strings.TrimSpace(otherHarness)
	if harness == "" {
		harness = "workspace agent"
	}
	branch := strings.TrimSpace(otherBranch)
	if branch == "" {
		branch = "active branch"
	}
	target := strings.TrimSpace(overlapPath)
	if target == "" {
		target = "shared path"
	}
	if severity == "hard_block" {
		return fmt.Sprintf("HARD LANE LOCK: %s (%s on %s) holds an exclusive hard lock on %s. Do not modify this path until released.", member, harness, branch, target)
	}
	return fmt.Sprintf("COLLISION WARNING: %s (%s on %s) is actively editing %s. Coordinate or avoid overlapping edits.", member, harness, branch, target)
}

func moreSpecificPath(a, b string) string {
	segA, dirA := splitSegments(a)
	segB, dirB := splitSegments(b)
	scoreA := specificityScore(a, segA, dirA)
	scoreB := specificityScore(b, segB, dirB)
	if scoreA > scoreB {
		return a
	}
	if scoreB > scoreA {
		return b
	}
	if len(a) >= len(b) {
		return a
	}
	return b
}

func specificityScore(raw string, segs []string, isDir bool) int {
	score := len(segs) * 10
	if !hasGlobMeta(raw) {
		score += 5
	}
	if !isDir {
		score += 2
	}
	if slices.Contains(segs, "**") {
		score -= 8
	}
	return score
}

func splitSegments(norm string) ([]string, bool) {
	isDir := strings.HasSuffix(norm, "/")
	trimmed := strings.TrimSuffix(norm, "/")
	if trimmed == "" {
		return nil, isDir
	}
	return strings.Split(trimmed, "/"), isDir
}

func hasGlobMeta(s string) bool {
	return strings.ContainsAny(s, "*?[")
}

func segmentsOverlap(segsA, segsB []string) bool {
	n, m := len(segsA), len(segsB)
	memo := make([][]int8, n+1)
	for i := range memo {
		memo[i] = make([]int8, m+1)
	}

	var dp func(i, j int) bool
	dp = func(i, j int) bool {
		if i == n && j == m {
			return true
		}
		if memo[i][j] != 0 {
			return memo[i][j] == 1
		}
		res := false
		if i < n && segsA[i] == "**" {
			if dp(i+1, j) || (j < m && dp(i, j+1)) {
				res = true
			}
		}
		if !res && j < m && segsB[j] == "**" {
			if dp(i, j+1) || (i < n && dp(i+1, j)) {
				res = true
			}
		}
		if !res && i < n && j < m && segsA[i] != "**" && segsB[j] != "**" {
			if singleSegmentOverlap(segsA[i], segsB[j]) && dp(i+1, j+1) {
				res = true
			}
		}
		if res {
			memo[i][j] = 1
		} else {
			memo[i][j] = -1
		}
		return res
	}
	return dp(0, 0)
}

func singleSegmentOverlap(a, b string) bool {
	if a == b {
		return true
	}
	globA := hasGlobMeta(a)
	globB := hasGlobMeta(b)
	if !globA && !globB {
		return false
	}
	if a == "*" || b == "*" {
		return true
	}
	if globA && !globB {
		ok, err := path.Match(a, b)
		return err == nil && ok
	}
	if globB && !globA {
		ok, err := path.Match(b, a)
		return err == nil && ok
	}
	tokA, okA := parseSegGlob(a)
	tokB, okB := parseSegGlob(b)
	if !okA || !okB {
		return false
	}
	return globTokensOverlap(tokA, tokB)
}

type segTokenKind int

const (
	tokLiteral segTokenKind = iota
	tokAnyOne
	tokStar
	tokClass
)

type segToken struct {
	kind  segTokenKind
	ch    rune
	class string
}

func parseSegGlob(pat string) ([]segToken, bool) {
	if _, err := path.Match(pat, "x"); err != nil {
		return nil, false
	}
	var out []segToken
	for i := 0; i < len(pat); {
		switch pat[i] {
		case '*':
			if len(out) == 0 || out[len(out)-1].kind != tokStar {
				out = append(out, segToken{kind: tokStar})
			}
			i++
		case '?':
			out = append(out, segToken{kind: tokAnyOne})
			i++
		case '[':
			end := findClassEnd(pat, i)
			if end < 0 {
				return nil, false
			}
			out = append(out, segToken{kind: tokClass, class: pat[i : end+1]})
			i = end + 1
		case '\\':
			if i+1 >= len(pat) {
				return nil, false
			}
			r, size := utf8.DecodeRuneInString(pat[i+1:])
			out = append(out, segToken{kind: tokLiteral, ch: r})
			i += 1 + size
		default:
			r, size := utf8.DecodeRuneInString(pat[i:])
			out = append(out, segToken{kind: tokLiteral, ch: r})
			i += size
		}
	}
	return out, true
}

func findClassEnd(pat string, start int) int {
	i := start + 1
	if i < len(pat) && (pat[i] == '^' || pat[i] == '!') {
		i++
	}
	if i < len(pat) && pat[i] == ']' {
		i++
	}
	for i < len(pat) {
		if pat[i] == '\\' && i+1 < len(pat) {
			i += 2
			continue
		}
		if pat[i] == ']' {
			return i
		}
		i++
	}
	return -1
}

func (t segToken) matchesChar(r rune) bool {
	if r == '/' {
		return false
	}
	switch t.kind {
	case tokLiteral:
		return t.ch == r
	case tokAnyOne, tokStar:
		return true
	case tokClass:
		ok, err := path.Match(t.class, string(r))
		return err == nil && ok
	default:
		return false
	}
}

func classCandidateRunes(classPat string) []rune {
	if len(classPat) < 3 || classPat[0] != '[' || classPat[len(classPat)-1] != ']' {
		return nil
	}
	inner := classPat[1 : len(classPat)-1]
	if strings.HasPrefix(inner, "^") || strings.HasPrefix(inner, "!") {
		inner = inner[1:]
	}
	var out []rune
	for i := 0; i < len(inner); {
		if inner[i] == '\\' && i+1 < len(inner) {
			r, size := utf8.DecodeRuneInString(inner[i+1:])
			out = append(out, r)
			i += 1 + size
			continue
		}
		r, size := utf8.DecodeRuneInString(inner[i:])
		out = append(out, r)
		i += size
	}
	return out
}

func singleTokensShareChar(a, b segToken) bool {
	if a.kind == tokLiteral {
		return b.matchesChar(a.ch)
	}
	if b.kind == tokLiteral {
		return a.matchesChar(b.ch)
	}
	if a.kind == tokAnyOne || b.kind == tokAnyOne {
		return true
	}
	// Both are character classes; check explicit runes in both classes plus printable ASCII (and a non-ASCII probe for negated classes).
	for _, r := range classCandidateRunes(a.class) {
		if a.matchesChar(r) && b.matchesChar(r) {
			return true
		}
	}
	for _, r := range classCandidateRunes(b.class) {
		if a.matchesChar(r) && b.matchesChar(r) {
			return true
		}
	}
	for ch := 1; ch < 128; ch++ {
		r := rune(ch)
		if a.matchesChar(r) && b.matchesChar(r) {
			return true
		}
	}
	if a.matchesChar('中') && b.matchesChar('中') {
		return true
	}
	return false
}

func globTokensOverlap(a, b []segToken) bool {
	n, m := len(a), len(b)
	memo := make([][]int8, n+1)
	for i := range memo {
		memo[i] = make([]int8, m+1)
	}

	var dp func(i, j int) bool
	dp = func(i, j int) bool {
		if i == n && j == m {
			return true
		}
		if memo[i][j] != 0 {
			return memo[i][j] == 1
		}
		res := false
		if i < n && a[i].kind == tokStar {
			if dp(i+1, j) || (j < m && dp(i, j+1)) {
				res = true
			}
		}
		if !res && j < m && b[j].kind == tokStar {
			if dp(i, j+1) || (i < n && dp(i+1, j)) {
				res = true
			}
		}
		if !res && i < n && j < m && a[i].kind != tokStar && b[j].kind != tokStar {
			if singleTokensShareChar(a[i], b[j]) && dp(i+1, j+1) {
				res = true
			}
		}
		if res {
			memo[i][j] = 1
		} else {
			memo[i][j] = -1
		}
		return res
	}
	return dp(0, 0)
}
