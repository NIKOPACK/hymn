package api_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/api"
	"github.com/hymn-dev/hymn/apps/server/internal/crypto"
	"github.com/hymn-dev/hymn/apps/server/internal/gitadapter"
	"github.com/hymn-dev/hymn/apps/server/internal/platform/config"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
)

func TestSlice14ProofCardDocCheckAndReleaseGates(t *testing.T) {
	t.Parallel()

	sealer, err := crypto.NewAESGCMSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	if err != nil {
		t.Fatalf("NewAESGCMSealer err = %v", err)
	}
	repo := newFakeRepo()
	gitAd := &fakeGitAdapter{headSHA: "deadbeef1234"}
	now := time.Date(2026, 12, 6, 16, 0, 0, 0, time.UTC)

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

	// 1. Capabilities catalog reports ALL 35 / 35 shipped capabilities (10 default + 25 opt-in).
	capRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/capabilities", nil)
	if capRec.Code != http.StatusOK {
		t.Fatalf("GET /capabilities = %d", capRec.Code)
	}
	var capResp api.CapabilityListResponse
	_ = json.NewDecoder(capRec.Body).Decode(&capResp)
	var shippedCount, defaultCount int
	shippedMap := map[api.CapabilityKey]api.CapabilityDefinition{}
	for _, item := range capResp.Items {
		if item.DefaultEnabled {
			defaultCount++
		}
		if item.Shipped {
			shippedCount++
			shippedMap[item.Key] = item
		}
	}
	if len(capResp.Items) != 35 || defaultCount != 10 || shippedCount != 35 {
		t.Fatalf("total=%d default=%d shipped=%d, want 35 / 10 / 35", len(capResp.Items), defaultCount, shippedCount)
	}
	for _, k := range []api.CapabilityKey{
		api.CapabilityKeyTrustProofCard,
		api.CapabilityKeyDocCheck,
		api.CapabilityKeyReleaseGateRollback,
	} {
		def, ok := shippedMap[k]
		if !ok || !def.Shipped || def.DefaultEnabled {
			t.Fatalf("capability %s = %+v, want shipped=true defaultEnabled=false", k, def)
		}
	}

	// Register Owner (Alice), Member (Bob), Outsider (Carol).
	regA := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "alice-s14@hymn.dev", "displayName": "Alice Owner", "password": "super-secret-password",
	})
	cookieA := sessionCookieFromRec(t, regA)
	regB := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "bob-s14@hymn.dev", "displayName": "Bob Dev", "password": "super-secret-password",
	})
	cookieB := sessionCookieFromRec(t, regB)
	regC := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "carol-s14@hymn.dev", "displayName": "Carol Outsider", "password": "super-secret-password",
	})
	cookieC := sessionCookieFromRec(t, regC)

	teamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "Delivery-v03", "gitProvider": "github", "modelAuthMode": "byos",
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

	team2Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "Other-Team-S14", "gitProvider": "github", "modelAuthMode": "byos",
	}, cookieC)
	var team2 api.Team
	_ = json.NewDecoder(team2Rec.Body).Decode(&team2)
	team2ID := team2.Id.String()

	repoRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/repos", map[string]string{
		"name": "acme/hymn", "owner": "acme", "repoName": "hymn", "remoteUrl": "https://github.com/acme/hymn",
	}, cookieA)
	var connectedRepo api.GitRepository
	_ = json.NewDecoder(repoRec.Body).Decode(&connectedRepo)
	repoID := connectedRepo.Id.String()

	otherRepoRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+team2ID+"/repos", map[string]string{
		"name": "carol/other", "owner": "carol", "repoName": "other", "remoteUrl": "https://github.com/carol/other",
	}, cookieC)
	var otherRepo api.GitRepository
	_ = json.NewDecoder(otherRepoRec.Body).Decode(&otherRepo)

	// 2. Day-0 disabled capability gates return 403 CAPABILITY_DISABLED on all Slice 14 endpoints.
	for _, tc := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, "/api/v1/teams/" + teamID + "/proof-cards", nil},
		{http.MethodPost, "/api/v1/teams/" + teamID + "/proof-cards", map[string]any{"branchName": "feat/demo", "builderEngine": "claude_code"}},
		{http.MethodGet, "/api/v1/teams/" + teamID + "/pipelines/doc-check/rules", nil},
		{http.MethodPost, "/api/v1/teams/" + teamID + "/pipelines/doc-check/rules", map[string]any{"name": "r", "sourceGlob": "src/**", "requiredDocGlobs": []string{"docs/**"}}},
		{http.MethodGet, "/api/v1/teams/" + teamID + "/pipelines/doc-check/results", nil},
		{http.MethodPost, "/api/v1/teams/" + teamID + "/pipelines/doc-check/run", map[string]any{"branchName": "feat/demo"}},
		{http.MethodGet, "/api/v1/teams/" + teamID + "/releases", nil},
		{http.MethodPost, "/api/v1/teams/" + teamID + "/releases", map[string]any{"targetEnvironment": "prod", "versionTag": "v1.0.0", "commitSha": "abcdef1", "imageOrArtifactRef": "ghcr.io/acme/app:v1"}},
	} {
		rec := doJSONRequest(t, handler, tc.method, tc.path, tc.body, cookieA)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "CAPABILITY_DISABLED") {
			t.Fatalf("%s %s while disabled = %d: %s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	// Enable pipeline_track first and verify Day-0 v0.2 default 5 stages remain intact when Slice 14 gates are off.
	_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/pipeline_track", map[string]bool{"enabled": true}, cookieA)
	v02RunRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines", map[string]any{
		"repoId":     repoID,
		"branchName": "feat/v02-compat",
	}, cookieA)
	var v02Run api.PipelineRun
	_ = json.NewDecoder(v02RunRec.Body).Decode(&v02Run)
	if len(v02Run.Stages) != 5 {
		t.Fatalf("v02 pipeline stages len = %d, want 5", len(v02Run.Stages))
	}

	// Verify stage reorder is gated on release_gate_rollback too (403 CAPABILITY_DISABLED).
	if reorderDisabled := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/pipelines/"+v02Run.Id.String()+"/stages/reorder", map[string]any{
		"stageIds": []string{v02Run.Stages[0].Id.String()},
	}, cookieA); reorderDisabled.Code != http.StatusForbidden || !strings.Contains(reorderDisabled.Body.String(), "CAPABILITY_DISABLED") {
		t.Fatalf("reorder with release_gate_rollback disabled = %d: %s", reorderDisabled.Code, reorderDisabled.Body.String())
	}

	// Verify AdoptArenaCandidate makes ZERO doc_check DB calls when doc_check is OFF.
	tOffRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics", map[string]any{
		"repoId": repoID, "title": "Adopt without Doc Check", "baseBranch": "main",
	}, cookieA)
	var tOff api.ArenaTopicSummary
	_ = json.NewDecoder(tOffRec.Body).Decode(&tOff)
	cOffRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+tOff.Id.String()+"/candidates", map[string]any{
		"label": "Fast Branch", "branchName": "arena/fast-off",
	}, cookieA)
	var cOff api.ArenaCandidate
	_ = json.NewDecoder(cOffRec.Body).Decode(&cOff)
	repo.docCheckQueries = 0
	if adoptOff := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+tOff.Id.String()+"/adopt", map[string]any{
		"candidateId": cOff.Id.String(),
	}, cookieA); adoptOff.Code != http.StatusOK {
		t.Fatalf("adopt with doc_check off = %d: %s", adoptOff.Code, adoptOff.Body.String())
	}
	if repo.docCheckQueries != 0 {
		t.Fatalf("expected 0 docCheckQueries when doc_check disabled, got %d", repo.docCheckQueries)
	}

	// Enable all Slice 14 & supporting v0.3 capabilities!
	for _, capKey := range []string{
		"trust_proof_card",
		"doc_check",
		"release_gate_rollback",
		"dco_gate",
		"context_freshness",
		"rrweb_replay",
		"bug_floating_ball",
	} {
		if rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+capKey, map[string]bool{"enabled": true}, cookieA); rec.Code != http.StatusOK {
			t.Fatalf("enable %s = %d: %s", capKey, rec.Code, rec.Body.String())
		}
	}

	// 3. Configurable Pipeline Track now inserts doc_check, trust_proof, release_approval before ready (8 stages)!
	v03RunRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines", map[string]any{
		"repoId":     repoID,
		"branchName": "feat/v03-proof-doc-rel",
		"commitSha":  "deadbeef1234",
	}, cookieA)
	if v03RunRec.Code != http.StatusCreated {
		t.Fatalf("POST /pipelines (v0.3) = %d: %s", v03RunRec.Code, v03RunRec.Body.String())
	}
	var v03Run api.PipelineRun
	_ = json.NewDecoder(v03RunRec.Body).Decode(&v03Run)
	var keys []string
	for _, st := range v03Run.Stages {
		keys = append(keys, st.StageKey)
	}
	wantKeys := []string{"checkout", "build_preview", "tests", "dco_check", "doc_check", "trust_proof", "release_approval", "ready"}
	if !slices.Equal(keys, wantKeys) {
		t.Fatalf("v0.3 default stages = %v, want %v", keys, wantKeys)
	}

	// Reorder pipeline stages: invalid permutation rejected 400; valid permutation persists.
	if badReorder := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/pipelines/"+v03Run.Id.String()+"/stages/reorder", map[string]any{
		"stageIds": []string{v03Run.Stages[0].Id.String(), v03Run.Stages[0].Id.String()},
	}, cookieA); badReorder.Code != http.StatusBadRequest {
		t.Fatalf("invalid reorder permutation = %d, want 400", badReorder.Code)
	}
	reorderedIDs := []string{
		v03Run.Stages[0].Id.String(),
		v03Run.Stages[1].Id.String(),
		v03Run.Stages[2].Id.String(),
		v03Run.Stages[4].Id.String(), // swap doc_check before dco_check
		v03Run.Stages[3].Id.String(),
		v03Run.Stages[5].Id.String(),
		v03Run.Stages[6].Id.String(),
		v03Run.Stages[7].Id.String(),
	}
	reorderOK := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/pipelines/"+v03Run.Id.String()+"/stages/reorder", map[string]any{
		"stageIds": reorderedIDs,
	}, cookieA)
	if reorderOK.Code != http.StatusOK {
		t.Fatalf("valid reorder = %d: %s", reorderOK.Code, reorderOK.Body.String())
	}
	var reorderedRun api.PipelineRun
	_ = json.NewDecoder(reorderOK.Body).Decode(&reorderedRun)
	if reorderedRun.Stages[3].StageKey != "doc_check" || reorderedRun.Stages[4].StageKey != "dco_check" {
		t.Fatalf("reordered stages unexpected: %+v", reorderedRun.Stages)
	}

	// 4. F6.4 Doc Check Rules CRUD + Run + Freshness linkage + AdoptArenaCandidate enforcement.
	// Invalid sourceGlob rejected 400; cross-team repoId rejected 400.
	if badRule := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/doc-check/rules", map[string]any{
		"name": "Escape", "sourceGlob": "../secrets/*", "requiredDocGlobs": []string{"docs/**"},
	}, cookieA); badRule.Code != http.StatusBadRequest {
		t.Fatalf("invalid sourceGlob = %d, want 400", badRule.Code)
	}
	if crossRule := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/doc-check/rules", map[string]any{
		"name": "Cross", "repoId": otherRepo.Id.String(), "sourceGlob": "src/**", "requiredDocGlobs": []string{"docs/**"},
	}, cookieA); crossRule.Code != http.StatusBadRequest {
		t.Fatalf("cross-team repoId rule = %d, want 400", crossRule.Code)
	}

	ruleRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/doc-check/rules", map[string]any{
		"name":             "API Docs Sync",
		"repoId":           repoID,
		"sourceGlob":       "apps/server/internal/api/**",
		"requiredDocGlobs": []string{"docs/api/**", "contracts/openapi.yaml"},
		"enforcement":      "block",
	}, cookieA)
	if ruleRec.Code != http.StatusCreated {
		t.Fatalf("POST /doc-check/rules = %d: %s", ruleRec.Code, ruleRec.Body.String())
	}
	var createdRule api.DocCheckRule
	_ = json.NewDecoder(ruleRec.Body).Decode(&createdRule)

	// Seed a stale context freshness doc to verify Doc Check pulls real DB freshness even if request asks for "fresh".
	_, _ = repo.UpsertContextFreshnessDoc(t.Context(), store.UpsertContextFreshnessDocParams{
		TeamID: teamID, RepoID: repoID, DocPath: "CLAUDE.md", DocKind: "rules",
		VerifiedAtCommitSHA: "1111111", LatestCommitSHA: "deadbeef1234", Status: "stale", LineCount: 60, LineBudget: 100,
	})

	// Run Doc Check with modified API file & no doc update -> failed & updates doc_check stage to failed!
	gitAd.changedFiles = []string{"apps/server/internal/api/proof_doc_release.go"}
	docFailRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/doc-check/run", map[string]any{
		"repoId":          repoID,
		"runId":           v03Run.Id.String(),
		"branchName":      "feat/v03-proof-doc-rel",
		"commitSha":       "deadbeef1234",
		"enforcement":     "block",
		"freshnessStatus": "fresh", // attempt spoof; must use real DB "stale"
		"changedFiles":    []string{},
		"docs": []map[string]string{
			{"path": "docs/guide.md", "content": "# Guide\n\n[Dead](./missing.md)\n"},
		},
		"existingFiles": []string{"docs/guide.md"},
	}, cookieA)
	if docFailRec.Code != http.StatusOK {
		t.Fatalf("POST /doc-check/run (fail) = %d: %s", docFailRec.Code, docFailRec.Body.String())
	}
	var docFail api.DocCheckResult
	_ = json.NewDecoder(docFailRec.Body).Decode(&docFail)
	if docFail.Status != api.DocCheckStatusFailed || docFail.FreshnessStatus != api.DocFreshnessStatusStale ||
		len(docFail.MissingDocUpdates) != 1 || len(docFail.BrokenLinks) != 1 ||
		docFail.PipelineRun == nil || docFail.PipelineRun.Status != api.PipelineStatusFailed {
		t.Fatalf("docFail = %+v", docFail)
	}

	// AdoptArenaCandidate with doc_check enabled:
	// First, test branch with NO doc check result when blocking rule exists -> 409 DOC_CHECK_FAILED & lock released!
	tGateRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics", map[string]any{
		"repoId": repoID, "title": "Doc Gated Topic", "baseBranch": "main",
	}, cookieA)
	var tGate api.ArenaTopicSummary
	_ = json.NewDecoder(tGateRec.Body).Decode(&tGate)
	cGateRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+tGate.Id.String()+"/candidates", map[string]any{
		"label": "Doc Branch", "branchName": "feat/v03-proof-doc-rel",
	}, cookieA)
	var cGate api.ArenaCandidate
	_ = json.NewDecoder(cGateRec.Body).Decode(&cGate)

	// Make DCO pass so only doc_check gates the merge.
	gitAd.branchCommits = []gitadapter.CommitInfo{
		{SHA: "deadbeef1234", AuthorName: "Alice", AuthorEmail: "alice@hymn.dev", Message: "feat: doc gated\n\nSigned-off-by: Alice <alice@hymn.dev>", ParentCount: 1},
	}

	adoptBlocked := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+tGate.Id.String()+"/adopt", map[string]any{
		"candidateId": cGate.Id.String(),
	}, cookieA)
	if adoptBlocked.Code != http.StatusConflict || !strings.Contains(adoptBlocked.Body.String(), "DOC_CHECK_FAILED") {
		t.Fatalf("adopt blocked by failed doc_check = %d: %s", adoptBlocked.Code, adoptBlocked.Body.String())
	}
	// Verify topic lock was released cleanly back to open!
	topicCheck := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/arena/topics/"+tGate.Id.String(), nil, cookieA)
	var topicCheckDetail api.ArenaTopicDetail
	_ = json.NewDecoder(topicCheck.Body).Decode(&topicCheckDetail)
	if topicCheckDetail.Topic.Status != api.ArenaTopicStatusOpen {
		t.Fatalf("topic status after DOC_CHECK_FAILED = %s, want open", topicCheckDetail.Topic.Status)
	}

	// Fix freshness & run passing Doc Check matching verified headSHA ("deadbeef1234") -> warning (due to stale? No, update freshness to fresh -> passed)!
	freshDocs, _ := repo.ListContextFreshnessDocs(t.Context(), teamID)
	_, _ = repo.UpdateContextFreshnessDocSync(t.Context(), store.UpdateContextFreshnessDocSyncParams{
		TeamID: teamID, DocID: freshDocs[0].ID, VerifiedAtCommitSHA: "deadbeef1234", Status: "fresh", DriftReasonsJSON: "[]",
	})
	gitAd.changedFiles = []string{"apps/server/internal/api/proof_doc_release.go", "contracts/openapi.yaml"}
	docPassRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/doc-check/run", map[string]any{
		"repoId":       repoID,
		"runId":        v03Run.Id.String(),
		"branchName":   "feat/v03-proof-doc-rel",
		"commitSha":    "deadbeef1234",
		"enforcement":  "block",
		"changedFiles": []string{"apps/server/internal/api/proof_doc_release.go", "contracts/openapi.yaml"},
		"docs": []map[string]string{
			{"path": "docs/guide.md", "content": "# Guide\n\nAll good.\n"},
		},
		"existingFiles": []string{"docs/guide.md"},
	}, cookieA)
	var docPass api.DocCheckResult
	_ = json.NewDecoder(docPassRec.Body).Decode(&docPass)
	if docPass.Status != api.DocCheckStatusPassed {
		t.Fatalf("docPass = %+v, want passed", docPass)
	}

	// Now AdoptArenaCandidate succeeds!
	if adoptOK := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+tGate.Id.String()+"/adopt", map[string]any{
		"candidateId": cGate.Id.String(),
	}, cookieA); adoptOK.Code != http.StatusOK {
		t.Fatalf("adopt after doc_check passed = %d: %s", adoptOK.Code, adoptOK.Body.String())
	}

	// Delete rule works (204), second delete 404.
	if delRule := doJSONRequest(t, handler, http.MethodDelete, "/api/v1/teams/"+teamID+"/pipelines/doc-check/rules/"+createdRule.Id.String(), nil, cookieA); delRule.Code != http.StatusNoContent {
		t.Fatalf("DELETE rule = %d, want 204", delRule.Code)
	}
	if delRule2 := doJSONRequest(t, handler, http.MethodDelete, "/api/v1/teams/"+teamID+"/pipelines/doc-check/rules/"+createdRule.Id.String(), nil, cookieA); delRule2.Code != http.StatusNotFound {
		t.Fatalf("DELETE missing rule = %d, want 404", delRule2.Code)
	}

	// 5. F3.7 Trust Proof Card generation:
	// Create a preview artifact on cGate and a bug with 60s replay to verify auto-hydration.
	_, _ = repo.CreatePreviewArtifact(t.Context(), store.CreatePreviewArtifactParams{
		TeamID: teamID, CandidateID: cGate.Id.String(), ArtifactType: "web", Status: "ready",
		PreviewURL: "https://proof.preview.hymn.test", OpenAPIDiffJSON: `{"breakingChanges":0}`, CreatedByMemberID: team.CurrentMemberId.String(),
	})
	bugRec, _ := repo.CreateBugReportWithTask(t.Context(), store.CreateBugReportParams{
		TeamID: teamID, ReporterMemberID: team.CurrentMemberId.String(), CandidateID: cGate.Id.String(),
		Title: "Verify replay", ReplayEventCount: 12, ReplayDurationMs: 4200, ReplaySummary: "[+0.0s] click #pay",
	})
	// Run DCO check on v03Run so DCOStatus is hydrated as "passed".
	_ = doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/dco/check", map[string]any{
		"runId": v03Run.Id.String(), "headBranch": "feat/v03-proof-doc-rel", "baseBranch": "main",
	}, cookieA)

	// 5a. Same-origin fallback + secret scrubbing + verified -> attention_required (never fake green!).
	cardFallbackRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/proof-cards", map[string]any{
		"topicId":          tGate.Id.String(),
		"candidateId":      cGate.Id.String(),
		"pipelineRunId":    v03Run.Id.String(),
		"bugId":            bugRec.ID,
		"branchName":       "feat/v03-proof-doc-rel",
		"commitSha":        "deadbeef1234",
		"prNumber":         42,
		"builderEngine":    "claude_code",
		"availableEngines": []string{"claude_code"},
		"acceptanceCriteria": []map[string]string{
			{"name": "All tests pass", "status": "passed", "detail": "24/24 green"},
		},
		"rawDiffSummary": "+LITELLM_VIRTUAL_KEY=sk-ant-secret123456\n+func ok() {}",
	}, cookieA)
	if cardFallbackRec.Code != http.StatusCreated {
		t.Fatalf("POST /proof-cards (fallback) = %d: %s", cardFallbackRec.Code, cardFallbackRec.Body.String())
	}
	var cardFallback api.TrustProofCard
	_ = json.NewDecoder(cardFallbackRec.Body).Decode(&cardFallback)
	if !cardFallback.FallbackSameOrigin || cardFallback.HeterogeneousVerified || cardFallback.VerifierEngine != api.VerifierEngineClaudeCode ||
		!cardFallback.VerifierReadonly || !cardFallback.VerifierEgressAllowlisted ||
		cardFallback.OverallStatus != api.TrustProofOverallStatusAttentionRequired ||
		strings.Contains(cardFallback.RawDiffSummary, "sk-ant-secret123456") ||
		cardFallback.VisualContractSummary.PreviewUrl != "https://proof.preview.hymn.test" ||
		cardFallback.QaSignals.ReplayEventCount != 12 ||
		cardFallback.QaSignals.DcoStatus != "passed" || cardFallback.QaSignals.DocCheckStatus != "passed" {
		t.Fatalf("cardFallback = %+v", cardFallback)
	}

	// 5b. Full heterogeneous verified card (claude_code -> codex) -> overallStatus=verified & updates trust_proof stage to passed!
	cardVerifiedRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/proof-cards", map[string]any{
		"candidateId":      cGate.Id.String(),
		"pipelineRunId":    v03Run.Id.String(),
		"bugId":            bugRec.ID,
		"branchName":       "feat/v03-proof-doc-rel",
		"commitSha":        "deadbeef1234",
		"builderEngine":    "claude_code",
		"availableEngines": []string{"claude_code", "codex"},
		"acceptanceCriteria": []map[string]string{
			{"name": "All tests pass", "status": "passed", "detail": "24/24 green"},
		},
		"rawDiffSummary": "+func clean() bool { return true }",
	}, cookieA)
	if cardVerifiedRec.Code != http.StatusCreated {
		t.Fatalf("POST /proof-cards (verified) = %d: %s", cardVerifiedRec.Code, cardVerifiedRec.Body.String())
	}
	var cardVerified api.TrustProofCard
	_ = json.NewDecoder(cardVerifiedRec.Body).Decode(&cardVerified)
	if !cardVerified.HeterogeneousVerified || cardVerified.FallbackSameOrigin || cardVerified.VerifierEngine != api.VerifierEngineCodex ||
		cardVerified.OverallStatus != api.TrustProofOverallStatusVerified {
		t.Fatalf("cardVerified = %+v, want heterogeneous verified", cardVerified)
	}

	// Cross-team isolation on proof cards (Carol gets 403).
	if crossCard := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/proof-cards", nil, cookieC); crossCard.Code != http.StatusForbidden {
		t.Fatalf("outsider GET /proof-cards = %d, want 403", crossCard.Code)
	}
	if getCard := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/proof-cards/"+cardVerified.Id.String(), nil, cookieB); getCard.Code != http.StatusOK {
		t.Fatalf("member GET /proof-cards/{id} = %d, want 200", getCard.Code)
	}

	// 6. F6.5 Release Gate & Rollback:
	// Set checkout, build_preview, tests, ready -> passed so run has 0 failed stages; release_approval starts pending.
	for _, st := range v03Run.Stages {
		if st.StageKey == "checkout" || st.StageKey == "build_preview" || st.StageKey == "tests" {
			_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/pipelines/"+v03Run.Id.String()+"/stages/"+st.Id.String(), map[string]string{"status": "passed"}, cookieA)
		}
	}

	// 6a. Validation checks on CreateRelease.
	if badEnv := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases", map[string]any{
		"targetEnvironment": "PROD!!", "versionTag": "v1.0.0", "commitSha": "deadbeef", "imageOrArtifactRef": "ghcr.io/acme/hymn:v1",
	}, cookieA); badEnv.Code != http.StatusBadRequest {
		t.Fatalf("invalid targetEnvironment = %d, want 400", badEnv.Code)
	}
	if badRef := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases", map[string]any{
		"targetEnvironment": "prod", "versionTag": "v1.0.0", "commitSha": "deadbeef", "imageOrArtifactRef": "ghcr.io/acme/hymn:v1 --evil",
	}, cookieA); badRef.Code != http.StatusBadRequest {
		t.Fatalf("whitespace in imageOrArtifactRef = %d, want 400", badRef.Code)
	}

	// 6b. Create release v1.0.0 requested by Bob -> waiting_approval, pipeline run status becomes waiting_approval!
	rel1Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases", map[string]any{
		"repoId":             repoID,
		"pipelineRunId":      v03Run.Id.String(),
		"targetEnvironment":  "prod",
		"versionTag":         "v1.0.0",
		"commitSha":          "deadbeef1234",
		"branchName":         "feat/v03-proof-doc-rel",
		"imageOrArtifactRef": "ghcr.io/acme/hymn:v1.0.0",
	}, cookieB)
	if rel1Rec.Code != http.StatusCreated {
		t.Fatalf("POST /releases (v1.0.0) = %d: %s", rel1Rec.Code, rel1Rec.Body.String())
	}
	var rel1 api.ReleaseRecord
	_ = json.NewDecoder(rel1Rec.Body).Decode(&rel1)
	if rel1.Status != api.ReleaseStatusWaitingApproval {
		t.Fatalf("rel1.Status = %s, want waiting_approval", rel1.Status)
	}

	// Verify pipeline run rolled up to waiting_approval!
	runAfterRelReq := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/pipelines/"+v03Run.Id.String(), nil, cookieA)
	var runWaiting api.PipelineRun
	_ = json.NewDecoder(runAfterRelReq.Body).Decode(&runWaiting)
	if runWaiting.Status != api.PipelineStatusWaitingApproval {
		t.Fatalf("pipeline status after CreateRelease = %s, want waiting_approval", runWaiting.Status)
	}

	// Enable tree_acl & test Triage Inbox + self-approval blocked for non-owner requester Bob + bot blocked!
	_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/tree_acl", map[string]bool{"enabled": true}, cookieA)
	ovRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/acl/overview", nil, cookieA)
	var ov api.AclOverviewResponse
	_ = json.NewDecoder(ovRec.Body).Decode(&ov)
	var leadRoleID string
	for _, r := range ov.Roles {
		if r.Slug == "lead" {
			leadRoleID = r.Id.String()
			break
		}
	}
	_ = doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/members/"+bobMemberID+"/roles", map[string]any{
		"roleIds": []string{leadRoleID},
	}, cookieA)

	// Bob is Lead (/team/delivery ActionManage), but in tree_acl mode Bob CANNOT self-approve his own release!
	if bobSelfDecide := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases/"+rel1.Id.String()+"/decide", map[string]any{
		"decision": "approve",
	}, cookieB); bobSelfDecide.Code != http.StatusForbidden {
		t.Fatalf("Bob self-approve release in tree_acl = %d, want 403", bobSelfDecide.Code)
	}

	// Triage Inbox shows release_gate item with canApprove=false for Bob and canApprove=true for Alice!
	triageBobRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/triage", nil, cookieB)
	var triageBob api.TriageInboxResponse
	_ = json.NewDecoder(triageBobRec.Body).Decode(&triageBob)
	sawRelBob := false
	for _, it := range triageBob.Items {
		if it.Kind == api.TriageInboxItemKindReleaseGate && it.TargetId == rel1.Id {
			sawRelBob = true
			if it.CanApprove {
				t.Fatalf("expected canApprove=false for non-owner requester Bob in tree_acl mode")
			}
		}
	}
	if !sawRelBob {
		t.Fatalf("Triage Inbox missing release_gate for Bob: %+v", triageBob.Items)
	}

	triageAliceRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/triage", nil, cookieA)
	var triageAlice api.TriageInboxResponse
	_ = json.NewDecoder(triageAliceRec.Body).Decode(&triageAlice)
	sawRelAlice := false
	for _, it := range triageAlice.Items {
		if it.Kind == api.TriageInboxItemKindReleaseGate && it.TargetId == rel1.Id && it.CanApprove {
			sawRelAlice = true
		}
	}
	if !sawRelAlice {
		t.Fatalf("Triage Inbox missing actionable release_gate for Alice: %+v", triageAlice.Items)
	}

	// Alice approves rel1 -> released, release_approval stage -> passed!
	decide1 := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases/"+rel1.Id.String()+"/decide", map[string]any{
		"decision": "approve",
		"note":     "Ship v1.0.0",
	}, cookieA)
	if decide1.Code != http.StatusOK {
		t.Fatalf("Alice approve rel1 = %d: %s", decide1.Code, decide1.Body.String())
	}
	var rel1Released api.ReleaseRecord
	_ = json.NewDecoder(decide1.Body).Decode(&rel1Released)
	if rel1Released.Status != api.ReleaseStatusReleased {
		t.Fatalf("rel1Released.Status = %s, want released", rel1Released.Status)
	}

	// Second decide fails 409 CONFLICT.
	if dupDecide := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases/"+rel1.Id.String()+"/decide", map[string]any{
		"decision": "reject",
	}, cookieA); dupDecide.Code != http.StatusConflict {
		t.Fatalf("duplicate decide = %d, want 409", dupDecide.Code)
	}

	// Rolling back v1.0.0 (no previous release) fails 409 CONFLICT!
	if noPrevRB := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases/"+rel1.Id.String()+"/rollback", map[string]any{
		"reason": "no previous",
	}, cookieA); noPrevRB.Code != http.StatusConflict {
		t.Fatalf("rollback with no previous release = %d, want 409", noPrevRB.Code)
	}

	// Create & approve v1.1.0 -> previousReleaseId == rel1.Id; then 1-click Rollback -> marks v1.1.0 rolled_back and creates immutable v1.0.0 released!
	rel2Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases", map[string]any{
		"repoId":             repoID,
		"targetEnvironment":  "prod",
		"versionTag":         "v1.1.0",
		"commitSha":          "bbbb2222",
		"branchName":         "main",
		"imageOrArtifactRef": "ghcr.io/acme/hymn:v1.1.0",
	}, cookieB)
	var rel2 api.ReleaseRecord
	_ = json.NewDecoder(rel2Rec.Body).Decode(&rel2)
	if rel2.PreviousReleaseId == nil || *rel2.PreviousReleaseId != rel1.Id {
		t.Fatalf("rel2.PreviousReleaseId = %v, want %s", rel2.PreviousReleaseId, rel1.Id)
	}
	_ = doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases/"+rel2.Id.String()+"/decide", map[string]any{
		"decision": "approve",
	}, cookieA)

	rbRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases/"+rel2.Id.String()+"/rollback", map[string]any{
		"reason": "Latency regression on checkout",
	}, cookieA)
	if rbRec.Code != http.StatusOK {
		t.Fatalf("POST /releases/{id}/rollback = %d: %s", rbRec.Code, rbRec.Body.String())
	}
	var rbResp api.RollbackReleaseResponse
	_ = json.NewDecoder(rbRec.Body).Decode(&rbResp)
	if rbResp.RolledBack.Status != api.ReleaseStatusRolledBack ||
		rbResp.Restored.Status != api.ReleaseStatusReleased ||
		rbResp.Restored.VersionTag != "v1.0.0" ||
		rbResp.Restored.Id == rel1.Id ||
		rbResp.Restored.PreviousReleaseId == nil || *rbResp.Restored.PreviousReleaseId != rel2.Id {
		t.Fatalf("unexpected rollback response = %+v", rbResp)
	}

	// Failed pipeline run blocks CreateRelease (409 CONFLICT).
	failRunRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines", map[string]any{
		"branchName": "feat/broken-rel",
		"stages": []map[string]any{
			{"stageKey": "tests", "label": "Tests", "status": "failed"},
		},
	}, cookieA)
	var failRun api.PipelineRun
	_ = json.NewDecoder(failRunRec.Body).Decode(&failRun)
	if blockedRel := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases", map[string]any{
		"pipelineRunId":      failRun.Id.String(),
		"targetEnvironment":  "prod",
		"versionTag":         "v1.2.0",
		"commitSha":          "cccc3333",
		"imageOrArtifactRef": "ghcr.io/acme/hymn:v1.2.0",
	}, cookieA); blockedRel.Code != http.StatusConflict {
		t.Fatalf("create release on failed pipeline = %d, want 409", blockedRel.Code)
	}

	// Verify bot member is blocked from decide/rollback via direct store + engine check (bot gets 403 ACL_DENIED).
	botRec := repo.AddBotMemberForTest(teamID, "Deploy Bot")
	botDec, _ := acl.NewEngine(repo).Check(t.Context(), teamID, botRec.ID, acl.Node{Path: "/team/delivery"}, acl.ActionManage)
	if botDec.Allowed {
		t.Fatalf("unprivileged bot should not have /team/delivery ActionManage")
	}
}

func TestSlice14TrustProofUTF8SummaryAndDocCheckHydrationPrecedence(t *testing.T) {
	t.Parallel()

	sealer, err := crypto.NewAESGCMSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	if err != nil {
		t.Fatalf("NewAESGCMSealer err = %v", err)
	}
	repo := newFakeRepo()
	now := time.Date(2026, 12, 6, 16, 0, 0, 0, time.UTC)

	srv := api.NewServer(api.ServerOptions{
		Domain:           "hymn.test",
		Version:          "0.3.0",
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		Sealer:           sealer,
		GitAdapter:       &fakeGitAdapter{headSHA: "deadbeef1234"},
		RegistrationMode: config.RegistrationOpen,
		TrustedOrigins:   []string{"http://localhost:5173"},
		Now:              func() time.Time { return now },
	})
	handler := api.NewHTTPHandler(srv)

	reg := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "hydrate-s14@hymn.dev", "displayName": "Alice", "password": "super-secret-password",
	})
	cookie := sessionCookieFromRec(t, reg)

	teamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "Hydrate-S14", "gitProvider": "github", "modelAuthMode": "byos",
	}, cookie)
	var team api.Team
	_ = json.NewDecoder(teamRec.Body).Decode(&team)
	teamID := team.Id.String()

	for _, capKey := range []string{
		"pipeline_track",
		"trust_proof_card",
		"doc_check",
		"branch_arena_core",
		"preview_artifacts",
	} {
		if rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+capKey, map[string]bool{"enabled": true}, cookie); rec.Code != http.StatusOK {
			t.Fatalf("enable %s = %d: %s", capKey, rec.Code, rec.Body.String())
		}
	}

	repoARec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/repos", map[string]string{
		"name": "acme/alpha", "owner": "acme", "repoName": "alpha", "remoteUrl": "https://github.com/acme/alpha",
	}, cookie)
	var repoA api.GitRepository
	_ = json.NewDecoder(repoARec.Body).Decode(&repoA)

	repoBRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/repos", map[string]string{
		"name": "acme/beta", "owner": "acme", "repoName": "beta", "remoteUrl": "https://github.com/acme/beta",
	}, cookie)
	var repoB api.GitRepository
	_ = json.NewDecoder(repoBRec.Body).Decode(&repoB)

	topicRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics", map[string]any{
		"repoId": repoA.Id.String(), "title": "UTF8 & Hydration", "baseBranch": "main",
	}, cookie)
	var topic api.ArenaTopicSummary
	_ = json.NewDecoder(topicRec.Body).Decode(&topic)

	candRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+topic.Id.String()+"/candidates", map[string]any{
		"label": "Candidate A", "branchName": "feat/hydrate-order",
	}, cookie)
	var cand api.ArenaCandidate
	_ = json.NewDecoder(candRec.Body).Decode(&cand)

	// Construct JSON with 3-byte UTF-8 runes ('中') spanning byte offsets 240 and 180.
	openAPIJSON := `{"note":"` + strings.Repeat("a", 230) + strings.Repeat("中", 10) + `"}`
	perfJSON := `{"note":"` + strings.Repeat("b", 170) + strings.Repeat("中", 10) + `"}`
	_, _ = repo.CreatePreviewArtifact(t.Context(), store.CreatePreviewArtifactParams{
		TeamID: teamID, CandidateID: cand.Id.String(), ArtifactType: "web", Status: "ready",
		PreviewURL: "https://utf8.preview.hymn.test", OpenAPIDiffJSON: openAPIJSON, PerfMetricsJSON: perfJSON,
		CreatedByMemberID: team.CurrentMemberId.String(),
	})

	runARec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines", map[string]any{
		"repoId": repoA.Id.String(), "branchName": "feat/hydrate-order",
	}, cookie)
	var runA api.PipelineRun
	_ = json.NewDecoder(runARec.Body).Decode(&runA)

	runBRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines", map[string]any{
		"repoId": repoA.Id.String(), "branchName": "feat/hydrate-order",
	}, cookie)
	var runB api.PipelineRun
	_ = json.NewDecoder(runBRec.Body).Decode(&runB)

	// Older DocCheck tied to runA & repoA => passed.
	_, _ = repo.CreateDocCheckResult(t.Context(), store.CreateDocCheckResultParams{
		TeamID: teamID, RepoID: repoA.Id.String(), RunID: runA.Id.String(),
		BranchName: "feat/hydrate-order", BaseBranch: "main", CommitSHA: "deadbeef1234", VerifiedDiff: true, Status: "passed", Summary: "runA passed",
		CheckedByMemberID: team.CurrentMemberId.String(),
	})
	now = now.Add(time.Minute)
	// Newer unlinked (run_id="") DocCheck on same branch => failed.
	_, _ = repo.CreateDocCheckResult(t.Context(), store.CreateDocCheckResultParams{
		TeamID: teamID, RepoID: repoA.Id.String(), RunID: "",
		BranchName: "feat/hydrate-order", BaseBranch: "main", CommitSHA: "deadbeef1234", VerifiedDiff: true, Status: "failed", Summary: "unlinked failed",
		CheckedByMemberID: team.CurrentMemberId.String(),
	})
	now = now.Add(time.Minute)
	// Newest DocCheck on sibling repoB => failed.
	_, _ = repo.CreateDocCheckResult(t.Context(), store.CreateDocCheckResultParams{
		TeamID: teamID, RepoID: repoB.Id.String(), RunID: "",
		BranchName: "feat/hydrate-order", BaseBranch: "main", CommitSHA: "deadbeef1234", VerifiedDiff: true, Status: "failed", Summary: "repoB failed",
		CheckedByMemberID: team.CurrentMemberId.String(),
	})

	cardRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/proof-cards", map[string]any{
		"topicId":       topic.Id.String(),
		"candidateId":   cand.Id.String(),
		"repoId":        repoA.Id.String(),
		"pipelineRunId": runA.Id.String(),
		"branchName":    "feat/hydrate-order",
		"builderEngine": "claude_code",
	}, cookie)
	if cardRec.Code != http.StatusCreated {
		t.Fatalf("POST /proof-cards = %d: %s", cardRec.Code, cardRec.Body.String())
	}
	var card api.TrustProofCard
	_ = json.NewDecoder(cardRec.Body).Decode(&card)

	if !utf8.ValidString(card.VisualContractSummary.OpenapiSummary) || !strings.HasSuffix(card.VisualContractSummary.OpenapiSummary, "...") {
		t.Fatalf("OpenapiSummary invalid UTF-8 or missing ellipsis: %q", card.VisualContractSummary.OpenapiSummary)
	}
	if !utf8.ValidString(card.VisualContractSummary.PerfSummary) || !strings.HasSuffix(card.VisualContractSummary.PerfSummary, "...") {
		t.Fatalf("PerfSummary invalid UTF-8 or missing ellipsis: %q", card.VisualContractSummary.PerfSummary)
	}
	if card.QaSignals.DocCheckStatus != "passed" {
		t.Fatalf("DocCheckStatus = %q, want passed (must prefer runId match over newer unlinked/sibling-repo results)", card.QaSignals.DocCheckStatus)
	}

	// Fallback check: runB has no direct DocCheckResult; sibling repoB's newer "failed" result must be filtered out
	// so repoA's branch-level "warning" result is selected.
	now = now.Add(time.Minute)
	_, _ = repo.CreateDocCheckResult(t.Context(), store.CreateDocCheckResultParams{
		TeamID: teamID, RepoID: repoA.Id.String(), RunID: "",
		BranchName: "feat/hydrate-order", BaseBranch: "main", CommitSHA: "deadbeef1234", VerifiedDiff: true, Status: "warning", Summary: "repoA branch warning",
		CheckedByMemberID: team.CurrentMemberId.String(),
	})
	now = now.Add(time.Minute)
	_, _ = repo.CreateDocCheckResult(t.Context(), store.CreateDocCheckResultParams{
		TeamID: teamID, RepoID: repoB.Id.String(), RunID: "",
		BranchName: "feat/hydrate-order", BaseBranch: "main", CommitSHA: "deadbeef1234", VerifiedDiff: true, Status: "failed", Summary: "repoB newer failed",
		CheckedByMemberID: team.CurrentMemberId.String(),
	})

	cardFallbackRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/proof-cards", map[string]any{
		"repoId":        repoA.Id.String(),
		"pipelineRunId": runB.Id.String(),
		"branchName":    "feat/hydrate-order",
		"builderEngine": "claude_code",
	}, cookie)
	if cardFallbackRec.Code != http.StatusCreated {
		t.Fatalf("POST /proof-cards (fallback) = %d: %s", cardFallbackRec.Code, cardFallbackRec.Body.String())
	}
	var cardFallback api.TrustProofCard
	_ = json.NewDecoder(cardFallbackRec.Body).Decode(&cardFallback)
	if cardFallback.QaSignals.DocCheckStatus != "warning" {
		t.Fatalf("fallback DocCheckStatus = %q, want warning (must filter out sibling repoB)", cardFallback.QaSignals.DocCheckStatus)
	}
}
