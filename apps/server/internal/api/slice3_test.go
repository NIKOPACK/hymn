package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/api"
	"github.com/hymn-dev/hymn/apps/server/internal/gitadapter"
	"github.com/hymn-dev/hymn/apps/server/internal/harness"
	"github.com/hymn-dev/hymn/apps/server/internal/platform/config"
)

type fakePreviewRuntime struct {
	destroyed []string
	failID    string
}

func (f *fakePreviewRuntime) DestroyPreview(_ context.Context, containerID string) error {
	if f.failID != "" && containerID == f.failID {
		return errors.New("container daemon unreachable")
	}
	f.destroyed = append(f.destroyed, containerID)
	return nil
}

func newSlice3Server(
	t *testing.T,
	repo *fakeRepo,
	gitAd *fakeGitAdapter,
	wsAd *fakeWorkspaceAdapter,
	previewRt *fakePreviewRuntime,
) http.Handler {
	t.Helper()
	gwAd := &fakeGateway{}
	srv := api.NewServer(api.ServerOptions{
		Domain:                    "hymn.dev",
		Version:                   "0.1.0-test",
		Repo:                      repo,
		ACLEngine:                 acl.NewEgalitarianEngine(repo),
		GatewayAdapter:            gwAd,
		Sealer:                    testSealer(t),
		GitAdapter:                gitAd,
		HarnessAdapter:            harness.NewT3CodeAdapter(gwAd, "http://litellm:4000"),
		WorkspaceAdapter:          wsAd,
		PreviewRuntime:            previewRt,
		RegistrationMode:          config.RegistrationOpen,
		LiteLLMBaseURL:            "http://litellm:4000",
		WorkspaceMaxTotalMemoryMB: 16384,
	})
	return api.NewHTTPHandler(srv)
}

func TestSlice3BranchArenaLifecycleAndCleanup(t *testing.T) {
	repo := newFakeRepo()
	gitAd := &fakeGitAdapter{headSHA: "baseabc123"}
	wsAd := &fakeWorkspaceAdapter{}
	previewRt := &fakePreviewRuntime{}
	h := newSlice3Server(t, repo, gitAd, wsAd, previewRt)

	ownerCookie, teamA := registerAndCreateTeam(t, h, "owner3@hymn.dev", "Alice", "Arena Team", "byos")
	otherCookie, teamB := registerAndCreateTeam(t, h, "other3@hymn.dev", "Other", "Other Team", "byos")

	// Invite Bob into Arena Team.
	invRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/invites", map[string]any{"maxUses": 3}, ownerCookie)
	var inv api.TeamInvite
	_ = json.NewDecoder(invRes.Body).Decode(&inv)
	bobCookie := func() *http.Cookie {
		reg := doJSONRequest(t, h, http.MethodPost, "/api/v1/auth/register", map[string]any{
			"email":       "bob3@hymn.dev",
			"displayName": "Bob",
			"password":    "correct-horse-battery",
		})
		c := sessionCookieFromRec(t, reg)
		if j := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/join", map[string]any{"code": inv.Code}, c); j.Code != http.StatusOK {
			t.Fatalf("bob join = %d", j.Code)
		}
		return c
	}()

	// Connect repository, second repository, & create linked task.
	repoRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/repos", map[string]any{
		"name":      "acme/web",
		"owner":     "acme",
		"repoName":  "web",
		"remoteUrl": "https://github.com/acme/web",
	}, ownerCookie)
	var connectedRepo api.GitRepository
	_ = json.NewDecoder(repoRes.Body).Decode(&connectedRepo)

	repo2Res := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/repos", map[string]any{
		"name":      "acme/other",
		"owner":     "acme",
		"repoName":  "other",
		"remoteUrl": "https://github.com/acme/other",
	}, ownerCookie)
	var otherRepo api.GitRepository
	_ = json.NewDecoder(repo2Res.Body).Decode(&otherRepo)

	taskRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/tasks", map[string]any{
		"repoId": connectedRepo.Id,
		"title":  "Redesign checkout hero",
	}, ownerCookie)
	var linkedTask api.TaskCard
	_ = json.NewDecoder(taskRes.Body).Decode(&linkedTask)

	// Task/repo mismatch must return 400 INVALID_ARGUMENT.
	mismatchTopic := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/arena/topics", map[string]any{
		"title":  "Mismatched Repo",
		"repoId": otherRepo.Id,
		"taskId": linkedTask.Id,
	}, ownerCookie)
	if mismatchTopic.Code != http.StatusBadRequest {
		t.Fatalf("mismatched repoId+taskId = %d, want 400", mismatchTopic.Code)
	}

	// Omitting repoId when linking taskId inherits task.RepoID and captures BaseCommitSha.
	topicRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/arena/topics", map[string]any{
		"title":       "Checkout Hero Redesign",
		"description": "Compare clean layout vs API fast-path",
		"taskId":      linkedTask.Id,
	}, ownerCookie)
	if topicRes.Code != http.StatusCreated {
		t.Fatalf("create topic = %d: %s", topicRes.Code, topicRes.Body.String())
	}
	var topic api.ArenaTopicSummary
	_ = json.NewDecoder(topicRes.Body).Decode(&topic)
	if topic.BaseCommitSha != "baseabc123" || topic.BaseBranch != "main" || topic.RepoId == nil || *topic.RepoId != connectedRepo.Id {
		t.Fatalf("unexpected topic baseline/inherited repo: %+v", topic)
	}

	// Cross-team read must return 403 ACL_DENIED.
	crossTopic := doJSONRequest(t, h, http.MethodGet, "/api/v1/teams/"+teamA.Id.String()+"/arena/topics", nil, otherCookie)
	if crossTopic.Code != http.StatusForbidden {
		t.Fatalf("cross-team list topics = %d, want 403", crossTopic.Code)
	}
	_ = teamB

	// Two members join with distinct candidate branches (Bob launches My Desk too).
	candARes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/arena/topics/"+topic.Id.String()+"/candidates", map[string]any{
		"label":      "Clean Minimal Layout",
		"branchName": "arena/clean-layout",
		"launchDesk": false,
	}, ownerCookie)
	if candARes.Code != http.StatusCreated {
		t.Fatalf("join candidate A = %d: %s", candARes.Code, candARes.Body.String())
	}
	var candA api.ArenaCandidate
	_ = json.NewDecoder(candARes.Body).Decode(&candA)
	if candA.CanonicalPreviewHost != candA.PreviewRouteSlug+".preview.hymn.dev" {
		t.Fatalf("unexpected canonical host %q", candA.CanonicalPreviewHost)
	}
	if len(gitAd.createdBaseSHAs) != 1 || gitAd.createdBaseSHAs[0] != "baseabc123" {
		t.Fatalf("CreateBranch did not receive locked topic BaseCommitSha: %+v", gitAd.createdBaseSHAs)
	}

	// Duplicate branch with launchDesk=true returns 409 CONFLICT BEFORE creating remote branch or provisioning workspace.
	branchesBeforeDup := len(gitAd.createdBranch)
	wsCounterBeforeDup := wsAd.counter
	dupCand := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/arena/topics/"+topic.Id.String()+"/candidates", map[string]any{
		"label":      "Duplicate",
		"branchName": "arena/clean-layout",
		"launchDesk": true,
	}, bobCookie)
	if dupCand.Code != http.StatusConflict {
		t.Fatalf("duplicate branch = %d, want 409", dupCand.Code)
	}
	if len(gitAd.createdBranch) != branchesBeforeDup || wsAd.counter != wsCounterBeforeDup {
		t.Fatalf("duplicate branch caused side effects: branches %d->%d, workspaces %d->%d",
			branchesBeforeDup, len(gitAd.createdBranch), wsCounterBeforeDup, wsAd.counter)
	}

	candBRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/arena/topics/"+topic.Id.String()+"/candidates", map[string]any{
		"label":      "Fast API Path",
		"branchName": "arena/fast-api",
		"launchDesk": true,
	}, bobCookie)
	if candBRes.Code != http.StatusCreated {
		t.Fatalf("join candidate B = %d: %s", candBRes.Code, candBRes.Body.String())
	}
	var candB api.ArenaCandidate
	_ = json.NewDecoder(candBRes.Body).Decode(&candB)
	if candB.WorkspaceId == nil {
		t.Fatalf("expected WorkspaceId populated when launchDesk=true")
	}

	// Third candidate whose preview destroy will intentionally fail during cleanup.
	candCRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/arena/topics/"+topic.Id.String()+"/candidates", map[string]any{
		"label":      "Third Variant",
		"branchName": "arena/third-variant",
	}, bobCookie)
	var candC api.ArenaCandidate
	_ = json.NewDecoder(candCRes.Body).Decode(&candC)

	// F4.2: Report Web + API PreviewArtifacts (reject SSRF metadata URL and invalid JSON).
	ssrfArt := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/arena/candidates/"+candA.Id.String()+"/artifacts", map[string]any{
		"artifactType": "web",
		"status":       "ready",
		"previewUrl":   "http://169.254.169.254/latest/meta-data",
	}, ownerCookie)
	if ssrfArt.Code != http.StatusBadRequest {
		t.Fatalf("SSRF previewUrl = %d, want 400", ssrfArt.Code)
	}

	badJSONArt := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/arena/candidates/"+candB.Id.String()+"/artifacts", map[string]any{
		"artifactType":    "api",
		"status":          "ready",
		"openapiDiffJson": "{broken",
	}, bobCookie)
	if badJSONArt.Code != http.StatusBadRequest {
		t.Fatalf("invalid JSON artifact = %d, want 400", badJSONArt.Code)
	}

	// Create real owned managed workspaces for preview binding & a cross-team workspace in teamB.
	createManagedWS := func(teamID, name, branch string, cookie *http.Cookie) (string, string) {
		res := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamID+"/workspaces", map[string]any{
			"name":       name,
			"branchName": branch,
		}, cookie)
		if res.Code != http.StatusCreated {
			t.Fatalf("create workspace %s = %d: %s", name, res.Code, res.Body.String())
		}
		var wsResp api.WorkspaceActionResponse
		_ = json.NewDecoder(res.Body).Decode(&wsResp)
		rec, err := repo.GetPersonalWorkspace(t.Context(), teamID, wsResp.Workspace.Id.String())
		if err != nil {
			t.Fatalf("GetPersonalWorkspace(%s) error = %v", wsResp.Workspace.Id, err)
		}
		return wsResp.Workspace.Id.String(), rec.ExternalWorkspaceID
	}
	wsAID, wsAExtID := createManagedWS(teamA.Id.String(), "cand-a-preview", "arena/cand-a-preview", ownerCookie)
	wsBPreviewID, _ := createManagedWS(teamA.Id.String(), "cand-b-preview", "arena/cand-b-preview", bobCookie)
	wsCID, wsCExtID := createManagedWS(teamA.Id.String(), "cand-c-preview", "arena/cand-c-preview", bobCookie)
	teamBWSID, teamBExtID := createManagedWS(teamB.Id.String(), "team-b-desk", "feat/team-b-secret", otherCookie)

	// P1 security guards on ReportPreviewArtifact: reject cross-team IDs, arbitrary IDs, teammate IDs, and foreign candidate writes.
	for _, tc := range []struct {
		name        string
		candidateID string
		containerID string
		cookie      *http.Cookie
		wantCode    int
	}{
		{name: "cross-team external id rejected", candidateID: candB.Id.String(), containerID: teamBExtID, cookie: bobCookie, wantCode: http.StatusBadRequest},
		{name: "cross-team workspace id rejected", candidateID: candB.Id.String(), containerID: teamBWSID, cookie: bobCookie, wantCode: http.StatusBadRequest},
		{name: "arbitrary unowned container id rejected", candidateID: candB.Id.String(), containerID: "arbitrary-coder-ws", cookie: bobCookie, wantCode: http.StatusBadRequest},
		{name: "teammate workspace hijacking rejected", candidateID: candB.Id.String(), containerID: wsAID, cookie: bobCookie, wantCode: http.StatusBadRequest},
		{name: "non-owner writing artifact container to alice candidate rejected", candidateID: candA.Id.String(), containerID: wsBPreviewID, cookie: bobCookie, wantCode: http.StatusForbidden},
	} {
		badRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/arena/candidates/"+tc.candidateID+"/artifacts", map[string]any{
			"artifactType":       "web",
			"status":             "ready",
			"previewUrl":         "https://" + candA.CanonicalPreviewHost + "/test",
			"previewContainerId": tc.containerID,
		}, tc.cookie)
		if badRes.Code != tc.wantCode {
			t.Fatalf("%s: got %d (%s), want %d", tc.name, badRes.Code, badRes.Body.String(), tc.wantCode)
		}
	}

	// Report initial "building" artifact with old URL, then newer "ready" artifact on candA (bound to Alice's wsAID).
	buildArtA := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/arena/candidates/"+candA.Id.String()+"/artifacts", map[string]any{
		"artifactType":       "web",
		"status":             "building",
		"previewUrl":         "https://" + candA.CanonicalPreviewHost + "/old-building",
		"previewContainerId": wsAID,
	}, ownerCookie)
	if buildArtA.Code != http.StatusCreated {
		t.Fatalf("report building web artifact A = %d: %s", buildArtA.Code, buildArtA.Body.String())
	}

	artARes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/arena/candidates/"+candA.Id.String()+"/artifacts", map[string]any{
		"artifactType":       "web",
		"status":             "ready",
		"previewUrl":         "https://" + candA.CanonicalPreviewHost + "/checkout",
		"previewContainerId": wsAID,
	}, ownerCookie)
	if artARes.Code != http.StatusCreated {
		t.Fatalf("report web artifact A = %d: %s", artARes.Code, artARes.Body.String())
	}
	var artA api.PreviewArtifact
	_ = json.NewDecoder(artARes.Body).Decode(&artA)

	// Rebinding candA's claimed container onto another active candidate in same topic returns 409 CONFLICT.
	candDRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/arena/topics/"+topic.Id.String()+"/candidates", map[string]any{
		"label":      "Fourth Owner Variant",
		"branchName": "arena/fourth-owner",
	}, ownerCookie)
	var candD api.ArenaCandidate
	_ = json.NewDecoder(candDRes.Body).Decode(&candD)
	dupBindRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/arena/candidates/"+candD.Id.String()+"/artifacts", map[string]any{
		"artifactType":       "web",
		"status":             "ready",
		"previewUrl":         "https://" + candD.CanonicalPreviewHost + "/dup",
		"previewContainerId": wsAID,
	}, ownerCookie)
	if dupBindRes.Code != http.StatusConflict {
		t.Fatalf("binding container claimed by candA onto candD = %d, want 409", dupBindRes.Code)
	}

	// Defense-in-depth test setup: inject tampered container IDs directly into fakeRepo on candD & candE
	// (simulating legacy pre-patch DB rows pointing to cross-team teamBExtID and winner wsAExtID).
	candERes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/arena/topics/"+topic.Id.String()+"/candidates", map[string]any{
		"label":      "Fifth Tampered Winner Ref",
		"branchName": "arena/fifth-tampered",
	}, ownerCookie)
	var candE api.ArenaCandidate
	_ = json.NewDecoder(candERes.Body).Decode(&candE)
	repo.mu.Lock()
	tamperedD := repo.arenaCands[candD.Id.String()]
	tamperedD.PreviewContainerID = teamBExtID
	repo.arenaCands[candD.Id.String()] = tamperedD
	tamperedE := repo.arenaCands[candE.Id.String()]
	tamperedE.PreviewContainerID = wsAExtID
	repo.arenaCands[candE.Id.String()] = tamperedE
	repo.mu.Unlock()

	// Resolve preview route for candA must return the NEWEST "ready" artifact and URL (never stale "building").
	routeA := doJSONRequest(t, h, http.MethodGet, "/api/v1/teams/"+teamA.Id.String()+"/arena/preview/"+candA.PreviewRouteSlug, nil, ownerCookie)
	if routeA.Code != http.StatusOK {
		t.Fatalf("resolve route A = %d: %s", routeA.Code, routeA.Body.String())
	}
	var resolvedA api.PreviewRouteResolution
	_ = json.NewDecoder(routeA.Body).Decode(&resolvedA)
	if resolvedA.Status != api.PreviewArtifactStatusReady || resolvedA.PreviewUrl != "https://"+candA.CanonicalPreviewHost+"/checkout" {
		t.Fatalf("resolve route A returned stale artifact: %+v", resolvedA)
	}

	artBRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/arena/candidates/"+candB.Id.String()+"/artifacts", map[string]any{
		"artifactType":       "api",
		"status":             "ready",
		"openapiDiffJson":    `{"added":["POST /v2/checkout"],"modified":[],"breaking":[]}`,
		"perfMetricsJson":    `{"qps":2200,"p99_ms":15}`,
		"sampleResponseJson": `{"status":"ok","latencyMs":15}`,
		"previewContainerId": wsBPreviewID,
	}, bobCookie)
	if artBRes.Code != http.StatusCreated {
		t.Fatalf("report api artifact B = %d: %s", artBRes.Code, artBRes.Body.String())
	}

	_ = doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/arena/candidates/"+candC.Id.String()+"/artifacts", map[string]any{
		"artifactType":       "web",
		"status":             "ready",
		"previewUrl":         "https://" + candC.CanonicalPreviewHost + "/checkout",
		"previewContainerId": wsCID,
	}, bobCookie)

	// Resolve preview route returns ready status and canonical host.
	routeB := doJSONRequest(t, h, http.MethodGet, "/api/v1/teams/"+teamA.Id.String()+"/arena/preview/"+candB.PreviewRouteSlug, nil, ownerCookie)
	if routeB.Code != http.StatusOK {
		t.Fatalf("resolve route B = %d: %s", routeB.Code, routeB.Body.String())
	}

	// F4.3: Pin comments (bounds check + author edit guard + resolve) & idempotent vote toggle.
	badPin := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/arena/candidates/"+candA.Id.String()+"/pins", map[string]any{
		"xPct": 150,
		"yPct": 50,
		"body": "out of bounds",
	}, bobCookie)
	if badPin.Code != http.StatusBadRequest {
		t.Fatalf("out-of-bounds pin = %d, want 400", badPin.Code)
	}

	pinRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/arena/candidates/"+candA.Id.String()+"/pins", map[string]any{
		"artifactId": artA.Id,
		"xPct":       33.5,
		"yPct":       64.0,
		"anchorPath": "hero.cta",
		"body":       "Contrast feels crisp",
	}, bobCookie)
	if pinRes.Code != http.StatusCreated {
		t.Fatalf("create pin = %d: %s", pinRes.Code, pinRes.Body.String())
	}
	var pin api.ArenaPinComment
	_ = json.NewDecoder(pinRes.Body).Decode(&pin)

	resolvePin := doJSONRequest(t, h, http.MethodPatch, "/api/v1/teams/"+teamA.Id.String()+"/arena/pins/"+pin.Id.String(), map[string]any{
		"resolved": true,
	}, ownerCookie)
	if resolvePin.Code != http.StatusOK {
		t.Fatalf("resolve pin = %d: %s", resolvePin.Code, resolvePin.Body.String())
	}

	vote1 := doJSONRequest(t, h, http.MethodPut, "/api/v1/teams/"+teamA.Id.String()+"/arena/candidates/"+candA.Id.String()+"/vote", map[string]any{"voted": true}, bobCookie)
	if vote1.Code != http.StatusOK {
		t.Fatalf("vote1 = %d", vote1.Code)
	}
	vote2 := doJSONRequest(t, h, http.MethodPut, "/api/v1/teams/"+teamA.Id.String()+"/arena/candidates/"+candA.Id.String()+"/vote", map[string]any{"voted": true}, bobCookie)
	var voteResp api.ArenaVoteResponse
	_ = json.NewDecoder(vote2.Body).Decode(&voteResp)
	if voteResp.VoteCount != 1 || !voteResp.CallerVoted {
		t.Fatalf("idempotent vote = %+v", voteResp)
	}

	// F4.4: Merge conflict fails closed 409 without mutating topic or destroying previews.
	gitAd.mergeErr = gitadapter.ErrMergeConflict
	conflictAdopt := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/arena/topics/"+topic.Id.String()+"/adopt", map[string]any{
		"candidateId": candA.Id,
	}, ownerCookie)
	if conflictAdopt.Code != http.StatusConflict {
		t.Fatalf("merge conflict adopt = %d, want 409", conflictAdopt.Code)
	}
	if len(previewRt.destroyed) != 0 {
		t.Fatalf("no previews should be destroyed on merge conflict")
	}
	gitAd.mergeErr = nil

	// Successful adopt merges winner, marks task done, destroys candB container + sleeps candB workspace,
	// skips winner wsAExtID & cross-team teamBExtID despite legacy tampering, and honestly marks candC/candD as cleanup_failed!
	previewRt.failID = wsCExtID
	adoptRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/arena/topics/"+topic.Id.String()+"/adopt", map[string]any{
		"candidateId":       candA.Id,
		"cleanupWorkspaces": true,
	}, ownerCookie)
	if adoptRes.Code != http.StatusOK {
		t.Fatalf("adopt candidate A = %d: %s", adoptRes.Code, adoptRes.Body.String())
	}
	var adoptBody api.AdoptArenaCandidateResponse
	_ = json.NewDecoder(adoptRes.Body).Decode(&adoptBody)
	if adoptBody.Detail.Topic.Status != api.ArenaTopicStatusAdopted || adoptBody.MergeCommitSha != "mergedsha999" {
		t.Fatalf("unexpected adopt response: %+v", adoptBody.Detail.Topic)
	}
	if len(adoptBody.CleanupResults) != 4 {
		t.Fatalf("expected 4 cleanup results, got %d", len(adoptBody.CleanupResults))
	}
	for _, destroyedID := range previewRt.destroyed {
		if destroyedID == teamBExtID || destroyedID == wsAExtID {
			t.Fatalf("P1 teardown leak: destroyed forbidden container %q (all=%+v)", destroyedID, previewRt.destroyed)
		}
	}
	seenCleanedB := false
	seenFailedC := false
	seenFailedD := false
	for _, cr := range adoptBody.CleanupResults {
		if cr.CandidateId == candB.Id && cr.CleanupStatus == api.ArenaCleanupStatusCleaned && cr.WorkspaceSlept && cr.PreviewDestroyed {
			seenCleanedB = true
		}
		if cr.CandidateId == candC.Id && cr.CleanupStatus == api.ArenaCleanupStatusCleanupFailed && cr.CleanupError != "" {
			seenFailedC = true
		}
		if cr.CandidateId == candD.Id && cr.CleanupStatus == api.ArenaCleanupStatusCleanupFailed && strings.Contains(cr.CleanupError, "ownership") {
			seenFailedD = true
		}
	}
	if !seenCleanedB || !seenFailedC || !seenFailedD {
		t.Fatalf("unexpected per-sibling cleanup results: %+v", adoptBody.CleanupResults)
	}

	// Route resolution for eliminated candB reports destroyed, and voting on eliminated candB returns 409.
	routeBAfter := doJSONRequest(t, h, http.MethodGet, "/api/v1/teams/"+teamA.Id.String()+"/arena/preview/"+candB.PreviewRouteSlug, nil, ownerCookie)
	var resolvedAfter api.PreviewRouteResolution
	_ = json.NewDecoder(routeBAfter.Body).Decode(&resolvedAfter)
	if resolvedAfter.Status != api.PreviewArtifactStatusDestroyed {
		t.Fatalf("eliminated route status = %s, want destroyed", resolvedAfter.Status)
	}
	voteElim := doJSONRequest(t, h, http.MethodPut, "/api/v1/teams/"+teamA.Id.String()+"/arena/candidates/"+candB.Id.String()+"/vote", map[string]any{"voted": true}, ownerCookie)
	if voteElim.Code != http.StatusConflict {
		t.Fatalf("vote eliminated candidate = %d, want 409", voteElim.Code)
	}
	pinElim := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/arena/candidates/"+candB.Id.String()+"/pins", map[string]any{
		"xPct": 25,
		"yPct": 25,
		"body": "too late",
	}, ownerCookie)
	if pinElim.Code != http.StatusConflict {
		t.Fatalf("pin eliminated candidate = %d, want 409", pinElim.Code)
	}

	// Capability gates: disabling arena_adopt_cleanup blocks adopt with 403 CAPABILITY_DISABLED.
	_ = doJSONRequest(t, h, http.MethodPatch, "/api/v1/teams/"+teamA.Id.String()+"/capabilities/arena_adopt_cleanup", map[string]any{"enabled": false}, ownerCookie)
	blockedAdopt := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/arena/topics/"+topic.Id.String()+"/adopt", map[string]any{"candidateId": candA.Id}, ownerCookie)
	if blockedAdopt.Code != http.StatusForbidden || !strings.Contains(blockedAdopt.Body.String(), "CAPABILITY_DISABLED") {
		t.Fatalf("disabled arena_adopt_cleanup = %d: %s", blockedAdopt.Code, blockedAdopt.Body.String())
	}
}

func TestSlice3ArenaAdoptionSplitBrainAndResume(t *testing.T) {
	repo := newFakeRepo()
	gitAd := &fakeGitAdapter{headSHA: "baseabc123"}
	wsAd := &fakeWorkspaceAdapter{}
	previewRt := &fakePreviewRuntime{}
	h := newSlice3Server(t, repo, gitAd, wsAd, previewRt)

	ownerCookie, team := registerAndCreateTeam(t, h, "owner-sb@hymn.dev", "Alice", "SplitBrain Team", "byos")
	repoRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+team.Id.String()+"/repos", map[string]any{
		"name":      "acme/api",
		"owner":     "acme",
		"repoName":  "api",
		"remoteUrl": "https://github.com/acme/api",
	}, ownerCookie)
	var connectedRepo api.GitRepository
	_ = json.NewDecoder(repoRes.Body).Decode(&connectedRepo)

	topicRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+team.Id.String()+"/arena/topics", map[string]any{
		"title":  "Prevent double merge",
		"repoId": connectedRepo.Id,
	}, ownerCookie)
	var topic api.ArenaTopicSummary
	_ = json.NewDecoder(topicRes.Body).Decode(&topic)

	var candA, candB api.ArenaCandidate
	cARes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+team.Id.String()+"/arena/topics/"+topic.Id.String()+"/candidates", map[string]any{
		"label":      "Candidate A",
		"branchName": "arena/cand-a",
	}, ownerCookie)
	_ = json.NewDecoder(cARes.Body).Decode(&candA)
	cBRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+team.Id.String()+"/arena/topics/"+topic.Id.String()+"/candidates", map[string]any{
		"label":      "Candidate B",
		"branchName": "arena/cand-b",
	}, ownerCookie)
	_ = json.NewDecoder(cBRes.Body).Decode(&candB)

	// Simulate DB failure AFTER remote Git MergeBranch succeeds on Candidate A.
	repo.failAdoptDB = true
	failedAdopt := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+team.Id.String()+"/arena/topics/"+topic.Id.String()+"/adopt", map[string]any{
		"candidateId": candA.Id,
	}, ownerCookie)
	if failedAdopt.Code != http.StatusServiceUnavailable {
		t.Fatalf("post-merge DB fail adopt = %d, want 503", failedAdopt.Code)
	}
	repo.failAdoptDB = false

	// Topic must now be durably locked in 'adopting' with AdoptedCandidateId == candA.Id.
	detailRes := doJSONRequest(t, h, http.MethodGet, "/api/v1/teams/"+team.Id.String()+"/arena/topics/"+topic.Id.String(), nil, ownerCookie)
	var detail api.ArenaTopicDetail
	_ = json.NewDecoder(detailRes.Body).Decode(&detail)
	if detail.Topic.Status != api.ArenaTopicStatusAdopting || detail.Topic.AdoptedCandidateId == nil || *detail.Topic.AdoptedCandidateId != candA.Id {
		t.Fatalf("topic after post-merge DB failure = %+v, want adopting locked to candA", detail.Topic)
	}

	// Adopting Candidate B MUST be rejected with 409 CONFLICT and MUST NOT invoke MergeBranch for Candidate B.
	adoptB := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+team.Id.String()+"/arena/topics/"+topic.Id.String()+"/adopt", map[string]any{
		"candidateId": candB.Id,
	}, ownerCookie)
	if adoptB.Code != http.StatusConflict {
		t.Fatalf("adopt candB during adopting(candA) = %d, want 409", adoptB.Code)
	}
	for _, merged := range gitAd.mergedBranches {
		if merged == candB.BranchName {
			t.Fatalf("candB was merged despite topic locked in adopting(candA)")
		}
	}

	// Retrying Candidate A while lease is still active is rejected with 409 CONFLICT (multi-instance concurrent guard).
	activeRetry := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+team.Id.String()+"/arena/topics/"+topic.Id.String()+"/adopt", map[string]any{
		"candidateId": candA.Id,
	}, ownerCookie)
	if activeRetry.Code != http.StatusConflict {
		t.Fatalf("concurrent/active-lease retry on candA = %d, want 409", activeRetry.Code)
	}

	// Once the lease expires, retrying Candidate A resumes cleanly and finalizes adoption.
	repo.mu.Lock()
	lockedTopic := repo.arenaTopics[topic.Id.String()]
	lockedTopic.UpdatedAt = lockedTopic.UpdatedAt.Add(-time.Minute)
	repo.arenaTopics[topic.Id.String()] = lockedTopic
	repo.mu.Unlock()

	resumeRes := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+team.Id.String()+"/arena/topics/"+topic.Id.String()+"/adopt", map[string]any{
		"candidateId": candA.Id,
	}, ownerCookie)
	if resumeRes.Code != http.StatusOK {
		t.Fatalf("resume adopt candA after lease expiry = %d: %s", resumeRes.Code, resumeRes.Body.String())
	}
	var resumed api.AdoptArenaCandidateResponse
	_ = json.NewDecoder(resumeRes.Body).Decode(&resumed)
	if resumed.Detail.Topic.Status != api.ArenaTopicStatusAdopted || len(resumed.CleanupResults) != 1 || resumed.CleanupResults[0].CandidateId != candB.Id {
		t.Fatalf("unexpected resumed adopt state: %+v", resumed)
	}
}
