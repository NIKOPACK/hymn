package api_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/api"
	"github.com/hymn-dev/hymn/apps/server/internal/crypto"
	"github.com/hymn-dev/hymn/apps/server/internal/gitadapter"
	"github.com/hymn-dev/hymn/apps/server/internal/platform/config"
	"github.com/hymn-dev/hymn/apps/server/internal/platform/httpserver"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/sqlproxy"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
)

type fakeIDEBridgeDialer struct {
	mu      sync.Mutex
	dialed  []string
	peers   []net.Conn
	dialErr error
}

func (d *fakeIDEBridgeDialer) DialWorkspaceSSH(_ context.Context, ws store.WorkspaceRecord) (net.Conn, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.dialErr != nil {
		return nil, d.dialErr
	}
	d.dialed = append(d.dialed, ws.ID)
	serverSide, peerSide := net.Pipe()
	d.peers = append(d.peers, peerSide)
	return serverSide, nil
}

func (d *fakeIDEBridgeDialer) latestPeer() net.Conn {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.peers) == 0 {
		return nil
	}
	return d.peers[len(d.peers)-1]
}

func doReqWithHeaders(
	t *testing.T,
	h http.Handler,
	method, path string,
	body any,
	headers map[string]string,
	cookies ...*http.Cookie,
) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestV02ReviewACLLeaksAndSubtreeDeleteGuard(t *testing.T) {
	t.Parallel()

	sealer, err := crypto.NewAESGCMSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	if err != nil {
		t.Fatalf("NewAESGCMSealer: %v", err)
	}
	repo := newFakeRepo()
	srv := api.NewServer(api.ServerOptions{
		Domain:           "hymn.test",
		Version:          "0.2.0-test",
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		Sealer:           sealer,
		RegistrationMode: config.RegistrationOpen,
		TrustedOrigins:   []string{"http://localhost:5173"},
	})
	handler := api.NewHTTPHandler(srv)

	// Owner registers & creates team with tree_acl + access_resource_map + secret_proxy_db
	aliceReg := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "alice-v02acl@hymn.dev", "displayName": "Alice", "password": "Password123!",
	})
	aliceCookie := sessionCookieFromRec(t, aliceReg)
	teamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "Security Team", "gitProvider": "github", "modelAuthMode": "byos",
	}, aliceCookie)
	var team api.Team
	_ = json.NewDecoder(teamRec.Body).Decode(&team)
	teamID := team.Id.String()

	for _, key := range []string{"tree_acl", "access_resource_map", "sql_secret_proxy"} {
		rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+key, map[string]bool{
			"enabled": true,
		}, aliceCookie)
		if rec.Code != http.StatusOK {
			t.Fatalf("enable %s = %d: %s", key, rec.Code, rec.Body.String())
		}
	}
	_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/settings", map[string]any{
		"aclMode": "tree_acl",
	}, aliceCookie)

	invRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/invites", map[string]int{"maxUses": 3, "expiresInHours": 24}, aliceCookie)
	var inv api.TeamInvite
	_ = json.NewDecoder(invRec.Body).Decode(&inv)

	bobReg := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "bob-v02acl@hymn.dev", "displayName": "Bob", "password": "Password123!",
	})
	bobCookie := sessionCookieFromRec(t, bobReg)
	joinRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/join", map[string]string{
		"code": inv.Code,
	}, bobCookie)
	if joinRec.Code != http.StatusOK {
		t.Fatalf("bob join team = %d: %s", joinRec.Code, joinRec.Body.String())
	}

	// Create custom folder node /team/resources/restricted-vault & child node /team/resources/restricted-vault/prod-db
	vaultRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/acl/nodes", map[string]any{
		"path": "/team/resources/restricted-vault", "name": "Restricted Vault", "nodeKind": "folder",
	}, aliceCookie)
	if vaultRec.Code != http.StatusCreated {
		t.Fatalf("create vault node = %d: %s", vaultRec.Code, vaultRec.Body.String())
	}
	var vaultNode api.PermissionNode
	_ = json.NewDecoder(vaultRec.Body).Decode(&vaultNode)

	childRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/acl/nodes", map[string]any{
		"path": "/team/resources/restricted-vault/prod-db", "name": "Prod DB", "nodeKind": "folder",
	}, aliceCookie)
	if childRec.Code != http.StatusCreated {
		t.Fatalf("create child node = %d: %s", childRec.Code, childRec.Body.String())
	}
	var childNode api.PermissionNode
	_ = json.NewDecoder(childRec.Body).Decode(&childNode)

	// Bind a managed resource under the child folder node, then deny Bob at /team/resources/restricted-vault
	mrRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources", map[string]any{
		"name":           "prod-pg",
		"kind":           "sql",
		"parentPath":     childNode.Path,
		"targetHost":     "db.internal",
		"targetPort":     5432,
		"targetUser":     "app",
		"targetDatabase": "prod",
		"secret":         "postgres://u:p@db.internal:5432/prod",
	}, aliceCookie)
	if mrRec.Code != http.StatusCreated {
		t.Fatalf("create managed resource = %d: %s", mrRec.Code, mrRec.Body.String())
	}

	var bobMemberID, rootNodeID, govNodeID string
	ovRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/acl/overview", nil, aliceCookie)
	var ov api.AclOverviewResponse
	_ = json.NewDecoder(ovRec.Body).Decode(&ov)
	for _, n := range ov.Nodes {
		if n.Path == "/team" {
			rootNodeID = n.Id.String()
		}
		if n.Path == "/team/governance" {
			govNodeID = n.Id.String()
		}
	}
	for _, m := range ov.Members {
		if m.Email == "bob-v02acl@hymn.dev" {
			bobMemberID = m.Id.String()
		}
	}
	readRootRec := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]any{
		"nodeId":      rootNodeID,
		"subjectType": "member",
		"memberId":    bobMemberID,
		"permission":  "read",
	}, aliceCookie)
	if readRootRec.Code != http.StatusOK {
		t.Fatalf("grant bob read on /team = %d: %s", readRootRec.Code, readRootRec.Body.String())
	}
	denyGovRec := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]any{
		"nodeId":      govNodeID,
		"subjectType": "member",
		"memberId":    bobMemberID,
		"permission":  "deny",
	}, aliceCookie)
	if denyGovRec.Code != http.StatusOK {
		t.Fatalf("deny bob on /team/governance = %d: %s", denyGovRec.Code, denyGovRec.Body.String())
	}
	denyRec := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]any{
		"nodeId":      vaultNode.Id,
		"subjectType": "member",
		"memberId":    bobMemberID,
		"permission":  "deny",
	}, aliceCookie)
	if denyRec.Code != http.StatusOK {
		t.Fatalf("deny vault = %d: %s", denyRec.Code, denyRec.Body.String())
	}

	// Non-governance member Bob querying /acl/overview must NOT see denied nodes, teammates, or entries.
	bobOvRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/acl/overview", nil, bobCookie)
	if bobOvRec.Code != http.StatusOK {
		t.Fatalf("bob GET /acl/overview = %d", bobOvRec.Code)
	}
	var bobOv api.AclOverviewResponse
	_ = json.NewDecoder(bobOvRec.Body).Decode(&bobOv)
	for _, n := range bobOv.Nodes {
		if strings.Contains(n.Path, "restricted-vault") {
			t.Fatalf("bob /acl/overview leaked denied node path %q", n.Path)
		}
	}
	if len(bobOv.Entries) != 0 {
		t.Fatalf("bob /acl/overview leaked %d ACL entries", len(bobOv.Entries))
	}
	if len(bobOv.Members) != 1 || bobOv.Members[0].Id.String() != bobMemberID {
		t.Fatalf("bob /acl/overview leaked teammates: %+v", bobOv.Members)
	}

	// Non-governance member Bob querying /acl/effective must NOT see denied subnodes.
	bobEffRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/acl/effective", nil, bobCookie)
	if bobEffRec.Code != http.StatusOK {
		t.Fatalf("bob GET /acl/effective = %d", bobEffRec.Code)
	}
	var bobEff api.AclEffectiveResponse
	_ = json.NewDecoder(bobEffRec.Body).Decode(&bobEff)
	for _, it := range bobEff.Items {
		if strings.Contains(it.NodePath, "restricted-vault") {
			t.Fatalf("bob /acl/effective leaked denied node %q", it.NodePath)
		}
	}

	// Deleting parent folder while descendant binds a resource fails with 409 CONFLICT.
	delRec := doJSONRequest(t, handler, http.MethodDelete, "/api/v1/teams/"+teamID+"/acl/nodes/"+vaultNode.Id.String(), nil, aliceCookie)
	if delRec.Code != http.StatusConflict {
		t.Fatalf("DELETE parent node with bound subtree resource = %d, want 409 Conflict (%s)", delRec.Code, delRec.Body.String())
	}
}

func TestV02ReviewProxiesUnboundFailClosedAuditRedactionAndConcurrentBudget(t *testing.T) {
	t.Parallel()

	sealer, _ := crypto.NewAESGCMSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	repo := newFakeRepo()
	sqlExec := &fakeSQLExecutor{
		res: sqlproxy.QueryResult{
			Columns: []string{"id", "secret_alias"},
			Rows:    [][]any{{int64(1), "top-secret"}},
		},
	}
	srv := api.NewServer(api.ServerOptions{
		Domain:           "hymn.test",
		Version:          "0.2.0-test",
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		Sealer:           sealer,
		SQLExecutor:      sqlExec,
		RegistrationMode: config.RegistrationOpen,
		TrustedOrigins:   []string{"http://localhost:5173"},
	})
	handler := api.NewHTTPHandler(srv)

	aliceReg := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "alice-v02px@hymn.dev", "displayName": "Alice", "password": "Password123!",
	})
	aliceCookie := sessionCookieFromRec(t, aliceReg)
	teamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "Proxy Team", "gitProvider": "github", "modelAuthMode": "litellm_gateway",
	}, aliceCookie)
	var team api.Team
	_ = json.NewDecoder(teamRec.Body).Decode(&team)
	teamID := team.Id.String()

	for _, key := range []string{"sql_secret_proxy", "tree_acl"} {
		capRec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+key, map[string]bool{
			"enabled": true,
		}, aliceCookie)
		if capRec.Code != http.StatusOK {
			t.Fatalf("enable %s = %d", key, capRec.Code)
		}
	}
	invRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/invites", map[string]int{"maxUses": 3, "expiresInHours": 24}, aliceCookie)
	var inv api.TeamInvite
	_ = json.NewDecoder(invRec.Body).Decode(&inv)
	bobReg := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "bob-v02px@hymn.dev", "displayName": "Bob", "password": "Password123!",
	})
	bobCookie := sessionCookieFromRec(t, bobReg)
	joinRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/join", map[string]string{
		"code": inv.Code,
	}, bobCookie)
	if joinRec.Code != http.StatusOK {
		t.Fatalf("bob join team = %d: %s", joinRec.Code, joinRec.Body.String())
	}

	// 1. Seed a legacy resource whose PermissionNodeID was cleared (unbound).
	unboundRec, err := repo.CreateManagedResource(context.Background(), store.CreateManagedResourceParams{
		TeamID:          teamID,
		ParentNodePath:  "",
		Name:            "unbound-pg",
		Kind:            "sql",
		TargetHost:      "unbound",
		TargetPort:      5432,
		TargetUser:      "app",
		TargetDatabase:  "db",
		PolicyJSON:      `{"readOnly":true}`,
		EncryptedSecret: "sealed",
	})
	if err != nil {
		t.Fatalf("CreateManagedResource unbound: %v", err)
	}
	repo.ClearResourceNodeForTest(unboundRec.ID)

	// Non-owner must neither list nor query unbound resource.
	listRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/resources", nil, bobCookie)
	var mrList api.ManagedResourceListResponse
	_ = json.NewDecoder(listRec.Body).Decode(&mrList)
	if len(mrList.Items) != 0 {
		t.Fatalf("bob listed %d unbound resources, want 0", len(mrList.Items))
	}
	execRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources/"+unboundRec.ID+"/sql/query", map[string]string{
		"sql": "SELECT id FROM users",
	}, bobCookie)
	if execRec.Code != http.StatusForbidden {
		t.Fatalf("bob querying unbound resource = %d, want 403 Forbidden", execRec.Code)
	}

	// 2. Audit redaction & deleted resource audit isolation.
	resCreate := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources", map[string]any{
		"name":           "staging-pg",
		"kind":           "sql",
		"parentPath":     "/team/resources/staging",
		"targetHost":     "staging",
		"targetPort":     5432,
		"targetUser":     "app",
		"targetDatabase": "app",
		"secret":         "postgres://u:p@staging:5432/app",
	}, aliceCookie)
	if resCreate.Code != http.StatusCreated {
		t.Fatalf("create staging-pg = %d", resCreate.Code)
	}
	var stagingRes struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(resCreate.Body).Decode(&stagingRes)

	sqlExecRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources/"+stagingRes.ID+"/sql/query", map[string]string{
		"sql": "SELECT id FROM users WHERE secret_token = 'super-secret-literal-999'",
	}, aliceCookie)
	if sqlExecRec.Code != http.StatusOK {
		t.Fatalf("alice SQL query = %d: %s", sqlExecRec.Code, sqlExecRec.Body.String())
	}

	// Verify Alice's proxy audit log redacted SQL string literal
	aliceAuditRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/proxy-audit", nil, aliceCookie)
	var aliceAudit api.ProxyAuditLogListResponse
	_ = json.NewDecoder(aliceAuditRec.Body).Decode(&aliceAudit)
	var foundSQL bool
	for _, item := range aliceAudit.Items {
		if item.Kind == "sql" {
			foundSQL = true
			if strings.Contains(item.RequestSummary, "super-secret-literal-999") {
				t.Fatalf("audit leaked SQL literal: %q", item.RequestSummary)
			}
		}
	}
	if !foundSQL {
		t.Fatalf("expected SQL audit log entry")
	}

	// Delete staging-pg -> Bob (non-governance) must NOT see the historical SQL audit log once resource is deleted.
	delRes := doJSONRequest(t, handler, http.MethodDelete, "/api/v1/teams/"+teamID+"/resources/"+stagingRes.ID, nil, aliceCookie)
	if delRes.Code != http.StatusNoContent {
		t.Fatalf("delete staging-pg = %d", delRes.Code)
	}
	bobAuditRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/proxy-audit", nil, bobCookie)
	var bobAudit api.ProxyAuditLogListResponse
	_ = json.NewDecoder(bobAuditRec.Body).Decode(&bobAudit)
	for _, item := range bobAudit.Items {
		if item.Kind == "sql" {
			t.Fatalf("bob saw deleted-resource SQL audit log: %+v", item)
		}
	}

	// 3. Concurrent model usage race against monthly budget cap.
	patchBudget := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/model-auth", map[string]any{
		"modelAuthMode":      "litellm_gateway",
		"byosAccountSharing": "strict_personal",
		"monthlyBudgetCents": 500,
		"rpmLimit":           100,
	}, aliceCookie)
	if patchBudget.Code != http.StatusOK {
		t.Fatalf("patch budget = %d: %s", patchBudget.Code, patchBudget.Body.String())
	}

	var okCount, err429Count int
	var wg sync.WaitGroup
	var mu sync.Mutex
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/model-auth/usage", map[string]any{
				"modelName":    "claude-sonnet-4",
				"providerKind": "litellm_gateway",
				"inputTokens":  100,
				"outputTokens": 50,
				"costCents":    200,
			}, aliceCookie)
			mu.Lock()
			switch r.Code {
			case http.StatusCreated:
				okCount++
			case http.StatusTooManyRequests:
				err429Count++
			default:
				t.Errorf("unexpected usage status %d: %s", r.Code, r.Body.String())
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	if okCount != 2 || err429Count != 6 {
		t.Fatalf("concurrent model usage ok=%d 429=%d, want 2/6", okCount, err429Count)
	}
}

func TestV02ReviewAdoptSHAPinSnapshotsBlueprintsIDEDCOAndPreviewCORS(t *testing.T) {
	t.Parallel()

	sealer, _ := crypto.NewAESGCMSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	repo := newFakeRepo()
	gitAd := &fakeGitAdapter{
		headSHA: "pinned-head-sha-777",
		branchCommits: []gitadapter.CommitInfo{
			{
				SHA:         "c1",
				AuthorName:  "Alice",
				AuthorEmail: "alice@hymn.dev",
				Message:     "feat: signed\n\nSigned-off-by: Alice <alice@hymn.dev>",
				ParentCount: 1,
			},
		},
	}
	wsAd := &fakeWorkspaceAdapter{}
	ideDialer := &fakeIDEBridgeDialer{}

	srv := api.NewServer(api.ServerOptions{
		Domain:           "hymn.local",
		Version:          "0.2.0-test",
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		Sealer:           sealer,
		GitAdapter:       gitAd,
		WorkspaceAdapter: wsAd,
		IDEBridgeDialer:  ideDialer,
		WorkspaceLookup: func(context.Context, string, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("172.18.0.5")}, nil
		},
		WorkspaceMaxTotalMemoryMB: 32768,
		RegistrationMode:          config.RegistrationOpen,
		TrustedOrigins:            []string{"http://localhost:5173"},
	})
	handler := api.NewHTTPHandler(srv)

	aliceReg := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "alice-v02full@hymn.dev", "displayName": "Alice", "password": "Password123!",
	})
	aliceCookie := sessionCookieFromRec(t, aliceReg)
	teamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "Delivery Team", "gitProvider": "github", "modelAuthMode": "byos",
	}, aliceCookie)
	var team api.Team
	_ = json.NewDecoder(teamRec.Body).Decode(&team)
	teamID := team.Id.String()

	for _, key := range []string{
		"branch_arena_core", "preview_artifacts", "workspace_blueprints",
		"workspace_snapshot_handoff", "local_ide_bridge", "pipeline_track",
		"dco_gate", "bug_floating_ball",
	} {
		capRec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+key, map[string]bool{
			"enabled": true,
		}, aliceCookie)
		if capRec.Code != http.StatusOK {
			t.Fatalf("enable %s = %d: %s", key, capRec.Code, capRec.Body.String())
		}
	}

	// Connect 2 repositories to verify LaunchTaskDesk scopes workspace reuse by repoId.
	repoAResp := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/repos", map[string]any{
		"name": "acme/repo-a", "provider": "github", "owner": "acme", "repoName": "repo-a", "remoteUrl": "https://github.com/acme/repo-a", "defaultBranch": "main", "accessToken": "tok-a",
	}, aliceCookie)
	if repoAResp.Code != http.StatusCreated {
		t.Fatalf("connect repoA = %d: %s", repoAResp.Code, repoAResp.Body.String())
	}
	var repoA struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(repoAResp.Body).Decode(&repoA)

	repoBResp := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/repos", map[string]any{
		"name": "acme/repo-b", "provider": "github", "owner": "acme", "repoName": "repo-b", "remoteUrl": "https://github.com/acme/repo-b", "defaultBranch": "main", "accessToken": "tok-b",
	}, aliceCookie)
	if repoBResp.Code != http.StatusCreated {
		t.Fatalf("connect repoB = %d: %s", repoBResp.Code, repoBResp.Body.String())
	}
	var repoB struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(repoBResp.Body).Decode(&repoB)

	// 1. Create blueprint & launch snapshot with untrackedFileContents -> Verify ProvisionRequest receives recipe & bundle.
	bpRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/blueprints", map[string]any{
		"name":             "Backend Stack",
		"rolePreset":       "dev",
		"languageStacks":   []string{"go", "node22"},
		"exposedPorts":     []int{8080, 3000},
		"aiTools":          map[string]bool{"claudeCode": true},
		"sharedCachePaths": []string{"/cache/go"},
		"cpuMillicores":    4000,
		"memoryMb":         4096,
	}, aliceCookie)
	if bpRec.Code != http.StatusCreated {
		t.Fatalf("create blueprint = %d: %s", bpRec.Code, bpRec.Body.String())
	}
	var bp struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(bpRec.Body).Decode(&bp)

	snapRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/snapshots", map[string]any{
		"branchName":     "feat/snap-rich",
		"commitSha":      "abc1234",
		"untrackedFiles": []string{"notes.md"},
		"untrackedFileContents": map[string]string{
			"notes.md": "hello\nOPENAI_API_KEY=sk-secret-key\n",
		},
		"sizeBytes": 128,
	}, aliceCookie)
	if snapRec.Code != http.StatusCreated {
		t.Fatalf("create snapshot = %d: %s", snapRec.Code, snapRec.Body.String())
	}
	var snap api.WorkspaceSnapshot
	_ = json.NewDecoder(snapRec.Body).Decode(&snap)
	if snap.UntrackedFileContents == nil || strings.Contains((*snap.UntrackedFileContents)["notes.md"], "sk-secret-key") {
		t.Fatalf("snapshot untrackedFileContents leaked or missing: %+v", snap.UntrackedFileContents)
	}

	cloneRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/snapshots/"+snap.Id.String()+"/clone", map[string]any{
		"blueprintId": bp.ID,
		"name":        "cloned-ws",
	}, aliceCookie)
	if cloneRec.Code != http.StatusCreated {
		t.Fatalf("clone snapshot = %d: %s", cloneRec.Code, cloneRec.Body.String())
	}
	var cloned struct {
		Workspace api.PersonalWorkspace `json:"workspace"`
	}
	_ = json.NewDecoder(cloneRec.Body).Decode(&cloned)
	if !slices.Equal(wsAd.lastProvisionReq.BlueprintLanguageStacks, []string{"go", "node22"}) ||
		wsAd.lastProvisionReq.SnapshotCommitSHA != "abc1234" ||
		wsAd.lastProvisionReq.SnapshotBundleB64 == "" {
		t.Fatalf("ProvisionRequest missing blueprint/snapshot fields: %+v", wsAd.lastProvisionReq)
	}

	// Oversized incompressible snapshot bundle fails honestly at Freeze time (400) rather than silently truncating on Clone.
	var bigPayload strings.Builder
	prng := uint64(0x9e3779b97f4a7c15)
	for range 60 * 1024 {
		prng ^= prng << 13
		prng ^= prng >> 7
		prng ^= prng << 17
		bigPayload.WriteByte('a' + byte(prng%26))
	}
	oversizedSnap := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/snapshots", map[string]any{
		"branchName":            "feat/too-large",
		"untrackedFiles":        []string{"big.bin.txt"},
		"untrackedFileContents": map[string]string{"big.bin.txt": bigPayload.String()},
		"sizeBytes":             60 * 1024,
	}, aliceCookie)
	if oversizedSnap.Code != http.StatusBadRequest {
		t.Fatalf("oversized snapshot create = %d, want 400: %s", oversizedSnap.Code, oversizedSnap.Body.String())
	}

	// Create a second team + workspace + arena candidate for strict cross-workspace / cross-team isolation tests.
	team2Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "Other Team", "gitProvider": "github", "modelAuthMode": "byos",
	}, aliceCookie)
	var team2 api.Team
	_ = json.NewDecoder(team2Rec.Body).Decode(&team2)
	team2ID := team2.Id.String()
	for _, key := range []string{"branch_arena_core", "local_ide_bridge"} {
		if r := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+team2ID+"/capabilities/"+key, map[string]bool{"enabled": true}, aliceCookie); r.Code != http.StatusOK {
			t.Fatalf("enable %s on team2 = %d", key, r.Code)
		}
	}
	wsOtherSameTeamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/workspaces", map[string]any{
		"name": "other-ws-same-team", "branchName": "feat/other-ws",
	}, aliceCookie)
	if wsOtherSameTeamRec.Code != http.StatusCreated {
		t.Fatalf("create other ws = %d: %s", wsOtherSameTeamRec.Code, wsOtherSameTeamRec.Body.String())
	}
	var wsOtherSameTeam struct {
		Workspace api.PersonalWorkspace `json:"workspace"`
	}
	_ = json.NewDecoder(wsOtherSameTeamRec.Body).Decode(&wsOtherSameTeam)

	wsOtherTeamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+team2ID+"/workspaces", map[string]any{
		"name": "other-team-ws", "branchName": "feat/team2",
	}, aliceCookie)
	if wsOtherTeamRec.Code != http.StatusCreated {
		t.Fatalf("create team2 ws = %d: %s", wsOtherTeamRec.Code, wsOtherTeamRec.Body.String())
	}
	var wsOtherTeam struct {
		Workspace api.PersonalWorkspace `json:"workspace"`
	}
	_ = json.NewDecoder(wsOtherTeamRec.Body).Decode(&wsOtherTeam)

	// 2. Workspace-scoped IDE Bridge tunnel (zero Coder service-account tokens, live revocation, cross-ws/team denial, authorized-keys).
	badPKRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/workspaces/"+cloned.Workspace.Id.String()+"/ide-bridge", map[string]any{
		"clientKind": "cursor",
		"ttlMinutes": 60,
		"publicKey":  `command="id" ssh-ed25519 ` + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x42}, 48)),
	}, aliceCookie)
	if badPKRec.Code != http.StatusBadRequest {
		t.Fatalf("option-injected publicKey = %d, want 400: %s", badPKRec.Code, badPKRec.Body.String())
	}

	validPubKey := "ssh-ed25519 " + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x24}, 48))
	ideRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/workspaces/"+cloned.Workspace.Id.String()+"/ide-bridge", map[string]any{
		"clientKind": "cursor",
		"ttlMinutes": 60,
		"publicKey":  validPubKey + " alice@laptop",
	}, aliceCookie)
	if ideRec.Code != http.StatusCreated {
		t.Fatalf("create IDE session = %d: %s", ideRec.Code, ideRec.Body.String())
	}
	var ideResp api.CreateWorkspaceIDESessionResponse
	_ = json.NewDecoder(ideRec.Body).Decode(&ideResp)
	if ideResp.SessionToken == nil || !strings.HasPrefix(*ideResp.SessionToken, "hymn_ide_") {
		t.Fatalf("expected hymn_ide_ scoped token, got: %+v", ideResp)
	}
	if strings.Contains(ideResp.SshCommand, "CODER_SESSION_TOKEN") || strings.Contains(ideResp.SshCommand, "curl ") || strings.Contains(ideResp.CursorUri, "coder.coder-remote") {
		t.Fatalf("IDE bridge must use hymn ide-tunnel and never expose Coder tokens or curl ProxyCommand: %+v", ideResp)
	}
	if !strings.Contains(ideResp.SshCommand, "hymn ide-tunnel --url ") || !strings.Contains(ideResp.SshCommand, "/api/v1/teams/"+teamID+"/workspaces/"+cloned.Workspace.Id.String()+"/ide-bridge/tunnel") {
		t.Fatalf("sshCommand missing hymn ide-tunnel workspace-scoped endpoint: %q", ideResp.SshCommand)
	}

	doAuthorizedKeysReq := func(remoteAddr string, xff string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/ide-bridge/authorized-keys?workspaceId="+cloned.Workspace.Id.String(), nil)
		req.RemoteAddr = remoteAddr
		if xff != "" {
			req.Header.Set("X-Forwarded-For", xff)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// Authorized-keys endpoint rejects public RemoteAddr and proxied X-Forwarded-For requests (403).
	if pubRec := doAuthorizedKeysReq("203.0.113.5:1234", ""); pubRec.Code != http.StatusForbidden {
		t.Fatalf("authorized-keys public RemoteAddr code=%d, want 403", pubRec.Code)
	}
	if rec := doAuthorizedKeysReq("172.18.0.6:43210", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("different workspace address received status %d", rec.Code)
	}
	if xffRec := doAuthorizedKeysReq("172.18.0.5:43210", "203.0.113.5"); xffRec.Code != http.StatusForbidden {
		t.Fatalf("authorized-keys with X-Forwarded-For code=%d, want 403", xffRec.Code)
	}
	// Authorized-keys endpoint returns normalized public key for internal container network requests.
	akRec := doAuthorizedKeysReq("172.18.0.5:43210", "")
	if akRec.Code != http.StatusOK || strings.TrimSpace(akRec.Body.String()) != validPubKey {
		t.Fatalf("authorized-keys active code=%d body=%q, want %q", akRec.Code, akRec.Body.String(), validPubKey)
	}

	// Route through production httpserver.NewWithDomain (preserving http.Hijacker through logging statusRecorder).
	rootHandler := httpserver.NewWithDomain("hymn.local", handler, http.NotFoundHandler(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	ts := httptest.NewServer(rootHandler)
	defer ts.Close()
	serverAddr := strings.TrimPrefix(ts.URL, "http://")

	openRawTunnel := func(path, bearer string) (net.Conn, *bufio.Reader, string) {
		t.Helper()
		conn, dialErr := net.DialTimeout("tcp", serverAddr, 2*time.Second)
		if dialErr != nil {
			t.Fatalf("dial test server: %v", dialErr)
		}
		reqStr := fmt.Sprintf("GET %s HTTP/1.1\r\nHost: %s\r\nAuthorization: Bearer %s\r\nConnection: Upgrade\r\nUpgrade: hymn-ide-tunnel\r\n\r\n", path, serverAddr, bearer)
		if _, wErr := conn.Write([]byte(reqStr)); wErr != nil {
			_ = conn.Close()
			t.Fatalf("write tunnel upgrade request: %v", wErr)
		}
		br := bufio.NewReader(conn)
		statusLine, rErr := br.ReadString('\n')
		if rErr != nil {
			_ = conn.Close()
			t.Fatalf("read tunnel status line: %v", rErr)
		}
		for {
			line, hErr := br.ReadString('\n')
			if hErr != nil {
				_ = conn.Close()
				t.Fatalf("read tunnel header: %v", hErr)
			}
			if line == "\r\n" {
				break
			}
		}
		return conn, br, strings.TrimSpace(statusLine)
	}

	// Cross-workspace token attempt -> 403.
	wrongWSConn, _, wrongWSStatus := openRawTunnel("/api/v1/teams/"+teamID+"/workspaces/"+wsOtherSameTeam.Workspace.Id.String()+"/ide-bridge/tunnel", *ideResp.SessionToken)
	_ = wrongWSConn.Close()
	if !strings.Contains(wrongWSStatus, "403") {
		t.Fatalf("cross-workspace tunnel status = %q, want 403", wrongWSStatus)
	}

	// Cross-team token attempt -> 403.
	wrongTeamConn, _, wrongTeamStatus := openRawTunnel("/api/v1/teams/"+team2ID+"/workspaces/"+wsOtherTeam.Workspace.Id.String()+"/ide-bridge/tunnel", *ideResp.SessionToken)
	_ = wrongTeamConn.Close()
	if !strings.Contains(wrongTeamStatus, "403") {
		t.Fatalf("cross-team tunnel status = %q, want 403", wrongTeamStatus)
	}

	// Valid scoped tunnel via RunIDEBridgeTunnelClient (real hymn ide-tunnel ProxyCommand client)
	// through production httpserver.NewWithDomain proves full bidirectional stdin/stdout streaming and instant revoke teardown.
	tunnelPath := "/api/v1/teams/" + teamID + "/workspaces/" + cloned.Workspace.Id.String() + "/ide-bridge/tunnel"
	clientStdinR, clientStdinW := io.Pipe()
	clientStdoutR, clientStdoutW := io.Pipe()
	clientCtx, cancelClient := context.WithCancel(context.Background())
	defer cancelClient()
	clientDone := make(chan error, 1)
	go func() {
		err := api.RunIDEBridgeTunnelClient(clientCtx, ts.URL+tunnelPath, *ideResp.SessionToken, clientStdinR, clientStdoutW)
		_ = clientStdoutW.Close()
		clientDone <- err
	}()

	var peer net.Conn
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if p := ideDialer.latestPeer(); p != nil {
			peer = p
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if peer == nil {
		t.Fatalf("expected fakeIDEBridgeDialer peer connection through httpserver + RunIDEBridgeTunnelClient")
	}
	defer func() { _ = peer.Close() }()

	if _, err := io.WriteString(clientStdinW, "SSH-2.0-Client\n"); err != nil {
		t.Fatalf("write stdin->tunnel: %v", err)
	}
	_ = peer.SetReadDeadline(time.Now().Add(2 * time.Second))
	gotFromClient, err := bufio.NewReader(peer).ReadString('\n')
	if err != nil || gotFromClient != "SSH-2.0-Client\n" {
		t.Fatalf("upstream read = %q, err = %v", gotFromClient, err)
	}
	if _, err := io.WriteString(peer, "SSH-2.0-Hymn\n"); err != nil {
		t.Fatalf("write upstream->client: %v", err)
	}
	stdoutReader := bufio.NewReader(clientStdoutR)
	gotFromUpstream, err := stdoutReader.ReadString('\n')
	if err != nil || gotFromUpstream != "SSH-2.0-Hymn\n" {
		t.Fatalf("client stdout read = %q, err = %v", gotFromUpstream, err)
	}

	// Revoking the session IMMEDIATELY terminates the live tunnel connection, blocks reconnect (401), and drops authorized-keys.
	revRec := doJSONRequest(t, handler, http.MethodDelete, "/api/v1/teams/"+teamID+"/workspaces/"+cloned.Workspace.Id.String()+"/ide-bridge/"+ideResp.Session.Id.String(), nil, aliceCookie)
	if revRec.Code != http.StatusOK {
		t.Fatalf("revoke IDE session code=%d body=%s", revRec.Code, revRec.Body.String())
	}
	_ = clientStdinW.Close()
	select {
	case runErr := <-clientDone:
		if runErr != nil {
			t.Fatalf("RunIDEBridgeTunnelClient returned unexpected error on revoke teardown: %v", runErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("expected RunIDEBridgeTunnelClient to terminate immediately upon session revoke")
	}

	revokedConn, _, revokedStatus := openRawTunnel(tunnelPath, *ideResp.SessionToken)
	_ = revokedConn.Close()
	if !strings.Contains(revokedStatus, "401") {
		t.Fatalf("revoked tunnel reconnect status = %q, want 401", revokedStatus)
	}

	akAfterRec := doAuthorizedKeysReq("172.18.0.5:43210", "")
	if akAfterRec.Code != http.StatusOK || strings.TrimSpace(akAfterRec.Body.String()) != "" {
		t.Fatalf("authorized-keys after revoke code=%d body=%q, want empty", akAfterRec.Code, akAfterRec.Body.String())
	}

	// Non-owner whose /team/workspaces ACL is revoked in tree_acl loses authorized-keys access immediately.
	if rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/tree_acl", map[string]bool{"enabled": true}, aliceCookie); rec.Code != http.StatusOK {
		t.Fatalf("enable tree_acl = %d: %s", rec.Code, rec.Body.String())
	}
	invRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/invites", map[string]any{"maxUses": 2}, aliceCookie)
	var inv struct {
		Code string `json:"code"`
	}
	_ = json.NewDecoder(invRec.Body).Decode(&inv)
	bobReg := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "bob-ide-acl@hymn.dev", "displayName": "Bob", "password": "Password123!",
	})
	bobCookie := sessionCookieFromRec(t, bobReg)
	if joinRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/join", map[string]string{"code": inv.Code}, bobCookie); joinRec.Code != http.StatusOK {
		t.Fatalf("bob join = %d: %s", joinRec.Code, joinRec.Body.String())
	}
	ovRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/acl/overview", nil, aliceCookie)
	var ov api.AclOverviewResponse
	_ = json.NewDecoder(ovRec.Body).Decode(&ov)
	var wsNodeID, bobMemberID string
	for _, n := range ov.Nodes {
		if n.Path == "/team/workspaces" {
			wsNodeID = n.Id.String()
		}
	}
	for _, m := range ov.Members {
		if !m.IsOwner {
			bobMemberID = m.Id.String()
		}
	}
	// Grant Bob write on /team/workspaces so he can create a workspace and IDE key.
	if r := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]any{
		"nodeId": wsNodeID, "subjectType": "member", "memberId": bobMemberID, "permission": "use",
	}, aliceCookie); r.Code != http.StatusOK {
		t.Fatalf("grant bob workspaces use = %d: %s", r.Code, r.Body.String())
	}
	bobWSRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/workspaces", map[string]any{
		"name": "bob-ws", "branchName": "feat/bob-ide",
	}, bobCookie)
	if bobWSRec.Code != http.StatusCreated {
		t.Fatalf("bob create ws = %d: %s", bobWSRec.Code, bobWSRec.Body.String())
	}
	var bobWS struct {
		Workspace api.PersonalWorkspace `json:"workspace"`
	}
	_ = json.NewDecoder(bobWSRec.Body).Decode(&bobWS)
	bobPubKey := "ssh-ed25519 " + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x35}, 48))
	if r := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/workspaces/"+bobWS.Workspace.Id.String()+"/ide-bridge", map[string]any{
		"clientKind": "ssh_cli", "ttlMinutes": 30, "publicKey": bobPubKey,
	}, bobCookie); r.Code != http.StatusCreated {
		t.Fatalf("bob create ide session = %d: %s", r.Code, r.Body.String())
	}
	reqBobAK := httptest.NewRequest(http.MethodGet, "/api/v1/ide-bridge/authorized-keys?workspaceId="+bobWS.Workspace.Id.String(), nil)
	reqBobAK.RemoteAddr = "172.18.0.5:43210"
	recBobAK := httptest.NewRecorder()
	handler.ServeHTTP(recBobAK, reqBobAK)
	if recBobAK.Code != http.StatusOK || strings.TrimSpace(recBobAK.Body.String()) != bobPubKey {
		t.Fatalf("bob authorized-keys before deny code=%d body=%q", recBobAK.Code, recBobAK.Body.String())
	}
	// Deny Bob on /team/workspaces -> key immediately omitted from authorized-keys.
	if r := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]any{
		"nodeId": wsNodeID, "subjectType": "member", "memberId": bobMemberID, "permission": "deny",
	}, aliceCookie); r.Code != http.StatusOK {
		t.Fatalf("deny bob workspaces = %d: %s", r.Code, r.Body.String())
	}
	reqBobAK2 := httptest.NewRequest(http.MethodGet, "/api/v1/ide-bridge/authorized-keys?workspaceId="+bobWS.Workspace.Id.String(), nil)
	reqBobAK2.RemoteAddr = "172.18.0.5:43210"
	recBobAK2 := httptest.NewRecorder()
	handler.ServeHTTP(recBobAK2, reqBobAK2)
	if recBobAK2.Code != http.StatusOK || strings.TrimSpace(recBobAK2.Body.String()) != "" {
		t.Fatalf("bob authorized-keys after ACL deny code=%d body=%q, want empty", recBobAK2.Code, recBobAK2.Body.String())
	}
	// Restore tree_acl off for remaining assertions in this test if needed (Alice is owner so unaffected).

	// Expired session returns 401 on tunnel connect.
	expIdeRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/workspaces/"+cloned.Workspace.Id.String()+"/ide-bridge", map[string]any{
		"clientKind": "vscode",
		"ttlMinutes": 15,
	}, aliceCookie)
	var expIdeResp api.CreateWorkspaceIDESessionResponse
	_ = json.NewDecoder(expIdeRec.Body).Decode(&expIdeResp)
	repo.mu.Lock()
	expRec := repo.ideSessions[expIdeResp.Session.Id.String()]
	expRec.ExpiresAt = time.Now().UTC().Add(-1 * time.Minute)
	repo.ideSessions[expRec.ID] = expRec
	repo.mu.Unlock()
	expConn, _, expStatus := openRawTunnel(tunnelPath, *expIdeResp.SessionToken)
	_ = expConn.Close()
	if !strings.Contains(expStatus, "401") {
		t.Fatalf("expired tunnel connect status = %q, want 401", expStatus)
	}

	// 3. LaunchTaskDesk scopes workspace reuse by (branch, repoId).
	t1Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/tasks", map[string]any{
		"title": "Task Repo A", "kind": "task", "repoId": repoA.ID,
	}, aliceCookie)
	if t1Rec.Code != http.StatusCreated {
		t.Fatalf("create task1 = %d: %s", t1Rec.Code, t1Rec.Body.String())
	}
	var t1 api.TaskCard
	_ = json.NewDecoder(t1Rec.Body).Decode(&t1)

	t2Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/tasks", map[string]any{
		"title": "Task Repo B", "kind": "task", "repoId": repoB.ID,
	}, aliceCookie)
	if t2Rec.Code != http.StatusCreated {
		t.Fatalf("create task2 = %d: %s", t2Rec.Code, t2Rec.Body.String())
	}
	var t2 api.TaskCard
	_ = json.NewDecoder(t2Rec.Body).Decode(&t2)

	l1Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/tasks/"+t1.Id.String()+"/launch", map[string]any{
		"branchName": "feat/shared-name",
	}, aliceCookie)
	if l1Rec.Code != http.StatusOK {
		t.Fatalf("launch task1 = %d: %s", l1Rec.Code, l1Rec.Body.String())
	}
	var l1 struct {
		Workspace api.PersonalWorkspace `json:"workspace"`
	}
	_ = json.NewDecoder(l1Rec.Body).Decode(&l1)

	l2Rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/tasks/"+t2.Id.String()+"/launch", map[string]any{
		"branchName": "feat/shared-name",
	}, aliceCookie)
	if l2Rec.Code != http.StatusOK {
		t.Fatalf("launch task2 = %d: %s", l2Rec.Code, l2Rec.Body.String())
	}
	var l2 struct {
		Workspace api.PersonalWorkspace `json:"workspace"`
	}
	_ = json.NewDecoder(l2Rec.Body).Decode(&l2)
	if l1.Workspace.Id == l2.Workspace.Id {
		t.Fatalf("LaunchTaskDesk wrongly reused same workspace %s across different repos", l1.Workspace.Id)
	}

	// 4. AdoptArenaCandidate pins HEAD SHA across DCO check and MergeBranch.
	topRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics", map[string]any{
		"title": "SHA Pin Topic", "repoId": repoA.ID, "baseBranch": "main",
	}, aliceCookie)
	if topRec.Code != http.StatusCreated {
		t.Fatalf("create arena topic = %d: %s", topRec.Code, topRec.Body.String())
	}
	var top api.ArenaTopicSummary
	_ = json.NewDecoder(topRec.Body).Decode(&top)

	candRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+top.Id.String()+"/candidates", map[string]any{
		"label": "Candidate A", "branchName": "arena/cand-sha-pin",
	}, aliceCookie)
	if candRec.Code != http.StatusCreated {
		t.Fatalf("create arena candidate = %d: %s", candRec.Code, candRec.Body.String())
	}
	var cand api.ArenaCandidate
	_ = json.NewDecoder(candRec.Body).Decode(&cand)

	adoptRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/arena/topics/"+top.Id.String()+"/adopt", map[string]any{
		"candidateId": cand.Id.String(),
	}, aliceCookie)
	if adoptRec.Code != http.StatusOK {
		t.Fatalf("adopt candidate = %d: %s", adoptRec.Code, adoptRec.Body.String())
	}
	if len(gitAd.listCommitRefs) == 0 || gitAd.listCommitRefs[len(gitAd.listCommitRefs)-1] != "pinned-head-sha-777" {
		t.Fatalf("expected DCO check against pinned HEAD SHA, got %v", gitAd.listCommitRefs)
	}
	if len(gitAd.mergedExpectedSHA) == 0 || gitAd.mergedExpectedSHA[len(gitAd.mergedExpectedSHA)-1] != "pinned-head-sha-777" {
		t.Fatalf("expected MergeBranch expectedHeadSHA pinned, got %v", gitAd.mergedExpectedSHA)
	}

	// 5. RunDCOCheck binds authoritatively to PipelineRun & rejects mismatches.
	runResp := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines", map[string]any{
		"repoId": repoA.ID, "branchName": "feat/pipeline-run", "baseBranch": "main",
	}, aliceCookie)
	var run api.PipelineRun
	_ = json.NewDecoder(runResp.Body).Decode(&run)

	badDco := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/dco/check", map[string]any{
		"runId":      run.Id.String(),
		"headBranch": "feat/tampered-branch",
	}, aliceCookie)
	if badDco.Code != http.StatusBadRequest {
		t.Fatalf("mismatched headBranch for runId = %d, want 400", badDco.Code)
	}

	prevCalls := gitAd.listCommitsCalls
	boundDco := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/pipelines/dco/check", map[string]any{
		"runId": run.Id.String(),
	}, aliceCookie)
	if boundDco.Code != http.StatusOK || gitAd.listCommitsCalls == prevCalls {
		t.Fatalf("bound DCO check failed code=%d callsDelta=%d body=%s", boundDco.Code, gitAd.listCommitsCalls-prevCalls, boundDco.Body.String())
	}

	// 6. Preview Bug Ball CORS preflight + scoped CSRF exception ONLY for POST /bugs from a preview slug owned by teamID (never GET, never cross-team slug).
	ownPreviewOrigin := "https://" + cand.PreviewRouteSlug + ".preview.hymn.local"

	optOK := doReqWithHeaders(t, handler, http.MethodOptions, "/api/v1/teams/"+teamID+"/bugs", nil, map[string]string{
		"Origin": ownPreviewOrigin,
	})
	if optOK.Code != http.StatusNoContent || optOK.Header().Get("Access-Control-Allow-Origin") != ownPreviewOrigin {
		t.Fatalf("preview OPTIONS preflight code=%d ACAO=%q", optOK.Code, optOK.Header().Get("Access-Control-Allow-Origin"))
	}

	bugPostOK := doReqWithHeaders(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bugs", map[string]any{
		"title": "Preview pill works cross-origin",
	}, map[string]string{
		"Origin":         ownPreviewOrigin,
		"Sec-Fetch-Site": "same-site",
	}, aliceCookie)
	if bugPostOK.Code != http.StatusCreated || bugPostOK.Header().Get("Access-Control-Allow-Origin") != ownPreviewOrigin {
		t.Fatalf("preview POST /bugs code=%d ACAO=%q body=%s", bugPostOK.Code, bugPostOK.Header().Get("Access-Control-Allow-Origin"), bugPostOK.Body.String())
	}

	// GET /bugs from preview origin MUST NOT emit Access-Control-Allow-Origin or Access-Control-Allow-Credentials!
	bugGetFromPreview := doReqWithHeaders(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/bugs", nil, map[string]string{
		"Origin": ownPreviewOrigin,
	}, aliceCookie)
	if bugGetFromPreview.Code != http.StatusOK {
		t.Fatalf("GET /bugs = %d, want 200", bugGetFromPreview.Code)
	}
	if bugGetFromPreview.Header().Get("Access-Control-Allow-Origin") != "" || bugGetFromPreview.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Fatalf("GET /bugs must NEVER emit CORS headers for preview origin, got ACAO=%q ACAC=%q",
			bugGetFromPreview.Header().Get("Access-Control-Allow-Origin"),
			bugGetFromPreview.Header().Get("Access-Control-Allow-Credentials"))
	}

	// Cross-team preview slug rejected on both OPTIONS and POST!
	team2TopicRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+team2ID+"/arena/topics", map[string]any{
		"title": "Team2 Topic", "baseBranch": "main",
	}, aliceCookie)
	var team2Topic api.ArenaTopicSummary
	_ = json.NewDecoder(team2TopicRec.Body).Decode(&team2Topic)
	team2CandRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+team2ID+"/arena/topics/"+team2Topic.Id.String()+"/candidates", map[string]any{
		"label": "Team2 Cand", "branchName": "arena/team2-cand",
	}, aliceCookie)
	var team2Cand api.ArenaCandidate
	_ = json.NewDecoder(team2CandRec.Body).Decode(&team2Cand)
	otherTeamPreviewOrigin := "https://" + team2Cand.PreviewRouteSlug + ".preview.hymn.local"

	optCrossTeam := doReqWithHeaders(t, handler, http.MethodOptions, "/api/v1/teams/"+teamID+"/bugs", nil, map[string]string{
		"Origin": otherTeamPreviewOrigin,
	})
	if optCrossTeam.Code != http.StatusForbidden || optCrossTeam.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("cross-team preview OPTIONS code=%d ACAO=%q, want 403 and no ACAO", optCrossTeam.Code, optCrossTeam.Header().Get("Access-Control-Allow-Origin"))
	}

	postCrossTeam := doReqWithHeaders(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/bugs", map[string]any{
		"title": "Cross-team preview spoof",
	}, map[string]string{
		"Origin":         otherTeamPreviewOrigin,
		"Sec-Fetch-Site": "same-site",
	}, aliceCookie)
	if postCrossTeam.Code != http.StatusForbidden || postCrossTeam.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("cross-team preview POST /bugs code=%d ACAO=%q, want 403 and no ACAO", postCrossTeam.Code, postCrossTeam.Header().Get("Access-Control-Allow-Origin"))
	}

	// Untrusted origin rejected on OPTIONS and POST
	optBad := doReqWithHeaders(t, handler, http.MethodOptions, "/api/v1/teams/"+teamID+"/bugs", nil, map[string]string{
		"Origin": "https://evil.attacker.com",
	})
	if optBad.Code != http.StatusForbidden {
		t.Fatalf("untrusted OPTIONS = %d, want 403", optBad.Code)
	}

	// Preview origin cannot CSRF other control-plane routes!
	nonBugPost := doReqWithHeaders(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/tasks", map[string]any{
		"title": "CSRF attempt from preview",
	}, map[string]string{
		"Origin":         ownPreviewOrigin,
		"Sec-Fetch-Site": "same-site",
	}, aliceCookie)
	if nonBugPost.Code != http.StatusForbidden {
		t.Fatalf("preview origin POST /tasks = %d, want 403", nonBugPost.Code)
	}
	_ = time.Now()
}
