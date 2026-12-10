package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/api"
	"github.com/hymn-dev/hymn/apps/server/internal/crypto"
	"github.com/hymn-dev/hymn/apps/server/internal/harness"
	"github.com/hymn-dev/hymn/apps/server/internal/modelauth"
	"github.com/hymn-dev/hymn/apps/server/internal/platform/config"
)

type slice6Gateway struct {
	fail        bool
	issuedUsers []string
}

func (g *slice6Gateway) CheckHealth(_ context.Context, _ string) error {
	if g.fail {
		return modelauth.ErrGatewayUnavailable
	}
	return nil
}

func (g *slice6Gateway) IssueVirtualKey(_ context.Context, _ string, req modelauth.VirtualKeyRequest) (modelauth.VirtualKeyGrant, error) {
	if g.fail {
		return modelauth.VirtualKeyGrant{}, modelauth.ErrGatewayUnavailable
	}
	g.issuedUsers = append(g.issuedUsers, req.MemberID)
	return modelauth.VirtualKeyGrant{
		VirtualKey: "sk-virt-for-" + req.MemberID,
	}, nil
}

func TestSlice6BlueprintsSnapshotsRebindingAndIDEBridge(t *testing.T) {
	t.Parallel()

	sealer, err := crypto.NewAESGCMSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	if err != nil {
		t.Fatalf("NewAESGCMSealer err = %v", err)
	}
	wsAd := &fakeWorkspaceAdapter{}
	gw := &slice6Gateway{}
	repo := newFakeRepo()
	srv := api.NewServer(api.ServerOptions{
		Domain:                    "hymn.test",
		Version:                   "0.2.0-test",
		Repo:                      repo,
		ACLEngine:                 acl.NewEngine(repo),
		Sealer:                    sealer,
		GatewayAdapter:            gw,
		HarnessAdapter:            harness.NewT3CodeAdapter(gw, "http://litellm:4000"),
		WorkspaceAdapter:          wsAd,
		RegistrationMode:          config.RegistrationOpen,
		WorkspaceMaxTotalMemoryMB: 8192,
	})
	handler := api.NewHTTPHandler(srv)

	// 1. Capabilities catalog reports 19 shipped capabilities, with Slice 6 default off.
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
			switch item.Key {
			case api.CapabilityKeyWorkspaceBlueprints, api.CapabilityKeyWorkspaceSnapshotHandoff, api.CapabilityKeyLocalIdeBridge:
				if item.DefaultEnabled {
					t.Fatalf("Slice 6 capability %s must have DefaultEnabled=false", item.Key)
				}
			}
		}
	}
	if len(shippedKeys) < 19 || !slices.Contains(shippedKeys, "workspace_blueprints") || !slices.Contains(shippedKeys, "workspace_snapshot_handoff") || !slices.Contains(shippedKeys, "local_ide_bridge") {
		t.Fatalf("shippedKeys = %v, want >= 19 including Slice 6 capabilities", shippedKeys)
	}

	// 2. Register Owner (Alice), Member (Bob), and Outsider (Eve).
	regA := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "alice-s6@hymn.dev", "displayName": "Alice Owner", "password": "super-secret-password",
	})
	cookieA := sessionCookieFromRec(t, regA)

	regB := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "bob-s6@hymn.dev", "displayName": "Bob Dev", "password": "super-secret-password",
	})
	cookieB := sessionCookieFromRec(t, regB)

	regE := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "eve-s6@hymn.dev", "displayName": "Eve Outsider", "password": "super-secret-password",
	})
	cookieE := sessionCookieFromRec(t, regE)

	teamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "Relay-Team", "gitProvider": "github", "modelAuthMode": "byos", "byosAccountSharing": "strict_personal",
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

	otherTeamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "Eve-Team", "gitProvider": "github", "modelAuthMode": "byos", "byosAccountSharing": "strict_personal",
	}, cookieE)
	if otherTeamRec.Code != http.StatusCreated {
		t.Fatalf("create Eve team = %d", otherTeamRec.Code)
	}

	// 3. Day-0 capability gate: blueprints, snapshots, and ide-bridge return 403 CAPABILITY_DISABLED.
	if rec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/blueprints", nil, cookieA); rec.Code != http.StatusForbidden {
		t.Fatalf("disabled GET /blueprints = %d, want 403", rec.Code)
	}
	if rec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/snapshots", nil, cookieA); rec.Code != http.StatusForbidden {
		t.Fatalf("disabled GET /snapshots = %d, want 403", rec.Code)
	}

	// Enable tree_acl, access_resource_map, sql_secret_proxy, workspace_blueprints, workspace_snapshot_handoff, local_ide_bridge.
	for _, capKey := range []string{
		"tree_acl",
		"access_resource_map",
		"sql_secret_proxy",
		"workspace_blueprints",
		"workspace_snapshot_handoff",
		"local_ide_bridge",
	} {
		rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+capKey, map[string]bool{"enabled": true}, cookieA)
		if rec.Code != http.StatusOK {
			t.Fatalf("enable %s = %d, body=%s", capKey, rec.Code, rec.Body.String())
		}
	}

	// Bind Bob to preset Developer role (use on /team/workspaces, use on /team/resources/staging, deny on /team/resources/prod).
	ovRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/acl/overview", nil, cookieA)
	var ov api.AclOverviewResponse
	_ = json.NewDecoder(ovRec.Body).Decode(&ov)
	var devRoleID string
	for _, r := range ov.Roles {
		if r.Slug == "developer" {
			devRoleID = r.Id.String()
		}
	}
	if devRoleID == "" {
		t.Fatalf("expected preset developer role")
	}
	if rec := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/members/"+bobMemberID+"/roles", map[string]any{
		"roleIds": []string{devRoleID},
	}, cookieA); rec.Code != http.StatusOK {
		t.Fatalf("bind bob developer role = %d, body=%s", rec.Code, rec.Body.String())
	}

	// Register Staging DB and Prod DB resources.
	for _, resBody := range []map[string]any{
		{
			"name": "Staging DB", "kind": "sql", "parentPath": "/team/resources/staging",
			"targetHost": "pg-staging.internal", "targetPort": 5432, "targetUser": "ro", "targetDatabase": "app",
			"secret": "staging-secret",
		},
		{
			"name": "Prod DB", "kind": "sql", "parentPath": "/team/resources/prod",
			"targetHost": "pg-prod.internal", "targetPort": 5432, "targetUser": "admin", "targetDatabase": "prod",
			"secret": "prod-secret",
		},
	} {
		rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources", resBody, cookieA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create resource = %d, body=%s", rec.Code, rec.Body.String())
		}
	}

	// 4. Blueprints CRUD + Tree ACL check (Bob as Developer cannot create blueprint; Alice as Owner can).
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/blueprints", map[string]any{
		"name": "Bob Unauthorized BP", "rolePreset": "dev",
	}, cookieB); rec.Code != http.StatusForbidden {
		t.Fatalf("developer create blueprint = %d, want 403 ACL_DENIED", rec.Code)
	}

	// Reject forbidden credential path in sharedCachePaths.
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/blueprints", map[string]any{
		"name": "Bad Cache BP", "rolePreset": "dev", "sharedCachePaths": []string{"~/.ssh"},
	}, cookieA); rec.Code != http.StatusBadRequest {
		t.Fatalf("blueprint with ~/.ssh cache path = %d, want 400", rec.Code)
	}

	bpRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/blueprints", map[string]any{
		"name":               "Go + TS Backend",
		"rolePreset":         "dev",
		"languageStacks":     []string{"go", "ts"},
		"exposedPorts":       []int32{8080, 5173},
		"aiTools":            map[string]bool{"t3Code": true, "claudeCode": true, "codex": true, "skillshare": false},
		"sharedCachePaths":   []string{"/home/coder/.cache/go-build"},
		"cpuMillicores":      3000,
		"memoryMb":           3072,
		"idleTimeoutMinutes": 45,
	}, cookieA)
	if bpRec.Code != http.StatusCreated {
		t.Fatalf("create blueprint = %d, body=%s", bpRec.Code, bpRec.Body.String())
	}
	var bp api.WorkspaceBlueprint
	_ = json.NewDecoder(bpRec.Body).Decode(&bp)

	// Update blueprint.
	updBpRec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/blueprints/"+bp.Id.String(), map[string]any{
		"memoryMb": 2560,
	}, cookieA)
	if updBpRec.Code != http.StatusOK {
		t.Fatalf("patch blueprint = %d, body=%s", updBpRec.Code, updBpRec.Body.String())
	}

	// Bob lists blueprints and creates a workspace from blueprint (inherits 3000m / 2560MB / 45m + preset=dev).
	listBpRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/blueprints", nil, cookieB)
	if listBpRec.Code != http.StatusOK {
		t.Fatalf("list blueprints as dev = %d", listBpRec.Code)
	}
	wsFromBpRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/workspaces", map[string]any{
		"name":        "bob-bp-desk",
		"branchName":  "feat/bp-test",
		"blueprintId": bp.Id.String(),
	}, cookieB)
	if wsFromBpRec.Code != http.StatusCreated {
		t.Fatalf("create workspace from blueprint = %d, body=%s", wsFromBpRec.Code, wsFromBpRec.Body.String())
	}
	var wsFromBp api.WorkspaceActionResponse
	_ = json.NewDecoder(wsFromBpRec.Body).Decode(&wsFromBp)
	if wsFromBp.Workspace.CpuMillicores != 3000 || wsFromBp.Workspace.MemoryMb != 2560 || wsFromBp.Workspace.IdleTimeoutMinutes != 45 {
		t.Fatalf("workspace did not inherit blueprint limits: %+v", wsFromBp.Workspace)
	}
	if wsFromBp.Workspace.BlueprintId == nil || wsFromBp.Workspace.BlueprintId.String() != bp.Id.String() {
		t.Fatalf("workspace missing blueprintId link: %+v", wsFromBp.Workspace)
	}
	if wsAd.lastProvisionReq.BlueprintPreset != "dev" {
		t.Fatalf("Coder ProvisionRequest.BlueprintPreset = %q, want dev", wsAd.lastProvisionReq.BlueprintPreset)
	}

	// 5. Alice creates her own workspace, freezes a dirty snapshot containing secrets & OAuth creds.
	aliceWSRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/workspaces", map[string]any{
		"name":       "alice-owner-desk",
		"branchName": "feat/oauth-relay",
	}, cookieA)
	if aliceWSRec.Code != http.StatusCreated {
		t.Fatalf("alice create workspace = %d, body=%s", aliceWSRec.Code, aliceWSRec.Body.String())
	}
	var aliceWS api.WorkspaceActionResponse
	_ = json.NewDecoder(aliceWSRec.Body).Decode(&aliceWS)

	// Oversized snapshot (> 2GB) must return 400 INVALID_ARGUMENT.
	overRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/snapshots", map[string]any{
		"sourceWorkspaceId": aliceWS.Workspace.Id.String(),
		"sizeBytes":         int64(3 * 1024 * 1024 * 1024),
	}, cookieA)
	if overRec.Code != http.StatusBadRequest {
		t.Fatalf("oversized snapshot = %d, want 400", overRec.Code)
	}

	snapRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/snapshots", map[string]any{
		"sourceWorkspaceId": aliceWS.Workspace.Id.String(),
		"recipientMemberId": bobMemberID,
		"commitSha":         "deadbeef1234",
		"handoffNote":       "Continue fixing auth callback",
		"dirtyDiffSummary":  "diff --git a/auth.go b/auth.go\n+DATABASE_URL=postgres://admin:topsecret@pg/prod\n+const ok = true",
		"untrackedFiles":    []string{"tmp/debug.log", "~/.claude/auth.json", "~/.codex/auth.json", "~/.ssh/id_ed25519", ".env.local"},
		"cachePaths":        []string{"/home/coder/.cache/go-build", "/home/coder/.claude", "/home/coder/.codex"},
		"t3State": map[string]any{
			"threadId": "t-99",
			"isOwner":  true,
			"roles":    []string{"Admin"},
			"env": map[string]any{
				"ANTHROPIC_API_KEY":   "sk-ant-alice-secret",
				"LITELLM_VIRTUAL_KEY": "sk-virt-alice",
				"CODER_SESSION_TOKEN": "alice-coder-secret",
			},
		},
		"sizeBytes": 128 * 1024 * 1024,
	}, cookieA)
	if snapRec.Code != http.StatusCreated {
		t.Fatalf("create snapshot = %d, body=%s", snapRec.Code, snapRec.Body.String())
	}
	snapBody := snapRec.Body.String()
	for _, leaked := range []string{"topsecret", "sk-ant-alice-secret", "sk-virt-alice", "alice-coder-secret"} {
		if strings.Contains(snapBody, leaked) {
			t.Fatalf("snapshot JSON leaked %q: %s", leaked, snapBody)
		}
	}
	var snap api.WorkspaceSnapshot
	_ = json.NewDecoder(strings.NewReader(snapBody)).Decode(&snap)
	t3Bytes, _ := json.Marshal(snap.SanitizedT3State)
	for _, forbiddenPath := range []string{"~/.claude", "~/.codex", "~/.ssh", ".env.local", "isOwner", "Admin"} {
		if strings.Contains(snap.DirtyDiffSummary, forbiddenPath) || strings.Contains(string(t3Bytes), forbiddenPath) {
			t.Fatalf("snapshot content leaked forbidden key/path %q: diff=%q state=%s", forbiddenPath, snap.DirtyDiffSummary, string(t3Bytes))
		}
	}
	if !slices.Equal(snap.UntrackedFiles, []string{"tmp/debug.log"}) {
		t.Fatalf("UntrackedFiles = %v, want [tmp/debug.log]", snap.UntrackedFiles)
	}
	if !slices.Equal(snap.CachePaths, []string{"/home/coder/.cache/go-build"}) {
		t.Fatalf("CachePaths = %v, want [/home/coder/.cache/go-build]", snap.CachePaths)
	}
	if len(snap.StrippedSecretPaths) == 0 {
		t.Fatalf("expected strippedSecretPaths audit list")
	}

	// Cross-team outsider (Eve) cannot access or clone team snapshot.
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/snapshots/"+snap.Id.String()+"/clone", map[string]any{}, cookieE); rec.Code != http.StatusForbidden {
		t.Fatalf("outsider clone snapshot = %d, want 403", rec.Code)
	}

	// 6. Bob (Developer) clones Alice's snapshot in BYOS strict_personal mode -> strict privilege & credential rebinding.
	cloneRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/snapshots/"+snap.Id.String()+"/clone", map[string]any{
		"name": "bob-cloned-relay",
	}, cookieB)
	if cloneRec.Code != http.StatusCreated {
		t.Fatalf("clone snapshot = %d, body=%s", cloneRec.Code, cloneRec.Body.String())
	}
	var cloneResp api.CloneWorkspaceSnapshotResponse
	_ = json.NewDecoder(cloneRec.Body).Decode(&cloneResp)
	if cloneResp.Workspace.MemberId.String() != bobMemberID || cloneResp.ReboundMemberId.String() != bobMemberID {
		t.Fatalf("cloned workspace not owned by caller Bob: ws=%s rebound=%s bob=%s", cloneResp.Workspace.MemberId, cloneResp.ReboundMemberId, bobMemberID)
	}
	if cloneResp.Workspace.ClonedFromSnapshotId == nil || cloneResp.Workspace.ClonedFromSnapshotId.String() != snap.Id.String() {
		t.Fatalf("cloned workspace missing clonedFromSnapshotId")
	}
	if !cloneResp.StaticCredentialCopyForbidden {
		t.Fatalf("expected staticCredentialCopyForbidden=true")
	}
	// Tree ACL rebinding: Bob sees staging-db ONLY, never prod-db!
	if !slices.Equal(cloneResp.AuthorizedResourcePaths, []string{"/team/resources/staging/staging-db"}) {
		t.Fatalf("AuthorizedResourcePaths = %v, want ONLY [/team/resources/staging/staging-db]", cloneResp.AuthorizedResourcePaths)
	}
	// BYOS personal volume must be Bob's volume, never Alice's!
	if wsAd.lastHarnessSpec.VolumeName != "hymn_byos_member_"+bobMemberID {
		t.Fatalf("VolumeName = %q, want hymn_byos_member_%s", wsAd.lastHarnessSpec.VolumeName, bobMemberID)
	}
	if !wsAd.lastHarnessSpec.StaticCredentialCopyForbid {
		t.Fatalf("StaticCredentialCopyForbid must be true")
	}

	// 7. Switch team to litellm_gateway and clone again -> issues brand-new ephemeral virtual key for Bob; fails closed if gateway fails.
	if rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/model-auth", map[string]any{
		"modelAuthMode":      "litellm_gateway",
		"byosAccountSharing": "strict_personal",
	}, cookieA); rec.Code != http.StatusOK {
		t.Fatalf("switch to litellm_gateway = %d, body=%s", rec.Code, rec.Body.String())
	}
	cloneGWRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/snapshots/"+snap.Id.String()+"/clone", map[string]any{
		"name": "bob-gw-clone",
	}, cookieB)
	if cloneGWRec.Code != http.StatusCreated {
		t.Fatalf("gateway clone = %d, body=%s", cloneGWRec.Code, cloneGWRec.Body.String())
	}
	var cloneGW api.CloneWorkspaceSnapshotResponse
	_ = json.NewDecoder(cloneGWRec.Body).Decode(&cloneGW)
	if cloneGW.CredentialMountPolicy != api.GatewayVirtualKeyOnly || cloneGW.DirectLoginAllowed {
		t.Fatalf("expected gateway_virtual_key_only & directLoginAllowed=false, got %+v", cloneGW)
	}
	if wsAd.lastHarnessSpec.SecretEnv["LITELLM_VIRTUAL_KEY"] != "sk-virt-for-"+bobMemberID {
		t.Fatalf("expected fresh virtual key scoped to Bob, got %q", wsAd.lastHarnessSpec.SecretEnv["LITELLM_VIRTUAL_KEY"])
	}

	gw.fail = true
	failCloneRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/snapshots/"+snap.Id.String()+"/clone", map[string]any{
		"name": "bob-gw-fail",
	}, cookieB)
	if failCloneRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("gateway failure clone = %d, want 503 SOURCE_UNAVAILABLE", failCloneRec.Code)
	}
	gw.fail = false

	// 8. Promote snapshot to blueprint (Alice Owner succeeds, Bob Developer 403).
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/snapshots/"+snap.Id.String()+"/promote", map[string]any{
		"name": "Promoted OAuth Desk", "rolePreset": "qa",
	}, cookieB); rec.Code != http.StatusForbidden {
		t.Fatalf("developer promote snapshot = %d, want 403", rec.Code)
	}
	promRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/snapshots/"+snap.Id.String()+"/promote", map[string]any{
		"name": "Promoted OAuth Desk", "rolePreset": "qa", "languageStacks": []string{"go"},
	}, cookieA)
	if promRec.Code != http.StatusCreated {
		t.Fatalf("promote snapshot = %d, body=%s", promRec.Code, promRec.Body.String())
	}
	var promBP api.WorkspaceBlueprint
	_ = json.NewDecoder(promRec.Body).Decode(&promBP)
	if promBP.SourceSnapshotId == nil || promBP.SourceSnapshotId.String() != snap.Id.String() {
		t.Fatalf("promoted blueprint missing sourceSnapshotId")
	}

	// 9. Local IDE Bridge (F1.8): Bob opens Cursor bridge on his workspace, Alice cannot open/revoke Bob's? Wait: Alice is Team Owner so Alice CAN control team workspaces, let's verify Bob cannot open IDE bridge on Alice's workspace!
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/workspaces/"+aliceWS.Workspace.Id.String()+"/ide-bridge", map[string]any{
		"clientKind": "vscode",
	}, cookieB); rec.Code != http.StatusForbidden {
		t.Fatalf("Bob open IDE bridge on Alice workspace = %d, want 403", rec.Code)
	}

	ideRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/workspaces/"+wsFromBp.Workspace.Id.String()+"/ide-bridge", map[string]any{
		"clientKind": "cursor",
		"ttlMinutes": 90,
	}, cookieB)
	if ideRec.Code != http.StatusCreated {
		t.Fatalf("create IDE bridge session = %d, body=%s", ideRec.Code, ideRec.Body.String())
	}
	var ideResp api.CreateWorkspaceIDESessionResponse
	_ = json.NewDecoder(ideRec.Body).Decode(&ideResp)
	if !ideResp.ZeroSecretVerified || len(ideResp.MountedSecretPaths) != 0 {
		t.Fatalf("expected zeroSecretVerified=true and mountedSecretPaths=[], got %+v", ideResp)
	}
	if !strings.HasPrefix(ideResp.CursorUri, "cursor://vscode-remote/ssh-remote+hymn-") || !strings.Contains(ideResp.SshCommand, "/ide-bridge/tunnel") {
		t.Fatalf("unexpected IDE URIs / SSH command: %+v", ideResp)
	}
	if strings.Contains(ideResp.SshCommand, "CODER_SESSION_TOKEN") || strings.Contains(ideResp.CursorUri, "coder.coder-remote") {
		t.Fatalf("IDE bridge must never expose Coder service tokens: %+v", ideResp)
	}

	// List & revoke IDE session.
	listIDERec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/workspaces/"+wsFromBp.Workspace.Id.String()+"/ide-bridge", nil, cookieB)
	if listIDERec.Code != http.StatusOK {
		t.Fatalf("list IDE sessions = %d", listIDERec.Code)
	}
	var listIDE api.WorkspaceIDESessionListResponse
	_ = json.NewDecoder(listIDERec.Body).Decode(&listIDE)
	if len(listIDE.Items) != 1 || listIDE.Items[0].Revoked {
		t.Fatalf("unexpected IDE sessions list: %+v", listIDE.Items)
	}

	revRec := doJSONRequest(t, handler, http.MethodDelete, "/api/v1/teams/"+teamID+"/workspaces/"+wsFromBp.Workspace.Id.String()+"/ide-bridge/"+ideResp.Session.Id.String(), nil, cookieB)
	if revRec.Code != http.StatusOK {
		t.Fatalf("revoke IDE session = %d, body=%s", revRec.Code, revRec.Body.String())
	}
	var revokedIDE api.WorkspaceIDESession
	_ = json.NewDecoder(revRec.Body).Decode(&revokedIDE)
	if !revokedIDE.Revoked {
		t.Fatalf("expected revoked=true after DELETE")
	}

	// Delete blueprint.
	if delRec := doJSONRequest(t, handler, http.MethodDelete, "/api/v1/teams/"+teamID+"/blueprints/"+bp.Id.String(), nil, cookieA); delRec.Code != http.StatusNoContent {
		t.Fatalf("delete blueprint = %d, want 204", delRec.Code)
	}

	// 10. Create a task card and verify blueprintId inheritance is blocked with 403 CAPABILITY_DISABLED when workspace_blueprints is disabled.
	taskRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/tasks", map[string]string{
		"title": "Blueprint Gate Check",
	}, cookieA)
	if taskRec.Code != http.StatusCreated {
		t.Fatalf("create task = %d, body=%s", taskRec.Code, taskRec.Body.String())
	}
	var taskCard api.TaskCard
	_ = json.NewDecoder(taskRec.Body).Decode(&taskCard)

	if rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/workspace_blueprints", map[string]bool{"enabled": false}, cookieA); rec.Code != http.StatusOK {
		t.Fatalf("disable workspace_blueprints = %d", rec.Code)
	}
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/workspaces", map[string]any{
		"name":        "ws-bp-disabled",
		"branchName":  "feat/bp-disabled",
		"blueprintId": promBP.Id.String(),
	}, cookieA); rec.Code != http.StatusForbidden {
		t.Fatalf("POST /workspaces with blueprintId while disabled = %d, want 403", rec.Code)
	}
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/tasks/"+taskCard.Id.String()+"/launch", map[string]any{
		"blueprintId": promBP.Id.String(),
	}, cookieA); rec.Code != http.StatusForbidden {
		t.Fatalf("POST /tasks/{id}/launch with blueprintId while disabled = %d, want 403", rec.Code)
	}
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/snapshots/"+snap.Id.String()+"/clone", map[string]any{
		"name":        "clone-bp-disabled",
		"blueprintId": promBP.Id.String(),
	}, cookieB); rec.Code != http.StatusForbidden {
		t.Fatalf("POST /snapshots/{id}/clone with blueprintId while disabled = %d, want 403", rec.Code)
	}
}
