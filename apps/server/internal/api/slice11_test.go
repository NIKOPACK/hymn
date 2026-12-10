package api_test

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/api"
	"github.com/hymn-dev/hymn/apps/server/internal/platform/config"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
)

func doPublicRequest(
	t *testing.T,
	handler http.Handler,
	method string,
	target string,
	body any,
	bearerToken string,
	extraCookies ...*http.Cookie,
) *httptest.ResponseRecorder {
	t.Helper()
	var buf strings.Builder
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		buf.Write(raw)
	}
	req := httptest.NewRequest(method, target, strings.NewReader(buf.String()))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+bearerToken)
	}
	for _, c := range extraCookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestSlice11FileLaneGuard(t *testing.T) {
	t.Parallel()

	repo := newFakeRepo()
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	srv := api.NewServer(api.ServerOptions{
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		WorkspaceAdapter: &fakeWorkspaceAdapter{},
		RegistrationMode: config.RegistrationOpen,
		TrustedOrigins:   []string{"http://localhost:5173"},
		MasterKey:        "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=",
		Now:              func() time.Time { return now },
	})
	handler := api.NewHTTPHandler(srv)

	// 1. Capabilities catalog reports 29 shipped capabilities including Slice 11 keys.
	capRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/capabilities", nil)
	if capRec.Code != http.StatusOK {
		t.Fatalf("GET /capabilities = %d", capRec.Code)
	}
	var capResp api.CapabilityListResponse
	_ = json.NewDecoder(capRec.Body).Decode(&capResp)
	var shippedKeys []string
	for _, item := range capResp.Items {
		if item.Shipped {
			shippedKeys = append(shippedKeys, string(item.Key))
			if (item.Key == api.CapabilityKeyFileLaneGuard || item.Key == api.CapabilityKeyHybridSynthesis || item.Key == api.CapabilityKeyShareableReviewLink) && item.DefaultEnabled {
				t.Fatalf("%s must be defaultEnabled=false", item.Key)
			}
		}
	}
	if len(shippedKeys) < 29 ||
		!slices.Contains(shippedKeys, "file_lane_guard") ||
		!slices.Contains(shippedKeys, "hybrid_synthesis") ||
		!slices.Contains(shippedKeys, "shareable_review_link") {
		t.Fatalf("shippedKeys = %v (len=%d), want >= 29 including Slice 11 capabilities", shippedKeys, len(shippedKeys))
	}

	// Register Alice (owner), Bob (member), Charlie (member), Eve (outsider).
	aliceReg := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "alice-s11@hymn.dev", "displayName": "Alice", "password": "Password123!",
	})
	aliceCookie := sessionCookieFromRec(t, aliceReg)
	teamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "Lane Team", "gitProvider": "github", "modelAuthMode": "byos",
	}, aliceCookie)
	var team api.Team
	_ = json.NewDecoder(teamRec.Body).Decode(&team)
	teamID := team.Id.String()

	invRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/invites", map[string]int{"maxUses": 5, "expiresInHours": 24}, aliceCookie)
	var inv api.TeamInvite
	_ = json.NewDecoder(invRec.Body).Decode(&inv)

	bobReg := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "bob-s11@hymn.dev", "displayName": "Bob", "password": "Password123!", "inviteCode": inv.Code,
	})
	bobCookie := sessionCookieFromRec(t, bobReg)

	charlieReg := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "charlie-s11@hymn.dev", "displayName": "Charlie", "password": "Password123!", "inviteCode": inv.Code,
	})
	charlieCookie := sessionCookieFromRec(t, charlieReg)

	eveReg := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "eve-s11@hymn.dev", "displayName": "Eve", "password": "Password123!",
	})
	eveCookie := sessionCookieFromRec(t, eveReg)
	eveTeamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "Eve Team", "gitProvider": "github", "modelAuthMode": "byos",
	}, eveCookie)
	var eveTeam api.Team
	_ = json.NewDecoder(eveTeamRec.Body).Decode(&eveTeam)

	// Disabled capability returns 403 CAPABILITY_DISABLED.
	disabledRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/file-lanes", nil, aliceCookie)
	if disabledRec.Code != http.StatusForbidden {
		t.Fatalf("GET /file-lanes disabled = %d, want 403", disabledRec.Code)
	}

	// Enable file_lane_guard.
	if rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/file_lane_guard", map[string]bool{"enabled": true}, aliceCookie); rec.Code != http.StatusOK {
		t.Fatalf("enable file_lane_guard = %d: %s", rec.Code, rec.Body.String())
	}

	// Cross-team outsider -> 403 ACL_DENIED.
	if rec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/file-lanes", nil, eveCookie); rec.Code != http.StatusForbidden {
		t.Fatalf("cross-team GET /file-lanes = %d, want 403", rec.Code)
	}

	// Create workspaces for Alice, Bob, and Eve.
	aliceWSRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/workspaces", map[string]any{
		"name": "alice-desk", "branchName": "feat/pay-refund",
	}, aliceCookie)
	var aliceWS api.WorkspaceActionResponse
	_ = json.NewDecoder(aliceWSRec.Body).Decode(&aliceWS)

	bobWSRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/workspaces", map[string]any{
		"name": "bob-desk", "branchName": "feat/pay-retry",
	}, bobCookie)
	var bobWS api.WorkspaceActionResponse
	_ = json.NewDecoder(bobWSRec.Body).Decode(&bobWS)

	eveWSRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+eveTeam.Id.String()+"/workspaces", map[string]any{
		"name": "eve-desk", "branchName": "feat/eve",
	}, eveCookie)
	var eveWS api.WorkspaceActionResponse
	_ = json.NewDecoder(eveWSRec.Body).Decode(&eveWS)

	// Workspace forgery: Bob passing Alice's workspaceId or Eve's cross-team workspaceId -> 403 ACL_DENIED.
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/file-lanes/heartbeat", map[string]any{
		"workspaceId": aliceWS.Workspace.Id.String(),
		"branchName":  "feat/pay-retry",
		"paths":       []string{"src/pay/refund.ts"},
	}, bobCookie); rec.Code != http.StatusForbidden {
		t.Fatalf("Bob heartbeat with Alice workspaceId = %d, want 403", rec.Code)
	}
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/file-lanes/heartbeat", map[string]any{
		"workspaceId": eveWS.Workspace.Id.String(),
		"branchName":  "feat/pay-retry",
		"paths":       []string{"src/pay/refund.ts"},
	}, bobCookie); rec.Code != http.StatusForbidden {
		t.Fatalf("Bob heartbeat with cross-team workspaceId = %d, want 403", rec.Code)
	}

	// Alice heartbeats src/pay/ -> no self-collision even on repeated heartbeats.
	hbAlice := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/file-lanes/heartbeat", map[string]any{
		"workspaceId": aliceWS.Workspace.Id.String(),
		"branchName":  "feat/pay-refund",
		"paths":       []string{"src/pay/"},
		"harnessType": "claude_code",
	}, aliceCookie)
	if hbAlice.Code != http.StatusOK {
		t.Fatalf("Alice heartbeat = %d: %s", hbAlice.Code, hbAlice.Body.String())
	}
	var hbAliceResp api.FileLaneMutationResponse
	_ = json.NewDecoder(hbAlice.Body).Decode(&hbAliceResp)
	if len(hbAliceResp.Collisions) != 0 || hbAliceResp.HardBlocked {
		t.Fatalf("expected 0 collisions on first heartbeat, got %+v", hbAliceResp)
	}

	// Charlie heartbeats sibling src/payment.ts -> MUST NOT collide with Alice's src/pay/.
	hbCharlie := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/file-lanes/heartbeat", map[string]any{
		"branchName":  "feat/payment-ui",
		"paths":       []string{"src/payment.ts"},
		"harnessType": "codex",
	}, charlieCookie)
	if hbCharlie.Code != http.StatusOK {
		t.Fatalf("Charlie heartbeat = %d: %s", hbCharlie.Code, hbCharlie.Body.String())
	}
	var hbCharlieResp api.FileLaneMutationResponse
	_ = json.NewDecoder(hbCharlie.Body).Decode(&hbCharlieResp)
	if len(hbCharlieResp.Collisions) != 0 {
		t.Fatalf("src/payment.ts must not collide with src/pay/, got %+v", hbCharlieResp.Collisions)
	}

	// Bob heartbeats src/pay/refund.ts -> collides with Alice's src/pay/, emits warning + avoidance prompt.
	hbBob1 := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/file-lanes/heartbeat", map[string]any{
		"workspaceId": bobWS.Workspace.Id.String(),
		"branchName":  "feat/pay-retry",
		"paths":       []string{"src/pay/refund.ts"},
		"harnessType": "codex",
	}, bobCookie)
	if hbBob1.Code != http.StatusOK {
		t.Fatalf("Bob heartbeat = %d: %s", hbBob1.Code, hbBob1.Body.String())
	}
	var hbBobResp api.FileLaneMutationResponse
	_ = json.NewDecoder(hbBob1.Body).Decode(&hbBobResp)
	if len(hbBobResp.Collisions) != 1 || hbBobResp.Collisions[0].Severity != api.FileLaneCollisionSeverityWarning || len(hbBobResp.AvoidancePrompts) != 1 {
		t.Fatalf("expected 1 warning collision and avoidance prompt, got %+v", hbBobResp)
	}

	// Repeated heartbeat from Bob deduplicates open collision row (still 1 open collision in GET /file-lanes).
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/file-lanes/heartbeat", map[string]any{
		"workspaceId": bobWS.Workspace.Id.String(),
		"branchName":  "feat/pay-retry",
		"paths":       []string{"src/pay/refund.ts"},
		"harnessType": "codex",
	}, bobCookie); rec.Code != http.StatusOK {
		t.Fatalf("Bob repeated heartbeat = %d", rec.Code)
	}
	ovRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/file-lanes", nil, aliceCookie)
	var ov api.FileLaneOverviewResponse
	_ = json.NewDecoder(ovRec.Body).Decode(&ov)
	if len(ov.Collisions) != 1 {
		t.Fatalf("expected deduplicated 1 collision in overview, got %d", len(ov.Collisions))
	}

	// Alice acquires exclusive hard lock on src/pay/**.
	lockAlice := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/file-lanes/lock", map[string]any{
		"workspaceId": aliceWS.Workspace.Id.String(),
		"branchName":  "feat/pay-refund",
		"paths":       []string{"src/pay/**"},
		"harnessType": "claude_code",
		"ttlMinutes":  60,
	}, aliceCookie)
	if lockAlice.Code != http.StatusOK {
		t.Fatalf("Alice lock = %d: %s", lockAlice.Code, lockAlice.Body.String())
	}
	var lockAliceResp api.FileLaneMutationResponse
	_ = json.NewDecoder(lockAlice.Body).Decode(&lockAliceResp)
	if lockAliceResp.Claim.LaneMode != api.Hard || len(lockAliceResp.Collisions) == 0 {
		t.Fatalf("expected hard lock and immediate collision against Bob's soft lane, got %+v", lockAliceResp)
	}

	// Bob tries to hard-lock src/pay/refund.ts -> 409 CONFLICT.
	if rec := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/file-lanes/lock", map[string]any{
		"workspaceId": bobWS.Workspace.Id.String(),
		"branchName":  "feat/pay-retry",
		"paths":       []string{"src/pay/refund.ts"},
	}, bobCookie); rec.Code != http.StatusConflict {
		t.Fatalf("Bob overlapping hard lock = %d, want 409", rec.Code)
	}
	// Enable tree_acl + assign Bob Developer role (write, not manage on /team/code) -> force=true returns 403 ACL_DENIED.
	if rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/tree_acl", map[string]bool{"enabled": true}, aliceCookie); rec.Code != http.StatusOK {
		t.Fatalf("enable tree_acl = %d", rec.Code)
	}
	aclOvRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/acl/overview", nil, aliceCookie)
	var aclOv api.AclOverviewResponse
	_ = json.NewDecoder(aclOvRec.Body).Decode(&aclOv)
	var devRoleID, bobMemberID string
	for _, r := range aclOv.Roles {
		if r.Slug == "developer" {
			devRoleID = r.Id.String()
		}
	}
	for _, m := range aclOv.Members {
		if m.Email == "bob-s11@hymn.dev" {
			bobMemberID = m.Id.String()
		}
	}
	if devRoleID == "" || bobMemberID == "" {
		t.Fatalf("missing developer role or bob member in acl overview: roles=%+v members=%+v", aclOv.Roles, aclOv.Members)
	}
	if rec := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/members/"+bobMemberID+"/roles", map[string]any{"roleIds": []string{devRoleID}}, aliceCookie); rec.Code != http.StatusOK {
		t.Fatalf("assign Bob developer role = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/file-lanes/lock", map[string]any{
		"workspaceId": bobWS.Workspace.Id.String(),
		"branchName":  "feat/pay-retry",
		"paths":       []string{"src/pay/refund.ts"},
		"force":       true,
	}, bobCookie); rec.Code != http.StatusForbidden {
		t.Fatalf("Bob force hard lock without ActionManage = %d, want 403", rec.Code)
	}

	// Bob soft heartbeat while Alice holds hard lock -> hardBlocked=true & hard_block severity.
	hbBobHard := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/file-lanes/heartbeat", map[string]any{
		"workspaceId": bobWS.Workspace.Id.String(),
		"branchName":  "feat/pay-retry",
		"paths":       []string{"src/pay/refund.ts"},
	}, bobCookie)
	var hbBobHardResp api.FileLaneMutationResponse
	_ = json.NewDecoder(hbBobHard.Body).Decode(&hbBobHardResp)
	if !hbBobHardResp.HardBlocked || len(hbBobHardResp.Collisions) == 0 {
		t.Fatalf("expected hardBlocked=true when overlapping hard lock, got %+v", hbBobHardResp)
	}

	// Release ownership check: Bob cannot release Alice's hard claim (403); Alice can (204).
	if rec := doJSONRequest(t, handler, http.MethodDelete, "/api/v1/teams/"+teamID+"/file-lanes/"+lockAliceResp.Claim.Id.String(), nil, bobCookie); rec.Code != http.StatusForbidden {
		t.Fatalf("Bob releasing Alice claim = %d, want 403", rec.Code)
	}

	// Resolve collision check: Bob acknowledges his collision.
	colID := hbBobResp.Collisions[0].Id.String()
	resCol := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/file-lanes/collisions/"+colID+"/resolve", map[string]string{
		"status": "acknowledged",
	}, bobCookie)
	if resCol.Code != http.StatusOK {
		t.Fatalf("Bob resolve collision = %d: %s", resCol.Code, resCol.Body.String())
	}

	if rec := doJSONRequest(t, handler, http.MethodDelete, "/api/v1/teams/"+teamID+"/file-lanes/"+lockAliceResp.Claim.Id.String(), nil, aliceCookie); rec.Code != http.StatusNoContent {
		t.Fatalf("Alice releasing own claim = %d, want 204", rec.Code)
	}

	// Regression Fix #2a: Updating Bob's heartbeat paths away from colliding path auto-resolves prior 'open' collision.
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/file-lanes/heartbeat", map[string]any{
		"workspaceId": aliceWS.Workspace.Id.String(),
		"branchName":  "feat/pay-refund",
		"paths":       []string{"src/pay/"},
		"harnessType": "claude_code",
	}, aliceCookie); rec.Code != http.StatusOK {
		t.Fatalf("Alice re-heartbeat = %d", rec.Code)
	}
	hbBobAgain := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/file-lanes/heartbeat", map[string]any{
		"workspaceId": bobWS.Workspace.Id.String(),
		"branchName":  "feat/pay-retry",
		"paths":       []string{"src/pay/refund.ts"},
		"harnessType": "codex",
	}, bobCookie)
	if hbBobAgain.Code != http.StatusOK {
		t.Fatalf("Bob re-heartbeat = %d", hbBobAgain.Code)
	}
	hbBobMoveAway := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/file-lanes/heartbeat", map[string]any{
		"workspaceId": bobWS.Workspace.Id.String(),
		"branchName":  "feat/pay-retry",
		"paths":       []string{"docs/readme.md"},
		"harnessType": "codex",
	}, bobCookie)
	if hbBobMoveAway.Code != http.StatusOK {
		t.Fatalf("Bob move-away heartbeat = %d", hbBobMoveAway.Code)
	}
	ovAfterMoveRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/file-lanes", nil, aliceCookie)
	var ovAfterMove api.FileLaneOverviewResponse
	_ = json.NewDecoder(ovAfterMoveRec.Body).Decode(&ovAfterMove)
	for _, c := range ovAfterMove.Collisions {
		if c.Status == api.FileLaneCollisionStatusOpen {
			t.Fatalf("expected all collisions resolved after moving paths away, got open collision %+v", c)
		}
	}

	// Regression Fix #2b: Expired claims hide stale 'open' collisions in GET /file-lanes.
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/file-lanes/heartbeat", map[string]any{
		"workspaceId": bobWS.Workspace.Id.String(),
		"branchName":  "feat/pay-retry",
		"paths":       []string{"src/pay/webhook.ts"},
		"ttlSeconds":  120,
	}, bobCookie); rec.Code != http.StatusOK {
		t.Fatalf("Bob colliding heartbeat before expiry = %d", rec.Code)
	}
	now = now.Add(15 * time.Minute)
	ovExpiredRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/file-lanes", nil, aliceCookie)
	var ovExpired api.FileLaneOverviewResponse
	_ = json.NewDecoder(ovExpiredRec.Body).Decode(&ovExpired)
	for _, c := range ovExpired.Collisions {
		if c.Status == api.FileLaneCollisionStatusOpen {
			t.Fatalf("expected expired open collision to be excluded, got %+v", c)
		}
	}

	// Regression Fix #4: Concurrent LockFileLane race -> 1 succeeds (200), 1 gets 409 CONFLICT.
	var lockWG sync.WaitGroup
	lockCodes := make(chan int, 2)
	lockWG.Add(2)
	go func() {
		defer lockWG.Done()
		rec := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/file-lanes/lock", map[string]any{
			"workspaceId": aliceWS.Workspace.Id.String(),
			"branchName":  "feat/pay-refund",
			"paths":       []string{"src/concurrent/**"},
		}, aliceCookie)
		lockCodes <- rec.Code
	}()
	go func() {
		defer lockWG.Done()
		rec := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/file-lanes/lock", map[string]any{
			"workspaceId": bobWS.Workspace.Id.String(),
			"branchName":  "feat/pay-retry",
			"paths":       []string{"src/concurrent/pay.ts"},
		}, bobCookie)
		lockCodes <- rec.Code
	}()
	lockWG.Wait()
	close(lockCodes)
	var lockOK, lockConflict int
	for code := range lockCodes {
		switch code {
		case http.StatusOK:
			lockOK++
		case http.StatusConflict:
			lockConflict++
		default:
			t.Fatalf("unexpected concurrent LockFileLane status = %d", code)
		}
	}
	if lockOK != 1 || lockConflict != 1 {
		t.Fatalf("concurrent LockFileLane results: ok=%d conflict=%d, want 1 and 1", lockOK, lockConflict)
	}
}

func TestSlice11HybridSynthesisAndShareableReviewLinks(t *testing.T) {
	t.Parallel()

	repo := newFakeRepo()
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	gitAd := &fakeGitAdapter{headSHA: "abc123def456"}
	wsAd := &fakeWorkspaceAdapter{}

	srv := api.NewServer(api.ServerOptions{
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		GitAdapter:       gitAd,
		WorkspaceAdapter: wsAd,
		Sealer:           testSealer(t),
		RegistrationMode: config.RegistrationOpen,
		TrustedOrigins:   []string{"http://localhost:5173"},
		MasterKey:        "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=",
		Now:              func() time.Time { return now },
	})
	handler := api.NewHTTPHandler(srv)

	// Register Alice (owner) & Bob (member).
	aliceReg := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "alice-syn@hymn.dev", "displayName": "Alice", "password": "Password123!",
	})
	aliceCookie := sessionCookieFromRec(t, aliceReg)
	teamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "Arena Team", "gitProvider": "github", "modelAuthMode": "byos",
	}, aliceCookie)
	var team api.Team
	_ = json.NewDecoder(teamRec.Body).Decode(&team)
	teamID := team.Id.String()

	// Connect a repository and create Topic 1 + Topic 2.
	connRepoRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/repos", map[string]any{
		"name": "acme/ui", "remoteUrl": "https://github.com/acme/ui", "owner": "acme", "repoName": "ui", "defaultBranch": "main",
	}, aliceCookie)
	var gitRepo api.GitRepository
	_ = json.NewDecoder(connRepoRec.Body).Decode(&gitRepo)

	t1Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics", map[string]any{
		"title": "Landing Hero v2", "repoId": gitRepo.Id.String(), "baseBranch": "main",
	}, aliceCookie)
	var topic1 api.ArenaTopicSummary
	_ = json.NewDecoder(t1Rec.Body).Decode(&topic1)

	t2Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics", map[string]any{
		"title": "Other Topic", "baseBranch": "main",
	}, aliceCookie)
	var topic2 api.ArenaTopicSummary
	_ = json.NewDecoder(t2Rec.Body).Decode(&topic2)

	candARec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+topic1.Id.String()+"/candidates", map[string]any{
		"label": "Variant A", "branchName": "arena/var-a",
	}, aliceCookie)
	var candA api.ArenaCandidate
	_ = json.NewDecoder(candARec.Body).Decode(&candA)

	candBRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+topic1.Id.String()+"/candidates", map[string]any{
		"label": "Variant B", "branchName": "arena/var-b",
	}, aliceCookie)
	var candB api.ArenaCandidate
	_ = json.NewDecoder(candBRec.Body).Decode(&candB)

	otherCandRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+topic2.Id.String()+"/candidates", map[string]any{
		"label": "Topic 2 Var", "branchName": "arena/t2-var",
	}, aliceCookie)
	var otherCand api.ArenaCandidate
	_ = json.NewDecoder(otherCandRec.Body).Decode(&otherCand)

	// Report Web artifact on candA so public review exposes artifact cleanly.
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/candidates/"+candA.Id.String()+"/artifacts", map[string]any{
		"artifactType": "web", "status": "ready", "previewUrl": "https://var-a.preview.localhost",
	}, aliceCookie); rec.Code != http.StatusCreated {
		t.Fatalf("report artifact = %d: %s", rec.Code, rec.Body.String())
	}

	// Create 2 pins on topic1 (candA and candB) and 1 pin on topic2.
	pin1Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/candidates/"+candA.Id.String()+"/pins", map[string]any{
		"xPct": 25, "yPct": 30, "body": "Keep crisp grid layout",
	}, aliceCookie)
	var pin1 api.ArenaPinComment
	_ = json.NewDecoder(pin1Rec.Body).Decode(&pin1)

	pin2Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/candidates/"+candB.Id.String()+"/pins", map[string]any{
		"xPct": 60, "yPct": 70, "body": "Adopt smooth checkout drawer",
	}, aliceCookie)
	var pin2 api.ArenaPinComment
	_ = json.NewDecoder(pin2Rec.Body).Decode(&pin2)

	pinOtherRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/candidates/"+otherCand.Id.String()+"/pins", map[string]any{
		"xPct": 10, "yPct": 10, "body": "Smuggled pin",
	}, aliceCookie)
	var pinOther api.ArenaPinComment
	_ = json.NewDecoder(pinOtherRec.Body).Decode(&pinOther)

	// --- Hybrid Synthesis Tests ---
	// Disabled -> 403.
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+topic1.Id.String()+"/synthesize", map[string]any{
		"label": "Hybrid", "pinIds": []string{pin1.Id.String(), pin2.Id.String()},
	}, aliceCookie); rec.Code != http.StatusForbidden {
		t.Fatalf("disabled synthesize = %d, want 403", rec.Code)
	}

	// Enable hybrid_synthesis.
	if rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/hybrid_synthesis", map[string]bool{"enabled": true}, aliceCookie); rec.Code != http.StatusOK {
		t.Fatalf("enable hybrid_synthesis = %d", rec.Code)
	}

	// Single candidate (< 2 distinct candidates) -> 400 INVALID_ARGUMENT.
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+topic1.Id.String()+"/synthesize", map[string]any{
		"label": "Single Cand", "pinIds": []string{pin1.Id.String()},
	}, aliceCookie); rec.Code != http.StatusBadRequest {
		t.Fatalf("single-candidate synthesize = %d, want 400", rec.Code)
	}

	// Cross-topic pin smuggling -> 400 INVALID_ARGUMENT.
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+topic1.Id.String()+"/synthesize", map[string]any{
		"label": "Smuggled", "pinIds": []string{pin1.Id.String(), pinOther.Id.String()},
	}, aliceCookie); rec.Code != http.StatusBadRequest {
		t.Fatalf("cross-topic pin synthesize = %d, want 400", rec.Code)
	}

	// Valid 2-candidate synthesis with launchDesk=true.
	synRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+topic1.Id.String()+"/synthesize", map[string]any{
		"label":        "Hybrid Hero Final",
		"pinIds":       []string{pin1.Id.String(), pin2.Id.String()},
		"instructions": "Merge Variant A layout with Variant B drawer",
		"harnessType":  "codex",
		"launchDesk":   true,
	}, aliceCookie)
	if synRec.Code != http.StatusCreated {
		t.Fatalf("POST synthesize = %d: %s", synRec.Code, synRec.Body.String())
	}
	var synResp api.ArenaSynthesisResponse
	_ = json.NewDecoder(synRec.Body).Decode(&synResp)
	if synResp.Candidate.Status != api.ArenaCandidateStatusSynthesizing || !strings.HasPrefix(synResp.Candidate.BranchName, "hybrid/") {
		t.Fatalf("unexpected synthesized candidate: %+v", synResp.Candidate)
	}
	if synResp.Workspace == nil || synResp.Workspace.BranchName != synResp.Candidate.BranchName {
		t.Fatalf("expected launched workspace on hybrid branch, got %+v", synResp.Workspace)
	}
	if !strings.Contains(synResp.Synthesis.SynthesisPrompt, "Keep crisp grid layout") || !strings.Contains(synResp.Synthesis.SynthesisPrompt, "Adopt smooth checkout drawer") {
		t.Fatalf("synthesisPrompt missing selected pin content: %q", synResp.Synthesis.SynthesisPrompt)
	}

	// List syntheses returns created record.
	listSynRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/arena/topics/"+topic1.Id.String()+"/syntheses", nil, aliceCookie)
	if listSynRec.Code != http.StatusOK {
		t.Fatalf("GET syntheses = %d", listSynRec.Code)
	}
	var listSyn api.ArenaSynthesisListResponse
	_ = json.NewDecoder(listSynRec.Body).Decode(&listSyn)
	if len(listSyn.Items) != 1 || listSyn.Items[0].Id != synResp.Synthesis.Id {
		t.Fatalf("GET syntheses = %+v", listSyn.Items)
	}

	// Regression Fix #5a: Reporting ready artifact on a 'synthesizing' candidate promotes status to 'ready'.
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/candidates/"+synResp.Candidate.Id.String()+"/artifacts", map[string]any{
		"artifactType": "web", "status": "ready", "previewUrl": "https://hybrid-final.preview.localhost",
	}, aliceCookie); rec.Code != http.StatusCreated {
		t.Fatalf("report artifact on synthesizing candidate = %d: %s", rec.Code, rec.Body.String())
	}
	topic1DetailRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/arena/topics/"+topic1.Id.String(), nil, aliceCookie)
	var topic1Detail api.ArenaTopicDetail
	_ = json.NewDecoder(topic1DetailRec.Body).Decode(&topic1Detail)
	for _, c := range topic1Detail.Candidates {
		if c.Id == synResp.Candidate.Id && c.Status != api.ArenaCandidateStatusReady {
			t.Fatalf("expected synthesizing candidate promoted to ready after ready artifact, got %s", c.Status)
		}
	}

	// Closed topic blocks synthesis with 409 CONFLICT.
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+topic2.Id.String()+"/adopt", map[string]any{
		"candidateId": otherCand.Id.String(),
	}, aliceCookie); rec.Code != http.StatusOK {
		t.Fatalf("adopt topic2 = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+topic2.Id.String()+"/synthesize", map[string]any{
		"label": "Closed", "pinIds": []string{pinOther.Id.String()},
	}, aliceCookie); rec.Code != http.StatusConflict {
		t.Fatalf("closed topic synthesize = %d, want 409", rec.Code)
	}

	// --- Shareable Review Link Tests ---
	// Disabled -> 403.
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+topic1.Id.String()+"/share-links", map[string]any{
		"label": "Client Review",
	}, aliceCookie); rec.Code != http.StatusForbidden {
		t.Fatalf("disabled create share link = %d, want 403", rec.Code)
	}

	// Enable shareable_review_link.
	if rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/shareable_review_link", map[string]bool{"enabled": true}, aliceCookie); rec.Code != http.StatusOK {
		t.Fatalf("enable shareable_review_link = %d", rec.Code)
	}

	// Create link 1 (pins & votes enabled) and link 2 (pins & votes disabled).
	createLink1 := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+topic1.Id.String()+"/share-links", map[string]any{
		"label": "Client Design Review", "ttlHours": 24, "allowPins": true, "allowVotes": true,
	}, aliceCookie)
	if createLink1.Code != http.StatusCreated {
		t.Fatalf("create share link 1 = %d: %s", createLink1.Code, createLink1.Body.String())
	}
	var link1Resp api.CreateArenaShareLinkResponse
	_ = json.NewDecoder(createLink1.Body).Decode(&link1Resp)
	if !strings.HasPrefix(link1Resp.ShareToken, "hymn_rev_") || len(link1Resp.AccessCode) != 4 {
		t.Fatalf("unexpected share link response: %+v", link1Resp)
	}

	// Verify DB never stores plaintext token or plaintext 4-digit code.
	storedLinks, err := repo.ListArenaShareLinksByTopic(t.Context(), teamID, topic1.Id.String())
	if err != nil || len(storedLinks) != 1 {
		t.Fatalf("repo.ListArenaShareLinksByTopic = %+v, err=%v", storedLinks, err)
	}
	if storedLinks[0].TokenHash == link1Resp.ShareToken || storedLinks[0].AccessCodeHash == link1Resp.AccessCode {
		t.Fatal("share link token or access code stored in plaintext!")
	}

	// Wrong 4-digit access code 5 times -> 403 for 1..4, then 429 lockout on 5th and subsequent attempts.
	wrongCode := "0000"
	if link1Resp.AccessCode == "0000" {
		wrongCode = "9999"
	}
	for attempt := 1; attempt <= 4; attempt++ {
		rec := doPublicRequest(t, handler, http.MethodPost, "/api/v1/public/review/"+link1Resp.ShareToken+"/verify", map[string]string{
			"guestName": "Client VIP", "accessCode": wrongCode,
		}, "")
		if rec.Code != http.StatusForbidden {
			t.Fatalf("wrong attempt %d = %d, want 403", attempt, rec.Code)
		}
	}
	lockedRec := doPublicRequest(t, handler, http.MethodPost, "/api/v1/public/review/"+link1Resp.ShareToken+"/verify", map[string]string{
		"guestName": "Client VIP", "accessCode": wrongCode,
	}, "")
	if lockedRec.Code != http.StatusTooManyRequests {
		t.Fatalf("5th wrong attempt = %d, want 429", lockedRec.Code)
	}
	// Even right code fails while locked.
	whileLocked := doPublicRequest(t, handler, http.MethodPost, "/api/v1/public/review/"+link1Resp.ShareToken+"/verify", map[string]string{
		"guestName": "Client VIP", "accessCode": link1Resp.AccessCode,
	}, "")
	if whileLocked.Code != http.StatusTooManyRequests {
		t.Fatalf("verify while locked = %d, want 429", whileLocked.Code)
	}

	// Advance clock past 15m lockout -> Regression Fix #1:
	// post-cooldown wrong codes get a fresh 5-attempt window (403 for 1..4, 429 on 5th).
	now = now.Add(16 * time.Minute)
	for freshAttempt := 1; freshAttempt <= 4; freshAttempt++ {
		rec := doPublicRequest(t, handler, http.MethodPost, "/api/v1/public/review/"+link1Resp.ShareToken+"/verify", map[string]string{
			"guestName": "Client VIP", "accessCode": wrongCode,
		}, "")
		if rec.Code != http.StatusForbidden {
			t.Fatalf("post-cooldown wrong attempt %d = %d, want 403", freshAttempt, rec.Code)
		}
	}
	reLockedRec := doPublicRequest(t, handler, http.MethodPost, "/api/v1/public/review/"+link1Resp.ShareToken+"/verify", map[string]string{
		"guestName": "Client VIP", "accessCode": wrongCode,
	}, "")
	if reLockedRec.Code != http.StatusTooManyRequests {
		t.Fatalf("post-cooldown 5th wrong attempt = %d, want 429", reLockedRec.Code)
	}

	// Regression Fix #5b: Cookie-authenticated POST to non-allowlisted /api/v1/public/review/.. paths without Origin is rejected by CSRFMiddleware (403).
	for _, badPath := range []string{
		"/api/v1/public/review/tok/extra",
		"/api/v1/public/review/../teams/" + teamID,
	} {
		csrfRec := doPublicRequest(t, handler, http.MethodPost, badPath, map[string]string{"x": "y"}, "", aliceCookie)
		if csrfRec.Code != http.StatusForbidden {
			t.Fatalf("cookie POST without Origin to %q = %d, want 403 CSRF rejection", badPath, csrfRec.Code)
		}
	}

	now = now.Add(16 * time.Minute)
	verifyOK := doPublicRequest(t, handler, http.MethodPost, "/api/v1/public/review/"+link1Resp.ShareToken+"/verify", map[string]string{
		"guestName": "Client VIP", "accessCode": link1Resp.AccessCode,
	}, "", aliceCookie) // deliberately attach aliceCookie to prove public routes ignore session cookies
	if verifyOK.Code != http.StatusOK {
		t.Fatalf("verify after lockout = %d: %s", verifyOK.Code, verifyOK.Body.String())
	}
	var verified api.VerifyPublicReviewResponse
	_ = json.NewDecoder(verifyOK.Body).Decode(&verified)
	if verified.GuestToken == "" || verified.GuestName != "Client VIP" {
		t.Fatalf("unexpected verify response: %+v", verified)
	}
	encodedClaims, _, _ := strings.Cut(verified.GuestToken, ".")
	rawClaims, err := base64.RawURLEncoding.DecodeString(encodedClaims)
	if err != nil || strings.Contains(string(rawClaims), teamID) || strings.Contains(string(rawClaims), topic1.Id.String()) {
		t.Fatal("guest claims expose internal team or topic identifiers")
	}

	// Unauthenticated public GET without bearer token -> 401.
	if rec := doPublicRequest(t, handler, http.MethodGet, "/api/v1/public/review/"+link1Resp.ShareToken, nil, "", aliceCookie); rec.Code != http.StatusUnauthorized {
		t.Fatalf("public GET without bearer (with session cookie) = %d, want 401", rec.Code)
	}

	// Authenticated public GET succeeds and leaks zero sensitive fields.
	pubGet := doPublicRequest(t, handler, http.MethodGet, "/api/v1/public/review/"+link1Resp.ShareToken, nil, verified.GuestToken, aliceCookie)
	if pubGet.Code != http.StatusOK {
		t.Fatalf("public GET = %d: %s", pubGet.Code, pubGet.Body.String())
	}
	rawPubBody := pubGet.Body.String()
	for _, forbiddenField := range []string{`"teamId"`, `"repoId"`, `"workspaceId"`, `"memberId"`, `"accessCodeHash"`, `"tokenHash"`, `"alice-syn@hymn.dev"`} {
		if strings.Contains(rawPubBody, forbiddenField) {
			t.Fatalf("public GET leaked forbidden field %s in payload: %s", forbiddenField, rawPubBody)
		}
	}

	// Cross-topic candidate pin rejected (404).
	if rec := doPublicRequest(t, handler, http.MethodPost, "/api/v1/public/review/"+link1Resp.ShareToken+"/pins", map[string]any{
		"candidateId": otherCand.Id.String(), "xPct": 15, "yPct": 25, "body": "Cross-topic attempt",
	}, verified.GuestToken); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-topic guest pin = %d, want 404", rec.Code)
	}

	// Valid guest pin & vote succeed.
	guestPinRec := doPublicRequest(t, handler, http.MethodPost, "/api/v1/public/review/"+link1Resp.ShareToken+"/pins", map[string]any{
		"candidateId": candA.Id.String(), "xPct": 44, "yPct": 55, "body": "Love the headline contrast",
	}, verified.GuestToken)
	if guestPinRec.Code != http.StatusCreated {
		t.Fatalf("guest pin = %d: %s", guestPinRec.Code, guestPinRec.Body.String())
	}
	guestVoteRec := doPublicRequest(t, handler, http.MethodPut, "/api/v1/public/review/"+link1Resp.ShareToken+"/vote", map[string]any{
		"candidateId": candA.Id.String(), "voted": true,
	}, verified.GuestToken)
	if guestVoteRec.Code != http.StatusOK {
		t.Fatalf("guest vote = %d: %s", guestVoteRec.Code, guestVoteRec.Body.String())
	}

	// Team member guest-feedback endpoint surfaces guest pin and vote count.
	fbRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/arena/topics/"+topic1.Id.String()+"/guest-feedback", nil, aliceCookie)
	if fbRec.Code != http.StatusOK {
		t.Fatalf("GET guest-feedback = %d: %s", fbRec.Code, fbRec.Body.String())
	}
	var fb api.ArenaGuestFeedbackResponse
	_ = json.NewDecoder(fbRec.Body).Decode(&fb)
	if len(fb.Pins) != 1 || len(fb.VoteTotals) != 1 || fb.VoteTotals[0].GuestVoteCount != 1 {
		t.Fatalf("unexpected guest-feedback = %+v", fb)
	}

	// Create link 2 with allowPins=false, allowVotes=false -> guest pin/vote fail 403 POLICY_BLOCKED.
	createLink2 := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+topic1.Id.String()+"/share-links", map[string]any{
		"label": "Read-only Link", "accessCode": "4242", "allowPins": false, "allowVotes": false,
	}, aliceCookie)
	var link2Resp api.CreateArenaShareLinkResponse
	_ = json.NewDecoder(createLink2.Body).Decode(&link2Resp)
	v2Rec := doPublicRequest(t, handler, http.MethodPost, "/api/v1/public/review/"+link2Resp.ShareToken+"/verify", map[string]string{
		"guestName": "Observer", "accessCode": "4242",
	}, "")
	var v2 api.VerifyPublicReviewResponse
	_ = json.NewDecoder(v2Rec.Body).Decode(&v2)

	if rec := doPublicRequest(t, handler, http.MethodPost, "/api/v1/public/review/"+link2Resp.ShareToken+"/pins", map[string]any{
		"candidateId": candA.Id.String(), "body": "Blocked pin",
	}, v2.GuestToken); rec.Code != http.StatusForbidden {
		t.Fatalf("guest pin when allowPins=false = %d, want 403", rec.Code)
	}
	if rec := doPublicRequest(t, handler, http.MethodPut, "/api/v1/public/review/"+link2Resp.ShareToken+"/vote", map[string]any{
		"candidateId": candA.Id.String(), "voted": true,
	}, v2.GuestToken); rec.Code != http.StatusForbidden {
		t.Fatalf("guest vote when allowVotes=false = %d, want 403", rec.Code)
	}

	// Token cross-link mismatch rejected (403).
	if rec := doPublicRequest(t, handler, http.MethodGet, "/api/v1/public/review/"+link1Resp.ShareToken, nil, v2.GuestToken); rec.Code != http.StatusForbidden {
		t.Fatalf("token cross-link mismatch = %d, want 403", rec.Code)
	}

	// Two earlier cooldowns already consumed ten guesses. A successful review
	// cannot reset the lifetime budget.
	for range 5 {
		doPublicRequest(t, handler, http.MethodPost, "/api/v1/public/review/"+link1Resp.ShareToken+"/verify", map[string]string{
			"guestName": "Client VIP", "accessCode": wrongCode,
		}, "")
	}
	now = now.Add(16 * time.Minute)
	if rec := doPublicRequest(t, handler, http.MethodPost, "/api/v1/public/review/"+link1Resp.ShareToken+"/verify", map[string]string{
		"guestName": "Client VIP", "accessCode": link1Resp.AccessCode,
	}, ""); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("exhausted share link budget = %d, want 429", rec.Code)
	}

	// Disabling shareable_review_link immediately blocks active link 2 (404).
	if rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/shareable_review_link", map[string]bool{"enabled": false}, aliceCookie); rec.Code != http.StatusOK {
		t.Fatalf("disable shareable_review_link = %d", rec.Code)
	}
	if rec := doPublicRequest(t, handler, http.MethodGet, "/api/v1/public/review/"+link2Resp.ShareToken, nil, v2.GuestToken); rec.Code != http.StatusNotFound {
		t.Fatalf("public GET with capability disabled = %d, want 404", rec.Code)
	}
	// Re-enable shareable_review_link -> link 2 accessible again until revoked or expired.
	if rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/shareable_review_link", map[string]bool{"enabled": true}, aliceCookie); rec.Code != http.StatusOK {
		t.Fatalf("re-enable shareable_review_link = %d", rec.Code)
	}

	// Revoke link 1 -> fails closed immediately (404).
	if rec := doJSONRequest(t, handler, http.MethodDelete, "/api/v1/teams/"+teamID+"/arena/topics/"+topic1.Id.String()+"/share-links/"+link1Resp.Link.Id.String(), nil, aliceCookie); rec.Code != http.StatusNoContent {
		t.Fatalf("revoke link1 = %d", rec.Code)
	}
	if rec := doPublicRequest(t, handler, http.MethodGet, "/api/v1/public/review/"+link1Resp.ShareToken, nil, verified.GuestToken); rec.Code != http.StatusNotFound {
		t.Fatalf("public GET after revoke = %d, want 404", rec.Code)
	}

	// Expire link 2 by advancing clock -> fails closed immediately (404).
	now = now.Add(25 * time.Hour)
	if rec := doPublicRequest(t, handler, http.MethodGet, "/api/v1/public/review/"+link2Resp.ShareToken, nil, v2.GuestToken); rec.Code != http.StatusNotFound {
		t.Fatalf("public GET after expiry = %d, want 404", rec.Code)
	}
	// Ensure store.ErrNotFound helper usage check doesn't complain.
	_ = store.ErrNotFound
}
