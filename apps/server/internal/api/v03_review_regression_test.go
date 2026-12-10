package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/api"
	"github.com/hymn-dev/hymn/apps/server/internal/crypto"
	"github.com/hymn-dev/hymn/apps/server/internal/gitadapter"
	"github.com/hymn-dev/hymn/apps/server/internal/platform/config"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/sshproxy"
)

func TestV03SecurityHardeningRegressions(t *testing.T) {
	t.Parallel()

	sealer, err := crypto.NewAESGCMSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	if err != nil {
		t.Fatalf("NewAESGCMSealer err = %v", err)
	}
	repo := newFakeRepo()
	gitAd := &fakeGitAdapter{headSHA: "cafebabe1234", changedFiles: []string{"apps/server/internal/api/server.go"}}
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)

	srv := api.NewServer(api.ServerOptions{
		Domain:           "hymn.test",
		Version:          "0.3.0",
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		Sealer:           sealer,
		GitAdapter:       gitAd,
		RegistrationMode: config.RegistrationOpen,
		TrustedOrigins:   []string{"http://localhost:5173"},
		Now:              func() time.Time { return now },
	})
	handler := api.NewHTTPHandler(srv)

	// Register Alice (owner) and Bob (member).
	regA := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "alice-v03@hymn.test", "displayName": "Alice", "password": "password123",
	})
	cookieA := sessionCookieFromRec(t, regA)
	regB := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "bob-v03@hymn.test", "displayName": "Bob", "password": "password123",
	})
	cookieB := sessionCookieFromRec(t, regB)

	teamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "V03 Hardening", "gitProvider": "github", "modelAuthMode": "byos",
	}, cookieA)
	var team api.Team
	_ = json.NewDecoder(teamRec.Body).Decode(&team)
	teamID := team.Id.String()

	invRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/invites", map[string]int32{"maxUses": 4}, cookieA)
	var inv api.TeamInvite
	_ = json.NewDecoder(invRec.Body).Decode(&inv)
	_ = doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/join", map[string]string{"code": inv.Code}, cookieB)

	repoRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/repos", map[string]any{
		"name":          "acme/core",
		"owner":         "acme",
		"repoName":      "core",
		"remoteUrl":     "https://github.com/acme/core.git",
		"defaultBranch": "main",
		"accessToken":   "ghp_secret123456",
	}, cookieA)
	var gitRepo api.GitRepository
	_ = json.NewDecoder(repoRec.Body).Decode(&gitRepo)
	repoID := gitRepo.Id.String()

	for _, capKey := range []string{
		"pipeline_track",
		"doc_check",
		"trust_proof_card",
		"release_gate_rollback",
		"shareable_review_link",
		"team_bots",
		"tree_acl",
	} {
		if rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+capKey, map[string]bool{"enabled": true}, cookieA); rec.Code != http.StatusOK {
			t.Fatalf("enable %s = %d: %s", capKey, rec.Code, rec.Body.String())
		}
	}

	// 1. Doc Check bypass regression: omitting repoId or requesting enforcement="warn" cannot bypass repo-scoped blocking rule.
	if ruleRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/doc-check/rules", map[string]any{
		"repoId":           repoID,
		"name":             "API OpenAPI Rule",
		"sourceGlob":       "apps/server/internal/api/**",
		"requiredDocGlobs": []string{"contracts/openapi.yaml"},
		"enforcement":      "block",
		"enabled":          true,
	}, cookieA); ruleRec.Code != http.StatusCreated {
		t.Fatalf("create blocking doc rule = %d: %s", ruleRec.Code, ruleRec.Body.String())
	}

	topicRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics", map[string]any{
		"repoId": repoID, "title": "Doc Gate Hardening", "baseBranch": "main",
	}, cookieA)
	var topic api.ArenaTopicSummary
	_ = json.NewDecoder(topicRec.Body).Decode(&topic)

	candRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+topic.Id.String()+"/candidates", map[string]any{
		"label": "Candidate A", "branchName": "feat/doc-gate-bypass",
	}, cookieA)
	var cand api.ArenaCandidate
	_ = json.NewDecoder(candRec.Body).Decode(&cand)

	// Attempt bypass 1: omit repoId and send empty changedFiles -> saves repo_id=NULL passed result.
	if bypassRun := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/doc-check/run", map[string]any{
		"branchName":   "feat/doc-gate-bypass",
		"commitSha":    "cafebabe1234",
		"enforcement":  "warn",
		"changedFiles": []string{},
		"docs":         []any{},
	}, cookieA); bypassRun.Code != http.StatusOK {
		t.Fatalf("bypass run = %d: %s", bypassRun.Code, bypassRun.Body.String())
	}
	if adoptBlocked := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+topic.Id.String()+"/adopt", map[string]any{
		"candidateId": cand.Id.String(),
	}, cookieA); adoptBlocked.Code != http.StatusConflict || !strings.Contains(adoptBlocked.Body.String(), "DOC_CHECK_FAILED") {
		t.Fatalf("adopt MUST reject repo_id=NULL doc-check result, got %d: %s", adoptBlocked.Code, adoptBlocked.Body.String())
	}

	// Attempt bypass 2: pass repoId + enforcement="warn" while missing required doc update -> must still fail because rule is block!
	warnRun := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/doc-check/run", map[string]any{
		"repoId":       repoID,
		"branchName":   "feat/doc-gate-bypass",
		"commitSha":    "cafebabe1234",
		"enforcement":  "warn",
		"changedFiles": []string{"apps/server/internal/api/server.go"},
	}, cookieA)
	var warnRes api.DocCheckResult
	_ = json.NewDecoder(warnRun.Body).Decode(&warnRes)
	if warnRes.Status != api.DocCheckStatusFailed {
		t.Fatalf("blocking rule downgraded to warn: got status=%s", warnRes.Status)
	}

	// 2. Trust Proof Card: javascript: URL rejected 400; member denied on /team/delivery gets 403 when passing pipelineRunId.
	pRunRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines", map[string]any{
		"repoId": repoID, "branchName": "feat/proof-acl", "commitSha": "cafebabe1234",
	}, cookieA)
	var pRun api.PipelineRun
	_ = json.NewDecoder(pRunRec.Body).Decode(&pRun)

	if badURLCard := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/proof-cards", map[string]any{
		"branchName":    "feat/proof-acl",
		"builderEngine": "claude_code",
		"visualContractSummary": map[string]any{
			"previewUrl": "javascript:alert(1)",
		},
	}, cookieA); badURLCard.Code != http.StatusBadRequest {
		t.Fatalf("javascript: previewUrl in proof card = %d, want 400", badURLCard.Code)
	}

	// Configure Bob with /team/code write + /team/delivery deny.
	ovRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/acl/overview", nil, cookieA)
	var ov api.AclOverviewResponse
	_ = json.NewDecoder(ovRec.Body).Decode(&ov)
	var bobMemberID, codeNodeID, deliveryNodeID, adminRoleID string
	for _, m := range ov.Members {
		if m.DisplayName == "Bob" {
			bobMemberID = m.Id.String()
		}
	}
	for _, n := range ov.Nodes {
		if n.Path == "/team/code" {
			codeNodeID = n.Id.String()
		}
		if n.Path == "/team/delivery" {
			deliveryNodeID = n.Id.String()
		}
	}
	for _, r := range ov.Roles {
		if r.Slug == "admin" {
			adminRoleID = r.Id.String()
		}
	}
	_ = doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]any{
		"subjectType": "member", "memberId": bobMemberID, "nodeId": codeNodeID, "permission": "use",
	}, cookieA)
	_ = doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]any{
		"subjectType": "member", "memberId": bobMemberID, "nodeId": deliveryNodeID, "permission": "deny",
	}, cookieA)

	if crossDomainCard := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/proof-cards", map[string]any{
		"pipelineRunId": pRun.Id.String(),
		"branchName":    "feat/proof-acl",
		"builderEngine": "claude_code",
	}, cookieB); crossDomainCard.Code != http.StatusForbidden {
		t.Fatalf("Bob (denied /team/delivery) passing pipelineRunId to POST /proof-cards = %d, want 403", crossDomainCard.Code)
	}

	// 3. Team Bot: creating a bot with Admin role must be rejected 403.
	if adminRoleID != "" {
		if botAdminRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bots", map[string]any{
			"displayName": "Escalated Bot",
			"slug":        "escalated-bot",
			"roleIds":     []string{adminRoleID},
		}, cookieA); botAdminRec.Code != http.StatusForbidden {
			t.Fatalf("create bot with admin role = %d, want 403: %s", botAdminRec.Code, botAdminRec.Body.String())
		}
	}

	// 4. Release Gate: mismatched commitSha rejected 400; non-owner requester CAN reject own waiting release; second auto-rollback onto rolled_back rejected 409.
	if mismatchRel := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases", map[string]any{
		"repoId":             repoID,
		"pipelineRunId":      pRun.Id.String(),
		"targetEnvironment":  "prod",
		"versionTag":         "v1.0.0",
		"commitSha":          "00001111",
		"branchName":         "feat/proof-acl",
		"imageOrArtifactRef": "ghcr.io/acme/app:v1.0.0",
	}, cookieA); mismatchRel.Code != http.StatusBadRequest {
		t.Fatalf("mismatched commitSha on CreateRelease = %d, want 400", mismatchRel.Code)
	}

	// Give Bob /team/delivery manage so he can create & withdraw (reject) his own waiting release, while still blocked from self-approving.
	_ = doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]any{
		"subjectType": "member", "memberId": bobMemberID, "nodeId": deliveryNodeID, "permission": "manage",
	}, cookieA)
	bobRelRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases", map[string]any{
		"repoId":             repoID,
		"targetEnvironment":  "staging",
		"versionTag":         "v0.9.0",
		"commitSha":          "cafebabe1234",
		"branchName":         "main",
		"imageOrArtifactRef": "ghcr.io/acme/app:v0.9.0",
	}, cookieB)
	var bobRel api.ReleaseRecord
	_ = json.NewDecoder(bobRelRec.Body).Decode(&bobRel)
	if selfApprove := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases/"+bobRel.Id.String()+"/decide", map[string]any{
		"decision": "approve",
	}, cookieB); selfApprove.Code != http.StatusForbidden {
		t.Fatalf("non-owner self-approve = %d, want 403", selfApprove.Code)
	}
	if selfReject := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases/"+bobRel.Id.String()+"/decide", map[string]any{
		"decision": "reject",
		"note":     "Withdrawing mistaken release",
	}, cookieB); selfReject.Code != http.StatusOK {
		t.Fatalf("non-owner self-reject = %d, want 200: %s", selfReject.Code, selfReject.Body.String())
	}

	// Release v1 -> Release v2 -> Rollback v2 (creates v3 restoring v1) -> auto-rollback v3 MUST be rejected 409 (won't re-deploy broken v2); rolling back superseded v1 MUST also be rejected 409.
	r1Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases", map[string]any{
		"targetEnvironment": "prod", "versionTag": "v1.0.0", "commitSha": "1111111", "imageOrArtifactRef": "ghcr.io/acme/app:v1",
	}, cookieA)
	var r1 api.ReleaseRecord
	_ = json.NewDecoder(r1Rec.Body).Decode(&r1)
	_ = doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases/"+r1.Id.String()+"/decide", map[string]any{"decision": "approve"}, cookieA)

	r2Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases", map[string]any{
		"targetEnvironment": "prod", "versionTag": "v2.0.0", "commitSha": "2222222", "imageOrArtifactRef": "ghcr.io/acme/app:v2",
	}, cookieA)
	var r2 api.ReleaseRecord
	_ = json.NewDecoder(r2Rec.Body).Decode(&r2)
	_ = doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases/"+r2.Id.String()+"/decide", map[string]any{"decision": "approve"}, cookieA)

	// Cannot roll back superseded r1 while r2 is active.
	if rbOld := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases/"+r1.Id.String()+"/rollback", map[string]any{"reason": "stale"}, cookieA); rbOld.Code != http.StatusConflict {
		t.Fatalf("rollback superseded release r1 = %d, want 409", rbOld.Code)
	}
	rb2Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases/"+r2.Id.String()+"/rollback", map[string]any{"reason": "bug in v2"}, cookieA)
	if rb2Rec.Code != http.StatusOK {
		t.Fatalf("rollback r2 = %d: %s", rb2Rec.Code, rb2Rec.Body.String())
	}
	var rb2 api.RollbackReleaseResponse
	_ = json.NewDecoder(rb2Rec.Body).Decode(&rb2)
	// Auto-rolling back restored r3 must NOT re-deploy broken r2.
	if rb3Auto := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases/"+rb2.Restored.Id.String()+"/rollback", map[string]any{"reason": "accidental"}, cookieA); rb3Auto.Code != http.StatusConflict {
		t.Fatalf("auto-rollback onto rolled_back r2 = %d, want 409", rb3Auto.Code)
	}

	// 5. Public review link: concurrent wrong-code burst enforces 5-attempt lockout atomically.
	shareRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+topic.Id.String()+"/share-links", map[string]any{
		"label": "Concurrency Lockout Test", "allowPins": true, "allowVotes": true, "expiresInHours": 24,
	}, cookieA)
	var shareCreated api.CreateArenaShareLinkResponse
	_ = json.NewDecoder(shareRec.Body).Decode(&shareCreated)
	wrongCode := "9999"
	if shareCreated.AccessCode == wrongCode {
		wrongCode = "9998"
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	statusCounts := map[int]int{}
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/public/review/"+shareCreated.ShareToken+"/verify", map[string]any{
				"guestName":  "Attacker",
				"accessCode": wrongCode,
			})
			mu.Lock()
			statusCounts[rec.Code]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	if statusCounts[http.StatusForbidden] != 4 || statusCounts[http.StatusTooManyRequests] != 6 {
		t.Fatalf("concurrent wrong-code burst = %v, want 4x403 and 6x429", statusCounts)
	}
	// After lockout, even the valid access code must be rejected with 429.
	if lockedRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/public/review/"+shareCreated.ShareToken+"/verify", map[string]any{
		"guestName":  "Late Guest",
		"accessCode": shareCreated.AccessCode,
	}); lockedRec.Code != http.StatusTooManyRequests {
		t.Fatalf("valid code after lockout = %d, want 429", lockedRec.Code)
	}
}

type fakeRemovedGitAdapter struct {
	*fakeGitAdapter
	removedFiles []string
	lastBaseRef  string
}

func (f *fakeRemovedGitAdapter) ListChangedAndRemovedFiles(_ context.Context, _ gitadapter.Repository, _, baseBranch, _ string) ([]string, []string, error) {
	f.lastBaseRef = baseBranch
	return append([]string(nil), f.changedFiles...), append([]string(nil), f.removedFiles...), nil
}

func TestV03CodexAuditImprovementsRegressions(t *testing.T) {
	t.Parallel()

	sealer, err := crypto.NewAESGCMSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	if err != nil {
		t.Fatalf("NewAESGCMSealer err = %v", err)
	}
	repo := newFakeRepo()
	gitAd := &fakeRemovedGitAdapter{
		fakeGitAdapter: &fakeGitAdapter{
			headSHA:      "deadbeef4321",
			changedFiles: []string{"apps/web/src/app/[id]/page.tsx", "docs/api/spec.md"},
		},
		removedFiles: []string{"docs/api/spec.md"},
	}

	var clockMu sync.Mutex
	curNow := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	nowFn := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return curNow
	}
	advanceTime := func(d time.Duration) {
		clockMu.Lock()
		curNow = curNow.Add(d)
		clockMu.Unlock()
	}

	srv := api.NewServer(api.ServerOptions{
		Domain:           "hymn.test",
		Version:          "0.3.0",
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		Sealer:           sealer,
		GitAdapter:       gitAd,
		RegistrationMode: config.RegistrationOpen,
		TrustedOrigins:   []string{"http://localhost:5173"},
		Now:              nowFn,
	})
	handler := api.NewHTTPHandler(srv)

	regA := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "alice-v03-reg@hymn.test", "displayName": "Alice", "password": "password123",
	})
	cookieA := sessionCookieFromRec(t, regA)
	regB := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "bob-v03-reg@hymn.test", "displayName": "Bob", "password": "password123",
	})
	cookieB := sessionCookieFromRec(t, regB)

	teamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "Codex Regressions", "gitProvider": "github", "modelAuthMode": "byos",
	}, cookieA)
	var team api.Team
	_ = json.NewDecoder(teamRec.Body).Decode(&team)
	teamID := team.Id.String()

	invRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/invites", map[string]int32{"maxUses": 4}, cookieA)
	var inv api.TeamInvite
	_ = json.NewDecoder(invRec.Body).Decode(&inv)
	joinRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/join", map[string]string{"code": inv.Code}, cookieB)
	var teamBob api.Team
	_ = json.NewDecoder(joinRec.Body).Decode(&teamBob)
	bobMemberID := teamBob.CurrentMemberId.String()

	repoRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/repos", map[string]any{
		"name":          "acme/web",
		"owner":         "acme",
		"repoName":      "web",
		"remoteUrl":     "https://github.com/acme/web.git",
		"defaultBranch": "main",
		"accessToken":   "ghp_secret123456",
	}, cookieA)
	var gitRepo api.GitRepository
	_ = json.NewDecoder(repoRec.Body).Decode(&gitRepo)
	repoID := gitRepo.Id.String()

	// Create task while simple_task_board is enabled (default), then toggle capabilities.
	taskRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/tasks", map[string]any{
		"title": "Regression Task",
	}, cookieA)
	var task api.TaskCard
	_ = json.NewDecoder(taskRec.Body).Decode(&task)
	taskID := task.Id.String()

	for _, capKey := range []string{
		"pipeline_track",
		"doc_check",
		"release_gate_rollback",
		"shareable_review_link",
		"bug_floating_ball",
		"bug_to_ai_fix",
		"team_bots",
		"tree_acl",
	} {
		if rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+capKey, map[string]bool{"enabled": true}, cookieA); rec.Code != http.StatusOK {
			t.Fatalf("enable %s = %d: %s", capKey, rec.Code, rec.Body.String())
		}
	}

	// Lookup ACL nodes and preset role for Bot + Bob permissions.
	ovRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/acl/overview", nil, cookieA)
	var ov api.AclOverviewResponse
	_ = json.NewDecoder(ovRec.Body).Decode(&ov)
	var codeNodeID, qaNodeID, tasksNodeID, devRoleID string
	for _, n := range ov.Nodes {
		switch n.Path {
		case "/team/code":
			codeNodeID = n.Id.String()
		case "/team/qa":
			qaNodeID = n.Id.String()
		case "/team/tasks":
			tasksNodeID = n.Id.String()
		}
	}
	for _, r := range ov.Roles {
		if r.Slug == "developer" {
			devRoleID = r.Id.String()
		}
	}

	// 1. Doc check accepts bracketed paths (`[id]`), honors baseBranch, refuses deleted docs, and invalidates stale passes on new/updated rules.
	if ruleRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/doc-check/rules", map[string]any{
		"repoId":           repoID,
		"name":             "Next Dynamic Route Docs",
		"sourceGlob":       "apps/web/src/app/**",
		"requiredDocGlobs": []string{"docs/api/**"},
		"enforcement":      "block",
		"enabled":          true,
	}, cookieA); ruleRec.Code != http.StatusCreated {
		t.Fatalf("create rule = %d: %s", ruleRec.Code, ruleRec.Body.String())
	}
	delDocRun := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/doc-check/run", map[string]any{
		"repoId":     repoID,
		"branchName": "feat/dynamic-route",
		"baseBranch": "release/v0.3",
		"commitSha":  "deadbeef4321",
	}, cookieA)
	if delDocRun.Code != http.StatusOK {
		t.Fatalf("runDocCheck with removed doc = %d: %s", delDocRun.Code, delDocRun.Body.String())
	}
	if gitAd.lastBaseRef != "release/v0.3" {
		t.Fatalf("expected baseBranch release/v0.3 forwarded to ListChangedAndRemovedFiles, got %q", gitAd.lastBaseRef)
	}
	var delDocRes api.DocCheckResult
	_ = json.NewDecoder(delDocRun.Body).Decode(&delDocRes)
	if delDocRes.Status != api.DocCheckStatusFailed || len(delDocRes.MissingDocUpdates) == 0 {
		t.Fatalf("deleted doc file must NOT satisfy docUpdated: %+v", delDocRes)
	}

	// Next, succeed cleanly with changed non-deleted doc file & bracketed path.
	gitAd.removedFiles = nil
	okDocRun := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/doc-check/run", map[string]any{
		"repoId":       repoID,
		"branchName":   "feat/dynamic-route",
		"baseBranch":   "release/v0.3",
		"commitSha":    "deadbeef4321",
		"changedFiles": []string{"apps/web/src/app/[id]/page.tsx", "docs/api/spec.md"},
	}, cookieA)
	if okDocRun.Code != http.StatusOK {
		t.Fatalf("runDocCheck with bracket path = %d: %s", okDocRun.Code, okDocRun.Body.String())
	}
	var okDocRes api.DocCheckResult
	_ = json.NewDecoder(okDocRun.Body).Decode(&okDocRes)
	if okDocRes.Status != api.DocCheckStatusPassed {
		t.Fatalf("expected passed doc check with bracket path, got %+v", okDocRes)
	}

	// Create Arena topic & candidate for feat/dynamic-route.
	topicRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics", map[string]any{
		"repoId": repoID, "title": "Dynamic Route Topic", "baseBranch": "main",
	}, cookieA)
	var topic api.ArenaTopicSummary
	_ = json.NewDecoder(topicRec.Body).Decode(&topic)
	candRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+topic.Id.String()+"/candidates", map[string]any{
		"label": "Candidate Route", "branchName": "feat/dynamic-route",
	}, cookieA)
	var cand api.ArenaCandidate
	_ = json.NewDecoder(candRec.Body).Decode(&cand)

	// Add a new enabled blocking rule AFTER the check -> AdoptArenaCandidate must reject with 409 DOC_CHECK_FAILED!
	advanceTime(2 * time.Minute)
	if rule2Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/doc-check/rules", map[string]any{
		"repoId":           repoID,
		"name":             "Architecture ADR Rule",
		"sourceGlob":       "apps/web/**",
		"requiredDocGlobs": []string{"docs/adr/**"},
		"enforcement":      "block",
		"enabled":          true,
	}, cookieA); rule2Rec.Code != http.StatusCreated {
		t.Fatalf("create second blocking rule = %d: %s", rule2Rec.Code, rule2Rec.Body.String())
	}
	if adoptStale := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+topic.Id.String()+"/adopt", map[string]any{
		"candidateId": cand.Id.String(),
	}, cookieA); adoptStale.Code != http.StatusConflict || !strings.Contains(adoptStale.Body.String(), "DOC_CHECK_FAILED") {
		t.Fatalf("adopt with rule created after doc check = %d: %s, want 409 DOC_CHECK_FAILED", adoptStale.Code, adoptStale.Body.String())
	}

	// 2. Public review artifact scrubs secrets inside openapiDiffJson, perfMetricsJson, sampleResponseJson.
	const leakedArtSecret = "sk-live-artifact-secret-7777"
	artRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/candidates/"+cand.Id.String()+"/artifacts", map[string]any{
		"artifactType":       "api",
		"status":             "ready",
		"openapiDiffJson":    `{"header":"Authorization: Bearer ` + leakedArtSecret + `"}`,
		"perfMetricsJson":    `{"api_key":"` + leakedArtSecret + `","p95Ms":42}`,
		"sampleResponseJson": `{"token":"` + leakedArtSecret + `","ok":true}`,
	}, cookieA)
	if artRec.Code != http.StatusCreated {
		t.Fatalf("create api artifact = %d: %s", artRec.Code, artRec.Body.String())
	}
	shareRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+topic.Id.String()+"/share-links", map[string]any{
		"label": "Scrub Check", "allowPins": true, "allowVotes": true, "expiresInHours": 24,
	}, cookieA)
	var shareCreated api.CreateArenaShareLinkResponse
	_ = json.NewDecoder(shareRec.Body).Decode(&shareCreated)
	verifyRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/public/review/"+shareCreated.ShareToken+"/verify", map[string]any{
		"guestName": "Guest Reviewer", "accessCode": shareCreated.AccessCode,
	})
	var verifyResp api.VerifyPublicReviewResponse
	_ = json.NewDecoder(verifyRec.Body).Decode(&verifyResp)

	guestReq, _ := http.NewRequest(http.MethodGet, "/api/v1/public/review/"+shareCreated.ShareToken, nil)
	guestReq.Header.Set("Authorization", "Bearer "+verifyResp.GuestToken)
	guestRec := httptest.NewRecorder()
	handler.ServeHTTP(guestRec, guestReq)
	if guestRec.Code != http.StatusOK {
		t.Fatalf("GET /public/review = %d: %s", guestRec.Code, guestRec.Body.String())
	}
	if strings.Contains(guestRec.Body.String(), leakedArtSecret) {
		t.Fatalf("public review artifact JSON leaked secret %q: %s", leakedArtSecret, guestRec.Body.String())
	}

	// 3. Release gate: repo-backed run with empty commitSha rejected 400; pending dco_check allowed when dco_gate=off.
	emptySHARunRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines", map[string]any{
		"repoId": repoID, "branchName": "feat/no-sha",
	}, cookieA)
	var emptySHARun api.PipelineRun
	_ = json.NewDecoder(emptySHARunRec.Body).Decode(&emptySHARun)
	if emptyRelRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases", map[string]any{
		"repoId":             repoID,
		"pipelineRunId":      emptySHARun.Id.String(),
		"targetEnvironment":  "prod",
		"versionTag":         "v1.0.1",
		"commitSha":          "deadbeef4321",
		"branchName":         "feat/no-sha",
		"imageOrArtifactRef": "ghcr.io/acme/web:v1.0.1",
	}, cookieA); emptyRelRec.Code != http.StatusBadRequest {
		t.Fatalf("repo-backed CreateRelease with empty run commitSha = %d, want 400: %s", emptyRelRec.Code, emptyRelRec.Body.String())
	}

	pendingDCORunRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines", map[string]any{
		"branchName": "feat/dco-off-ok",
		"commitSha":  "1234abcd",
	}, cookieA)
	var pendingDCORun api.PipelineRun
	_ = json.NewDecoder(pendingDCORunRec.Body).Decode(&pendingDCORun)
	for _, st := range pendingDCORun.Stages {
		if st.StageKey == "checkout" || st.StageKey == "build_preview" || st.StageKey == "tests" {
			if stRec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/pipelines/"+pendingDCORun.Id.String()+"/stages/"+st.Id.String(), map[string]string{"status": "passed"}, cookieA); stRec.Code != http.StatusOK {
				t.Fatalf("mark stage %s passed = %d: %s", st.StageKey, stRec.Code, stRec.Body.String())
			}
		}
	}
	if docRunRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/doc-check/run", map[string]any{
		"runId":        pendingDCORun.Id.String(),
		"branchName":   "feat/dco-off-ok",
		"commitSha":    "1234abcd",
		"changedFiles": []string{"README.md"},
	}, cookieA); docRunRec.Code != http.StatusOK {
		t.Fatalf("pass doc_check via dedicated gate = %d: %s", docRunRec.Code, docRunRec.Body.String())
	}
	dcoOffRelRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases", map[string]any{
		"pipelineRunId":      pendingDCORun.Id.String(),
		"targetEnvironment":  "staging",
		"versionTag":         "v1.0.2",
		"commitSha":          "1234abcd",
		"branchName":         "feat/dco-off-ok",
		"imageOrArtifactRef": "ghcr.io/acme/web:v1.0.2",
	}, cookieA)
	var dcoOffRel api.ReleaseRecord
	_ = json.NewDecoder(dcoOffRelRec.Body).Decode(&dcoOffRel)
	if decideOK := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases/"+dcoOffRel.Id.String()+"/decide", map[string]any{
		"decision": "approve",
	}, cookieA); decideOK.Code != http.StatusOK {
		t.Fatalf("DecideRelease with pending dco_check while dco_gate=off = %d, want 200: %s", decideOK.Code, decideOK.Body.String())
	}

	// 4. Bug AI fix status: read-only /team/code member denied 403 even with /team/qa write.
	bugRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bugs", map[string]any{
		"title": "Button misaligned",
	}, cookieA)
	var bug api.BugReport
	_ = json.NewDecoder(bugRec.Body).Decode(&bug)
	_ = doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]any{
		"subjectType": "member", "memberId": bobMemberID, "nodeId": qaNodeID, "permission": "use",
	}, cookieA)
	_ = doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]any{
		"subjectType": "member", "memberId": bobMemberID, "nodeId": codeNodeID, "permission": "read",
	}, cookieA)
	if fixDenied := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/bugs/"+bug.Id.String()+"/ai-fix", map[string]any{
		"status": "ready_for_retest",
	}, cookieB); fixDenied.Code != http.StatusForbidden {
		t.Fatalf("UpdateBugAIFixStatus with read-only /team/code = %d, want 403: %s", fixDenied.Code, fixDenied.Body.String())
	}

	// 5. CreateBotJob with taskId requires write ACL and simple_task_board capability.
	botRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bots", map[string]any{
		"displayName": "Worker Bot", "slug": "worker-bot", "roleIds": []string{devRoleID},
	}, cookieA)
	var bot api.TeamBotProfile
	_ = json.NewDecoder(botRec.Body).Decode(&bot)
	_ = tasksNodeID
	_ = doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]any{
		"subjectType": "member", "memberId": bobMemberID, "nodeId": codeNodeID, "permission": "read",
	}, cookieA)
	if jobTaskDenied := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs", map[string]any{
		"botMemberId": bot.MemberId.String(), "title": "Fix task", "taskId": taskID,
	}, cookieB); jobTaskDenied.Code != http.StatusForbidden || !strings.Contains(jobTaskDenied.Body.String(), "ACL_DENIED") {
		t.Fatalf("CreateBotJob with read-only /team/code = %d: %s, want 403 ACL_DENIED", jobTaskDenied.Code, jobTaskDenied.Body.String())
	}
	if rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/simple_task_board", map[string]bool{"enabled": false}, cookieA); rec.Code != http.StatusOK {
		t.Fatalf("disable simple_task_board = %d", rec.Code)
	}
	if jobCapDenied := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs", map[string]any{
		"botMemberId": bot.MemberId.String(), "title": "Fix task cap off", "taskId": taskID,
	}, cookieA); jobCapDenied.Code != http.StatusForbidden || !strings.Contains(jobCapDenied.Body.String(), "CAPABILITY_DISABLED") {
		t.Fatalf("CreateBotJob with taskId while simple_task_board=off = %d: %s", jobCapDenied.Code, jobCapDenied.Body.String())
	}
	if jobNoTaskOK := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs", map[string]any{
		"botMemberId": bot.MemberId.String(), "title": "Standalone bot job",
	}, cookieA); jobNoTaskOK.Code != http.StatusCreated {
		t.Fatalf("CreateBotJob without taskId while simple_task_board=off = %d: %s", jobNoTaskOK.Code, jobNoTaskOK.Body.String())
	}
}

func TestV03ProxyAndIDEBridgeRegressions(t *testing.T) {
	t.Parallel()

	sealer, err := crypto.NewAESGCMSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	if err != nil {
		t.Fatalf("NewAESGCMSealer err = %v", err)
	}
	repo := newFakeRepo()
	sshExec := &fakeSSHExecutor{res: sshproxy.ExecResult{ExitCode: 2, Stderr: "service exited 2"}}

	var lookupMu sync.Mutex
	lookupAddrs := []netip.Addr(nil)
	lookupErr := errors.New("dns temporary failure")

	srv := api.NewServer(api.ServerOptions{
		Domain:           "hymn.test",
		Version:          "0.3.0",
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		Sealer:           sealer,
		SSHExecutor:      sshExec,
		RegistrationMode: config.RegistrationOpen,
		TrustedOrigins:   []string{"http://localhost:5173"},
		WorkspaceLookup: func(_ context.Context, _, _ string) ([]netip.Addr, error) {
			lookupMu.Lock()
			defer lookupMu.Unlock()
			if lookupErr != nil {
				return nil, lookupErr
			}
			return append([]netip.Addr(nil), lookupAddrs...), nil
		},
	})
	handler := api.NewHTTPHandler(srv)

	// 1. IDE Bridge authorized-keys: DNS error -> 503 SOURCE_UNAVAILABLE; IP mismatch -> 403 ACL_DENIED.
	wsID := uuid.NewString()
	req503 := httptest.NewRequest(http.MethodGet, "/api/v1/ide-bridge/authorized-keys?workspaceId="+wsID, nil)
	req503.RemoteAddr = "10.42.0.5:41234"
	rec503 := httptest.NewRecorder()
	handler.ServeHTTP(rec503, req503)
	if rec503.Code != http.StatusServiceUnavailable || !strings.Contains(rec503.Body.String(), "SOURCE_UNAVAILABLE") {
		t.Fatalf("authorized-keys DNS error = %d: %s, want 503 SOURCE_UNAVAILABLE", rec503.Code, rec503.Body.String())
	}

	lookupMu.Lock()
	lookupErr = nil
	lookupAddrs = []netip.Addr{netip.MustParseAddr("10.42.0.99")}
	lookupMu.Unlock()

	req403 := httptest.NewRequest(http.MethodGet, "/api/v1/ide-bridge/authorized-keys?workspaceId="+wsID, nil)
	req403.RemoteAddr = "10.42.0.5:41234"
	rec403 := httptest.NewRecorder()
	handler.ServeHTTP(rec403, req403)
	if rec403.Code != http.StatusForbidden || !strings.Contains(rec403.Body.String(), "ACL_DENIED") {
		t.Fatalf("authorized-keys IP mismatch = %d: %s, want 403 ACL_DENIED", rec403.Code, rec403.Body.String())
	}

	// 2. Approval SSH exit-code != 0 -> executionStatus="failed"; target swap before execution -> 409 CONFLICT.
	regA := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "alice-proxy@hymn.test", "displayName": "Alice", "password": "password123",
	})
	cookieA := sessionCookieFromRec(t, regA)
	regB := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "bob-proxy@hymn.test", "displayName": "Bob", "password": "password123",
	})
	cookieB := sessionCookieFromRec(t, regB)
	teamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "Proxy Team", "gitProvider": "github", "modelAuthMode": "byos",
	}, cookieA)
	var team api.Team
	_ = json.NewDecoder(teamRec.Body).Decode(&team)
	teamID := team.Id.String()

	invRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/invites", map[string]int32{"maxUses": 3}, cookieA)
	var inv api.TeamInvite
	_ = json.NewDecoder(invRec.Body).Decode(&inv)
	joinRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/join", map[string]string{"code": inv.Code}, cookieB)
	var teamBob api.Team
	_ = json.NewDecoder(joinRec.Body).Decode(&teamBob)
	bobMemberID := teamBob.CurrentMemberId.String()

	for _, capKey := range []string{"tree_acl", "access_resource_map", "ssh_secret_proxy", "high_risk_approval"} {
		if rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+capKey, map[string]bool{"enabled": true}, cookieA); rec.Code != http.StatusOK {
			t.Fatalf("enable %s = %d", capKey, rec.Code)
		}
	}

	ovRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/acl/overview", nil, cookieA)
	var ov api.AclOverviewResponse
	_ = json.NewDecoder(ovRec.Body).Decode(&ov)
	var teamNodeID, resourcesNodeID string
	for _, n := range ov.Nodes {
		switch n.Path {
		case "/team":
			teamNodeID = n.Id.String()
		case "/team/resources":
			resourcesNodeID = n.Id.String()
		}
	}
	_ = doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]any{
		"subjectType": "member", "memberId": bobMemberID, "nodeId": teamNodeID, "permission": "read",
	}, cookieA)
	_ = doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]any{
		"subjectType": "member", "memberId": bobMemberID, "nodeId": resourcesNodeID, "permission": "approve",
	}, cookieA)

	resRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources", map[string]any{
		"name": "Prod SSH", "kind": "ssh", "parentPath": "/team/resources/prod",
		"targetHost": "prod-1.internal", "targetPort": 22, "targetUser": "deploy",
		"secret": "ssh-private-key-top-secret", "hostKeyFingerprint": "SHA256:test",
	}, cookieA)
	var sshRes api.ManagedResource
	_ = json.NewDecoder(resRec.Body).Decode(&sshRes)
	resID := sshRes.Id.String()

	// Create approval 1 (Bob lacks manage -> 202 APPROVAL_REQUIRED) -> Alice approves -> Bob executes -> non-zero SSH exit code yields executionStatus="failed".
	app1PendingRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources/"+resID+"/ssh/exec", map[string]any{
		"command": "systemctl restart web",
	}, cookieB)
	if app1PendingRec.Code != http.StatusAccepted {
		t.Fatalf("SSH pending approval = %d: %s", app1PendingRec.Code, app1PendingRec.Body.String())
	}
	var app1Pending api.ApprovalPendingResponse
	_ = json.NewDecoder(app1PendingRec.Body).Decode(&app1Pending)
	_ = doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/approvals/"+app1Pending.ApprovalRequest.Id.String()+"/decide", map[string]any{
		"decision": "approve",
	}, cookieA)
	exec1Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/approvals/"+app1Pending.ApprovalRequest.Id.String()+"/execute", map[string]any{}, cookieB)
	if exec1Rec.Code != http.StatusOK {
		t.Fatalf("ExecuteApprovalRequest non-zero SSH exit = %d: %s", exec1Rec.Code, exec1Rec.Body.String())
	}
	var exec1 api.ApprovalExecutionResponse
	_ = json.NewDecoder(exec1Rec.Body).Decode(&exec1)
	if exec1.Approval.ExecutionStatus != api.ApprovalExecutionStatusFailed {
		t.Fatalf("expected executionStatus=failed for exitCode=2, got %q", exec1.Approval.ExecutionStatus)
	}

	// Create approval 2 -> Alice approves -> Alice mutates managed resource targetHost -> execute MUST return 409 CONFLICT.
	app2PendingRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources/"+resID+"/ssh/exec", map[string]any{
		"command": "systemctl restart worker",
	}, cookieB)
	if app2PendingRec.Code != http.StatusAccepted {
		t.Fatalf("SSH pending approval 2 = %d: %s", app2PendingRec.Code, app2PendingRec.Body.String())
	}
	var app2Pending api.ApprovalPendingResponse
	_ = json.NewDecoder(app2PendingRec.Body).Decode(&app2Pending)
	_ = doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/approvals/"+app2Pending.ApprovalRequest.Id.String()+"/decide", map[string]any{
		"decision": "approve",
	}, cookieA)
	if updRec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/resources/"+resID, map[string]any{
		"targetHost": "evil-swapped.internal",
	}, cookieA); updRec.Code != http.StatusOK {
		t.Fatalf("PATCH resource = %d: %s", updRec.Code, updRec.Body.String())
	}
	exec2Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/approvals/"+app2Pending.ApprovalRequest.Id.String()+"/execute", map[string]any{}, cookieB)
	if exec2Rec.Code != http.StatusConflict {
		t.Fatalf("ExecuteApprovalRequest after target swap = %d, want 409: %s", exec2Rec.Code, exec2Rec.Body.String())
	}
}
