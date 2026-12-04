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
		if d.Release == "v0.1" && !d.Shipped {
			t.Fatalf("v0.1 capability %q must have Shipped=true", d.Key)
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
	if shippedCount != 16 {
		t.Fatalf("shippedCount = %d, want 16 (10 v0.1 + Slice 4 (tree_acl, access_resource_map) + Slice 5 (ssh_secret_proxy, sql_secret_proxy, container_action_proxy, local_llm))", shippedCount)
	}
}
