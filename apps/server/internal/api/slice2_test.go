package api_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/api"
	"github.com/hymn-dev/hymn/apps/server/internal/crypto"
	"github.com/hymn-dev/hymn/apps/server/internal/gitadapter"
	"github.com/hymn-dev/hymn/apps/server/internal/harness"
	"github.com/hymn-dev/hymn/apps/server/internal/modelauth"
	"github.com/hymn-dev/hymn/apps/server/internal/platform/config"
	"github.com/hymn-dev/hymn/apps/server/internal/workspace"
)

type fakeGitAdapter struct {
	changedFiles      []string
	receipt           gitadapter.PullRequestReceipt
	receiptErr        error
	syncResult        gitadapter.SyncResult
	syncErr           error
	createdBranch     []string
	createdBaseSHAs   []string
	branchErr         error
	headSHA           string
	headErr           error
	mergedBranches    []string
	mergedExpectedSHA []string
	mergeResult       gitadapter.MergeBranchResult
	mergeErr          error
	branchCommits     []gitadapter.CommitInfo
	branchCommitsErr  error
	listCommitsCalls  int
	listCommitRefs    []string
}

func (f *fakeGitAdapter) ListChangedFiles(_ context.Context, _ gitadapter.Repository, _, _, _ string) ([]string, error) {
	return f.changedFiles, nil
}

func (f *fakeGitAdapter) GetPullRequestReceipt(_ context.Context, _ gitadapter.Repository, _ string, _ int32) (gitadapter.PullRequestReceipt, error) {
	return f.receipt, f.receiptErr
}

func (f *fakeGitAdapter) SyncSince(_ context.Context, _ gitadapter.Repository, _ string, _ gitadapter.SyncBookmark) (gitadapter.SyncResult, error) {
	if f.syncErr != nil {
		return gitadapter.SyncResult{}, f.syncErr
	}
	return f.syncResult, nil
}

func (f *fakeGitAdapter) CreateBranch(_ context.Context, _ gitadapter.Repository, _, _, baseCommitSHA, branchName string) (gitadapter.BranchResult, error) {
	if f.branchErr != nil {
		return gitadapter.BranchResult{}, f.branchErr
	}
	f.createdBranch = append(f.createdBranch, branchName)
	f.createdBaseSHAs = append(f.createdBaseSHAs, baseCommitSHA)
	return gitadapter.BranchResult{BranchName: branchName, CommitSHA: "deadbeef"}, nil
}

func (f *fakeGitAdapter) GetHeadCommitSHA(_ context.Context, _ gitadapter.Repository, _, _ string) (string, error) {
	if f.headErr != nil {
		return "", f.headErr
	}
	if f.headSHA != "" {
		return f.headSHA, nil
	}
	return "basehead123", nil
}

func (f *fakeGitAdapter) MergeBranch(_ context.Context, _ gitadapter.Repository, _, _, headBranch, expectedHeadSHA, _ string) (gitadapter.MergeBranchResult, error) {
	if f.mergeErr != nil {
		return gitadapter.MergeBranchResult{}, f.mergeErr
	}
	f.mergedBranches = append(f.mergedBranches, headBranch)
	f.mergedExpectedSHA = append(f.mergedExpectedSHA, expectedHeadSHA)
	if f.mergeResult.MergeCommitSHA != "" || f.mergeResult.PRURL != "" {
		return f.mergeResult, nil
	}
	return gitadapter.MergeBranchResult{
		MergeCommitSHA: "mergedsha999",
		PRURL:          "https://github.com/acme/web/commit/mergedsha999",
	}, nil
}

func (f *fakeGitAdapter) ListBranchCommits(_ context.Context, _ gitadapter.Repository, _, _, headRef string) ([]gitadapter.CommitInfo, error) {
	f.listCommitsCalls++
	f.listCommitRefs = append(f.listCommitRefs, headRef)
	if f.branchCommitsErr != nil {
		return nil, f.branchCommitsErr
	}
	out := make([]gitadapter.CommitInfo, len(f.branchCommits))
	copy(out, f.branchCommits)
	return out, nil
}

type fakeWorkspaceAdapter struct {
	provisionErr     error
	startErr         error
	sleepErr         error
	stopErr          error
	updateLimitsErr  error
	sleptExternal    []string
	stoppedExternal  []string
	limitUpdates     []workspace.LimitsUpdate
	lastHarnessSpec  harness.LaunchEnvSpec
	lastProvisionReq workspace.ProvisionRequest
	counter          int
}

func (f *fakeWorkspaceAdapter) Provision(_ context.Context, req workspace.ProvisionRequest) (workspace.InstanceStatus, error) {
	f.lastHarnessSpec = req.HarnessSpec
	f.lastProvisionReq = req
	if f.provisionErr != nil {
		return workspace.InstanceStatus{}, f.provisionErr
	}
	f.counter++
	extID := fmt.Sprintf("coder-ws-%d", f.counter)
	return workspace.InstanceStatus{
		ExternalWorkspaceID: extID,
		HarnessURL:          "https://coder.hymn.test/@user/" + extID,
		Status:              "running",
	}, nil
}

func (f *fakeWorkspaceAdapter) Start(_ context.Context, req workspace.StartRequest) (workspace.InstanceStatus, error) {
	f.lastHarnessSpec = req.HarnessSpec
	if f.startErr != nil {
		return workspace.InstanceStatus{}, f.startErr
	}
	return workspace.InstanceStatus{
		ExternalWorkspaceID: req.ExternalWorkspaceID,
		HarnessURL:          "https://coder.hymn.test/@user/" + req.ExternalWorkspaceID,
		Status:              "running",
	}, nil
}

func (f *fakeWorkspaceAdapter) Sleep(_ context.Context, externalWorkspaceID string) error {
	if f.sleepErr != nil {
		return f.sleepErr
	}
	f.sleptExternal = append(f.sleptExternal, externalWorkspaceID)
	return nil
}

func (f *fakeWorkspaceAdapter) Stop(_ context.Context, externalWorkspaceID string) error {
	if f.stopErr != nil {
		return f.stopErr
	}
	f.stoppedExternal = append(f.stoppedExternal, externalWorkspaceID)
	return nil
}

func (f *fakeWorkspaceAdapter) UpdateLimits(_ context.Context, _ string, limits workspace.LimitsUpdate) error {
	if f.updateLimitsErr != nil {
		return f.updateLimitsErr
	}
	f.limitUpdates = append(f.limitUpdates, limits)
	return nil
}

func (f *fakeWorkspaceAdapter) CheckAvailable(_ context.Context) error {
	if f.startErr != nil {
		return f.startErr
	}
	return nil
}

func testSealer(t *testing.T) crypto.Sealer {
	t.Helper()
	key := base64.StdEncoding.EncodeToString([]byte("01234567890123456789012345678901"))
	sealer, err := crypto.NewAESGCMSealer(key)
	if err != nil {
		t.Fatalf("NewAESGCMSealer() error = %v", err)
	}
	return sealer
}

func newSlice2Server(
	t *testing.T,
	repo *fakeRepo,
	sealer crypto.Sealer,
	gitAd *fakeGitAdapter,
	wsAd *fakeWorkspaceAdapter,
	gwAd modelauth.GatewayAdapter,
	maxMemMB int32,
) (*api.Server, http.Handler) {
	t.Helper()
	if gwAd == nil {
		gwAd = &fakeGateway{}
	}
	srv := api.NewServer(api.ServerOptions{
		Version:                   "0.1.0-test",
		Repo:                      repo,
		ACLEngine:                 acl.NewEgalitarianEngine(repo),
		GatewayAdapter:            gwAd,
		Sealer:                    sealer,
		GitAdapter:                gitAd,
		HarnessAdapter:            harness.NewT3CodeAdapter(gwAd, "http://litellm:4000"),
		WorkspaceAdapter:          wsAd,
		RegistrationMode:          config.RegistrationOpen,
		LiteLLMBaseURL:            "http://litellm:4000",
		WorkspaceMaxTotalMemoryMB: maxMemMB,
	})
	return srv, api.NewHTTPHandler(srv)
}

func registerAndCreateTeam(t *testing.T, h http.Handler, email, name, teamName, authMode string) (*http.Cookie, api.Team) {
	t.Helper()
	regRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"email":       email,
		"displayName": name,
		"password":    "correct-horse-battery",
	})
	if regRes.Code != http.StatusCreated {
		t.Fatalf("register %s = %d: %s", email, regRes.Code, regRes.Body.String())
	}
	cookie := sessionCookieFromRec(t, regRes)

	teamRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams", map[string]any{
		"name":               teamName,
		"gitProvider":        "github",
		"modelAuthMode":      authMode,
		"byosAccountSharing": "strict_personal",
	}, cookie)
	if teamRes.Code != http.StatusCreated {
		t.Fatalf("create team %s = %d: %s", teamName, teamRes.Code, teamRes.Body.String())
	}
	var team api.Team
	if err := json.NewDecoder(teamRes.Body).Decode(&team); err != nil {
		t.Fatalf("decode team: %v", err)
	}
	return cookie, team
}

func TestSlice2ReposSyncTasksAndPartialPatch(t *testing.T) {
	repo := newFakeRepo()
	gitAd := &fakeGitAdapter{
		syncResult: gitadapter.SyncResult{
			NewBookmark: gitadapter.SyncBookmark{
				LastSyncedEventCursor: "2026-11-28T12:00:00Z",
				LastCommitSHA:         "sha9999",
			},
			Events: []gitadapter.SyncEvent{
				{
					ExternalEventID: "github:gh-7:2026-11-28T12:00:00Z",
					EventType:       "issue_sync",
					ExternalIssueID: "gh-7",
					Title:           "Sync issue #7",
					Description:     "From GitHub",
					Kind:            "bug",
					Status:          "todo",
					PRStatus:        "none",
					CursorValue:     "2026-11-28T12:00:00Z",
					CommitSHA:       "sha9999",
				},
			},
		},
	}
	wsAd := &fakeWorkspaceAdapter{}

	// Without Sealer, token-bearing connect fails closed with 503 SOURCE_UNAVAILABLE.
	_, noSealH := newSlice2Server(t, repo, nil, gitAd, wsAd, nil, 6144)
	ownerCookie, teamA := registerAndCreateTeam(t, noSealH, "alice@hymn.dev", "Alice", "Team A", "byos")
	_, teamB := registerAndCreateTeam(t, noSealH, "bob@hymn.dev", "Bob", "Team B", "byos")

	failSeal := doJSONRequest(t, noSealH, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/repos", map[string]any{
		"name":        "acme/web",
		"owner":       "acme",
		"repoName":    "web",
		"remoteUrl":   "https://github.com/acme/web",
		"accessToken": "ghp_secret123",
	}, ownerCookie)
	if failSeal.Code != http.StatusServiceUnavailable {
		t.Fatalf("connect repo without sealer = %d, want 503", failSeal.Code)
	}

	// With Sealer, SSRF blocked (400), valid connect succeeds (201) & never returns secret, duplicate returns 409.
	_, h := newSlice2Server(t, repo, testSealer(t), gitAd, wsAd, nil, 6144)
	ssrfRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/repos", map[string]any{
		"name":      "bad/meta",
		"owner":     "bad",
		"repoName":  "meta",
		"remoteUrl": "http://169.254.169.254/latest/meta-data",
	}, ownerCookie)
	if ssrfRes.Code != http.StatusBadRequest {
		t.Fatalf("connect SSRF url = %d, want 400", ssrfRes.Code)
	}

	connRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/repos", map[string]any{
		"name":        "acme/web",
		"owner":       "acme",
		"repoName":    "web",
		"remoteUrl":   "https://github.com/acme/web.git",
		"accessToken": "ghp_secret123",
	}, ownerCookie)
	if connRes.Code != http.StatusCreated {
		t.Fatalf("connect repo = %d: %s", connRes.Code, connRes.Body.String())
	}
	if strings.Contains(connRes.Body.String(), "ghp_secret123") {
		t.Fatalf("plaintext access token leaked in response body: %s", connRes.Body.String())
	}
	var connected api.GitRepository
	if err := json.NewDecoder(connRes.Body).Decode(&connected); err != nil {
		t.Fatalf("decode repo: %v", err)
	}
	if !connected.HasAccessToken {
		t.Fatalf("expected HasAccessToken = true")
	}

	dupRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/repos", map[string]any{
		"name":      "acme/web",
		"owner":     "acme",
		"repoName":  "web",
		"remoteUrl": "https://github.com/acme/web",
	}, ownerCookie)
	if dupRes.Code != http.StatusConflict {
		t.Fatalf("duplicate connect = %d, want 409", dupRes.Code)
	}

	// Sync once -> bookmark advances, 1 event processed, 1 task upserted.
	sync1 := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/repos/"+connected.Id.String()+"/sync", nil, ownerCookie)
	if sync1.Code != http.StatusOK {
		t.Fatalf("sync1 = %d: %s", sync1.Code, sync1.Body.String())
	}
	var syncResp1 api.SyncGitRepoResponse
	if err := json.NewDecoder(sync1.Body).Decode(&syncResp1); err != nil {
		t.Fatalf("decode sync1: %v", err)
	}
	if syncResp1.EventsProcessed != 1 || syncResp1.TasksUpserted != 1 || syncResp1.Repo.LastCommitSha != "sha9999" {
		t.Fatalf("unexpected sync1 = %+v", syncResp1)
	}

	// Second idempotent sync skips duplicate.
	sync2 := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/repos/"+connected.Id.String()+"/sync", nil, ownerCookie)
	var syncResp2 api.SyncGitRepoResponse
	_ = json.NewDecoder(sync2.Body).Decode(&syncResp2)
	if syncResp2.DuplicatesSkipped != 1 || syncResp2.TasksUpserted != 0 {
		t.Fatalf("unexpected idempotent sync2 = %+v", syncResp2)
	}

	// Upstream failure fails closed with 503 SOURCE_UNAVAILABLE.
	gitAd.syncErr = gitadapter.ErrSourceUnavailable
	syncFail := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/repos/"+connected.Id.String()+"/sync", nil, ownerCookie)
	if syncFail.Code != http.StatusServiceUnavailable {
		t.Fatalf("failed upstream sync = %d, want 503", syncFail.Code)
	}
	gitAd.syncErr = nil

	// Create manual task (#2), partial PATCH preserves fields, validates prUrl, cross-team returns 403 ACL_DENIED.
	createTask := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/tasks", map[string]any{
		"repoId":           connected.Id,
		"title":            "Implement dark header",
		"description":      "Original details",
		"kind":             "task",
		"priority":         "high",
		"assigneeMemberId": teamA.CurrentMemberId,
	}, ownerCookie)
	if createTask.Code != http.StatusCreated {
		t.Fatalf("create task = %d: %s", createTask.Code, createTask.Body.String())
	}
	var task2 api.TaskCard
	_ = json.NewDecoder(createTask.Body).Decode(&task2)
	if task2.SeqNumber != 2 || task2.AssigneeDisplayName != "Alice" {
		t.Fatalf("unexpected task2 = %+v", task2)
	}

	badPR := doJSONRequest(t, h, http.MethodPatch, "/api/v1/teams/"+teamA.Id.String()+"/tasks/"+task2.Id.String(), map[string]any{
		"prUrl": "javascript:alert(1)",
	}, ownerCookie)
	if badPR.Code != http.StatusBadRequest {
		t.Fatalf("invalid prUrl = %d, want 400", badPR.Code)
	}

	patchTask := doJSONRequest(t, h, http.MethodPatch, "/api/v1/teams/"+teamA.Id.String()+"/tasks/"+task2.Id.String(), map[string]any{
		"status":        "in_review",
		"clearAssignee": true,
		"prUrl":         "https://github.com/acme/web/pull/88",
		"prStatus":      "pr_open",
	}, ownerCookie)
	if patchTask.Code != http.StatusOK {
		t.Fatalf("patch task = %d: %s", patchTask.Code, patchTask.Body.String())
	}
	var patched api.TaskCard
	_ = json.NewDecoder(patchTask.Body).Decode(&patched)
	if patched.Title != "Implement dark header" || patched.Description != "Original details" || patched.Priority != api.TaskPriorityHigh || patched.Status != api.InReview || patched.AssigneeMemberId != nil || patched.PrStatus != api.TaskPrStatusPrOpen {
		t.Fatalf("partial patch corrupted fields: %+v", patched)
	}

	// Cross-team task read must fail with 403 ACL_DENIED.
	crossRes := doJSONRequest(t, h, http.MethodGet, "/api/v1/teams/"+teamB.Id.String()+"/tasks", nil, ownerCookie)
	if crossRes.Code != http.StatusForbidden {
		t.Fatalf("cross-team tasks read = %d, want 403", crossRes.Code)
	}

	// Capability gate: disabling simple_task_board blocks /tasks with 403 CAPABILITY_DISABLED.
	disableCap := doJSONRequest(t, h, http.MethodPatch, "/api/v1/teams/"+teamA.Id.String()+"/capabilities/simple_task_board", map[string]any{"enabled": false}, ownerCookie)
	if disableCap.Code != http.StatusOK {
		t.Fatalf("disable simple_task_board = %d", disableCap.Code)
	}
	blockedTasks := doJSONRequest(t, h, http.MethodGet, "/api/v1/teams/"+teamA.Id.String()+"/tasks", nil, ownerCookie)
	if blockedTasks.Code != http.StatusForbidden || !strings.Contains(blockedTasks.Body.String(), "CAPABILITY_DISABLED") {
		t.Fatalf("disabled simple_task_board = %d: %s", blockedTasks.Code, blockedTasks.Body.String())
	}
}

func TestSlice2LaunchTaskDeskWorkspacesLRUAndCapabilities(t *testing.T) {
	repo := newFakeRepo()
	gitAd := &fakeGitAdapter{}
	wsAd := &fakeWorkspaceAdapter{}
	gwAd := &fakeGateway{}
	_, h := newSlice2Server(t, repo, testSealer(t), gitAd, wsAd, gwAd, 4096)

	ownerCookie, byosTeam := registerAndCreateTeam(t, h, "owner@hymn.dev", "Owner", "BYOS Team", "byos")
	_, gwTeam := registerAndCreateTeam(t, h, "gwowner@hymn.dev", "GW Owner", "Gateway Team", "litellm_gateway")

	// Invite a regular member into BYOS Team to test ownership ACL on workspaces.
	invRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+byosTeam.Id.String()+"/invites", map[string]any{"maxUses": 3}, ownerCookie)
	var inv api.TeamInvite
	_ = json.NewDecoder(invRes.Body).Decode(&inv)

	memberReg := doJSONRequest(t, h, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"email":       "dev@hymn.dev",
		"displayName": "Dev",
		"password":    "correct-horse-battery",
	})
	memberCookie := sessionCookieFromRec(t, memberReg)
	joinRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/join", map[string]any{"code": inv.Code}, memberCookie)
	if joinRes.Code != http.StatusOK {
		t.Fatalf("member join = %d: %s", joinRes.Code, joinRes.Body.String())
	}

	// Connect repo & create task, then LaunchTaskDesk -> creates branch + T3 Code BYOS workspace + moves todo->in_progress.
	connRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+byosTeam.Id.String()+"/repos", map[string]any{
		"name":      "acme/api",
		"owner":     "acme",
		"repoName":  "api",
		"remoteUrl": "https://github.com/acme/api",
	}, ownerCookie)
	var repoRec api.GitRepository
	_ = json.NewDecoder(connRes.Body).Decode(&repoRec)

	taskRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+byosTeam.Id.String()+"/tasks", map[string]any{
		"repoId": repoRec.Id,
		"title":  "Add workspace LRU",
		"kind":   "task",
	}, ownerCookie)
	var createdTask api.TaskCard
	_ = json.NewDecoder(taskRes.Body).Decode(&createdTask)

	launchRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+byosTeam.Id.String()+"/tasks/"+createdTask.Id.String()+"/launch", map[string]any{
		"memoryMb": 2048,
	}, ownerCookie)
	if launchRes.Code != http.StatusOK {
		t.Fatalf("launch task desk = %d: %s", launchRes.Code, launchRes.Body.String())
	}
	var launch1 api.LaunchTaskDeskResponse
	_ = json.NewDecoder(launchRes.Body).Decode(&launch1)
	if launch1.Task.Status != api.InProgress || launch1.Task.WorkspaceId == nil || launch1.Workspace.Status != api.WorkspaceStatusRunning {
		t.Fatalf("unexpected launch1 = %+v", launch1)
	}
	if launch1.Workspace.CredentialMountPolicy != api.PerMemberVolume || !launch1.Workspace.DirectLoginAllowed || launch1.Workspace.UpstreamSecretsInWorkspace {
		t.Fatalf("unexpected BYOS workspace policy: %+v", launch1.Workspace)
	}
	if len(gitAd.createdBranch) != 1 || gitAd.createdBranch[0] != launch1.Task.BranchName {
		t.Fatalf("expected branch %s created on remote git, got %v", launch1.Task.BranchName, gitAd.createdBranch)
	}

	// Second launch reuses the same running workspace ID.
	launchAgain := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+byosTeam.Id.String()+"/tasks/"+createdTask.Id.String()+"/launch", nil, ownerCookie)
	var launch2 api.LaunchTaskDeskResponse
	_ = json.NewDecoder(launchAgain.Body).Decode(&launch2)
	if launch2.Workspace.Id != launch1.Workspace.Id {
		t.Fatalf("second launch created new workspace %s, want reuse of %s", launch2.Workspace.Id, launch1.Workspace.Id)
	}

	// Non-owner member cannot sleep/stop owner's workspace (403 ACL_DENIED).
	memberSleep := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+byosTeam.Id.String()+"/workspaces/"+launch1.Workspace.Id.String()+"/sleep", nil, memberCookie)
	if memberSleep.Code != http.StatusForbidden {
		t.Fatalf("member sleep owner's workspace = %d, want 403", memberSleep.Code)
	}

	// Member launches two more 2048 MB workspaces: total limit 4096 MB forces LRU eviction of owner's workspace.
	wsMember1 := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+byosTeam.Id.String()+"/workspaces", map[string]any{
		"name":       "dev-ws-1",
		"branchName": "feat/member-one",
		"memoryMb":   2048,
	}, memberCookie)
	if wsMember1.Code != http.StatusCreated {
		t.Fatalf("create wsMember1 = %d: %s", wsMember1.Code, wsMember1.Body.String())
	}
	time.Sleep(5 * time.Millisecond)

	wsMember2 := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+byosTeam.Id.String()+"/workspaces", map[string]any{
		"name":       "dev-ws-2",
		"branchName": "feat/member-two",
		"memoryMb":   2048,
	}, memberCookie)
	if wsMember2.Code != http.StatusCreated {
		t.Fatalf("create wsMember2 = %d: %s", wsMember2.Code, wsMember2.Body.String())
	}
	var action2 api.WorkspaceActionResponse
	_ = json.NewDecoder(wsMember2.Body).Decode(&action2)
	if len(action2.SleptWorkspaceIds) != 1 || action2.SleptWorkspaceIds[0] != launch1.Workspace.Id {
		t.Fatalf("expected LRU eviction of %s, got %+v", launch1.Workspace.Id, action2.SleptWorkspaceIds)
	}

	// Exceeding host budget directly returns 409 CONFLICT.
	tooBig := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+byosTeam.Id.String()+"/workspaces", map[string]any{
		"name":       "huge-ws",
		"branchName": "feat/too-big",
		"memoryMb":   8192,
	}, memberCookie)
	if tooBig.Code != http.StatusConflict {
		t.Fatalf("oversized workspace = %d, want 409 CONFLICT", tooBig.Code)
	}

	// Owner can update limits on member's workspace and heartbeat it; capability gate disables limits/sleep.
	limitsRes := doJSONRequest(t, h, http.MethodPatch, "/api/v1/teams/"+byosTeam.Id.String()+"/workspaces/"+action2.Workspace.Id.String()+"/limits", map[string]any{
		"cpuMillicores":      4000,
		"memoryMb":           1024,
		"idleTimeoutMinutes": 15,
	}, ownerCookie)
	if limitsRes.Code != http.StatusOK {
		t.Fatalf("update limits = %d: %s", limitsRes.Code, limitsRes.Body.String())
	}
	hbRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+byosTeam.Id.String()+"/workspaces/"+action2.Workspace.Id.String()+"/heartbeat", nil, memberCookie)
	if hbRes.Code != http.StatusOK {
		t.Fatalf("heartbeat = %d", hbRes.Code)
	}

	// Disable workspace_sleep_limit -> 403 CAPABILITY_DISABLED on /limits & /sleep.
	_ = doJSONRequest(t, h, http.MethodPatch, "/api/v1/teams/"+byosTeam.Id.String()+"/capabilities/workspace_sleep_limit", map[string]any{"enabled": false}, ownerCookie)
	blockedLimits := doJSONRequest(t, h, http.MethodPatch, "/api/v1/teams/"+byosTeam.Id.String()+"/workspaces/"+action2.Workspace.Id.String()+"/limits", map[string]any{"memoryMb": 1024}, ownerCookie)
	if blockedLimits.Code != http.StatusForbidden || !strings.Contains(blockedLimits.Body.String(), "CAPABILITY_DISABLED") {
		t.Fatalf("disabled workspace_sleep_limit = %d: %s", blockedLimits.Code, blockedLimits.Body.String())
	}

	// Gateway Team uses gateway_virtual_key_only & directLoginAllowed=false & upstreamSecretsInWorkspace=false.
	gwOwnerCookie := extractCookieFromTeamSwitch(t, h, "gwowner@hymn.dev", "correct-horse-battery")
	gwCreate := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+gwTeam.Id.String()+"/workspaces", map[string]any{
		"name":       "gw-desk",
		"branchName": "feat/gateway-desk",
		"memoryMb":   1024,
	}, gwOwnerCookie)
	if gwCreate.Code != http.StatusCreated {
		t.Fatalf("create gateway workspace = %d: %s", gwCreate.Code, gwCreate.Body.String())
	}
	var gwAction api.WorkspaceActionResponse
	_ = json.NewDecoder(gwCreate.Body).Decode(&gwAction)
	if gwAction.Workspace.CredentialMountPolicy != api.GatewayVirtualKeyOnly || gwAction.Workspace.DirectLoginAllowed || gwAction.Workspace.UpstreamSecretsInWorkspace {
		t.Fatalf("unexpected gateway workspace policy: %+v", gwAction.Workspace)
	}

	// Coder backend failure fails closed with 503 SOURCE_UNAVAILABLE.
	wsAd.provisionErr = errors.New("coder down")
	coderFail := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+gwTeam.Id.String()+"/workspaces", map[string]any{
		"name":       "fail-desk",
		"branchName": "feat/fail-desk",
		"memoryMb":   1024,
	}, gwOwnerCookie)
	if coderFail.Code != http.StatusServiceUnavailable {
		t.Fatalf("coder failure = %d, want 503", coderFail.Code)
	}
	wsAd.provisionErr = nil

	// Stop & Wake gateway workspace works cleanly.
	stopRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+gwTeam.Id.String()+"/workspaces/"+gwAction.Workspace.Id.String()+"/stop", nil, gwOwnerCookie)
	if stopRes.Code != http.StatusOK {
		t.Fatalf("stop workspace = %d: %s", stopRes.Code, stopRes.Body.String())
	}
	startRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+gwTeam.Id.String()+"/workspaces/"+gwAction.Workspace.Id.String()+"/start", nil, gwOwnerCookie)
	if startRes.Code != http.StatusOK {
		t.Fatalf("start workspace = %d: %s", startRes.Code, startRes.Body.String())
	}
}

func TestSlice2HardeningIsolationLimitsAndSync(t *testing.T) {
	repo := newFakeRepo()
	gitAd := &fakeGitAdapter{
		syncResult: gitadapter.SyncResult{
			NewBookmark: gitadapter.SyncBookmark{
				LastSyncedEventCursor: "2026-11-28T12:00:00Z",
				LastCommitSHA:         "sha-init",
			},
			Events: []gitadapter.SyncEvent{
				{
					ExternalEventID: "gh:10:open1",
					EventType:       "issue_sync",
					ExternalIssueID: "gh-10",
					Title:           "Original Issue",
					Kind:            "task",
					Status:          "todo",
					PRStatus:        "none",
					CursorValue:     "2026-11-28T12:00:00Z",
					CommitSHA:       "sha-init",
				},
			},
		},
	}
	wsAd := &fakeWorkspaceAdapter{}
	gwAd := &fakeGateway{}
	srv := api.NewServer(api.ServerOptions{
		Version:                   "0.1.0-test",
		Repo:                      repo,
		ACLEngine:                 acl.NewEgalitarianEngine(repo),
		GatewayAdapter:            gwAd,
		Sealer:                    testSealer(t),
		GitAdapter:                gitAd,
		HarnessAdapter:            harness.NewT3CodeAdapter(gwAd, "http://litellm:4000"),
		WorkspaceAdapter:          wsAd,
		RegistrationMode:          config.RegistrationOpen,
		LiteLLMBaseURL:            "http://litellm:4000",
		ForgejoBaseURL:            "http://forgejo:3000",
		WorkspaceMaxTotalMemoryMB: 4096,
	})
	h := api.NewHTTPHandler(srv)

	cookieA, teamA := registerAndCreateTeam(t, h, "teama@hymn.dev", "User A", "Alpha", "byos")
	cookieB, teamB := registerAndCreateTeam(t, h, "teamb@hymn.dev", "User B", "Beta", "litellm_gateway")

	// Team A creates a 3072 MB running workspace.
	wsARes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/workspaces", map[string]any{
		"name":       "alpha-desk",
		"branchName": "feat/alpha",
		"memoryMb":   3072,
	}, cookieA)
	if wsARes.Code != http.StatusCreated {
		t.Fatalf("create alpha-desk = %d: %s", wsARes.Code, wsARes.Body.String())
	}
	var wsA api.WorkspaceActionResponse
	_ = json.NewDecoder(wsARes.Body).Decode(&wsA)

	// Calling StartWorkspace on already-running workspace short-circuits and never double-counts RAM.
	reStart := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/workspaces/"+wsA.Workspace.Id.String()+"/start", nil, cookieA)
	if reStart.Code != http.StatusOK {
		t.Fatalf("restart running = %d: %s", reStart.Code, reStart.Body.String())
	}
	var reStartBody api.WorkspaceActionResponse
	_ = json.NewDecoder(reStart.Body).Decode(&reStartBody)
	if len(reStartBody.SleptWorkspaceIds) != 0 || len(wsAd.sleptExternal) != 0 {
		t.Fatalf("starting running workspace should not evict anything: %+v", reStartBody.SleptWorkspaceIds)
	}

	// LiteLLM failure during Team B create fails closed 503 WITHOUT sleeping Team A's workspace.
	_, srvNoGW := newSlice2Server(t, repo, testSealer(t), gitAd, wsAd, &failingKeyGateway{}, 4096)
	failBRes := doJSONRequest(t, srvNoGW, http.MethodPost, "/api/v1/teams/"+teamB.Id.String()+"/workspaces", map[string]any{
		"name":       "beta-fail",
		"branchName": "feat/beta-fail",
		"memoryMb":   2048,
	}, cookieB)
	if failBRes.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when gateway key fails, got %d", failBRes.Code)
	}
	if len(wsAd.sleptExternal) != 0 {
		t.Fatalf("Team A workspace was prematurely slept before harness spec check: %v", wsAd.sleptExternal)
	}

	// Find that failed error workspace and confirm StopWorkspace succeeds cleanly with empty external ID.
	wsListB := doJSONRequest(t, h, http.MethodGet, "/api/v1/teams/"+teamB.Id.String()+"/workspaces", nil, cookieB)
	var listB api.PersonalWorkspaceListResponse
	_ = json.NewDecoder(wsListB.Body).Decode(&listB)
	var errWsID string
	for _, w := range listB.Items {
		if w.Status == api.WorkspaceStatusError {
			errWsID = w.Id.String()
		}
	}
	if errWsID == "" {
		t.Fatalf("expected error workspace persisted in Team B")
	}
	stopErrWs := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamB.Id.String()+"/workspaces/"+errWsID+"/stop", nil, cookieB)
	if stopErrWs.Code != http.StatusOK {
		t.Fatalf("stop error workspace = %d: %s", stopErrWs.Code, stopErrWs.Body.String())
	}

	// Team B launches valid 2048 MB workspace: sleeps Team A's 3072 MB workspace globally,
	// but Team B's response SleptWorkspaceIds must NOT leak Team A's workspace UUID.
	wsBRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamB.Id.String()+"/workspaces", map[string]any{
		"name":       "beta-desk",
		"branchName": "feat/beta",
		"memoryMb":   2048,
	}, cookieB)
	if wsBRes.Code != http.StatusCreated {
		t.Fatalf("create beta-desk = %d: %s", wsBRes.Code, wsBRes.Body.String())
	}
	var wsB api.WorkspaceActionResponse
	_ = json.NewDecoder(wsBRes.Body).Decode(&wsB)
	if len(wsAd.sleptExternal) != 1 {
		t.Fatalf("expected Team A external workspace slept, got %v", wsAd.sleptExternal)
	}
	if len(wsB.SleptWorkspaceIds) != 0 {
		t.Fatalf("cross-team workspace UUID leaked in SleptWorkspaceIds: %+v", wsB.SleptWorkspaceIds)
	}

	// Increasing running Team B workspace memory to 8192 MB (>4096 MB host budget) returns 409 CONFLICT.
	overBudget := doJSONRequest(t, h, http.MethodPatch, "/api/v1/teams/"+teamB.Id.String()+"/workspaces/"+wsB.Workspace.Id.String()+"/limits", map[string]any{
		"memoryMb": 8192,
	}, cookieB)
	if overBudget.Code != http.StatusConflict {
		t.Fatalf("running workspace UpdateLimits > host budget = %d, want 409", overBudget.Code)
	}

	// Valid running UpdateLimits syncs to CoderAdapter, and Coder failure fails closed with 503.
	okLimits := doJSONRequest(t, h, http.MethodPatch, "/api/v1/teams/"+teamB.Id.String()+"/workspaces/"+wsB.Workspace.Id.String()+"/limits", map[string]any{
		"cpuMillicores":      3000,
		"memoryMb":           3072,
		"idleTimeoutMinutes": 20,
	}, cookieB)
	if okLimits.Code != http.StatusOK || len(wsAd.limitUpdates) != 1 || !wsAd.limitUpdates[0].Running {
		t.Fatalf("UpdateLimits = %d, coder updates = %+v", okLimits.Code, wsAd.limitUpdates)
	}
	wsAd.updateLimitsErr = errors.New("coder busy")
	failLimits := doJSONRequest(t, h, http.MethodPatch, "/api/v1/teams/"+teamB.Id.String()+"/workspaces/"+wsB.Workspace.Id.String()+"/limits", map[string]any{
		"memoryMb": 1024,
	}, cookieB)
	if failLimits.Code != http.StatusServiceUnavailable {
		t.Fatalf("Coder UpdateLimits error = %d, want 503", failLimits.Code)
	}
	wsAd.updateLimitsErr = nil

	// Forgejo remoteUrl derivation & field length validation.
	fjTeamRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams", map[string]any{
		"name":               "Forgejo Team",
		"gitProvider":        "forgejo",
		"modelAuthMode":      "byos",
		"byosAccountSharing": "strict_personal",
	}, cookieA)
	var fjTeam api.Team
	_ = json.NewDecoder(fjTeamRes.Body).Decode(&fjTeam)
	fjConnect := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+fjTeam.Id.String()+"/repos", map[string]any{
		"name":      "org/app",
		"owner":     "org",
		"repoName":  "app",
		"remoteUrl": "",
	}, cookieA)
	if fjConnect.Code != http.StatusCreated {
		t.Fatalf("forgejo derived remoteUrl = %d: %s", fjConnect.Code, fjConnect.Body.String())
	}
	var fjRepo api.GitRepository
	_ = json.NewDecoder(fjConnect.Body).Decode(&fjRepo)
	if fjRepo.RemoteUrl != "http://forgejo:3000/org/app" {
		t.Fatalf("derived remoteUrl = %q, want http://forgejo:3000/org/app", fjRepo.RemoteUrl)
	}

	tooLongTask := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/tasks", map[string]any{
		"title": strings.Repeat("x", 201),
	}, cookieA)
	if tooLongTask.Code != http.StatusBadRequest {
		t.Fatalf("oversized task title = %d, want 400", tooLongTask.Code)
	}

	// Repo sync preserves local in_progress on open updates and honors done on closed upstream events.
	repoRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/repos", map[string]any{
		"name":      "acme/sync",
		"owner":     "acme",
		"repoName":  "sync",
		"remoteUrl": "https://github.com/acme/sync",
	}, cookieA)
	var syncRepo api.GitRepository
	_ = json.NewDecoder(repoRes.Body).Decode(&syncRepo)

	_ = doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/repos/"+syncRepo.Id.String()+"/sync", nil, cookieA)
	tasksRes := doJSONRequest(t, h, http.MethodGet, "/api/v1/teams/"+teamA.Id.String()+"/tasks", nil, cookieA)
	var tasksList api.TaskCardListResponse
	_ = json.NewDecoder(tasksRes.Body).Decode(&tasksList)
	taskID := tasksList.Items[0].Id.String()

	_ = doJSONRequest(t, h, http.MethodPatch, "/api/v1/teams/"+teamA.Id.String()+"/tasks/"+taskID, map[string]any{"status": "in_progress"}, cookieA)
	gitAd.syncResult.Events[0].ExternalEventID = "gh:10:open2"
	gitAd.syncResult.Events[0].Title = "Updated title"
	_ = doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/repos/"+syncRepo.Id.String()+"/sync", nil, cookieA)

	afterOpen := doJSONRequest(t, h, http.MethodGet, "/api/v1/teams/"+teamA.Id.String()+"/tasks", nil, cookieA)
	var listAfterOpen api.TaskCardListResponse
	_ = json.NewDecoder(afterOpen.Body).Decode(&listAfterOpen)
	if listAfterOpen.Items[0].Status != api.InProgress || listAfterOpen.Items[0].Title != "Updated title" {
		t.Fatalf("expected in_progress preserved after open edit, got %+v", listAfterOpen.Items[0])
	}

	gitAd.syncResult.Events[0].ExternalEventID = "gh:10:closed"
	gitAd.syncResult.Events[0].Status = "done"
	_ = doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/repos/"+syncRepo.Id.String()+"/sync", nil, cookieA)
	afterClose := doJSONRequest(t, h, http.MethodGet, "/api/v1/teams/"+teamA.Id.String()+"/tasks", nil, cookieA)
	var listAfterClose api.TaskCardListResponse
	_ = json.NewDecoder(afterClose.Body).Decode(&listAfterClose)
	if listAfterClose.Items[0].Status != api.Done {
		t.Fatalf("expected done after upstream close, got %+v", listAfterClose.Items[0])
	}
}

type failingKeyGateway struct{}

func (f *failingKeyGateway) CheckHealth(_ context.Context, _ string) error {
	return errors.New("down")
}

func (f *failingKeyGateway) IssueVirtualKey(_ context.Context, _ string, _ modelauth.VirtualKeyRequest) (modelauth.VirtualKeyGrant, error) {
	return modelauth.VirtualKeyGrant{}, errors.New("litellm key error")
}

func extractCookieFromTeamSwitch(t *testing.T, h http.Handler, email, password string) *http.Cookie {
	t.Helper()
	res := doJSONRequest(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"email":    email,
		"password": password,
	})
	if res.Code != http.StatusOK {
		t.Fatalf("login %s = %d", email, res.Code)
	}
	return sessionCookieFromRec(t, res)
}
