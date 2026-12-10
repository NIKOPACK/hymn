package doccheck_test

import (
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/doccheck"
)

func TestRunSkipsFencedAndInlineCodeAndFlagsSyntax(t *testing.T) {
	t.Parallel()

	// Fenced code blocks & inline code should NOT trigger heading jumps, multiple H1s, or broken links.
	clean := doccheck.Run(doccheck.RunInput{
		Docs: []doccheck.DocInput{
			{
				Path: "docs/guide.md",
				Content: "# Guide\n\n" +
					"Inline `[dead](missing.md)` and `### Jump` should be ignored.\n\n" +
					"```markdown\n# Second H1 Inside Fence\n[broken](javascript:alert(1))\n```\n\n" +
					"~~~\n#### Deep Heading In Tilde Fence\n~~~\n\n" +
					"## Details\n\nSee [Architecture](./arch.md#overview) and [Details](#details).\n",
			},
			{
				Path:    "docs/arch.md",
				Content: "# Architecture\n\n## Overview\n\nValid.\n",
			},
		},
		ExistingFiles:   []string{"docs/guide.md", "docs/arch.md"},
		Enforcement:     "block",
		FreshnessStatus: "fresh",
	})
	if clean.Status != "passed" || len(clean.BrokenLinks) != 0 || len(clean.LintIssues) != 0 {
		t.Fatalf("clean doccheck = %+v, want passed with 0 issues", clean)
	}

	// Unclosed fence, heading jump, multiple H1, empty link -> lint warnings.
	badLint := doccheck.Run(doccheck.RunInput{
		Docs: []doccheck.DocInput{
			{
				Path: "docs/bad.md",
				Content: "# Title 1\n\n" +
					"### Jumped to H3\n\n" +
					"# Second H1\n\n" +
					"Empty [link]()\n\n" +
					"```go\nfunc main() {}\n",
			},
		},
	})
	if badLint.Status != "warning" {
		t.Fatalf("badLint status = %q, want warning", badLint.Status)
	}
	ruleIDs := map[string]bool{}
	for _, iss := range badLint.LintIssues {
		ruleIDs[iss.RuleID] = true
	}
	for _, want := range []string{"MD001", "MD025", "MD042", "MD040"} {
		if !ruleIDs[want] {
			t.Fatalf("missing lint rule %s in %+v", want, badLint.LintIssues)
		}
	}
}

func TestRunLinkValidationAndSecurity(t *testing.T) {
	t.Parallel()

	res := doccheck.Run(doccheck.RunInput{
		Docs: []doccheck.DocInput{
			{
				Path: "docs/api/routes.md",
				Content: "# API Routes\n\n" +
					"- [Valid relative](../arch.md#core-flow)\n" +
					"- [Valid mailto](mailto:team@hymn.dev)\n" +
					"- [Valid external](https://example.com/docs)\n" +
					"- [Escape root](../../../etc/passwd)\n" +
					"- [Missing file](./nope.md)\n" +
					"- [Missing anchor](../arch.md#nonexistent)\n" +
					"- [Missing same-doc anchor](#missing-sec)\n" +
					"- [XSS link](javascript:alert(1))\n" +
					"- [Data URI](data:text/html,hi)\n" +
					"- [File URI](file:///etc/hosts)\n" +
					"- [Userinfo URL](https://user:pass@example.com/secret)\n" +
					"- [Dead external](https://dead.example.com/404)\n",
			},
			{
				Path:    "docs/arch.md",
				Content: "# Architecture\n\n## Core Flow\n\nOk.\n",
			},
		},
		ExistingFiles:           []string{"docs/api/routes.md", "docs/arch.md"},
		UnreachableExternalURLs: []string{"https://dead.example.com/404"},
		Enforcement:             "block",
	})

	if res.Status != "failed" {
		t.Fatalf("res.Status = %q, want failed (block enforcement)", res.Status)
	}
	if len(res.BrokenLinks) != 9 {
		t.Fatalf("BrokenLinks len = %d, want 9: %+v", len(res.BrokenLinks), res.BrokenLinks)
	}
}

func TestRunSourceToDocRulesAndFreshnessLinkage(t *testing.T) {
	t.Parallel()

	rules := []doccheck.Rule{
		{
			ID:               "r1",
			Name:             "API docs sync",
			SourceGlob:       "apps/server/internal/api/**",
			RequiredDocGlobs: []string{"docs/api/**", "contracts/openapi.yaml"},
			Enforcement:      "block",
			Enabled:          true,
		},
		{
			ID:               "r2",
			Name:             "UI changelog",
			SourceGlob:       "apps/web/src/**",
			RequiredDocGlobs: []string{"CHANGELOG.md"},
			Enforcement:      "warn",
			Enabled:          true,
		},
	}

	// API changed without doc update => missing doc update with rule enforcement=block => failed!
	missingBlock := doccheck.Run(doccheck.RunInput{
		ChangedFiles: []string{"apps/server/internal/api/pipelines.go"},
		Rules:        rules,
		Enforcement:  "warn",
	})
	if missingBlock.Status != "failed" || len(missingBlock.MissingDocUpdates) != 1 || missingBlock.MissingDocUpdates[0].RuleName != "API docs sync" {
		t.Fatalf("missingBlock = %+v, want failed with API docs sync", missingBlock)
	}

	// Only UI changed without CHANGELOG.md => rule enforcement=warn => warning.
	missingWarn := doccheck.Run(doccheck.RunInput{
		ChangedFiles: []string{"apps/web/src/app/App.tsx"},
		Rules:        rules,
		Enforcement:  "warn",
	})
	if missingWarn.Status != "warning" || len(missingWarn.MissingDocUpdates) != 1 {
		t.Fatalf("missingWarn = %+v, want warning", missingWarn)
	}

	// Both source and required doc updated => passed!
	synced := doccheck.Run(doccheck.RunInput{
		ChangedFiles:    []string{"apps/server/internal/api/pipelines.go", "contracts/openapi.yaml"},
		Rules:           rules,
		Enforcement:     "block",
		FreshnessStatus: "fresh",
	})
	if synced.Status != "passed" || len(synced.MissingDocUpdates) != 0 {
		t.Fatalf("synced = %+v, want passed", synced)
	}

	// Freshness stale => warning; freshness broken with block => failed.
	stale := doccheck.Run(doccheck.RunInput{FreshnessStatus: "stale", Enforcement: "warn"})
	if stale.Status != "warning" {
		t.Fatalf("stale status = %q, want warning", stale.Status)
	}
	broken := doccheck.Run(doccheck.RunInput{FreshnessStatus: "broken", Enforcement: "block"})
	if broken.Status != "failed" {
		t.Fatalf("broken status = %q, want failed", broken.Status)
	}
}

func TestRunReferenceLinksAndDefinitions(t *testing.T) {
	t.Parallel()

	// Valid reference links and fenced/inline code reference definitions should pass cleanly.
	clean := doccheck.Run(doccheck.RunInput{
		Docs: []doccheck.DocInput{
			{
				Path: "docs/guide.md",
				Content: "# Guide\n\n" +
					"See [Architecture][ARCH] and [arch-collapsed][] and [shortcut].\n\n" +
					"Inline `[Ignored][bad-inline]` and `[bad-inline]: javascript:alert(1)` should not trigger.\n\n" +
					"```markdown\n[fenced]: javascript:alert(1)\n[Bad][fenced]\n```\n\n" +
					"[arch]: ./arch.md#overview \"Architecture\"\n" +
					"[arch-collapsed]: ./arch.md 'Collapsed'\n" +
					"[shortcut]: https://example.com/docs (External)\n",
			},
			{
				Path:    "docs/arch.md",
				Content: "# Architecture\n\n## Overview\n\nOk.\n",
			},
		},
		ExistingFiles:   []string{"docs/guide.md", "docs/arch.md"},
		Enforcement:     "block",
		FreshnessStatus: "fresh",
	})
	if clean.Status != "passed" || len(clean.BrokenLinks) != 0 || len(clean.LintIssues) != 0 {
		t.Fatalf("clean reference doccheck = %+v, want passed with 0 issues", clean)
	}

	// Malicious or broken reference definitions and reference-style links must fail under block enforcement.
	bad := doccheck.Run(doccheck.RunInput{
		Docs: []doccheck.DocInput{
			{
				Path: "docs/api/ref.md",
				Content: "# Ref Links\n\n" +
					"- [API][api]\n" +
					"- [Collapsed][]\n" +
					"- [XSS][xss]\n\n" +
					"[api]: ./missing.md \"API\"\n" +
					"[Collapsed]: ./missing-collapsed.md\n" +
					"[xss]: javascript:alert(1)\n" +
					"[esc]: ../../../etc/passwd\n" +
					"[cred]: https://user:pass@example.com\n",
			},
		},
		ExistingFiles: []string{"docs/api/ref.md"},
		Enforcement:   "block",
	})
	if bad.Status != "failed" {
		t.Fatalf("bad reference doccheck status = %q, want failed (%+v)", bad.Status, bad)
	}
	seenTargets := map[string]bool{}
	for _, bl := range bad.BrokenLinks {
		seenTargets[bl.Target] = true
	}
	for _, want := range []string{
		"./missing.md",
		"./missing-collapsed.md",
		"javascript:alert(1)",
		"../../../etc/passwd",
		"https://user:pass@example.com",
	} {
		if !seenTargets[want] {
			t.Fatalf("expected broken target %q in %+v", want, bad.BrokenLinks)
		}
	}
}

func TestRunNestedBracketAndImageLinks(t *testing.T) {
	t.Parallel()

	// Valid nested image-inside-link badge passes.
	clean := doccheck.Run(doccheck.RunInput{
		Docs: []doccheck.DocInput{
			{
				Path:    "docs/readme.md",
				Content: "# Readme\n\n[![build](./ok.png)](./arch.md#overview)\n",
			},
			{
				Path:    "docs/arch.md",
				Content: "# Architecture\n\n## Overview\n\nOk.\n",
			},
		},
		ExistingFiles:   []string{"docs/readme.md", "docs/ok.png", "docs/arch.md"},
		Enforcement:     "block",
		FreshnessStatus: "fresh",
	})
	if clean.Status != "passed" || len(clean.BrokenLinks) != 0 {
		t.Fatalf("clean nested badge = %+v, want passed with 0 broken links", clean)
	}

	// Nested image-inside-link must validate BOTH inner image target and outer link target.
	bad := doccheck.Run(doccheck.RunInput{
		Docs: []doccheck.DocInput{
			{
				Path: "docs/readme.md",
				Content: "# Readme\n\n" +
					"[![build](./ok.png)](./missing.md)\n" +
					"[![build](./ok.png)](javascript:alert(1))\n" +
					"[![build](./missing-img.png)](./arch.md)\n" +
					"[![refimg][badimg]](./arch.md)\n\n" +
					"[badimg]: ./missing-ref-img.png\n",
			},
			{
				Path:    "docs/arch.md",
				Content: "# Architecture\n\nOk.\n",
			},
		},
		ExistingFiles: []string{"docs/readme.md", "docs/ok.png", "docs/arch.md"},
		Enforcement:   "block",
	})
	if bad.Status != "failed" {
		t.Fatalf("bad nested badge status = %q, want failed (%+v)", bad.Status, bad)
	}
	seenTargets := map[string]bool{}
	for _, bl := range bad.BrokenLinks {
		seenTargets[bl.Target] = true
	}
	for _, want := range []string{
		"./missing.md",
		"javascript:alert(1)",
		"./missing-img.png",
		"./missing-ref-img.png",
	} {
		if !seenTargets[want] {
			t.Fatalf("expected nested broken target %q in %+v", want, bad.BrokenLinks)
		}
	}

	// Traversal doc paths produce invalid-path lint error; query-only same-doc links resolve against own headings.
	edge := doccheck.Run(doccheck.RunInput{
		Docs: []doccheck.DocInput{
			{Path: "../escape.md", Content: "# Escape\n"},
			{Path: "docs/guide.md", Content: "# Overview\n\nSee [details](?tab=1#overview) and [bad](?tab=1#missing).\n"},
		},
		ExistingFiles: []string{"docs/guide.md"},
		Enforcement:   "block",
	})
	hasInvalidPath := false
	for _, li := range edge.LintIssues {
		if li.RuleID == "invalid-path" {
			hasInvalidPath = true
		}
	}
	if !hasInvalidPath {
		t.Fatalf("expected invalid-path lint issue for ../escape.md, got %+v", edge.LintIssues)
	}
	if len(edge.BrokenLinks) != 1 || edge.BrokenLinks[0].Target != "?tab=1#missing" {
		t.Fatalf("expected only ?tab=1#missing to break, got %+v", edge.BrokenLinks)
	}
}
