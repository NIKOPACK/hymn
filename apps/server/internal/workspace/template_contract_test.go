package workspace_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/harness"
	"github.com/hymn-dev/hymn/apps/server/internal/modelauth"
	"github.com/hymn-dev/hymn/apps/server/internal/workspace"
)

func TestCoderTemplateMatchesAdapterContractAndZeroSecretBaseline(t *testing.T) {
	t.Parallel()

	tfPath := filepath.Join("..", "..", "..", "..", "deploy", "coder", "hymn-my-desk", "main.tf")
	rawTF, err := os.ReadFile(tfPath)
	if err != nil {
		t.Fatalf("read %s: %v", tfPath, err)
	}
	tf := string(rawTF)

	// Verify every rich parameter emitted by CoderAdapter across Provision, Start, and UpdateLimits
	// is declared as a mutable coder_parameter in deploy/coder/hymn-my-desk/main.tf.
	var observedParams = make(map[string]struct{})
	client := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if req.Method == http.MethodPost && (strings.HasSuffix(req.URL.Path, "/workspaces") || strings.HasSuffix(req.URL.Path, "/builds")) {
				raw, _ := io.ReadAll(req.Body)
				var payload struct {
					RichParameterValues []struct {
						Name string `json:"name"`
					} `json:"rich_parameter_values"`
				}
				if decErr := json.Unmarshal(raw, &payload); decErr != nil {
					t.Fatalf("decode coder payload: %v", decErr)
				}
				for _, p := range payload.RichParameterValues {
					observedParams[p.Name] = struct{}{}
				}
				return &http.Response{
					StatusCode: http.StatusCreated,
					Body:       io.NopCloser(strings.NewReader(`{"id":"ws-ext-1"}`)),
					Header:     make(http.Header),
				}, nil
			}
			if req.Method == http.MethodPut && strings.HasSuffix(req.URL.Path, "/ttl") {
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{}`)), Header: make(http.Header)}, nil
			}
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
		}),
	}

	adapter := workspace.NewCoderAdapter("http://coder:7080", "tok", "22222222-2222-4222-8222-222222222222", "", client)

	for _, tc := range []struct {
		mode    string
		sharing string
		gateway modelauth.GatewayAdapter
	}{
		{mode: "byos", sharing: "strict_personal"},
		{mode: "byos", sharing: "team_shared"},
		{mode: "litellm_gateway", sharing: "strict_personal", gateway: stubGateway{}},
		{mode: "litellm_gateway", sharing: "strict_personal", gateway: nil},
	} {
		t3 := harness.NewT3CodeAdapter(tc.gateway, "http://litellm:4000")
		spec, specErr := t3.BuildLaunchSpec(context.Background(), harness.LaunchSpecRequest{
			TeamID:                    "team-1",
			MemberID:                  "member-1",
			WorkspaceID:               "ws-1",
			BranchName:                "feat/test",
			ModelAuthMode:             tc.mode,
			ByosAccountSharing:        tc.sharing,
			GatewayBaseURL:            "http://litellm:4000",
			DefaultModel:              "claude-sonnet-4",
			RPMLimit:                  60,
			MonthlyBudgetCents:        5000,
			LocalLLMEnabled:           true,
			LocalLLMProviderType:      "ollama",
			LocalLLMBaseURL:           "http://ollama:11434",
			LocalLLMDefaultModel:      "local-model",
			LocalLLMAirGappedFallback: true,
			SkillshareSyncEnabled:     true,
			SkillshareSourceDir:       ".skillshare",
			SkillshareTargets:         []string{"claude_code", "codex", "local_ide"},
			SkillshareRulesLocked:     true,
		})
		if specErr != nil {
			t.Fatalf("BuildLaunchSpec(%s/%s) error = %v", tc.mode, tc.sharing, specErr)
		}
		if _, provErr := adapter.Provision(context.Background(), workspace.ProvisionRequest{
			TeamID:                    "team-1",
			MemberID:                  "member-1",
			WorkspaceID:               "ws-1",
			Name:                      "desk-1",
			RepoRemoteURL:             "https://github.com/acme/repo.git",
			BranchName:                "feat/test",
			BlueprintPreset:           "dev",
			BlueprintLanguageStacks:   []string{"go", "node22"},
			BlueprintExposedPorts:     []int32{8080, 3000},
			BlueprintAIToolsJSON:      `{"t3Code":true,"claudeCode":true}`,
			BlueprintSharedCachePaths: []string{"/cache/go", ".cache/go-build"},
			ClonedFromSnapshotID:      "snap-1",
			SnapshotCommitSHA:         "abc1234def5678",
			SnapshotBundleB64:         "H4sIAAAAAAAA/w==",
			CPUMillicores:             2000,
			MemoryMB:                  2048,
			IdleTimeoutMinutes:        30,
			HarnessSpec:               spec,
		}); provErr != nil {
			t.Fatalf("Provision(%s/%s) error = %v", tc.mode, tc.sharing, provErr)
		}
		if _, startErr := adapter.Start(context.Background(), workspace.StartRequest{
			ExternalWorkspaceID: "ws-ext-1",
			CPUMillicores:       2000,
			MemoryMB:            2048,
			IdleTimeoutMinutes:  30,
			HarnessSpec:         spec,
		}); startErr != nil {
			t.Fatalf("Start(%s/%s) error = %v", tc.mode, tc.sharing, startErr)
		}
	}

	if len(observedParams) < 30 {
		t.Fatalf("expected >= 30 observed rich parameters, got %d", len(observedParams))
	}
	for _, requiredNewParam := range []string{
		"hymn_blueprint_language_stacks",
		"hymn_blueprint_exposed_ports",
		"hymn_blueprint_ai_tools",
		"hymn_blueprint_shared_cache_paths",
		"hymn_snapshot_commit_sha",
		"hymn_snapshot_bundle_b64",
		"hymn_enable_skillshare",
		"hymn_skillshare_source_dir",
		"hymn_skillshare_targets",
		"hymn_skillshare_rules_locked",
		"hymn_local_llm_enabled",
		"hymn_local_llm_provider",
		"hymn_local_llm_base_url",
		"hymn_local_llm_model",
		"hymn_local_llm_air_gapped_fallback",
		"ollama_host",
		"hymn_air_gapped_fallback_active",
	} {
		if _, ok := observedParams[requiredNewParam]; !ok {
			t.Fatalf("expected rich parameter %q to be emitted by CoderAdapter", requiredNewParam)
		}
	}
	for paramName := range observedParams {
		blockPattern := regexp.MustCompile(`(?s)data\s+"coder_parameter"\s+"` + regexp.QuoteMeta(paramName) + `"\s*\{(.*?)\n\}`)
		m := blockPattern.FindStringSubmatch(tf)
		if len(m) < 2 {
			t.Fatalf("main.tf missing coder_parameter block for %q", paramName)
		}
		if !strings.Contains(m[1], "mutable") || !strings.Contains(m[1], "true") {
			t.Fatalf("coder_parameter %q must set mutable = true", paramName)
		}
	}

	if !strings.Contains(tf, `slug         = "t3-code"`) {
		t.Fatalf("main.tf missing coder_app slug = t3-code")
	}

	// Zero-Secret Physical Baseline assertions on workspace container block.
	ctrIdx := strings.Index(tf, `resource "docker_container" "workspace"`)
	if ctrIdx < 0 {
		t.Fatalf("main.tf missing docker_container.workspace resource")
	}
	ctrBlock := tf[ctrIdx:]
	if strings.Contains(ctrBlock, "/var/run/docker.sock") {
		t.Fatalf("docker_container.workspace must never mount /var/run/docker.sock")
	}
	if strings.Contains(ctrBlock, ".ssh") {
		t.Fatalf("docker_container.workspace must never mount SSH keys")
	}
	for _, forbiddenSecret := range []string{"LITELLM_MASTER_KEY", "HYMN_MASTER_KEY", "POSTGRES_PASSWORD", "HYMN_DATABASE_URL", "CODER_SESSION_TOKEN"} {
		if strings.Contains(tf, forbiddenSecret) {
			t.Fatalf("main.tf must never reference secret %q", forbiddenSecret)
		}
	}
	if !strings.Contains(ctrBlock, "memory      =") || !strings.Contains(ctrBlock, "memory_swap =") {
		t.Fatalf("docker_container.workspace must enforce hard memory and memory_swap limits")
	}
}

type stubGateway struct{}

func (stubGateway) CheckHealth(_ context.Context, _ string) error { return nil }
func (stubGateway) IssueVirtualKey(_ context.Context, _ string, _ modelauth.VirtualKeyRequest) (modelauth.VirtualKeyGrant, error) {
	return modelauth.VirtualKeyGrant{VirtualKey: "sk-virt-contract-test"}, nil
}

func TestHymnDeskInitSkillshareEnforcementAndSymlinkContainment(t *testing.T) {
	t.Parallel()

	initPath := filepath.Join("..", "..", "..", "..", "deploy", "coder", "hymn-my-desk", "hymn-desk-init.sh")
	rawScript, err := os.ReadFile(initPath)
	if err != nil {
		t.Fatalf("read %s: %v", initPath, err)
	}
	scriptText := string(rawScript)

	// Extract blueprint recipe block and skillshare block directly from hymn-desk-init.sh
	// so tests execute the real production bash/node logic.
	bpStart := strings.Index(scriptText, "# Apply workspace blueprint recipe")
	bpEnd := strings.Index(scriptText, "# Restore workspace handoff snapshot")
	ssStart := strings.Index(scriptText, "# Zero-secret Skillshare sync")
	ssEnd := strings.Index(scriptText, "# Start preview Bug Ball")
	if bpStart < 0 || bpEnd <= bpStart || ssStart < 0 || ssEnd <= ssStart {
		t.Fatalf("failed to locate blueprint or skillshare blocks in hymn-desk-init.sh")
	}
	harnessScript := "set -euo pipefail\n" +
		"LOG_DIR=\"${HYMN_LOG_DIR}\"\n" +
		"WORKSPACE_DIR=\"${HYMN_WORKSPACE_DIR}\"\n" +
		"mkdir -p \"${LOG_DIR}\" \"${WORKSPACE_DIR}\"\n" +
		scriptText[bpStart:bpEnd] + "\n" +
		scriptText[ssStart:ssEnd] + "\n"

	runInit := func(t *testing.T, extraEnv ...string) (string, error) {
		t.Helper()
		cmd := exec.Command("bash", "-c", harnessScript)
		cmd.Env = append(os.Environ(), extraEnv...)
		out, runErr := cmd.CombinedOutput()
		return string(out), runErr
	}

	// 1. Blueprint aiTools.skillshare=true MUST NOT override HYMN_ENABLE_SKILLSHARE=false.
	tmp1 := t.TempDir()
	log1 := filepath.Join(tmp1, "log")
	ws1 := filepath.Join(tmp1, "ws")
	if out, runErr := runInit(t,
		"HYMN_LOG_DIR="+log1,
		"HYMN_WORKSPACE_DIR="+ws1,
		"HYMN_ENABLE_SKILLSHARE=false",
		`HYMN_BLUEPRINT_AI_TOOLS={"t3Code":true,"claudeCode":true,"codex":true,"skillshare":true}`,
	); runErr != nil {
		t.Fatalf("runInit blueprint bypass test err = %v\n%s", runErr, out)
	}
	bpEnv, err := os.ReadFile(filepath.Join(log1, "blueprint.env"))
	if err != nil {
		t.Fatalf("read blueprint.env: %v", err)
	}
	if !strings.Contains(string(bpEnv), "HYMN_ENABLE_SKILLSHARE=false") {
		t.Fatalf("blueprint.env bypassed disabled skillshare: %s", string(bpEnv))
	}
	if _, statErr := os.Stat(filepath.Join(log1, "skillshare-sync.json")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("skillshare-sync.json should not be created when HYMN_ENABLE_SKILLSHARE=false")
	}

	// 1b. Blueprint aiTools.skillshare=false can still opt out even when HYMN_ENABLE_SKILLSHARE=true.
	tmpOptOut := t.TempDir()
	logOptOut := filepath.Join(tmpOptOut, "log")
	wsOptOut := filepath.Join(tmpOptOut, "ws")
	if out, runErr := runInit(t,
		"HYMN_LOG_DIR="+logOptOut,
		"HYMN_WORKSPACE_DIR="+wsOptOut,
		"HYMN_ENABLE_SKILLSHARE=true",
		`HYMN_BLUEPRINT_AI_TOOLS={"t3Code":true,"claudeCode":true,"codex":true,"skillshare":false}`,
	); runErr != nil {
		t.Fatalf("runInit blueprint opt-out test err = %v\n%s", runErr, out)
	}
	if _, statErr := os.Stat(filepath.Join(logOptOut, "skillshare-sync.json")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("skillshare-sync.json should not be created when blueprint explicitly sets skillshare=false")
	}

	// 2. "." sourceDir must fail closed.
	tmpDot := t.TempDir()
	if _, runErr := runInit(t,
		"HYMN_LOG_DIR="+filepath.Join(tmpDot, "log"),
		"HYMN_WORKSPACE_DIR="+filepath.Join(tmpDot, "ws"),
		"HYMN_ENABLE_SKILLSHARE=true",
		"HYMN_SKILLSHARE_SOURCE_DIR=.",
	); runErr == nil {
		t.Fatalf("expected HYMN_SKILLSHARE_SOURCE_DIR=. to fail closed")
	}

	// 3. Symlink .skillshare -> outside dir must be blocked (never symlinked or chmodded).
	tmpSym := t.TempDir()
	logSym := filepath.Join(tmpSym, "log")
	wsSym := filepath.Join(tmpSym, "ws")
	outsideDir := filepath.Join(tmpSym, "outside-secret")
	_ = os.MkdirAll(wsSym, 0o755)
	_ = os.MkdirAll(outsideDir, 0o755)
	outsideFile := filepath.Join(outsideDir, "token.txt")
	_ = os.WriteFile(outsideFile, []byte("secret"), 0o600)
	if err := os.Symlink(outsideDir, filepath.Join(wsSym, ".skillshare")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if out, runErr := runInit(t,
		"HYMN_LOG_DIR="+logSym,
		"HYMN_WORKSPACE_DIR="+wsSym,
		"HYMN_ENABLE_SKILLSHARE=true",
		"HYMN_SKILLSHARE_SOURCE_DIR=.skillshare",
		"HYMN_SKILLSHARE_TARGETS=claude_code",
		"HYMN_SKILLSHARE_RULES_LOCKED=true",
	); runErr != nil {
		t.Fatalf("runInit symlink test err = %v\n%s", runErr, out)
	}
	syncJSONBytes, err := os.ReadFile(filepath.Join(logSym, "skillshare-sync.json"))
	if err != nil {
		t.Fatalf("read skillshare-sync.json: %v", err)
	}
	if !strings.Contains(string(syncJSONBytes), `"symlinkBlocked": true`) {
		t.Fatalf("expected symlinkBlocked=true in %s", string(syncJSONBytes))
	}
	if fi, _ := os.Stat(outsideFile); fi.Mode().Perm() != 0o600 {
		t.Fatalf("outside symlink target was modified: mode=%v", fi.Mode().Perm())
	}

	// 4. Stale directory replacement, lock a-w, and unlock u+w roundtrip.
	tmpLock := t.TempDir()
	logLock := filepath.Join(tmpLock, "log")
	wsLock := filepath.Join(tmpLock, "ws")
	skillDir := filepath.Join(wsLock, ".skillshare", "skills")
	_ = os.MkdirAll(skillDir, 0o755)
	skillFile := filepath.Join(skillDir, "SKILL.md")
	claudeFile := filepath.Join(wsLock, "CLAUDE.md")
	agentsFile := filepath.Join(wsLock, "AGENTS.md")
	_ = os.WriteFile(skillFile, []byte("# Skill\n"), 0o644)
	_ = os.WriteFile(claudeFile, []byte("# Rules\n"), 0o644)
	_ = os.WriteFile(agentsFile, []byte("# Agents\n"), 0o644)
	// Pre-populate a stale non-empty target directory to verify cleanup before symlink.
	staleTarget := filepath.Join(logLock, "skillshare-targets", "claude_code")
	_ = os.MkdirAll(staleTarget, 0o755)
	_ = os.WriteFile(filepath.Join(staleTarget, "old.txt"), []byte("stale"), 0o644)

	if out, runErr := runInit(t,
		"HYMN_LOG_DIR="+logLock,
		"HYMN_WORKSPACE_DIR="+wsLock,
		"HYMN_ENABLE_SKILLSHARE=true",
		"HYMN_SKILLSHARE_SOURCE_DIR=.skillshare",
		"HYMN_SKILLSHARE_TARGETS=claude_code",
		"HYMN_SKILLSHARE_RULES_LOCKED=true",
	); runErr != nil {
		t.Fatalf("runInit lock test err = %v\n%s", runErr, out)
	}
	if lst, lErr := os.Lstat(staleTarget); lErr != nil || lst.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected stale target directory to be replaced with symlink, got lstat=%v err=%v", lst, lErr)
	}
	for _, p := range []string{claudeFile, agentsFile, skillFile} {
		fi, sErr := os.Stat(p)
		if sErr != nil {
			t.Fatalf("stat %s: %v", p, sErr)
		}
		if fi.Mode().Perm()&0o222 != 0 {
			t.Fatalf("expected %s to be read-only when locked, got mode=%o", p, fi.Mode().Perm())
		}
	}

	// Toggle rulesLocked=false -> restores write permission u+w.
	if out, runErr := runInit(t,
		"HYMN_LOG_DIR="+logLock,
		"HYMN_WORKSPACE_DIR="+wsLock,
		"HYMN_ENABLE_SKILLSHARE=true",
		"HYMN_SKILLSHARE_SOURCE_DIR=.skillshare",
		"HYMN_SKILLSHARE_TARGETS=claude_code",
		"HYMN_SKILLSHARE_RULES_LOCKED=false",
	); runErr != nil {
		t.Fatalf("runInit unlock test err = %v\n%s", runErr, out)
	}
	for _, p := range []string{claudeFile, agentsFile, skillFile} {
		fi, sErr := os.Stat(p)
		if sErr != nil {
			t.Fatalf("stat %s after unlock: %v", p, sErr)
		}
		if fi.Mode().Perm()&0o200 == 0 {
			t.Fatalf("expected %s to have owner write bit restored when unlocked, got mode=%o", p, fi.Mode().Perm())
		}
	}
}
