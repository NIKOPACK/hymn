package workspace_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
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

	gw := stubGateway{}
	t3 := harness.NewT3CodeAdapter(gw, "http://litellm:4000")
	adapter := workspace.NewCoderAdapter("http://coder:7080", "tok", "22222222-2222-4222-8222-222222222222", "", client)

	for _, tc := range []struct {
		mode    string
		sharing string
	}{
		{mode: "byos", sharing: "strict_personal"},
		{mode: "byos", sharing: "team_shared"},
		{mode: "litellm_gateway", sharing: "strict_personal"},
	} {
		spec, specErr := t3.BuildLaunchSpec(context.Background(), harness.LaunchSpecRequest{
			TeamID:             "team-1",
			MemberID:           "member-1",
			WorkspaceID:        "ws-1",
			BranchName:         "feat/test",
			ModelAuthMode:      tc.mode,
			ByosAccountSharing: tc.sharing,
			GatewayBaseURL:     "http://litellm:4000",
			DefaultModel:       "claude-sonnet-4",
			RPMLimit:           60,
			MonthlyBudgetCents: 5000,
		})
		if specErr != nil {
			t.Fatalf("BuildLaunchSpec(%s/%s) error = %v", tc.mode, tc.sharing, specErr)
		}
		if _, provErr := adapter.Provision(context.Background(), workspace.ProvisionRequest{
			TeamID:               "team-1",
			MemberID:             "member-1",
			WorkspaceID:          "ws-1",
			Name:                 "desk-1",
			RepoRemoteURL:        "https://github.com/acme/repo.git",
			BranchName:           "feat/test",
			BlueprintPreset:      "dev",
			ClonedFromSnapshotID: "snap-1",
			CPUMillicores:        2000,
			MemoryMB:             2048,
			IdleTimeoutMinutes:   30,
			HarnessSpec:          spec,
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

	if len(observedParams) < 20 {
		t.Fatalf("expected >= 20 observed rich parameters, got %d", len(observedParams))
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
	for _, forbiddenSecret := range []string{"LITELLM_MASTER_KEY", "HYMN_MASTER_KEY", "POSTGRES_PASSWORD", "HYMN_DATABASE_URL"} {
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
