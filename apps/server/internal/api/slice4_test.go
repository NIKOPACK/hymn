package api_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/api"
	"github.com/hymn-dev/hymn/apps/server/internal/platform/config"
)

func TestSlice4TreeACLRolesNodesOverridesAndEnforcement(t *testing.T) {
	t.Parallel()

	repo := newFakeRepo()
	srv := api.NewServer(api.ServerOptions{
		Version:          "0.2.0-test",
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		RegistrationMode: config.RegistrationOpen,
	})
	handler := api.NewHTTPHandler(srv)

	// 1. Capabilities catalog reports shipped capabilities including tree_acl & access_resource_map.
	capRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/capabilities", nil)
	if capRec.Code != http.StatusOK {
		t.Fatalf("GET /capabilities = %d, want 200", capRec.Code)
	}
	var capResp api.CapabilityListResponse
	_ = json.NewDecoder(capRec.Body).Decode(&capResp)
	var shippedKeys []string
	for _, item := range capResp.Items {
		if item.Shipped {
			shippedKeys = append(shippedKeys, string(item.Key))
		}
	}
	if len(shippedKeys) < 12 || !slices.Contains(shippedKeys, "tree_acl") || !slices.Contains(shippedKeys, "access_resource_map") {
		t.Fatalf("shippedKeys = %v, want >= 12 including tree_acl & access_resource_map", shippedKeys)
	}

	// 2. Register Owner (Alice) and Member (Bob), create team, Bob joins.
	regA := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email":       "alice-s4@hymn.dev",
		"displayName": "Alice Owner",
		"password":    "super-secret-pass",
	})
	cookieA := sessionCookieFromRec(t, regA)

	regB := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email":       "bob-s4@hymn.dev",
		"displayName": "Bob Dev",
		"password":    "super-secret-pass",
	})
	cookieB := sessionCookieFromRec(t, regB)

	teamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name":               "Tree-Team",
		"gitProvider":        "github",
		"modelAuthMode":      "byos",
		"byosAccountSharing": "strict_personal",
	}, cookieA)
	var team api.Team
	_ = json.NewDecoder(teamRec.Body).Decode(&team)
	teamID := team.Id.String()

	invRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/invites", map[string]int32{"maxUses": 3}, cookieA)
	var inv api.TeamInvite
	_ = json.NewDecoder(invRec.Body).Decode(&inv)
	joinRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/join", map[string]string{"code": inv.Code}, cookieB)
	if joinRec.Code != http.StatusOK {
		t.Fatalf("join team = %d, body = %s", joinRec.Code, joinRec.Body.String())
	}
	var teamForBob api.Team
	_ = json.NewDecoder(joinRec.Body).Decode(&teamForBob)
	bobMemberID := teamForBob.CurrentMemberId.String()

	// Day-0: /acl/overview returns 403 CAPABILITY_DISABLED before enabling tree_acl or access_resource_map.
	disabledRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/acl/overview", nil, cookieA)
	if disabledRec.Code != http.StatusForbidden {
		t.Fatalf("Day-0 /acl/overview = %d, want 403", disabledRec.Code)
	}
	var disabledErr api.Error
	_ = json.NewDecoder(disabledRec.Body).Decode(&disabledErr)
	if disabledErr.Code != api.CAPABILITYDISABLED {
		t.Fatalf("Day-0 /acl/overview err = %s, want CAPABILITY_DISABLED", disabledErr.Code)
	}

	// 3. Enable tree_acl -> switches aclMode to tree_acl and seeds 10 nodes + 6 preset roles.
	enableRec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/tree_acl", map[string]bool{
		"enabled": true,
	}, cookieA)
	if enableRec.Code != http.StatusOK {
		t.Fatalf("enable tree_acl = %d, body = %s", enableRec.Code, enableRec.Body.String())
	}
	var enabledTeam api.Team
	_ = json.NewDecoder(enableRec.Body).Decode(&enabledTeam)
	if enabledTeam.AclMode != api.AclModeTreeAcl {
		t.Fatalf("enabledTeam.AclMode = %s, want tree_acl", enabledTeam.AclMode)
	}

	ovRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/acl/overview", nil, cookieA)
	if ovRec.Code != http.StatusOK {
		t.Fatalf("GET /acl/overview = %d, body = %s", ovRec.Code, ovRec.Body.String())
	}
	var ov api.AclOverviewResponse
	_ = json.NewDecoder(ovRec.Body).Decode(&ov)
	if len(ov.Nodes) != 10 || len(ov.Roles) != 6 || !ov.CanManage {
		t.Fatalf("unexpected overview counts: nodes=%d roles=%d canManage=%v", len(ov.Nodes), len(ov.Roles), ov.CanManage)
	}

	nodesByPath := make(map[string]api.PermissionNode, len(ov.Nodes))
	for _, n := range ov.Nodes {
		nodesByPath[n.Path] = n
	}
	rolesByName := make(map[string]api.TeamRole, len(ov.Roles))
	for _, r := range ov.Roles {
		rolesByName[r.Name] = r
	}

	// Non-owner Bob cannot mutate roles before being granted manage on governance.
	bobCreateRole := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/acl/roles", map[string]string{
		"name": "Hacker",
	}, cookieB)
	if bobCreateRole.Code != http.StatusForbidden {
		t.Fatalf("non-owner create role = %d, want 403", bobCreateRole.Code)
	}

	// 4. Create custom role, clone Developer role, rename, bind Bob to cloned role + test 409 delete migration.
	cloneRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/acl/roles/"+rolesByName["Developer"].Id.String()+"/clone", map[string]string{
		"name": "Frontend Contractor",
	}, cookieA)
	if cloneRec.Code != http.StatusCreated {
		t.Fatalf("clone role = %d, body = %s", cloneRec.Code, cloneRec.Body.String())
	}
	var clonedRole api.TeamRole
	_ = json.NewDecoder(cloneRec.Body).Decode(&clonedRole)

	renameRec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/acl/roles/"+clonedRole.Id.String(), map[string]string{
		"name":               "Contractor FE",
		"defaultLandingView": "arena",
	}, cookieA)
	if renameRec.Code != http.StatusOK {
		t.Fatalf("rename role = %d, body = %s", renameRec.Code, renameRec.Body.String())
	}

	bindRec := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/members/"+bobMemberID+"/roles", map[string][]string{
		"roleIds": {clonedRole.Id.String()},
	}, cookieA)
	if bindRec.Code != http.StatusOK {
		t.Fatalf("bind member roles = %d, body = %s", bindRec.Code, bindRec.Body.String())
	}

	// Deleting role with bound Bob without migration choice returns 409 CONFLICT.
	delNoMigrate := doJSONRequest(t, handler, http.MethodDelete, "/api/v1/teams/"+teamID+"/acl/roles/"+clonedRole.Id.String(), nil, cookieA)
	if delNoMigrate.Code != http.StatusConflict {
		t.Fatalf("delete in-use role without migration = %d, want 409", delNoMigrate.Code)
	}

	// Deleting role with migrateToRoleId moves Bob to Developer.
	delMigrate := doJSONRequest(t, handler, http.MethodDelete, "/api/v1/teams/"+teamID+"/acl/roles/"+clonedRole.Id.String(), map[string]string{
		"migrateToRoleId": rolesByName["Developer"].Id.String(),
	}, cookieA)
	if delMigrate.Code != http.StatusNoContent {
		t.Fatalf("delete with migration = %d, body = %s", delMigrate.Code, delMigrate.Body.String())
	}

	// 5. Custom resource folder creation, path validation, system node delete protection.
	badNode := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/acl/nodes", map[string]string{
		"path": "/team/resources/../etc",
		"name": "Evil",
	}, cookieA)
	if badNode.Code != http.StatusBadRequest {
		t.Fatalf("path traversal node = %d, want 400", badNode.Code)
	}

	goodNodeRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/acl/nodes", map[string]string{
		"path":     "/team/resources/prod/orders-db",
		"name":     "Orders DB",
		"nodeKind": "resource",
	}, cookieA)
	if goodNodeRec.Code != http.StatusCreated {
		t.Fatalf("create custom resource node = %d, body = %s", goodNodeRec.Code, goodNodeRec.Body.String())
	}
	var ordersNode api.PermissionNode
	_ = json.NewDecoder(goodNodeRec.Body).Decode(&ordersNode)

	delSystem := doJSONRequest(t, handler, http.MethodDelete, "/api/v1/teams/"+teamID+"/acl/nodes/"+nodesByPath["/team/resources/prod"].Id.String(), nil, cookieA)
	if delSystem.Code != http.StatusConflict {
		t.Fatalf("delete system node = %d, want 409", delSystem.Code)
	}

	// 6. Member personal override on orders-db beats Developer's inherited deny on /team/resources/prod.
	upsertRec := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]string{
		"nodeId":      ordersNode.Id.String(),
		"subjectType": "member",
		"memberId":    bobMemberID,
		"permission":  "read",
	}, cookieA)
	if upsertRec.Code != http.StatusOK {
		t.Fatalf("upsert member override = %d, body = %s", upsertRec.Code, upsertRec.Body.String())
	}

	effRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/acl/effective?memberId="+bobMemberID, nil, cookieA)
	if effRec.Code != http.StatusOK {
		t.Fatalf("GET /acl/effective = %d, body = %s", effRec.Code, effRec.Body.String())
	}
	var effResp api.AclEffectiveResponse
	_ = json.NewDecoder(effRec.Body).Decode(&effResp)
	var ordersEff *api.EffectivePermission
	for i := range effResp.Items {
		if effResp.Items[i].NodePath == "/team/resources/prod/orders-db" {
			ordersEff = &effResp.Items[i]
			break
		}
	}
	if ordersEff == nil || ordersEff.Permission != api.AclPermissionRead || ordersEff.SourceType != api.AclEffectiveSourceTypeMemberOverride {
		t.Fatalf("ordersEff = %+v, want read via member_override", ordersEff)
	}

	// Restore inherit via DELETE /acl/entries -> orders-db falls back to Developer's deny from /team/resources/prod.
	delEntryRec := doJSONRequest(t, handler, http.MethodDelete, "/api/v1/teams/"+teamID+"/acl/entries?nodeId="+ordersNode.Id.String()+"&subjectType=member&memberId="+bobMemberID, nil, cookieA)
	if delEntryRec.Code != http.StatusNoContent {
		t.Fatalf("DELETE /acl/entries = %d, body = %s", delEntryRec.Code, delEntryRec.Body.String())
	}
	effRec2 := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/acl/effective?memberId="+bobMemberID, nil, cookieA)
	var effResp2 api.AclEffectiveResponse
	_ = json.NewDecoder(effRec2.Body).Decode(&effResp2)
	for _, it := range effResp2.Items {
		if it.NodePath == "/team/resources/prod/orders-db" {
			if it.Permission != api.AclPermissionDeny || !it.Inherited {
				t.Fatalf("post-restore ordersEff = %+v, want inherited deny", it)
			}
		}
	}

	// Delete custom node -> 204.
	delCustomNode := doJSONRequest(t, handler, http.MethodDelete, "/api/v1/teams/"+teamID+"/acl/nodes/"+ordersNode.Id.String(), nil, cookieA)
	if delCustomNode.Code != http.StatusNoContent {
		t.Fatalf("delete custom node = %d, want 204", delCustomNode.Code)
	}

	// 7. APPROVAL_REQUIRED enforcement: override Bob on /team/workspaces to approve -> GET allowed, POST returns 403 APPROVAL_REQUIRED.
	approveRec := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]string{
		"nodeId":      nodesByPath["/team/workspaces"].Id.String(),
		"subjectType": "member",
		"memberId":    bobMemberID,
		"permission":  "approve",
	}, cookieA)
	if approveRec.Code != http.StatusOK {
		t.Fatalf("set approve override = %d, body = %s", approveRec.Code, approveRec.Body.String())
	}

	bobListWs := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/workspaces", nil, cookieB)
	if bobListWs.Code != http.StatusOK {
		t.Fatalf("bob GET /workspaces under approve = %d, want 200", bobListWs.Code)
	}
	bobCreateWs := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/workspaces", map[string]string{
		"name":       "bob-ws",
		"branchName": "feat/test",
	}, cookieB)
	if bobCreateWs.Code != http.StatusForbidden {
		t.Fatalf("bob POST /workspaces under approve = %d, want 403", bobCreateWs.Code)
	}
	var approvalErr api.Error
	_ = json.NewDecoder(bobCreateWs.Body).Decode(&approvalErr)
	if approvalErr.Code != api.APPROVALREQUIRED {
		t.Fatalf("approvalErr.Code = %s, want APPROVAL_REQUIRED", approvalErr.Code)
	}

	// 8. TC-ACL-06 Last Team Owner Protection: demoting Alice (only owner) fails with 409 LAST_OWNER_PROTECTED.
	demoteLast := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/members/"+team.CurrentMemberId.String()+"/owner", map[string]bool{
		"isOwner": false,
	}, cookieA)
	if demoteLast.Code != http.StatusConflict {
		t.Fatalf("demote last owner = %d, want 409, body = %s", demoteLast.Code, demoteLast.Body.String())
	}
	var lastOwnerErr api.Error
	_ = json.NewDecoder(demoteLast.Body).Decode(&lastOwnerErr)
	if lastOwnerErr.Code != api.LASTOWNERPROTECTED {
		t.Fatalf("lastOwnerErr.Code = %s, want LAST_OWNER_PROTECTED", lastOwnerErr.Code)
	}

	// Promote Bob -> 200, then Alice can step down -> 200, then demoting Bob (now last owner) fails -> 409 LAST_OWNER_PROTECTED.
	promoteBob := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/members/"+bobMemberID+"/owner", map[string]bool{
		"isOwner": true,
	}, cookieA)
	if promoteBob.Code != http.StatusOK {
		t.Fatalf("promote Bob = %d, body = %s", promoteBob.Code, promoteBob.Body.String())
	}
	demoteAlice := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/members/"+team.CurrentMemberId.String()+"/owner", map[string]bool{
		"isOwner": false,
	}, cookieA)
	if demoteAlice.Code != http.StatusOK {
		t.Fatalf("demote Alice after promoting Bob = %d, body = %s", demoteAlice.Code, demoteAlice.Body.String())
	}
	demoteBob := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/members/"+bobMemberID+"/owner", map[string]bool{
		"isOwner": false,
	}, cookieB)
	if demoteBob.Code != http.StatusConflict {
		t.Fatalf("demote Bob (now last owner) = %d, want 409", demoteBob.Code)
	}
}
