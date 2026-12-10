package api_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/api"
	"github.com/hymn-dev/hymn/apps/server/internal/crypto"
	"github.com/hymn-dev/hymn/apps/server/internal/platform/config"
)

func TestSlice12ReplayAndBugToAIFix(t *testing.T) {
	t.Parallel()

	sealer, err := crypto.NewAESGCMSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	if err != nil {
		t.Fatalf("NewAESGCMSealer err = %v", err)
	}
	repo := newFakeRepo()
	gitAd := &fakeGitAdapter{}
	wsAd := &fakeWorkspaceAdapter{}
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

	srv := api.NewServer(api.ServerOptions{
		Domain:           "hymn.test",
		Version:          "0.3.0-test",
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		Sealer:           sealer,
		GitAdapter:       gitAd,
		WorkspaceAdapter: wsAd,
		RegistrationMode: config.RegistrationOpen,
		TrustedOrigins:   []string{"http://localhost:5173"},
		Now:              func() time.Time { return now },
	})
	handler := api.NewHTTPHandler(srv)

	// 1. Capabilities catalog reports 31 shipped capabilities with rrweb_replay & bug_to_ai_fix default off.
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
			if (item.Key == api.CapabilityKeyRrwebReplay || item.Key == api.CapabilityKeyBugToAiFix) && item.DefaultEnabled {
				t.Fatalf("%s must have DefaultEnabled=false", item.Key)
			}
		}
	}
	if len(shippedKeys) < 31 || !slices.Contains(shippedKeys, "rrweb_replay") || !slices.Contains(shippedKeys, "bug_to_ai_fix") {
		t.Fatalf("shippedKeys = %v (len=%d), want >= 31 including rrweb_replay and bug_to_ai_fix", shippedKeys, len(shippedKeys))
	}

	// 2. Register Owner (Alice), Member (Bob), Outsider (Eve), and Second Team Owner (Alice team2).
	regA := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "alice-s12@hymn.dev", "displayName": "Alice Owner", "password": "super-secret-password",
	})
	cookieA := sessionCookieFromRec(t, regA)
	regB := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "bob-s12@hymn.dev", "displayName": "Bob Dev", "password": "super-secret-password",
	})
	cookieB := sessionCookieFromRec(t, regB)
	regE := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "eve-s12@hymn.dev", "displayName": "Eve Outsider", "password": "super-secret-password",
	})
	cookieE := sessionCookieFromRec(t, regE)

	teamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "Replay-AI-Team", "gitProvider": "github", "modelAuthMode": "byos", "byosAccountSharing": "strict_personal",
	}, cookieA)
	var team api.Team
	_ = json.NewDecoder(teamRec.Body).Decode(&team)
	teamID := team.Id.String()

	team2Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "Other-Team", "gitProvider": "github", "modelAuthMode": "byos",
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
		"name": "acme/web", "owner": "acme", "repoName": "web", "remoteUrl": "https://github.com/acme/web",
	}, cookieA)
	var connectedRepo api.GitRepository
	_ = json.NewDecoder(repoRec.Body).Decode(&connectedRepo)
	repoID := connectedRepo.Id.String()

	otherRepoRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+team2ID+"/repos", map[string]string{
		"name": "other/repo", "owner": "other", "repoName": "repo", "remoteUrl": "https://github.com/other/repo",
	}, cookieE)
	var otherRepo api.GitRepository
	_ = json.NewDecoder(otherRepoRec.Body).Decode(&otherRepo)
	otherRepoID := otherRepo.Id.String()

	// Enable bug_floating_ball ONLY first (rrweb_replay=off, bug_to_ai_fix=off).
	if rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/bug_floating_ball", map[string]bool{"enabled": true}, cookieA); rec.Code != http.StatusOK {
		t.Fatalf("enable bug_floating_ball = %d", rec.Code)
	}

	// 3. SDK Zero-Cost Check: rrweb_replay=off emits ZERO replay recorder code or 60s badge.
	sdkOffRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/bug-ball/sdk.js?teamId="+teamID+"&slug=arena-demo", nil)
	if sdkOffRec.Code != http.StatusOK {
		t.Fatalf("GET /bug-ball/sdk.js (rrweb off) = %d", sdkOffRec.Code)
	}
	sdkOffBody := sdkOffRec.Body.String()
	for _, forbidden := range []string{"REPLAY_WINDOW_MS", "MutationObserver", "Report Bug · 60s", "replayEventsJson", "utf8ByteLength", "recordInputOrChange", "eval(", "innerHTML"} {
		if strings.Contains(sdkOffBody, forbidden) {
			t.Fatalf("rrweb_replay=off SDK must not contain %q", forbidden)
		}
	}
	for _, requiredOff := range []string{
		"scrubFullUrl(window.location.href)",
		`(arguments[1] && arguments[1].method) || (arguments[0] && arguments[0].method) || "GET"`,
		`[data-hymn-private]`,
		`input[type="password"]`,
	} {
		if !strings.Contains(sdkOffBody, requiredOff) {
			t.Fatalf("rrweb_replay=off SDK missing %q", requiredOff)
		}
	}

	// 4. POST /bugs capability gate: non-empty replayEventsJson returns 403 CAPABILITY_DISABLED when rrweb_replay=off.
	gatedBugRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bugs", map[string]any{
		"title":            "Blocked replay",
		"replayEventsJson": `[{"type":"click","timestamp":1000}]`,
	}, cookieA)
	if gatedBugRec.Code != http.StatusForbidden {
		t.Fatalf("POST /bugs with replay when rrweb_replay=off = %d, want 403", gatedBugRec.Code)
	}

	// Empty / whitespace-only empty array replayEventsJson still succeeds (201) when rrweb_replay=off.
	for _, emptyReplay := range []string{"[]", " [ ] ", "[\n]"} {
		wsBugRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bugs", map[string]any{
			"repoId":           repoID,
			"title":            "Plain bug empty replay",
			"replayEventsJson": emptyReplay,
		}, cookieA)
		if wsBugRec.Code != http.StatusCreated {
			t.Fatalf("POST /bugs with empty replay %q when rrweb_replay=off = %d: %s", emptyReplay, wsBugRec.Code, wsBugRec.Body.String())
		}
		var wsBug api.BugReport
		_ = json.NewDecoder(wsBugRec.Body).Decode(&wsBug)
		if wsBug.ReplayEventsJson != "[]" {
			t.Fatalf("expected ReplayEventsJson == [], got %q", wsBug.ReplayEventsJson)
		}
	}
	plainBugRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bugs", map[string]any{
		"repoId":           repoID,
		"title":            "Plain bug without replay",
		"replayEventsJson": "[]",
	}, cookieA)
	if plainBugRec.Code != http.StatusCreated {
		t.Fatalf("POST /bugs without replay = %d: %s", plainBugRec.Code, plainBugRec.Body.String())
	}

	// 5. Enable rrweb_replay and verify SDK includes 60s ring buffer + password masking.
	if rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/rrweb_replay", map[string]bool{"enabled": true}, cookieA); rec.Code != http.StatusOK {
		t.Fatalf("enable rrweb_replay = %d", rec.Code)
	}
	sdkOnRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/bug-ball/sdk.js?teamId="+teamID+"&slug=arena-demo", nil)
	if sdkOnRec.Code != http.StatusOK {
		t.Fatalf("GET /bug-ball/sdk.js (rrweb on) = %d", sdkOnRec.Code)
	}
	sdkOnBody := sdkOnRec.Body.String()
	for _, required := range []string{
		"REPLAY_WINDOW_MS",
		"MutationObserver",
		"Report Bug · 60s",
		"replayEventsJson",
		"isSensitiveInput",
		"[REDACTED]",
		"utf8ByteLength",
		"TextEncoder",
		`addEventListener("change", recordInputOrChange, true)`,
		"scrubFullUrl(window.location.href)",
		`[data-hymn-private]`,
		`input[type="password"]`,
	} {
		if !strings.Contains(sdkOnBody, required) {
			t.Fatalf("rrweb_replay=on SDK missing %q", required)
		}
	}
	if strings.Contains(sdkOnBody, "eval(") || strings.Contains(sdkOnBody, "innerHTML") {
		t.Fatalf("rrweb_replay=on SDK must not contain eval() or innerHTML")
	}

	// 6. POST /bugs malformed replay payloads return 400 INVALID_ARGUMENT.
	for name, badReplay := range map[string]string{
		"non_array": `{"type":"click","timestamp":1000}`,
		"nan":       `[{"type":"click","timestamp":NaN}]`,
		"bad_type":  `[{"type":"bogus","timestamp":1000}]`,
		"oversized": "[" + strings.Repeat(`{"type":"click","timestamp":1000,"target":"btn"},`, 14000) + `{"type":"click","timestamp":1000}]`,
	} {
		badRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bugs", map[string]any{
			"title":            "Bad replay " + name,
			"replayEventsJson": badReplay,
		}, cookieA)
		if badRec.Code != http.StatusBadRequest {
			t.Fatalf("bad replay %s = %d, want 400: %s", name, badRec.Code, badRec.Body.String())
		}
	}

	// 7. POST /bugs with valid 60s+ replay clamps window, scrubs secrets/PII, and returns full sanitized detail.
	rawReplay := `[
		{"type":"snapshot","timestamp":1000,"url":"https://user:oldpass@app.hymn.test/login?token=oldtok"},
		{"type":"snapshot","timestamp":15000,"url":"https://app.hymn.test/checkout?token=secret_q&keep=1","viewport":"390x844"},
		{"type":"input","timestamp":25000,"inputType":"password","target":"#pwd","value":"SuperSecretPass123!"},
		{"type":"click","timestamp":35000,"target":"button#pay","x":180,"y":600},
		{"type":"network","timestamp":45000,"method":"POST","url":"https://api.hymn.test/orders?api_key=key_secret","status":500,"headers":{"Authorization":"Bearer eyJ_secret_jwt"}},
		{"type":"console","timestamp":75000,"level":"error","message":"Order failed with sk-ant-secret12345678 postgres://u:p@db.internal/prod"}
	]`
	createBugRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bugs", map[string]any{
		"repoId":            repoID,
		"title":             "Checkout crashes on pay submit",
		"priority":          "urgent",
		"branchName":        "arena/checkout-v2",
		"commitSha":         "deadbeef1234",
		"previewUrl":        "https://arena.preview.hymn.test/checkout?token=preview_tok",
		"viewport":          "390x844",
		"reproSteps":        "Click Pay",
		"screenshotDataUrl": "data:image/png;base64,iVBORw0KGgo=",
		"consoleErrorsJson": `[{"message":"Boom sk-1234567890abcdef"}]`,
		"networkErrorsJson": `[{"url":"https://api.hymn.test/orders?token=net_tok","status":500}]`,
		"replayEventsJson":  rawReplay,
	}, cookieA)
	if createBugRec.Code != http.StatusCreated {
		t.Fatalf("POST /bugs with replay = %d: %s", createBugRec.Code, createBugRec.Body.String())
	}
	var createdBug api.BugReport
	_ = json.NewDecoder(createBugRec.Body).Decode(&createdBug)
	if createdBug.ReplayEventCount != 5 || createdBug.ReplayDurationMs != 60000 {
		t.Fatalf("createdBug replay count=%d duration=%d, want 5 and 60000", createdBug.ReplayEventCount, createdBug.ReplayDurationMs)
	}
	if createdBug.ReplaySummary == "" || createdBug.AiFixStatus != api.BugAIFixStatusNone {
		t.Fatalf("unexpected createdBug replaySummary=%q aiFixStatus=%q", createdBug.ReplaySummary, createdBug.AiFixStatus)
	}
	for _, secret := range []string{"oldpass", "secret_q", "SuperSecretPass123!", "key_secret", "eyJ_secret_jwt", "sk-ant-secret12345678", "u:p@db.internal", "sk-1234567890abcdef", "net_tok", "preview_tok"} {
		if strings.Contains(createBugRec.Body.String(), secret) {
			t.Fatalf("POST /bugs response leaked secret %q: %s", secret, createBugRec.Body.String())
		}
	}

	// 8. GET /bugs returns lightweight payload (replayEventsJson == "[]") while preserving counts & summary;
	// GET /bugs/{bugId} returns full sanitized replayEventsJson.
	listRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/bugs", nil, cookieA)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /bugs = %d", listRec.Code)
	}
	var listResp api.BugReportListResponse
	_ = json.NewDecoder(listRec.Body).Decode(&listResp)
	var listedBug *api.BugReport
	for i := range listResp.Items {
		if listResp.Items[i].Id == createdBug.Id {
			listedBug = &listResp.Items[i]
			break
		}
	}
	if listedBug == nil {
		t.Fatalf("created bug missing from GET /bugs")
	}
	if listedBug.ReplayEventsJson != "[]" || listedBug.ReplayEventCount != 5 || listedBug.ReplayDurationMs != 60000 || listedBug.ReplaySummary == "" {
		t.Fatalf("GET /bugs should omit heavy replayEventsJson while keeping metadata: %+v", *listedBug)
	}
	getRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/bugs/"+createdBug.Id.String(), nil, cookieA)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /bugs/{bugId} = %d", getRec.Code)
	}
	var gotBug api.BugReport
	_ = json.NewDecoder(getRec.Body).Decode(&gotBug)
	if gotBug.ReplayEventsJson == "[]" || !strings.Contains(gotBug.ReplayEventsJson, "button#pay") {
		t.Fatalf("GET /bugs/{bugId} missing full replay events: %s", gotBug.ReplayEventsJson)
	}

	// 9. bug_to_ai_fix disabled -> 403 CAPABILITY_DISABLED.
	bugID := createdBug.Id.String()
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bugs/"+bugID+"/ai-fix", map[string]any{}, cookieA); rec.Code != http.StatusForbidden {
		t.Fatalf("disabled POST /ai-fix = %d, want 403", rec.Code)
	}
	if rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/bugs/"+bugID+"/ai-fix", map[string]any{"status": "ready_for_retest"}, cookieA); rec.Code != http.StatusForbidden {
		t.Fatalf("disabled PATCH /ai-fix = %d, want 403", rec.Code)
	}

	// Enable bug_to_ai_fix & tree_acl to test ACL boundaries cleanly.
	for _, capKey := range []string{"bug_to_ai_fix", "tree_acl", "access_resource_map"} {
		if rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+capKey, map[string]bool{"enabled": true}, cookieA); rec.Code != http.StatusOK {
			t.Fatalf("enable %s = %d", capKey, rec.Code)
		}
	}

	// Cross-team caller Eve -> 403.
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bugs/"+bugID+"/ai-fix", map[string]any{}, cookieE); rec.Code != http.StatusForbidden {
		t.Fatalf("outsider POST /ai-fix = %d, want 403", rec.Code)
	}

	// ACL checks: Bob with /team/qa=read or /team/code=read -> 403.
	ovRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/acl/overview", nil, cookieA)
	var ov api.AclOverviewResponse
	_ = json.NewDecoder(ovRec.Body).Decode(&ov)
	nodeIDByPath := make(map[string]string)
	for _, n := range ov.Nodes {
		nodeIDByPath[n.Path] = n.Id.String()
	}
	for _, entry := range []map[string]any{
		{"nodeId": nodeIDByPath["/team/qa"], "subjectType": "member", "memberId": bobMemberID, "permission": "read"},
		{"nodeId": nodeIDByPath["/team/code"], "subjectType": "member", "memberId": bobMemberID, "permission": "use"},
	} {
		_ = doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", entry, cookieA)
	}
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bugs/"+bugID+"/ai-fix", map[string]any{}, cookieB); rec.Code != http.StatusForbidden {
		t.Fatalf("Bob with /team/qa=read POST /ai-fix = %d, want 403", rec.Code)
	}

	// Upgrade /team/qa=use, downgrade /team/code=read -> 403.
	for _, entry := range []map[string]any{
		{"nodeId": nodeIDByPath["/team/qa"], "subjectType": "member", "memberId": bobMemberID, "permission": "use"},
		{"nodeId": nodeIDByPath["/team/code"], "subjectType": "member", "memberId": bobMemberID, "permission": "read"},
	} {
		_ = doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", entry, cookieA)
	}
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bugs/"+bugID+"/ai-fix", map[string]any{}, cookieB); rec.Code != http.StatusForbidden {
		t.Fatalf("Bob with /team/code=read POST /ai-fix = %d, want 403", rec.Code)
	}
	// Restore /team/code=use for Bob.
	_ = doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]any{
		"nodeId": nodeIDByPath["/team/code"], "subjectType": "member", "memberId": bobMemberID, "permission": "use",
	}, cookieA)

	// Cross-team repoId & disabled/cross-team blueprintId rejected.
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bugs/"+bugID+"/ai-fix", map[string]any{
		"repoId": otherRepoID,
	}, cookieB); rec.Code != http.StatusBadRequest {
		t.Fatalf("cross-team repoId POST /ai-fix = %d, want 400", rec.Code)
	}
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bugs/"+bugID+"/ai-fix", map[string]any{
		"blueprintId": uuid.NewString(),
	}, cookieB); rec.Code != http.StatusForbidden {
		t.Fatalf("disabled workspace_blueprints POST /ai-fix = %d, want 403", rec.Code)
	}

	// 10. Handoff with launchDesk=false -> status="queued", fix/bug-... branch created, redacted prompt, task todo -> in_progress.
	queuedRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bugs/"+bugID+"/ai-fix", map[string]any{
		"harnessType":  "codex",
		"instructions": "Add regression test and Bearer tok_inst_secret guard",
		"launchDesk":   false,
	}, cookieB)
	if queuedRec.Code != http.StatusOK {
		t.Fatalf("queued POST /ai-fix = %d: %s", queuedRec.Code, queuedRec.Body.String())
	}
	var queuedResp api.HandoffBugToAIFixResponse
	_ = json.NewDecoder(queuedRec.Body).Decode(&queuedResp)
	if queuedResp.Bug.AiFixStatus != api.BugAIFixStatusQueued ||
		queuedResp.Workspace != nil ||
		!strings.HasPrefix(queuedResp.BranchName, "fix/bug-") ||
		queuedResp.Task.Status != api.InProgress ||
		queuedResp.Task.BranchName != queuedResp.BranchName {
		t.Fatalf("unexpected queued response = %+v", queuedResp)
	}
	if strings.Contains(queuedResp.PromptSummary, "tok_inst_secret") || strings.Contains(queuedResp.PromptSummary, "data:image/") {
		t.Fatalf("promptSummary leaked instruction secret or base64 data URL: %s", queuedResp.PromptSummary)
	}
	if !strings.Contains(queuedResp.PromptSummary, "button#pay") || !strings.Contains(queuedResp.PromptSummary, "Screenshot Attached: true") {
		t.Fatalf("promptSummary missing replay timeline or screenshot flag: %s", queuedResp.PromptSummary)
	}
	if !slices.Contains(gitAd.createdBranch, queuedResp.BranchName) {
		t.Fatalf("gitAdapter.CreateBranch not called with %s (got %v)", queuedResp.BranchName, gitAd.createdBranch)
	}

	// 11. my_desk_cli gate when launchDesk=true -> 403 if disabled; re-enable -> 200 status="running" + workspace launched.
	_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/my_desk_cli", map[string]bool{"enabled": false}, cookieA)
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bugs/"+bugID+"/ai-fix", map[string]any{
		"launchDesk": true,
	}, cookieB); rec.Code != http.StatusForbidden {
		t.Fatalf("launchDesk=true with my_desk_cli=off = %d, want 403", rec.Code)
	}
	_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/my_desk_cli", map[string]bool{"enabled": true}, cookieA)

	// Bob lacks /team/workspaces write -> launchDesk=true returns 403 ACL_DENIED; grant /team/workspaces=use -> 200.
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bugs/"+bugID+"/ai-fix", map[string]any{
		"harnessType": "claude_code",
		"launchDesk":  true,
	}, cookieB); rec.Code != http.StatusForbidden {
		t.Fatalf("launchDesk=true without /team/workspaces write = %d, want 403", rec.Code)
	}
	_ = doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]any{
		"nodeId": nodeIDByPath["/team/workspaces"], "subjectType": "member", "memberId": bobMemberID, "permission": "use",
	}, cookieA)

	runRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bugs/"+bugID+"/ai-fix", map[string]any{
		"harnessType": "claude_code",
		"launchDesk":  true,
	}, cookieB)
	if runRec.Code != http.StatusOK {
		t.Fatalf("running POST /ai-fix = %d: %s", runRec.Code, runRec.Body.String())
	}
	var runResp api.HandoffBugToAIFixResponse
	_ = json.NewDecoder(runRec.Body).Decode(&runResp)
	if runResp.Bug.AiFixStatus != api.BugAIFixStatusRunning || runResp.Workspace == nil || runResp.Bug.AiFixWorkspaceId == nil {
		t.Fatalf("expected running status and launched workspace, got %+v", runResp)
	}
	if runResp.Task.WorkspaceId == nil || *runResp.Task.WorkspaceId != runResp.Workspace.Id {
		t.Fatalf("expected task linked to workspace %s, got %+v", runResp.Workspace.Id, runResp.Task)
	}

	// 12. Duplicate dispatch while aiFixStatus=="running" -> 409 CONFLICT.
	if dupRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bugs/"+bugID+"/ai-fix", map[string]any{
		"launchDesk": false,
	}, cookieA); dupRec.Code != http.StatusConflict {
		t.Fatalf("duplicate dispatch while running = %d, want 409", dupRec.Code)
	}

	// 13. Concurrent dispatch race test on plain bug: two goroutines race with launchDesk=true -> 1 succeeds (200), 1 conflicts (409).
	var plainBug api.BugReport
	_ = json.NewDecoder(plainBugRec.Body).Decode(&plainBug)
	plainBugID := plainBug.Id.String()
	startGate := make(chan struct{})
	var raceWG sync.WaitGroup
	raceCodes := make(chan int, 2)
	for range 2 {
		raceWG.Add(1)
		go func() {
			defer raceWG.Done()
			<-startGate
			rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bugs/"+plainBugID+"/ai-fix", map[string]any{
				"launchDesk": true,
			}, cookieA)
			raceCodes <- rec.Code
		}()
	}
	close(startGate)
	raceWG.Wait()
	close(raceCodes)
	okCount, conflictCount := 0, 0
	for code := range raceCodes {
		switch code {
		case http.StatusOK:
			okCount++
		case http.StatusConflict:
			conflictCount++
		default:
			t.Fatalf("unexpected concurrent ai-fix status %d", code)
		}
	}
	if okCount != 1 || conflictCount != 1 {
		t.Fatalf("concurrent ai-fix ok=%d conflict=%d, want 1 and 1", okCount, conflictCount)
	}

	// 14. PATCH /bugs/{bugId}/ai-fix: SSRF previewUrl rejected (400), invalid status rejected (400), valid ready_for_retest succeeds (200).
	for _, badPreview := range []string{"http://127.0.0.1:8080/retest", "http://169.254.169.254/latest", "javascript:alert(1)"} {
		badPatch := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/bugs/"+bugID+"/ai-fix", map[string]any{
			"status":     "ready_for_retest",
			"previewUrl": badPreview,
		}, cookieB)
		if badPatch.Code != http.StatusBadRequest {
			t.Fatalf("SSRF previewUrl %q PATCH /ai-fix = %d, want 400", badPreview, badPatch.Code)
		}
	}
	if badStatus := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/bugs/"+bugID+"/ai-fix", map[string]any{
		"status": "none",
	}, cookieB); badStatus.Code != http.StatusBadRequest {
		t.Fatalf("status=none PATCH /ai-fix = %d, want 400", badStatus.Code)
	}

	retestPatch := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/bugs/"+bugID+"/ai-fix", map[string]any{
		"status":     "ready_for_retest",
		"previewUrl": "https://fix-bug-2.preview.hymn.test/checkout",
	}, cookieB)
	if retestPatch.Code != http.StatusOK {
		t.Fatalf("valid PATCH /ai-fix = %d: %s", retestPatch.Code, retestPatch.Body.String())
	}
	var retestBug api.BugReport
	_ = json.NewDecoder(retestPatch.Body).Decode(&retestBug)
	if retestBug.AiFixStatus != api.BugAIFixStatusReadyForRetest || retestBug.AiFixPreviewUrl != "https://fix-bug-2.preview.hymn.test/checkout" {
		t.Fatalf("unexpected retestBug = %+v", retestBug)
	}

	// 15. Fail-closed 503 SOURCE_UNAVAILABLE when Git adapter fails.
	gitAd.branchErr = http.ErrServerClosed
	failGitRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bugs/"+bugID+"/ai-fix", map[string]any{
		"launchDesk": false,
	}, cookieB)
	if failGitRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("git failure POST /ai-fix = %d, want 503", failGitRec.Code)
	}
}
