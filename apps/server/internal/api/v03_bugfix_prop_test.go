package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/api"
	"github.com/hymn-dev/hymn/apps/server/internal/crypto"
	"github.com/hymn-dev/hymn/apps/server/internal/platform/config"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/sshproxy"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
	"github.com/hymn-dev/hymn/apps/server/internal/workspace"
)

func propAPIRandomToken(rng *rand.Rand, n int) string {
	const chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	var b strings.Builder
	b.Grow(n)
	for range n {
		b.WriteByte(chars[rng.IntN(len(chars))])
	}
	return b.String()
}

func setupPropUserTeam(t *testing.T, handler http.Handler, suffix string) (teamID string, ownerCookie, bobCookie *http.Cookie, bobMemberID string, nodesByPath map[string]string, rolesBySlug map[string]string) {
	t.Helper()
	regA := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "alice-" + suffix + "@hymn.test", "displayName": "Alice", "password": "password123",
	})
	if regA.Code != http.StatusCreated {
		t.Fatalf("register alice-%s = %d: %s", suffix, regA.Code, regA.Body.String())
	}
	ownerCookie = sessionCookieFromRec(t, regA)

	regB := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "bob-" + suffix + "@hymn.test", "displayName": "Bob", "password": "password123",
	})
	if regB.Code != http.StatusCreated {
		t.Fatalf("register bob-%s = %d: %s", suffix, regB.Code, regB.Body.String())
	}
	bobCookie = sessionCookieFromRec(t, regB)

	teamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "Prop-" + suffix, "gitProvider": "github", "modelAuthMode": "byos",
	}, ownerCookie)
	if teamRec.Code != http.StatusCreated {
		t.Fatalf("create team %s = %d: %s", suffix, teamRec.Code, teamRec.Body.String())
	}
	var team api.Team
	_ = json.NewDecoder(teamRec.Body).Decode(&team)
	teamID = team.Id.String()

	invRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/invites", map[string]int32{"maxUses": 4}, ownerCookie)
	var inv api.TeamInvite
	_ = json.NewDecoder(invRec.Body).Decode(&inv)
	joinRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/join", map[string]string{"code": inv.Code}, bobCookie)
	var teamBob api.Team
	_ = json.NewDecoder(joinRec.Body).Decode(&teamBob)
	bobMemberID = teamBob.CurrentMemberId.String()

	return
}

func fetchPropACLOverview(t *testing.T, handler http.Handler, teamID string, ownerCookie *http.Cookie) (map[string]string, map[string]string) {
	t.Helper()
	ovRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/acl/overview", nil, ownerCookie)
	if ovRec.Code != http.StatusOK {
		t.Fatalf("GET /acl/overview = %d: %s", ovRec.Code, ovRec.Body.String())
	}
	var ov api.AclOverviewResponse
	_ = json.NewDecoder(ovRec.Body).Decode(&ov)
	nodesByPath := make(map[string]string, len(ov.Nodes))
	for _, n := range ov.Nodes {
		nodesByPath[n.Path] = n.Id.String()
	}
	rolesBySlug := make(map[string]string, len(ov.Roles))
	for _, r := range ov.Roles {
		rolesBySlug[r.Slug] = r.Id.String()
	}
	return nodesByPath, rolesBySlug
}

func TestPropertyApprovalTargetSwapAlwaysRejectedAndSSHExitMapped(t *testing.T) {
	t.Parallel()

	sealer, err := crypto.NewAESGCMSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	if err != nil {
		t.Fatalf("NewAESGCMSealer err = %v", err)
	}
	repo := newFakeRepo()
	sshExec := &fakeSSHExecutor{}
	srv := api.NewServer(api.ServerOptions{
		Domain:           "hymn.test",
		Version:          "0.3.0",
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		Sealer:           sealer,
		SSHExecutor:      sshExec,
		RegistrationMode: config.RegistrationOpen,
		Now:              func() time.Time { return time.Date(2026, 12, 10, 1, 0, 0, 0, time.UTC) },
	})
	handler := api.NewHTTPHandler(srv)

	teamID, cookieA, cookieB, bobID, _, _ := setupPropUserTeam(t, handler, "prop-app-swap")
	for _, capKey := range []string{"tree_acl", "access_resource_map", "ssh_secret_proxy", "high_risk_approval"} {
		if rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+capKey, map[string]bool{"enabled": true}, cookieA); rec.Code != http.StatusOK {
			t.Fatalf("enable %s = %d", capKey, rec.Code)
		}
	}
	nodes, _ := fetchPropACLOverview(t, handler, teamID, cookieA)
	if rec := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]any{
		"subjectType": "member", "memberId": bobID, "nodeId": nodes["/team"], "permission": "read",
	}, cookieA); rec.Code != http.StatusOK {
		t.Fatalf("put /team read = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]any{
		"subjectType": "member", "memberId": bobID, "nodeId": nodes["/team/resources"], "permission": "approve",
	}, cookieA); rec.Code != http.StatusOK {
		t.Fatalf("put /team/resources approve = %d: %s", rec.Code, rec.Body.String())
	}

	resRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources", map[string]any{
		"name": "Prop SSH", "kind": "ssh", "parentPath": "/team/resources/prod",
		"targetHost": "prod-0.internal", "targetPort": 22, "targetUser": "deploy",
		"secret": "ssh-private-key-prop", "hostKeyFingerprint": "SHA256:init",
	}, cookieA)
	if resRec.Code != http.StatusCreated {
		t.Fatalf("create resource = %d: %s", resRec.Code, resRec.Body.String())
	}
	var res api.ManagedResource
	_ = json.NewDecoder(resRec.Body).Decode(&res)
	resID := res.Id.String()

	const seed uint64 = 0xa9910011
	rng := rand.New(rand.NewPCG(seed, seed^0x1111))

	// Part A: Randomized exit codes 0..255 map deterministically to succeeded vs failed.
	for trial := range 20 {
		var exitCode int32
		if trial == 0 || trial%4 == 0 {
			exitCode = 0
		} else {
			exitCode = int32(1 + rng.IntN(255))
		}
		sshExec.res = sshproxy.ExecResult{ExitCode: exitCode}

		pendingRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources/"+resID+"/ssh/exec", map[string]any{
			"command": "systemctl restart svc",
		}, cookieB)
		if pendingRec.Code != http.StatusAccepted {
			t.Fatalf("trial=%d: pending = %d", trial, pendingRec.Code)
		}
		var pending api.ApprovalPendingResponse
		_ = json.NewDecoder(pendingRec.Body).Decode(&pending)
		_ = doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/approvals/"+pending.ApprovalRequest.Id.String()+"/decide", map[string]any{
			"decision": "approve",
		}, cookieA)
		execRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/approvals/"+pending.ApprovalRequest.Id.String()+"/execute", map[string]any{}, cookieB)
		if execRec.Code != http.StatusOK {
			t.Fatalf("trial=%d: execute = %d: %s", trial, execRec.Code, execRec.Body.String())
		}
		var execResp api.ApprovalExecutionResponse
		_ = json.NewDecoder(execRec.Body).Decode(&execResp)
		want := api.ApprovalExecutionStatusSucceeded
		if exitCode != 0 {
			want = api.ApprovalExecutionStatusFailed
		}
		if execResp.Approval.ExecutionStatus != want {
			t.Fatalf("trial=%d (exitCode=%d): executionStatus=%q, want %q", trial, exitCode, execResp.Approval.ExecutionStatus, want)
		}
	}

	// Part B: Any mutation to targetHost, targetPort, targetUser, or hostKeyFingerprint before execution yields 409 CONFLICT.
	mutations := []map[string]any{
		{"targetHost": "swapped-host.internal"},
		{"targetPort": 2222},
		{"targetUser": "root"},
		{"hostKeyFingerprint": "SHA256:swapped-key"},
	}
	for idx, patch := range mutations {
		pendingRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources/"+resID+"/ssh/exec", map[string]any{
			"command": "systemctl restart worker",
		}, cookieB)
		var pending api.ApprovalPendingResponse
		_ = json.NewDecoder(pendingRec.Body).Decode(&pending)
		_ = doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/approvals/"+pending.ApprovalRequest.Id.String()+"/decide", map[string]any{
			"decision": "approve",
		}, cookieA)
		if upd := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/resources/"+resID, patch, cookieA); upd.Code != http.StatusOK {
			t.Fatalf("mutation %d PATCH = %d: %s", idx, upd.Code, upd.Body.String())
		}
		if execRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/approvals/"+pending.ApprovalRequest.Id.String()+"/execute", map[string]any{}, cookieB); execRec.Code != http.StatusConflict {
			t.Fatalf("mutation %d execute after target swap = %d, want 409", idx, execRec.Code)
		}
	}
}

func TestPropertyProxyAuditLogScrubsLegacySecretsOnRead(t *testing.T) {
	t.Parallel()

	repo := newFakeRepo()
	srv := api.NewServer(api.ServerOptions{
		Domain:           "hymn.test",
		Version:          "0.3.0",
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		RegistrationMode: config.RegistrationOpen,
		Now:              func() time.Time { return time.Date(2026, 12, 10, 2, 0, 0, 0, time.UTC) },
	})
	handler := api.NewHTTPHandler(srv)
	teamID, cookieA, _, bobID, _, _ := setupPropUserTeam(t, handler, "prop-audit-scrub")
	for _, capKey := range []string{"access_resource_map", "ssh_secret_proxy"} {
		_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+capKey, map[string]bool{"enabled": true}, cookieA)
	}

	const seed uint64 = 0xa0d17012
	rng := rand.New(rand.NewPCG(seed, seed^0x2222))
	secrets := make([]string, 0, 40)

	for trial := range 40 {
		secret := "sk-legacy-" + propAPIRandomToken(rng, 20)
		secrets = append(secrets, secret)
		var summary, errMsg string
		switch trial % 3 {
		case 0:
			summary = "curl -H 'Authorization: Bearer " + secret + "'"
		case 1:
			summary = "psql postgres://admin:" + secret + "@db.internal:5432/app"
		default:
			summary = "api_key=" + secret
			errMsg = "failed with token=" + secret
		}
		if _, err := repo.InsertProxyAuditLog(context.Background(), store.CreateProxyAuditLogParams{
			TeamID:             teamID,
			MemberID:           bobID,
			PermissionNodePath: "/team/resources/prod",
			Kind:               "http",
			Action:             "read",
			RequestSummary:     summary,
			Decision:           "allowed",
			ErrorMessage:       errMsg,
		}); err != nil {
			t.Fatalf("InsertProxyAuditLog err = %v", err)
		}
	}

	rec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/proxy-audit", nil, cookieA)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /proxy-audit = %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, s := range secrets {
		if strings.Contains(body, s) {
			t.Fatalf("GET /proxy-audit leaked legacy secret %q", s)
		}
	}
}

func TestPropertyPublicReviewArtifactsAlwaysScrubSecrets(t *testing.T) {
	t.Parallel()

	repo := newFakeRepo()
	srv := api.NewServer(api.ServerOptions{
		Domain:           "hymn.test",
		Version:          "0.3.0",
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		RegistrationMode: config.RegistrationOpen,
		Now:              func() time.Time { return time.Date(2026, 12, 10, 3, 0, 0, 0, time.UTC) },
	})
	handler := api.NewHTTPHandler(srv)
	teamID, cookieA, _, _, _, _ := setupPropUserTeam(t, handler, "prop-pub-art")
	_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/shareable_review_link", map[string]bool{"enabled": true}, cookieA)

	topicRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics", map[string]any{
		"title": "Public Scrub Prop", "baseBranch": "main",
	}, cookieA)
	var topic api.ArenaTopicSummary
	_ = json.NewDecoder(topicRec.Body).Decode(&topic)
	candRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+topic.Id.String()+"/candidates", map[string]any{
		"label": "Candidate One", "branchName": "feat/pub-scrub",
	}, cookieA)
	var cand api.ArenaCandidate
	_ = json.NewDecoder(candRec.Body).Decode(&cand)

	shareRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+topic.Id.String()+"/share-links", map[string]any{
		"label": "Prop Link", "allowPins": true, "allowVotes": true, "expiresInHours": 24,
	}, cookieA)
	var shareCreated api.CreateArenaShareLinkResponse
	_ = json.NewDecoder(shareRec.Body).Decode(&shareCreated)
	verifyRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/public/review/"+shareCreated.ShareToken+"/verify", map[string]any{
		"guestName": "Guest", "accessCode": shareCreated.AccessCode,
	})
	var verifyResp api.VerifyPublicReviewResponse
	_ = json.NewDecoder(verifyRec.Body).Decode(&verifyResp)

	const seed uint64 = 0x70b10013
	rng := rand.New(rand.NewPCG(seed, seed^0x3333))
	secrets := make([]string, 0, 20)

	for trial := range 20 {
		s1 := "sk-art-" + propAPIRandomToken(rng, 20)
		s2 := "ghp_" + propAPIRandomToken(rng, 20)
		secrets = append(secrets, s1, s2)
		artRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/candidates/"+cand.Id.String()+"/artifacts", map[string]any{
			"artifactType":       "api",
			"status":             "ready",
			"openapiDiffJson":    fmt.Sprintf(`{"header":"Authorization: Bearer %s"}`, s1),
			"perfMetricsJson":    fmt.Sprintf(`{"otp":"%06d-%s","p95Ms":%d}`, rng.IntN(999999), s2, 10+trial),
			"sampleResponseJson": fmt.Sprintf(`{"access_token":"%s","trial":%d}`, s1, trial),
		}, cookieA)
		if artRec.Code != http.StatusCreated {
			t.Fatalf("trial=%d create artifact = %d: %s", trial, artRec.Code, artRec.Body.String())
		}
	}

	guestReq := httptest.NewRequest(http.MethodGet, "/api/v1/public/review/"+shareCreated.ShareToken, nil)
	guestReq.Header.Set("Authorization", "Bearer "+verifyResp.GuestToken)
	guestRec := httptest.NewRecorder()
	handler.ServeHTTP(guestRec, guestReq)
	if guestRec.Code != http.StatusOK {
		t.Fatalf("GET public review = %d: %s", guestRec.Code, guestRec.Body.String())
	}
	body := guestRec.Body.String()
	for _, s := range secrets {
		if strings.Contains(body, s) {
			t.Fatalf("public review payload leaked artifact secret %q", s)
		}
	}
}

func TestPropertyBugAIFixStatusRequiresCodeWriteACL(t *testing.T) {
	t.Parallel()

	repo := newFakeRepo()
	srv := api.NewServer(api.ServerOptions{
		Domain:           "hymn.test",
		Version:          "0.3.0",
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		RegistrationMode: config.RegistrationOpen,
		Now:              func() time.Time { return time.Date(2026, 12, 10, 4, 0, 0, 0, time.UTC) },
	})
	handler := api.NewHTTPHandler(srv)
	teamID, cookieA, cookieB, bobID, _, _ := setupPropUserTeam(t, handler, "prop-bug-fix")
	for _, capKey := range []string{"tree_acl", "bug_floating_ball", "bug_to_ai_fix"} {
		_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+capKey, map[string]bool{"enabled": true}, cookieA)
	}
	nodes, _ := fetchPropACLOverview(t, handler, teamID, cookieA)
	if rec := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]any{
		"subjectType": "member", "memberId": bobID, "nodeId": nodes["/team"], "permission": "read",
	}, cookieA); rec.Code != http.StatusOK {
		t.Fatalf("put /team read = %d: %s", rec.Code, rec.Body.String())
	}
	bugRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bugs", map[string]any{
		"title": "Fix status matrix bug",
	}, cookieA)
	var bug api.BugReport
	_ = json.NewDecoder(bugRec.Body).Decode(&bug)

	perms := []string{"deny", "read", "use", "approve", "manage"}
	canWrite := func(p string) bool { return p == "use" || p == "manage" }
	statuses := []string{"queued", "running", "ready_for_retest", "failed"}

	idx := 0
	for _, qaPerm := range perms {
		for _, codePerm := range perms {
			_ = doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]any{
				"subjectType": "member", "memberId": bobID, "nodeId": nodes["/team/qa"], "permission": qaPerm,
			}, cookieA)
			_ = doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]any{
				"subjectType": "member", "memberId": bobID, "nodeId": nodes["/team/code"], "permission": codePerm,
			}, cookieA)

			st := statuses[idx%len(statuses)]
			idx++
			rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/bugs/"+bug.Id.String()+"/ai-fix", map[string]any{
				"status": st,
			}, cookieB)
			wantOK := canWrite(qaPerm) && canWrite(codePerm)
			if wantOK && rec.Code != http.StatusOK {
				t.Fatalf("(qa=%s, code=%s): got %d, want 200: %s", qaPerm, codePerm, rec.Code, rec.Body.String())
			}
			if !wantOK && rec.Code != http.StatusForbidden {
				t.Fatalf("(qa=%s, code=%s): got %d, want 403", qaPerm, codePerm, rec.Code)
			}
		}
	}
}

func TestPropertyIDEAuthorizedKeysDistinguishesDNSErrorVsMismatch(t *testing.T) {
	t.Parallel()

	var mu sync.Mutex
	var mode int // 0=dnsErr, 1=disjoint, 2=match
	var targetIP netip.Addr

	repo := newFakeRepo()
	srv := api.NewServer(api.ServerOptions{
		Domain:           "hymn.test",
		Version:          "0.3.0",
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		RegistrationMode: config.RegistrationOpen,
		WorkspaceLookup: func(_ context.Context, _, _ string) ([]netip.Addr, error) {
			mu.Lock()
			defer mu.Unlock()
			switch mode {
			case 0:
				return nil, errors.New("synthetic dns timeout")
			case 1:
				return []netip.Addr{netip.MustParseAddr("172.16.99.99")}, nil
			default:
				return []netip.Addr{targetIP}, nil
			}
		},
	})
	handler := api.NewHTTPHandler(srv)

	const seed uint64 = 0x1de00015
	rng := rand.New(rand.NewPCG(seed, seed^0x5555))

	for trial := range 40 {
		var remoteAddr string
		var ip netip.Addr
		if trial%2 == 0 {
			ip = netip.AddrFrom4([4]byte{10, byte(rng.IntN(250) + 1), byte(rng.IntN(250)), byte(rng.IntN(250) + 1)})
			remoteAddr = fmt.Sprintf("%s:%d", ip.String(), 30000+rng.IntN(10000))
		} else {
			ip = netip.MustParseAddr(fmt.Sprintf("fd00:42::%x", 10+trial))
			remoteAddr = fmt.Sprintf("[%s]:%d", ip.String(), 30000+rng.IntN(10000))
		}

		wsID := uuid.NewString()
		for m := range 3 {
			mu.Lock()
			mode = m
			targetIP = ip
			mu.Unlock()

			req := httptest.NewRequest(http.MethodGet, "/api/v1/ide-bridge/authorized-keys?workspaceId="+wsID, nil)
			req.RemoteAddr = remoteAddr
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			switch m {
			case 0:
				if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "SOURCE_UNAVAILABLE") {
					t.Fatalf("trial=%d DNS error = %d (%s), want 503 SOURCE_UNAVAILABLE", trial, rec.Code, rec.Body.String())
				}
			case 1:
				if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "ACL_DENIED") {
					t.Fatalf("trial=%d IP mismatch = %d (%s), want 403 ACL_DENIED", trial, rec.Code, rec.Body.String())
				}
			case 2:
				if rec.Code == http.StatusServiceUnavailable || rec.Code == http.StatusForbidden {
					t.Fatalf("trial=%d matching IP rejected unexpectedly by middleware: %d (%s)", trial, rec.Code, rec.Body.String())
				}
			}
		}
	}
}

func TestPropertyCreateBotJobTaskGateMatrix(t *testing.T) {
	t.Parallel()

	repo := newFakeRepo()
	srv := api.NewServer(api.ServerOptions{
		Domain:           "hymn.test",
		Version:          "0.3.0",
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		RegistrationMode: config.RegistrationOpen,
		Now:              func() time.Time { return time.Date(2026, 12, 10, 5, 0, 0, 0, time.UTC) },
	})
	handler := api.NewHTTPHandler(srv)
	teamID, cookieA, cookieB, bobID, _, _ := setupPropUserTeam(t, handler, "prop-bot-task-gate")

	taskRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/tasks", map[string]any{
		"title": "Matrix Task",
	}, cookieA)
	var task api.TaskCard
	_ = json.NewDecoder(taskRec.Body).Decode(&task)

	for _, capKey := range []string{"team_bots", "tree_acl"} {
		_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+capKey, map[string]bool{"enabled": true}, cookieA)
	}
	nodes, roles := fetchPropACLOverview(t, handler, teamID, cookieA)
	if rec := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]any{
		"subjectType": "member", "memberId": bobID, "nodeId": nodes["/team"], "permission": "read",
	}, cookieA); rec.Code != http.StatusOK {
		t.Fatalf("put /team read = %d: %s", rec.Code, rec.Body.String())
	}
	botRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bots", map[string]any{
		"displayName": "Matrix Bot", "slug": "matrix-bot", "roleIds": []string{roles["developer"]},
	}, cookieA)
	if botRec.Code != http.StatusCreated {
		t.Fatalf("create matrix bot = %d: %s", botRec.Code, botRec.Body.String())
	}
	var bot api.TeamBotProfile
	_ = json.NewDecoder(botRec.Body).Decode(&bot)

	for _, simpleTaskBoard := range []bool{false, true} {
		_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/simple_task_board", map[string]bool{"enabled": simpleTaskBoard}, cookieA)
		for _, codePerm := range []string{"read", "use"} {
			_ = doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]any{
				"subjectType": "member", "memberId": bobID, "nodeId": nodes["/team/code"], "permission": codePerm,
			}, cookieA)
			for _, withTask := range []bool{false, true} {
				payload := map[string]any{
					"botMemberId": bot.MemberId.String(),
					"title":       fmt.Sprintf("job-%v-%s-%v", simpleTaskBoard, codePerm, withTask),
				}
				if withTask {
					payload["taskId"] = task.Id.String()
				}
				rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs", payload, cookieB)
				wantOK := codePerm == "use" && (!withTask || simpleTaskBoard)
				if wantOK {
					if rec.Code != http.StatusCreated {
						t.Fatalf("matrix(%v,%s,%v) = %d (%s), want 201", simpleTaskBoard, codePerm, withTask, rec.Code, rec.Body.String())
					}
				} else if rec.Code != http.StatusForbidden {
					t.Fatalf("matrix(%v,%s,%v) = %d (%s), want 403", simpleTaskBoard, codePerm, withTask, rec.Code, rec.Body.String())
				}
			}
		}
	}
}

func TestPropertyCompleteBotJobConflictAtomicSnapshot(t *testing.T) {
	t.Parallel()

	repo := newFakeRepo()
	srv := api.NewServer(api.ServerOptions{
		Domain:           "hymn.test",
		Version:          "0.3.0",
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		RegistrationMode: config.RegistrationOpen,
		Now:              func() time.Time { return time.Date(2026, 12, 10, 6, 0, 0, 0, time.UTC) },
	})
	handler := api.NewHTTPHandler(srv)
	teamID, cookieA, _, _, _, _ := setupPropUserTeam(t, handler, "prop-bot-conflict")
	for _, capKey := range []string{"team_bots", "workspace_snapshot_handoff", "tree_acl"} {
		_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+capKey, map[string]bool{"enabled": true}, cookieA)
	}
	_, roles := fetchPropACLOverview(t, handler, teamID, cookieA)
	botRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bots", map[string]any{
		"displayName": "Conflict Bot", "slug": "conflict-bot", "maxConcurrentJobs": 4, "roleIds": []string{roles["developer"]},
	}, cookieA)
	if botRec.Code != http.StatusCreated {
		t.Fatalf("create conflict bot = %d: %s", botRec.Code, botRec.Body.String())
	}
	var bot api.TeamBotProfile
	_ = json.NewDecoder(botRec.Body).Decode(&bot)

	const workers = 4
	for trial := range 15 {
		jobRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs", map[string]any{
			"botMemberId": bot.MemberId.String(),
			"title":       fmt.Sprintf("Conflict Job %d", trial),
		}, cookieA)
		if jobRec.Code != http.StatusCreated {
			t.Fatalf("trial=%d create bot job = %d: %s", trial, jobRec.Code, jobRec.Body.String())
		}
		var job api.AsyncAgentJob
		_ = json.NewDecoder(jobRec.Body).Decode(&job)
		if startRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs/"+job.Id.String()+"/start", map[string]any{}, cookieA); startRec.Code != http.StatusOK {
			t.Fatalf("trial=%d start = %d: %s", trial, startRec.Code, startRec.Body.String())
		}

		snapsBefore, _ := repo.ListWorkspaceSnapshots(context.Background(), teamID)

		var wg sync.WaitGroup
		codes := make(chan int, workers)
		for w := range workers {
			wg.Add(1)
			go func(workerIdx int) {
				defer wg.Done()
				rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bot-jobs/"+job.Id.String()+"/complete", map[string]any{
					"hasConflict":      true,
					"touchedPaths":     []string{fmt.Sprintf("src/file_%d.ts", workerIdx)},
					"dirtyDiffSummary": fmt.Sprintf("diff --git a/src/file_%d.ts b/src/file_%d.ts\n+conflict\n", workerIdx, workerIdx),
				}, cookieA)
				codes <- rec.Code
			}(w)
		}
		wg.Wait()
		close(codes)

		var okCnt, conflictCnt int
		for code := range codes {
			switch code {
			case http.StatusOK:
				okCnt++
			case http.StatusConflict:
				conflictCnt++
			default:
				t.Fatalf("trial=%d unexpected status=%d", trial, code)
			}
		}
		if okCnt != 1 || conflictCnt != workers-1 {
			t.Fatalf("trial=%d: ok=%d conflict=%d, want 1 and %d", trial, okCnt, conflictCnt, workers-1)
		}
		snapsAfter, _ := repo.ListWorkspaceSnapshots(context.Background(), teamID)
		if len(snapsAfter) != len(snapsBefore)+1 {
			t.Fatalf("trial=%d: snapshot count grew from %d to %d, want exactly +1", trial, len(snapsBefore), len(snapsAfter))
		}
	}
}

func TestPropertyDocCheckBaseBranchBracketPathsAndAtomicStageUpdate(t *testing.T) {
	t.Parallel()

	repo := newFakeRepo()
	gitAd := &fakeRemovedGitAdapter{fakeGitAdapter: &fakeGitAdapter{headSHA: "abc12345"}}
	srv := api.NewServer(api.ServerOptions{
		Domain:           "hymn.test",
		Version:          "0.3.0",
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		GitAdapter:       gitAd,
		RegistrationMode: config.RegistrationOpen,
		Now:              func() time.Time { return time.Date(2026, 12, 10, 7, 0, 0, 0, time.UTC) },
	})
	handler := api.NewHTTPHandler(srv)
	teamID, cookieA, _, _, _, _ := setupPropUserTeam(t, handler, "prop-doc-atomic")
	repoRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/repos", map[string]any{
		"name": "acme/web", "owner": "acme", "repoName": "web", "remoteUrl": "https://github.com/acme/web.git",
	}, cookieA)
	var gitRepo api.GitRepository
	_ = json.NewDecoder(repoRec.Body).Decode(&gitRepo)
	repoID := gitRepo.Id.String()

	for _, capKey := range []string{"pipeline_track", "doc_check"} {
		_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+capKey, map[string]bool{"enabled": true}, cookieA)
	}
	_ = doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/doc-check/rules", map[string]any{
		"repoId": repoID, "name": "Next Dynamic Route Docs",
		"sourceGlob": "apps/web/src/app/**", "requiredDocGlobs": []string{"docs/routes/**"}, "enforcement": "block", "enabled": true,
	}, cookieA)

	const seed uint64 = 0xd0c10018
	rng := rand.New(rand.NewPCG(seed, seed^0x4444))
	bracketNames := []string{"[id]", "[slug]", "[[...catchall]]", "[locale]"}

	for trial := range 20 {
		baseBranch := fmt.Sprintf("release/v0.%d", 1+rng.IntN(9))
		bracket := bracketNames[rng.IntN(len(bracketNames))]
		srcPath := fmt.Sprintf("apps/web/src/app/%s/page.tsx", bracket)
		docUpdated := trial%2 == 0

		runRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines", map[string]any{
			"repoId": repoID, "branchName": fmt.Sprintf("feat/route-%d", trial), "baseBranch": baseBranch, "commitSha": "abc12345",
		}, cookieA)
		if runRec.Code != http.StatusCreated {
			t.Fatalf("trial=%d createPipelineRun = %d: %s", trial, runRec.Code, runRec.Body.String())
		}
		var pRun api.PipelineRun
		_ = json.NewDecoder(runRec.Body).Decode(&pRun)

		changed := []string{srcPath}
		if docUpdated {
			changed = append(changed, fmt.Sprintf("docs/routes/page-%d.md", trial))
		}
		gitAd.changedFiles = changed
		gitAd.removedFiles = nil

		docRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/doc-check/run", map[string]any{
			"repoId":     repoID,
			"runId":      pRun.Id.String(),
			"branchName": fmt.Sprintf("feat/route-%d", trial),
			"baseBranch": baseBranch,
			"commitSha":  "abc12345",
		}, cookieA)
		if docRec.Code != http.StatusOK {
			t.Fatalf("trial=%d RunDocCheck = %d: %s", trial, docRec.Code, docRec.Body.String())
		}
		if gitAd.lastBaseRef != baseBranch {
			t.Fatalf("trial=%d: baseBranch=%q forwarded, want %q", trial, gitAd.lastBaseRef, baseBranch)
		}
		var docRes api.DocCheckResult
		_ = json.NewDecoder(docRec.Body).Decode(&docRes)
		wantStatus := api.DocCheckStatusFailed
		if docUpdated {
			wantStatus = api.DocCheckStatusPassed
		}
		if docRes.Status != wantStatus {
			t.Fatalf("trial=%d (docUpdated=%v): status=%s, want %s", trial, docUpdated, docRes.Status, wantStatus)
		}
		if docRes.PipelineRun == nil {
			t.Fatalf("trial=%d: expected linked pipelineRun in response", trial)
		}
		var docStageStatus string
		for _, st := range docRes.PipelineRun.Stages {
			if st.StageKey == "doc_check" {
				docStageStatus = string(st.Status)
			}
		}
		if docStageStatus != string(wantStatus) {
			t.Fatalf("trial=%d: atomic doc_check stage status = %q, want %q", trial, docStageStatus, wantStatus)
		}
	}
}

func TestPropertyArenaAdoptionRepoScopedAndRuleTimestampInvalidation(t *testing.T) {
	t.Parallel()

	sealer, _ := crypto.NewAESGCMSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	repo := newFakeRepo()
	gitAd := &fakeGitAdapter{headSHA: "cafebabe0001"}

	var clockMu sync.Mutex
	curNow := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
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
		Now:              nowFn,
	})
	handler := api.NewHTTPHandler(srv)
	teamID, cookieA, _, _, _, _ := setupPropUserTeam(t, handler, "prop-arena-doc")

	repo1Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/repos", map[string]any{
		"name": "acme/one", "owner": "acme", "repoName": "one", "remoteUrl": "https://github.com/acme/one.git",
	}, cookieA)
	var repo1 api.GitRepository
	_ = json.NewDecoder(repo1Rec.Body).Decode(&repo1)
	repo2Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/repos", map[string]any{
		"name": "acme/two", "owner": "acme", "repoName": "two", "remoteUrl": "https://github.com/acme/two.git",
	}, cookieA)
	var repo2 api.GitRepository
	_ = json.NewDecoder(repo2Rec.Body).Decode(&repo2)

	_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/doc_check", map[string]bool{"enabled": true}, cookieA)

	// Enumerate (checkRepoMatches, ruleEnabled, ruleEnforcement=="block", ruleAfterCheck).
	for trial := range 16 {
		checkRepoMatches := (trial & 1) != 0
		ruleEnabled := (trial & 2) != 0
		ruleBlock := (trial & 4) != 0
		ruleAfterCheck := (trial & 8) != 0

		branch := fmt.Sprintf("feat/adopt-prop-%d", trial)
		topicRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics", map[string]any{
			"repoId": repo1.Id.String(), "title": fmt.Sprintf("Topic %d", trial), "baseBranch": "main",
		}, cookieA)
		var topic api.ArenaTopicSummary
		_ = json.NewDecoder(topicRec.Body).Decode(&topic)
		candRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+topic.Id.String()+"/candidates", map[string]any{
			"label": "C1", "branchName": branch,
		}, cookieA)
		var cand api.ArenaCandidate
		_ = json.NewDecoder(candRec.Body).Decode(&cand)

		enforcement := "warn"
		if ruleBlock {
			enforcement = "block"
		}

		// Clean existing rules from prior subcases via DELETE.
		rulesRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/pipelines/doc-check/rules", nil, cookieA)
		var rulesResp struct {
			Items []api.DocCheckRule `json:"items"`
		}
		_ = json.NewDecoder(rulesRec.Body).Decode(&rulesResp)
		for _, old := range rulesResp.Items {
			_ = doJSONRequest(t, handler, http.MethodDelete, "/api/v1/teams/"+teamID+"/pipelines/doc-check/rules/"+old.Id.String(), nil, cookieA)
		}

		createRule := func() {
			rRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/doc-check/rules", map[string]any{
				"repoId":           repo1.Id.String(),
				"name":             fmt.Sprintf("Rule %d", trial),
				"sourceGlob":       "src/**",
				"requiredDocGlobs": []string{"docs/**"},
				"enforcement":      enforcement,
				"enabled":          ruleEnabled,
			}, cookieA)
			if rRec.Code != http.StatusCreated {
				t.Fatalf("trial=%d createRule = %d: %s", trial, rRec.Code, rRec.Body.String())
			}
		}

		if !ruleAfterCheck {
			createRule()
			advanceTime(time.Minute)
		}

		checkRepoID := repo2.Id.String()
		if checkRepoMatches {
			checkRepoID = repo1.Id.String()
		}
		gitAd.changedFiles = []string{"src/main.go", "docs/guide.md"}
		runRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/doc-check/run", map[string]any{
			"repoId":     checkRepoID,
			"branchName": branch,
			"commitSha":  "cafebabe0001",
		}, cookieA)
		if runRec.Code != http.StatusOK {
			t.Fatalf("trial=%d runDocCheck = %d: %s", trial, runRec.Code, runRec.Body.String())
		}

		if ruleAfterCheck {
			advanceTime(time.Minute)
			createRule()
		}

		adoptRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+topic.Id.String()+"/adopt", map[string]any{
			"candidateId": cand.Id.String(),
		}, cookieA)
		wantPass := !ruleEnabled || !ruleBlock || (checkRepoMatches && !ruleAfterCheck)
		if wantPass {
			if adoptRec.Code != http.StatusOK {
				t.Fatalf("trial=%d (match=%v en=%v blk=%v after=%v): got %d (%s), want 200", trial, checkRepoMatches, ruleEnabled, ruleBlock, ruleAfterCheck, adoptRec.Code, adoptRec.Body.String())
			}
		} else if adoptRec.Code != http.StatusConflict {
			t.Fatalf("trial=%d (match=%v en=%v blk=%v after=%v): got %d (%s), want 409", trial, checkRepoMatches, ruleEnabled, ruleBlock, ruleAfterCheck, adoptRec.Code, adoptRec.Body.String())
		}
	}
}

func TestPropertyReleaseEmptySHARejectedAndDCOPendingRespectsCapability(t *testing.T) {
	t.Parallel()

	repo := newFakeRepo()
	srv := api.NewServer(api.ServerOptions{
		Domain:           "hymn.test",
		Version:          "0.3.0",
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		GitAdapter:       &fakeGitAdapter{headSHA: "deadbeef7777"},
		RegistrationMode: config.RegistrationOpen,
		Now:              func() time.Time { return time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC) },
	})
	handler := api.NewHTTPHandler(srv)
	teamID, cookieA, _, _, _, _ := setupPropUserTeam(t, handler, "prop-release-dco")
	repoRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/repos", map[string]any{
		"name": "acme/rel", "owner": "acme", "repoName": "rel", "remoteUrl": "https://github.com/acme/rel.git",
	}, cookieA)
	var gitRepo api.GitRepository
	_ = json.NewDecoder(repoRec.Body).Decode(&gitRepo)
	repoID := gitRepo.Id.String()

	for _, capKey := range []string{"pipeline_track", "release_gate_rollback"} {
		_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+capKey, map[string]bool{"enabled": true}, cookieA)
	}

	// Matrix 1: CreateRelease rejects empty commitSha on repo-backed runs.
	for _, repoBacked := range []bool{false, true} {
		for _, emptyRunSHA := range []bool{false, true} {
			body := map[string]any{"branchName": fmt.Sprintf("feat/rel-%v-%v", repoBacked, emptyRunSHA)}
			if repoBacked {
				body["repoId"] = repoID
			}
			if !emptyRunSHA {
				body["commitSha"] = "deadbeef7777"
			}
			pRunRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines", body, cookieA)
			var pRun api.PipelineRun
			_ = json.NewDecoder(pRunRec.Body).Decode(&pRun)

			relBody := map[string]any{
				"pipelineRunId":      pRun.Id.String(),
				"targetEnvironment":  "staging",
				"versionTag":         fmt.Sprintf("v1.0.%v-%v", repoBacked, emptyRunSHA),
				"commitSha":          "deadbeef7777",
				"branchName":         pRun.BranchName,
				"imageOrArtifactRef": "ghcr.io/acme/rel:v1",
			}
			if repoBacked {
				relBody["repoId"] = repoID
			}
			relRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases", relBody, cookieA)
			if repoBacked && emptyRunSHA {
				if relRec.Code != http.StatusBadRequest {
					t.Fatalf("repo-backed empty run commitSha = %d, want 400", relRec.Code)
				}
			} else if relRec.Code != http.StatusCreated {
				t.Fatalf("CreateRelease(%v,%v) = %d: %s", repoBacked, emptyRunSHA, relRec.Code, relRec.Body.String())
			}
		}
	}

	// Matrix 2: DecideRelease(approve) on pending dco_check succeeds IFF !dcoGateEnabled.
	for _, dcoGateEnabled := range []bool{false, true} {
		_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/dco_gate", map[string]bool{"enabled": dcoGateEnabled}, cookieA)

		pRunRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines", map[string]any{
			"branchName": fmt.Sprintf("feat/dco-mat-%v", dcoGateEnabled),
			"commitSha":  "1111aaaa",
		}, cookieA)
		var pRun api.PipelineRun
		_ = json.NewDecoder(pRunRec.Body).Decode(&pRun)
		for _, st := range pRun.Stages {
			if st.StageKey == "checkout" || st.StageKey == "build_preview" || st.StageKey == "tests" {
				_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/pipelines/"+pRun.Id.String()+"/stages/"+st.Id.String(), map[string]string{"status": "passed"}, cookieA)
			}
		}
		relRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases", map[string]any{
			"pipelineRunId":      pRun.Id.String(),
			"targetEnvironment":  "prod",
			"versionTag":         fmt.Sprintf("v2.0.%v", dcoGateEnabled),
			"commitSha":          "1111aaaa",
			"branchName":         pRun.BranchName,
			"imageOrArtifactRef": "ghcr.io/acme/rel:v2",
		}, cookieA)
		var rel api.ReleaseRecord
		_ = json.NewDecoder(relRec.Body).Decode(&rel)

		decRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases/"+rel.Id.String()+"/decide", map[string]any{
			"decision": "approve",
		}, cookieA)
		if dcoGateEnabled && decRec.Code != http.StatusConflict {
			t.Fatalf("dcoGateEnabled=true pending DCO approve = %d, want 409", decRec.Code)
		}
		if !dcoGateEnabled && decRec.Code != http.StatusOK {
			t.Fatalf("dcoGateEnabled=false pending DCO approve = %d: %s, want 200", decRec.Code, decRec.Body.String())
		}
	}
}

func TestPropertySystemStageLockMatchesGateCapability(t *testing.T) {
	t.Parallel()

	repo := newFakeRepo()
	srv := api.NewServer(api.ServerOptions{
		Domain:           "hymn.test",
		Version:          "0.3.0",
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		RegistrationMode: config.RegistrationOpen,
		Now:              func() time.Time { return time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC) },
	})
	handler := api.NewHTTPHandler(srv)
	teamID, cookieA, _, _, _, _ := setupPropUserTeam(t, handler, "prop-stage-lock")
	_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/pipeline_track", map[string]bool{"enabled": true}, cookieA)

	gates := []struct {
		stageKey string
		capKey   string
	}{
		{"dco_check", "dco_gate"},
		{"doc_check", "doc_check"},
		{"trust_proof", "trust_proof_card"},
		{"release_approval", "release_gate_rollback"},
	}

	for _, enabled := range []bool{false, true} {
		// Create run with explicit custom stages while gates are set to the tested state.
		for _, g := range gates {
			_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+g.capKey, map[string]bool{"enabled": enabled}, cookieA)
		}
		pRunRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines", map[string]any{
			"branchName": fmt.Sprintf("feat/lock-%v", enabled),
			"commitSha":  "bead1234",
			"stages": []map[string]string{
				{"stageKey": "dco_check", "label": "DCO"},
				{"stageKey": "doc_check", "label": "Doc"},
				{"stageKey": "trust_proof", "label": "Proof"},
				{"stageKey": "release_approval", "label": "Release"},
			},
		}, cookieA)
		var pRun api.PipelineRun
		_ = json.NewDecoder(pRunRec.Body).Decode(&pRun)

		for _, st := range pRun.Stages {
			rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/pipelines/"+pRun.Id.String()+"/stages/"+st.Id.String(), map[string]string{
				"status": "passed",
			}, cookieA)
			if enabled && rec.Code != http.StatusForbidden {
				t.Fatalf("enabled=true stage %s manual PATCH = %d, want 403", st.StageKey, rec.Code)
			}
			if !enabled && rec.Code != http.StatusOK {
				t.Fatalf("enabled=false stage %s manual PATCH = %d: %s, want 200", st.StageKey, rec.Code, rec.Body.String())
			}
		}
	}
}

type propCountingWorkspaceAdapter struct {
	*fakeWorkspaceAdapter
	provisionCalls atomic.Int32
}

func (a *propCountingWorkspaceAdapter) Provision(ctx context.Context, req workspace.ProvisionRequest) (workspace.InstanceStatus, error) {
	a.provisionCalls.Add(1)
	return a.fakeWorkspaceAdapter.Provision(ctx, req)
}

func TestPropertyClonedWorkspaceSnapshotRestoreFailsClosed(t *testing.T) {
	t.Parallel()

	repo := newFakeRepo()
	wsAd := &propCountingWorkspaceAdapter{fakeWorkspaceAdapter: &fakeWorkspaceAdapter{}}
	srv := api.NewServer(api.ServerOptions{
		Domain:           "hymn.test",
		Version:          "0.3.0",
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		WorkspaceAdapter: wsAd,
		RegistrationMode: config.RegistrationOpen,
		Now:              func() time.Time { return time.Date(2026, 12, 10, 11, 0, 0, 0, time.UTC) },
	})
	handler := api.NewHTTPHandler(srv)
	teamID, cookieA, _, _, _, _ := setupPropUserTeam(t, handler, "prop-ws-restore")
	meRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/auth/me", nil, cookieA)
	_ = meRec
	teamGetRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID, nil, cookieA)
	var team api.Team
	_ = json.NewDecoder(teamGetRec.Body).Decode(&team)
	aliceMemberID := team.CurrentMemberId.String()

	// Create 2 corrupted snapshots in repo; case 0 points to a non-existent snapshot UUID.
	badContentsSnap, err := repo.CreateWorkspaceSnapshot(context.Background(), store.CreateWorkspaceSnapshotParams{
		TeamID:                    teamID,
		CreatorMemberID:           aliceMemberID,
		BranchName:                "feat/bad-contents",
		UntrackedFileContentsJSON: []byte(`{corrupt-json`),
		SanitizedT3StateJSON:      []byte(`{}`),
		Status:                    "ready",
	})
	if err != nil {
		t.Fatalf("CreateWorkspaceSnapshot badContents err = %v", err)
	}
	badT3Snap, err := repo.CreateWorkspaceSnapshot(context.Background(), store.CreateWorkspaceSnapshotParams{
		TeamID:                    teamID,
		CreatorMemberID:           aliceMemberID,
		BranchName:                "feat/bad-t3",
		UntrackedFileContentsJSON: []byte(`{}`),
		SanitizedT3StateJSON:      []byte(`{corrupt-t3`),
		Status:                    "ready",
	})
	if err != nil {
		t.Fatalf("CreateWorkspaceSnapshot badT3 err = %v", err)
	}

	snapIDs := []string{uuid.NewString(), badContentsSnap.ID, badT3Snap.ID}
	for idx, snapID := range snapIDs {
		wsRec, createErr := repo.CreatePersonalWorkspace(context.Background(), store.CreateWorkspaceParams{
			TeamID:               teamID,
			MemberID:             aliceMemberID,
			ClonedFromSnapshotID: snapID,
			Name:                 fmt.Sprintf("cloned-%d", idx),
			BranchName:           fmt.Sprintf("feat/cloned-%d", idx),
			Status:               "stopped",
			CPUMillicores:        1000,
			MemoryMB:             1024,
			IdleTimeoutMinutes:   30,
		})
		if createErr != nil {
			t.Fatalf("case=%d CreatePersonalWorkspace err = %v", idx, createErr)
		}
		startRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/workspaces/"+wsRec.ID+"/start", map[string]any{}, cookieA)
		if startRec.Code != http.StatusServiceUnavailable || !strings.Contains(startRec.Body.String(), "SOURCE_UNAVAILABLE") {
			t.Fatalf("case=%d StartWorkspace = %d (%s), want 503 SOURCE_UNAVAILABLE", idx, startRec.Code, startRec.Body.String())
		}
	}
	if wsAd.provisionCalls.Load() != 0 {
		t.Fatalf("WorkspaceAdapter.Provision was called %d times on corrupted/missing snapshot", wsAd.provisionCalls.Load())
	}
}

func TestPropertyCreateReleaseConcurrentLockOrderingNoDeadlock(t *testing.T) {
	t.Parallel()

	repo := newFakeRepo()
	srv := api.NewServer(api.ServerOptions{
		Domain:           "hymn.test",
		Version:          "0.3.0",
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		RegistrationMode: config.RegistrationOpen,
		Now:              func() time.Time { return time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC) },
	})
	handler := api.NewHTTPHandler(srv)
	teamID, cookieA, _, _, _, _ := setupPropUserTeam(t, handler, "prop-rel-race")
	for _, capKey := range []string{"pipeline_track", "release_gate_rollback"} {
		_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+capKey, map[string]bool{"enabled": true}, cookieA)
	}

	pRunRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines", map[string]any{
		"branchName": "feat/concurrent-rel", "commitSha": "cafe9999",
	}, cookieA)
	var pRun api.PipelineRun
	_ = json.NewDecoder(pRunRec.Body).Decode(&pRun)

	const workers = 6
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			for step := range 3 {
				_ = doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/releases", map[string]any{
					"pipelineRunId":      pRun.Id.String(),
					"targetEnvironment":  "staging",
					"versionTag":         fmt.Sprintf("v3.%d.%d", idx, step),
					"commitSha":          "cafe9999",
					"branchName":         "feat/concurrent-rel",
					"imageOrArtifactRef": "ghcr.io/acme/rel:v3",
				}, cookieA)
				_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/pipelines/"+pRun.Id.String()+"/stages/"+pRun.Stages[0].Id.String(), map[string]string{
					"status": "passed",
				}, cookieA)
			}
		}(w)
	}
	wg.Wait()
}
