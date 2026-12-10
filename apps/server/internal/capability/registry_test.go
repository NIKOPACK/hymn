package capability_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/capability"
)

func TestRegistryInvariants(t *testing.T) {
	t.Parallel()

	all := capability.All()
	if len(all) != 35 {
		t.Fatalf("len(All()) = %d, want 35", len(all))
	}

	defaults := capability.DefaultEnabled()
	if len(defaults) != 10 {
		t.Fatalf("len(DefaultEnabled()) = %d, want 10", len(defaults))
	}

	releaseCounts := map[string]int{}
	shippedCount := 0
	seenKeys := map[string]bool{}
	seenFeatures := map[string]bool{}
	shippedV03Keys := map[string]bool{
		"skillshare_sync":       true,
		"context_freshness":     true,
		"high_risk_approval":    true,
		"file_lane_guard":       true,
		"hybrid_synthesis":      true,
		"shareable_review_link": true,
		"rrweb_replay":          true,
		"bug_to_ai_fix":         true,
		"team_bots":             true,
		"trust_proof_card":      true,
		"doc_check":             true,
		"release_gate_rollback": true,
	}

	featureMapPath := filepath.Join("..", "..", "..", "..", "FEATURE_MAP.md")
	featureMapBytes, err := os.ReadFile(featureMapPath)
	if err != nil {
		t.Fatalf("read FEATURE_MAP.md: %v", err)
	}
	featureMapText := string(featureMapBytes)

	for _, d := range all {
		if seenKeys[d.Key] {
			t.Fatalf("duplicate capability key: %s", d.Key)
		}
		seenKeys[d.Key] = true

		if seenFeatures[d.FeatureID] {
			t.Fatalf("duplicate featureId: %s", d.FeatureID)
		}
		seenFeatures[d.FeatureID] = true

		releaseCounts[d.Release]++
		if d.Shipped {
			shippedCount++
		}
		switch d.Release {
		case "v0.1":
			if !d.Shipped || !d.DefaultEnabled {
				t.Fatalf("v0.1 capability %q must have Shipped=true and DefaultEnabled=true", d.Key)
			}
		case "v0.2":
			if !d.Shipped || d.DefaultEnabled {
				t.Fatalf("v0.2 capability %q must have Shipped=true and DefaultEnabled=false", d.Key)
			}
		case "v0.3":
			wantShipped := shippedV03Keys[d.Key]
			if d.Shipped != wantShipped || d.DefaultEnabled {
				t.Fatalf("v0.3 capability %q must have Shipped=%v and DefaultEnabled=false", d.Key, wantShipped)
			}
		default:
			t.Fatalf("unexpected release %q on capability %q", d.Release, d.Key)
		}

		if _, ok := capability.Lookup(d.Key); !ok {
			t.Fatalf("Lookup(%q) failed", d.Key)
		}

		if !strings.Contains(featureMapText, d.Key) {
			t.Fatalf("FEATURE_MAP.md missing capability key %q", d.Key)
		}
	}

	if releaseCounts["v0.1"] != 10 || releaseCounts["v0.2"] != 13 || releaseCounts["v0.3"] != 12 {
		t.Fatalf("release counts = %+v, want v0.1=10 v0.2=13 v0.3=12", releaseCounts)
	}
	if shippedCount != 35 {
		t.Fatalf("shippedCount = %d, want 35 (10 v0.1 + all 13 v0.2 + all 12 v0.3)", shippedCount)
	}
}
