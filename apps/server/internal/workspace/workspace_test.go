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
		adapter := workspace.NewCoderAdapter("", "", nil)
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

		adapter := workspace.NewCoderAdapter("http://coder:7080", "coder-tok", client)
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
		redirAdapter := workspace.NewCoderAdapter("http://coder:7080", "coder-tok", redirClient)
		if err := redirAdapter.Sleep(context.Background(), "coder-ws-1"); !errors.Is(err, workspace.ErrWorkspaceBackendUnavailable) {
			t.Fatalf("redirect Sleep() err = %v, want ErrWorkspaceBackendUnavailable", err)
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
