package workspace_test

import (
	"context"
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
}

func (f *fakeWorkspaceAdapter) Provision(_ context.Context, _ workspace.ProvisionRequest) (workspace.InstanceStatus, error) {
	return workspace.InstanceStatus{ExternalWorkspaceID: "ext-new", Status: "running", HarnessURL: "http://coder/@me/ext-new/apps/t3-code"}, nil
}

func (f *fakeWorkspaceAdapter) Start(_ context.Context, extID string, _ harness.LaunchEnvSpec) (workspace.InstanceStatus, error) {
	return workspace.InstanceStatus{ExternalWorkspaceID: extID, Status: "running", HarnessURL: "http://coder/@me/" + extID + "/apps/t3-code"}, nil
}

func (f *fakeWorkspaceAdapter) Sleep(_ context.Context, extID string) error {
	if f.sleepErr != nil {
		return f.sleepErr
	}
	f.sleptExternal = append(f.sleptExternal, extID)
	return nil
}

func (f *fakeWorkspaceAdapter) Stop(ctx context.Context, extID string) error {
	return f.Sleep(ctx, extID)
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

	t.Run("provision start sleep stop via Coder v2 HTTP API", func(t *testing.T) {
		t.Parallel()
		var transitions []string
		client := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.Header.Get("Coder-Session-Token") != "coder-tok" {
					t.Fatalf("missing coder token header")
				}
				if strings.HasSuffix(req.URL.Path, "/workspaces") {
					return &http.Response{
						StatusCode: http.StatusCreated,
						Body:       io.NopCloser(strings.NewReader(`{"id":"coder-ws-1"}`)),
						Header:     make(http.Header),
					}, nil
				}
				if strings.HasSuffix(req.URL.Path, "/builds") {
					raw, _ := io.ReadAll(req.Body)
					transitions = append(transitions, string(raw))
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
		inst, err := adapter.Provision(context.Background(), workspace.ProvisionRequest{
			WorkspaceID:        "11111111-1111-1111-1111-111111111111",
			Name:               "Task-12 Desk",
			RepoRemoteURL:      "https://github.com/acme/web",
			BranchName:         "feat/task-12",
			CPUMillicores:      2000,
			MemoryMB:           2048,
			IdleTimeoutMinutes: 30,
			HarnessSpec: harness.LaunchEnvSpec{
				HarnessType:           "t3_code",
				CredentialMountPolicy: modelauth.PolicyPerMemberVolume,
				VolumeName:            "hymn_byos_member_m1",
			},
		})
		if err != nil {
			t.Fatalf("Provision() error = %v", err)
		}
		if inst.ExternalWorkspaceID != "coder-ws-1" || inst.Status != "running" {
			t.Fatalf("unexpected instance: %+v", inst)
		}
		if err := adapter.Sleep(context.Background(), inst.ExternalWorkspaceID); err != nil {
			t.Fatalf("Sleep() error = %v", err)
		}
		if _, err := adapter.Start(context.Background(), inst.ExternalWorkspaceID, harness.LaunchEnvSpec{}); err != nil {
			t.Fatalf("Start() error = %v", err)
		}
		if len(transitions) != 2 || !strings.Contains(transitions[0], `"stop"`) || !strings.Contains(transitions[1], `"start"`) {
			t.Fatalf("unexpected build transitions: %v", transitions)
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
		if !slices.Equal(slept, []string{"ws-oldest"}) {
			t.Fatalf("slept = %v, want [ws-oldest]", slept)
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

	t.Run("idle sweep sleeps expired running workspaces", func(t *testing.T) {
		t.Parallel()
		st := &fakeSleepStore{
			idle: []workspace.RunningWorkspace{
				{ID: "ws-idle-1", TeamID: "t1", ExternalWorkspaceID: "ext-idle-1", MemoryMB: 1024},
			},
		}
		ad := &fakeWorkspaceAdapter{}
		mgr := workspace.NewSleepManager(st, ad, 4096)

		slept, err := mgr.SleepIdleWorkspaces(context.Background(), time.Now().UTC())
		if err != nil {
			t.Fatalf("SleepIdleWorkspaces() error = %v", err)
		}
		if !slices.Equal(slept, []string{"ws-idle-1"}) {
			t.Fatalf("slept = %v, want [ws-idle-1]", slept)
		}
	})
}
