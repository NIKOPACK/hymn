package api_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/api"
	"github.com/hymn-dev/hymn/apps/server/internal/crypto"
	"github.com/hymn-dev/hymn/apps/server/internal/gitadapter"
	"github.com/hymn-dev/hymn/apps/server/internal/platform/config"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
)

func TestSlice13TeamBotsSchedulingAndReceipts(t *testing.T) {
	t.Parallel()

	sealer, err := crypto.NewAESGCMSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	if err != nil {
		t.Fatalf("NewAESGCMSealer err = %v", err)
	}
	repo := newFakeRepo()
	gitAd := &fakeGitAdapter{}
	now := time.Date(2026, 12, 6, 14, 0, 0, 0, time.UTC)
	aclEngine := acl.NewEngine(repo)

	srv := api.NewServer(api.ServerOptions{
		Domain:           "hymn.test",
		Version:          "0.3.0-test",
		Repo:             repo,
		ACLEngine:        aclEngine,
		Sealer:           sealer,
		GitAdapter:       gitAd,
		RegistrationMode: config.RegistrationOpen,
		TrustedOrigins:   []string{"http://localhost:5173"},
		Now:              func() time.Time { return now },
	})
	handler := api.NewHTTPHandler(srv)

	// 1. Capabilities catalog reports 32 shipped capabilities including team_bots (default off).
	capRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/capabilities", nil)
	if capRec.Code != http.StatusOK {
		t.Fatalf("GET /capabilities = %d", capRec.Code)
	}
	var capResp api.CapabilityListResponse
	_ = json.NewDecoder(capRec.Body).Decode(&capResp)
	var shippedKeys []string
	var teamBotsDef *api.CapabilityDefinition
	for i := range capResp.Items {
		item := capResp.Items[i]
		if item.Shipped {
			shippedKeys = append(shippedKeys, string(item.Key))
		}
		if item.Key == api.CapabilityKeyTeamBots {
			teamBotsDef = &item
		}
	}
	if len(shippedKeys) < 32 || teamBotsDef == nil || !teamBotsDef.Shipped || teamBotsDef.DefaultEnabled {
		t.Fatalf("shippedCount=%d teamBots=%+v, want >= 32 with team_bots shipped=true defaultEnabled=false", len(shippedKeys), teamBotsDef)
	}

	// 2. Register Owner (Alice), Human Member (Bob), Outsider (Eve).
	regA := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "alice-s13@hymn.dev", "displayName": "Alice Owner", "password": "super-secret-password",
	})
	cookieA := sessionCookieFromRec(t, regA)
	regB := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "bob-s13@hymn.dev", "displayName": "Bob Dev", "password": "super-secret-password",
	})
	cookieB := sessionCookieFromRec(t, regB)
	regE := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "eve-s13@hymn.dev", "displayName": "Eve Outsider", "password": "super-secret-password",
	})
	cookieE := sessionCookieFromRec(t, regE)

	teamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "Bot-Team", "gitProvider": "github", "modelAuthMode": "litellm_gateway",
	}, cookieA)
	var team api.Team
	_ = json.NewDecoder(teamRec.Body).Decode(&team)
	teamID := team.Id.String()

	team2Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "Other-Team-S13", "gitProvider": "github", "modelAuthMode": "byos",
	}, cookieE)
	var team2 api.Team
	_ = json.NewDecoder(team2Rec.Body).Decode(&team2)
	team2ID := team2.Id.String()

	invRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/invites", map[string]int32{"maxUses": 3}, cookieA)
	var inv api.TeamInvite
	_ = json.NewDecoder(invRec.Body).Decode(&inv)
	joinRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/join", map[string]string{"code": inv.Code}, cookieB)
	var teamBob api.Team
	_ = json.NewDecoder(joinRec.Body).Decode(&teamBob)
	bobMemberID := teamBob.CurrentMemberId.String()

	repoRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/repos", map[string]string{
		"name": "acme/core", "owner": "acme", "repoName": "core", "remoteUrl": "https://github.com/acme/core",
	}, cookieA)
	var repoObj api.GitRepository
	_ = json.NewDecoder(repoRec.Body).Decode(&repoObj)
	repoID := repoObj.Id.String()

	otherRepoRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+team2ID+"/repos", map[string]string{
		"name": "eve/secret", "owner": "eve", "repoName": "secret", "remoteUrl": "https://github.com/eve/secret",
	}, cookieE)
	var otherRepo api.GitRepository
	_ = json.NewDecoder(otherRepoRec.Body).Decode(&otherRepo)
	otherRepoID := otherRepo.Id.String()

	otherTaskRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+team2ID+"/tasks", map[string]any{
		"title": "Eve external task",
	}, cookieE)
	var otherTask api.TaskCard
	_ = json.NewDecoder(otherTaskRec.Body).Decode(&otherTask)
	otherTaskID := otherTask.Id.String()

	// 3. Capability disabled -> 403 CAPABILITY_DISABLED on all Slice 13 endpoints.
	for _, tc := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, "/api/v1/teams/" + teamID + "/bots", nil},
		{http.MethodPost, "/api/v1/teams/" + teamID + "/bots", map[string]any{"displayName": "Bot", "slug": "bot-one"}},
		{http.MethodGet, "/api/v1/teams/" + teamID + "/bot-jobs", nil},
		{http.MethodPost, "/api/v1/teams/" + teamID + "/bot-jobs", map[string]any{"botMemberId": team.CurrentMemberId.String(), "title": "x"}},
		{http.MethodGet, "/api/v1/teams/" + teamID + "/rule-proposals", nil},
		{http.MethodPost, "/api/v1/teams/" + teamID + "/rule-proposals", map[string]any{"targetFile": "CLAUDE.md", "summary": "Rule"}},
	} {
		rec := doJSONRequest(t, handler, tc.method, tc.path, tc.body, cookieA)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "CAPABILITY_DISABLED") {
			t.Fatalf("%s %s while team_bots off = %d: %s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	// Enable team_bots, file_lane_guard, tree_acl, access_resource_map, workspace_snapshot_handoff.
	for _, capKey := range []string{"team_bots", "file_lane_guard", "tree_acl", "access_resource_map", "workspace_snapshot_handoff"} {
		if rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+capKey, map[string]bool{"enabled": true}, cookieA); rec.Code != http.StatusOK {
			t.Fatalf("enable %s = %d: %s", capKey, rec.Code, rec.Body.String())
		}
	}

	// 4. Cross-team isolation -> 403.
	if rec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/bots", nil, cookieE); rec.Code != http.StatusForbidden {
		t.Fatalf("outsider GET /bots = %d, want 403", rec.Code)
	}
	if rec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/bot-jobs", nil, cookieE); rec.Code != http.StatusForbidden {
		t.Fatalf("outsider GET /bot-jobs = %d, want 403", rec.Code)
	}

	// 5. Create Bot validation: invalid slug & unsafe egress host rejected (400).
	if badSlug := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bots", map[string]any{
		"displayName": "Bad Slug Bot",
		"slug":        "-Invalid_Slug",
	}, cookieA); badSlug.Code != http.StatusBadRequest {
		t.Fatalf("invalid slug = %d, want 400", badSlug.Code)
	}
	for _, badHost := range []string{"*.github.com", "localhost", "169.254.169.254", "10.0.0.1", "metadata.google.internal"} {
		badHostRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bots", map[string]any{
			"displayName":     "Unsafe Egress",
			"slug":            "unsafe-egress",
			"egressAllowlist": []string{badHost},
		}, cookieA)
		if badHostRec.Code != http.StatusBadRequest {
			t.Fatalf("unsafe egress host %q = %d, want 400: %s", badHost, badHostRec.Code, badHostRec.Body.String())
		}
	}

	// Non-owner Bob cannot create bot (/team/governance ActionManage required -> 403).
	if nonOwnerRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bots", map[string]any{
		"displayName": "Bob Bot",
		"slug":        "bob-bot",
	}, cookieB); nonOwnerRec.Code != http.StatusForbidden {
		t.Fatalf("non-owner POST /bots = %d, want 403", nonOwnerRec.Code)
	}

	// Find Developer role ID to bind to bot on creation.
	ovRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/acl/overview", nil, cookieA)
	var ov api.AclOverviewResponse
	_ = json.NewDecoder(ovRec.Body).Decode(&ov)
	var devRoleID string
	for _, r := range ov.Roles {
		if r.Slug == "developer" {
			devRoleID = r.Id.String()
			break
		}
	}
	if devRoleID == "" {
		t.Fatalf("developer preset role missing from ACL overview")
	}

	// Create shared Bot (201) with custom allowed host + role binding.
	createBotRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bots", map[string]any{
		"displayName":         "Maintainer Bot",
		"slug":                "maintainer-bot",
		"harnessType":         "claude_code",
		"modelId":             "claude-sonnet-4",
		"monthlyBudgetCents":  500,
		"egressAllowlist":     []string{"api.anthropic.com"},
		"rulesReadonlyLocked": true,
		"maxConcurrentJobs":   1,
		"roleIds":             []string{devRoleID},
	}, cookieA)
	if createBotRec.Code != http.StatusCreated {
		t.Fatalf("POST /bots = %d: %s", createBotRec.Code, createBotRec.Body.String())
	}
	var bot api.TeamBotProfile
	_ = json.NewDecoder(createBotRec.Body).Decode(&bot)
	botID := bot.MemberId.String()
	if bot.Status != api.TeamBotStatusIdle || !bot.RulesReadonlyLocked || !slices.Contains(bot.EgressAllowlist, "api.anthropic.com") || !slices.Contains(bot.EgressAllowlist, "github.com") {
		t.Fatalf("unexpected created bot = %+v", bot)
	}

	// Bot appears with true displayName in GET /members and GET /acl/overview.
	membersRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/members", nil, cookieA)
	if !strings.Contains(membersRec.Body.String(), "Maintainer Bot") {
		t.Fatalf("GET /members missing bot displayName: %s", membersRec.Body.String())
	}
	ovAfterRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/acl/overview", nil, cookieA)
	if !strings.Contains(ovAfterRec.Body.String(), "Maintainer Bot") {
		t.Fatalf("GET /acl/overview missing bot displayName: %s", ovAfterRec.Body.String())
	}

	// 6. Bot CANNOT be promoted to Team Owner (409).
	if promoteRec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/members/"+botID+"/owner", map[string]bool{"isOwner": true}, cookieA); promoteRec.Code != http.StatusConflict {
		t.Fatalf("promote bot to owner = %d, want 409: %s", promoteRec.Code, promoteRec.Body.String())
	}

	// 7. Egalitarian mode: Bot prod resource write denied (ACL_DENIED).
	_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/tree_acl", map[string]bool{"enabled": false}, cookieA)
	prodDec, prodErr := aclEngine.Check(t.Context(), teamID, botID, acl.Node{Path: "/team/resources/prod"}, acl.ActionWrite)
	if prodErr != nil || prodDec.Allowed || prodDec.Reason != acl.ReasonACLDenied {
		t.Fatalf("egalitarian bot prod write = %+v, err=%v; want ACL_DENIED", prodDec, prodErr)
	}
	// Re-enable tree_acl and bind Bob to Developer role so Bob can view /team & write /team/code (but not manage /team/code).
	_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/tree_acl", map[string]bool{"enabled": true}, cookieA)
	_ = doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/members/"+bobMemberID+"/roles", map[string]any{
		"roleIds": []string{devRoleID},
	}, cookieA)

	// 8. Pause bot blocks job creation (409); manual status='running' rejected (400); resume restores 'idle'.
	if badPatch := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/bots/"+botID, map[string]any{"status": "running"}, cookieA); badPatch.Code != http.StatusBadRequest {
		t.Fatalf("PATCH bot status=running = %d, want 400", badPatch.Code)
	}
	if pauseRec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/bots/"+botID, map[string]any{"status": "paused"}, cookieA); pauseRec.Code != http.StatusOK {
		t.Fatalf("pause bot = %d", pauseRec.Code)
	}
	if pausedJob := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs", map[string]any{
		"botMemberId": botID, "title": "Blocked while paused",
	}, cookieB); pausedJob.Code != http.StatusConflict {
		t.Fatalf("create job for paused bot = %d, want 409", pausedJob.Code)
	}
	_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/bots/"+botID, map[string]any{"status": "idle"}, cookieA)

	// 9. Create job blocks protected rule paths (403 POLICY_BLOCKED) and cross-team IDs (400).
	for _, rulePath := range []string{"CLAUDE.md", "apps/server/AGENTS.md", ".skillshare/skills/a.md", "apps/server/.golangci.yml", "apps/web/eslint.config.js", "tsconfig.json", ".github/workflows/ci.yml"} {
		ruleRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs", map[string]any{
			"botMemberId": botID,
			"title":       "Modify protected rule",
			"targetPaths": []string{rulePath},
		}, cookieB)
		if ruleRec.Code != http.StatusForbidden || !strings.Contains(ruleRec.Body.String(), "POLICY_BLOCKED") {
			t.Fatalf("targetPath %q = %d, want 403 POLICY_BLOCKED: %s", rulePath, ruleRec.Code, ruleRec.Body.String())
		}
	}
	if crossTaskRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs", map[string]any{
		"botMemberId": botID, "title": "Cross task", "taskId": otherTaskID,
	}, cookieB); crossTaskRec.Code != http.StatusBadRequest {
		t.Fatalf("cross-team taskId = %d, want 400", crossTaskRec.Code)
	}
	if crossRepoRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs", map[string]any{
		"botMemberId": botID, "title": "Cross repo", "repoId": otherRepoID,
	}, cookieB); crossRepoRec.Code != http.StatusBadRequest {
		t.Fatalf("cross-team repoId = %d, want 400", crossRepoRec.Code)
	}

	// 10. Create tasks and enqueue jobs with priority + dependency + file-lane ordering.
	t1Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/tasks", map[string]any{
		"title": "Fix refund lock", "repoId": repoID, "priority": "high",
	}, cookieA)
	if t1Rec.Code != http.StatusCreated {
		t.Fatalf("create task1 = %d: %s", t1Rec.Code, t1Rec.Body.String())
	}
	var task1 api.TaskCard
	_ = json.NewDecoder(t1Rec.Body).Decode(&task1)
	t2Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/tasks", map[string]any{
		"title": "Follow-up refund test", "repoId": repoID, "priority": "medium",
	}, cookieA)
	if t2Rec.Code != http.StatusCreated {
		t.Fatalf("create task2 = %d: %s", t2Rec.Code, t2Rec.Body.String())
	}
	var task2 api.TaskCard
	_ = json.NewDecoder(t2Rec.Body).Decode(&task2)

	jobLowRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs", map[string]any{
		"botMemberId": botID,
		"repoId":      repoID,
		"title":       "Low priority docs",
		"priority":    "low",
		"targetPaths": []string{"docs/api.md"},
	}, cookieB)
	if jobLowRec.Code != http.StatusCreated {
		t.Fatalf("create jobLow = %d: %s", jobLowRec.Code, jobLowRec.Body.String())
	}
	var jobLow api.AsyncAgentJob
	_ = json.NewDecoder(jobLowRec.Body).Decode(&jobLow)

	jobUrgentRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs", map[string]any{
		"botMemberId": botID,
		"taskId":      task1.Id.String(),
		"repoId":      repoID,
		"title":       "Fix refund lock",
		"priority":    "urgent",
		"targetPaths": []string{"src/pay/refund.ts"},
	}, cookieB)
	if jobUrgentRec.Code != http.StatusCreated {
		t.Fatalf("create jobUrgent = %d: %s", jobUrgentRec.Code, jobUrgentRec.Body.String())
	}
	var jobUrgent api.AsyncAgentJob
	_ = json.NewDecoder(jobUrgentRec.Body).Decode(&jobUrgent)
	if jobUrgent.QueuePosition != 1 || !strings.HasPrefix(jobUrgent.WorkingBranch, "bot/maintainer-bot-") {
		t.Fatalf("expected jobUrgent queuePosition=1 and bot/ branch, got %+v", jobUrgent)
	}

	// Verify task1 assignee was linked to Maintainer Bot.
	tasksCheckRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/tasks", nil, cookieA)
	if !strings.Contains(tasksCheckRec.Body.String(), "Maintainer Bot") {
		t.Fatalf("task assignee should reflect Maintainer Bot: %s", tasksCheckRec.Body.String())
	}

	// Dependent job waiting on jobUrgent -> blockedReason = waiting_dependency, placed behind ready jobs.
	jobDepRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs", map[string]any{
		"botMemberId":    botID,
		"taskId":         task2.Id.String(),
		"repoId":         repoID,
		"title":          "Follow-up refund test",
		"priority":       "urgent",
		"dependsOnJobId": jobUrgent.Id.String(),
		"targetPaths":    []string{"src/pay/refund_test.ts"},
	}, cookieB)
	if jobDepRec.Code != http.StatusCreated {
		t.Fatalf("create jobDep = %d: %s", jobDepRec.Code, jobDepRec.Body.String())
	}
	var jobDep api.AsyncAgentJob
	_ = json.NewDecoder(jobDepRec.Body).Decode(&jobDep)
	if jobDep.BlockedReason != "waiting_dependency" || jobDep.QueuePosition != 3 {
		t.Fatalf("jobDep = %+v, want blockedReason=waiting_dependency queuePosition=3", jobDep)
	}

	// 11. Start jobUrgent with createBranch=true -> running, branch created in Git, soft lane claim registered, bot status=running.
	startUrgentRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs/"+jobUrgent.Id.String()+"/start", map[string]any{
		"createBranch": true,
	}, cookieB)
	if startUrgentRec.Code != http.StatusOK {
		t.Fatalf("start jobUrgent = %d: %s", startUrgentRec.Code, startUrgentRec.Body.String())
	}
	var runningUrgent api.AsyncAgentJob
	_ = json.NewDecoder(startUrgentRec.Body).Decode(&runningUrgent)
	if runningUrgent.Status != api.AsyncAgentJobStatusRunning || runningUrgent.FileLaneClaimId == nil || !slices.Contains(gitAd.createdBranch, runningUrgent.WorkingBranch) {
		t.Fatalf("unexpected started job = %+v", runningUrgent)
	}

	// Cannot delete bot while running job exists (409).
	if delBusyRec := doJSONRequest(t, handler, http.MethodDelete, "/api/v1/teams/"+teamID+"/bots/"+botID, nil, cookieA); delBusyRec.Code != http.StatusConflict {
		t.Fatalf("delete busy bot = %d, want 409", delBusyRec.Code)
	}

	// Starting jobLow fails 409 because maxConcurrentJobs=1; starting jobDep fails 409 too.
	if startLowRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs/"+jobLow.Id.String()+"/start", map[string]any{}, cookieB); startLowRec.Code != http.StatusConflict {
		t.Fatalf("start jobLow at max concurrency = %d, want 409", startLowRec.Code)
	}

	// Soft lane claim from runningUrgent is visible in GET /file-lanes.
	lanesRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/file-lanes", nil, cookieA)
	if !strings.Contains(lanesRec.Body.String(), runningUrgent.WorkingBranch) {
		t.Fatalf("bot soft file lane missing from GET /file-lanes: %s", lanesRec.Body.String())
	}

	// 12. Complete job checks:
	// 12a. Missing/invalid PR receipt -> 400 INVALID_ARGUMENT.
	if badPRRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs/"+jobUrgent.Id.String()+"/complete", map[string]any{
		"touchedPaths": []string{"src/pay/refund.ts"},
		"prNumber":     0,
		"prUrl":        "http://127.0.0.1/pull/1",
		"prCommitSha":  "bad",
	}, cookieB); badPRRec.Code != http.StatusBadRequest {
		t.Fatalf("complete with invalid PR receipt = %d, want 400", badPRRec.Code)
	}

	// 12b. Valid PR receipt -> pr_opened, task1 in_review, lane claim released, bot idle, jobDep unblocked!
	gitAd.receipt = gitadapter.PullRequestReceipt{URL: "https://github.com/acme/core/pull/88", HeadSHA: "deadbeef12341234123412341234123412341234", HeadBranch: runningUrgent.WorkingBranch, BaseBranch: runningUrgent.BaseBranch, Paths: []string{"src/pay/refund.ts"}}
	goodCompRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs/"+jobUrgent.Id.String()+"/complete", map[string]any{
		"touchedPaths": []string{"src/pay/refund.ts"},
		"prNumber":     88,
		"prUrl":        "https://github.com/acme/core/pull/88",
		"prCommitSha":  "deadbeef1234",
	}, cookieB)
	if goodCompRec.Code != http.StatusOK {
		t.Fatalf("complete with valid PR receipt = %d: %s", goodCompRec.Code, goodCompRec.Body.String())
	}
	var goodComp api.CompleteBotJobResponse
	_ = json.NewDecoder(goodCompRec.Body).Decode(&goodComp)
	if goodComp.Outcome != api.CompleteBotJobOutcomePrOpened || goodComp.Job.Status != api.AsyncAgentJobStatusPrOpened || goodComp.Job.PrNumber != 88 {
		t.Fatalf("unexpected goodComp = %+v", goodComp)
	}

	// 12c. Protected rule path in touchedPaths -> 403 POLICY_BLOCKED, fails job closed, releases lane, and blocks retry!
	ruleJobRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs", map[string]any{
		"repoId":       repoID,
		"botMemberId":  jobUrgent.BotMemberId.String(),
		"title":        "Attempt protected rule edit",
		"instructions": "Should be blocked if touching CLAUDE.md",
		"targetPaths":  []string{"src/docs/note.md"},
	}, cookieB)
	if ruleJobRec.Code != http.StatusCreated {
		t.Fatalf("POST /bot-jobs (ruleJob) = %d: %s", ruleJobRec.Code, ruleJobRec.Body.String())
	}
	var ruleJob api.AsyncAgentJob
	_ = json.NewDecoder(ruleJobRec.Body).Decode(&ruleJob)
	startRuleRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs/"+ruleJob.Id.String()+"/start", map[string]any{}, cookieB)
	if startRuleRec.Code != http.StatusOK {
		t.Fatalf("start ruleJob = %d: %s", startRuleRec.Code, startRuleRec.Body.String())
	}
	if err := json.NewDecoder(startRuleRec.Body).Decode(&ruleJob); err != nil {
		t.Fatal(err)
	}
	gitAd.receipt = gitadapter.PullRequestReceipt{URL: "https://github.com/acme/core/pull/10", HeadSHA: "abcdef1234567890abcdef1234567890abcdef12", HeadBranch: ruleJob.WorkingBranch, BaseBranch: ruleJob.BaseBranch, Paths: []string{"CLAUDE.md"}}
	if ruleCompRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs/"+ruleJob.Id.String()+"/complete", map[string]any{
		"touchedPaths": []string{"src/docs/note.md"},
		"prNumber":     10,
		"prUrl":        "https://github.com/acme/core/pull/10",
		"prCommitSha":  "abcdef12",
	}, cookieB); ruleCompRec.Code != http.StatusForbidden || !strings.Contains(ruleCompRec.Body.String(), "POLICY_BLOCKED") {
		t.Fatalf("complete with protected rule path = %d: %s", ruleCompRec.Code, ruleCompRec.Body.String())
	}
	// Retry on the rule-violated job MUST fail closed (cannot bypass rule_violation_blocked).
	if retryCompRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs/"+ruleJob.Id.String()+"/complete", map[string]any{
		"touchedPaths": []string{"src/docs/note.md"},
		"prNumber":     10,
		"prUrl":        "https://github.com/acme/core/pull/10",
		"prCommitSha":  "abcdef12",
	}, cookieB); retryCompRec.Code != http.StatusConflict && retryCompRec.Code != http.StatusForbidden {
		t.Fatalf("retry after rule violation = %d, want 409 or 403: %s", retryCompRec.Code, retryCompRec.Body.String())
	}

	// Verify lane claim was released after PR receipt persisted.
	lanesAfterRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/file-lanes", nil, cookieA)
	if strings.Contains(lanesAfterRec.Body.String(), runningUrgent.WorkingBranch) {
		t.Fatalf("bot lane claim should be released after pr_opened: %s", lanesAfterRec.Body.String())
	}

	// Verify task1 transitioned to in_review with prUrl & prStatus=open.
	tasksAfterRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/tasks", nil, cookieA)
	var tasksAfter api.TaskCardListResponse
	_ = json.NewDecoder(tasksAfterRec.Body).Decode(&tasksAfter)
	var foundT1 *api.TaskCard
	for i := range tasksAfter.Items {
		if tasksAfter.Items[i].Id == task1.Id {
			foundT1 = &tasksAfter.Items[i]
			break
		}
	}
	if foundT1 == nil || foundT1.Status != api.InReview || foundT1.PrUrl != "https://github.com/acme/core/pull/88" || foundT1.PrStatus != api.TaskPrStatusPrOpen {
		t.Fatalf("task1 after bot PR = %+v", foundT1)
	}

	// 13. Start jobDep (now unblocked!) -> conflict_handoff freezes zero-secret snapshot to human sponsor Bob -> lands in Triage Inbox!
	startDepRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs/"+jobDep.Id.String()+"/start", map[string]any{}, cookieB)
	if startDepRec.Code != http.StatusOK {
		t.Fatalf("start unblocked jobDep = %d: %s", startDepRec.Code, startDepRec.Body.String())
	}
	conflictRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs/"+jobDep.Id.String()+"/complete", map[string]any{
		"hasConflict":      true,
		"conflictDetail":   "Merge conflict in src/pay/refund_test.ts",
		"dirtyDiffSummary": "diff --git a/src/pay/refund_test.ts b/src/pay/refund_test.ts\n+OPENAI_API_KEY=sk-ant-secret123456\n+Authorization: Bearer top_secret_jwt\n",
		"untrackedFiles":   []string{".env", "~/.ssh/id_ed25519", "notes.txt"},
	}, cookieB)
	if conflictRec.Code != http.StatusOK {
		t.Fatalf("complete conflict handoff = %d: %s", conflictRec.Code, conflictRec.Body.String())
	}
	var conflictResp api.CompleteBotJobResponse
	_ = json.NewDecoder(conflictRec.Body).Decode(&conflictResp)
	if conflictResp.Outcome != api.CompleteBotJobOutcomeConflictHandoff || conflictResp.Snapshot == nil || conflictResp.Job.SnapshotId == nil {
		t.Fatalf("unexpected conflictResp = %+v", conflictResp)
	}
	if strings.Contains(conflictRec.Body.String(), "sk-ant-secret123456") || strings.Contains(conflictRec.Body.String(), "top_secret_jwt") {
		t.Fatalf("conflict snapshot leaked secret: %s", conflictRec.Body.String())
	}
	if conflictResp.Snapshot.RecipientMemberId == nil || conflictResp.Snapshot.RecipientMemberId.String() != bobMemberID {
		t.Fatalf("conflict snapshot should be addressed to sponsor Bob (%s), got %+v", bobMemberID, conflictResp.Snapshot.RecipientMemberId)
	}

	// 14. Start jobLow and test human Stop -> cancelled, immediately releases lane claim & returns bot to idle; subsequent complete -> 409.
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs/"+jobLow.Id.String()+"/start", map[string]any{}, cookieB); rec.Code != http.StatusOK {
		t.Fatalf("start jobLow = %d: %s", rec.Code, rec.Body.String())
	}
	stopRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs/"+jobLow.Id.String()+"/stop", map[string]any{"reason": "human taking over"}, cookieB)
	if stopRec.Code != http.StatusOK {
		t.Fatalf("stop jobLow = %d: %s", stopRec.Code, stopRec.Body.String())
	}
	var stoppedJob api.AsyncAgentJob
	_ = json.NewDecoder(stopRec.Body).Decode(&stoppedJob)
	if stoppedJob.Status != api.AsyncAgentJobStatusCancelled || stoppedJob.FileLaneClaimId != nil {
		t.Fatalf("unexpected stoppedJob = %+v", stoppedJob)
	}
	if postStopComplete := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs/"+jobLow.Id.String()+"/complete", map[string]any{
		"prNumber": 99, "prUrl": "https://github.com/acme/core/pull/99", "prCommitSha": "1234567",
	}, cookieB); postStopComplete.Code != http.StatusConflict {
		t.Fatalf("complete after stop = %d, want 409", postStopComplete.Code)
	}

	// 15. Task reassigned before PR -> complete cancels job and returns 409 CONFLICT.
	t3Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/tasks", map[string]any{"title": "Reassign race"}, cookieA)
	var task3 api.TaskCard
	_ = json.NewDecoder(t3Rec.Body).Decode(&task3)
	jReassignRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs", map[string]any{
		"botMemberId": botID, "taskId": task3.Id.String(), "title": "Reassign race",
	}, cookieB)
	var jReassign api.AsyncAgentJob
	_ = json.NewDecoder(jReassignRec.Body).Decode(&jReassign)
	_ = doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs/"+jReassign.Id.String()+"/start", map[string]any{}, cookieB)
	// Reassign task3 to Bob before bot completes.
	_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/tasks/"+task3.Id.String(), map[string]any{"assigneeMemberId": bobMemberID}, cookieA)
	if reassignComp := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs/"+jReassign.Id.String()+"/complete", map[string]any{
		"prNumber": 100, "prUrl": "https://github.com/acme/core/pull/100", "prCommitSha": "abcdef1",
	}, cookieB); reassignComp.Code != http.StatusConflict {
		t.Fatalf("complete after task reassignment = %d, want 409", reassignComp.Code)
	}

	// 16. Hard file lane held by Bob blocks StartBotJob (409).
	_ = doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/file-lanes/lock", map[string]any{
		"branchName": "feat/bob-hard-lock",
		"paths":      []string{"src/billing/"},
	}, cookieB)
	jHardRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs", map[string]any{
		"botMemberId": botID, "title": "Touch billing", "targetPaths": []string{"src/billing/invoice.ts"},
	}, cookieB)
	var jHard api.AsyncAgentJob
	_ = json.NewDecoder(jHardRec.Body).Decode(&jHard)
	if hardStart := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs/"+jHard.Id.String()+"/start", map[string]any{}, cookieB); hardStart.Code != http.StatusConflict {
		t.Fatalf("start blocked by hard file lane = %d, want 409", hardStart.Code)
	}
	_ = doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs/"+jHard.Id.String()+"/stop", map[string]any{}, cookieB)

	// 17. Budget exceeded (429 BUDGET_EXCEEDED).
	_, _ = repo.InsertModelUsage(t.Context(), store.CreateModelUsageParams{
		TeamID: teamID, MemberID: botID, ModelName: "claude-sonnet-4", ProviderKind: "litellm_gateway", CostCents: 500,
	})
	if budgetRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs", map[string]any{
		"botMemberId": botID, "title": "Over budget",
	}, cookieB); budgetRec.Code != http.StatusTooManyRequests || !strings.Contains(budgetRec.Body.String(), "BUDGET_EXCEEDED") {
		t.Fatalf("over-budget create job = %d, want 429 BUDGET_EXCEEDED: %s", budgetRec.Code, budgetRec.Body.String())
	}

	// 18. Rule proposals: secret blocked (403 POLICY_BLOCKED), valid created (201), surfaced in Triage Inbox, decided by human maintainer (200), second decide (409).
	if secretProp := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/rule-proposals", map[string]any{
		"botMemberId": botID,
		"targetFile":  "CLAUDE.md",
		"summary":     "Use token sk-ant-secret123456 in tests",
	}, cookieB); secretProp.Code != http.StatusForbidden || !strings.Contains(secretProp.Body.String(), "POLICY_BLOCKED") {
		t.Fatalf("rule proposal with secret = %d, want 403 POLICY_BLOCKED: %s", secretProp.Code, secretProp.Body.String())
	}

	propRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/rule-proposals", map[string]any{
		"botMemberId": botID,
		"jobId":       jobUrgent.Id.String(),
		"targetFile":  "CLAUDE.md",
		"summary":     "Require idempotency key check on refund handlers",
		"diffSnippet": "+- Require idempotency key check on refund handlers",
		"rationale":   "Avoids duplicate refund race conditions.",
	}, cookieB)
	if propRec.Code != http.StatusCreated {
		t.Fatalf("POST /rule-proposals = %d: %s", propRec.Code, propRec.Body.String())
	}
	var prop api.RuleProposal
	_ = json.NewDecoder(propRec.Body).Decode(&prop)

	// Triage Inbox for Bob includes both the conflict snapshot (addressed to sponsor Bob) AND the pending rule proposal!
	triageBobRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/triage", nil, cookieB)
	if triageBobRec.Code != http.StatusOK {
		t.Fatalf("GET /triage = %d: %s", triageBobRec.Code, triageBobRec.Body.String())
	}
	var triageBob api.TriageInboxResponse
	_ = json.NewDecoder(triageBobRec.Body).Decode(&triageBob)
	var sawProposal, sawConflictSnap bool
	for _, item := range triageBob.Items {
		if item.Kind == api.TriageInboxItemKindRuleProposal && item.TargetId == prop.Id {
			sawProposal = true
			if item.CanApprove {
				t.Fatalf("Bob lacks /team/code ActionManage so rule_proposal.canApprove must be false")
			}
		}
		if item.Kind == api.TriageInboxItemKindSnapshot && item.TargetId == *conflictResp.Job.SnapshotId {
			sawConflictSnap = true
		}
	}
	if !sawProposal || !sawConflictSnap {
		t.Fatalf("Bob triage missing proposal=%v or conflictSnap=%v: %+v", sawProposal, sawConflictSnap, triageBob.Items)
	}

	// Bob lacks /team/code ActionManage -> decideRuleProposal returns 403.
	if bobDecide := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/rule-proposals/"+prop.Id.String()+"/decide", map[string]any{
		"decision": "accept",
	}, cookieB); bobDecide.Code != http.StatusForbidden {
		t.Fatalf("Bob decideRuleProposal = %d, want 403", bobDecide.Code)
	}

	// Owner Alice has /team/code ActionManage -> accepts proposal (200), second decide conflicts (409).
	aliceDecide := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/rule-proposals/"+prop.Id.String()+"/decide", map[string]any{
		"decision": "accept",
		"note":     "Merged into CLAUDE.md",
	}, cookieA)
	if aliceDecide.Code != http.StatusOK {
		t.Fatalf("Alice decideRuleProposal = %d: %s", aliceDecide.Code, aliceDecide.Body.String())
	}
	var decidedProp api.RuleProposal
	_ = json.NewDecoder(aliceDecide.Body).Decode(&decidedProp)
	if decidedProp.Status != api.RuleProposalStatusAccepted {
		t.Fatalf("decidedProp.Status = %s, want accepted", decidedProp.Status)
	}
	if secondDecide := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/rule-proposals/"+prop.Id.String()+"/decide", map[string]any{
		"decision": "reject",
	}, cookieA); secondDecide.Code != http.StatusConflict {
		t.Fatalf("second decideRuleProposal = %d, want 409", secondDecide.Code)
	}

	// 19. Delete idle bot succeeds (204).
	if delRec := doJSONRequest(t, handler, http.MethodDelete, "/api/v1/teams/"+teamID+"/bots/"+botID, nil, cookieA); delRec.Code != http.StatusNoContent {
		t.Fatalf("delete idle bot = %d, want 204: %s", delRec.Code, delRec.Body.String())
	}

	// 20. Git CreateBranch failure on startBotJob fails closed 503 SOURCE_UNAVAILABLE.
	b2Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bots", map[string]any{
		"displayName": "Git Check Bot", "slug": "git-check-bot",
	}, cookieA)
	var b2 api.TeamBotProfile
	_ = json.NewDecoder(b2Rec.Body).Decode(&b2)
	jGitRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs", map[string]any{
		"botMemberId": b2.MemberId.String(), "repoId": repoID, "title": "Git branch fail",
	}, cookieB)
	var jGit api.AsyncAgentJob
	_ = json.NewDecoder(jGitRec.Body).Decode(&jGit)
	gitAd.branchErr = http.ErrServerClosed
	if failStart := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs/"+jGit.Id.String()+"/start", map[string]any{
		"createBranch": true,
	}, cookieB); failStart.Code != http.StatusServiceUnavailable {
		t.Fatalf("startBotJob with git error = %d, want 503", failStart.Code)
	}
}

func TestSlice13Round1ReviewRegressions(t *testing.T) {
	t.Parallel()

	sealer, err := crypto.NewAESGCMSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	if err != nil {
		t.Fatalf("NewAESGCMSealer err = %v", err)
	}
	repo := newFakeRepo()
	now := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	aclEngine := acl.NewEngine(repo)
	srv := api.NewServer(api.ServerOptions{
		Domain:           "hymn.test",
		Version:          "0.3.0-test",
		Repo:             repo,
		ACLEngine:        aclEngine,
		Sealer:           sealer,
		GitAdapter:       &fakeGitAdapter{},
		RegistrationMode: config.RegistrationOpen,
		TrustedOrigins:   []string{"http://localhost:5173"},
		Now:              func() time.Time { return now },
	})
	handler := api.NewHTTPHandler(srv)

	regA := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "alice-r1@hymn.dev", "displayName": "Alice Owner", "password": "super-secret-password",
	})
	cookieA := sessionCookieFromRec(t, regA)
	regB := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "bob-r1@hymn.dev", "displayName": "Bob Dev", "password": "super-secret-password",
	})
	cookieB := sessionCookieFromRec(t, regB)

	teamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "R1-Team", "gitProvider": "github", "modelAuthMode": "litellm_gateway",
	}, cookieA)
	var team api.Team
	_ = json.NewDecoder(teamRec.Body).Decode(&team)
	teamID := team.Id.String()

	invRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/invites", map[string]int32{"maxUses": 2}, cookieA)
	var inv api.TeamInvite
	_ = json.NewDecoder(invRec.Body).Decode(&inv)
	joinRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/join", map[string]string{"code": inv.Code}, cookieB)
	var teamBob api.Team
	_ = json.NewDecoder(joinRec.Body).Decode(&teamBob)
	bobMemberID := teamBob.CurrentMemberId.String()

	for _, capKey := range []string{"team_bots", "file_lane_guard", "tree_acl", "access_resource_map"} {
		if rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+capKey, map[string]bool{"enabled": true}, cookieA); rec.Code != http.StatusOK {
			t.Fatalf("enable %s = %d", capKey, rec.Code)
		}
	}

	ovRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/acl/overview", nil, cookieA)
	var ov api.AclOverviewResponse
	_ = json.NewDecoder(ovRec.Body).Decode(&ov)
	var devRoleID, wsNodeID string
	for _, r := range ov.Roles {
		if r.Slug == "developer" {
			devRoleID = r.Id.String()
		}
	}
	for _, n := range ov.Nodes {
		if n.Path == "/team/workspaces" {
			wsNodeID = n.Id.String()
		}
	}
	if devRoleID == "" || wsNodeID == "" {
		t.Fatalf("missing devRoleID=%q or wsNodeID=%q", devRoleID, wsNodeID)
	}
	_ = doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/members/"+bobMemberID+"/roles", map[string]any{
		"roleIds": []string{devRoleID},
	}, cookieA)

	botARec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bots", map[string]any{
		"displayName": "Bot A", "slug": "bot-alpha", "monthlyBudgetCents": 100,
	}, cookieA)
	var botA api.TeamBotProfile
	_ = json.NewDecoder(botARec.Body).Decode(&botA)
	botBRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bots", map[string]any{
		"displayName": "Bot B", "slug": "bot-beta", "monthlyBudgetCents": 100,
	}, cookieA)
	var botB api.TeamBotProfile
	_ = json.NewDecoder(botBRec.Body).Decode(&botB)

	// Finding 1: Rule proposals reject CLI secret flags & generic KEY=VAL, allow ${VAR} placeholders.
	for _, tc := range []map[string]any{
		{"targetFile": "CLAUDE.md", "summary": "Pass --api-key=rawsecret1234 in script"},
		{"targetFile": "CLAUDE.md", "summary": "Clean summary", "diffSnippet": "+cmd --password supersecret"},
		{"targetFile": "CLAUDE.md", "summary": "Clean summary", "rationale": "Uses API_KEY=rawsecret999"},
		{"targetFile": "CLAUDE.md", "summary": "Header", "diffSnippet": `+curl -H "Authorization: Basic dXNlcjpwYXNz"`},
		{"targetFile": "CLAUDE.md", "summary": "Unified diff key", "diffSnippet": "+OPENAI_API_KEY=rawsecret1234"},
		{"targetFile": "CLAUDE.md", "summary": "Unified diff key hyphen", "diffSnippet": "+-DB_PASSWORD=supersecret"},
		{"targetFile": "CLAUDE.md", "summary": "Unified diff flag", "diffSnippet": "+--api-key=rawsecret1234"},
		{"targetFile": "CLAUDE.md", "summary": "Unified diff header", "diffSnippet": `+-H "Authorization: Basic dXNlcjpwYXNz"`},
		{"targetFile": "CLAUDE.md", "summary": "Multiline diff", "diffSnippet": "--- a/CLAUDE.md\n+++ b/CLAUDE.md\n@@ -1 +1,2 @@\n+API_KEY=rawsecret1234"},
	} {
		rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/rule-proposals", tc, cookieB)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "POLICY_BLOCKED") {
			t.Fatalf("rule proposal %+v = %d, want 403 POLICY_BLOCKED: %s", tc, rec.Code, rec.Body.String())
		}
	}
	if okProp := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/rule-proposals", map[string]any{
		"botMemberId": botA.MemberId.String(),
		"targetFile":  "CLAUDE.md",
		"summary":     "Use --api-key=${API_KEY} placeholder only",
	}, cookieB); okProp.Code != http.StatusCreated {
		t.Fatalf("placeholder rule proposal = %d, want 201: %s", okProp.Code, okProp.Body.String())
	}

	// Finding 2: Glob patterns and parent directories blocked in CreateBotJob & CompleteBotJob; globs rejected in touchedPaths.
	for _, bypass := range []string{"CLAUDE.*", "[C]LAUDE.md", "*.md", ".github/**", ".github", ".[s]killshare/a"} {
		rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs", map[string]any{
			"botMemberId": botA.MemberId.String(), "title": "Bypass " + bypass, "targetPaths": []string{bypass},
		}, cookieB)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "POLICY_BLOCKED") {
			t.Fatalf("targetPath %q = %d, want 403 POLICY_BLOCKED: %s", bypass, rec.Code, rec.Body.String())
		}
	}

	job1Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs", map[string]any{
		"botMemberId": botA.MemberId.String(), "title": "Safe job 1", "targetPaths": []string{"src/app.go"},
	}, cookieB)
	if job1Rec.Code != http.StatusCreated {
		t.Fatalf("create job1 = %d: %s", job1Rec.Code, job1Rec.Body.String())
	}
	var job1 api.AsyncAgentJob
	_ = json.NewDecoder(job1Rec.Body).Decode(&job1)

	// Finding 4: Deleting Bot A while Bot B has queued job2 depending on non-pr_opened job1 returns 409 CONFLICT.
	job2Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs", map[string]any{
		"botMemberId": botB.MemberId.String(), "title": "Dependent job 2", "dependsOnJobId": job1.Id.String(),
	}, cookieB)
	if job2Rec.Code != http.StatusCreated {
		t.Fatalf("create job2 = %d: %s", job2Rec.Code, job2Rec.Body.String())
	}
	var job2 api.AsyncAgentJob
	_ = json.NewDecoder(job2Rec.Body).Decode(&job2)

	if delBlocked := doJSONRequest(t, handler, http.MethodDelete, "/api/v1/teams/"+teamID+"/bots/"+botA.MemberId.String(), nil, cookieA); delBlocked.Code != http.StatusConflict {
		t.Fatalf("delete Bot A with dependent job2 = %d, want 409: %s", delBlocked.Code, delBlocked.Body.String())
	}
	// Stop job2 -> now Bot A can be deleted when idle, OR stop job1 first & test start fails on job2.
	_ = doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs/"+job1.Id.String()+"/stop", map[string]any{}, cookieB)
	if delStillBlocked := doJSONRequest(t, handler, http.MethodDelete, "/api/v1/teams/"+teamID+"/bots/"+botA.MemberId.String(), nil, cookieA); delStillBlocked.Code != http.StatusConflict {
		t.Fatalf("delete Bot A with cancelled job1 still depended on by queued job2 = %d, want 409", delStillBlocked.Code)
	}
	// Job2 still blocked because dependency was not erased.
	if startDep := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs/"+job2.Id.String()+"/start", map[string]any{}, cookieB); startDep.Code != http.StatusConflict {
		t.Fatalf("start job2 after cancelled dependency = %d, want 409", startDep.Code)
	}
	_ = doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs/"+job2.Id.String()+"/stop", map[string]any{}, cookieB)
	if delUnblocked := doJSONRequest(t, handler, http.MethodDelete, "/api/v1/teams/"+teamID+"/bots/"+botA.MemberId.String(), nil, cookieA); delUnblocked.Code != http.StatusNoContent {
		t.Fatalf("delete Bot A after dependent job2 stopped = %d, want 204: %s", delUnblocked.Code, delUnblocked.Body.String())
	}

	// Findings 2 & 3 on CompleteBotJob: glob touchedPaths rejected (400), parent dir .github blocked (403), alternative IPv4 / multi-dot PR URL rejected (400) without releasing claim.
	jobBRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs", map[string]any{
		"botMemberId": botB.MemberId.String(), "title": "Bot B work", "targetPaths": []string{"src/worker.go"},
	}, cookieB)
	var jobB api.AsyncAgentJob
	_ = json.NewDecoder(jobBRec.Body).Decode(&jobB)
	startBRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs/"+jobB.Id.String()+"/start", map[string]any{}, cookieB)
	if startBRec.Code != http.StatusOK {
		t.Fatalf("start jobB = %d: %s", startBRec.Code, startBRec.Body.String())
	}
	if globTouched := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs/"+jobB.Id.String()+"/complete", map[string]any{
		"touchedPaths": []string{"src/*.go"},
		"prNumber":     1, "prUrl": "https://github.com/acme/core/pull/1", "prCommitSha": "abcdef1",
	}, cookieB); globTouched.Code != http.StatusBadRequest {
		t.Fatalf("complete with glob touchedPaths = %d, want 400: %s", globTouched.Code, globTouched.Body.String())
	}
	for _, badPR := range []string{"https://localhost../pull/1", "https://127.0.0.1../pull/1", "https://0x7f000001/pull/1", "https://2130706433/pull/1", "https://0177.0.0.1/pull/1", "https://127.1/pull/1"} {
		badPRRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs/"+jobB.Id.String()+"/complete", map[string]any{
			"touchedPaths": []string{"src/worker.go"},
			"prNumber":     1, "prUrl": badPR, "prCommitSha": "abcdef1",
		}, cookieB)
		if badPRRec.Code != http.StatusBadRequest {
			t.Fatalf("complete with unsafe PR URL %q = %d, want 400: %s", badPR, badPRRec.Code, badPRRec.Body.String())
		}
	}
	// Verify file lane claim is still active after rejected PR receipts.
	lanesCheck := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/file-lanes", nil, cookieA)
	if !strings.Contains(lanesCheck.Body.String(), "src/worker.go") {
		t.Fatalf("lane claim should remain active after rejected PR receipt: %s", lanesCheck.Body.String())
	}

	// Finding 6: Conflict handoff while workspace_snapshot_handoff is disabled must NOT emit snapshot in GET /triage;
	// and when workspace_snapshot_handoff is enabled but /team/workspaces is denied, GET /triage must still omit snapshot!
	conflictBRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs/"+jobB.Id.String()+"/complete", map[string]any{
		"hasConflict": true, "conflictDetail": "Conflict in src/worker.go",
	}, cookieB)
	if conflictBRec.Code != http.StatusOK {
		t.Fatalf("conflict complete jobB = %d: %s", conflictBRec.Code, conflictBRec.Body.String())
	}
	triageNoCapRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/triage", nil, cookieB)
	var triageNoCap api.TriageInboxResponse
	_ = json.NewDecoder(triageNoCapRec.Body).Decode(&triageNoCap)
	for _, it := range triageNoCap.Items {
		if it.Kind == api.TriageInboxItemKindSnapshot {
			t.Fatalf("GET /triage leaked snapshot while workspace_snapshot_handoff disabled: %+v", it)
		}
	}
	// Enable workspace_snapshot_handoff, deny /team/workspaces for Bob -> still no snapshot for Bob, while rule_proposal still appears!
	_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/workspace_snapshot_handoff", map[string]bool{"enabled": true}, cookieA)
	if denyRec := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]any{
		"nodeId": wsNodeID, "subjectType": "member", "memberId": bobMemberID, "permission": "deny",
	}, cookieA); denyRec.Code != http.StatusOK {
		t.Fatalf("PUT /acl/entries deny = %d: %s", denyRec.Code, denyRec.Body.String())
	}
	triageDeniedWSRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/triage", nil, cookieB)
	var triageDeniedWS api.TriageInboxResponse
	_ = json.NewDecoder(triageDeniedWSRec.Body).Decode(&triageDeniedWS)
	var sawRuleProp bool
	for _, it := range triageDeniedWS.Items {
		if it.Kind == api.TriageInboxItemKindSnapshot {
			t.Fatalf("GET /triage leaked snapshot when /team/workspaces denied: %+v", it)
		}
		if it.Kind == api.TriageInboxItemKindRuleProposal {
			sawRuleProp = true
		}
	}
	if !sawRuleProp {
		t.Fatalf("expected rule_proposal in Bob's triage")
	}

	// Finding 5: StartBotJob enforces monthlyBudgetCents (429 BUDGET_EXCEEDED) & repo CreateAsyncAgentJob enforces paused status.
	queuedBudgetRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs", map[string]any{
		"botMemberId": botB.MemberId.String(), "title": "Queued before budget exhausted",
	}, cookieB)
	if queuedBudgetRec.Code != http.StatusCreated {
		t.Fatalf("create queuedBudget = %d: %s", queuedBudgetRec.Code, queuedBudgetRec.Body.String())
	}
	var queuedBudget api.AsyncAgentJob
	_ = json.NewDecoder(queuedBudgetRec.Body).Decode(&queuedBudget)

	_, _ = repo.InsertModelUsage(t.Context(), store.CreateModelUsageParams{
		TeamID: teamID, MemberID: botB.MemberId.String(), ModelName: "claude-sonnet-4", ProviderKind: "litellm_gateway", CostCents: 100,
	})
	if overBudgetStart := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs/"+queuedBudget.Id.String()+"/start", map[string]any{}, cookieB); overBudgetStart.Code != http.StatusTooManyRequests || !strings.Contains(overBudgetStart.Body.String(), "BUDGET_EXCEEDED") {
		t.Fatalf("start over-budget job = %d, want 429 BUDGET_EXCEEDED: %s", overBudgetStart.Code, overBudgetStart.Body.String())
	}
	// Pause Bot B and verify repo CreateAsyncAgentJob fails closed even if called directly.
	_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/bots/"+botB.MemberId.String(), map[string]any{"status": "paused"}, cookieA)
	if _, err := repo.CreateAsyncAgentJob(t.Context(), store.CreateAsyncAgentJobParams{
		TeamID: teamID, BotMemberID: botB.MemberId.String(), SponsorMemberID: bobMemberID, Title: "Direct race", Priority: "normal",
	}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("direct CreateAsyncAgentJob on paused bot err = %v, want ErrConflict", err)
	}
}
