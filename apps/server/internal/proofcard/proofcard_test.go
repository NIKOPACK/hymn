package proofcard_test

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/hymn-dev/hymn/apps/server/internal/proofcard"
)

func TestSelectVerifierHeterogeneousAndFallback(t *testing.T) {
	t.Parallel()

	// Default available engines: claude_code <-> codex
	v, het, fallback, err := proofcard.SelectVerifier("claude_code", "", nil)
	if err != nil || v != "codex" || !het || fallback {
		t.Fatalf("claude_code auto = (%q, het=%v, fallback=%v, err=%v), want (codex, true, false, nil)", v, het, fallback, err)
	}

	v, het, fallback, err = proofcard.SelectVerifier("codex", "", nil)
	if err != nil || v != "claude_code" || !het || fallback {
		t.Fatalf("codex auto = (%q, het=%v, fallback=%v, err=%v), want (claude_code, true, false, nil)", v, het, fallback, err)
	}

	v, het, fallback, err = proofcard.SelectVerifier("local_llm", "", []string{"local_llm", "codex"})
	if err != nil || v != "codex" || !het || fallback {
		t.Fatalf("local_llm auto = (%q, het=%v, fallback=%v, err=%v), want (codex, true, false, nil)", v, het, fallback, err)
	}

	v, het, fallback, err = proofcard.SelectVerifier("human", "", []string{"local_llm"})
	if err != nil || v != "local_llm" || !het || fallback {
		t.Fatalf("human auto = (%q, het=%v, fallback=%v, err=%v), want (local_llm, true, false, nil)", v, het, fallback, err)
	}

	// Single-model deployment fallback: claude_code only -> same-origin fallback badge.
	v, het, fallback, err = proofcard.SelectVerifier("claude_code", "", []string{"claude_code"})
	if err != nil || v != "claude_code" || het || !fallback {
		t.Fatalf("claude_code single-model = (%q, het=%v, fallback=%v, err=%v), want (claude_code, false, true, nil)", v, het, fallback, err)
	}

	// Explicit same-origin requested verifier marks fallbackSameOrigin=true.
	v, het, fallback, err = proofcard.SelectVerifier("codex", "codex", nil)
	if err != nil || v != "codex" || het || !fallback {
		t.Fatalf("codex explicit same = (%q, het=%v, fallback=%v, err=%v), want (codex, false, true, nil)", v, het, fallback, err)
	}

	// Invalid inputs rejected.
	if _, _, _, err := proofcard.SelectVerifier("gpt4", "", nil); !errors.Is(err, proofcard.ErrInvalidBuilderEngine) {
		t.Fatalf("invalid builder err = %v, want ErrInvalidBuilderEngine", err)
	}
	if _, _, _, err := proofcard.SelectVerifier("claude_code", "human", nil); !errors.Is(err, proofcard.ErrInvalidVerifierEngine) {
		t.Fatalf("human verifier err = %v, want ErrInvalidVerifierEngine", err)
	}
}

func TestEvaluateNoFakeGreenMatrix(t *testing.T) {
	t.Parallel()

	basePassed := func() proofcard.EvalInput {
		return proofcard.EvalInput{
			AcceptanceCriteria: []proofcard.AcceptanceCriterion{
				{Name: "Idempotency key", Status: "passed", Detail: "14/14 tests passed"},
			},
			QASignals: proofcard.QASignals{
				DCOStatus:       "passed",
				DocCheckStatus:  "passed",
				FreshnessStatus: "fresh",
			},
			Risks: []proofcard.RiskItem{
				{Severity: "low", Title: "Minor log formatting", FilePath: "pay.go", Line: 12},
			},
			RawDiffSummary: "+func Pay() {}",
		}
	}

	// Baseline clean input => verified + readonly + allowlisted.
	clean := proofcard.Evaluate(basePassed())
	if clean.OverallStatus != "verified" || !clean.VerifierReadonly || !clean.VerifierEgressAllowlisted {
		t.Fatalf("clean evaluation = %+v, want verified/readonly/allowlisted", clean)
	}

	cases := []struct {
		name       string
		mutate     func(*proofcard.EvalInput)
		wantStatus string
	}{
		{
			name: "explicit unverified scope",
			mutate: func(in *proofcard.EvalInput) {
				in.UnverifiedScopes = []proofcard.UnverifiedScopeItem{{Scope: "payment_sandbox", Reason: "unreachable"}}
			},
			wantStatus: "attention_required",
		},
		{
			name: "unverified criterion",
			mutate: func(in *proofcard.EvalInput) {
				in.AcceptanceCriteria = append(in.AcceptanceCriteria, proofcard.AcceptanceCriterion{Name: "Load test", Status: "unverified"})
			},
			wantStatus: "attention_required",
		},
		{
			name: "diff truncated flag",
			mutate: func(in *proofcard.EvalInput) {
				in.DiffTruncated = true
			},
			wantStatus: "attention_required",
		},
		{
			name: "source unavailable",
			mutate: func(in *proofcard.EvalInput) {
				in.SourceUnavailable = true
			},
			wantStatus: "attention_required",
		},
		{
			name: "fallback same origin",
			mutate: func(in *proofcard.EvalInput) {
				in.FallbackSameOrigin = true
			},
			wantStatus: "attention_required",
		},
		{
			name: "empty acceptance criteria",
			mutate: func(in *proofcard.EvalInput) {
				in.AcceptanceCriteria = nil
			},
			wantStatus: "attention_required",
		},
		{
			name: "high risk present",
			mutate: func(in *proofcard.EvalInput) {
				in.Risks = append(in.Risks, proofcard.RiskItem{Severity: "high", Title: "Missing lock", FilePath: "refund.go", Line: 42})
			},
			wantStatus: "attention_required",
		},
		{
			name: "dco warning",
			mutate: func(in *proofcard.EvalInput) {
				in.QASignals.DCOStatus = "warning"
			},
			wantStatus: "attention_required",
		},
		{
			name: "doc warning",
			mutate: func(in *proofcard.EvalInput) {
				in.QASignals.DocCheckStatus = "warning"
			},
			wantStatus: "attention_required",
		},
		{
			name: "freshness stale",
			mutate: func(in *proofcard.EvalInput) {
				in.QASignals.FreshnessStatus = "stale"
			},
			wantStatus: "attention_required",
		},
		{
			name: "freshness broken",
			mutate: func(in *proofcard.EvalInput) {
				in.QASignals.FreshnessStatus = "broken"
			},
			wantStatus: "attention_required",
		},
		{
			name: "failed criterion",
			mutate: func(in *proofcard.EvalInput) {
				in.AcceptanceCriteria[0].Status = "failed"
			},
			wantStatus: "failed",
		},
		{
			name: "failed dco",
			mutate: func(in *proofcard.EvalInput) {
				in.QASignals.DCOStatus = "failed"
			},
			wantStatus: "failed",
		},
		{
			name: "failed doc check",
			mutate: func(in *proofcard.EvalInput) {
				in.QASignals.DocCheckStatus = "failed"
			},
			wantStatus: "failed",
		},
	}

	for _, tc := range cases {
		in := basePassed()
		tc.mutate(&in)
		out := proofcard.Evaluate(in)
		if out.OverallStatus != tc.wantStatus {
			t.Errorf("%s: OverallStatus = %q, want %q (out=%+v)", tc.name, out.OverallStatus, tc.wantStatus, out)
		}
	}
}

func TestEvaluateScrubsSecretsCapsTop3RisksAndTruncatesUTF8(t *testing.T) {
	t.Parallel()

	// Build a multi-byte UTF-8 diff > 64 KiB containing a secret token.
	chunk := strings.Repeat("界", 15000) + "\n+OPENAI_API_KEY=sk-ant-supersecret123456\n" + strings.Repeat("a", 30000)
	out := proofcard.Evaluate(proofcard.EvalInput{
		AcceptanceCriteria: []proofcard.AcceptanceCriterion{
			{Name: "API check", Status: "passed"},
		},
		Risks: []proofcard.RiskItem{
			{Severity: "low", Title: "Low 1"},
			{Severity: "high", Title: "High 1"},
			{Severity: "medium", Title: "Med 1"},
			{Severity: "high", Title: "High 2"},
		},
		UnverifiedScopes: []proofcard.UnverifiedScopeItem{
			{Scope: "git_diff", Reason: "Duplicate check"},
		},
		RawDiffSummary: chunk,
	})

	if !out.DiffTruncated {
		t.Fatalf("expected DiffTruncated=true")
	}
	if len(out.RawDiffSummary) > proofcard.MaxDiffSummaryBytes {
		t.Fatalf("RawDiffSummary len = %d, exceeds %d", len(out.RawDiffSummary), proofcard.MaxDiffSummaryBytes)
	}
	if !utf8.ValidString(out.RawDiffSummary) {
		t.Fatalf("truncated RawDiffSummary is invalid UTF-8")
	}
	if strings.Contains(out.RawDiffSummary, "sk-ant-supersecret123456") {
		t.Fatalf("RawDiffSummary leaked secret token")
	}
	if !strings.Contains(out.RawDiffSummary, "[REDACTED]") {
		t.Fatalf("expected secret token to be replaced with [REDACTED]")
	}
	if len(out.TopRisks) != 3 || out.DroppedRiskCount != 1 {
		t.Fatalf("TopRisks len=%d dropped=%d, want 3 and 1", len(out.TopRisks), out.DroppedRiskCount)
	}
	if out.TopRisks[0].Severity != "high" || out.TopRisks[1].Severity != "high" || out.TopRisks[2].Severity != "medium" {
		t.Fatalf("TopRisks ordering = %+v", out.TopRisks)
	}
	// Deduplicated git_diff unverified scope: should appear once.
	diffScopes := 0
	for _, u := range out.UnverifiedScopes {
		if u.Scope == "git_diff" {
			diffScopes++
		}
	}
	if diffScopes != 1 {
		t.Fatalf("git_diff scope count = %d, want 1", diffScopes)
	}
}

func TestSelectVerifierAllowlistAndBreakingChangesNoFakeGreen(t *testing.T) {
	t.Parallel()

	// Requested verifier not present in availableEngines must be rejected.
	if _, _, _, err := proofcard.SelectVerifier("claude_code", "claude_code", []string{"codex"}); !errors.Is(err, proofcard.ErrInvalidVerifierEngine) {
		t.Fatalf("requested engine outside availableEngines err = %v, want ErrInvalidVerifierEngine", err)
	}

	// Breaking API contract changes and required-but-unknown QA signals must never produce "verified".
	out := proofcard.Evaluate(proofcard.EvalInput{
		RequireDCO: true,
		AcceptanceCriteria: []proofcard.AcceptanceCriterion{
			{Name: "Tests", Status: "passed"},
		},
		VisualContractSummary: proofcard.VisualContractSummary{
			HasOpenAPIDiff:  true,
			BreakingChanges: 2,
		},
		QASignals: proofcard.QASignals{
			DCOStatus: "unknown",
		},
	})
	if out.OverallStatus != "attention_required" {
		t.Fatalf("BreakingChanges + RequireDCO unknown status = %q, want attention_required", out.OverallStatus)
	}
}
