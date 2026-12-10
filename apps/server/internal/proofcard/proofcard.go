// Package proofcard implements pure-Go heterogeneous dual-blind Trust Proof Card
// verifier pairing and strict no-fake-green evidence evaluation (F3.7).
package proofcard

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/hymn-dev/hymn/apps/server/internal/replay"
)

// MaxDiffSummaryBytes caps stored raw diff summaries at 64 KiB.
const MaxDiffSummaryBytes = 64 * 1024

var (
	// ErrInvalidBuilderEngine indicates an unsupported builder engine identifier.
	ErrInvalidBuilderEngine = errors.New("proofcard: invalid builder engine")
	// ErrInvalidVerifierEngine indicates an unsupported verifier engine identifier.
	ErrInvalidVerifierEngine = errors.New("proofcard: invalid verifier engine")
)

// AcceptanceCriterion represents one verified or unverified acceptance check item.
type AcceptanceCriterion struct {
	Name   string `json:"name"`
	Status string `json:"status"` // passed | failed | unverified
	Detail string `json:"detail"`
}

// VisualContractSummary captures UI preview and API contract diff highlights.
type VisualContractSummary struct {
	Kind            string `json:"kind"`
	PreviewURL      string `json:"previewUrl"`
	ScreenshotURL   string `json:"screenshotUrl"`
	HasOpenAPIDiff  bool   `json:"hasOpenapiDiff"`
	BreakingChanges int32  `json:"breakingChanges"`
	OpenAPISummary  string `json:"openapiSummary"`
	PerfSummary     string `json:"perfSummary"`
}

// QASignals aggregates delivery gate and QA replay signals attached to the card.
type QASignals struct {
	DCOStatus        string `json:"dcoStatus"`       // passed | failed | unknown
	DocCheckStatus   string `json:"docCheckStatus"`  // passed | warning | failed | unknown
	FreshnessStatus  string `json:"freshnessStatus"` // fresh | stale | broken | unknown
	ReplayEventCount int32  `json:"replayEventCount"`
	ReplayDurationMs int32  `json:"replayDurationMs"`
	ReplaySummary    string `json:"replaySummary"`
}

// RiskItem describes a single potential risk surfaced by the verifier.
type RiskItem struct {
	Severity string `json:"severity"` // high | medium | low
	Title    string `json:"title"`
	FilePath string `json:"filePath"`
	Line     int32  `json:"line"`
	Detail   string `json:"detail"`
}

// UnverifiedScopeItem explicitly records a verification blind spot.
type UnverifiedScopeItem struct {
	Scope  string `json:"scope"`
	Reason string `json:"reason"`
}

// EvalInput holds all raw inputs for deterministic Trust Proof Card evaluation.
type EvalInput struct {
	FallbackSameOrigin    bool
	SourceUnavailable     bool
	RequireDCO            bool
	RequireDocCheck       bool
	RequireFreshness      bool
	AcceptanceCriteria    []AcceptanceCriterion
	VisualContractSummary VisualContractSummary
	QASignals             QASignals
	Risks                 []RiskItem
	UnverifiedScopes      []UnverifiedScopeItem
	RawDiffSummary        string
	RawDiffLineCount      int32
	DiffTruncated         bool
}

// EvalOutput holds the sanitized, capped, no-fake-green proof card output.
type EvalOutput struct {
	VerifierReadonly          bool
	VerifierEgressAllowlisted bool
	OverallStatus             string
	AcceptanceCriteria        []AcceptanceCriterion
	VisualContractSummary     VisualContractSummary
	QASignals                 QASignals
	TopRisks                  []RiskItem
	DroppedRiskCount          int
	UnverifiedScopes          []UnverifiedScopeItem
	RawDiffSummary            string
	RawDiffLineCount          int32
	DiffTruncated             bool
}

// IsValidBuilderEngine reports whether engine is a valid builder engine.
func IsValidBuilderEngine(engine string) bool {
	switch engine {
	case "claude_code", "codex", "local_llm", "human":
		return true
	default:
		return false
	}
}

// IsValidVerifierEngine reports whether engine is a valid verifier engine.
func IsValidVerifierEngine(engine string) bool {
	switch engine {
	case "claude_code", "codex", "local_llm":
		return true
	default:
		return false
	}
}

// SelectVerifier picks an isolated verifier engine, preferring a heterogeneous model
// and marking fallbackSameOrigin when only the builder's own engine is available or requested.
func SelectVerifier(builderEngine, requestedVerifier string, availableEngines []string) (verifier string, heterogeneous bool, fallbackSameOrigin bool, err error) {
	builder := strings.TrimSpace(builderEngine)
	if !IsValidBuilderEngine(builder) {
		return "", false, false, fmt.Errorf("%w: %q", ErrInvalidBuilderEngine, builderEngine)
	}

	var avail []string
	if len(availableEngines) == 0 {
		avail = []string{"claude_code", "codex"}
	} else {
		seen := make(map[string]struct{}, len(availableEngines))
		for _, eng := range availableEngines {
			trimmed := strings.TrimSpace(eng)
			if !IsValidVerifierEngine(trimmed) {
				return "", false, false, fmt.Errorf("%w: %q", ErrInvalidVerifierEngine, eng)
			}
			if _, ok := seen[trimmed]; !ok {
				seen[trimmed] = struct{}{}
				avail = append(avail, trimmed)
			}
		}
	}

	req := strings.TrimSpace(requestedVerifier)
	if req != "" {
		if !IsValidVerifierEngine(req) {
			return "", false, false, fmt.Errorf("%w: %q", ErrInvalidVerifierEngine, requestedVerifier)
		}
		if len(availableEngines) > 0 && !slices.Contains(avail, req) {
			return "", false, false, fmt.Errorf("%w: requested verifier %q is not in available engines", ErrInvalidVerifierEngine, req)
		}
		same := req == builder
		return req, !same, same, nil
	}

	var preference []string
	switch builder {
	case "claude_code":
		preference = []string{"codex", "local_llm"}
	case "codex":
		preference = []string{"claude_code", "local_llm"}
	case "local_llm":
		preference = []string{"claude_code", "codex"}
	case "human":
		preference = []string{"claude_code", "codex", "local_llm"}
	}

	for _, candidate := range preference {
		if slices.Contains(avail, candidate) {
			return candidate, true, false, nil
		}
	}

	if builder == "human" {
		// Human builder is always heterogeneous vs any valid verifier engine.
		return "claude_code", true, false, nil
	}
	return builder, false, true, nil
}

// Evaluate applies strict no-fake-green invariants, secret scrubbing, UTF-8 safe 64 KiB
// diff truncation, top-3 risk sorting, and blind-spot aggregation.
func Evaluate(in EvalInput) EvalOutput {
	criteria := make([]AcceptanceCriterion, 0, len(in.AcceptanceCriteria))
	hasFailedCriterion := false
	var unverifiedCriteria []string
	for _, c := range in.AcceptanceCriteria {
		name := strings.TrimSpace(c.Name)
		if name == "" {
			name = "Unnamed check"
		}
		status := normalizeCriterionStatus(c.Status)
		switch status {
		case "failed":
			hasFailedCriterion = true
		case "unverified":
			unverifiedCriteria = append(unverifiedCriteria, name)
		}
		criteria = append(criteria, AcceptanceCriterion{
			Name:   replay.ScrubLogText(name),
			Status: status,
			Detail: replay.ScrubLogText(strings.TrimSpace(c.Detail)),
		})
	}

	scrubbedDiff := replay.ScrubLogText(in.RawDiffSummary)
	diffTruncated := in.DiffTruncated
	if len(scrubbedDiff) > MaxDiffSummaryBytes {
		scrubbedDiff = truncateUTF8MaxBytes(scrubbedDiff, MaxDiffSummaryBytes)
		diffTruncated = true
	}

	lineCount := in.RawDiffLineCount
	if lineCount < 0 {
		lineCount = 0
	}
	if lineCount == 0 && scrubbedDiff != "" {
		lineCount = int32(strings.Count(scrubbedDiff, "\n") + 1)
	}

	// Normalize & sort risks by severity (high > medium > low), preserving relative order.
	normalizedRisks := make([]RiskItem, 0, len(in.Risks))
	for _, r := range in.Risks {
		title := strings.TrimSpace(r.Title)
		if title == "" {
			continue
		}
		line := r.Line
		if line < 0 {
			line = 0
		}
		normalizedRisks = append(normalizedRisks, RiskItem{
			Severity: normalizeSeverity(r.Severity),
			Title:    replay.ScrubLogText(title),
			FilePath: strings.TrimSpace(r.FilePath),
			Line:     line,
			Detail:   replay.ScrubLogText(strings.TrimSpace(r.Detail)),
		})
	}
	slices.SortStableFunc(normalizedRisks, func(a, b RiskItem) int {
		ra := severityRank(a.Severity)
		rb := severityRank(b.Severity)
		if ra != rb {
			if ra > rb {
				return -1
			}
			return 1
		}
		return 0
	})
	droppedRisks := 0
	topRisks := normalizedRisks
	if len(topRisks) > 3 {
		droppedRisks = len(topRisks) - 3
		topRisks = topRisks[:3]
	}

	hasHighRisk := false
	for _, r := range topRisks {
		if r.Severity == "high" {
			hasHighRisk = true
			break
		}
	}

	// Deduplicate unverified scopes and auto-append blind spots.
	unverified := make([]UnverifiedScopeItem, 0, len(in.UnverifiedScopes)+3)
	seenScope := make(map[string]struct{})
	addScope := func(scope, reason string) {
		s := strings.TrimSpace(scope)
		r := strings.TrimSpace(reason)
		if s == "" && r == "" {
			return
		}
		if s == "" {
			s = "unspecified_scope"
		}
		if r == "" {
			r = "Verification incomplete"
		}
		key := strings.ToLower(s)
		if _, ok := seenScope[key]; ok {
			return
		}
		seenScope[key] = struct{}{}
		unverified = append(unverified, UnverifiedScopeItem{
			Scope:  replay.ScrubLogText(s),
			Reason: replay.ScrubLogText(r),
		})
	}

	for _, u := range in.UnverifiedScopes {
		addScope(u.Scope, u.Reason)
	}
	if diffTruncated {
		addScope("git_diff", "Raw diff exceeded 64 KiB budget and was truncated before review")
	}
	if in.SourceUnavailable {
		addScope("external_source", "Upstream git, test runner, or contract source was unavailable")
	}
	for _, cname := range unverifiedCriteria {
		addScope("criterion:"+cname, "Acceptance criterion remained unverified")
	}

	qa := QASignals{
		DCOStatus:        normalizeDCOStatus(in.QASignals.DCOStatus),
		DocCheckStatus:   normalizeDocStatus(in.QASignals.DocCheckStatus),
		FreshnessStatus:  normalizeFreshnessStatus(in.QASignals.FreshnessStatus),
		ReplayEventCount: max(0, in.QASignals.ReplayEventCount),
		ReplayDurationMs: max(0, in.QASignals.ReplayDurationMs),
		ReplaySummary:    replay.ScrubLogText(strings.TrimSpace(in.QASignals.ReplaySummary)),
	}
	if in.RequireDCO && qa.DCOStatus == "unknown" {
		addScope("dco_gate", "DCO sign-off check has not been verified for this branch")
	}
	if in.RequireDocCheck && qa.DocCheckStatus == "unknown" {
		addScope("doc_check", "Doc Check gate has not been verified for this branch")
	}
	if in.RequireFreshness && qa.FreshnessStatus == "unknown" {
		addScope("context_freshness", "Context freshness has not been scanned for this repository")
	}

	visual := VisualContractSummary{
		Kind:            strings.TrimSpace(in.VisualContractSummary.Kind),
		PreviewURL:      strings.TrimSpace(in.VisualContractSummary.PreviewURL),
		ScreenshotURL:   strings.TrimSpace(in.VisualContractSummary.ScreenshotURL),
		HasOpenAPIDiff:  in.VisualContractSummary.HasOpenAPIDiff,
		BreakingChanges: max(0, in.VisualContractSummary.BreakingChanges),
		OpenAPISummary:  replay.ScrubLogText(strings.TrimSpace(in.VisualContractSummary.OpenAPISummary)),
		PerfSummary:     replay.ScrubLogText(strings.TrimSpace(in.VisualContractSummary.PerfSummary)),
	}
	if visual.BreakingChanges > 0 {
		addScope("openapi_breaking_changes", fmt.Sprintf("%d breaking API contract changes require human review", visual.BreakingChanges))
	}

	overallStatus := "verified"
	switch {
	case hasFailedCriterion || qa.DCOStatus == "failed" || qa.DocCheckStatus == "failed":
		overallStatus = "failed"
	case len(unverified) > 0 ||
		diffTruncated ||
		in.SourceUnavailable ||
		in.FallbackSameOrigin ||
		len(criteria) == 0 ||
		hasHighRisk ||
		visual.BreakingChanges > 0 ||
		qa.DCOStatus == "warning" ||
		qa.DocCheckStatus == "warning" ||
		qa.FreshnessStatus == "stale" ||
		qa.FreshnessStatus == "broken":
		overallStatus = "attention_required"
	}

	return EvalOutput{
		VerifierReadonly:          true,
		VerifierEgressAllowlisted: true,
		OverallStatus:             overallStatus,
		AcceptanceCriteria:        criteria,
		VisualContractSummary:     visual,
		QASignals:                 qa,
		TopRisks:                  topRisks,
		DroppedRiskCount:          droppedRisks,
		UnverifiedScopes:          unverified,
		RawDiffSummary:            scrubbedDiff,
		RawDiffLineCount:          lineCount,
		DiffTruncated:             diffTruncated,
	}
}

func normalizeCriterionStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "passed":
		return "passed"
	case "failed":
		return "failed"
	default:
		return "unverified"
	}
}

func normalizeSeverity(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "high":
		return "high"
	case "medium":
		return "medium"
	default:
		return "low"
	}
}

func severityRank(s string) int {
	switch s {
	case "high":
		return 3
	case "medium":
		return 2
	default:
		return 1
	}
}

func normalizeDCOStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "passed":
		return "passed"
	case "warning":
		return "warning"
	case "failed":
		return "failed"
	default:
		return "unknown"
	}
}

func normalizeDocStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "passed":
		return "passed"
	case "warning":
		return "warning"
	case "failed":
		return "failed"
	default:
		return "unknown"
	}
}

func normalizeFreshnessStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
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

func truncateUTF8MaxBytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	const suffix = "\n... [diff truncated]"
	if maxBytes <= len(suffix) {
		cut := maxBytes
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		return s[:cut]
	}
	limit := maxBytes - len(suffix)
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit] + suffix
}
