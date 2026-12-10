package doccheck_test

import (
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/doccheck"
)

func TestPropertyDocCheckRemovedDocsNeverSatisfyRule(t *testing.T) {
	t.Parallel()

	const seed uint64 = 0xd0c00006
	rng := rand.New(rand.NewPCG(seed, seed^0xabcd))
	sourcePaths := []string{
		"apps/web/src/app/[id]/page.tsx",
		"apps/web/src/app/[slug]/route.ts",
		"apps/server/internal/api/routes.go",
	}
	candidateDocs := []string{
		"docs/api/routes.md",
		"docs/api/auth.md",
		"docs/api/changelog.md",
	}

	for trial := range 100 {
		src := sourcePaths[rng.IntN(len(sourcePaths))]

		// Pick 1..3 doc files to report in ChangedFiles, and mark a random subset as removed.
		docCount := 1 + rng.IntN(len(candidateDocs))
		perm := rng.Perm(len(candidateDocs))
		var changed []string
		changed = append(changed, src)
		var removed []string
		hasSurvivingDoc := false

		for i := range docCount {
			d := candidateDocs[perm[i]]
			changed = append(changed, d)
			if rng.IntN(2) == 1 {
				removed = append(removed, d)
			} else {
				hasSurvivingDoc = true
			}
		}

		res := doccheck.Run(doccheck.RunInput{
			ChangedFiles: changed,
			RemovedFiles: removed,
			Enforcement:  "block",
			Rules: []doccheck.Rule{
				{
					ID:               fmt.Sprintf("rule-%d", trial),
					Name:             "Require surviving API doc",
					SourceGlob:       "apps/**",
					RequiredDocGlobs: []string{"docs/api/**"},
					Enforcement:      "block",
					Enabled:          true,
				},
			},
		})

		wantMissing := !hasSurvivingDoc
		gotMissing := len(res.MissingDocUpdates) > 0
		if gotMissing != wantMissing {
			t.Fatalf("trial=%d (changed=%v, removed=%v): gotMissing=%v, want=%v", trial, changed, removed, gotMissing, wantMissing)
		}
		if wantMissing && res.Status != "failed" {
			t.Fatalf("trial=%d: expected failed status when all matching docs removed, got %q", trial, res.Status)
		}
		if !wantMissing && res.Status != "passed" {
			t.Fatalf("trial=%d: expected passed status with surviving doc, got %q (%+v)", trial, res.Status, res)
		}
	}
}
