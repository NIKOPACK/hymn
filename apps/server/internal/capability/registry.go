// Package capability defines the canonical catalog of 35 locked platform capabilities.
package capability

// Definition describes one locked platform capability and its default toggle state.
type Definition struct {
	Key            string
	FeatureID      string
	Release        string
	DefaultEnabled bool
	Shipped        bool
}

var registry = []Definition{
	{Key: "team_space_core", FeatureID: "F1.1", Release: "v0.1", DefaultEnabled: true, Shipped: true},
	{Key: "workspace_blueprints", FeatureID: "F1.2", Release: "v0.2", DefaultEnabled: false, Shipped: false},
	{Key: "my_desk_cli", FeatureID: "F1.3", Release: "v0.1", DefaultEnabled: true, Shipped: true},
	{Key: "workspace_snapshot_handoff", FeatureID: "F1.4", Release: "v0.2", DefaultEnabled: false, Shipped: false},
	{Key: "workspace_sleep_limit", FeatureID: "F1.5", Release: "v0.1", DefaultEnabled: true, Shipped: true},
	{Key: "skillshare_sync", FeatureID: "F1.6", Release: "v0.3", DefaultEnabled: false, Shipped: false},
	{Key: "local_ide_bridge", FeatureID: "F1.8", Release: "v0.2", DefaultEnabled: false, Shipped: false},
	{Key: "local_llm", FeatureID: "F10.4", Release: "v0.2", DefaultEnabled: false, Shipped: false},
	{Key: "context_freshness", FeatureID: "F7.5", Release: "v0.3", DefaultEnabled: false, Shipped: false},
	{Key: "tree_acl", FeatureID: "F2.0", Release: "v0.2", DefaultEnabled: false, Shipped: true},
	{Key: "access_resource_map", FeatureID: "F2.1", Release: "v0.2", DefaultEnabled: false, Shipped: true},
	{Key: "ssh_secret_proxy", FeatureID: "F2.2", Release: "v0.2", DefaultEnabled: false, Shipped: false},
	{Key: "sql_secret_proxy", FeatureID: "F2.3", Release: "v0.2", DefaultEnabled: false, Shipped: false},
	{Key: "container_action_proxy", FeatureID: "F2.4", Release: "v0.2", DefaultEnabled: false, Shipped: false},
	{Key: "model_auth_core", FeatureID: "F2.5", Release: "v0.1", DefaultEnabled: true, Shipped: true},
	{Key: "high_risk_approval", FeatureID: "F2.6", Release: "v0.3", DefaultEnabled: false, Shipped: false},
	{Key: "simple_task_board", FeatureID: "F3.1", Release: "v0.1", DefaultEnabled: true, Shipped: true},
	{Key: "task_branch_launch", FeatureID: "F3.2", Release: "v0.1", DefaultEnabled: true, Shipped: true},
	{Key: "file_lane_guard", FeatureID: "F3.6", Release: "v0.3", DefaultEnabled: false, Shipped: false},
	{Key: "branch_arena_core", FeatureID: "F4.1", Release: "v0.1", DefaultEnabled: true, Shipped: true},
	{Key: "preview_artifacts", FeatureID: "F4.2", Release: "v0.1", DefaultEnabled: true, Shipped: true},
	{Key: "arena_compare_pins", FeatureID: "F4.3", Release: "v0.1", DefaultEnabled: true, Shipped: true},
	{Key: "arena_adopt_cleanup", FeatureID: "F4.4", Release: "v0.1", DefaultEnabled: true, Shipped: true},
	{Key: "hybrid_synthesis", FeatureID: "F4.6", Release: "v0.3", DefaultEnabled: false, Shipped: false},
	{Key: "shareable_review_link", FeatureID: "F4.7", Release: "v0.3", DefaultEnabled: false, Shipped: false},
	{Key: "qa_desk_view", FeatureID: "F5.1", Release: "v0.2", DefaultEnabled: false, Shipped: false},
	{Key: "bug_floating_ball", FeatureID: "F5.2", Release: "v0.2", DefaultEnabled: false, Shipped: false},
	{Key: "rrweb_replay", FeatureID: "F5.3", Release: "v0.3", DefaultEnabled: false, Shipped: false},
	{Key: "bug_to_ai_fix", FeatureID: "F5.4", Release: "v0.3", DefaultEnabled: false, Shipped: false},
	{Key: "team_bots", FeatureID: "F8.1", Release: "v0.3", DefaultEnabled: false, Shipped: false},
	{Key: "trust_proof_card", FeatureID: "F3.7", Release: "v0.3", DefaultEnabled: false, Shipped: false},
	{Key: "pipeline_track", FeatureID: "F6.1", Release: "v0.2", DefaultEnabled: false, Shipped: false},
	{Key: "dco_gate", FeatureID: "F6.2", Release: "v0.2", DefaultEnabled: false, Shipped: false},
	{Key: "doc_check", FeatureID: "F6.4", Release: "v0.3", DefaultEnabled: false, Shipped: false},
	{Key: "release_gate_rollback", FeatureID: "F6.5", Release: "v0.3", DefaultEnabled: false, Shipped: false},
}

// All returns a copy of all locked capability definitions.
func All() []Definition {
	out := make([]Definition, len(registry))
	copy(out, registry)
	return out
}

// DefaultEnabled returns the keys of all Day-0 default-enabled capabilities.
func DefaultEnabled() []string {
	var keys []string
	for _, d := range registry {
		if d.DefaultEnabled {
			keys = append(keys, d.Key)
		}
	}
	return keys
}

// Lookup finds a capability definition by key.
func Lookup(key string) (Definition, bool) {
	for _, d := range registry {
		if d.Key == key {
			return d, true
		}
	}
	return Definition{}, false
}
