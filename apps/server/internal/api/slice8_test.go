package api_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/api"
	"github.com/hymn-dev/hymn/apps/server/internal/crypto"
	"github.com/hymn-dev/hymn/apps/server/internal/gitadapter"
	"github.com/hymn-dev/hymn/apps/server/internal/platform/config"
	"github.com/hymn-dev/hymn/apps/server/internal/workspace"
)

func TestSlice8PipelinesAndDCOGate(t *testing.T) {
	t.Parallel()

	sealer, err := crypto.NewAESGCMSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	if err != nil {
		t.Fatalf("NewAESGCMSealer err = %v", err)
	}
	repo := newFakeRepo()
	gitAd := &fakeGitAdapter{headSHA: "base1234"}
	wsAd := &fakeWorkspaceAdapter{}

	srv := api.NewServer(api.ServerOptions{
		Domain:           "hymn.test",
		Version:          "0.2.0-test",
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		Sealer:           sealer,
		GitAdapter:       gitAd,
		WorkspaceAdapter: wsAd,
		RegistrationMode: config.RegistrationOpen,
		TrustedOrigins:   []string{"http://localhost:5173"},
	})
	handler := api.NewHTTPHandler(srv)

	// 1. Capabilities catalog reports 23 shipped capabilities (10 v0.1 + 13 v0.2) with pipeline_track & dco_gate default off.
	capRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/capabilities", nil)
	if capRec.Code != http.StatusOK {
		t.Fatalf("GET /capabilities = %d", capRec.Code)
	}
	var capResp api.CapabilityListResponse
	_ = json.NewDecoder(capRec.Body).Decode(&capResp)
	var shippedKeys []string
	var defaultCount int
	for _, item := range capResp.Items {
		if item.DefaultEnabled {
			defaultCount++
		}
		if item.Shipped {
			shippedKeys = append(shippedKeys, string(item.Key))
		}
	}
	if defaultCount != 10 {
		t.Fatalf("defaultCount = %d, want 10", defaultCount)
	}
	if len(shippedKeys) < 23 || !slices.Contains(shippedKeys, "pipeline_track") || !slices.Contains(shippedKeys, "dco_gate") {
		t.Fatalf("shippedKeys = %v (len=%d), want >= 23 including pipeline_track and dco_gate", shippedKeys, len(shippedKeys))
	}

	// Register Alice (owner), Bob (team member), and Carol (outsider team).
	aliceReg := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "alice-s8@hymn.dev", "displayName": "Alice", "password": "Password123!",
	})
	aliceCookie := sessionCookieFromRec(t, aliceReg)
	teamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "Delivery Team", "gitProvider": "github", "modelAuthMode": "byos",
	}, aliceCookie)
	var team api.Team
	_ = json.NewDecoder(teamRec.Body).Decode(&team)
	teamID := team.Id.String()

	invRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/invites", map[string]int{"maxUses": 3, "expiresInHours": 24}, aliceCookie)
	var inv api.TeamInvite
	_ = json.NewDecoder(invRec.Body).Decode(&inv)

	bobReg := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "bob-s8@hymn.dev", "displayName": "Bob", "password": "Password123!", "inviteCode": inv.Code,
	})
	bobCookie := sessionCookieFromRec(t, bobReg)

	carolReg := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "carol-s8@hymn.dev", "displayName": "Carol", "password": "Password123!",
	})
	carolCookie := sessionCookieFromRec(t, carolReg)

	// 2. Day-0 disabled capability gates return 403 CAPABILITY_DISABLED.
	for _, tc := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, "/api/v1/teams/" + teamID + "/pipelines", nil},
		{http.MethodPost, "/api/v1/teams/" + teamID + "/pipelines", map[string]string{"branchName": "feat/demo"}},
		{http.MethodGet, "/api/v1/teams/" + teamID + "/pipelines/dco/checks", nil},
		{http.MethodPost, "/api/v1/teams/" + teamID + "/pipelines/dco/check", map[string]any{"commits": []map[string]string{{"sha": "a1", "message": "init"}}}},
		{http.MethodPost, "/api/v1/teams/" + teamID + "/pipelines/dco/signoff", map[string]string{"branchName": "feat/demo"}},
	} {
		rec := doJSONRequest(t, handler, tc.method, tc.path, tc.body, aliceCookie)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s when disabled = %d, want 403 (%s)", tc.method, tc.path, rec.Code, rec.Body.String())
		}
		var errBody api.Error
		_ = json.NewDecoder(rec.Body).Decode(&errBody)
		if errBody.Code != api.CAPABILITYDISABLED {
			t.Fatalf("%s %s error code = %s, want CAPABILITY_DISABLED", tc.method, tc.path, errBody.Code)
		}
	}

	// Enable pipeline_track and dco_gate.
	for _, key := range []string{"pipeline_track", "dco_gate"} {
		rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+key, map[string]bool{"enabled": true}, aliceCookie)
		if rec.Code != http.StatusOK {
			t.Fatalf("enable %s = %d: %s", key, rec.Code, rec.Body.String())
		}
	}

	// Connect a Git repository with sealed token.
	repoRes := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/repos", map[string]string{
		"name": "acme/delivery-app", "remoteUrl": "https://github.com/acme/delivery-app", "owner": "acme", "repoName": "delivery-app", "defaultBranch": "main", "accessToken": "ghp_secret_delivery",
	}, aliceCookie)
	if repoRes.Code != http.StatusCreated {
		t.Fatalf("connect repo = %d: %s", repoRes.Code, repoRes.Body.String())
	}
	var connectedRepo api.GitRepository
	_ = json.NewDecoder(repoRes.Body).Decode(&connectedRepo)

	// 3. Pipeline runs CRUD & stage status rollup + cross-team isolation.
	createRunRes := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines", map[string]any{
		"repoId":        connectedRepo.Id,
		"branchName":    "feat/pipeline-ui",
		"baseBranch":    "main",
		"commitSha":     "deadbeef1234",
		"rawConfigYaml": "steps:\n  - checkout\n  - build\n  - tests\n  - dco\n",
	}, aliceCookie)
	if createRunRes.Code != http.StatusCreated {
		t.Fatalf("POST /pipelines = %d: %s", createRunRes.Code, createRunRes.Body.String())
	}
	var run api.PipelineRun
	_ = json.NewDecoder(createRunRes.Body).Decode(&run)
	if len(run.Stages) != 5 || run.Status != api.PipelineStatusPending || run.Stages[3].StageKey != "dco_check" {
		t.Fatalf("created run = %+v", run)
	}

	// Carol (outsider) gets 403 ACL_DENIED.
	if outRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/pipelines/"+run.Id.String(), nil, carolCookie); outRec.Code != http.StatusForbidden {
		t.Fatalf("outsider GET pipeline run = %d, want 403", outRec.Code)
	}

	// Update checkout -> passed, tests -> warning -> parent run becomes warning.
	if p1 := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/pipelines/"+run.Id.String()+"/stages/"+run.Stages[0].Id.String(), map[string]string{
		"status": "passed", "summary": "Checked out deadbeef1234", "rawLog": "git checkout feat/pipeline-ui\nHEAD is now at deadbeef1234",
	}, aliceCookie); p1.Code != http.StatusOK {
		t.Fatalf("PATCH stage 0 = %d: %s", p1.Code, p1.Body.String())
	}
	p2 := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/pipelines/"+run.Id.String()+"/stages/"+run.Stages[2].Id.String(), map[string]string{
		"status": "warning", "summary": "1 flaky test retried",
	}, aliceCookie)
	if p2.Code != http.StatusOK {
		t.Fatalf("PATCH stage 2 = %d: %s", p2.Code, p2.Body.String())
	}
	var runAfterWarn api.PipelineRun
	_ = json.NewDecoder(p2.Body).Decode(&runAfterWarn)
	if runAfterWarn.Status != api.PipelineStatusWarning {
		t.Fatalf("run status after warning = %s, want warning", runAfterWarn.Status)
	}

	// 4. DCO check endpoint: empty inline commits rejected 400; inline commits cannot spoof a repo-backed pipeline run;
	// unsigned repo commits fail & update dco_check stage; signed via repo passes & updates stage.
	if emptyInline := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/dco/check", map[string]any{
		"commits": []any{},
	}, aliceCookie); emptyInline.Code != http.StatusBadRequest {
		t.Fatalf("empty inline commits = %d, want 400", emptyInline.Code)
	}

	// Supplying inline commits for a repository-backed runId MUST fail closed with 400.
	spoofInline := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/dco/check", map[string]any{
		"runId":      run.Id,
		"baseBranch": "main",
		"headBranch": "feat/pipeline-ui",
		"commits": []map[string]any{
			{"sha": "spoof111", "authorName": "Alice", "authorEmail": "alice@hymn.dev", "message": "feat: spoof\n\nSigned-off-by: Alice <alice@hymn.dev>", "parentCount": 1},
		},
	}, aliceCookie)
	if spoofInline.Code != http.StatusBadRequest {
		t.Fatalf("inline commits on repo-backed runId = %d, want 400 (%s)", spoofInline.Code, spoofInline.Body.String())
	}

	// Repo-backed unsigned commits -> failed check & updates dco_check stage to failed.
	gitAd.branchCommits = []gitadapter.CommitInfo{
		{SHA: "111aaaa", AuthorName: "Alice", AuthorEmail: "alice@hymn.dev", Message: "feat: signed\n\nSigned-off-by: Alice <alice@hymn.dev>", ParentCount: 1},
		{SHA: "222bbbb", AuthorName: "Alice", AuthorEmail: "alice@hymn.dev", Message: "fix: missing trailer", ParentCount: 1},
	}
	failCheckRes := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/dco/check", map[string]any{
		"runId":      run.Id,
		"baseBranch": "main",
		"headBranch": "feat/pipeline-ui",
	}, aliceCookie)
	if failCheckRes.Code != http.StatusOK {
		t.Fatalf("POST /dco/check (repo fail) = %d: %s", failCheckRes.Code, failCheckRes.Body.String())
	}
	var failCheck api.DCOCheckResult
	_ = json.NewDecoder(failCheckRes.Body).Decode(&failCheck)
	if failCheck.Passed || failCheck.TotalCommits != 2 || failCheck.SignedCount != 1 || len(failCheck.UnsignedCommits) != 1 || failCheck.UnsignedCommits[0].Sha != "222bbbb" {
		t.Fatalf("failCheck = %+v", failCheck)
	}
	if failCheck.PipelineRun == nil || failCheck.PipelineRun.Status != api.PipelineStatusFailed || failCheck.PipelineRun.Stages[3].Status != api.PipelineStatusFailed {
		t.Fatalf("expected run & dco_check stage to become failed, got %+v", failCheck.PipelineRun)
	}

	// Repo-based DCO check: upstream offline -> 503 SOURCE_UNAVAILABLE.
	gitAd.branchCommitsErr = gitadapter.ErrSourceUnavailable
	offlineCheck := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/dco/check", map[string]any{
		"repoId":     connectedRepo.Id,
		"baseBranch": "main",
		"headBranch": "feat/pipeline-ui",
	}, aliceCookie)
	if offlineCheck.Code != http.StatusServiceUnavailable {
		t.Fatalf("repo DCO check when git offline = %d, want 503", offlineCheck.Code)
	}

	// Repo-based DCO check: all commits signed (including merge commit ParentCount=2) -> passed: true and stage updated.
	gitAd.branchCommitsErr = nil
	gitAd.branchCommits = []gitadapter.CommitInfo{
		{SHA: "111aaaa", AuthorName: "Alice", AuthorEmail: "alice@hymn.dev", Message: "feat: signed\n\nSigned-off-by: Alice <alice@hymn.dev>", ParentCount: 1},
		{SHA: "333cccc", AuthorName: "Merge Bot", AuthorEmail: "bot@hymn.dev", Message: "Merge branch 'main'", ParentCount: 2},
	}
	passCheckRes := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/dco/check", map[string]any{
		"repoId":     connectedRepo.Id,
		"runId":      run.Id,
		"baseBranch": "main",
		"headBranch": "feat/pipeline-ui",
	}, aliceCookie)
	if passCheckRes.Code != http.StatusOK {
		t.Fatalf("POST /dco/check (repo pass) = %d: %s", passCheckRes.Code, passCheckRes.Body.String())
	}
	var passCheck api.DCOCheckResult
	_ = json.NewDecoder(passCheckRes.Body).Decode(&passCheck)
	if !passCheck.Passed || passCheck.TotalCommits != 2 || passCheck.PipelineRun == nil || passCheck.PipelineRun.Stages[3].Status != api.PipelineStatusPassed {
		t.Fatalf("passCheck = %+v", passCheck)
	}

	listChecks := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/pipelines/dco/checks", nil, aliceCookie)
	if listChecks.Code != http.StatusOK {
		t.Fatalf("GET /dco/checks = %d", listChecks.Code)
	}
	var checksResp api.DCOCheckListResponse
	_ = json.NewDecoder(listChecks.Body).Decode(&checksResp)
	if len(checksResp.Items) != 2 {
		t.Fatalf("len(dco checks) = %d, want 2", len(checksResp.Items))
	}

	// 5. DCO Sign-off remediation: shell injection rejected, workspace ownership enforced, offline workspace/Coder fails closed.
	if badBranch := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/dco/signoff", map[string]any{
		"branchName": "feat/pipeline-ui",
		"baseBranch": "main; rm -rf /",
	}, aliceCookie); badBranch.Code != http.StatusBadRequest {
		t.Fatalf("unsafe baseBranch signoff = %d, want 400", badBranch.Code)
	}

	// Create a running workspace for Alice.
	wsCreate := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/workspaces", map[string]any{
		"name": "alice-dco-ws", "repoId": connectedRepo.Id, "branchName": "feat/pipeline-ui",
	}, aliceCookie)
	if wsCreate.Code != http.StatusCreated {
		t.Fatalf("create workspace = %d: %s", wsCreate.Code, wsCreate.Body.String())
	}
	var wsCreateBody api.WorkspaceActionResponse
	_ = json.NewDecoder(wsCreate.Body).Decode(&wsCreateBody)
	aliceWSID := wsCreateBody.Workspace.Id.String()

	// Bob tries to dispatch signoff to Alice's workspace -> 403 ACL_DENIED.
	if bobSignoff := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/dco/signoff", map[string]any{
		"branchName":          "feat/pipeline-ui",
		"baseBranch":          "main",
		"workspaceId":         aliceWSID,
		"dispatchToWorkspace": true,
	}, bobCookie); bobSignoff.Code != http.StatusForbidden {
		t.Fatalf("bob signoff on alice workspace = %d, want 403", bobSignoff.Code)
	}

	// Coder offline -> 503 SOURCE_UNAVAILABLE when dispatchToWorkspace=true.
	wsAd.startErr = workspace.ErrWorkspaceBackendUnavailable
	if offlineDispatch := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/dco/signoff", map[string]any{
		"branchName":          "feat/pipeline-ui",
		"baseBranch":          "main",
		"workspaceId":         aliceWSID,
		"dispatchToWorkspace": true,
	}, aliceCookie); offlineDispatch.Code != http.StatusServiceUnavailable {
		t.Fatalf("dispatch when Coder offline = %d, want 503", offlineDispatch.Code)
	}
	wsAd.startErr = nil

	// Workspace running & Coder online -> 200 dispatched=true.
	okDispatch := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/dco/signoff", map[string]any{
		"branchName":          "feat/pipeline-ui",
		"baseBranch":          "main",
		"workspaceId":         aliceWSID,
		"dispatchToWorkspace": true,
		"unsignedCommits":     failCheck.UnsignedCommits,
	}, aliceCookie)
	if okDispatch.Code != http.StatusOK {
		t.Fatalf("dispatch when online = %d: %s", okDispatch.Code, okDispatch.Body.String())
	}
	var signoffResp api.DCOSignoffResponse
	_ = json.NewDecoder(okDispatch.Body).Decode(&signoffResp)
	if !signoffResp.Dispatched || signoffResp.Command != "git rebase --signoff main && git push --force-with-lease" || len(signoffResp.UnsignedCommits) != 1 {
		t.Fatalf("signoffResp = %+v", signoffResp)
	}

	// Sleeping workspace fails closed 503 on dispatchToWorkspace=true.
	if sleepRes := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/workspaces/"+aliceWSID+"/sleep", nil, aliceCookie); sleepRes.Code != http.StatusOK {
		t.Fatalf("sleep workspace = %d", sleepRes.Code)
	}
	if sleepDispatch := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/dco/signoff", map[string]any{
		"branchName":          "feat/pipeline-ui",
		"baseBranch":          "main",
		"workspaceId":         aliceWSID,
		"dispatchToWorkspace": true,
	}, aliceCookie); sleepDispatch.Code != http.StatusServiceUnavailable {
		t.Fatalf("dispatch on sleeping workspace = %d, want 503", sleepDispatch.Code)
	}

	// 6. Tree ACL /team/delivery enforcement: QA role (read) can view pipelines but cannot POST/PATCH or run DCO check; External Reviewer (deny) cannot view.
	if enableACL := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/tree_acl", map[string]bool{"enabled": true}, aliceCookie); enableACL.Code != http.StatusOK {
		t.Fatalf("enable tree_acl = %d", enableACL.Code)
	}
	ovRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/acl/overview", nil, aliceCookie)
	var ov api.AclOverviewResponse
	_ = json.NewDecoder(ovRec.Body).Decode(&ov)
	var qaRoleID, extRoleID, bobMemberID string
	for _, r := range ov.Roles {
		if r.Slug == "qa" {
			qaRoleID = r.Id.String()
		}
		if r.Slug == "external_reviewer" {
			extRoleID = r.Id.String()
		}
	}
	for _, m := range ov.Members {
		if m.Email == "bob-s8@hymn.dev" {
			bobMemberID = m.Id.String()
		}
	}
	if setQA := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/members/"+bobMemberID+"/roles", map[string]any{"roleIds": []string{qaRoleID}}, aliceCookie); setQA.Code != http.StatusOK {
		t.Fatalf("set bob QA role = %d", setQA.Code)
	}
	if bobGet := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/pipelines", nil, bobCookie); bobGet.Code != http.StatusOK {
		t.Fatalf("QA GET /pipelines = %d, want 200", bobGet.Code)
	}
	if bobPost := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines", map[string]string{"branchName": "feat/qa"}, bobCookie); bobPost.Code != http.StatusForbidden {
		t.Fatalf("QA POST /pipelines = %d, want 403", bobPost.Code)
	}
	if setExt := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/members/"+bobMemberID+"/roles", map[string]any{"roleIds": []string{extRoleID}}, aliceCookie); setExt.Code != http.StatusOK {
		t.Fatalf("set bob External Reviewer role = %d", setExt.Code)
	}
	if extGet := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/pipelines", nil, bobCookie); extGet.Code != http.StatusForbidden {
		t.Fatalf("External Reviewer GET /pipelines = %d, want 403", extGet.Code)
	}
	// Restore egalitarian ACL for Arena adopt tests.
	_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/tree_acl", map[string]bool{"enabled": false}, aliceCookie)

	// 7. Arena Adopt DCO Gate:
	// 7a. When dco_gate is DISABLED: 0 extra git ListBranchCommits calls, adopts cleanly even if branch has unsigned commits.
	_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/dco_gate", map[string]bool{"enabled": false}, aliceCookie)
	gitAd.listCommitsCalls = 0
	gitAd.branchCommits = []gitadapter.CommitInfo{
		{SHA: "unsigned999", AuthorName: "Alice", AuthorEmail: "alice@hymn.dev", Message: "feat: no signoff", ParentCount: 1},
	}

	t1Res := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics", map[string]any{
		"repoId": connectedRepo.Id, "title": "Topic Without DCO", "baseBranch": "main",
	}, aliceCookie)
	var t1 api.ArenaTopicSummary
	_ = json.NewDecoder(t1Res.Body).Decode(&t1)

	c1Res := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+t1.Id.String()+"/candidates", map[string]any{
		"label": "Option A", "branchName": "arena/no-dco-a",
	}, aliceCookie)
	var c1 api.ArenaCandidate
	_ = json.NewDecoder(c1Res.Body).Decode(&c1)

	adoptOff := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+t1.Id.String()+"/adopt", map[string]any{
		"candidateId": c1.Id,
	}, aliceCookie)
	if adoptOff.Code != http.StatusOK {
		t.Fatalf("adopt with dco_gate disabled = %d: %s", adoptOff.Code, adoptOff.Body.String())
	}
	if gitAd.listCommitsCalls != 0 {
		t.Fatalf("expected 0 ListBranchCommits calls when dco_gate off, got %d", gitAd.listCommitsCalls)
	}

	// 7b. Enable dco_gate: unsigned commit blocks with 409 DCO_CHECK_FAILED & aborts adopting lock cleanly; git offline returns 503; signed adopts cleanly!
	_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/dco_gate", map[string]bool{"enabled": true}, aliceCookie)

	t2Res := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics", map[string]any{
		"repoId": connectedRepo.Id, "title": "Topic With DCO", "baseBranch": "main",
	}, aliceCookie)
	var t2 api.ArenaTopicSummary
	_ = json.NewDecoder(t2Res.Body).Decode(&t2)

	c2Res := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+t2.Id.String()+"/candidates", map[string]any{
		"label": "Gated Option", "branchName": "arena/gated-a",
	}, aliceCookie)
	var c2 api.ArenaCandidate
	_ = json.NewDecoder(c2Res.Body).Decode(&c2)

	mergedBefore := len(gitAd.mergedBranches)
	adoptBlocked := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+t2.Id.String()+"/adopt", map[string]any{
		"candidateId": c2.Id,
	}, aliceCookie)
	if adoptBlocked.Code != http.StatusConflict {
		t.Fatalf("adopt with unsigned commit = %d, want 409 (%s)", adoptBlocked.Code, adoptBlocked.Body.String())
	}
	var blockedErr api.Error
	_ = json.NewDecoder(adoptBlocked.Body).Decode(&blockedErr)
	if blockedErr.Code != api.DCOCHECKFAILED || !strings.Contains(blockedErr.Message, "unsigned999") {
		t.Fatalf("blockedErr = %+v, want DCO_CHECK_FAILED mentioning unsigned999", blockedErr)
	}
	if len(gitAd.mergedBranches) != mergedBefore {
		t.Fatalf("MergeBranch should NOT have been called when DCO fails")
	}

	// Topic must be unlocked back to 'open' after DCO rejection.
	t2DetailRes := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/arena/topics/"+t2.Id.String(), nil, aliceCookie)
	var t2Detail api.ArenaTopicDetail
	_ = json.NewDecoder(t2DetailRes.Body).Decode(&t2Detail)
	if t2Detail.Topic.Status != api.ArenaTopicStatusOpen {
		t.Fatalf("topic status after DCO block = %s, want open", t2Detail.Topic.Status)
	}

	// Upstream git offline during adopt DCO check -> 503 SOURCE_UNAVAILABLE & topic unlocked.
	gitAd.branchCommitsErr = gitadapter.ErrSourceUnavailable
	adoptOffline := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+t2.Id.String()+"/adopt", map[string]any{
		"candidateId": c2.Id,
	}, aliceCookie)
	if adoptOffline.Code != http.StatusServiceUnavailable {
		t.Fatalf("adopt when git offline = %d, want 503", adoptOffline.Code)
	}

	// Sign commits -> Adopt succeeds cleanly!
	gitAd.branchCommitsErr = nil
	gitAd.branchCommits = []gitadapter.CommitInfo{
		{SHA: "signed999", AuthorName: "Alice", AuthorEmail: "alice@hymn.dev", Message: "feat: signed\n\nSigned-off-by: Alice <alice@hymn.dev>", ParentCount: 1},
	}
	adoptOK := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+t2.Id.String()+"/adopt", map[string]any{
		"candidateId": c2.Id,
	}, aliceCookie)
	if adoptOK.Code != http.StatusOK {
		t.Fatalf("adopt after signing = %d: %s", adoptOK.Code, adoptOK.Body.String())
	}
	if len(gitAd.mergedBranches) != mergedBefore+1 {
		t.Fatalf("expected MergeBranch to be called once after DCO passes")
	}
}
