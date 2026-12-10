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
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/containerproxy"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/httpproxy"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/sqlproxy"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/sshproxy"
)

type fakeSSHExecutor struct {
	reqs []sshproxy.ExecRequest
	res  sshproxy.ExecResult
	err  error
}

func (f *fakeSSHExecutor) Exec(_ context.Context, req sshproxy.ExecRequest) (sshproxy.ExecResult, error) {
	f.reqs = append(f.reqs, req)
	if f.err != nil {
		return sshproxy.ExecResult{}, f.err
	}
	return f.res, nil
}

type fakeSQLExecutor struct {
	reqs []sqlproxy.QueryRequest
	res  sqlproxy.QueryResult
	err  error
}

func (f *fakeSQLExecutor) Query(_ context.Context, req sqlproxy.QueryRequest) (sqlproxy.QueryResult, error) {
	f.reqs = append(f.reqs, req)
	if f.err != nil {
		return sqlproxy.QueryResult{}, f.err
	}
	return f.res, nil
}

type fakeContainerExecutor struct {
	reqs []containerproxy.ActionRequest
	res  containerproxy.ActionResult
	err  error
}

func (f *fakeContainerExecutor) Execute(_ context.Context, req containerproxy.ActionRequest) (containerproxy.ActionResult, error) {
	f.reqs = append(f.reqs, req)
	if f.err != nil {
		return containerproxy.ActionResult{}, f.err
	}
	return f.res, nil
}

type fakeHTTPProxyExecutor struct {
	reqs []httpproxy.Request
	res  httpproxy.Response
	err  error
}

func (f *fakeHTTPProxyExecutor) Do(_ context.Context, req httpproxy.Request) (httpproxy.Response, error) {
	f.reqs = append(f.reqs, req)
	if f.err != nil {
		return httpproxy.Response{}, f.err
	}
	return f.res, nil
}

type fakeLocalLLMProber struct {
	models []string
	err    error
	calls  int
}

func (f *fakeLocalLLMProber) CheckHealth(_ context.Context, _, _, _ string) ([]string, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.models, nil
}

type failingGateway struct{}

func (g *failingGateway) CheckHealth(_ context.Context, _ string) error {
	return modelauth.ErrGatewayUnavailable
}

func (g *failingGateway) IssueVirtualKey(_ context.Context, _ string, _ modelauth.VirtualKeyRequest) (modelauth.VirtualKeyGrant, error) {
	return modelauth.VirtualKeyGrant{}, modelauth.ErrGatewayUnavailable
}

func TestSlice5ZeroSecretProxiesBudgetAndLocalLLM(t *testing.T) {
	t.Parallel()

	sealer, err := crypto.NewAESGCMSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	if err != nil {
		t.Fatalf("NewAESGCMSealer err = %v", err)
	}

	sshExec := &fakeSSHExecutor{res: sshproxy.ExecResult{ExitCode: 0, Stdout: "up 42 days\n"}}
	sqlExec := &fakeSQLExecutor{res: sqlproxy.QueryResult{
		Columns: []string{"id", "email", "user_phone", "password_hash", "api_key"},
		Rows: [][]any{
			{int64(1), "alice@hymn.dev", "13800138000", "hash-xyz", "sk-live-secret"},
		},
	}}
	ctrExec := &fakeContainerExecutor{res: containerproxy.ActionResult{Status: "ok", Output: "healthy"}}
	httpExec := &fakeHTTPProxyExecutor{res: httpproxy.Response{
		StatusCode: 200,
		Headers:    map[string]string{"X-Request-Id": "req-1"},
		Body:       `{"status":"ok"}`,
	}}
	prober := &fakeLocalLLMProber{models: []string{"qwen2.5-coder:14b"}}
	wsAd := &fakeWorkspaceAdapter{}
	gw := &failingGateway{}

	repo := newFakeRepo()
	srv := api.NewServer(api.ServerOptions{
		Version:           "0.2.0-test",
		Repo:              repo,
		ACLEngine:         acl.NewEngine(repo),
		Sealer:            sealer,
		GatewayAdapter:    gw,
		HarnessAdapter:    harness.NewT3CodeAdapter(gw, "http://litellm:4000"),
		WorkspaceAdapter:  wsAd,
		SSHExecutor:       sshExec,
		SQLExecutor:       sqlExec,
		ContainerExecutor: ctrExec,
		HTTPProxyExecutor: httpExec,
		LocalLLMProber:    prober,
		RegistrationMode:  config.RegistrationOpen,
	})
	handler := api.NewHTTPHandler(srv)

	// 1. Capabilities catalog reports 16 shipped capabilities (10 v0.1 + 2 Slice 4 + 4 Slice 5) with Slice 5 default off.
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
			case api.CapabilityKeySshSecretProxy, api.CapabilityKeySqlSecretProxy, api.CapabilityKeyContainerActionProxy, api.CapabilityKeyLocalLlm:
				if item.DefaultEnabled {
					t.Fatalf("Slice 5 capability %s must have DefaultEnabled=false", item.Key)
				}
			}
		}
	}
	if len(shippedKeys) < 16 || !slices.Contains(shippedKeys, "ssh_secret_proxy") || !slices.Contains(shippedKeys, "sql_secret_proxy") || !slices.Contains(shippedKeys, "container_action_proxy") || !slices.Contains(shippedKeys, "local_llm") {
		t.Fatalf("shippedKeys = %v, want >= 16 including Slice 5 capabilities", shippedKeys)
	}

	// 2. Register Owner (Alice) and Member (Bob), create team, Bob joins.
	regA := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "alice-s5@hymn.dev", "displayName": "Alice Owner", "password": "super-secret-password",
	})
	cookieA := sessionCookieFromRec(t, regA)

	regB := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "bob-s5@hymn.dev", "displayName": "Bob Dev", "password": "super-secret-password",
	})
	cookieB := sessionCookieFromRec(t, regB)

	teamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "ZeroSecret-Team", "gitProvider": "github", "modelAuthMode": "litellm_gateway", "byosAccountSharing": "strict_personal",
	}, cookieA)
	var team api.Team
	_ = json.NewDecoder(teamRec.Body).Decode(&team)
	teamID := team.Id.String()

	invRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/invites", map[string]int32{"maxUses": 3}, cookieA)
	var inv api.TeamInvite
	_ = json.NewDecoder(invRec.Body).Decode(&inv)
	joinRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/join", map[string]string{"code": inv.Code}, cookieB)
	var bobTeam api.Team
	_ = json.NewDecoder(joinRec.Body).Decode(&bobTeam)
	bobMemberID := bobTeam.CurrentMemberId.String()

	// 3. Day-0 capability gates on managed resource creation (ssh, sql, container require their proxy capabilities; http_api uses default-on model_auth_core).
	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{"ssh", map[string]any{"name": "Day0 SSH", "kind": "ssh", "targetHost": "bastion.internal"}},
		{"sql", map[string]any{"name": "Day0 SQL", "kind": "sql", "targetHost": "pg.internal"}},
		{"container", map[string]any{"name": "Day0 Ctr", "kind": "container", "baseUrl": "http://docker.internal:2375"}},
	} {
		rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources", tc.body, cookieA)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("Day-0 create %s resource = %d, want 403", tc.name, rec.Code)
		}
		var errResp api.Error
		_ = json.NewDecoder(rec.Body).Decode(&errResp)
		if errResp.Code != api.CAPABILITYDISABLED {
			t.Fatalf("Day-0 create %s resource code = %s, want CAPABILITY_DISABLED", tc.name, errResp.Code)
		}
	}
	// Day-0 Local LLM returns 403 CAPABILITY_DISABLED before enabling.
	if rec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/local-llm", nil, cookieA); rec.Code != http.StatusForbidden {
		t.Fatalf("Day-0 GET /local-llm = %d, want 403", rec.Code)
	}

	// Enable tree_acl + Slice 5 capabilities to register resources.
	for _, key := range []string{"tree_acl", "ssh_secret_proxy", "sql_secret_proxy", "container_action_proxy", "local_llm"} {
		enRec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+key, map[string]bool{"enabled": true}, cookieA)
		if enRec.Code != http.StatusOK {
			t.Fatalf("enable %s = %d: %s", key, enRec.Code, enRec.Body.String())
		}
	}

	// Register SSH, SQL, Container, HTTP API resources; verify secret sealing and SSRF protection.
	ssrfHTTP := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources", map[string]any{
		"name": "Bad Metadata API", "kind": "http_api", "baseUrl": "http://169.254.169.254",
	}, cookieA)
	if ssrfHTTP.Code != http.StatusBadRequest {
		t.Fatalf("SSRF http_api create = %d, want 400", ssrfHTTP.Code)
	}

	sshResRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources", map[string]any{
		"name": "Staging Bastion", "kind": "ssh", "parentPath": "/team/resources/staging",
		"targetHost": "bastion.internal", "targetPort": 22, "targetUser": "deploy",
		"secret": "ssh-private-key-secret-material", "hostKeyFingerprint": "SHA256:abc123",
	}, cookieA)
	if sshResRec.Code != http.StatusCreated {
		t.Fatalf("create ssh resource = %d: %s", sshResRec.Code, sshResRec.Body.String())
	}
	if strings.Contains(sshResRec.Body.String(), "ssh-private-key-secret-material") {
		t.Fatalf("plaintext SSH secret leaked in create response")
	}
	var sshRes api.ManagedResource
	_ = json.NewDecoder(sshResRec.Body).Decode(&sshRes)
	if !sshRes.HasSecret || sshRes.PermissionNodePath != "/team/resources/staging/staging-bastion" {
		t.Fatalf("unexpected ssh resource: %+v", sshRes)
	}

	sqlResRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources", map[string]any{
		"name": "Prod Orders DB", "kind": "sql", "parentPath": "/team/resources/prod",
		"targetHost": "pg-prod.internal", "targetPort": 5432, "targetUser": "ro_user", "targetDatabase": "orders",
		"secret": "pg-prod-password-secret",
		"policy": map[string]any{"maxRows": 200, "maskedColumns": []string{"email"}},
	}, cookieA)
	if sqlResRec.Code != http.StatusCreated {
		t.Fatalf("create sql resource = %d: %s", sqlResRec.Code, sqlResRec.Body.String())
	}
	var sqlRes api.ManagedResource
	_ = json.NewDecoder(sqlResRec.Body).Decode(&sqlRes)

	ctrResRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources", map[string]any{
		"name": "Staging Containers", "kind": "container", "parentPath": "/team/resources/staging",
		"baseUrl": "http://docker-proxy.internal:2375",
		"policy":  map[string]any{"allowedContainers": []string{"web-staging", "worker-staging"}},
	}, cookieA)
	if ctrResRec.Code != http.StatusCreated {
		t.Fatalf("create container resource = %d: %s", ctrResRec.Code, ctrResRec.Body.String())
	}
	var ctrRes api.ManagedResource
	_ = json.NewDecoder(ctrResRec.Body).Decode(&ctrRes)

	httpResRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources", map[string]any{
		"name": "Stripe Billing API", "kind": "http_api", "parentPath": "/team/resources/api-gateway",
		"baseUrl": "https://api.stripe.example.com", "secret": "sk_live_upstream_secret",
		"policy": map[string]any{"authHeaderName": "Authorization", "authScheme": "Bearer"},
	}, cookieA)
	if httpResRec.Code != http.StatusCreated {
		t.Fatalf("create http_api resource = %d: %s", httpResRec.Code, httpResRec.Body.String())
	}
	var httpRes api.ManagedResource
	_ = json.NewDecoder(httpResRec.Body).Decode(&httpRes)

	// 4. Capability gates when disabled: execution and PATCH/DELETE return 403 CAPABILITY_DISABLED.
	for _, key := range []string{"ssh_secret_proxy", "sql_secret_proxy", "container_action_proxy"} {
		disRec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+key, map[string]bool{"enabled": false}, cookieA)
		if disRec.Code != http.StatusOK {
			t.Fatalf("disable %s = %d", key, disRec.Code)
		}
	}
	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/api/v1/teams/" + teamID + "/resources/" + sshRes.Id.String() + "/ssh/exec", map[string]string{"command": "uptime"}},
		{http.MethodPatch, "/api/v1/teams/" + teamID + "/resources/" + sshRes.Id.String(), map[string]string{"name": "Renamed"}},
		{http.MethodDelete, "/api/v1/teams/" + teamID + "/resources/" + sshRes.Id.String(), nil},
		{http.MethodPost, "/api/v1/teams/" + teamID + "/resources/" + sqlRes.Id.String() + "/sql/query", map[string]string{"sql": "SELECT 1"}},
		{http.MethodPost, "/api/v1/teams/" + teamID + "/resources/" + ctrRes.Id.String() + "/container/action", map[string]string{"containerName": "web-staging", "action": "logs"}},
	} {
		rec := doJSONRequest(t, handler, tc.method, tc.path, tc.body, cookieA)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("Disabled %s %s = %d, want 403", tc.method, tc.path, rec.Code)
		}
		var errResp api.Error
		_ = json.NewDecoder(rec.Body).Decode(&errResp)
		if errResp.Code != api.CAPABILITYDISABLED {
			t.Fatalf("Disabled %s %s code = %s, want CAPABILITY_DISABLED", tc.method, tc.path, errResp.Code)
		}
	}

	// Re-enable proxy capabilities for active execution tests.
	for _, key := range []string{"ssh_secret_proxy", "sql_secret_proxy", "container_action_proxy"} {
		enRec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+key, map[string]bool{"enabled": true}, cookieA)
		if enRec.Code != http.StatusOK {
			t.Fatalf("re-enable %s = %d: %s", key, enRec.Code, enRec.Body.String())
		}
	}

	// Give Bob the Lead role (prod=approve, staging=use, api-gateway=use).
	ovRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/acl/overview", nil, cookieA)
	var ov api.AclOverviewResponse
	_ = json.NewDecoder(ovRec.Body).Decode(&ov)
	var leadRoleID string
	for _, r := range ov.Roles {
		if r.Name == "Lead" {
			leadRoleID = r.Id.String()
		}
	}
	bindRec := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/members/"+bobMemberID+"/roles", map[string][]string{
		"roleIds": {leadRoleID},
	}, cookieA)
	if bindRec.Code != http.StatusOK {
		t.Fatalf("bind Lead role = %d", bindRec.Code)
	}

	// 5. Test SSH proxy: read allowed (POSIX single-quoted to executor), chaining and backslash-split subshell blocked (POLICY_BLOCKED).
	sshOK := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources/"+sshRes.Id.String()+"/ssh/exec", map[string]string{
		"command": "uptime",
	}, cookieB)
	if sshOK.Code != http.StatusOK {
		t.Fatalf("SSH uptime = %d: %s", sshOK.Code, sshOK.Body.String())
	}
	if len(sshExec.reqs) == 0 || sshExec.reqs[0].Command != "'uptime'" {
		t.Fatalf("expected POSIX single-quoted command to SSH executor, got %+v", sshExec.reqs)
	}
	for _, badCmd := range []string{"uptime; cat /etc/shadow", `ls $\(id)`, `ls $HOME`} {
		sshChain := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources/"+sshRes.Id.String()+"/ssh/exec", map[string]string{
			"command": badCmd,
		}, cookieB)
		if sshChain.Code != http.StatusForbidden {
			t.Fatalf("SSH blocked cmd %q = %d, want 403", badCmd, sshChain.Code)
		}
		var chainErr api.Error
		_ = json.NewDecoder(sshChain.Body).Decode(&chainErr)
		if chainErr.Code != api.POLICYBLOCKED {
			t.Fatalf("SSH blocked cmd %q code = %s, want POLICY_BLOCKED", badCmd, chainErr.Code)
		}
	}

	// 6. Test SQL proxy: Lead on /team/resources/prod has approve -> SELECT allowed (ActionView) with LIMIT 200 & masking; UPDATE returns APPROVAL_REQUIRED.
	sqlSelect := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources/"+sqlRes.Id.String()+"/sql/query", map[string]string{
		"sql": "SELECT id, email, user_phone, password_hash, api_key FROM users",
	}, cookieB)
	if sqlSelect.Code != http.StatusOK {
		t.Fatalf("SQL select = %d: %s", sqlSelect.Code, sqlSelect.Body.String())
	}
	var sqlOut api.SQLProxyQueryResponse
	_ = json.NewDecoder(sqlSelect.Body).Decode(&sqlOut)
	if !strings.Contains(sqlOut.RewrittenSql, "LIMIT 200") {
		t.Fatalf("RewrittenSql = %q, want LIMIT 200", sqlOut.RewrittenSql)
	}
	if !slices.Contains(sqlOut.MaskedColumns, "email") || !slices.Contains(sqlOut.MaskedColumns, "password_hash") {
		t.Fatalf("MaskedColumns = %v, want email and password_hash", sqlOut.MaskedColumns)
	}
	if sqlOut.Rows[0][1] != "***" || sqlOut.Rows[0][2] != "***" || sqlOut.Rows[0][3] != "***" || sqlOut.Rows[0][4] != "***" {
		t.Fatalf("sensitive values were not masked: %+v", sqlOut.Rows[0])
	}

	sqlWrite := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources/"+sqlRes.Id.String()+"/sql/query", map[string]string{
		"sql": "WITH d AS (DELETE FROM orders RETURNING *) SELECT * FROM d",
	}, cookieB)
	if sqlWrite.Code != http.StatusForbidden {
		t.Fatalf("writable CTE as approve user = %d, want 403", sqlWrite.Code)
	}
	var sqlWriteErr api.Error
	_ = json.NewDecoder(sqlWrite.Body).Decode(&sqlWriteErr)
	if sqlWriteErr.Code != api.APPROVALREQUIRED {
		t.Fatalf("writable CTE err code = %s, want APPROVAL_REQUIRED", sqlWriteErr.Code)
	}

	// 7. Test Container proxy: allowed container works, unlisted container returns POLICY_BLOCKED.
	ctrOK := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources/"+ctrRes.Id.String()+"/container/action", map[string]any{
		"containerName": "web-staging", "action": "inspect_health",
	}, cookieB)
	if ctrOK.Code != http.StatusOK {
		t.Fatalf("container inspect_health = %d: %s", ctrOK.Code, ctrOK.Body.String())
	}
	ctrBlocked := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources/"+ctrRes.Id.String()+"/container/action", map[string]any{
		"containerName": "prod-db", "action": "restart",
	}, cookieB)
	if ctrBlocked.Code != http.StatusForbidden {
		t.Fatalf("unlisted container = %d, want 403", ctrBlocked.Code)
	}

	// 8. Test HTTP API proxy: GET works, host override blocked.
	httpOK := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources/"+httpRes.Id.String()+"/http/proxy", map[string]any{
		"method": "GET", "path": "/v1/charges",
	}, cookieB)
	if httpOK.Code != http.StatusOK {
		t.Fatalf("http proxy GET = %d: %s", httpOK.Code, httpOK.Body.String())
	}
	httpBadPath := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources/"+httpRes.Id.String()+"/http/proxy", map[string]any{
		"method": "GET", "path": "//evil.example.com/steal",
	}, cookieB)
	if httpBadPath.Code != http.StatusForbidden {
		t.Fatalf("http proxy host override = %d, want 403", httpBadPath.Code)
	}

	// 9. Test Model Budget & RPM enforcement (80% warning -> 100% fail-closed 429 BUDGET_EXCEEDED).
	patchBudget := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/model-auth", map[string]any{
		"modelAuthMode": "litellm_gateway", "byosAccountSharing": "strict_personal",
		"monthlyBudgetCents": 1000, "rpmLimit": 10,
	}, cookieA)
	if patchBudget.Code != http.StatusOK {
		t.Fatalf("patch budget = %d: %s", patchBudget.Code, patchBudget.Body.String())
	}
	u1 := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/model-auth/usage", map[string]any{
		"modelName": "claude-sonnet-4", "providerKind": "litellm_gateway", "inputTokens": 1000, "outputTokens": 500, "costCents": 850,
	}, cookieB)
	if u1.Code != http.StatusCreated {
		t.Fatalf("record usage 850c = %d: %s", u1.Code, u1.Body.String())
	}
	var u1Resp api.ModelUsageRecordResponse
	_ = json.NewDecoder(u1.Body).Decode(&u1Resp)
	if u1Resp.Budget.Status != api.ModelBudgetStatusWarning {
		t.Fatalf("budget status at 850/1000 = %s, want warning", u1Resp.Budget.Status)
	}
	u2 := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/model-auth/usage", map[string]any{
		"modelName": "claude-sonnet-4", "providerKind": "litellm_gateway", "inputTokens": 500, "outputTokens": 500, "costCents": 200,
	}, cookieB)
	if u2.Code != http.StatusTooManyRequests {
		t.Fatalf("over-budget usage = %d, want 429", u2.Code)
	}
	var budgetErr api.Error
	_ = json.NewDecoder(u2.Body).Decode(&budgetErr)
	if budgetErr.Code != api.BUDGETEXCEEDED {
		t.Fatalf("over-budget code = %s, want BUDGET_EXCEEDED", budgetErr.Code)
	}

	// 10. Test Local LLM CRUD + probe + air-gapped workspace launch fallback (zero secret leakage).
	badLLM := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/local-llm", map[string]any{
		"name": "Bad Metadata", "providerType": "ollama", "baseUrl": "http://169.254.169.254",
	}, cookieA)
	if badLLM.Code != http.StatusBadRequest {
		t.Fatalf("SSRF local-llm = %d, want 400", badLLM.Code)
	}

	createLLM := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/local-llm", map[string]any{
		"name": "Lab Ollama", "providerType": "ollama", "baseUrl": "http://192.168.1.50:11434",
		"apiKey": "local-secret-api-key", "airGappedFallback": true, "enabled": true,
	}, cookieA)
	if createLLM.Code != http.StatusCreated {
		t.Fatalf("create local-llm = %d: %s", createLLM.Code, createLLM.Body.String())
	}
	if strings.Contains(createLLM.Body.String(), "local-secret-api-key") {
		t.Fatalf("plaintext local LLM API key leaked")
	}
	var llm api.LocalLLMProvider
	_ = json.NewDecoder(createLLM.Body).Decode(&llm)

	checkLLM := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/local-llm/"+llm.Id.String()+"/check", nil, cookieB)
	if checkLLM.Code != http.StatusOK {
		t.Fatalf("check local-llm = %d: %s", checkLLM.Code, checkLLM.Body.String())
	}
	var llmHealth api.LocalLLMHealthResponse
	_ = json.NewDecoder(checkLLM.Body).Decode(&llmHealth)
	if llmHealth.Status != api.LocalLLMHealthStatusOk || !slices.Contains(llmHealth.DiscoveredModels, "qwen2.5-coder:14b") {
		t.Fatalf("unexpected local LLM health: %+v", llmHealth)
	}

	// Create workspace while LiteLLM gateway is down -> airGappedFallback succeeds and injects local LLM without leaking apiKey.
	wsRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/workspaces", map[string]any{
		"name": "airgap-desk", "branchName": "feat/airgap",
	}, cookieB)
	if wsRec.Code != http.StatusCreated {
		t.Fatalf("create workspace with air-gapped fallback = %d: %s", wsRec.Code, wsRec.Body.String())
	}
	lastWS := wsAd.lastHarnessSpec
	if lastWS.Env["HYMN_AIR_GAPPED_FALLBACK_ACTIVE"] != "true" || lastWS.Env["OPENAI_BASE_URL"] != "http://192.168.1.50:11434" {
		t.Fatalf("expected air-gapped fallback env, got %+v", lastWS.Env)
	}
	for k, v := range lastWS.SecretEnv {
		if strings.Contains(v, "local-secret-api-key") {
			t.Fatalf("local LLM API key leaked into workspace SecretEnv[%s]", k)
		}
	}

	// 11. Verify proxy audit logs recorded allowed, policy_blocked, approval_required, and budget_exceeded entries.
	auditRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/proxy-audit?limit=50", nil, cookieB)
	if auditRec.Code != http.StatusOK {
		t.Fatalf("GET /proxy-audit = %d", auditRec.Code)
	}
	var auditResp api.ProxyAuditLogListResponse
	_ = json.NewDecoder(auditRec.Body).Decode(&auditResp)
	seenDecisions := make(map[api.ProxyAuditDecision]bool)
	for _, entry := range auditResp.Items {
		seenDecisions[entry.Decision] = true
	}
	for _, want := range []api.ProxyAuditDecision{
		api.Allowed,
		api.PolicyBlocked,
		api.ApprovalRequired,
		api.BudgetExceeded,
	} {
		if !seenDecisions[want] {
			t.Fatalf("expected decision %s in proxy-audit, got %+v", want, seenDecisions)
		}
	}

	// 12. Regression tests for Slice 5 Reviewer Findings:
	// (a) Per-resource ACL isolation in ListProxyAuditLogs: register a Developer (Charlie) denied /team/resources/prod.
	regC := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "charlie-s5@hymn.dev", "displayName": "Charlie Dev", "password": "super-secret-password",
	})
	cookieC := sessionCookieFromRec(t, regC)
	joinC := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/join", map[string]string{"code": inv.Code}, cookieC)
	var charlieTeam api.Team
	_ = json.NewDecoder(joinC.Body).Decode(&charlieTeam)
	charlieMemberID := charlieTeam.CurrentMemberId.String()

	var devRoleID string
	for _, r := range ov.Roles {
		if r.Name == "Developer" {
			devRoleID = r.Id.String()
		}
	}
	if bindC := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/members/"+charlieMemberID+"/roles", map[string][]string{
		"roleIds": {devRoleID},
	}, cookieA); bindC.Code != http.StatusOK {
		t.Fatalf("bind Developer role for Charlie = %d", bindC.Code)
	}

	// Charlie is denied /team/resources/prod -> filtered ?resourceId=<prod-sql> returns 403 ACL_DENIED.
	deniedAudit := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/proxy-audit?resourceId="+sqlRes.Id.String(), nil, cookieC)
	if deniedAudit.Code != http.StatusForbidden {
		t.Fatalf("Charlie filtered audit for denied prod resource = %d, want 403", deniedAudit.Code)
	}
	// Missing resourceId returns 404 NOT_FOUND.
	missingAudit := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/proxy-audit?resourceId=00000000-0000-4000-8000-999999999999", nil, cookieA)
	if missingAudit.Code != http.StatusNotFound {
		t.Fatalf("audit for missing resourceId = %d, want 404", missingAudit.Code)
	}
	// Unfiltered audit for Charlie omits prod SQL resource entries while preserving allowed staging & model_budget entries.
	unfilteredC := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/proxy-audit?limit=50", nil, cookieC)
	if unfilteredC.Code != http.StatusOK {
		t.Fatalf("Charlie unfiltered audit = %d, want 200", unfilteredC.Code)
	}
	var charlieAuditResp api.ProxyAuditLogListResponse
	_ = json.NewDecoder(unfilteredC.Body).Decode(&charlieAuditResp)
	var sawStaging, sawModelBudget bool
	for _, item := range charlieAuditResp.Items {
		if item.ResourceId != nil && item.ResourceId.String() == sqlRes.Id.String() {
			t.Fatalf("Charlie unfiltered audit leaked forbidden prod SQL resource entry: %+v", item)
		}
		if item.ResourceId != nil && item.ResourceId.String() == sshRes.Id.String() {
			sawStaging = true
		}
		if item.Kind == api.ProxyAuditKindModelBudget {
			sawModelBudget = true
		}
	}
	if !sawStaging || !sawModelBudget {
		t.Fatalf("expected Charlie unfiltered audit to retain staging (%v) and model_budget (%v)", sawStaging, sawModelBudget)
	}

	// (b) CheckLocalLLMProvider checks /team/workspaces ACL (not non-existent /team/model-auth).
	var workspacesNodeID string
	for _, n := range ov.Nodes {
		if n.Path == "/team/workspaces" {
			workspacesNodeID = n.Id.String()
		}
	}
	if denyWS := doJSONRequest(t, handler, http.MethodPut, "/api/v1/teams/"+teamID+"/acl/entries", map[string]any{
		"nodeId": workspacesNodeID, "subjectType": "member", "memberId": charlieMemberID, "permission": "deny",
	}, cookieA); denyWS.Code != http.StatusOK {
		t.Fatalf("override Charlie deny on /team/workspaces = %d", denyWS.Code)
	}
	callsBefore := prober.calls
	deniedCheckLLM := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/local-llm/"+llm.Id.String()+"/check", nil, cookieC)
	if deniedCheckLLM.Code != http.StatusForbidden {
		t.Fatalf("Charlie denied /team/workspaces CheckLocalLLM = %d, want 403", deniedCheckLLM.Code)
	}
	var deniedLLMErr api.Error
	_ = json.NewDecoder(deniedCheckLLM.Body).Decode(&deniedLLMErr)
	if deniedLLMErr.Code != api.ACLDENIED || prober.calls != callsBefore {
		t.Fatalf("CheckLocalLLM err=%s proberCalls=%d (want ACL_DENIED & unchanged calls %d)", deniedLLMErr.Code, prober.calls, callsBefore)
	}

	// (c) ManagedResourcePolicy.allowedCommands enforcement & wrapper bypass protection in ExecSSHProxy.
	restrictedSSHRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources", map[string]any{
		"name": "Restricted Bastion", "kind": "ssh", "parentPath": "/team/resources/staging",
		"targetHost": "restricted.internal", "targetPort": 22, "targetUser": "deploy",
		"secret": "ssh-secret", "hostKeyFingerprint": "SHA256:def456",
		"policy": map[string]any{"allowedCommands": []string{"uptime", "systemctl status *"}},
	}, cookieA)
	if restrictedSSHRec.Code != http.StatusCreated {
		t.Fatalf("create restricted ssh resource = %d: %s", restrictedSSHRec.Code, restrictedSSHRec.Body.String())
	}
	var restrictedSSH api.ManagedResource
	_ = json.NewDecoder(restrictedSSHRec.Body).Decode(&restrictedSSH)

	if okAllowed := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources/"+restrictedSSH.Id.String()+"/ssh/exec", map[string]string{
		"command": "systemctl status nginx",
	}, cookieA); okAllowed.Code != http.StatusOK {
		t.Fatalf("allowedCommands matching command = %d: %s", okAllowed.Code, okAllowed.Body.String())
	}
	blockedUnlisted := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources/"+restrictedSSH.Id.String()+"/ssh/exec", map[string]string{
		"command": "whoami",
	}, cookieA)
	if blockedUnlisted.Code != http.StatusForbidden {
		t.Fatalf("unlisted command against allowedCommands = %d, want 403", blockedUnlisted.Code)
	}
	var unlistedErr api.Error
	_ = json.NewDecoder(blockedUnlisted.Body).Decode(&unlistedErr)
	if unlistedErr.Code != api.POLICYBLOCKED {
		t.Fatalf("unlisted command err code = %s, want POLICY_BLOCKED", unlistedErr.Code)
	}

	// Owner cannot bypass destructive hard-block via sudo/bash wrappers.
	for _, wrapperCmd := range []string{"sudo rm -rf /", `bash -c "rm -rf /"`} {
		wrapRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources/"+sshRes.Id.String()+"/ssh/exec", map[string]string{
			"command": wrapperCmd,
		}, cookieA)
		if wrapRec.Code != http.StatusForbidden {
			t.Fatalf("wrapper %q as owner = %d, want 403", wrapperCmd, wrapRec.Code)
		}
		var wrapErr api.Error
		_ = json.NewDecoder(wrapRec.Body).Decode(&wrapErr)
		if wrapErr.Code != api.POLICYBLOCKED {
			t.Fatalf("wrapper %q err code = %s, want POLICY_BLOCKED", wrapperCmd, wrapErr.Code)
		}
	}
}

func TestSlice5RefusesPlaintextSecretWhenSealerUnconfigured(t *testing.T) {
	t.Parallel()

	repo := newFakeRepo()
	srv := api.NewServer(api.ServerOptions{
		Version:          "0.2.0-test",
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		RegistrationMode: config.RegistrationOpen,
	})
	handler := api.NewHTTPHandler(srv)

	reg := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "nosealer@hymn.dev", "displayName": "NoSealer", "password": "super-secret-password",
	})
	cookie := sessionCookieFromRec(t, reg)
	teamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "NoSealer-Team", "gitProvider": "github", "modelAuthMode": "byos",
	}, cookie)
	var team api.Team
	_ = json.NewDecoder(teamRec.Body).Decode(&team)

	enRec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+team.Id.String()+"/capabilities/sql_secret_proxy", map[string]bool{"enabled": true}, cookie)
	if enRec.Code != http.StatusOK {
		t.Fatalf("enable sql_secret_proxy = %d", enRec.Code)
	}

	resRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+team.Id.String()+"/resources", map[string]any{
		"name": "DB Without Sealer", "kind": "sql", "targetHost": "pg.internal", "secret": "plain-secret",
	}, cookie)
	if resRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("create resource with secret and no sealer = %d, want 503", resRec.Code)
	}
}

type failingPerResourceACLEngine struct {
	inner         acl.Engine
	failResources bool
}

func (e *failingPerResourceACLEngine) Check(ctx context.Context, teamID, memberID string, node acl.Node, action acl.Action) (acl.Decision, error) {
	if e.failResources && strings.HasPrefix(node.Path, "/team/resources") {
		return acl.Decision{Allowed: false, Reason: acl.ReasonSourceUnavailable}, context.DeadlineExceeded
	}
	return e.inner.Check(ctx, teamID, memberID, node, action)
}

func (e *failingPerResourceACLEngine) Explain(ctx context.Context, teamID, memberID, nodePath string) (acl.EffectivePermission, error) {
	return e.inner.Explain(ctx, teamID, memberID, nodePath)
}

func (e *failingPerResourceACLEngine) InvalidateTeam(teamID string) {
	e.inner.InvalidateTeam(teamID)
}

func TestListManagedResourcesFailsClosedOnACLError(t *testing.T) {
	t.Parallel()

	sealer, _ := crypto.NewAESGCMSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	repo := newFakeRepo()
	engine := &failingPerResourceACLEngine{inner: acl.NewEngine(repo)}
	srv := api.NewServer(api.ServerOptions{
		Version:          "0.2.0-test",
		Repo:             repo,
		ACLEngine:        engine,
		Sealer:           sealer,
		RegistrationMode: config.RegistrationOpen,
	})
	handler := api.NewHTTPHandler(srv)

	reg := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "failclosed-mr@hymn.dev", "displayName": "Owner", "password": "super-secret-password",
	})
	cookie := sessionCookieFromRec(t, reg)
	teamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "FailClosed-MR", "gitProvider": "github", "modelAuthMode": "byos",
	}, cookie)
	var team api.Team
	_ = json.NewDecoder(teamRec.Body).Decode(&team)
	teamID := team.Id.String()

	if rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/sql_secret_proxy", map[string]bool{"enabled": true}, cookie); rec.Code != http.StatusOK {
		t.Fatalf("enable sql_secret_proxy = %d", rec.Code)
	}
	if rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/tree_acl", map[string]bool{"enabled": true}, cookie); rec.Code != http.StatusOK {
		t.Fatalf("enable tree_acl = %d", rec.Code)
	}
	if rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamID+"/resources", map[string]any{
		"name": "Staging PG", "kind": "sql", "targetHost": "pg.internal", "secret": "pw",
	}, cookie); rec.Code != http.StatusCreated {
		t.Fatalf("create sql resource = %d: %s", rec.Code, rec.Body.String())
	}

	// Simulate ACL outage specifically during per-resource authorization inside ListManagedResources.
	engine.failResources = true

	listRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+teamID+"/resources", nil, cookie)
	if listRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET /resources on per-resource ACL outage = %d, want 503 (%s)", listRec.Code, listRec.Body.String())
	}
}
