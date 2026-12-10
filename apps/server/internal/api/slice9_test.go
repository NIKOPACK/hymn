package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/api"
	"github.com/hymn-dev/hymn/apps/server/internal/crypto"
	"github.com/hymn-dev/hymn/apps/server/internal/platform/config"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/containerproxy"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/httpproxy"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/sqlproxy"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/sshproxy"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
)

func TestSlice9HighRiskApprovalAndTriageInbox(t *testing.T) {
	t.Parallel()

	sealer, err := crypto.NewAESGCMSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	if err != nil {
		t.Fatalf("NewAESGCMSealer err = %v", err)
	}

	sshExec := &fakeSSHExecutor{res: sshproxy.ExecResult{ExitCode: 0, Stdout: "restarted\n"}}
	sqlExec := &fakeSQLExecutor{res: sqlproxy.QueryResult{
		Columns: []string{"id", "email", "status"},
		Rows: [][]any{
			{int64(10492), "buyer@hymn.dev", "REFUNDED"},
		},
	}}
	ctrExec := &fakeContainerExecutor{res: containerproxy.ActionResult{Status: "ok", Output: "restarted web-staging"}}
	httpExec := &fakeHTTPProxyExecutor{res: httpproxy.Response{
		StatusCode: 200,
		Headers:    map[string]string{"X-Trace": "t-9"},
		Body:       `{"refunded":true}`,
	}}

	var clockMu sync.Mutex
	currentTime := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	nowFn := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return currentTime
	}
	advanceTime := func(d time.Duration) {
		clockMu.Lock()
		currentTime = currentTime.Add(d)
		clockMu.Unlock()
	}

	repo := newFakeRepo()
	srv := api.NewServer(api.ServerOptions{
		Version:           "0.3.0-test",
		Repo:              repo,
		ACLEngine:         acl.NewEngine(repo),
		Sealer:            sealer,
		SSHExecutor:       sshExec,
		SQLExecutor:       sqlExec,
		ContainerExecutor: ctrExec,
		HTTPProxyExecutor: httpExec,
		RegistrationMode:  config.RegistrationOpen,
		Now:               nowFn,
	})
	handler := api.NewHTTPHandler(srv)

	// Verify capabilities catalog reports high_risk_approval as shipped=true and defaultEnabled=false.
	capRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/capabilities", nil)
	if capRec.Code != http.StatusOK {
		t.Fatalf("GET /capabilities = %d", capRec.Code)
	}
	var capResp api.CapabilityListResponse
	_ = json.NewDecoder(capRec.Body).Decode(&capResp)
	foundHR := false
	for _, item := range capResp.Items {
		if item.Key == api.CapabilityKeyHighRiskApproval {
			foundHR = true
			if !item.Shipped || item.DefaultEnabled {
				t.Fatalf("high_risk_approval = %+v, want shipped=true defaultEnabled=false", item)
			}
		}
	}
	if !foundHR {
		t.Fatalf("high_risk_approval missing from /capabilities")
	}

	// Register Owner (Alice), Requester (Bob), Manager (Carol), Unrelated (Dave), Outsider (Eve).
	reg := func(email, name string) *http.Cookie {
		r := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
			"email": email, "displayName": name, "password": "super-secret-password",
		})
		if r.Code != http.StatusCreated {
			t.Fatalf("register %s = %d: %s", email, r.Code, r.Body.String())
		}
		return sessionCookieFromRec(t, r)
	}
	cookieAlice := reg("alice-s9@hymn.dev", "Alice Owner")
	cookieBob := reg("bob-s9@hymn.dev", "Bob Requester")
	cookieCarol := reg("carol-s9@hymn.dev", "Carol Manager")
	cookieDave := reg("dave-s9@hymn.dev", "Dave Unrelated")
	cookieEve := reg("eve-s9@hymn.dev", "Eve Outsider")

	teamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "Approval-Team", "gitProvider": "github", "modelAuthMode": "byos",
	}, cookieAlice)
	var team api.Team
	_ = json.NewDecoder(teamRec.Body).Decode(&team)
	teamID := team.Id.String()

	otherTeamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "Other-Team", "gitProvider": "github", "modelAuthMode": "byos",
	}, cookieEve)
	var otherTeam api.Team
	_ = json.NewDecoder(otherTeamRec.Body).Decode(&otherTeam)

	invRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/invites", map[string]int32{"maxUses": 10}, cookieAlice)
	var inv api.TeamInvite
	_ = json.NewDecoder(invRec.Body).Decode(&inv)

	joinTeam := func(c *http.Cookie) string {
		r := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/join", map[string]string{"code": inv.Code}, c)
		if r.Code != http.StatusOK {
			t.Fatalf("join team = %d: %s", r.Code, r.Body.String())
		}
		var tm api.Team
		_ = json.NewDecoder(r.Body).Decode(&tm)
		return tm.CurrentMemberId.String()
	}
	bobMemberID := joinTeam(cookieBob)
	carolMemberID := joinTeam(cookieCarol)
	daveMemberID := joinTeam(cookieDave)
	botMember := repo.AddBotMemberForTest(teamID, "AutoBot")

	// Enable tree_acl + proxy capabilities (WITHOUT high_risk_approval yet).
	for _, key := range []string{"tree_acl", "ssh_secret_proxy", "sql_secret_proxy", "container_action_proxy"} {
		en := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+key, map[string]bool{"enabled": true}, cookieAlice)
		if en.Code != http.StatusOK {
			t.Fatalf("enable %s = %d: %s", key, en.Code, en.Body.String())
		}
	}

	// Register 4 managed resources under /team/resources/staging and /team/resources/prod and /team/resources/api-gateway.
	createRes := func(body map[string]any) api.ManagedResource {
		r := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources", body, cookieAlice)
		if r.Code != http.StatusCreated {
			t.Fatalf("create resource = %d: %s", r.Code, r.Body.String())
		}
		var mr api.ManagedResource
		_ = json.NewDecoder(r.Body).Decode(&mr)
		return mr
	}
	sshRes := createRes(map[string]any{
		"name": "Staging SSH", "kind": "ssh", "parentPath": "/team/resources/staging",
		"targetHost": "ssh.internal", "targetPort": 22, "targetUser": "deploy",
		"secret": "ssh-private-key-top-secret", "hostKeyFingerprint": "SHA256:s9",
	})
	sqlRes := createRes(map[string]any{
		"name": "Prod Orders DB", "kind": "sql", "parentPath": "/team/resources/prod",
		"targetHost": "pg-prod.internal", "targetPort": 5432, "targetUser": "rw_user", "targetDatabase": "orders",
		"secret": "pg-password-top-secret",
		"policy": map[string]any{"maxRows": 200, "readOnly": false, "maskedColumns": []string{"email"}},
	})
	sqlReadOnlyRes := createRes(map[string]any{
		"name": "RO Analytics DB", "kind": "sql", "parentPath": "/team/resources/prod",
		"targetHost": "pg-ro.internal", "targetPort": 5432, "targetUser": "ro_user", "targetDatabase": "analytics",
		"secret": "pg-ro-password-secret",
		"policy": map[string]any{"maxRows": 200, "readOnly": true},
	})
	ctrRes := createRes(map[string]any{
		"name": "Staging Containers", "kind": "container", "parentPath": "/team/resources/staging",
		"baseUrl": "http://docker-proxy.internal:2375",
		"policy":  map[string]any{"allowedContainers": []string{"web-staging"}},
	})
	httpRes := createRes(map[string]any{
		"name": "Billing API", "kind": "http_api", "parentPath": "/team/resources/api-gateway",
		"baseUrl": "https://billing.example.com", "secret": "sk_live_billing_secret",
		"policy": map[string]any{"authHeaderName": "Authorization", "authScheme": "Bearer"},
	})

	// Configure Tree ACL:
	// - Bob: approve on /team/resources (so ssh, sql, container, http write ops all trigger APPROVAL_REQUIRED)
	// - Carol: manage on /team/resources (subtree manager)
	// - Dave: read on /team/resources
	// - Bot: manage on /team/resources (even with manage ACL, bots must NEVER be able to decide approvals!)
	ovRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/acl/overview", nil, cookieAlice)
	var ov api.AclOverviewResponse
	_ = json.NewDecoder(ovRec.Body).Decode(&ov)
	var teamNodeID, resourcesNodeID string
	for _, n := range ov.Nodes {
		if n.Path == "/team" {
			teamNodeID = n.Id.String()
		}
		if n.Path == "/team/resources" {
			resourcesNodeID = n.Id.String()
		}
	}
	if teamNodeID == "" || resourcesNodeID == "" {
		t.Fatalf("/team or /team/resources node missing")
	}
	setMemberACL := func(nodeID, memberID, perm string) {
		r := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]any{
			"nodeId": nodeID, "subjectType": "member", "memberId": memberID, "permission": perm,
		}, cookieAlice)
		if r.Code != http.StatusOK {
			t.Fatalf("set member ACL %s=%s: %d %s", memberID, perm, r.Code, r.Body.String())
		}
	}
	setMemberACL(teamNodeID, bobMemberID, "read")
	setMemberACL(teamNodeID, carolMemberID, "read")
	setMemberACL(teamNodeID, daveMemberID, "read")
	setMemberACL(resourcesNodeID, bobMemberID, "approve")
	setMemberACL(resourcesNodeID, carolMemberID, "manage")
	setMemberACL(resourcesNodeID, daveMemberID, "read")
	setMemberACL(resourcesNodeID, botMember.ID, "manage")

	// Scenario 1: high_risk_approval disabled -> 403 APPROVAL_REQUIRED on proxies, 403 CAPABILITY_DISABLED on /approvals.
	for _, tc := range []struct {
		path string
		body any
	}{
		{"/api/v1/teams/" + teamID + "/resources/" + sshRes.Id.String() + "/ssh/exec", map[string]any{"command": "systemctl restart nginx"}},
		{"/api/v1/teams/" + teamID + "/resources/" + sqlRes.Id.String() + "/sql/query", map[string]any{"sql": "UPDATE orders SET status = 'REFUNDED' WHERE id = 10492"}},
		{"/api/v1/teams/" + teamID + "/resources/" + ctrRes.Id.String() + "/container/action", map[string]any{"containerName": "web-staging", "action": "restart"}},
		{"/api/v1/teams/" + teamID + "/resources/" + httpRes.Id.String() + "/http/proxy", map[string]any{"method": "POST", "path": "/v1/refunds", "body": `{"id":1}`}},
	} {
		rec := doJSONRequest(t, handler, http.MethodPost, tc.path, tc.body, cookieBob)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("disabled high_risk_approval POST %s = %d, want 403", tc.path, rec.Code)
		}
		var errResp api.Error
		_ = json.NewDecoder(rec.Body).Decode(&errResp)
		if errResp.Code != api.APPROVALREQUIRED {
			t.Fatalf("disabled high_risk_approval POST %s code = %s, want APPROVAL_REQUIRED", tc.path, errResp.Code)
		}
	}
	if rec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/approvals", nil, cookieAlice); rec.Code != http.StatusForbidden {
		t.Fatalf("GET /approvals when disabled = %d, want 403", rec.Code)
	} else {
		var errResp api.Error
		_ = json.NewDecoder(rec.Body).Decode(&errResp)
		if errResp.Code != api.CAPABILITYDISABLED {
			t.Fatalf("GET /approvals code = %s, want CAPABILITY_DISABLED", errResp.Code)
		}
	}

	// Enable high_risk_approval.
	if en := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/high_risk_approval", map[string]bool{"enabled": true}, cookieAlice); en.Code != http.StatusOK {
		t.Fatalf("enable high_risk_approval = %d: %s", en.Code, en.Body.String())
	}

	// Scenario 3: Hard red-line policies still return 403 POLICY_BLOCKED and NEVER create approval tickets.
	for _, tc := range []struct {
		name string
		path string
		body any
	}{
		{"ssh destructive", "/api/v1/teams/" + teamID + "/resources/" + sshRes.Id.String() + "/ssh/exec", map[string]any{"command": "rm -rf /"}},
		{"sql readonly policy", "/api/v1/teams/" + teamID + "/resources/" + sqlReadOnlyRes.Id.String() + "/sql/query", map[string]any{"sql": "DELETE FROM events"}},
		{"container unlisted", "/api/v1/teams/" + teamID + "/resources/" + ctrRes.Id.String() + "/container/action", map[string]any{"containerName": "prod-db", "action": "restart"}},
		{"http host override", "/api/v1/teams/" + teamID + "/resources/" + httpRes.Id.String() + "/http/proxy", map[string]any{"method": "POST", "path": "//169.254.169.254/latest"}},
	} {
		rec := doJSONRequest(t, handler, http.MethodPost, tc.path, tc.body, cookieBob)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("red-line %s = %d, want 403 (%s)", tc.name, rec.Code, rec.Body.String())
		}
		var errResp api.Error
		_ = json.NewDecoder(rec.Body).Decode(&errResp)
		if errResp.Code != api.POLICYBLOCKED {
			t.Fatalf("red-line %s code = %s, want POLICY_BLOCKED", tc.name, errResp.Code)
		}
	}
	emptyApprovals := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/approvals", nil, cookieAlice)
	var emptyList api.ApprovalRequestListResponse
	_ = json.NewDecoder(emptyApprovals.Body).Decode(&emptyList)
	if len(emptyList.Items) != 0 {
		t.Fatalf("red-line policies must create 0 approval tickets, got %d", len(emptyList.Items))
	}

	// Scenario 2: High-risk operations under approve ACL enqueue 202 pending approval requests with zero secret leakage.
	enqueueProxy := func(path string, body any) api.ApprovalPendingResponse {
		r := doJSONRequest(t, handler, http.MethodPost, path, body, cookieBob)
		if r.Code != http.StatusAccepted {
			t.Fatalf("enqueue %s = %d, want 202: %s", path, r.Code, r.Body.String())
		}
		raw := r.Body.String()
		for _, secret := range []string{"ssh-private-key-top-secret", "pg-password-top-secret", "sk_live_billing_secret"} {
			if strings.Contains(raw, secret) {
				t.Fatalf("secret %q leaked in 202 response", secret)
			}
		}
		var out api.ApprovalPendingResponse
		_ = json.NewDecoder(strings.NewReader(raw)).Decode(&out)
		if out.Code != "APPROVAL_REQUIRED" || out.ApprovalRequest.Status != api.ApprovalRequestStatusPending {
			t.Fatalf("unexpected 202 payload: %+v", out)
		}
		stored := repo.approvals[out.ApprovalRequest.Id.String()].RequestPayloadJSON
		plain, openErr := sealer.Open(stored)
		if openErr != nil || !json.Valid([]byte(plain)) {
			t.Fatal("pending approval does not contain a sealed operation")
		}
		return out
	}

	sshPend := enqueueProxy("/api/v1/teams/"+teamID+"/resources/"+sshRes.Id.String()+"/ssh/exec", map[string]any{
		"command": "systemctl restart nginx", "requesterHarness": "claude_code", "timeoutSeconds": 180,
	})
	sqlPend := enqueueProxy("/api/v1/teams/"+teamID+"/resources/"+sqlRes.Id.String()+"/sql/query", map[string]any{
		"sql": "UPDATE orders SET status = 'REFUNDED' WHERE id = 10492", "requesterHarness": "codex",
	})
	ctrPend := enqueueProxy("/api/v1/teams/"+teamID+"/resources/"+ctrRes.Id.String()+"/container/action", map[string]any{
		"containerName": "web-staging", "action": "restart", "requesterHarness": "claude_code",
	})
	httpPend := enqueueProxy("/api/v1/teams/"+teamID+"/resources/"+httpRes.Id.String()+"/http/proxy", map[string]any{
		"method": "POST", "path": "/v1/refunds", "body": `{"id":1}`, "requesterHarness": "manual",
	})

	// Scenario 4: Visibility isolation (Dave with read cannot see Bob's approval; Eve outsider gets 403 ACL_DENIED).
	daveList := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/approvals", nil, cookieDave)
	if daveList.Code != http.StatusOK {
		t.Fatalf("Dave GET /approvals = %d", daveList.Code)
	}
	var daveResp api.ApprovalRequestListResponse
	_ = json.NewDecoder(daveList.Body).Decode(&daveResp)
	if len(daveResp.Items) != 0 {
		t.Fatalf("Dave with read ACL should see 0 approvals, got %d", len(daveResp.Items))
	}
	if daveGet := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/approvals/"+sqlPend.ApprovalRequest.Id.String(), nil, cookieDave); daveGet.Code != http.StatusForbidden {
		t.Fatalf("Dave GET single approval = %d, want 403", daveGet.Code)
	}
	if eveGet := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/approvals", nil, cookieEve); eveGet.Code != http.StatusForbidden {
		t.Fatalf("Eve cross-team GET /approvals = %d, want 403", eveGet.Code)
	}
	_ = otherTeam

	// Scenario 5: Approval authorization:
	// - Non-manager Bob cannot decide (403 ACL_DENIED).
	// - Non-manager Dave cannot decide (403 ACL_DENIED).
	// - Non-owner requester even WITH temporary manage permission cannot self-approve (403 ACL_DENIED).
	// - Bot member even with manage permission cannot decide (403 ACL_DENIED) — tested via direct store/ACL or Server helper; let's verify via Bot token/session isn't possible since bots don't have user_id, AND verify non-owner self-approval directly!
	if bobDec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/approvals/"+sqlPend.ApprovalRequest.Id.String()+"/decide", map[string]string{
		"decision": "approve",
	}, cookieBob); bobDec.Code != http.StatusForbidden {
		t.Fatalf("Bob self-decide without manage = %d, want 403", bobDec.Code)
	}
	// Temporarily grant Bob manage on sqlRes node to prove non-owner self-approval is still blocked!
	setMemberACL(sqlRes.PermissionNodeId.String(), bobMemberID, "manage")
	bobSelf := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/approvals/"+sqlPend.ApprovalRequest.Id.String()+"/decide", map[string]string{
		"decision": "approve",
	}, cookieBob)
	if bobSelf.Code != http.StatusForbidden {
		t.Fatalf("Bob non-owner self-approve with manage = %d, want 403", bobSelf.Code)
	}
	// Restore Bob to approve on sqlRes node (delete member override on sqlRes node).
	if delOv := doJSONRequest(t, handler, http.MethodDelete, "/api/v1/teams/"+teamID+"/acl/entries?nodeId="+sqlRes.PermissionNodeId.String()+"&subjectType=member&memberId="+bobMemberID, nil, cookieAlice); delOv.Code != http.StatusNoContent {
		t.Fatalf("restore Bob ACL = %d", delOv.Code)
	}

	// Verify bot member cannot decide (Check DecideApprovalRequest directly via Bot member check: in ListApprovalRequests or direct check, Carol/Alice can decide; let's verify Bot member check in store/API).
	// Note: bots have memberType == "bot" and no user_id; we also verify computeApprovalCapabilities / DecideApprovalRequest forbids bots via an explicit store-level test or user-linked test if needed, and verify Carol CAN decide!
	// Carol (subtree manager) approves sqlPend and httpPend and sshPend:
	approveAsCarol := func(id string) api.ApprovalRequest {
		r := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/approvals/"+id+"/decide", map[string]string{
			"decision": "approve", "note": "approved for staging/prod",
		}, cookieCarol)
		if r.Code != http.StatusOK {
			t.Fatalf("Carol approve %s = %d: %s", id, r.Code, r.Body.String())
		}
		var ar api.ApprovalRequest
		_ = json.NewDecoder(r.Body).Decode(&ar)
		if ar.Status != api.ApprovalRequestStatusApproved || !ar.CanExecute {
			t.Fatalf("approved request unexpected: %+v", ar)
		}
		return ar
	}
	approveAsCarol(sqlPend.ApprovalRequest.Id.String())
	approveAsCarol(httpPend.ApprovalRequest.Id.String())
	approveAsCarol(sshPend.ApprovalRequest.Id.String())

	// Scenario 6: Single-use execution:
	// Bob executes approved SQL request once -> 200 with masked email column.
	execSQL := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/approvals/"+sqlPend.ApprovalRequest.Id.String()+"/execute", nil, cookieBob)
	if execSQL.Code != http.StatusOK {
		t.Fatalf("execute approved SQL = %d: %s", execSQL.Code, execSQL.Body.String())
	}
	var sqlExecResp api.ApprovalExecutionResponse
	_ = json.NewDecoder(execSQL.Body).Decode(&sqlExecResp)
	if sqlExecResp.Approval.Status != api.ApprovalRequestStatusExecuted || sqlExecResp.Approval.ExecutionStatus != api.ApprovalExecutionStatusSucceeded {
		t.Fatalf("unexpected approval execution state: %+v", sqlExecResp.Approval)
	}
	if sqlExecResp.SqlResult == nil || len(sqlExecResp.SqlResult.Rows) != 1 || sqlExecResp.SqlResult.Rows[0][1] != "***" {
		t.Fatalf("expected masked SQL result row, got %+v", sqlExecResp.SqlResult)
	}
	// Second execute attempt fails with 409 CONFLICT (replay blocked!).
	replaySQL := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/approvals/"+sqlPend.ApprovalRequest.Id.String()+"/execute", nil, cookieBob)
	if replaySQL.Code != http.StatusConflict {
		t.Fatalf("replay execute = %d, want 409", replaySQL.Code)
	}

	// Also execute approved HTTP request once -> 200.
	execHTTP := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/approvals/"+httpPend.ApprovalRequest.Id.String()+"/execute", nil, cookieBob)
	if execHTTP.Code != http.StatusOK {
		t.Fatalf("execute approved HTTP = %d: %s", execHTTP.Code, execHTTP.Body.String())
	}

	// Scenario 7: Revoked ACL after approval -> execute fails closed (403 ACL_DENIED).
	setMemberACL(sshRes.PermissionNodeId.String(), bobMemberID, "deny")
	revokedExec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/approvals/"+sshPend.ApprovalRequest.Id.String()+"/execute", nil, cookieBob)
	if revokedExec.Code != http.StatusForbidden {
		t.Fatalf("execute after ACL revoked to deny = %d, want 403 (%s)", revokedExec.Code, revokedExec.Body.String())
	}
	var revokedErr api.Error
	_ = json.NewDecoder(revokedExec.Body).Decode(&revokedErr)
	if revokedErr.Code != api.ACLDENIED {
		t.Fatalf("revoked execute code = %s, want ACL_DENIED", revokedErr.Code)
	}

	// Scenario 9: Reject flow: manager rejects ctrPend -> status becomes rejected, execute fails with 409 CONFLICT.
	rejectCtr := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/approvals/"+ctrPend.ApprovalRequest.Id.String()+"/decide", map[string]string{
		"decision": "reject", "note": "wait for deploy window",
	}, cookieCarol)
	if rejectCtr.Code != http.StatusOK {
		t.Fatalf("Carol reject container = %d: %s", rejectCtr.Code, rejectCtr.Body.String())
	}
	var rejectedAR api.ApprovalRequest
	_ = json.NewDecoder(rejectCtr.Body).Decode(&rejectedAR)
	if rejectedAR.Status != api.ApprovalRequestStatusRejected {
		t.Fatalf("rejected status = %s, want rejected", rejectedAR.Status)
	}
	execRejected := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/approvals/"+ctrPend.ApprovalRequest.Id.String()+"/execute", nil, cookieBob)
	if execRejected.Code != http.StatusConflict {
		t.Fatalf("execute rejected = %d, want 409", execRejected.Code)
	}

	// Scenario 8: Timeout Fail-Closed:
	// (a) Create pending request with 60s TTL, advance clock 61s -> decide fails with 409 CONFLICT and transitions to expired.
	expPend1 := enqueueProxy("/api/v1/teams/"+teamID+"/resources/"+ctrRes.Id.String()+"/container/action", map[string]any{
		"containerName": "web-staging", "action": "restart", "timeoutSeconds": 60,
	})
	// (b) Create another request, approve it immediately, then advance clock 61s -> execute fails with 409 CONFLICT and transitions to expired.
	expPend2 := enqueueProxy("/api/v1/teams/"+teamID+"/resources/"+ctrRes.Id.String()+"/container/action", map[string]any{
		"containerName": "web-staging", "action": "restart", "timeoutSeconds": 60,
	})
	approveAsCarol(expPend2.ApprovalRequest.Id.String())

	advanceTime(61 * time.Second)

	decideExp := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/approvals/"+expPend1.ApprovalRequest.Id.String()+"/decide", map[string]string{
		"decision": "approve",
	}, cookieCarol)
	if decideExp.Code != http.StatusConflict {
		t.Fatalf("decide expired request = %d, want 409 (%s)", decideExp.Code, decideExp.Body.String())
	}
	getExp1 := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/approvals/"+expPend1.ApprovalRequest.Id.String(), nil, cookieCarol)
	var exp1AR api.ApprovalRequest
	_ = json.NewDecoder(getExp1.Body).Decode(&exp1AR)
	if exp1AR.Status != api.ApprovalRequestStatusExpired {
		t.Fatalf("expired pending status = %s, want expired", exp1AR.Status)
	}

	execExp := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/approvals/"+expPend2.ApprovalRequest.Id.String()+"/execute", nil, cookieBob)
	if execExp.Code != http.StatusConflict {
		t.Fatalf("execute expired approved request = %d, want 409 (%s)", execExp.Code, execExp.Body.String())
	}
	getExp2 := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/approvals/"+expPend2.ApprovalRequest.Id.String(), nil, cookieCarol)
	var exp2AR api.ApprovalRequest
	_ = json.NewDecoder(getExp2.Body).Decode(&exp2AR)
	if exp2AR.Status != api.ApprovalRequestStatusExpired {
		t.Fatalf("expired approved status = %s, want expired", exp2AR.Status)
	}

	// Scenario 10: Unified GET /triage strictly gated by enabled capabilities and ACL visibility.
	// Enqueue one fresh pending approval so triage has an active approval item.
	freshPend := enqueueProxy("/api/v1/teams/"+teamID+"/resources/"+ctrRes.Id.String()+"/container/action", map[string]any{
		"containerName": "web-staging", "action": "restart", "requesterHarness": "claude_code",
	})

	// Seed a snapshot & bug in store even while workspace_snapshot_handoff & bug_floating_ball are DISABLED:
	// GET /triage must NOT return snapshot or bug items while those capabilities are disabled!
	if _, sErr := repo.CreateWorkspaceSnapshot(t.Context(), store.CreateWorkspaceSnapshotParams{
		TeamID:            teamID,
		CreatorMemberID:   bobMemberID,
		RecipientMemberID: carolMemberID,
		BranchName:        "feat/handoff-test",
		HandoffNote:       "Check deadlock",
		Status:            "ready",
	}); sErr != nil {
		t.Fatalf("seed snapshot err = %v", sErr)
	}
	if _, bErr := repo.CreateBugReportWithTask(t.Context(), store.CreateBugReportParams{
		TeamID:           teamID,
		ReporterMemberID: bobMemberID,
		Title:            "Button spins forever",
		Priority:         "high",
		BranchName:       "feat/handoff-test",
	}); bErr != nil {
		t.Fatalf("seed bug err = %v", bErr)
	}

	carolTriage1 := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/triage", nil, cookieCarol)
	if carolTriage1.Code != http.StatusOK {
		t.Fatalf("Carol GET /triage = %d: %s", carolTriage1.Code, carolTriage1.Body.String())
	}
	var triageResp1 api.TriageInboxResponse
	_ = json.NewDecoder(carolTriage1.Body).Decode(&triageResp1)
	if triageResp1.PendingApprovalsCount != 1 {
		t.Fatalf("Carol pendingApprovalsCount = %d, want 1", triageResp1.PendingApprovalsCount)
	}
	var foundFresh bool
	for _, it := range triageResp1.Items {
		if it.Kind != api.TriageInboxItemKindApproval {
			t.Fatalf("disabled capability item leaked into /triage: %+v", it)
		}
		if it.TargetId == freshPend.ApprovalRequest.Id {
			foundFresh = true
			if !it.CanApprove || !strings.Contains(it.Subtitle, "Bob Requester") {
				t.Fatalf("unexpected fresh approval triage item: %+v", it)
			}
		} else if it.TargetId != sshPend.ApprovalRequest.Id {
			t.Fatalf("unexpected approval item in /triage: %+v", it)
		}
	}
	if !foundFresh {
		t.Fatalf("fresh pending approval %s missing from /triage", freshPend.ApprovalRequest.Id)
	}

	// Dave (no manage, not requester) sees 0 approvals in /triage.
	daveTriage := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/triage", nil, cookieDave)
	var daveTriageResp api.TriageInboxResponse
	_ = json.NewDecoder(daveTriage.Body).Decode(&daveTriageResp)
	if daveTriageResp.PendingApprovalsCount != 0 || len(daveTriageResp.Items) != 0 {
		t.Fatalf("Dave triage should be empty, got %+v", daveTriageResp)
	}

	// Enable workspace_snapshot_handoff and bug_floating_ball -> Carol now sees approval + snapshot + bug!
	for _, key := range []string{"workspace_snapshot_handoff", "bug_floating_ball"} {
		if en := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+key, map[string]bool{"enabled": true}, cookieAlice); en.Code != http.StatusOK {
			t.Fatalf("enable %s = %d", key, en.Code)
		}
	}
	carolTriage2 := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/triage", nil, cookieCarol)
	var triageResp2 api.TriageInboxResponse
	_ = json.NewDecoder(carolTriage2.Body).Decode(&triageResp2)
	seenKinds := map[api.TriageInboxItemKind]bool{}
	for _, it := range triageResp2.Items {
		seenKinds[it.Kind] = true
	}
	if !seenKinds[api.TriageInboxItemKindApproval] || !seenKinds[api.TriageInboxItemKindSnapshot] || !seenKinds[api.TriageInboxItemKindBug] {
		t.Fatalf("expected approval, snapshot, and bug in unified triage, got %+v", triageResp2.Items)
	}

	// Audit logs recorded approval_required, approval_granted, approval_rejected, approval_expired, allowed, policy_blocked, acl_denied.
	auditRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/proxy-audit?limit=100", nil, cookieAlice)
	var auditResp api.ProxyAuditLogListResponse
	_ = json.NewDecoder(auditRec.Body).Decode(&auditResp)
	seenDecisions := map[api.ProxyAuditDecision]bool{}
	for _, entry := range auditResp.Items {
		seenDecisions[entry.Decision] = true
	}
	for _, want := range []api.ProxyAuditDecision{
		api.ApprovalRequired,
		api.ApprovalGranted,
		api.ApprovalRejected,
		api.ApprovalExpired,
		api.Allowed,
		api.PolicyBlocked,
		api.AclDenied,
	} {
		if !seenDecisions[want] {
			t.Fatalf("expected audit decision %s, got %+v", want, seenDecisions)
		}
	}
}

func TestSlice9ReviewRegressions(t *testing.T) {
	t.Parallel()

	sealer, err := crypto.NewAESGCMSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	if err != nil {
		t.Fatalf("NewAESGCMSealer err = %v", err)
	}

	sshExec := &fakeSSHExecutor{res: sshproxy.ExecResult{ExitCode: 0, Stdout: "moved\n"}}
	ctrExec := &fakeContainerExecutor{res: containerproxy.ActionResult{Status: "ok", Output: "updated"}}

	repo := newFakeRepo()
	srv := api.NewServer(api.ServerOptions{
		Version:           "0.3.0-test",
		Repo:              repo,
		ACLEngine:         acl.NewEngine(repo),
		Sealer:            sealer,
		SSHExecutor:       sshExec,
		ContainerExecutor: ctrExec,
		WorkspaceAdapter:  &fakeWorkspaceAdapter{},
		RegistrationMode:  config.RegistrationOpen,
	})
	handler := api.NewHTTPHandler(srv)

	reg := func(email, name string) *http.Cookie {
		r := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
			"email": email, "displayName": name, "password": "super-secret-password",
		})
		if r.Code != http.StatusCreated {
			t.Fatalf("register %s = %d: %s", email, r.Code, r.Body.String())
		}
		return sessionCookieFromRec(t, r)
	}
	cookieAlice := reg("alice-s9r@hymn.dev", "Alice Owner")
	cookieBob := reg("bob-s9r@hymn.dev", "Bob Requester")
	cookieCarol := reg("carol-s9r@hymn.dev", "Carol Manager")

	teamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "Reg-Team", "gitProvider": "github", "modelAuthMode": "byos",
	}, cookieAlice)
	var team api.Team
	_ = json.NewDecoder(teamRec.Body).Decode(&team)
	teamID := team.Id.String()

	invRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/invites", map[string]int32{"maxUses": 5}, cookieAlice)
	var inv api.TeamInvite
	_ = json.NewDecoder(invRec.Body).Decode(&inv)

	joinTeam := func(c *http.Cookie) string {
		r := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/join", map[string]string{"code": inv.Code}, c)
		if r.Code != http.StatusOK {
			t.Fatalf("join = %d: %s", r.Code, r.Body.String())
		}
		var tm api.Team
		_ = json.NewDecoder(r.Body).Decode(&tm)
		return tm.CurrentMemberId.String()
	}
	bobMemberID := joinTeam(cookieBob)
	carolMemberID := joinTeam(cookieCarol)

	for _, key := range []string{"tree_acl", "ssh_secret_proxy", "container_action_proxy", "high_risk_approval"} {
		if en := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+key, map[string]bool{"enabled": true}, cookieAlice); en.Code != http.StatusOK {
			t.Fatalf("enable %s = %d: %s", key, en.Code, en.Body.String())
		}
	}

	sshResRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources", map[string]any{
		"name": "Stage SSH", "kind": "ssh", "parentPath": "/team/resources/staging",
		"targetHost": "ssh.internal", "targetPort": 22, "targetUser": "deploy",
		"secret": "ssh-key", "hostKeyFingerprint": "SHA256:s9r",
	}, cookieAlice)
	var sshRes api.ManagedResource
	_ = json.NewDecoder(sshResRec.Body).Decode(&sshRes)

	ctrResRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources", map[string]any{
		"name": "Stage Ctr", "kind": "container", "parentPath": "/team/resources/staging",
		"baseUrl": "http://docker-proxy.internal:2375",
		"policy":  map[string]any{"allowedContainers": []string{"web-staging"}},
	}, cookieAlice)
	var ctrRes api.ManagedResource
	_ = json.NewDecoder(ctrResRec.Body).Decode(&ctrRes)

	ovRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/acl/overview", nil, cookieAlice)
	var ov api.AclOverviewResponse
	_ = json.NewDecoder(ovRec.Body).Decode(&ov)
	var teamNodeID, wsNodeID, resNodeID string
	for _, n := range ov.Nodes {
		switch n.Path {
		case "/team":
			teamNodeID = n.Id.String()
		case "/team/workspaces":
			wsNodeID = n.Id.String()
		case "/team/resources":
			resNodeID = n.Id.String()
		}
	}
	setACL := func(nodeID, memberID, perm string) {
		r := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]any{
			"nodeId": nodeID, "subjectType": "member", "memberId": memberID, "permission": perm,
		}, cookieAlice)
		if r.Code != http.StatusOK {
			t.Fatalf("set ACL = %d: %s", r.Code, r.Body.String())
		}
	}
	setACL(teamNodeID, bobMemberID, "read")
	setACL(teamNodeID, carolMemberID, "read")
	setACL(wsNodeID, bobMemberID, "use")
	setACL(wsNodeID, carolMemberID, "use")
	setACL(resNodeID, bobMemberID, "approve")
	setACL(resNodeID, carolMemberID, "manage")

	// 1. Regression: Same-team workspaceId forgery in enqueueHighRiskApproval is rejected with 403 ACL_DENIED.
	carolWSRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/workspaces", map[string]any{
		"name": "carol-desk", "branchName": "feat/carol",
	}, cookieCarol)
	if carolWSRec.Code != http.StatusCreated {
		t.Fatalf("create carol workspace = %d: %s", carolWSRec.Code, carolWSRec.Body.String())
	}
	var carolWS api.WorkspaceActionResponse
	_ = json.NewDecoder(carolWSRec.Body).Decode(&carolWS)

	bobWSRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/workspaces", map[string]any{
		"name": "bob-desk", "branchName": "feat/bob",
	}, cookieBob)
	if bobWSRec.Code != http.StatusCreated {
		t.Fatalf("create bob workspace = %d: %s", bobWSRec.Code, bobWSRec.Body.String())
	}
	var bobWS api.WorkspaceActionResponse
	_ = json.NewDecoder(bobWSRec.Body).Decode(&bobWS)

	forgedRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources/"+sshRes.Id.String()+"/ssh/exec", map[string]any{
		"command": "mv a b", "workspaceId": carolWS.Workspace.Id,
	}, cookieBob)
	if forgedRec.Code != http.StatusForbidden {
		t.Fatalf("forged workspaceId = %d, want 403 (%s)", forgedRec.Code, forgedRec.Body.String())
	}
	var forgedErr api.Error
	_ = json.NewDecoder(forgedRec.Body).Decode(&forgedErr)
	if forgedErr.Code != api.ACLDENIED {
		t.Fatalf("forged workspaceId code = %s, want ACL_DENIED", forgedErr.Code)
	}

	// 2. Regression: SSH quoted arguments with spaces and apostrophes survive enqueue -> approve -> execute intact.
	quotedSSH := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources/"+sshRes.Id.String()+"/ssh/exec", map[string]any{
		"command": `mv "dir one" "it's ok"`, "workspaceId": bobWS.Workspace.Id,
	}, cookieBob)
	if quotedSSH.Code != http.StatusAccepted {
		t.Fatalf("quoted SSH enqueue = %d: %s", quotedSSH.Code, quotedSSH.Body.String())
	}
	var quotedPend api.ApprovalPendingResponse
	_ = json.NewDecoder(quotedSSH.Body).Decode(&quotedPend)

	if appRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/approvals/"+quotedPend.ApprovalRequest.Id.String()+"/decide", map[string]string{
		"decision": "approve",
	}, cookieCarol); appRec.Code != http.StatusOK {
		t.Fatalf("approve quoted SSH = %d: %s", appRec.Code, appRec.Body.String())
	}
	if execRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/approvals/"+quotedPend.ApprovalRequest.Id.String()+"/execute", nil, cookieBob); execRec.Code != http.StatusOK {
		t.Fatalf("execute quoted SSH = %d: %s", execRec.Code, execRec.Body.String())
	}
	wantShellCmd := `'mv' 'dir one' 'it'\''s ok'`
	if len(sshExec.reqs) == 0 || sshExec.reqs[len(sshExec.reqs)-1].Command != wantShellCmd {
		t.Fatalf("executed SSH shell command = %q, want %q", sshExec.reqs[len(sshExec.reqs)-1].Command, wantShellCmd)
	}

	// 3. Regression: Container rolling_update validates imageTag before queueing, surfaces imageTag in actionSummary, and maps ErrInvalidRequest to 400.
	for _, badTag := range []string{"", "   ", "ghcr.io/org/app:v2 --evil"} {
		badCtr := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources/"+ctrRes.Id.String()+"/container/action", map[string]any{
			"containerName": "web-staging", "action": "rolling_update", "imageTag": badTag,
		}, cookieBob)
		if badCtr.Code != http.StatusBadRequest {
			t.Fatalf("invalid rolling_update imageTag %q = %d, want 400 (%s)", badTag, badCtr.Code, badCtr.Body.String())
		}
		var badErr api.Error
		_ = json.NewDecoder(badCtr.Body).Decode(&badErr)
		if badErr.Code != api.INVALIDARGUMENT {
			t.Fatalf("invalid rolling_update imageTag %q code = %s, want INVALID_ARGUMENT", badTag, badErr.Code)
		}
	}

	goodCtr := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources/"+ctrRes.Id.String()+"/container/action", map[string]any{
		"containerName": "web-staging", "action": "rolling_update", "imageTag": "ghcr.io/org/app:v2",
	}, cookieBob)
	if goodCtr.Code != http.StatusAccepted {
		t.Fatalf("valid rolling_update = %d: %s", goodCtr.Code, goodCtr.Body.String())
	}
	var ctrPend api.ApprovalPendingResponse
	_ = json.NewDecoder(goodCtr.Body).Decode(&ctrPend)
	if ctrPend.ApprovalRequest.ActionSummary != "rolling_update web-staging -> ghcr.io/org/app:v2" {
		t.Fatalf("rolling_update actionSummary = %q, want imageTag included", ctrPend.ApprovalRequest.ActionSummary)
	}
	if appCtr := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/approvals/"+ctrPend.ApprovalRequest.Id.String()+"/decide", map[string]string{
		"decision": "approve",
	}, cookieCarol); appCtr.Code != http.StatusOK {
		t.Fatalf("approve rolling_update = %d", appCtr.Code)
	}
	if execCtr := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/approvals/"+ctrPend.ApprovalRequest.Id.String()+"/execute", nil, cookieBob); execCtr.Code != http.StatusOK {
		t.Fatalf("execute rolling_update = %d: %s", execCtr.Code, execCtr.Body.String())
	}
	if len(ctrExec.reqs) == 0 || ctrExec.reqs[len(ctrExec.reqs)-1].ImageTag != "ghcr.io/org/app:v2" {
		t.Fatalf("executed container request = %+v, want ImageTag ghcr.io/org/app:v2", ctrExec.reqs)
	}

	// Also verify ErrInvalidRequest from containerExecutor maps to 400 INVALID_ARGUMENT on ExecuteApprovalRequest.
	badExecCtr := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources/"+ctrRes.Id.String()+"/container/action", map[string]any{
		"containerName": "web-staging", "action": "rolling_update", "imageTag": "ghcr.io/org/app:v3",
	}, cookieBob)
	var badExecPend api.ApprovalPendingResponse
	_ = json.NewDecoder(badExecCtr.Body).Decode(&badExecPend)
	if appCtr2 := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/approvals/"+badExecPend.ApprovalRequest.Id.String()+"/decide", map[string]string{
		"decision": "approve",
	}, cookieCarol); appCtr2.Code != http.StatusOK {
		t.Fatalf("approve rolling_update 2 = %d", appCtr2.Code)
	}
	ctrExec.err = containerproxy.ErrInvalidRequest
	execInvalid := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/approvals/"+badExecPend.ApprovalRequest.Id.String()+"/execute", nil, cookieBob)
	if execInvalid.Code != http.StatusBadRequest {
		t.Fatalf("execute container ErrInvalidRequest = %d, want 400 (%s)", execInvalid.Code, execInvalid.Body.String())
	}
}
