package api_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/api"
	"github.com/hymn-dev/hymn/apps/server/internal/crypto"
	"github.com/hymn-dev/hymn/apps/server/internal/platform/config"
)

func signCIWebhookPayload(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func doRawHTTPRequest(t *testing.T, handler http.Handler, method, path string, body []byte, headers map[string]string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestSlice7HybridArtifactsQADeskAndBugBall(t *testing.T) {
	t.Parallel()

	sealer, err := crypto.NewAESGCMSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	if err != nil {
		t.Fatalf("NewAESGCMSealer err = %v", err)
	}
	repo := newFakeRepo()
	srv := api.NewServer(api.ServerOptions{
		Domain:           "hymn.test",
		Version:          "0.2.0-test",
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		Sealer:           sealer,
		GitAdapter:       &fakeGitAdapter{},
		RegistrationMode: config.RegistrationOpen,
		TrustedOrigins:   []string{"http://localhost:5173"},
	})
	handler := api.NewHTTPHandler(srv)

	// 1. Capabilities catalog reports 21 shipped capabilities with qa_desk_view and bug_floating_ball default off.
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
			if item.Key == api.CapabilityKeyQaDeskView || item.Key == api.CapabilityKeyBugFloatingBall {
				if item.DefaultEnabled {
					t.Fatalf("Slice 7 capability %s must have DefaultEnabled=false", item.Key)
				}
			}
		}
	}
	if defaultCount != 10 {
		t.Fatalf("defaultCount = %d, want 10", defaultCount)
	}
	if len(shippedKeys) < 21 || !slices.Contains(shippedKeys, "qa_desk_view") || !slices.Contains(shippedKeys, "bug_floating_ball") {
		t.Fatalf("shippedKeys = %v (len=%d), want >= 21 including qa_desk_view and bug_floating_ball", shippedKeys, len(shippedKeys))
	}

	// 2. Register Owner (Alice), QA/Member (Bob), and Outsider (Eve).
	regA := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "alice-s7@hymn.dev", "displayName": "Alice Owner", "password": "super-secret-password",
	})
	cookieA := sessionCookieFromRec(t, regA)

	regB := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "bob-s7@hymn.dev", "displayName": "Bob QA", "password": "super-secret-password",
	})
	cookieB := sessionCookieFromRec(t, regB)

	regE := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "eve-s7@hymn.dev", "displayName": "Eve Outsider", "password": "super-secret-password",
	})
	cookieE := sessionCookieFromRec(t, regE)

	teamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "QA-Hybrid-Team", "gitProvider": "github", "modelAuthMode": "byos", "byosAccountSharing": "strict_personal",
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

	// Connect repository.
	repoRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/repos", map[string]string{
		"name": "acme/mobile-app", "owner": "acme", "repoName": "mobile-app", "remoteUrl": "https://github.com/acme/mobile-app",
	}, cookieA)
	if repoRec.Code != http.StatusCreated {
		t.Fatalf("POST /repos = %d: %s", repoRec.Code, repoRec.Body.String())
	}
	var connectedRepo api.GitRepository
	_ = json.NewDecoder(repoRec.Body).Decode(&connectedRepo)
	repoID := connectedRepo.Id.String()
	if connectedRepo.HasCiWebhookSecret {
		t.Fatalf("new repo should have hasCiWebhookSecret=false")
	}

	// 3. Day-0 capability gates: qa/previews, bugs, and bug-ball/sdk.js disabled.
	if rec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/qa/previews", nil, cookieA); rec.Code != http.StatusForbidden {
		t.Fatalf("disabled GET /qa/previews = %d, want 403", rec.Code)
	}
	if rec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/bugs", nil, cookieA); rec.Code != http.StatusForbidden {
		t.Fatalf("disabled GET /bugs = %d, want 403", rec.Code)
	}
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bugs", map[string]string{"title": "Nope"}, cookieA); rec.Code != http.StatusForbidden {
		t.Fatalf("disabled POST /bugs = %d, want 403", rec.Code)
	}

	// bug-ball/sdk.js returns harmless disabled comment for invalid UUID, missing teamId, or disabled team.
	for _, path := range []string{
		"/api/v1/bug-ball/sdk.js",
		"/api/v1/bug-ball/sdk.js?teamId=not-a-uuid",
		"/api/v1/bug-ball/sdk.js?teamId=" + teamID,
	} {
		sdkRec := doJSONRequest(t, handler, http.MethodGet, path, nil)
		if sdkRec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", path, sdkRec.Code)
		}
		if !strings.Contains(sdkRec.Body.String(), "disabled") || strings.Contains(sdkRec.Body.String(), "Hymn Bug Ball") {
			t.Fatalf("disabled SDK body for %s = %q", path, sdkRec.Body.String())
		}
	}

	// 4. Create Arena topic & candidate before CI ingestion.
	topicRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics", map[string]any{
		"repoId":     repoID,
		"title":      "Checkout Mobile & Desktop Refresh",
		"baseBranch": "main",
	}, cookieA)
	if topicRec.Code != http.StatusCreated {
		t.Fatalf("POST /arena/topics = %d: %s", topicRec.Code, topicRec.Body.String())
	}
	var topicSummary api.ArenaTopicSummary
	_ = json.NewDecoder(topicRec.Body).Decode(&topicSummary)
	topicID := topicSummary.Id.String()

	candRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+topicID+"/candidates", map[string]any{
		"branchName": "arena/ios-checkout",
		"label":      "iOS Checkout",
	}, cookieA)
	if candRec.Code != http.StatusCreated {
		t.Fatalf("POST /arena/candidates = %d: %s", candRec.Code, candRec.Body.String())
	}
	var cand api.ArenaCandidate
	_ = json.NewDecoder(candRec.Body).Decode(&cand)

	// 5. CI Webhook auth failure cases before secret configured.
	validMobileBody, _ := json.Marshal(map[string]any{
		"branchName":          "arena/ios-checkout",
		"artifactType":        "mobile",
		"status":              "ready",
		"commitSha":           "deadbeef1234",
		"platform":            "ios",
		"screenshots":         []string{"https://cdn.example.com/ios-1.png"},
		"pixelDiffHeatmapUrl": "https://cdn.example.com/ios-diff.png",
		"installBinaryUrl":    "https://cdn.example.com/app.ipa",
	})

	if rec := doRawHTTPRequest(t, handler, http.MethodPost, "/api/v1/ci/artifacts", validMobileBody, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing headers POST /ci/artifacts = %d, want 401", rec.Code)
	}
	if rec := doRawHTTPRequest(t, handler, http.MethodPost, "/api/v1/ci/artifacts", validMobileBody, map[string]string{
		"X-Hymn-Repo-Id":       repoID,
		"X-Hymn-Signature-256": "sha256=" + strings.Repeat("aa", 32),
	}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unconfigured secret POST /ci/artifacts = %d, want 401", rec.Code)
	}

	// Outsider cannot rotate CI secret.
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/repos/"+repoID+"/ci-secret", nil, cookieE); rec.Code != http.StatusForbidden {
		t.Fatalf("outsider POST /ci-secret = %d, want 403", rec.Code)
	}

	// Owner rotates CI secret; secret returned once; GET /repos exposes only hasCiWebhookSecret=true.
	rotRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/repos/"+repoID+"/ci-secret", nil, cookieA)
	if rotRec.Code != http.StatusOK {
		t.Fatalf("POST /ci-secret = %d: %s", rotRec.Code, rotRec.Body.String())
	}
	var rotResp api.RotateCIWebhookSecretResponse
	_ = json.NewDecoder(rotRec.Body).Decode(&rotResp)
	if rotResp.CiWebhookSecret == "" || !rotResp.HasCiWebhookSecret {
		t.Fatalf("unexpected RotateCIWebhookSecretResponse = %+v", rotResp)
	}
	reposListRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/repos", nil, cookieA)
	if strings.Contains(reposListRec.Body.String(), rotResp.CiWebhookSecret) {
		t.Fatalf("GET /repos leaked raw CI webhook secret")
	}
	var reposList api.GitRepositoryListResponse
	_ = json.NewDecoder(reposListRec.Body).Decode(&reposList)
	if len(reposList.Items) != 1 || !reposList.Items[0].HasCiWebhookSecret {
		t.Fatalf("GET /repos items = %+v, want HasCiWebhookSecret=true", reposList.Items)
	}

	// Invalid HMAC signature returns 403 ACL_DENIED.
	badSigRec := doRawHTTPRequest(t, handler, http.MethodPost, "/api/v1/ci/artifacts", validMobileBody, map[string]string{
		"X-Hymn-Repo-Id":       repoID,
		"X-Hymn-Signature-256": "sha256=" + strings.Repeat("00", 32),
	})
	if badSigRec.Code != http.StatusForbidden {
		t.Fatalf("bad signature POST /ci/artifacts = %d, want 403", badSigRec.Code)
	}

	// SSRF URL validation rejects private/loopback/metadata IPs & javascript:/data: across all artifact URL fields.
	ssrfPayloads := []map[string]any{
		{"branchName": "arena/ios-checkout", "artifactType": "web", "status": "ready", "previewUrl": "http://127.0.0.1:8080/internal"},
		{"branchName": "arena/ios-checkout", "artifactType": "mobile", "status": "ready", "pixelDiffHeatmapUrl": "http://169.254.169.254/latest/meta-data"},
		{"branchName": "arena/ios-checkout", "artifactType": "mobile", "status": "ready", "screenshots": []string{"http://10.0.0.8/secret.png"}},
		{"branchName": "arena/ios-checkout", "artifactType": "desktop", "status": "ready", "recordingUrl": "javascript:alert(1)"},
		{"branchName": "arena/ios-checkout", "artifactType": "desktop", "status": "ready", "installBinaryUrl": "data:text/html,<script>alert(1)</script>"},
	}
	for idx, payload := range ssrfPayloads {
		raw, _ := json.Marshal(payload)
		rec := doRawHTTPRequest(t, handler, http.MethodPost, "/api/v1/ci/artifacts", raw, map[string]string{
			"X-Hymn-Repo-Id":       repoID,
			"X-Hymn-Signature-256": signCIWebhookPayload(rotResp.CiWebhookSecret, raw),
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("ssrf payload[%d] status = %d, want 400: %s", idx, rec.Code, rec.Body.String())
		}
	}

	// Valid HMAC-signed mobile artifact ingestion succeeds without session cookie or CSRF Origin headers.
	ingMobileRec := doRawHTTPRequest(t, handler, http.MethodPost, "/api/v1/ci/artifacts", validMobileBody, map[string]string{
		"X-Hymn-Repo-Id":       repoID,
		"X-Hymn-Signature-256": signCIWebhookPayload(rotResp.CiWebhookSecret, validMobileBody),
		"Origin":               "https://ci.github.com",
	})
	if ingMobileRec.Code != http.StatusCreated {
		t.Fatalf("valid mobile POST /ci/artifacts = %d: %s", ingMobileRec.Code, ingMobileRec.Body.String())
	}
	var mobArt api.PreviewArtifact
	_ = json.NewDecoder(ingMobileRec.Body).Decode(&mobArt)
	if mobArt.ArtifactType != api.Mobile || mobArt.Platform != "ios" || len(mobArt.Screenshots) != 1 {
		t.Fatalf("unexpected ingested mobile artifact = %+v", mobArt)
	}

	// Valid HMAC-signed desktop artifact ingestion with topicId auto-creates candidate if absent.
	desktopBody, _ := json.Marshal(map[string]any{
		"topicId":          topicID,
		"branchName":       "arena/macos-desktop",
		"label":            "macOS Electron",
		"artifactType":     "desktop",
		"status":           "ready",
		"commitSha":        "cafe9876",
		"platform":         "macos",
		"screenshots":      []string{"https://cdn.example.com/mac-1.png", "https://cdn.example.com/mac-2.png"},
		"recordingUrl":     "https://cdn.example.com/mac-flow.mp4",
		"installBinaryUrl": "https://cdn.example.com/app.dmg",
	})
	ingDesktopRec := doRawHTTPRequest(t, handler, http.MethodPost, "/api/v1/ci/artifacts", desktopBody, map[string]string{
		"X-Hymn-Repo-Id":       repoID,
		"X-Hymn-Signature-256": signCIWebhookPayload(rotResp.CiWebhookSecret, desktopBody),
	})
	if ingDesktopRec.Code != http.StatusCreated {
		t.Fatalf("valid desktop POST /ci/artifacts = %d: %s", ingDesktopRec.Code, ingDesktopRec.Body.String())
	}
	var deskArt api.PreviewArtifact
	_ = json.NewDecoder(ingDesktopRec.Body).Decode(&deskArt)
	if deskArt.ArtifactType != api.Desktop || deskArt.RecordingUrl == "" || len(deskArt.Screenshots) != 2 {
		t.Fatalf("unexpected ingested desktop artifact = %+v", deskArt)
	}

	// 6. Enable tree_acl, qa_desk_view, and bug_floating_ball; test Tree ACL on ci-secret, /qa/previews, and /bugs.
	for _, capKey := range []string{"tree_acl", "access_resource_map", "qa_desk_view", "bug_floating_ball"} {
		enRec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+capKey, map[string]bool{"enabled": true}, cookieA)
		if enRec.Code != http.StatusOK {
			t.Fatalf("enable %s = %d: %s", capKey, enRec.Code, enRec.Body.String())
		}
	}

	// Fetch ACL overview to get node IDs for /team/code, /team/governance, /team/qa.
	ovRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/acl/overview", nil, cookieA)
	var ov api.AclOverviewResponse
	_ = json.NewDecoder(ovRec.Body).Decode(&ov)
	nodeIDByPath := make(map[string]string)
	for _, n := range ov.Nodes {
		nodeIDByPath[n.Path] = n.Id.String()
	}

	// Give Bob /team/code=deny, /team/governance=manage -> Bob can rotate ci-secret via /team/governance!
	for _, entry := range []map[string]any{
		{"nodeId": nodeIDByPath["/team/code"], "subjectType": "member", "memberId": bobMemberID, "permission": "deny"},
		{"nodeId": nodeIDByPath["/team/governance"], "subjectType": "member", "memberId": bobMemberID, "permission": "manage"},
		{"nodeId": nodeIDByPath["/team/qa"], "subjectType": "member", "memberId": bobMemberID, "permission": "read"},
	} {
		putRec := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", entry, cookieA)
		if putRec.Code != http.StatusOK {
			t.Fatalf("PUT /acl/entries = %d: %s", putRec.Code, putRec.Body.String())
		}
	}

	bobRotRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/repos/"+repoID+"/ci-secret", nil, cookieB)
	if bobRotRec.Code != http.StatusOK {
		t.Fatalf("Bob with /team/governance=manage POST /ci-secret = %d: %s", bobRotRec.Code, bobRotRec.Body.String())
	}

	// Bob has /team/qa=read: can GET /qa/previews & GET /bugs, cannot POST /bugs.
	qaListRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/qa/previews", nil, cookieB)
	if qaListRec.Code != http.StatusOK {
		t.Fatalf("GET /qa/previews = %d: %s", qaListRec.Code, qaListRec.Body.String())
	}
	var qaList api.QAPreviewListResponse
	_ = json.NewDecoder(qaListRec.Body).Decode(&qaList)
	if len(qaList.Items) != 2 {
		t.Fatalf("len(qa/previews) = %d, want 2", len(qaList.Items))
	}

	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bugs", map[string]any{"title": "Read only denied"}, cookieB); rec.Code != http.StatusForbidden {
		t.Fatalf("Bob read-only POST /bugs = %d, want 403", rec.Code)
	}

	// Upgrade Bob to /team/qa=use so he can create bugs.
	putQARec := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]any{
		"nodeId": nodeIDByPath["/team/qa"], "subjectType": "member", "memberId": bobMemberID, "permission": "use",
	}, cookieA)
	if putQARec.Code != http.StatusOK {
		t.Fatalf("upgrade /team/qa = %d", putQARec.Code)
	}

	// CSRF must still reject cross-site POST /bugs.
	csrfRec := doRawHTTPRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bugs", []byte(`{"title":"CSRF test"}`), map[string]string{
		"Origin": "https://evil.test",
	}, cookieB)
	if csrfRec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin POST /bugs = %d, want 403", csrfRec.Code)
	}

	// Bug validation: oversized screenshot > 2MB, SVG screenshot, and non-array JSON fields return 400.
	oversized := "data:image/png;base64," + strings.Repeat("A", (2*1024*1024)+32)
	for name, badPayload := range map[string]map[string]any{
		"oversized_shot":  {"title": "Too big", "screenshotDataUrl": oversized},
		"svg_shot":        {"title": "SVG XSS", "screenshotDataUrl": "data:image/svg+xml;base64,PHN2Zz4="},
		"bad_annotations": {"title": "Bad JSON", "annotationsJson": `{"not":"array"}`},
		"bad_console":     {"title": "Bad console", "consoleErrorsJson": `not-json`},
		"bad_network":     {"title": "Bad net", "networkErrorsJson": `123`},
	} {
		badRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bugs", badPayload, cookieB)
		if badRec.Code != http.StatusBadRequest {
			t.Fatalf("bug validation %s = %d, want 400: %s", name, badRec.Code, badRec.Body.String())
		}
	}

	// Valid POST /bugs atomically creates TaskCard(kind=bug) + BugReport.
	createBugRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bugs", map[string]any{
		"repoId":            repoID,
		"candidateId":       cand.Id.String(),
		"title":             "Pay CTA clipped on 390px iPhone viewport",
		"priority":          "high",
		"commitSha":         "deadbeef1234",
		"previewUrl":        "https://arena-ios.preview.hymn.test/checkout",
		"viewport":          "390x844",
		"userAgent":         "HymnQA/1.0",
		"reproSteps":        "1. Open checkout\n2. Scroll down",
		"screenshotDataUrl": "data:image/png;base64,iVBORw0KGgo=",
		"annotationsJson":   `[{"type":"rect","x":10,"y":20,"w":80,"h":40}]`,
		"consoleErrorsJson": `[{"message":"TypeError: null"}]`,
		"networkErrorsJson": `[{"url":"/api/pay","status":500}]`,
	}, cookieB)
	if createBugRec.Code != http.StatusCreated {
		t.Fatalf("POST /bugs = %d: %s", createBugRec.Code, createBugRec.Body.String())
	}
	var bug api.BugReport
	_ = json.NewDecoder(createBugRec.Body).Decode(&bug)
	if bug.TaskSeqNumber == 0 || bug.TaskStatus != api.Todo || bug.BranchName != "arena/ios-checkout" {
		t.Fatalf("unexpected created bug = %+v", bug)
	}

	// Task appears on GET /tasks with kind="bug" and same taskId.
	tasksRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/tasks", nil, cookieA)
	var taskList api.TaskCardListResponse
	_ = json.NewDecoder(tasksRec.Body).Decode(&taskList)
	foundBugTask := false
	for _, tc := range taskList.Items {
		if tc.Id == bug.TaskId && tc.Kind == api.TaskKindBug {
			foundBugTask = true
		}
	}
	if !foundBugTask {
		t.Fatalf("created bug task %s not found with kind=bug in GET /tasks", bug.TaskId)
	}

	// GET /bugs/{bugId} and GET /bugs?taskId=... return full details; outsider Eve gets 403.
	getBugRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/bugs/"+bug.Id.String(), nil, cookieA)
	if getBugRec.Code != http.StatusOK {
		t.Fatalf("GET /bugs/{bugId} = %d", getBugRec.Code)
	}
	if rec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/bugs/"+bug.Id.String(), nil, cookieE); rec.Code != http.StatusForbidden {
		t.Fatalf("outsider GET /bugs/{bugId} = %d, want 403", rec.Code)
	}
	byTaskRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/bugs?taskId="+bug.TaskId.String(), nil, cookieA)
	var bugList api.BugReportListResponse
	_ = json.NewDecoder(byTaskRec.Body).Decode(&bugList)
	if len(bugList.Items) != 1 || bugList.Items[0].Id != bug.Id {
		t.Fatalf("GET /bugs?taskId = %+v", bugList.Items)
	}

	// GET /qa/previews now reports openBugCount=1 on the iOS candidate.
	qaAfterRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/qa/previews", nil, cookieA)
	var qaAfter api.QAPreviewListResponse
	_ = json.NewDecoder(qaAfterRec.Body).Decode(&qaAfter)
	var iosOpenBugs int32
	for _, item := range qaAfter.Items {
		if item.CandidateId == cand.Id {
			iosOpenBugs = item.OpenBugCount
		}
	}
	if iosOpenBugs != 1 {
		t.Fatalf("iOS candidate openBugCount = %d, want 1", iosOpenBugs)
	}

	// 7. GET /api/v1/bug-ball/sdk.js enabled returns safe DOM vanilla JS widget (no eval, no innerHTML).
	enabledSDKRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/bug-ball/sdk.js?teamId="+teamID+"&slug=arena-ios01", nil)
	if enabledSDKRec.Code != http.StatusOK {
		t.Fatalf("enabled GET /bug-ball/sdk.js = %d", enabledSDKRec.Code)
	}
	if ct := enabledSDKRec.Header().Get("Content-Type"); !strings.Contains(ct, "application/javascript") {
		t.Fatalf("SDK Content-Type = %q", ct)
	}
	if xcto := enabledSDKRec.Header().Get("X-Content-Type-Options"); xcto != "nosniff" {
		t.Fatalf("SDK X-Content-Type-Options = %q", xcto)
	}
	sdkBody := enabledSDKRec.Body.String()
	if !strings.Contains(sdkBody, "Hymn Bug Ball") || !strings.Contains(sdkBody, teamID) || !strings.Contains(sdkBody, "arena-ios01") {
		t.Fatalf("enabled SDK missing expected widget markers")
	}
	if strings.Contains(sdkBody, "eval(") || strings.Contains(sdkBody, "innerHTML") {
		t.Fatalf("enabled SDK must not use eval() or innerHTML")
	}

	// 8. Fail-closed 503 SOURCE_UNAVAILABLE when sealer == nil for ci-secret and POST /ci/artifacts.
	nilSealerSrv := api.NewServer(api.ServerOptions{
		Domain:           "hymn.test",
		Version:          "0.2.0-test",
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		Sealer:           nil,
		RegistrationMode: config.RegistrationOpen,
	})
	nilSealerHandler := api.NewHTTPHandler(nilSealerSrv)
	if rec := doJSONRequest(t, nilSealerHandler, http.MethodPost, "/api/v1/teams/"+teamID+"/repos/"+repoID+"/ci-secret", nil, cookieA); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("sealer=nil POST /ci-secret = %d, want 503", rec.Code)
	}
	if rec := doRawHTTPRequest(t, nilSealerHandler, http.MethodPost, "/api/v1/ci/artifacts", validMobileBody, map[string]string{
		"X-Hymn-Repo-Id":       repoID,
		"X-Hymn-Signature-256": signCIWebhookPayload(rotResp.CiWebhookSecret, validMobileBody),
	}); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("sealer=nil POST /ci/artifacts = %d, want 503", rec.Code)
	}
}
