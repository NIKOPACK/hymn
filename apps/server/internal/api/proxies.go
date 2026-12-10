package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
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
		RequestSummary:   sanitizeAuditError(rec.RequestSummary),
		Decision:         ProxyAuditDecision(rec.Decision),
		RewrittenSummary: sanitizeAuditError(rec.RewrittenSummary),
		ErrorMessage:     sanitizeAuditError(rec.ErrorMessage),
		DurationMs:       rec.DurationMS,
		CreatedAt:        rec.CreatedAt,
	}
}

func (s *Server) auditProxyEvent(
	ctx context.Context,
	teamID string,
	resourceID string,
	memberID string,
	nodePath string,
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
	if _, auditErr := s.repo.InsertProxyAuditLog(ctx, store.CreateProxyAuditLogParams{
		TeamID:             teamID,
		ResourceID:         resourceID,
		MemberID:           memberID,
		PermissionNodePath: strings.TrimSpace(nodePath),
		Kind:               kind,
		Action:             action,
		RequestSummary:     truncateSummary(reqSummary, 512),
		Decision:           decision,
		RewrittenSummary:   truncateSummary(rewrittenSummary, 512),
		ErrorMessage:       truncateSummary(sanitizeAuditError(errMsg), 512),
		DurationMS:         time.Since(startedAt).Milliseconds(),
	}); auditErr != nil {
		slog.WarnContext(ctx, "failed to persist proxy audit log", "team_id", teamID, "kind", kind, "action", action, "error", auditErr)
	}
}

func truncateSummary(s string, maxLen int) string {
	trimmed := strings.TrimSpace(s)
	if len(trimmed) <= maxLen {
		return trimmed
	}
	return trimmed[:maxLen]
}

func capabilityForManagedResourceKind(kind string) string {
	switch kind {
	case "ssh":
		return "ssh_secret_proxy"
	case "sql":
		return "sql_secret_proxy"
	case "container":
		return "container_action_proxy"
	case "http_api":
		return "model_auth_core"
	default:
		return "access_resource_map"
	}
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
	member, aclStatus, aclErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team", acl.ActionView)
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListManagedResources503JSONResponse(aclErr), nil
		}
		return ListManagedResources403JSONResponse(aclErr), nil
	}
	if capStatus, capErr := s.requireAnyTeamCapability(ctx, teamID, "access_resource_map", "ssh_secret_proxy", "sql_secret_proxy", "container_action_proxy", "model_auth_core"); capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return ListManagedResources503JSONResponse(capErr), nil
		}
		return ListManagedResources403JSONResponse(capErr), nil
	}

	rows, err := s.repo.ListManagedResources(ctx, teamID)
	if err != nil {
		return ListManagedResources503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	items := make([]ManagedResource, 0, len(rows))
	for _, row := range rows {
		nodePath := strings.TrimSpace(row.PermissionNodePath)
		if nodePath == "" {
			continue
		}
		dec, checkErr := s.aclEngine.Check(ctx, teamID, member.ID, acl.Node{Path: nodePath}, acl.ActionView)
		if checkErr != nil || dec.Reason == acl.ReasonSourceUnavailable {
			return ListManagedResources503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "authorization source unavailable"}, nil
		}
		if dec.Allowed {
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

	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, parentPath, acl.ActionManage, capabilityForManagedResourceKind(string(request.Body.Kind)))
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

	if _, aclStatus, aclErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team/resources", acl.ActionView); aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return UpdateManagedResource503JSONResponse(aclErr), nil
		}
		return UpdateManagedResource403JSONResponse(aclErr), nil
	}
	if capStatus, capErr := s.requireAnyTeamCapability(ctx, teamID, "access_resource_map", "ssh_secret_proxy", "sql_secret_proxy", "container_action_proxy", "model_auth_core"); capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return UpdateManagedResource503JSONResponse(capErr), nil
		}
		return UpdateManagedResource403JSONResponse(capErr), nil
	}

	existing, err := s.repo.GetManagedResource(ctx, teamID, resourceID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return UpdateManagedResource404JSONResponse{Code: NOTFOUND, Message: "managed resource not found"}, nil
		}
		return UpdateManagedResource503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if capStatus, capErr := s.requireTeamCapability(ctx, teamID, capabilityForManagedResourceKind(existing.Kind)); capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return UpdateManagedResource503JSONResponse(capErr), nil
		}
		return UpdateManagedResource403JSONResponse(capErr), nil
	}

	nodePath := strings.TrimSpace(existing.PermissionNodePath)
	if nodePath == "" {
		nodePath = "/team/governance/acl"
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

	if _, aclStatus, aclErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team/resources", acl.ActionView); aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return DeleteManagedResource503JSONResponse(aclErr), nil
		}
		return DeleteManagedResource403JSONResponse(aclErr), nil
	}
	if capStatus, capErr := s.requireAnyTeamCapability(ctx, teamID, "access_resource_map", "ssh_secret_proxy", "sql_secret_proxy", "container_action_proxy", "model_auth_core"); capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return DeleteManagedResource503JSONResponse(capErr), nil
		}
		return DeleteManagedResource403JSONResponse(capErr), nil
	}

	existing, err := s.repo.GetManagedResource(ctx, teamID, resourceID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return DeleteManagedResource404JSONResponse{Code: NOTFOUND, Message: "managed resource not found"}, nil
		}
		return DeleteManagedResource503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if capStatus, capErr := s.requireTeamCapability(ctx, teamID, capabilityForManagedResourceKind(existing.Kind)); capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return DeleteManagedResource503JSONResponse(capErr), nil
		}
		return DeleteManagedResource403JSONResponse(capErr), nil
	}

	nodePath := strings.TrimSpace(existing.PermissionNodePath)
	if nodePath == "" {
		nodePath = "/team/governance/acl"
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
	nodePath := strings.TrimSpace(res.PermissionNodePath)
	if nodePath == "" {
		msg := "managed resource has no bound permission node and is suspended"
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "", "ssh", "exec", sanitizeSSHForAudit(cmd, nil), "acl_denied", "", msg, started)
		return ExecSSHProxy403JSONResponse{Code: ACLDENIED, Message: msg}, nil
	}

	verdict, valErr := sshproxy.ValidateCommand(cmd, member.IsOwner)
	if valErr != nil {
		auditCmd := sanitizeSSHForAudit(cmd, nil)
		if errors.Is(valErr, sshproxy.ErrInvalidCommand) {
			s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "ssh", "exec", auditCmd, "policy_blocked", "", valErr.Error(), started)
			return ExecSSHProxy400JSONResponse{Code: INVALIDARGUMENT, Message: valErr.Error()}, nil
		}
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "ssh", "exec", auditCmd, "policy_blocked", "", valErr.Error(), started)
		return ExecSSHProxy403JSONResponse{Code: POLICYBLOCKED, Message: valErr.Error()}, nil
	}

	auditCmd := sanitizeSSHForAudit(cmd, verdict.Tokens)
	pol := parseResourcePolicyJSON(res.PolicyJSON)
	if len(pol.AllowedCommands) > 0 && !sshproxy.MatchesAllowedCommands(verdict.Tokens, pol.AllowedCommands) {
		msg := "command is not permitted by resource allowedCommands policy"
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "ssh", verdict.ActionClass, auditCmd, "policy_blocked", auditCmd, msg, started)
		return ExecSSHProxy403JSONResponse{Code: POLICYBLOCKED, Message: msg}, nil
	}

	requiredAction := acl.ActionView
	if verdict.ActionClass == "write" {
		requiredAction = acl.ActionWrite
	}
	if _, checkStatus, checkErr := s.authorizeTeamAction(ctx, teamID, user.ID, nodePath, requiredAction); checkStatus != http.StatusOK {
		if checkStatus == http.StatusServiceUnavailable {
			s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "ssh", verdict.ActionClass, auditCmd, "source_unavailable", "", checkErr.Message, started)
			return ExecSSHProxy503JSONResponse(checkErr), nil
		}
		if checkErr.Code == APPROVALREQUIRED {
			hrEnabled, capErr := s.repo.IsCapabilityEnabled(ctx, teamID, "high_risk_approval")
			if capErr != nil {
				return ExecSSHProxy503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to verify high_risk_approval capability"}, nil
			}
			if hrEnabled {
				pendingResp, pendStatus, pendErr := s.enqueueHighRiskApproval(
					ctx, teamID, member, res, nodePath,
					"ssh", "ssh", verdict.ActionClass, auditCmd, auditCmd,
					sshApprovalPayload{Command: cmd},
					request.Body.WorkspaceId, request.Body.RequesterHarness, request.Body.TimeoutSeconds,
					started,
				)
				switch pendStatus {
				case http.StatusAccepted:
					return ExecSSHProxy202JSONResponse(pendingResp), nil
				case http.StatusBadRequest:
					return ExecSSHProxy400JSONResponse(pendErr), nil
				case http.StatusForbidden:
					return ExecSSHProxy403JSONResponse(pendErr), nil
				default:
					return ExecSSHProxy503JSONResponse(pendErr), nil
				}
			}
		}
		decision := "acl_denied"
		if checkErr.Code == APPROVALREQUIRED {
			decision = "approval_required"
		}
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "ssh", verdict.ActionClass, auditCmd, decision, "", checkErr.Message, started)
		return ExecSSHProxy403JSONResponse(checkErr), nil
	}

	execRes, execErr := s.sshExecutor.Exec(ctx, sshproxy.ExecRequest{
		Host:               res.TargetHost,
		Port:               res.TargetPort,
		Username:           res.TargetUser,
		EncryptedSecret:    res.EncryptedSecret,
		HostKeyFingerprint: res.HostKeyFingerprint,
		Command:            verdict.ShellCommand,
	})
	if execErr != nil {
		cleanErr := sanitizeAuditError(execErr.Error())
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "ssh", verdict.ActionClass, auditCmd, "source_unavailable", auditCmd, cleanErr, started)
		return ExecSSHProxy503JSONResponse{Code: SOURCEUNAVAILABLE, Message: cleanErr}, nil
	}

	s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "ssh", verdict.ActionClass, auditCmd, "allowed", auditCmd, "", started)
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
	auditRawSQL := sanitizeSQLForAudit(rawSQL)
	nodePath := strings.TrimSpace(res.PermissionNodePath)
	if nodePath == "" {
		msg := "managed resource has no bound permission node and is suspended"
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "", "sql", "query", auditRawSQL, "acl_denied", "", msg, started)
		return QuerySQLProxy403JSONResponse{Code: ACLDENIED, Message: msg}, nil
	}

	analysis, astErr := sqlast.AnalyzeAndRewrite(rawSQL, maxRows, false)
	if astErr != nil {
		if errors.Is(astErr, sqlast.ErrInvalidSQL) {
			s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "sql", "query", auditRawSQL, "policy_blocked", "", astErr.Error(), started)
			return QuerySQLProxy400JSONResponse{Code: INVALIDARGUMENT, Message: astErr.Error()}, nil
		}
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "sql", "query", auditRawSQL, "policy_blocked", "", astErr.Error(), started)
		return QuerySQLProxy403JSONResponse{Code: POLICYBLOCKED, Message: astErr.Error()}, nil
	}

	auditRewrittenSQL := sanitizeSQLForAudit(analysis.RewrittenSQL)
	if !analysis.IsReadOnly && pol.ReadOnly {
		msg := "resource policy restricts SQL proxy to read-only queries"
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "sql", analysis.StatementKind, auditRawSQL, "policy_blocked", "", msg, started)
		return QuerySQLProxy403JSONResponse{Code: POLICYBLOCKED, Message: msg}, nil
	}

	requiredAction := acl.ActionView
	if !analysis.IsReadOnly {
		requiredAction = acl.ActionWrite
	}
	if _, checkStatus, checkErr := s.authorizeTeamAction(ctx, teamID, user.ID, nodePath, requiredAction); checkStatus != http.StatusOK {
		if checkStatus == http.StatusServiceUnavailable {
			s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "sql", analysis.StatementKind, auditRawSQL, "source_unavailable", auditRewrittenSQL, checkErr.Message, started)
			return QuerySQLProxy503JSONResponse(checkErr), nil
		}
		if checkErr.Code == APPROVALREQUIRED {
			hrEnabled, capErr := s.repo.IsCapabilityEnabled(ctx, teamID, "high_risk_approval")
			if capErr != nil {
				return QuerySQLProxy503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to verify high_risk_approval capability"}, nil
			}
			if hrEnabled {
				pendingResp, pendStatus, pendErr := s.enqueueHighRiskApproval(
					ctx, teamID, member, res, nodePath,
					"sql", "sql", analysis.StatementKind, auditRawSQL, auditRewrittenSQL,
					sqlApprovalPayload{SQL: rawSQL},
					request.Body.WorkspaceId, request.Body.RequesterHarness, request.Body.TimeoutSeconds,
					started,
				)
				switch pendStatus {
				case http.StatusAccepted:
					return QuerySQLProxy202JSONResponse(pendingResp), nil
				case http.StatusBadRequest:
					return QuerySQLProxy400JSONResponse(pendErr), nil
				case http.StatusForbidden:
					return QuerySQLProxy403JSONResponse(pendErr), nil
				default:
					return QuerySQLProxy503JSONResponse(pendErr), nil
				}
			}
		}
		decision := "acl_denied"
		if checkErr.Code == APPROVALREQUIRED {
			decision = "approval_required"
		}
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "sql", analysis.StatementKind, auditRawSQL, decision, auditRewrittenSQL, checkErr.Message, started)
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
		ReadOnly:        analysis.IsReadOnly || pol.ReadOnly,
	})
	if execErr != nil {
		cleanErr := sanitizeAuditError(execErr.Error())
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "sql", analysis.StatementKind, auditRawSQL, "source_unavailable", auditRewrittenSQL, cleanErr, started)
		return QuerySQLProxy503JSONResponse{Code: SOURCEUNAVAILABLE, Message: cleanErr}, nil
	}

	cols, maskedRows, maskedCols := sqlast.MaskRowsWithProvenance(qr.Columns, qr.SourceColumns, qr.Rows, pol.MaskedColumns, analysis.RewrittenSQL)
	if maskedCols == nil {
		maskedCols = []string{}
	}
	if cols == nil {
		cols = []string{}
	}
	if maskedRows == nil {
		maskedRows = [][]any{}
	}

	s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "sql", analysis.StatementKind, auditRawSQL, "allowed", auditRewrittenSQL, "", started)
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
	nodePath := strings.TrimSpace(res.PermissionNodePath)
	if nodePath == "" {
		msg := "managed resource has no bound permission node and is suspended"
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "", "container", string(request.Body.Action), reqSummary, "acl_denied", "", msg, started)
		return ExecContainerProxy403JSONResponse{Code: ACLDENIED, Message: msg}, nil
	}

	verdict, valErr := containerproxy.ValidateAction(request.Body.ContainerName, containerproxy.Action(request.Body.Action), pol.AllowedContainers)
	if valErr != nil {
		if errors.Is(valErr, containerproxy.ErrInvalidRequest) {
			s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "container", string(request.Body.Action), reqSummary, "policy_blocked", "", valErr.Error(), started)
			return ExecContainerProxy400JSONResponse{Code: INVALIDARGUMENT, Message: valErr.Error()}, nil
		}
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "container", string(request.Body.Action), reqSummary, "policy_blocked", "", valErr.Error(), started)
		return ExecContainerProxy403JSONResponse{Code: POLICYBLOCKED, Message: valErr.Error()}, nil
	}

	imageTag := derefString(request.Body.ImageTag)
	if verdict.Action == containerproxy.ActionRollingUpdate {
		validatedTag, tagErr := containerproxy.ValidateImageTag(imageTag)
		if tagErr != nil {
			s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "container", string(verdict.Action), reqSummary, "policy_blocked", "", tagErr.Error(), started)
			return ExecContainerProxy400JSONResponse{Code: INVALIDARGUMENT, Message: tagErr.Error()}, nil
		}
		imageTag = validatedTag
		reqSummary = string(verdict.Action) + " " + verdict.ContainerName + " -> " + imageTag
	} else {
		reqSummary = string(verdict.Action) + " " + verdict.ContainerName
	}

	requiredAction := acl.ActionView
	if verdict.ActionClass == "write" {
		requiredAction = acl.ActionWrite
	}
	if _, checkStatus, checkErr := s.authorizeTeamAction(ctx, teamID, user.ID, nodePath, requiredAction); checkStatus != http.StatusOK {
		if checkStatus == http.StatusServiceUnavailable {
			s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "container", string(verdict.Action), reqSummary, "source_unavailable", "", checkErr.Message, started)
			return ExecContainerProxy503JSONResponse(checkErr), nil
		}
		if checkErr.Code == APPROVALREQUIRED {
			hrEnabled, capErr := s.repo.IsCapabilityEnabled(ctx, teamID, "high_risk_approval")
			if capErr != nil {
				return ExecContainerProxy503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to verify high_risk_approval capability"}, nil
			}
			if hrEnabled {
				pendingResp, pendStatus, pendErr := s.enqueueHighRiskApproval(
					ctx, teamID, member, res, nodePath,
					"container", "container", string(verdict.Action), reqSummary, verdict.ContainerName,
					containerApprovalPayload{
						ContainerName: verdict.ContainerName,
						Action:        string(verdict.Action),
						ImageTag:      imageTag,
						TailLines:     derefInt32(request.Body.TailLines),
					},
					request.Body.WorkspaceId, request.Body.RequesterHarness, request.Body.TimeoutSeconds,
					started,
				)
				switch pendStatus {
				case http.StatusAccepted:
					return ExecContainerProxy202JSONResponse(pendingResp), nil
				case http.StatusBadRequest:
					return ExecContainerProxy400JSONResponse(pendErr), nil
				case http.StatusForbidden:
					return ExecContainerProxy403JSONResponse(pendErr), nil
				default:
					return ExecContainerProxy503JSONResponse(pendErr), nil
				}
			}
		}
		decision := "acl_denied"
		if checkErr.Code == APPROVALREQUIRED {
			decision = "approval_required"
		}
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "container", string(verdict.Action), reqSummary, decision, "", checkErr.Message, started)
		return ExecContainerProxy403JSONResponse(checkErr), nil
	}

	execRes, execErr := s.containerExecutor.Execute(ctx, containerproxy.ActionRequest{
		BaseURL:       res.BaseURL,
		ContainerName: verdict.ContainerName,
		Action:        verdict.Action,
		ImageTag:      imageTag,
		TailLines:     derefInt32(request.Body.TailLines),
	})
	if execErr != nil {
		cleanErr := sanitizeAuditError(execErr.Error())
		if errors.Is(execErr, containerproxy.ErrInvalidRequest) {
			s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "container", string(verdict.Action), reqSummary, "policy_blocked", "", cleanErr, started)
			return ExecContainerProxy400JSONResponse{Code: INVALIDARGUMENT, Message: cleanErr}, nil
		}
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "container", string(verdict.Action), reqSummary, "source_unavailable", "", cleanErr, started)
		return ExecContainerProxy503JSONResponse{Code: SOURCEUNAVAILABLE, Message: cleanErr}, nil
	}

	s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "container", string(verdict.Action), reqSummary, "allowed", verdict.ContainerName, "", started)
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

	reqSummary, _ := sanitizeHTTPForAudit(string(request.Body.Method), request.Body.Path, "")
	nodePath := strings.TrimSpace(res.PermissionNodePath)
	if nodePath == "" {
		msg := "managed resource has no bound permission node and is suspended"
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, "", "http_api", strings.ToUpper(string(request.Body.Method)), reqSummary, "acl_denied", "", msg, started)
		return ExecHTTPProxy403JSONResponse{Code: ACLDENIED, Message: msg}, nil
	}

	resolvedURL, actionClass, normMethod, valErr := httpproxy.ValidateTargetAndMethod(res.BaseURL, string(request.Body.Method), request.Body.Path)
	if valErr != nil {
		if errors.Is(valErr, httpproxy.ErrInvalidRequest) {
			s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "http_api", string(request.Body.Method), reqSummary, "policy_blocked", "", valErr.Error(), started)
			return ExecHTTPProxy400JSONResponse{Code: INVALIDARGUMENT, Message: valErr.Error()}, nil
		}
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "http_api", string(request.Body.Method), reqSummary, "policy_blocked", "", valErr.Error(), started)
		return ExecHTTPProxy403JSONResponse{Code: POLICYBLOCKED, Message: valErr.Error()}, nil
	}
	reqSummary, cleanResolvedURL := sanitizeHTTPForAudit(normMethod, request.Body.Path, resolvedURL)

	requiredAction := acl.ActionView
	if actionClass == "write" {
		requiredAction = acl.ActionWrite
	}
	if _, checkStatus, checkErr := s.authorizeTeamAction(ctx, teamID, user.ID, nodePath, requiredAction); checkStatus != http.StatusOK {
		if checkStatus == http.StatusServiceUnavailable {
			s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "http_api", normMethod, reqSummary, "source_unavailable", cleanResolvedURL, checkErr.Message, started)
			return ExecHTTPProxy503JSONResponse(checkErr), nil
		}
		if checkErr.Code == APPROVALREQUIRED {
			hrEnabled, capErr := s.repo.IsCapabilityEnabled(ctx, teamID, "high_risk_approval")
			if capErr != nil {
				return ExecHTTPProxy503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to verify high_risk_approval capability"}, nil
			}
			if hrEnabled {
				pendingResp, pendStatus, pendErr := s.enqueueHighRiskApproval(
					ctx, teamID, member, res, nodePath,
					"http", "http_api", normMethod, reqSummary, cleanResolvedURL,
					httpApprovalPayload{
						Method:      normMethod,
						Path:        strings.TrimSpace(request.Body.Path),
						Body:        derefString(request.Body.Body),
						ContentType: derefString(request.Body.ContentType),
					},
					request.Body.WorkspaceId, request.Body.RequesterHarness, request.Body.TimeoutSeconds,
					started,
				)
				switch pendStatus {
				case http.StatusAccepted:
					return ExecHTTPProxy202JSONResponse(pendingResp), nil
				case http.StatusBadRequest:
					return ExecHTTPProxy400JSONResponse(pendErr), nil
				case http.StatusForbidden:
					return ExecHTTPProxy403JSONResponse(pendErr), nil
				default:
					return ExecHTTPProxy503JSONResponse(pendErr), nil
				}
			}
		}
		decision := "acl_denied"
		if checkErr.Code == APPROVALREQUIRED {
			decision = "approval_required"
		}
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "http_api", normMethod, reqSummary, decision, cleanResolvedURL, checkErr.Message, started)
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
		cleanErr := sanitizeAuditError(execErr.Error())
		if errors.Is(execErr, httpproxy.ErrPolicyBlocked) {
			s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "http_api", normMethod, reqSummary, "policy_blocked", cleanResolvedURL, cleanErr, started)
			return ExecHTTPProxy403JSONResponse{Code: POLICYBLOCKED, Message: cleanErr}, nil
		}
		s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "http_api", normMethod, reqSummary, "source_unavailable", cleanResolvedURL, cleanErr, started)
		return ExecHTTPProxy503JSONResponse{Code: SOURCEUNAVAILABLE, Message: cleanErr}, nil
	}

	s.auditProxyEvent(ctx, teamID, resourceID, member.ID, nodePath, "http_api", normMethod, reqSummary, "allowed", cleanResolvedURL, "", started)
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
	member, aclStatus, aclErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team/resources", acl.ActionView)
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListProxyAuditLogs503JSONResponse(aclErr), nil
		}
		return ListProxyAuditLogs403JSONResponse(aclErr), nil
	}
	if capStatus, capErr := s.requireAnyTeamCapability(ctx, teamID, "access_resource_map", "ssh_secret_proxy", "sql_secret_proxy", "container_action_proxy", "model_auth_core"); capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return ListProxyAuditLogs503JSONResponse(capErr), nil
		}
		return ListProxyAuditLogs403JSONResponse(capErr), nil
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
		nodePath := strings.TrimSpace(res.PermissionNodePath)
		if nodePath == "" {
			return ListProxyAuditLogs403JSONResponse{Code: ACLDENIED, Message: "managed resource has no bound permission node"}, nil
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

	govDec, govErr := s.aclEngine.Check(ctx, teamID, member.ID, acl.Node{Path: "/team/governance/acl"}, acl.ActionManage)
	if govErr != nil || govDec.Reason == acl.ReasonSourceUnavailable {
		return ListProxyAuditLogs503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "authorization source unavailable"}, nil
	}
	canManageGov := govDec.Allowed

	fetchLimit := limit
	var nodePathByResourceID map[string]string
	if resourceID == "" {
		resources, listErr := s.repo.ListManagedResources(ctx, teamID)
		if listErr != nil {
			return ListProxyAuditLogs503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		nodePathByResourceID = make(map[string]string, len(resources))
		for _, r := range resources {
			nodePathByResourceID[r.ID] = strings.TrimSpace(r.PermissionNodePath)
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
	checkNodeView := func(path string) (bool, bool) {
		if allowed, seen := allowedCache[path]; seen {
			return allowed, true
		}
		dec, checkErr := s.aclEngine.Check(ctx, teamID, member.ID, acl.Node{Path: path}, acl.ActionView)
		if checkErr != nil || dec.Reason == acl.ReasonSourceUnavailable {
			return false, false
		}
		allowedCache[path] = dec.Allowed
		return dec.Allowed, true
	}

	for _, row := range rows {
		if resourceID == "" {
			if row.Kind == "model_budget" {
				allowed, ok := checkNodeView("/team/workspaces")
				if !ok {
					return ListProxyAuditLogs503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "authorization source unavailable"}, nil
				}
				if !allowed {
					continue
				}
			} else if row.ResourceID != "" {
				nodePath, ok := nodePathByResourceID[row.ResourceID]
				if !ok || nodePath == "" {
					if !canManageGov {
						continue
					}
				} else {
					allowed, checkOK := checkNodeView(nodePath)
					if !checkOK {
						return ListProxyAuditLogs503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "authorization source unavailable"}, nil
					}
					if !allowed {
						continue
					}
				}
			} else {
				// Deleted resource (resource_id IS NULL): fail closed unless governance admin (and node path still visible if recorded).
				if !canManageGov {
					continue
				}
				if row.PermissionNodePath != "" {
					allowed, checkOK := checkNodeView(row.PermissionNodePath)
					if !checkOK {
						return ListProxyAuditLogs503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "authorization source unavailable"}, nil
					}
					if !allowed {
						continue
					}
				}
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
