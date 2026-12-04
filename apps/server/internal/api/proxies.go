package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/modelauth"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/containerproxy"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/httpproxy"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/localllm"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/sqlast"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/sqlproxy"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/sshproxy"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
)

type parsedResourcePolicy struct {
	MaxRows           int32    `json:"maxRows,omitempty"`
	ReadOnly          bool     `json:"readOnly,omitempty"`
	MaskedColumns     []string `json:"maskedColumns,omitempty"`
	AllowedContainers []string `json:"allowedContainers,omitempty"`
	AuthHeaderName    string   `json:"authHeaderName,omitempty"`
	AuthScheme        string   `json:"authScheme,omitempty"`
	AllowedCommands   []string `json:"allowedCommands,omitempty"`
}

func parseResourcePolicyJSON(raw string) parsedResourcePolicy {
	var p parsedResourcePolicy
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &p)
	}
	return p
}

func encodePolicyInput(in *ManagedResourcePolicy) string {
	if in == nil {
		return "{}"
	}
	p := parsedResourcePolicy{}
	if in.MaxRows != nil {
		p.MaxRows = *in.MaxRows
	}
	if in.ReadOnly != nil {
		p.ReadOnly = *in.ReadOnly
	}
	if in.MaskedColumns != nil {
		p.MaskedColumns = *in.MaskedColumns
	}
	if in.AllowedContainers != nil {
		p.AllowedContainers = *in.AllowedContainers
	}
	if in.AuthHeaderName != nil {
		p.AuthHeaderName = strings.TrimSpace(*in.AuthHeaderName)
	}
	if in.AuthScheme != nil {
		p.AuthScheme = strings.TrimSpace(*in.AuthScheme)
	}
	if in.AllowedCommands != nil {
		p.AllowedCommands = *in.AllowedCommands
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func (s *Server) sealOptionalSecret(plaintext string) (string, int, Error) {
	trimmed := strings.TrimSpace(plaintext)
	if trimmed == "" {
		return "", http.StatusOK, Error{}
	}
	if s.sealer == nil {
		return "", http.StatusServiceUnavailable, Error{
			Code:    SOURCEUNAVAILABLE,
			Message: "master key sealer is not configured; cannot store secret safely",
		}
	}
	sealed, err := s.sealer.Seal(trimmed)
	if err != nil {
		return "", http.StatusServiceUnavailable, Error{
			Code:    SOURCEUNAVAILABLE,
			Message: "failed to seal resource secret",
		}
	}
	return sealed, http.StatusOK, Error{}
}

func toAPIManagedResource(rec store.ManagedResourceRecord) ManagedResource {
	pol := parseResourcePolicyJSON(rec.PolicyJSON)
	apiPolicy := ManagedResourcePolicy{}
	if pol.MaxRows > 0 {
		v := pol.MaxRows
		apiPolicy.MaxRows = &v
	}
	if pol.ReadOnly {
		v := true
		apiPolicy.ReadOnly = &v
	}
	if len(pol.MaskedColumns) > 0 {
		cols := append([]string(nil), pol.MaskedColumns...)
		apiPolicy.MaskedColumns = &cols
	}
	if len(pol.AllowedContainers) > 0 {
		ctrs := append([]string(nil), pol.AllowedContainers...)
		apiPolicy.AllowedContainers = &ctrs
	}
	if pol.AuthHeaderName != "" {
		v := pol.AuthHeaderName
		apiPolicy.AuthHeaderName = &v
	}
	if pol.AuthScheme != "" {
		v := pol.AuthScheme
		apiPolicy.AuthScheme = &v
	}
	if len(pol.AllowedCommands) > 0 {
		cmds := append([]string(nil), pol.AllowedCommands...)
		apiPolicy.AllowedCommands = &cmds
	}

	return ManagedResource{
		Id:                 parseOpenAPIUUID(rec.ID),
		TeamId:             parseOpenAPIUUID(rec.TeamID),
		PermissionNodeId:   parseOptionalOpenAPIUUID(rec.PermissionNodeID),
		PermissionNodePath: rec.PermissionNodePath,
		Name:               rec.Name,
		Kind:               ManagedResourceKind(rec.Kind),
		TargetHost:         rec.TargetHost,
		TargetPort:         rec.TargetPort,
		TargetUser:         rec.TargetUser,
		TargetDatabase:     rec.TargetDatabase,
		BaseUrl:            rec.BaseURL,
		HasSecret:          rec.EncryptedSecret != "",
		HostKeyFingerprint: rec.HostKeyFingerprint,
		Policy:             apiPolicy,
		CreatedAt:          rec.CreatedAt,
		UpdatedAt:          rec.UpdatedAt,
	}
}

func toAPIProxyAuditLog(rec store.ProxyAuditLogRecord) ProxyAuditLog {
	return ProxyAuditLog{
		Id:               parseOpenAPIUUID(rec.ID),
		TeamId:           parseOpenAPIUUID(rec.TeamID),
		ResourceId:       parseOptionalOpenAPIUUID(rec.ResourceID),
		MemberId:         parseOptionalOpenAPIUUID(rec.MemberID),
		Kind:             ProxyAuditKind(rec.Kind),
		Action:           rec.Action,
		RequestSummary:   rec.RequestSummary,
		Decision:         ProxyAuditDecision(rec.Decision),
		RewrittenSummary: rec.RewrittenSummary,
		ErrorMessage:     rec.ErrorMessage,
		DurationMs:       rec.DurationMS,
		CreatedAt:        rec.CreatedAt,
	}
}

func (s *Server) auditProxyEvent(
	ctx context.Context,
	teamID string,
	resourceID string,
	memberID string,
	kind string,
	action string,
	reqSummary string,
	decision string,
	rewrittenSummary string,
	errMsg string,
	startedAt time.Time,
) {
	if s.repo == nil {
		return
	}
	_, _ = s.repo.InsertProxyAuditLog(ctx, store.CreateProxyAuditLogParams{
		TeamID:           teamID,
		ResourceID:       resourceID,
		MemberID:         memberID,
		Kind:             kind,
		Action:           action,
		RequestSummary:   truncateSummary(reqSummary, 512),
		Decision:         decision,
		RewrittenSummary: truncateSummary(rewrittenSummary, 512),
		ErrorMessage:     truncateSummary(errMsg, 512),
		DurationMS:       time.Since(startedAt).Milliseconds(),
	})
}

func truncateSummary(s string, maxLen int) string {
	trimmed := strings.TrimSpace(s)
	if len(trimmed) <= maxLen {
		return trimmed
	}
	return trimmed[:maxLen]
}

// ListManagedResources lists managed target resources visible to the caller in a team space.
func (s *Server) ListManagedResources(ctx context.Context, request ListManagedResourcesRequestObject) (ListManagedResourcesResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListManagedResources401JSONResponse(errBody), nil
		}
		return ListManagedResources503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team", acl.ActionView, "team_space_core")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListManagedResources503JSONResponse(aclErr), nil
		}
		return ListManagedResources403JSONResponse(aclErr), nil
	}

	rows, err := s.repo.ListManagedResources(ctx, teamID)
	if err != nil {
		return ListManagedResources503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	items := make([]ManagedResource, 0, len(rows))
	for _, row := range rows {
		nodePath := row.PermissionNodePath
		if nodePath == "" {
			nodePath = "/team/resources"
		}
		dec, checkErr := s.aclEngine.Check(ctx, teamID, member.ID, acl.Node{Path: nodePath}, acl.ActionView)
		if checkErr == nil && dec.Allowed {
			items = append(items, toAPIManagedResource(row))
		}
	}

	return ListManagedResources200JSONResponse{Items: items}, nil
}

// CreateManagedResource registers a zero-secret managed resource and creates its linked permission node.
func (s *Server) CreateManagedResource(ctx context.Context, request CreateManagedResourceRequestObject) (CreateManagedResourceResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return CreateManagedResource401JSONResponse(errBody), nil
		}
		return CreateManagedResource503JSONResponse(errBody), nil
	}

	if request.Body == nil {
		return CreateManagedResource400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}
	if !request.Body.Kind.Valid() {
		return CreateManagedResource400JSONResponse{Code: INVALIDARGUMENT, Message: "kind must be ssh, sql, container, or http_api"}, nil
	}

	teamID := request.TeamId.String()
	parentPath := "/team/resources/staging"
	if request.Body.Kind == ManagedResourceKindHttpApi {
		parentPath = "/team/resources/api-gateway"
	}
	if request.Body.ParentPath != nil && strings.TrimSpace(*request.Body.ParentPath) != "" {
		parentPath = strings.TrimSpace(*request.Body.ParentPath)
	}
	if parentPath != "/team/resources" && !strings.HasPrefix(parentPath, "/team/resources/") {
		return CreateManagedResource400JSONResponse{Code: INVALIDARGUMENT, Message: "parentPath must be under /team/resources"}, nil
	}

	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, parentPath, acl.ActionManage, "team_space_core")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return CreateManagedResource503JSONResponse(aclErr), nil
		}
		return CreateManagedResource403JSONResponse(aclErr), nil
	}

	name := strings.TrimSpace(request.Body.Name)
	if name == "" {
		return CreateManagedResource400JSONResponse{Code: INVALIDARGUMENT, Message: "resource name is required"}, nil
	}

	targetHost := derefString(request.Body.TargetHost)
	targetPort := derefInt32(request.Body.TargetPort)
	targetUser := derefString(request.Body.TargetUser)
	targetDatabase := derefString(request.Body.TargetDatabase)
	baseURL := derefString(request.Body.BaseUrl)
	hostKeyFingerprint := derefString(request.Body.HostKeyFingerprint)

	if errMsg := validateManagedResourceFields(string(request.Body.Kind), targetHost, &baseURL); errMsg != "" {
		return CreateManagedResource400JSONResponse{Code: INVALIDARGUMENT, Message: errMsg}, nil
	}

	sealedSecret, sealStatus, sealErr := s.sealOptionalSecret(derefString(request.Body.Secret))
	if sealStatus != http.StatusOK {
		return CreateManagedResource503JSONResponse(sealErr), nil
	}

	created, err := s.repo.CreateManagedResource(ctx, store.CreateManagedResourceParams{
		TeamID:             teamID,
		ParentNodePath:     parentPath,
		Name:               name,
		Kind:               string(request.Body.Kind),
		TargetHost:         targetHost,
		TargetPort:         targetPort,
		TargetUser:         targetUser,
		TargetDatabase:     targetDatabase,
		BaseURL:            baseURL,
		EncryptedSecret:    sealedSecret,
		HostKeyFingerprint: hostKeyFingerprint,
		PolicyJSON:         encodePolicyInput(request.Body.Policy),
		CreatedByMemberID:  member.ID,
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			return CreateManagedResource409JSONResponse{Code: CONFLICT, Message: "a resource or node with that name already exists"}, nil
		}
		if errors.Is(err, store.ErrInvalidInput) || errors.Is(err, store.ErrNotFound) {
			return CreateManagedResource400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid resource parameters or parentPath"}, nil
		}
		return CreateManagedResource503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	s.aclEngine.InvalidateTeam(teamID)
	return CreateManagedResource201JSONResponse(toAPIManagedResource(created)), nil
}

// UpdateManagedResource updates a managed resource configuration or rotates its sealed secret.
func (s *Server) UpdateManagedResource(ctx context.Context, request UpdateManagedResourceRequestObject) (UpdateManagedResourceResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return UpdateManagedResource401JSONResponse(errBody), nil
		}
		return UpdateManagedResource503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	resourceID := request.ResourceId.String()

	if _, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/resources", acl.ActionView, "team_space_core"); aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return UpdateManagedResource503JSONResponse(aclErr), nil
		}
		return UpdateManagedResource403JSONResponse(aclErr), nil
	}

	existing, err := s.repo.GetManagedResource(ctx, teamID, resourceID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return UpdateManagedResource404JSONResponse{Code: NOTFOUND, Message: "managed resource not found"}, nil
		}
		return UpdateManagedResource503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	nodePath := existing.PermissionNodePath
	if nodePath == "" {
		nodePath = "/team/resources"
	}
	if _, aclStatus, aclErr := s.authorizeTeamAction(ctx, teamID, user.ID, nodePath, acl.ActionManage); aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return UpdateManagedResource503JSONResponse(aclErr), nil
		}
		return UpdateManagedResource403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return UpdateManagedResource400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	name := existing.Name
	if request.Body.Name != nil && strings.TrimSpace(*request.Body.Name) != "" {
		name = strings.TrimSpace(*request.Body.Name)
	}
	targetHost := existing.TargetHost
	if request.Body.TargetHost != nil {
		targetHost = strings.TrimSpace(*request.Body.TargetHost)
	}
	targetPort := existing.TargetPort
	if request.Body.TargetPort != nil {
		targetPort = *request.Body.TargetPort
	}
	targetUser := existing.TargetUser
	if request.Body.TargetUser != nil {
		targetUser = strings.TrimSpace(*request.Body.TargetUser)
	}
	targetDatabase := existing.TargetDatabase
	if request.Body.TargetDatabase != nil {
		targetDatabase = strings.TrimSpace(*request.Body.TargetDatabase)
	}
	baseURL := existing.BaseURL
	if request.Body.BaseUrl != nil {
		baseURL = strings.TrimSpace(*request.Body.BaseUrl)
	}
	hostKeyFingerprint := existing.HostKeyFingerprint
	if request.Body.HostKeyFingerprint != nil {
		hostKeyFingerprint = strings.TrimSpace(*request.Body.HostKeyFingerprint)
	}

	if errMsg := validateManagedResourceFields(existing.Kind, targetHost, &baseURL); errMsg != "" {
		return UpdateManagedResource400JSONResponse{Code: INVALIDARGUMENT, Message: errMsg}, nil
	}

	replaceSecret := false
	sealedSecret := ""
	if request.Body.Secret != nil {
		replaceSecret = true
		var sealStatus int
		var sealErr Error
		sealedSecret, sealStatus, sealErr = s.sealOptionalSecret(*request.Body.Secret)
		if sealStatus != http.StatusOK {
			return UpdateManagedResource503JSONResponse(sealErr), nil
		}
	}

	policyJSON := existing.PolicyJSON
	if request.Body.Policy != nil {
		policyJSON = encodePolicyInput(request.Body.Policy)
	}

	updated, err := s.repo.UpdateManagedResource(ctx, store.UpdateManagedResourceParams{
		TeamID:             teamID,
		ResourceID:         resourceID,
		Name:               name,
		TargetHost:         targetHost,
		TargetPort:         targetPort,
		TargetUser:         targetUser,
		TargetDatabase:     targetDatabase,
		BaseURL:            baseURL,
		EncryptedSecret:    sealedSecret,
		ReplaceSecret:      replaceSecret,
		HostKeyFingerprint: hostKeyFingerprint,
		PolicyJSON:         policyJSON,
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			return UpdateManagedResource409JSONResponse{Code: CONFLICT, Message: "resource name already exists"}, nil
		}
		if errors.Is(err, store.ErrInvalidInput) {
			return UpdateManagedResource400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid resource parameters"}, nil
		}
		if errors.Is(err, store.ErrNotFound) {
			return UpdateManagedResource404JSONResponse{Code: NOTFOUND, Message: "managed resource not found"}, nil
		}
		return UpdateManagedResource503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	return UpdateManagedResource200JSONResponse(toAPIManagedResource(updated)), nil
}

// DeleteManagedResource removes a managed resource and its linked custom permission node.
func (s *Server) DeleteManagedResource(ctx context.Context, request DeleteManagedResourceRequestObject) (DeleteManagedResourceResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return DeleteManagedResource401JSONResponse(errBody), nil
		}
		return DeleteManagedResource503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	resourceID := request.ResourceId.String()

	if _, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/resources", acl.ActionView, "team_space_core"); aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return DeleteManagedResource503JSONResponse(aclErr), nil
		}
		return DeleteManagedResource403JSONResponse(aclErr), nil
	}

	existing, err := s.repo.GetManagedResource(ctx, teamID, resourceID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return DeleteManagedResource404JSONResponse{Code: NOTFOUND, Message: "managed resource not found"}, nil
		}
		return DeleteManagedResource503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	nodePath := existing.PermissionNodePath
	if nodePath == "" {
		nodePath = "/team/resources"
	}
	if _, aclStatus, aclErr := s.authorizeTeamAction(ctx, teamID, user.ID, nodePath, acl.ActionManage); aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return DeleteManagedResource503JSONResponse(aclErr), nil
		}
		return DeleteManagedResource403JSONResponse(aclErr), nil
	}

	if err := s.repo.DeleteManagedResource(ctx, teamID, resourceID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return DeleteManagedResource404JSONResponse{Code: NOTFOUND, Message: "managed resource not found"}, nil
		}
		return DeleteManagedResource503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	s.aclEngine.InvalidateTeam(teamID)
	return DeleteManagedResource204Response{}, nil
}

// ExecSSHProxy runs a policy-checked command over SSH using a sealed key and pinned host key fingerprint.
func (s *Server) ExecSSHProxy(ctx context.Context, request ExecSSHProxyRequestObject) (ExecSSHProxyResponseObject, error) {
	started := time.Now()
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ExecSSHProxy401JSONResponse(errBody), nil
		}
		return ExecSSHProxy503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	resourceID := request.ResourceId.String()

	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team", acl.ActionView, "ssh_secret_proxy")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ExecSSHProxy503JSONResponse(aclErr), nil
		}
		return ExecSSHProxy403JSONResponse(aclErr), nil
	}

	if request.Body == nil || strings.TrimSpace(request.Body.Command) == "" {
		return ExecSSHProxy400JSONResponse{Code: INVALIDARGUMENT, Message: "command is required"}, nil
	}

	res, err := s.repo.GetManagedResource(ctx, teamID, resourceID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ExecSSHProxy404JSONResponse{Code: NOTFOUND, Message: "managed resource not found"}, nil
		}
		return ExecSSHProxy503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if res.Kind != "ssh" {
		return ExecSSHProxy400JSONResponse{Code: INVALIDARGUMENT, Message: "resource kind must be ssh"}, nil
	}

	cmd := strings.TrimSpace(request.Body.Command)
	verdict, valErr := sshproxy.ValidateCommand(cmd, member.IsOwner)
	if valErr != nil {
		if errors.Is(valErr, sshproxy.ErrInvalidCommand) {
			s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "ssh", "exec", cmd, "policy_blocked", "", valErr.Error(), started)
			return ExecSSHProxy400JSONResponse{Code: INVALIDARGUMENT, Message: valErr.Error()}, nil
		}
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "ssh", "exec", cmd, "policy_blocked", "", valErr.Error(), started)
		return ExecSSHProxy403JSONResponse{Code: POLICYBLOCKED, Message: valErr.Error()}, nil
	}

	pol := parseResourcePolicyJSON(res.PolicyJSON)
	if len(pol.AllowedCommands) > 0 && !sshproxy.MatchesAllowedCommands(verdict.Tokens, pol.AllowedCommands) {
		msg := "command is not permitted by resource allowedCommands policy"
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "ssh", verdict.ActionClass, cmd, "policy_blocked", verdict.Normalized, msg, started)
		return ExecSSHProxy403JSONResponse{Code: POLICYBLOCKED, Message: msg}, nil
	}

	requiredAction := acl.ActionView
	if verdict.ActionClass == "write" {
		requiredAction = acl.ActionWrite
	}
	nodePath := res.PermissionNodePath
	if nodePath == "" {
		nodePath = "/team/resources"
	}
	if _, checkStatus, checkErr := s.authorizeTeamAction(ctx, teamID, user.ID, nodePath, requiredAction); checkStatus != http.StatusOK {
		if checkStatus == http.StatusServiceUnavailable {
			s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "ssh", verdict.ActionClass, cmd, "source_unavailable", "", checkErr.Message, started)
			return ExecSSHProxy503JSONResponse(checkErr), nil
		}
		decision := "acl_denied"
		if checkErr.Code == APPROVALREQUIRED {
			decision = "approval_required"
		}
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "ssh", verdict.ActionClass, cmd, decision, "", checkErr.Message, started)
		return ExecSSHProxy403JSONResponse(checkErr), nil
	}

	execRes, execErr := s.sshExecutor.Exec(ctx, sshproxy.ExecRequest{
		Host:               res.TargetHost,
		Port:               res.TargetPort,
		Username:           res.TargetUser,
		EncryptedSecret:    res.EncryptedSecret,
		HostKeyFingerprint: res.HostKeyFingerprint,
		Command:            verdict.Normalized,
	})
	if execErr != nil {
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "ssh", verdict.ActionClass, cmd, "source_unavailable", verdict.Normalized, execErr.Error(), started)
		return ExecSSHProxy503JSONResponse{Code: SOURCEUNAVAILABLE, Message: execErr.Error()}, nil
	}

	s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "ssh", verdict.ActionClass, cmd, "allowed", verdict.Normalized, "", started)
	return ExecSSHProxy200JSONResponse{
		ResourceId:  parseOpenAPIUUID(resourceID),
		Command:     verdict.Normalized,
		ActionClass: ProxyActionClass(verdict.ActionClass),
		ExitCode:    execRes.ExitCode,
		Stdout:      execRes.Stdout,
		Stderr:      execRes.Stderr,
		DurationMs:  time.Since(started).Milliseconds(),
	}, nil
}

// QuerySQLProxy runs an AST-validated, LIMIT-rewritten, column-masked SQL query against a managed SQL target.
func (s *Server) QuerySQLProxy(ctx context.Context, request QuerySQLProxyRequestObject) (QuerySQLProxyResponseObject, error) {
	started := time.Now()
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return QuerySQLProxy401JSONResponse(errBody), nil
		}
		return QuerySQLProxy503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	resourceID := request.ResourceId.String()

	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team", acl.ActionView, "sql_secret_proxy")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return QuerySQLProxy503JSONResponse(aclErr), nil
		}
		return QuerySQLProxy403JSONResponse(aclErr), nil
	}

	if request.Body == nil || strings.TrimSpace(request.Body.Sql) == "" {
		return QuerySQLProxy400JSONResponse{Code: INVALIDARGUMENT, Message: "sql is required"}, nil
	}

	res, err := s.repo.GetManagedResource(ctx, teamID, resourceID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return QuerySQLProxy404JSONResponse{Code: NOTFOUND, Message: "managed resource not found"}, nil
		}
		return QuerySQLProxy503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if res.Kind != "sql" {
		return QuerySQLProxy400JSONResponse{Code: INVALIDARGUMENT, Message: "resource kind must be sql"}, nil
	}

	pol := parseResourcePolicyJSON(res.PolicyJSON)
	maxRows := int(pol.MaxRows)
	if maxRows <= 0 {
		maxRows = sqlast.DefaultMaxRows
	}

	rawSQL := request.Body.Sql
	analysis, astErr := sqlast.AnalyzeAndRewrite(rawSQL, maxRows, false)
	if astErr != nil {
		if errors.Is(astErr, sqlast.ErrInvalidSQL) {
			s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "sql", "query", rawSQL, "policy_blocked", "", astErr.Error(), started)
			return QuerySQLProxy400JSONResponse{Code: INVALIDARGUMENT, Message: astErr.Error()}, nil
		}
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "sql", "query", rawSQL, "policy_blocked", "", astErr.Error(), started)
		return QuerySQLProxy403JSONResponse{Code: POLICYBLOCKED, Message: astErr.Error()}, nil
	}

	if !analysis.IsReadOnly && pol.ReadOnly {
		msg := "resource policy restricts SQL proxy to read-only queries"
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "sql", analysis.StatementKind, rawSQL, "policy_blocked", "", msg, started)
		return QuerySQLProxy403JSONResponse{Code: POLICYBLOCKED, Message: msg}, nil
	}

	requiredAction := acl.ActionView
	if !analysis.IsReadOnly {
		requiredAction = acl.ActionWrite
	}
	nodePath := res.PermissionNodePath
	if nodePath == "" {
		nodePath = "/team/resources"
	}
	if _, checkStatus, checkErr := s.authorizeTeamAction(ctx, teamID, user.ID, nodePath, requiredAction); checkStatus != http.StatusOK {
		if checkStatus == http.StatusServiceUnavailable {
			s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "sql", analysis.StatementKind, rawSQL, "source_unavailable", analysis.RewrittenSQL, checkErr.Message, started)
			return QuerySQLProxy503JSONResponse(checkErr), nil
		}
		decision := "acl_denied"
		if checkErr.Code == APPROVALREQUIRED {
			decision = "approval_required"
		}
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "sql", analysis.StatementKind, rawSQL, decision, analysis.RewrittenSQL, checkErr.Message, started)
		return QuerySQLProxy403JSONResponse(checkErr), nil
	}

	qr, execErr := s.sqlExecutor.Query(ctx, sqlproxy.QueryRequest{
		Host:            res.TargetHost,
		Port:            res.TargetPort,
		Username:        res.TargetUser,
		Database:        res.TargetDatabase,
		EncryptedSecret: res.EncryptedSecret,
		SQL:             analysis.RewrittenSQL,
		MaxRows:         maxRows,
	})
	if execErr != nil {
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "sql", analysis.StatementKind, rawSQL, "source_unavailable", analysis.RewrittenSQL, execErr.Error(), started)
		return QuerySQLProxy503JSONResponse{Code: SOURCEUNAVAILABLE, Message: execErr.Error()}, nil
	}

	cols, maskedRows, maskedCols := sqlast.MaskRows(qr.Columns, qr.Rows, pol.MaskedColumns)
	if maskedCols == nil {
		maskedCols = []string{}
	}
	if cols == nil {
		cols = []string{}
	}
	if maskedRows == nil {
		maskedRows = [][]any{}
	}

	s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "sql", analysis.StatementKind, rawSQL, "allowed", analysis.RewrittenSQL, "", started)
	return QuerySQLProxy200JSONResponse{
		ResourceId:    parseOpenAPIUUID(resourceID),
		StatementKind: analysis.StatementKind,
		IsReadOnly:    analysis.IsReadOnly,
		OriginalSql:   rawSQL,
		RewrittenSql:  analysis.RewrittenSQL,
		Columns:       cols,
		MaskedColumns: maskedCols,
		Rows:          maskedRows,
		RowCount:      int32(len(maskedRows)),
		DurationMs:    time.Since(started).Milliseconds(),
	}, nil
}

// ExecContainerProxy runs one of 4 allowlisted container actions scoped to the resource's allowedContainers policy.
func (s *Server) ExecContainerProxy(ctx context.Context, request ExecContainerProxyRequestObject) (ExecContainerProxyResponseObject, error) {
	started := time.Now()
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ExecContainerProxy401JSONResponse(errBody), nil
		}
		return ExecContainerProxy503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	resourceID := request.ResourceId.String()

	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team", acl.ActionView, "container_action_proxy")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ExecContainerProxy503JSONResponse(aclErr), nil
		}
		return ExecContainerProxy403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return ExecContainerProxy400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	res, err := s.repo.GetManagedResource(ctx, teamID, resourceID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ExecContainerProxy404JSONResponse{Code: NOTFOUND, Message: "managed resource not found"}, nil
		}
		return ExecContainerProxy503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if res.Kind != "container" {
		return ExecContainerProxy400JSONResponse{Code: INVALIDARGUMENT, Message: "resource kind must be container"}, nil
	}

	pol := parseResourcePolicyJSON(res.PolicyJSON)
	reqSummary := string(request.Body.Action) + " " + strings.TrimSpace(request.Body.ContainerName)
	verdict, valErr := containerproxy.ValidateAction(request.Body.ContainerName, containerproxy.Action(request.Body.Action), pol.AllowedContainers)
	if valErr != nil {
		if errors.Is(valErr, containerproxy.ErrInvalidRequest) {
			s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "container", string(request.Body.Action), reqSummary, "policy_blocked", "", valErr.Error(), started)
			return ExecContainerProxy400JSONResponse{Code: INVALIDARGUMENT, Message: valErr.Error()}, nil
		}
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "container", string(request.Body.Action), reqSummary, "policy_blocked", "", valErr.Error(), started)
		return ExecContainerProxy403JSONResponse{Code: POLICYBLOCKED, Message: valErr.Error()}, nil
	}

	requiredAction := acl.ActionView
	if verdict.ActionClass == "write" {
		requiredAction = acl.ActionWrite
	}
	nodePath := res.PermissionNodePath
	if nodePath == "" {
		nodePath = "/team/resources"
	}
	if _, checkStatus, checkErr := s.authorizeTeamAction(ctx, teamID, user.ID, nodePath, requiredAction); checkStatus != http.StatusOK {
		if checkStatus == http.StatusServiceUnavailable {
			s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "container", string(verdict.Action), reqSummary, "source_unavailable", "", checkErr.Message, started)
			return ExecContainerProxy503JSONResponse(checkErr), nil
		}
		decision := "acl_denied"
		if checkErr.Code == APPROVALREQUIRED {
			decision = "approval_required"
		}
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "container", string(verdict.Action), reqSummary, decision, "", checkErr.Message, started)
		return ExecContainerProxy403JSONResponse(checkErr), nil
	}

	execRes, execErr := s.containerExecutor.Execute(ctx, containerproxy.ActionRequest{
		BaseURL:       res.BaseURL,
		ContainerName: verdict.ContainerName,
		Action:        verdict.Action,
		ImageTag:      derefString(request.Body.ImageTag),
		TailLines:     derefInt32(request.Body.TailLines),
	})
	if execErr != nil {
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "container", string(verdict.Action), reqSummary, "source_unavailable", "", execErr.Error(), started)
		return ExecContainerProxy503JSONResponse{Code: SOURCEUNAVAILABLE, Message: execErr.Error()}, nil
	}

	s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "container", string(verdict.Action), reqSummary, "allowed", verdict.ContainerName, "", started)
	return ExecContainerProxy200JSONResponse{
		ResourceId:    parseOpenAPIUUID(resourceID),
		ContainerName: verdict.ContainerName,
		Action:        ContainerProxyAction(verdict.Action),
		Status:        execRes.Status,
		Output:        execRes.Output,
		DurationMs:    time.Since(started).Milliseconds(),
	}, nil
}

// ExecHTTPProxy forwards an SSRF-safe HTTP request to a managed API resource with sealed upstream credentials.
func (s *Server) ExecHTTPProxy(ctx context.Context, request ExecHTTPProxyRequestObject) (ExecHTTPProxyResponseObject, error) {
	started := time.Now()
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ExecHTTPProxy401JSONResponse(errBody), nil
		}
		return ExecHTTPProxy503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	resourceID := request.ResourceId.String()

	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team", acl.ActionView, "model_auth_core")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ExecHTTPProxy503JSONResponse(aclErr), nil
		}
		return ExecHTTPProxy403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return ExecHTTPProxy400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	res, err := s.repo.GetManagedResource(ctx, teamID, resourceID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ExecHTTPProxy404JSONResponse{Code: NOTFOUND, Message: "managed resource not found"}, nil
		}
		return ExecHTTPProxy503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if res.Kind != "http_api" {
		return ExecHTTPProxy400JSONResponse{Code: INVALIDARGUMENT, Message: "resource kind must be http_api"}, nil
	}

	reqSummary := strings.ToUpper(string(request.Body.Method)) + " " + strings.TrimSpace(request.Body.Path)
	resolvedURL, actionClass, normMethod, valErr := httpproxy.ValidateTargetAndMethod(res.BaseURL, string(request.Body.Method), request.Body.Path)
	if valErr != nil {
		if errors.Is(valErr, httpproxy.ErrInvalidRequest) {
			s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "http_api", string(request.Body.Method), reqSummary, "policy_blocked", "", valErr.Error(), started)
			return ExecHTTPProxy400JSONResponse{Code: INVALIDARGUMENT, Message: valErr.Error()}, nil
		}
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "http_api", string(request.Body.Method), reqSummary, "policy_blocked", "", valErr.Error(), started)
		return ExecHTTPProxy403JSONResponse{Code: POLICYBLOCKED, Message: valErr.Error()}, nil
	}

	requiredAction := acl.ActionView
	if actionClass == "write" {
		requiredAction = acl.ActionWrite
	}
	nodePath := res.PermissionNodePath
	if nodePath == "" {
		nodePath = "/team/resources"
	}
	if _, checkStatus, checkErr := s.authorizeTeamAction(ctx, teamID, user.ID, nodePath, requiredAction); checkStatus != http.StatusOK {
		if checkStatus == http.StatusServiceUnavailable {
			s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "http_api", normMethod, reqSummary, "source_unavailable", resolvedURL, checkErr.Message, started)
			return ExecHTTPProxy503JSONResponse(checkErr), nil
		}
		decision := "acl_denied"
		if checkErr.Code == APPROVALREQUIRED {
			decision = "approval_required"
		}
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "http_api", normMethod, reqSummary, decision, resolvedURL, checkErr.Message, started)
		return ExecHTTPProxy403JSONResponse(checkErr), nil
	}

	pol := parseResourcePolicyJSON(res.PolicyJSON)
	proxyResp, execErr := s.httpProxyExecutor.Do(ctx, httpproxy.Request{
		BaseURL:         res.BaseURL,
		Method:          normMethod,
		Path:            request.Body.Path,
		Body:            derefString(request.Body.Body),
		ContentType:     derefString(request.Body.ContentType),
		EncryptedSecret: res.EncryptedSecret,
		AuthHeaderName:  pol.AuthHeaderName,
		AuthScheme:      pol.AuthScheme,
	})
	if execErr != nil {
		if errors.Is(execErr, httpproxy.ErrPolicyBlocked) {
			s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "http_api", normMethod, reqSummary, "policy_blocked", resolvedURL, execErr.Error(), started)
			return ExecHTTPProxy403JSONResponse{Code: POLICYBLOCKED, Message: execErr.Error()}, nil
		}
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "http_api", normMethod, reqSummary, "source_unavailable", resolvedURL, execErr.Error(), started)
		return ExecHTTPProxy503JSONResponse{Code: SOURCEUNAVAILABLE, Message: execErr.Error()}, nil
	}

	s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "http_api", normMethod, reqSummary, "allowed", resolvedURL, "", started)
	return ExecHTTPProxy200JSONResponse{
		ResourceId: parseOpenAPIUUID(resourceID),
		Method:     normMethod,
		Path:       strings.TrimSpace(request.Body.Path),
		StatusCode: proxyResp.StatusCode,
		Headers:    proxyResp.Headers,
		Body:       proxyResp.Body,
		DurationMs: time.Since(started).Milliseconds(),
	}, nil
}

// ListProxyAuditLogs lists recent proxy execution and policy audit records for a team space.
func (s *Server) ListProxyAuditLogs(ctx context.Context, request ListProxyAuditLogsRequestObject) (ListProxyAuditLogsResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListProxyAuditLogs401JSONResponse(errBody), nil
		}
		return ListProxyAuditLogs503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/resources", acl.ActionView, "team_space_core")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListProxyAuditLogs503JSONResponse(aclErr), nil
		}
		return ListProxyAuditLogs403JSONResponse(aclErr), nil
	}

	var kind string
	if request.Params.Kind != nil {
		if !request.Params.Kind.Valid() {
			return ListProxyAuditLogs400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid audit kind filter"}, nil
		}
		kind = string(*request.Params.Kind)
	}
	var resourceID string
	if request.Params.ResourceId != nil {
		resourceID = request.Params.ResourceId.String()
		res, resErr := s.repo.GetManagedResource(ctx, teamID, resourceID)
		if resErr != nil {
			if errors.Is(resErr, store.ErrNotFound) {
				return ListProxyAuditLogs404JSONResponse{Code: NOTFOUND, Message: "managed resource not found"}, nil
			}
			return ListProxyAuditLogs503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		nodePath := res.PermissionNodePath
		if nodePath == "" {
			nodePath = "/team/resources"
		}
		if _, checkStatus, checkErr := s.authorizeTeamAction(ctx, teamID, user.ID, nodePath, acl.ActionView); checkStatus != http.StatusOK {
			if checkStatus == http.StatusServiceUnavailable {
				return ListProxyAuditLogs503JSONResponse(checkErr), nil
			}
			return ListProxyAuditLogs403JSONResponse(checkErr), nil
		}
	}
	limit := int32(50)
	if request.Params.Limit != nil {
		limit = *request.Params.Limit
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}

	fetchLimit := limit
	var nodePathByResourceID map[string]string
	if resourceID == "" {
		resources, listErr := s.repo.ListManagedResources(ctx, teamID)
		if listErr != nil {
			return ListProxyAuditLogs503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		nodePathByResourceID = make(map[string]string, len(resources))
		for _, r := range resources {
			nodePath := r.PermissionNodePath
			if nodePath == "" {
				nodePath = "/team/resources"
			}
			nodePathByResourceID[r.ID] = nodePath
		}
		fetchLimit = limit * 4
		if fetchLimit > 200 {
			fetchLimit = 200
		}
	}

	rows, err := s.repo.ListProxyAuditLogs(ctx, store.ListProxyAuditLogsParams{
		TeamID:     teamID,
		Kind:       kind,
		ResourceID: resourceID,
		Limit:      fetchLimit,
	})
	if err != nil {
		if errors.Is(err, store.ErrInvalidInput) {
			return ListProxyAuditLogs400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid audit log filter"}, nil
		}
		return ListProxyAuditLogs503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	items := make([]ProxyAuditLog, 0, len(rows))
	allowedCache := make(map[string]bool)
	for _, row := range rows {
		if resourceID == "" && row.ResourceID != "" {
			nodePath, ok := nodePathByResourceID[row.ResourceID]
			if !ok {
				continue
			}
			allowed, seen := allowedCache[nodePath]
			if !seen {
				dec, checkErr := s.aclEngine.Check(ctx, teamID, member.ID, acl.Node{Path: nodePath}, acl.ActionView)
				if checkErr != nil || dec.Reason == acl.ReasonSourceUnavailable {
					return ListProxyAuditLogs503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "authorization source unavailable"}, nil
				}
				allowed = dec.Allowed
				allowedCache[nodePath] = allowed
			}
			if !allowed {
				continue
			}
		}
		items = append(items, toAPIProxyAuditLog(row))
		if int32(len(items)) >= limit {
			break
		}
	}
	return ListProxyAuditLogs200JSONResponse{Items: items}, nil
}

func validateManagedResourceFields(kind, targetHost string, baseURL *string) string {
	switch kind {
	case "ssh":
		if strings.TrimSpace(targetHost) == "" {
			return "targetHost is required for ssh resources"
		}
	case "sql":
		if strings.TrimSpace(targetHost) == "" {
			return "targetHost is required for sql resources"
		}
	case "container":
		if strings.TrimSpace(*baseURL) != "" {
			clean, err := localllm.ValidateEndpointURL(*baseURL)
			if err != nil {
				return err.Error()
			}
			*baseURL = clean
		}
	case "http_api":
		clean, err := modelauth.ValidateSafeHTTPURL(*baseURL, true)
		if err != nil || strings.TrimSpace(clean) == "" {
			return "valid SSRF-safe baseUrl is required for http_api resources"
		}
		*baseURL = strings.TrimRight(clean, "/")
	}
	return ""
}

func derefString(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}

func derefInt32(p *int32) int32 {
	if p == nil {
		return 0
	}
	return *p
}
