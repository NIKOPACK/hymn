package workspace_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/harness"
	"github.com/hymn-dev/hymn/apps/server/internal/modelauth"
	"github.com/hymn-dev/hymn/apps/server/internal/workspace"
)

type roundTripFunc func(req *http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

type fakeSleepStore struct {
	running []workspace.RunningWorkspace
	idle    []workspace.RunningWorkspace
	slept   []string
}

func (f *fakeSleepStore) SumRunningWorkspaceMemoryMB(_ context.Context) (int64, error) {
	var total int64
	for _, ws := range f.running {
		total += int64(ws.MemoryMB)
	}
	return total, nil
}

func (f *fakeSleepStore) ListRunningWorkspacesLRU(_ context.Context) ([]workspace.RunningWorkspace, error) {
	out := make([]workspace.RunningWorkspace, len(f.running))
	copy(out, f.running)
	return out, nil
}

func (f *fakeSleepStore) ListIdleRunningWorkspaces(_ context.Context, _ time.Time) ([]workspace.RunningWorkspace, error) {
	out := make([]workspace.RunningWorkspace, len(f.idle))
	copy(out, f.idle)
	return out, nil
}

func (f *fakeSleepStore) MarkWorkspaceSleeping(_ context.Context, _ string, workspaceID string) error {
	f.slept = append(f.slept, workspaceID)
	var kept []workspace.RunningWorkspace
	for _, ws := range f.running {
		if ws.ID != workspaceID {
			kept = append(kept, ws)
		}
	}
	f.running = kept
	return nil
}

type fakeWorkspaceAdapter struct {
	sleptExternal []string
	sleepErr      error
	failOnExtID   string
}

func (f *fakeWorkspaceAdapter) Provision(_ context.Context, _ workspace.ProvisionRequest) (workspace.InstanceStatus, error) {
	return workspace.InstanceStatus{ExternalWorkspaceID: "ext-new", Status: "running", HarnessURL: "http://coder/@me/ext-new/apps/t3-code"}, nil
}

func (f *fakeWorkspaceAdapter) Start(_ context.Context, req workspace.StartRequest) (workspace.InstanceStatus, error) {
	return workspace.InstanceStatus{ExternalWorkspaceID: req.ExternalWorkspaceID, Status: "running", HarnessURL: "http://coder/@me/" + req.ExternalWorkspaceID + "/apps/t3-code"}, nil
}

func (f *fakeWorkspaceAdapter) Sleep(_ context.Context, extID string) error {
	if f.failOnExtID != "" && extID == f.failOnExtID {
		return errors.New("sleep failed")
	}
	if f.sleepErr != nil {
		return f.sleepErr
	}
	f.sleptExternal = append(f.sleptExternal, extID)
	return nil
}

func (f *fakeWorkspaceAdapter) Stop(ctx context.Context, extID string) error {
	return f.Sleep(ctx, extID)
}

func (f *fakeWorkspaceAdapter) UpdateLimits(_ context.Context, _ string, _ workspace.LimitsUpdate) error {
	return nil
}

func TestCoderAdapterLifecycleAndFailClosed(t *testing.T) {
	t.Parallel()

	t.Run("unconfigured coder fails closed", func(t *testing.T) {
		t.Parallel()
		adapter := workspace.NewCoderAdapter("", "", "", "", nil)
		_, err := adapter.Provision(context.Background(), workspace.ProvisionRequest{Name: "ws"})
		if !errors.Is(err, workspace.ErrWorkspaceBackendUnavailable) {
			t.Fatalf("Provision() err = %v, want ErrWorkspaceBackendUnavailable", err)
		}
		if err := adapter.Sleep(context.Background(), "ext-1"); !errors.Is(err, workspace.ErrWorkspaceBackendUnavailable) {
			t.Fatalf("Sleep() err = %v, want ErrWorkspaceBackendUnavailable", err)
		}
	})

	t.Run("provision start sleep stop updateLimits and SSRF redirect block via Coder v2", func(t *testing.T) {
		t.Parallel()
		var transitions []string
		var ttlPayloads []string
		var provisionBody string
		var startBody string
		client := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.Header.Get("Coder-Session-Token") != "coder-tok" {
					t.Fatalf("missing coder token header")
				}
				if strings.HasSuffix(req.URL.Path, "/workspaces") {
					raw, _ := io.ReadAll(req.Body)
					provisionBody = string(raw)
					return &http.Response{
						StatusCode: http.StatusCreated,
						Body:       io.NopCloser(strings.NewReader(`{"id":"coder-ws-1"}`)),
						Header:     make(http.Header),
					}, nil
				}
				if strings.HasSuffix(req.URL.Path, "/ttl") && req.Method == http.MethodPut {
					raw, _ := io.ReadAll(req.Body)
					ttlPayloads = append(ttlPayloads, string(raw))
					return &http.Response{
						StatusCode: http.StatusOK,
						Body:       io.NopCloser(strings.NewReader(`{}`)),
						Header:     make(http.Header),
					}, nil
				}
				if strings.HasSuffix(req.URL.Path, "/builds") {
					raw, _ := io.ReadAll(req.Body)
					transitions = append(transitions, string(raw))
					if strings.Contains(string(raw), `"start"`) && strings.Contains(string(raw), "litellm_virtual_key") {
						startBody = string(raw)
					}
					return &http.Response{
						StatusCode: http.StatusCreated,
						Body:       io.NopCloser(strings.NewReader(`{"id":"build-1"}`)),
						Header:     make(http.Header),
					}, nil
				}
				return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
			}),
		}

		adapter := workspace.NewCoderAdapter("http://coder:7080", "coder-tok", "22222222-2222-4222-8222-222222222222", "", client)
		gwSpec := harness.LaunchEnvSpec{
			HarnessType:           "t3_code",
			CredentialMountPolicy: modelauth.PolicyGatewayVirtualKeyOnly,
			DirectLoginAllowed:    false,
			LockFile:              "/var/run/hymn/byos-oauth.lock",
			Env: map[string]string{
				"T3_ALLOW_DIRECT_LOGIN":     "false",
				"HYMN_CREDENTIAL_LOCK_FILE": "/var/run/hymn/byos-oauth.lock",
				"ANTHROPIC_BASE_URL":        "http://litellm:4000",
				"OPENAI_BASE_URL":           "http://litellm:4000",
				"HYMN_DEFAULT_MODEL":        "claude-sonnet-4",
			},
			SecretEnv: map[string]string{
				"LITELLM_VIRTUAL_KEY": "sk-virt-1",
				"ANTHROPIC_API_KEY":   "sk-virt-1",
				"OPENAI_API_KEY":      "sk-virt-1",
			},
		}
		inst, err := adapter.Provision(context.Background(), workspace.ProvisionRequest{
			WorkspaceID:        "11111111-1111-1111-1111-111111111111",
			Name:               "Task-12 Desk",
			RepoRemoteURL:      "https://github.com/acme/web",
			BranchName:         "feat/task-12",
			CPUMillicores:      2000,
			MemoryMB:           2048,
			IdleTimeoutMinutes: 30,
			HarnessSpec:        gwSpec,
		})
		if err != nil {
			t.Fatalf("Provision() error = %v", err)
		}
		if inst.ExternalWorkspaceID != "coder-ws-1" || inst.Status != "running" {
			t.Fatalf("unexpected instance: %+v", inst)
		}
		for _, wantParam := range []string{
			`"template_id":"22222222-2222-4222-8222-222222222222"`,
			`"name":"t3_allow_direct_login"`,
			`"name":"hymn_credential_lock_file"`,
			`"name":"anthropic_base_url"`,
			`"name":"openai_base_url"`,
			`"name":"hymn_default_model"`,
			`"name":"litellm_virtual_key"`,
			`"name":"anthropic_api_key"`,
			`"name":"openai_api_key"`,
		} {
			if !strings.Contains(provisionBody, wantParam) {
				t.Fatalf("Provision payload missing %s: %s", wantParam, provisionBody)
			}
		}

		if err := adapter.Sleep(context.Background(), inst.ExternalWorkspaceID); err != nil {
			t.Fatalf("Sleep() error = %v", err)
		}
		if _, err := adapter.Start(context.Background(), workspace.StartRequest{
			ExternalWorkspaceID: inst.ExternalWorkspaceID,
			CPUMillicores:       2000,
			MemoryMB:            2048,
			IdleTimeoutMinutes:  25,
			HarnessSpec:         gwSpec,
		}); err != nil {
			t.Fatalf("Start() error = %v", err)
		}
		if !strings.Contains(startBody, "litellm_virtual_key") || !strings.Contains(startBody, "t3_allow_direct_login") {
			t.Fatalf("Start payload missing refreshed harness env: %s", startBody)
		}

		if err := adapter.UpdateLimits(context.Background(), inst.ExternalWorkspaceID, workspace.LimitsUpdate{
			CPUMillicores:      4000,
			MemoryMB:           4096,
			IdleTimeoutMinutes: 15,
			Running:            true,
		}); err != nil {
			t.Fatalf("UpdateLimits() error = %v", err)
		}
		if len(ttlPayloads) < 2 || len(transitions) != 3 {
			t.Fatalf("expected TTL updates (%d) and 3 build transitions (%d)", len(ttlPayloads), len(transitions))
		}
		var parsedBuild map[string]any
		if err := json.Unmarshal([]byte(transitions[2]), &parsedBuild); err != nil || parsedBuild["transition"] != "start" {
			t.Fatalf("unexpected UpdateLimits build payload: %s", transitions[2])
		}

		// Redirect to cloud metadata fails closed.
		redirClient := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				hdr := make(http.Header)
				hdr.Set("Location", "http://169.254.169.254/latest/meta-data")
				return &http.Response{StatusCode: http.StatusFound, Body: io.NopCloser(strings.NewReader("")), Header: hdr, Request: req}, nil
			}),
		}
		redirAdapter := workspace.NewCoderAdapter("http://coder:7080", "coder-tok", "", "", redirClient)
		if err := redirAdapter.Sleep(context.Background(), "coder-ws-1"); !errors.Is(err, workspace.ErrWorkspaceBackendUnavailable) {
			t.Fatalf("redirect Sleep() err = %v, want ErrWorkspaceBackendUnavailable", err)
		}
	})

	t.Run("resolves template UUID by template name, caches it, clears cache on error, and rejects invalid IDs", func(t *testing.T) {
		t.Parallel()

		// Non-UUID configured template_id fails closed without making any HTTP request.
		badIDAdapter := workspace.NewCoderAdapter("http://coder:7080", "coder-tok", "hymn-my-desk", "", &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				t.Fatalf("unexpected HTTP call %s %s for invalid template UUID", req.Method, req.URL.String())
				return nil, nil
			}),
		})
		if _, err := badIDAdapter.Provision(context.Background(), workspace.ProvisionRequest{Name: "ws"}); !errors.Is(err, workspace.ErrWorkspaceBackendUnavailable) {
			t.Fatalf("Provision(non-UUID templateID) err = %v, want ErrWorkspaceBackendUnavailable", err)
		}

		// Lookup-based resolution fetches template UUID once, caches across successes, and invalidates after POST failure.
		var templateLookups int
		var provisionAttempt int
		firstUUID := "33333333-3333-4333-8333-333333333333"
		recreatedUUID := "44444444-4444-4444-8444-444444444444"
		lookupClient := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.Method == http.MethodGet && req.URL.Path == "/api/v2/organizations/default/templates/custom-desk" {
					templateLookups++
					id := firstUUID
					if templateLookups >= 2 {
						id = recreatedUUID
					}
					return &http.Response{
						StatusCode: http.StatusOK,
						Body:       io.NopCloser(strings.NewReader(`{"id":"` + id + `"}`)),
						Header:     make(http.Header),
					}, nil
				}
				if req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/workspaces") {
					provisionAttempt++
					raw, _ := io.ReadAll(req.Body)
					if provisionAttempt <= 2 {
						if !strings.Contains(string(raw), `"template_id":"`+firstUUID+`"`) {
							t.Fatalf("attempt %d missing expected UUID %s: %s", provisionAttempt, firstUUID, string(raw))
						}
						if provisionAttempt == 2 {
							return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(`template deleted`)), Header: make(http.Header)}, nil
						}
						return &http.Response{StatusCode: http.StatusCreated, Body: io.NopCloser(strings.NewReader(`{"id":"coder-ws-a"}`)), Header: make(http.Header)}, nil
					}
					if !strings.Contains(string(raw), `"template_id":"`+recreatedUUID+`"`) {
						t.Fatalf("attempt %d should re-resolve recreated UUID %s: %s", provisionAttempt, recreatedUUID, string(raw))
					}
					return &http.Response{StatusCode: http.StatusCreated, Body: io.NopCloser(strings.NewReader(`{"id":"coder-ws-b"}`)), Header: make(http.Header)}, nil
				}
				return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
			}),
		}

		lookupAdapter := workspace.NewCoderAdapter("http://coder:7080", "coder-tok", "", "custom-desk", lookupClient)
		req := workspace.ProvisionRequest{WorkspaceID: "ws-1", Name: "ws-1", BranchName: "feat/ws"}
		if _, err := lookupAdapter.Provision(context.Background(), req); err != nil {
			t.Fatalf("Provision(1) error = %v", err)
		}
		// Second attempt reuses cache (still 1 lookup), simulates 404 from stale template -> invalidates cache.
		if _, err := lookupAdapter.Provision(context.Background(), req); !errors.Is(err, workspace.ErrWorkspaceBackendUnavailable) {
			t.Fatalf("Provision(2 stale) err = %v, want ErrWorkspaceBackendUnavailable", err)
		}
		if templateLookups != 1 {
			t.Fatalf("templateLookups before cache invalidation = %d, want 1", templateLookups)
		}
		// Third attempt re-resolves recreated template UUID cleanly.
		if _, err := lookupAdapter.Provision(context.Background(), req); err != nil {
			t.Fatalf("Provision(3 recreated) error = %v", err)
		}
		if templateLookups != 2 {
			t.Fatalf("templateLookups after invalidation = %d, want 2", templateLookups)
		}

		// Invalid UUID returned by Coder template endpoint fails closed before workspace creation.
		badLookupAdapter := workspace.NewCoderAdapter("http://coder:7080", "coder-tok", "", "", &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.Method == http.MethodGet && strings.Contains(req.URL.Path, "/templates/") {
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"id":"not-a-uuid"}`)), Header: make(http.Header)}, nil
				}
				t.Fatalf("unexpected workspace creation when lookup returned invalid UUID")
				return nil, nil
			}),
		})
		if _, err := badLookupAdapter.Provision(context.Background(), req); !errors.Is(err, workspace.ErrWorkspaceBackendUnavailable) {
			t.Fatalf("Provision(invalid lookup UUID) err = %v, want ErrWorkspaceBackendUnavailable", err)
		}
	})
}

func TestSleepManagerLRUAndIdleSweep(t *testing.T) {
	t.Parallel()

	t.Run("LRU eviction frees memory before launching new workspace", func(t *testing.T) {
		t.Parallel()
		st := &fakeSleepStore{
			running: []workspace.RunningWorkspace{
				{ID: "ws-oldest", TeamID: "t1", ExternalWorkspaceID: "ext-1", MemoryMB: 2048},
				{ID: "ws-newer", TeamID: "t1", ExternalWorkspaceID: "ext-2", MemoryMB: 2048},
			},
		}
		ad := &fakeWorkspaceAdapter{}
		mgr := workspace.NewSleepManager(st, ad, 4096)

		slept, err := mgr.EnsureMemoryBudget(context.Background(), 2048, "")
		if err != nil {
			t.Fatalf("EnsureMemoryBudget() error = %v", err)
		}
		if len(slept) != 1 || slept[0].ID != "ws-oldest" || slept[0].TeamID != "t1" {
			t.Fatalf("slept = %+v, want ws-oldest", slept)
		}
	})

	t.Run("insufficient reclaimable memory does not sleep any workspace", func(t *testing.T) {
		t.Parallel()
		st := &fakeSleepStore{
			running: []workspace.RunningWorkspace{
				{ID: "ws-excl", TeamID: "t1", ExternalWorkspaceID: "ext-excl", MemoryMB: 3072},
				{ID: "ws-small", TeamID: "t2", ExternalWorkspaceID: "ext-small", MemoryMB: 512},
			},
		}
		ad := &fakeWorkspaceAdapter{}
		mgr := workspace.NewSleepManager(st, ad, 4096)

		if _, err := mgr.EnsureMemoryBudget(context.Background(), 2048, "ws-excl"); !errors.Is(err, workspace.ErrMemoryBudgetExceeded) {
			t.Fatalf("EnsureMemoryBudget() err = %v, want ErrMemoryBudgetExceeded", err)
		}
		if len(ad.sleptExternal) != 0 || len(st.slept) != 0 {
			t.Fatalf("expected 0 side-effect sleeps on budget error, got adapter=%v store=%v", ad.sleptExternal, st.slept)
		}
	})

	t.Run("requested memory exceeding host max fails with ErrMemoryBudgetExceeded", func(t *testing.T) {
		t.Parallel()
		st := &fakeSleepStore{}
		ad := &fakeWorkspaceAdapter{}
		mgr := workspace.NewSleepManager(st, ad, 4096)

		if _, err := mgr.EnsureMemoryBudget(context.Background(), 8192, ""); !errors.Is(err, workspace.ErrMemoryBudgetExceeded) {
			t.Fatalf("EnsureMemoryBudget(8192) err = %v, want ErrMemoryBudgetExceeded", err)
		}
	})

	t.Run("idle sweep sleeps remaining workspaces even if one fails", func(t *testing.T) {
		t.Parallel()
		st := &fakeSleepStore{
			idle: []workspace.RunningWorkspace{
				{ID: "ws-idle-fail", TeamID: "t1", ExternalWorkspaceID: "ext-fail", MemoryMB: 1024},
				{ID: "ws-idle-ok", TeamID: "t1", ExternalWorkspaceID: "ext-ok", MemoryMB: 1024},
			},
		}
		ad := &fakeWorkspaceAdapter{failOnExtID: "ext-fail"}
		mgr := workspace.NewSleepManager(st, ad, 4096)

		slept, err := mgr.SleepIdleWorkspaces(context.Background(), time.Now().UTC())
		if err == nil {
			t.Fatalf("expected joined error from failing idle workspace")
		}
		if !slices.Equal(slept, []string{"ws-idle-ok"}) {
			t.Fatalf("slept = %v, want [ws-idle-ok]", slept)
		}
	})
}

func TestCoderAdapterRichBlueprintAndSnapshotParams(t *testing.T) {
	t.Parallel()

	var createPayload map[string]any

	client := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch {
			case req.Method == http.MethodGet && req.URL.Path == "/api/v2/organizations/default/templates/hymn-my-desk":
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(`{"id":"11111111-1111-1111-1111-111111111111","name":"hymn-my-desk"}`)),
				}, nil
			case req.Method == http.MethodPost && req.URL.Path == "/api/v2/organizations/default/members/me/workspaces":
				_ = json.NewDecoder(req.Body).Decode(&createPayload)
				return &http.Response{
					StatusCode: http.StatusCreated,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(`{"id":"ext-ws-1"}`)),
				}, nil
			default:
				return &http.Response{
					StatusCode: http.StatusNotFound,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader("")),
				}, nil
			}
		}),
	}

	adapter := workspace.NewCoderAdapter("https://coder.hymn.test", "admin-tok", "", "hymn-my-desk", client)
	inst, err := adapter.Provision(context.Background(), workspace.ProvisionRequest{
		TeamID:                    "t1",
		MemberID:                  "m1",
		WorkspaceID:               "12345678-1111-2222-3333-444444444444",
		Name:                      "Backend Desk",
		RepoRemoteURL:             "https://github.com/acme/web",
		BranchName:                "feat/bp",
		BlueprintPreset:           "backend",
		BlueprintLanguageStacks:   []string{"go", "node22"},
		BlueprintExposedPorts:     []int32{8080, 3000},
		BlueprintAIToolsJSON:      `{"claudeCode":true}`,
		BlueprintSharedCachePaths: []string{"/cache/go"},
		ClonedFromSnapshotID:      "snap-1",
		SnapshotCommitSHA:         "deadbeef",
		SnapshotBundleB64:         "H4sIAAAAAAAA/w==",
		CPUMillicores:             4000,
		MemoryMB:                  4096,
		IdleTimeoutMinutes:        30,
		HarnessSpec: harness.LaunchEnvSpec{
			HarnessType: "t3_code",
			VolumeName:  "hymn-desk-1",
		},
	})
	if err != nil || inst.ExternalWorkspaceID != "ext-ws-1" {
		t.Fatalf("Provision() = %+v, err = %v", inst, err)
	}

	rawParams, _ := createPayload["rich_parameter_values"].([]any)
	paramMap := make(map[string]string, len(rawParams))
	for _, entry := range rawParams {
		if kv, ok := entry.(map[string]any); ok {
			k, _ := kv["name"].(string)
			v, _ := kv["value"].(string)
			paramMap[k] = v
		}
	}
	for k, wantSub := range map[string]string{
		"hymn_blueprint_preset":             "backend",
		"hymn_blueprint_language_stacks":    "go,node22",
		"hymn_blueprint_exposed_ports":      "8080,3000",
		"hymn_blueprint_ai_tools":           `{"claudeCode":true}`,
		"hymn_blueprint_shared_cache_paths": "/cache/go",
		"hymn_snapshot_commit_sha":          "deadbeef",
		"hymn_snapshot_bundle_b64":          "H4sIAAAAAAAA/w==",
	} {
		if paramMap[k] != wantSub {
			t.Fatalf("rich param %q = %q, want %q", k, paramMap[k], wantSub)
		}
	}
}
