package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/containerproxy"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/httpproxy"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/sqlast"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/sqlproxy"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/sshproxy"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
	openapi_types "github.com/oapi-codegen/runtime/types"
)

type sshApprovalPayload struct {
	Command           string `json:"command"`
	TargetFingerprint string `json:"targetFingerprint,omitempty"`
}

type sqlApprovalPayload struct {
	SQL               string `json:"sql"`
	TargetFingerprint string `json:"targetFingerprint,omitempty"`
}

type containerApprovalPayload struct {
	ContainerName     string `json:"containerName"`
	Action            string `json:"action"`
	ImageTag          string `json:"imageTag,omitempty"`
	TailLines         int32  `json:"tailLines,omitempty"`
	TargetFingerprint string `json:"targetFingerprint,omitempty"`
}

type httpApprovalPayload struct {
	Method            string `json:"method"`
	Path              string `json:"path"`
	Body              string `json:"body,omitempty"`
	ContentType       string `json:"contentType,omitempty"`
	TargetFingerprint string `json:"targetFingerprint,omitempty"`
}

func computeResourceTargetFingerprint(res store.ManagedResourceRecord) string {
	raw := strings.Join([]string{
		strings.TrimSpace(res.Kind),
		strings.TrimSpace(res.TargetHost),
		fmt.Sprintf("%d", res.TargetPort),
		strings.TrimSpace(res.TargetUser),
		strings.TrimSpace(res.TargetDatabase),
		strings.TrimSpace(res.BaseURL),
		strings.TrimSpace(res.HostKeyFingerprint),
		strings.TrimSpace(res.PermissionNodePath),
	}, "\x00")
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func attachTargetFingerprint(payload any, fp string) any {
	switch p := payload.(type) {
	case sshApprovalPayload:
		p.TargetFingerprint = fp
		return p
	case sqlApprovalPayload:
		p.TargetFingerprint = fp
		return p
	case containerApprovalPayload:
		p.TargetFingerprint = fp
		return p
	case httpApprovalPayload:
		p.TargetFingerprint = fp
		return p
	default:
		return payload
	}
}

func extractTargetFingerprint(kind, plainJSON string) string {
	switch kind {
	case "ssh":
		var p sshApprovalPayload
		if json.Unmarshal([]byte(plainJSON), &p) == nil {
			return p.TargetFingerprint
		}
	case "sql":
		var p sqlApprovalPayload
		if json.Unmarshal([]byte(plainJSON), &p) == nil {
			return p.TargetFingerprint
		}
	case "container":
		var p containerApprovalPayload
		if json.Unmarshal([]byte(plainJSON), &p) == nil {
			return p.TargetFingerprint
		}
	case "http":
		var p httpApprovalPayload
		if json.Unmarshal([]byte(plainJSON), &p) == nil {
			return p.TargetFingerprint
		}
	}
	return ""
}

func auditKindForApproval(kind string) string {
	if kind == "http" {
		return "http_api"
	}
	return kind
}

func proxyCapabilityForApprovalKind(kind string) string {
	switch kind {
	case "ssh":
		return "ssh_secret_proxy"
	case "sql":
		return "sql_secret_proxy"
	case "container":
		return "container_action_proxy"
	case "http":
		return "model_auth_core"
	default:
		return "high_risk_approval"
	}
}

func toAPIApprovalRequest(rec store.ApprovalRequestRecord, canDecide, canExecute bool) ApprovalRequest {
	var decidedByName *string
	if strings.TrimSpace(rec.DecidedByName) != "" {
		name := rec.DecidedByName
		decidedByName = &name
	}
	return ApprovalRequest{
		Id:                  parseOpenAPIUUID(rec.ID),
		TeamId:              parseOpenAPIUUID(rec.TeamID),
		ResourceId:          parseOptionalOpenAPIUUID(rec.ResourceID),
		ResourceName:        rec.ResourceName,
		PermissionNodePath:  rec.PermissionNodePath,
		Kind:                ApprovalRequestKind(rec.Kind),
		RequesterMemberId:   parseOpenAPIUUID(rec.RequesterMemberID),
		RequesterName:       rec.RequesterName,
		WorkspaceId:         parseOptionalOpenAPIUUID(rec.WorkspaceID),
		RequesterHarness:    rec.RequesterHarness,
		ActionSummary:       rec.ActionSummary,
		Status:              ApprovalRequestStatus(rec.Status),
		TimeoutSeconds:      rec.TimeoutSeconds,
		ExpiresAt:           rec.ExpiresAt,
		DecidedByMemberId:   parseOptionalOpenAPIUUID(rec.DecidedByMemberID),
		DecidedByName:       decidedByName,
		DecisionNote:        rec.DecisionNote,
		DecidedAt:           rec.DecidedAt,
		ExecutedAt:          rec.ExecutedAt,
		ExecutionStatus:     ApprovalExecutionStatus(rec.ExecutionStatus),
		ExecutionResultJson: rec.ExecutionResultJSON,
		CanDecide:           canDecide,
		CanExecute:          canExecute,
		CreatedAt:           rec.CreatedAt,
		UpdatedAt:           rec.UpdatedAt,
	}
}

func computeApprovalCapabilities(
	rec store.ApprovalRequestRecord,
	caller store.TeamMemberRecord,
	hasManage bool,
	now time.Time,
) (visible bool, canDecide bool, canExecute bool) {
	isRequester := rec.RequesterMemberID == caller.ID
	if !isRequester && !hasManage {
		return false, false, false
	}
	notExpired := rec.ExpiresAt.After(now)
	if rec.Status == "pending" && notExpired {
		canDecide = hasManage && caller.MemberType != "bot" && (caller.IsOwner || !isRequester)
	}
	if rec.Status == "approved" && notExpired {
		canExecute = isRequester || hasManage
	}
	return true, canDecide, canExecute
}

func (s *Server) expireAndAuditStaleApprovals(ctx context.Context, teamID string) error {
	if s.repo == nil {
		return store.ErrDatabaseUnavailable
	}
	now := s.now().UTC()
	expiredRows, err := s.repo.ExpireStaleApprovalRequests(ctx, teamID, now)
	if err != nil {
		return err
	}
	for _, row := range expiredRows {
		s.auditProxyEvent(
			ctx,
			teamID,
			row.ResourceID,
			row.RequesterMemberID,
			row.PermissionNodePath,
			auditKindForApproval(row.Kind),
			"approval_expire",
			"approvalId="+row.ID+" "+row.ActionSummary,
			"approval_expired",
			"",
			"approval request expired and failed closed",
			now,
		)
	}
	return nil
}

func (s *Server) enqueueHighRiskApproval(
	ctx context.Context,
	teamID string,
	member store.TeamMemberRecord,
	res store.ManagedResourceRecord,
	nodePath string,
	kind string,
	auditKind string,
	auditAction string,
	actionSummary string,
	rewrittenSummary string,
	payload any,
	workspaceUUID *openapi_types.UUID,
	harnessPtr *string,
	timeoutPtr *int32,
	started time.Time,
) (ApprovalPendingResponse, int, Error) {
	workspaceID := ""
	if workspaceUUID != nil {
		ws, wsErr := s.repo.GetPersonalWorkspace(ctx, teamID, workspaceUUID.String())
		if wsErr != nil {
			if errors.Is(wsErr, store.ErrNotFound) {
				return ApprovalPendingResponse{}, http.StatusBadRequest, Error{
					Code:    INVALIDARGUMENT,
					Message: "workspaceId not found in team",
				}
			}
			return ApprovalPendingResponse{}, http.StatusServiceUnavailable, Error{
				Code:    SOURCEUNAVAILABLE,
				Message: "database unavailable",
			}
		}
		if !canControlWorkspace(member, ws) {
			return ApprovalPendingResponse{}, http.StatusForbidden, Error{
				Code:    ACLDENIED,
				Message: "cannot attach another member's workspaceId to approval request",
			}
		}
		workspaceID = ws.ID
	}

	reqHarness := ""
	if harnessPtr != nil {
		reqHarness = truncateSummary(*harnessPtr, 64)
	}

	timeoutSeconds := int32(300)
	if timeoutPtr != nil {
		timeoutSeconds = *timeoutPtr
	}
	if timeoutSeconds < 30 {
		timeoutSeconds = 30
	}
	if timeoutSeconds > 3600 {
		timeoutSeconds = 3600
	}

	payload = attachTargetFingerprint(payload, computeResourceTargetFingerprint(res))
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return ApprovalPendingResponse{}, http.StatusBadRequest, Error{
			Code:    INVALIDARGUMENT,
			Message: "failed to encode approval request payload",
		}
	}

	if s.sealer == nil {
		return ApprovalPendingResponse{}, http.StatusServiceUnavailable, Error{Code: SOURCEUNAVAILABLE, Message: "approval payload encryption unavailable"}
	}
	sealed, sealErr := s.sealer.Seal(string(payloadBytes))
	if sealErr != nil {
		return ApprovalPendingResponse{}, http.StatusServiceUnavailable, Error{Code: SOURCEUNAVAILABLE, Message: "failed to protect approval payload"}
	}
	now := s.now().UTC()
	created, err := s.repo.CreateApprovalRequest(ctx, store.CreateApprovalRequestParams{
		TeamID:             teamID,
		ResourceID:         res.ID,
		ResourceName:       res.Name,
		PermissionNodePath: nodePath,
		Kind:               kind,
		RequesterMemberID:  member.ID,
		WorkspaceID:        workspaceID,
		RequesterHarness:   reqHarness,
		ActionSummary:      truncateSummary(actionSummary, 512),
		RequestPayloadJSON: sealed,
		TimeoutSeconds:     timeoutSeconds,
		ExpiresAt:          now.Add(time.Duration(timeoutSeconds) * time.Second),
	})
	if err != nil {
		if errors.Is(err, store.ErrInvalidInput) {
			return ApprovalPendingResponse{}, http.StatusBadRequest, Error{
				Code:    INVALIDARGUMENT,
				Message: "invalid approval request parameters",
			}
		}
		return ApprovalPendingResponse{}, http.StatusServiceUnavailable, Error{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}
	}

	s.auditProxyEvent(
		ctx,
		teamID,
		res.ID,
		member.ID,
		nodePath,
		auditKind,
		auditAction,
		"approvalId="+created.ID+" "+actionSummary,
		"approval_required",
		rewrittenSummary,
		"queued for high-risk approval",
		started,
	)

	return ApprovalPendingResponse{
		Code:            string(APPROVALREQUIRED),
		Message:         "high-risk operation queued for manager approval",
		ApprovalRequest: toAPIApprovalRequest(created, false, false),
	}, http.StatusAccepted, Error{}
}

// ListApprovalRequests lists approval requests visible to the caller in a team space.
func (s *Server) ListApprovalRequests(ctx context.Context, request ListApprovalRequestsRequestObject) (ListApprovalRequestsResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListApprovalRequests401JSONResponse(errBody), nil
		}
		return ListApprovalRequests503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team", acl.ActionView, "high_risk_approval")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListApprovalRequests503JSONResponse(aclErr), nil
		}
		return ListApprovalRequests403JSONResponse(aclErr), nil
	}

	statusFilter := ""
	if request.Params.Status != nil {
		if !request.Params.Status.Valid() {
			return ListApprovalRequests400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid approval status filter"}, nil
		}
		statusFilter = string(*request.Params.Status)
	}

	if err := s.expireAndAuditStaleApprovals(ctx, teamID); err != nil {
		return ListApprovalRequests503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	rows, err := s.repo.ListApprovalRequests(ctx, store.ListApprovalRequestsParams{
		TeamID: teamID,
		Status: statusFilter,
	})
	if err != nil {
		return ListApprovalRequests503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	now := s.now().UTC()
	manageCache := make(map[string]bool)
	items := make([]ApprovalRequest, 0, len(rows))
	for _, row := range rows {
		hasManage, seen := manageCache[row.PermissionNodePath]
		if !seen {
			dec, decErr := s.aclEngine.Check(ctx, teamID, member.ID, acl.Node{Path: row.PermissionNodePath}, acl.ActionManage)
			if decErr != nil || dec.Reason == acl.ReasonSourceUnavailable {
				return ListApprovalRequests503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "authorization source unavailable"}, nil
			}
			hasManage = dec.Allowed
			manageCache[row.PermissionNodePath] = hasManage
		}
		visible, canDecide, canExecute := computeApprovalCapabilities(row, member, hasManage, now)
		if !visible {
			continue
		}
		items = append(items, toAPIApprovalRequest(row, canDecide, canExecute))
	}

	return ListApprovalRequests200JSONResponse{Items: items}, nil
}

// GetApprovalRequest returns a single high-risk approval request if visible to the caller.
func (s *Server) GetApprovalRequest(ctx context.Context, request GetApprovalRequestRequestObject) (GetApprovalRequestResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return GetApprovalRequest401JSONResponse(errBody), nil
		}
		return GetApprovalRequest503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team", acl.ActionView, "high_risk_approval")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return GetApprovalRequest503JSONResponse(aclErr), nil
		}
		return GetApprovalRequest403JSONResponse(aclErr), nil
	}

	if err := s.expireAndAuditStaleApprovals(ctx, teamID); err != nil {
		return GetApprovalRequest503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	row, err := s.repo.GetApprovalRequest(ctx, teamID, request.ApprovalId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return GetApprovalRequest404JSONResponse{Code: NOTFOUND, Message: "approval request not found"}, nil
		}
		return GetApprovalRequest503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	dec, decErr := s.aclEngine.Check(ctx, teamID, member.ID, acl.Node{Path: row.PermissionNodePath}, acl.ActionManage)
	if decErr != nil || dec.Reason == acl.ReasonSourceUnavailable {
		return GetApprovalRequest503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "authorization source unavailable"}, nil
	}

	visible, canDecide, canExecute := computeApprovalCapabilities(row, member, dec.Allowed, s.now().UTC())
	if !visible {
		return GetApprovalRequest403JSONResponse{Code: ACLDENIED, Message: "access denied for approval request"}, nil
	}

	return GetApprovalRequest200JSONResponse(toAPIApprovalRequest(row, canDecide, canExecute)), nil
}

// DecideApprovalRequest allows a subtree manager or Team Owner to approve or reject a pending high-risk request.
func (s *Server) DecideApprovalRequest(ctx context.Context, request DecideApprovalRequestRequestObject) (DecideApprovalRequestResponseObject, error) {
	started := time.Now()
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return DecideApprovalRequest401JSONResponse(errBody), nil
		}
		return DecideApprovalRequest503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team", acl.ActionView, "high_risk_approval")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return DecideApprovalRequest503JSONResponse(aclErr), nil
		}
		return DecideApprovalRequest403JSONResponse(aclErr), nil
	}

	if request.Body == nil || !request.Body.Decision.Valid() {
		return DecideApprovalRequest400JSONResponse{Code: INVALIDARGUMENT, Message: "decision must be approve or reject"}, nil
	}

	existing, err := s.repo.GetApprovalRequest(ctx, teamID, request.ApprovalId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return DecideApprovalRequest404JSONResponse{Code: NOTFOUND, Message: "approval request not found"}, nil
		}
		return DecideApprovalRequest503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	if member.MemberType == "bot" {
		return DecideApprovalRequest403JSONResponse{Code: ACLDENIED, Message: "bot members cannot approve or reject high-risk operations"}, nil
	}

	targetNodePath := strings.TrimSpace(existing.PermissionNodePath)
	if existing.ResourceID != "" {
		res, resErr := s.repo.GetManagedResource(ctx, teamID, existing.ResourceID)
		if resErr != nil {
			if errors.Is(resErr, store.ErrNotFound) {
				return DecideApprovalRequest404JSONResponse{Code: NOTFOUND, Message: "managed resource not found"}, nil
			}
			return DecideApprovalRequest503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		liveNodePath := strings.TrimSpace(res.PermissionNodePath)
		if liveNodePath == "" {
			return DecideApprovalRequest403JSONResponse{Code: ACLDENIED, Message: "managed resource has no bound permission node and is suspended"}, nil
		}
		targetNodePath = liveNodePath
	}

	dec, decErr := s.aclEngine.Check(ctx, teamID, member.ID, acl.Node{Path: targetNodePath}, acl.ActionManage)
	if decErr != nil || dec.Reason == acl.ReasonSourceUnavailable {
		return DecideApprovalRequest503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "authorization source unavailable"}, nil
	}
	if !dec.Allowed {
		return DecideApprovalRequest403JSONResponse{Code: ACLDENIED, Message: "subtree manage permission required to decide approval request"}, nil
	}

	if existing.RequesterMemberID == member.ID && !member.IsOwner {
		return DecideApprovalRequest403JSONResponse{Code: ACLDENIED, Message: "requester cannot self-approve high-risk operation"}, nil
	}

	nextStatus := "rejected"
	auditDecision := "approval_rejected"
	if request.Body.Decision == ApprovalDecisionApprove {
		nextStatus = "approved"
		auditDecision = "approval_granted"
	}

	updated, err := s.repo.DecideApprovalRequest(ctx, store.DecideApprovalRequestParams{
		TeamID:            teamID,
		ApprovalID:        existing.ID,
		DecidedByMemberID: member.ID,
		Decision:          nextStatus,
		DecisionNote:      truncateSummary(derefString(request.Body.Note), 256),
		Now:               s.now().UTC(),
	})
	if err != nil {
		if errors.Is(err, store.ErrApprovalExpired) {
			s.auditProxyEvent(
				ctx,
				teamID,
				existing.ResourceID,
				member.ID,
				existing.PermissionNodePath,
				auditKindForApproval(existing.Kind),
				"approval_decide",
				"approvalId="+existing.ID+" "+existing.ActionSummary,
				"approval_expired",
				"",
				"approval request expired before decision",
				started,
			)
			return DecideApprovalRequest409JSONResponse{Code: CONFLICT, Message: "approval request expired and failed closed"}, nil
		}
		if errors.Is(err, store.ErrConflict) {
			return DecideApprovalRequest409JSONResponse{Code: CONFLICT, Message: "approval request is no longer pending"}, nil
		}
		if errors.Is(err, store.ErrNotFound) {
			return DecideApprovalRequest404JSONResponse{Code: NOTFOUND, Message: "approval request not found"}, nil
		}
		return DecideApprovalRequest503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	s.auditProxyEvent(
		ctx,
		teamID,
		updated.ResourceID,
		member.ID,
		updated.PermissionNodePath,
		auditKindForApproval(updated.Kind),
		"approval_decide",
		"approvalId="+updated.ID+" "+updated.ActionSummary,
		auditDecision,
		updated.DecisionNote,
		"",
		started,
	)

	_, canDecide, canExecute := computeApprovalCapabilities(updated, member, dec.Allowed, s.now().UTC())
	return DecideApprovalRequest200JSONResponse(toAPIApprovalRequest(updated, canDecide, canExecute)), nil
}

// ExecuteApprovalRequest executes an approved, non-expired high-risk operation exactly once.
func (s *Server) ExecuteApprovalRequest(ctx context.Context, request ExecuteApprovalRequestRequestObject) (ExecuteApprovalRequestResponseObject, error) {
	started := time.Now()
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ExecuteApprovalRequest401JSONResponse(errBody), nil
		}
		return ExecuteApprovalRequest503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team", acl.ActionView, "high_risk_approval")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ExecuteApprovalRequest503JSONResponse(aclErr), nil
		}
		return ExecuteApprovalRequest403JSONResponse(aclErr), nil
	}

	existing, err := s.repo.GetApprovalRequest(ctx, teamID, request.ApprovalId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ExecuteApprovalRequest404JSONResponse{Code: NOTFOUND, Message: "approval request not found"}, nil
		}
		return ExecuteApprovalRequest503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	if existing.ResourceID == "" {
		return ExecuteApprovalRequest404JSONResponse{Code: NOTFOUND, Message: "managed resource no longer exists"}, nil
	}
	res, err := s.repo.GetManagedResource(ctx, teamID, existing.ResourceID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ExecuteApprovalRequest404JSONResponse{Code: NOTFOUND, Message: "managed resource not found"}, nil
		}
		return ExecuteApprovalRequest503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	nodePath := strings.TrimSpace(res.PermissionNodePath)
	if nodePath == "" {
		msg := "managed resource has no bound permission node and is suspended"
		s.auditProxyEvent(ctx, teamID, res.ID, member.ID, "", auditKindForApproval(existing.Kind), "approval_execute", existing.ActionSummary, "acl_denied", "", msg, started)
		return ExecuteApprovalRequest403JSONResponse{Code: ACLDENIED, Message: msg}, nil
	}

	manageDec, manageErr := s.aclEngine.Check(ctx, teamID, member.ID, acl.Node{Path: nodePath}, acl.ActionManage)
	if manageErr != nil || manageDec.Reason == acl.ReasonSourceUnavailable {
		return ExecuteApprovalRequest503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "authorization source unavailable"}, nil
	}
	if existing.RequesterMemberID != member.ID && !manageDec.Allowed {
		return ExecuteApprovalRequest403JSONResponse{Code: ACLDENIED, Message: "only the requester or a subtree manager may execute an approved request"}, nil
	}

	if capStatus, capErr := s.requireTeamCapability(ctx, teamID, proxyCapabilityForApprovalKind(existing.Kind)); capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return ExecuteApprovalRequest503JSONResponse(capErr), nil
		}
		return ExecuteApprovalRequest403JSONResponse(capErr), nil
	}

	switch existing.Status {
	case "expired":
		return ExecuteApprovalRequest409JSONResponse{Code: CONFLICT, Message: "approval request has expired and failed closed"}, nil
	case "pending", "rejected", "executed":
		return ExecuteApprovalRequest409JSONResponse{Code: CONFLICT, Message: "approval request is not in approved state"}, nil
	}

	// Re-verify that the requester was not revoked/denied on the target node after approval.
	if s.sealer == nil {
		return ExecuteApprovalRequest503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "approval payload encryption unavailable"}, nil
	}
	plain, openErr := s.sealer.Open(existing.RequestPayloadJSON)
	if openErr != nil {
		return ExecuteApprovalRequest503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to open approval payload"}, nil
	}
	existing.RequestPayloadJSON = plain
	if expectedFP := extractTargetFingerprint(existing.Kind, plain); expectedFP != "" && expectedFP != computeResourceTargetFingerprint(res) {
		msg := "managed resource target configuration changed after approval was requested; re-request approval"
		s.auditProxyEvent(ctx, teamID, res.ID, member.ID, nodePath, auditKindForApproval(existing.Kind), "approval_execute", existing.ActionSummary, "policy_blocked", "", msg, started)
		return ExecuteApprovalRequest409JSONResponse{Code: CONFLICT, Message: msg}, nil
	}
	reqAction := requiredACLActionForApproval(existing)
	reqACL, reqACLErr := s.aclEngine.Check(ctx, teamID, existing.RequesterMemberID, acl.Node{Path: nodePath}, reqAction)
	if reqACLErr != nil || reqACL.Reason == acl.ReasonSourceUnavailable {
		return ExecuteApprovalRequest503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "authorization source unavailable"}, nil
	}
	if !reqACL.Allowed && reqACL.Reason != acl.ReasonApprovalRequired {
		msg := "requester permission on target resource was revoked after approval"
		s.auditProxyEvent(ctx, teamID, res.ID, member.ID, nodePath, auditKindForApproval(existing.Kind), "approval_execute", existing.ActionSummary, "acl_denied", "", msg, started)
		return ExecuteApprovalRequest403JSONResponse{Code: ACLDENIED, Message: msg}, nil
	}

	claimed, err := s.repo.ClaimApprovalRequestForExecution(ctx, store.ClaimApprovalRequestParams{
		TeamID:     teamID,
		ApprovalID: existing.ID,
		Now:        s.now().UTC(),
	})
	if err != nil {
		if errors.Is(err, store.ErrApprovalExpired) {
			s.auditProxyEvent(
				ctx,
				teamID,
				res.ID,
				member.ID,
				nodePath,
				auditKindForApproval(existing.Kind),
				"approval_execute",
				"approvalId="+existing.ID+" "+existing.ActionSummary,
				"approval_expired",
				"",
				"approval request expired before execution",
				started,
			)
			return ExecuteApprovalRequest409JSONResponse{Code: CONFLICT, Message: "approval request expired before execution and failed closed"}, nil
		}
		if errors.Is(err, store.ErrConflict) {
			return ExecuteApprovalRequest409JSONResponse{Code: CONFLICT, Message: "approval request was already executed or is not approved"}, nil
		}
		if errors.Is(err, store.ErrNotFound) {
			return ExecuteApprovalRequest404JSONResponse{Code: NOTFOUND, Message: "approval request not found"}, nil
		}
		return ExecuteApprovalRequest503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	requesterIsOwner := false
	if members, mErr := s.repo.ListTeamMembers(ctx, teamID); mErr == nil {
		for _, m := range members {
			if m.ID == claimed.RequesterMemberID {
				requesterIsOwner = m.IsOwner
				break
			}
		}
	}

	claimed.RequestPayloadJSON = existing.RequestPayloadJSON
	return s.executeClaimedApproval(ctx, claimed, res, member, requesterIsOwner, started)
}

func (s *Server) executeClaimedApproval(
	ctx context.Context,
	claimed store.ApprovalRequestRecord,
	res store.ManagedResourceRecord,
	caller store.TeamMemberRecord,
	requesterIsOwner bool,
	started time.Time,
) (ExecuteApprovalRequestResponseObject, error) {
	teamID := claimed.TeamID
	nodePath := res.PermissionNodePath
	pol := parseResourcePolicyJSON(res.PolicyJSON)

	completeResult := func(execStatus string, summaryObj any) store.ApprovalRequestRecord {
		raw, mErr := json.Marshal(summaryObj)
		if mErr != nil {
			raw = []byte("{}")
		}
		updated, cErr := s.repo.CompleteApprovalRequestExecution(ctx, store.CompleteApprovalRequestExecutionParams{
			TeamID:              teamID,
			ApprovalID:          claimed.ID,
			ExecutionStatus:     execStatus,
			ExecutionResultJSON: string(raw),
		})
		if cErr != nil {
			slog.WarnContext(ctx, "failed to persist approval execution result", "approval_id", claimed.ID, "execution_status", execStatus, "error", cErr)
			fallback := claimed
			fallback.ExecutionStatus = execStatus
			fallback.ExecutionResultJSON = string(raw)
			return fallback
		}
		return updated
	}

	switch claimed.Kind {
	case "ssh":
		var payload sshApprovalPayload
		if err := json.Unmarshal([]byte(claimed.RequestPayloadJSON), &payload); err != nil || strings.TrimSpace(payload.Command) == "" {
			_ = completeResult("blocked", map[string]string{"error": "invalid stored ssh payload"})
			return ExecuteApprovalRequest400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid stored ssh payload"}, nil
		}
		verdict, valErr := sshproxy.ValidateCommand(payload.Command, requesterIsOwner)
		if valErr != nil {
			_ = completeResult("blocked", map[string]string{"error": valErr.Error()})
			s.auditProxyEvent(ctx, teamID, res.ID, caller.ID, nodePath, "ssh", "exec", claimed.ActionSummary, "policy_blocked", "", valErr.Error(), started)
			if errors.Is(valErr, sshproxy.ErrInvalidCommand) {
				return ExecuteApprovalRequest400JSONResponse{Code: INVALIDARGUMENT, Message: valErr.Error()}, nil
			}
			return ExecuteApprovalRequest403JSONResponse{Code: POLICYBLOCKED, Message: valErr.Error()}, nil
		}
		if len(pol.AllowedCommands) > 0 && !sshproxy.MatchesAllowedCommands(verdict.Tokens, pol.AllowedCommands) {
			msg := "command is not permitted by resource allowedCommands policy"
			_ = completeResult("blocked", map[string]string{"error": msg})
			s.auditProxyEvent(ctx, teamID, res.ID, caller.ID, nodePath, "ssh", verdict.ActionClass, claimed.ActionSummary, "policy_blocked", "", msg, started)
			return ExecuteApprovalRequest403JSONResponse{Code: POLICYBLOCKED, Message: msg}, nil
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
			_ = completeResult("failed", map[string]string{"error": truncateSummary(cleanErr, 512)})
			s.auditProxyEvent(ctx, teamID, res.ID, caller.ID, nodePath, "ssh", verdict.ActionClass, claimed.ActionSummary, "source_unavailable", claimed.ActionSummary, cleanErr, started)
			return ExecuteApprovalRequest503JSONResponse{Code: SOURCEUNAVAILABLE, Message: cleanErr}, nil
		}
		durationMs := time.Since(started).Milliseconds()
		sshExecStatus := "succeeded"
		if execRes.ExitCode != 0 {
			sshExecStatus = "failed"
		}
		updated := completeResult(sshExecStatus, map[string]any{
			"exitCode":   execRes.ExitCode,
			"durationMs": durationMs,
		})
		s.auditProxyEvent(ctx, teamID, res.ID, caller.ID, nodePath, "ssh", verdict.ActionClass, "approvalId="+claimed.ID+" "+claimed.ActionSummary, "allowed", claimed.ActionSummary, "", started)
		sshResp := SSHProxyExecResponse{
			ResourceId:  parseOpenAPIUUID(res.ID),
			Command:     verdict.Normalized,
			ActionClass: ProxyActionClass(verdict.ActionClass),
			ExitCode:    execRes.ExitCode,
			Stdout:      execRes.Stdout,
			Stderr:      execRes.Stderr,
			DurationMs:  durationMs,
		}
		return ExecuteApprovalRequest200JSONResponse{
			Approval:  toAPIApprovalRequest(updated, false, false),
			SshResult: &sshResp,
		}, nil

	case "sql":
		var payload sqlApprovalPayload
		if err := json.Unmarshal([]byte(claimed.RequestPayloadJSON), &payload); err != nil || strings.TrimSpace(payload.SQL) == "" {
			_ = completeResult("blocked", map[string]string{"error": "invalid stored sql payload"})
			return ExecuteApprovalRequest400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid stored sql payload"}, nil
		}
		maxRows := int(pol.MaxRows)
		if maxRows <= 0 {
			maxRows = sqlast.DefaultMaxRows
		}
		analysis, astErr := sqlast.AnalyzeAndRewrite(payload.SQL, maxRows, false)
		if astErr != nil {
			_ = completeResult("blocked", map[string]string{"error": astErr.Error()})
			s.auditProxyEvent(ctx, teamID, res.ID, caller.ID, nodePath, "sql", "query", claimed.ActionSummary, "policy_blocked", "", astErr.Error(), started)
			if errors.Is(astErr, sqlast.ErrInvalidSQL) {
				return ExecuteApprovalRequest400JSONResponse{Code: INVALIDARGUMENT, Message: astErr.Error()}, nil
			}
			return ExecuteApprovalRequest403JSONResponse{Code: POLICYBLOCKED, Message: astErr.Error()}, nil
		}
		if !analysis.IsReadOnly && pol.ReadOnly {
			msg := "resource policy restricts SQL proxy to read-only queries"
			_ = completeResult("blocked", map[string]string{"error": msg})
			s.auditProxyEvent(ctx, teamID, res.ID, caller.ID, nodePath, "sql", analysis.StatementKind, claimed.ActionSummary, "policy_blocked", "", msg, started)
			return ExecuteApprovalRequest403JSONResponse{Code: POLICYBLOCKED, Message: msg}, nil
		}
		auditRewrittenSQL := sanitizeSQLForAudit(analysis.RewrittenSQL)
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
			_ = completeResult("failed", map[string]string{"error": truncateSummary(cleanErr, 512)})
			s.auditProxyEvent(ctx, teamID, res.ID, caller.ID, nodePath, "sql", analysis.StatementKind, claimed.ActionSummary, "source_unavailable", auditRewrittenSQL, cleanErr, started)
			return ExecuteApprovalRequest503JSONResponse{Code: SOURCEUNAVAILABLE, Message: cleanErr}, nil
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
		durationMs := time.Since(started).Milliseconds()
		updated := completeResult("succeeded", map[string]any{
			"statementKind": analysis.StatementKind,
			"rewrittenSql":  auditRewrittenSQL,
			"rowCount":      len(maskedRows),
			"maskedColumns": maskedCols,
			"durationMs":    durationMs,
		})
		s.auditProxyEvent(ctx, teamID, res.ID, caller.ID, nodePath, "sql", analysis.StatementKind, "approvalId="+claimed.ID+" "+claimed.ActionSummary, "allowed", auditRewrittenSQL, "", started)
		sqlResp := SQLProxyQueryResponse{
			ResourceId:    parseOpenAPIUUID(res.ID),
			StatementKind: analysis.StatementKind,
			IsReadOnly:    analysis.IsReadOnly,
			OriginalSql:   payload.SQL,
			RewrittenSql:  analysis.RewrittenSQL,
			Columns:       cols,
			MaskedColumns: maskedCols,
			Rows:          maskedRows,
			RowCount:      int32(len(maskedRows)),
			DurationMs:    durationMs,
		}
		return ExecuteApprovalRequest200JSONResponse{
			Approval:  toAPIApprovalRequest(updated, false, false),
			SqlResult: &sqlResp,
		}, nil

	case "container":
		var payload containerApprovalPayload
		if err := json.Unmarshal([]byte(claimed.RequestPayloadJSON), &payload); err != nil || strings.TrimSpace(payload.ContainerName) == "" {
			_ = completeResult("blocked", map[string]string{"error": "invalid stored container payload"})
			return ExecuteApprovalRequest400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid stored container payload"}, nil
		}
		verdict, valErr := containerproxy.ValidateAction(payload.ContainerName, containerproxy.Action(payload.Action), pol.AllowedContainers)
		if valErr != nil {
			_ = completeResult("blocked", map[string]string{"error": valErr.Error()})
			s.auditProxyEvent(ctx, teamID, res.ID, caller.ID, nodePath, "container", payload.Action, claimed.ActionSummary, "policy_blocked", "", valErr.Error(), started)
			if errors.Is(valErr, containerproxy.ErrInvalidRequest) {
				return ExecuteApprovalRequest400JSONResponse{Code: INVALIDARGUMENT, Message: valErr.Error()}, nil
			}
			return ExecuteApprovalRequest403JSONResponse{Code: POLICYBLOCKED, Message: valErr.Error()}, nil
		}
		imageTag := strings.TrimSpace(payload.ImageTag)
		if verdict.Action == containerproxy.ActionRollingUpdate {
			validatedTag, tagErr := containerproxy.ValidateImageTag(imageTag)
			if tagErr != nil {
				_ = completeResult("blocked", map[string]string{"error": tagErr.Error()})
				s.auditProxyEvent(ctx, teamID, res.ID, caller.ID, nodePath, "container", string(verdict.Action), claimed.ActionSummary, "policy_blocked", "", tagErr.Error(), started)
				return ExecuteApprovalRequest400JSONResponse{Code: INVALIDARGUMENT, Message: tagErr.Error()}, nil
			}
			imageTag = validatedTag
		}
		execRes, execErr := s.containerExecutor.Execute(ctx, containerproxy.ActionRequest{
			BaseURL:       res.BaseURL,
			ContainerName: verdict.ContainerName,
			Action:        verdict.Action,
			ImageTag:      imageTag,
			TailLines:     payload.TailLines,
		})
		if execErr != nil {
			cleanErr := sanitizeAuditError(execErr.Error())
			if errors.Is(execErr, containerproxy.ErrInvalidRequest) {
				_ = completeResult("blocked", map[string]string{"error": truncateSummary(cleanErr, 512)})
				s.auditProxyEvent(ctx, teamID, res.ID, caller.ID, nodePath, "container", string(verdict.Action), claimed.ActionSummary, "policy_blocked", "", cleanErr, started)
				return ExecuteApprovalRequest400JSONResponse{Code: INVALIDARGUMENT, Message: cleanErr}, nil
			}
			_ = completeResult("failed", map[string]string{"error": truncateSummary(cleanErr, 512)})
			s.auditProxyEvent(ctx, teamID, res.ID, caller.ID, nodePath, "container", string(verdict.Action), claimed.ActionSummary, "source_unavailable", "", cleanErr, started)
			return ExecuteApprovalRequest503JSONResponse{Code: SOURCEUNAVAILABLE, Message: cleanErr}, nil
		}
		durationMs := time.Since(started).Milliseconds()
		updated := completeResult("succeeded", map[string]any{
			"containerName": verdict.ContainerName,
			"action":        string(verdict.Action),
			"status":        execRes.Status,
			"durationMs":    durationMs,
		})
		s.auditProxyEvent(ctx, teamID, res.ID, caller.ID, nodePath, "container", string(verdict.Action), "approvalId="+claimed.ID+" "+claimed.ActionSummary, "allowed", verdict.ContainerName, "", started)
		ctrResp := ContainerProxyActionResponse{
			ResourceId:    parseOpenAPIUUID(res.ID),
			ContainerName: verdict.ContainerName,
			Action:        ContainerProxyAction(verdict.Action),
			Status:        execRes.Status,
			Output:        execRes.Output,
			DurationMs:    durationMs,
		}
		return ExecuteApprovalRequest200JSONResponse{
			Approval:        toAPIApprovalRequest(updated, false, false),
			ContainerResult: &ctrResp,
		}, nil

	case "http":
		var payload httpApprovalPayload
		if err := json.Unmarshal([]byte(claimed.RequestPayloadJSON), &payload); err != nil || strings.TrimSpace(payload.Method) == "" {
			_ = completeResult("blocked", map[string]string{"error": "invalid stored http payload"})
			return ExecuteApprovalRequest400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid stored http payload"}, nil
		}
		resolvedURL, _, normMethod, valErr := httpproxy.ValidateTargetAndMethod(res.BaseURL, payload.Method, payload.Path)
		if valErr != nil {
			_ = completeResult("blocked", map[string]string{"error": valErr.Error()})
			s.auditProxyEvent(ctx, teamID, res.ID, caller.ID, nodePath, "http_api", payload.Method, claimed.ActionSummary, "policy_blocked", "", valErr.Error(), started)
			if errors.Is(valErr, httpproxy.ErrInvalidRequest) {
				return ExecuteApprovalRequest400JSONResponse{Code: INVALIDARGUMENT, Message: valErr.Error()}, nil
			}
			return ExecuteApprovalRequest403JSONResponse{Code: POLICYBLOCKED, Message: valErr.Error()}, nil
		}
		cleanPath := sanitizeURLForAudit(payload.Path)
		cleanResolved := sanitizeURLForAudit(resolvedURL)
		proxyResp, execErr := s.httpProxyExecutor.Do(ctx, httpproxy.Request{
			BaseURL:         res.BaseURL,
			Method:          normMethod,
			Path:            payload.Path,
			Body:            payload.Body,
			ContentType:     payload.ContentType,
			EncryptedSecret: res.EncryptedSecret,
			AuthHeaderName:  pol.AuthHeaderName,
			AuthScheme:      pol.AuthScheme,
		})
		if execErr != nil {
			cleanErr := sanitizeAuditError(execErr.Error())
			if errors.Is(execErr, httpproxy.ErrPolicyBlocked) {
				_ = completeResult("blocked", map[string]string{"error": truncateSummary(cleanErr, 512)})
				s.auditProxyEvent(ctx, teamID, res.ID, caller.ID, nodePath, "http_api", normMethod, claimed.ActionSummary, "policy_blocked", cleanResolved, cleanErr, started)
				return ExecuteApprovalRequest403JSONResponse{Code: POLICYBLOCKED, Message: cleanErr}, nil
			}
			_ = completeResult("failed", map[string]string{"error": truncateSummary(cleanErr, 512)})
			s.auditProxyEvent(ctx, teamID, res.ID, caller.ID, nodePath, "http_api", normMethod, claimed.ActionSummary, "source_unavailable", cleanResolved, cleanErr, started)
			return ExecuteApprovalRequest503JSONResponse{Code: SOURCEUNAVAILABLE, Message: cleanErr}, nil
		}
		durationMs := time.Since(started).Milliseconds()
		updated := completeResult("succeeded", map[string]any{
			"method":     normMethod,
			"path":       cleanPath,
			"statusCode": proxyResp.StatusCode,
			"durationMs": durationMs,
		})
		s.auditProxyEvent(ctx, teamID, res.ID, caller.ID, nodePath, "http_api", normMethod, "approvalId="+claimed.ID+" "+claimed.ActionSummary, "allowed", cleanResolved, "", started)
		httpResp := HTTPProxyResponse{
			ResourceId: parseOpenAPIUUID(res.ID),
			Method:     normMethod,
			Path:       strings.TrimSpace(payload.Path),
			StatusCode: proxyResp.StatusCode,
			Headers:    proxyResp.Headers,
			Body:       proxyResp.Body,
			DurationMs: durationMs,
		}
		return ExecuteApprovalRequest200JSONResponse{
			Approval:   toAPIApprovalRequest(updated, false, false),
			HttpResult: &httpResp,
		}, nil

	default:
		return ExecuteApprovalRequest400JSONResponse{Code: INVALIDARGUMENT, Message: "unsupported approval kind"}, nil
	}
}

// GetTeamTriageInbox returns unified triage items strictly gated by enabled capabilities and ACL visibility.
func (s *Server) GetTeamTriageInbox(ctx context.Context, request GetTeamTriageInboxRequestObject) (GetTeamTriageInboxResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return GetTeamTriageInbox401JSONResponse(errBody), nil
		}
		return GetTeamTriageInbox503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team", acl.ActionView)
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return GetTeamTriageInbox503JSONResponse(aclErr), nil
		}
		return GetTeamTriageInbox403JSONResponse(aclErr), nil
	}

	highRiskEnabled, err := s.repo.IsCapabilityEnabled(ctx, teamID, "high_risk_approval")
	if err != nil {
		return GetTeamTriageInbox503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to verify capabilities"}, nil
	}
	snapshotEnabled, err := s.repo.IsCapabilityEnabled(ctx, teamID, "workspace_snapshot_handoff")
	if err != nil {
		return GetTeamTriageInbox503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to verify capabilities"}, nil
	}
	bugBallEnabled, err := s.repo.IsCapabilityEnabled(ctx, teamID, "bug_floating_ball")
	if err != nil {
		return GetTeamTriageInbox503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to verify capabilities"}, nil
	}
	qaDeskEnabled, err := s.repo.IsCapabilityEnabled(ctx, teamID, "qa_desk_view")
	if err != nil {
		return GetTeamTriageInbox503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to verify capabilities"}, nil
	}
	teamBotsEnabled, err := s.repo.IsCapabilityEnabled(ctx, teamID, "team_bots")
	if err != nil {
		return GetTeamTriageInbox503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to verify capabilities"}, nil
	}
	releaseGateEnabled, err := s.repo.IsCapabilityEnabled(ctx, teamID, "release_gate_rollback")
	if err != nil {
		return GetTeamTriageInbox503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to verify capabilities"}, nil
	}

	items := make([]TriageInboxItem, 0)
	pendingApprovalsCount := int32(0)
	seenSnapshotIDs := make(map[string]struct{})

	if highRiskEnabled {
		if err := s.expireAndAuditStaleApprovals(ctx, teamID); err != nil {
			return GetTeamTriageInbox503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		approvals, err := s.repo.ListApprovalRequests(ctx, store.ListApprovalRequestsParams{TeamID: teamID})
		if err != nil {
			return GetTeamTriageInbox503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		now := s.now().UTC()
		manageCache := make(map[string]bool)
		for _, ar := range approvals {
			if ar.Status != "pending" && ar.Status != "approved" {
				continue
			}
			hasManage, seen := manageCache[ar.PermissionNodePath]
			if !seen {
				dec, decErr := s.aclEngine.Check(ctx, teamID, member.ID, acl.Node{Path: ar.PermissionNodePath}, acl.ActionManage)
				if decErr != nil || dec.Reason == acl.ReasonSourceUnavailable {
					return GetTeamTriageInbox503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "authorization source unavailable"}, nil
				}
				hasManage = dec.Allowed
				manageCache[ar.PermissionNodePath] = hasManage
			}
			visible, canDecide, canExecute := computeApprovalCapabilities(ar, member, hasManage, now)
			if !visible {
				continue
			}
			if ar.Status == "pending" {
				pendingApprovalsCount++
			}
			actionHint := "Awaiting manager approval"
			if canDecide {
				actionHint = "Approve or reject"
			} else if canExecute {
				actionHint = "Run approved"
			}
			who := strings.TrimSpace(ar.RequesterName)
			if who == "" {
				who = "Member"
			}
			if ar.RequesterHarness != "" {
				who += " (" + ar.RequesterHarness + ")"
			}
			nodePath := ar.PermissionNodePath
			expiresAt := ar.ExpiresAt
			items = append(items, TriageInboxItem{
				Id:           "approval:" + ar.ID,
				Kind:         TriageInboxItemKindApproval,
				Title:        fmt.Sprintf("%s · %s", ar.ResourceName, ar.Kind),
				Subtitle:     fmt.Sprintf("%s · %s", who, ar.ActionSummary),
				Status:       ar.Status,
				ActionHint:   actionHint,
				ResourcePath: &nodePath,
				TargetId:     parseOpenAPIUUID(ar.ID),
				ExpiresAt:    &expiresAt,
				CreatedAt:    ar.CreatedAt,
				CanApprove:   canDecide,
			})
		}
	}

	canViewWorkspaces := false
	if snapshotEnabled {
		wsDec, wsErr := s.aclEngine.Check(ctx, teamID, member.ID, acl.Node{Path: "/team/workspaces"}, acl.ActionView)
		if wsErr != nil || wsDec.Reason == acl.ReasonSourceUnavailable {
			return GetTeamTriageInbox503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "authorization source unavailable"}, nil
		}
		canViewWorkspaces = wsDec.Allowed
		if canViewWorkspaces {
			snaps, err := s.repo.ListWorkspaceSnapshots(ctx, teamID)
			if err != nil {
				return GetTeamTriageInbox503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
			}
			wsPath := "/team/workspaces"
			for _, snap := range snaps {
				if snap.Status != "ready" {
					continue
				}
				addressedToCaller := snap.RecipientMemberID == member.ID || (snap.RecipientMemberID == "" && snap.CreatorMemberID != member.ID)
				if !addressedToCaller {
					continue
				}
				subtitle := strings.TrimSpace(snap.HandoffNote)
				if subtitle == "" {
					subtitle = "Sanitized workspace snapshot ready to clone"
				}
				seenSnapshotIDs[snap.ID] = struct{}{}
				items = append(items, TriageInboxItem{
					Id:           "snapshot:" + snap.ID,
					Kind:         TriageInboxItemKindSnapshot,
					Title:        fmt.Sprintf("Snapshot · %s", snap.BranchName),
					Subtitle:     subtitle,
					Status:       snap.Status,
					ActionHint:   "Clone to My Desk",
					ResourcePath: &wsPath,
					TargetId:     parseOpenAPIUUID(snap.ID),
					CreatedAt:    snap.CreatedAt,
					CanApprove:   false,
				})
			}
		}
	}

	if bugBallEnabled || qaDeskEnabled {
		qaDec, qaErr := s.aclEngine.Check(ctx, teamID, member.ID, acl.Node{Path: "/team/qa"}, acl.ActionView)
		if qaErr != nil || qaDec.Reason == acl.ReasonSourceUnavailable {
			return GetTeamTriageInbox503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "authorization source unavailable"}, nil
		}
		if qaDec.Allowed {
			bugs, err := s.repo.ListBugReports(ctx, teamID)
			if err != nil {
				return GetTeamTriageInbox503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
			}
			qaPath := "/team/qa"
			for _, bug := range bugs {
				if bug.TaskStatus == "done" {
					continue
				}
				subtitle := strings.TrimSpace(bug.BranchName)
				if bug.ReporterDisplayName != "" {
					if subtitle != "" {
						subtitle += " · " + bug.ReporterDisplayName
					} else {
						subtitle = bug.ReporterDisplayName
					}
				}
				if subtitle == "" {
					subtitle = "Open defect report"
				}
				items = append(items, TriageInboxItem{
					Id:           "bug:" + bug.ID,
					Kind:         TriageInboxItemKindBug,
					Title:        fmt.Sprintf("#%d %s", bug.TaskSeqNumber, bug.TaskTitle),
					Subtitle:     subtitle,
					Status:       bug.TaskStatus,
					ActionHint:   "Inspect bug",
					ResourcePath: &qaPath,
					TargetId:     parseOpenAPIUUID(bug.ID),
					CreatedAt:    bug.CreatedAt,
					CanApprove:   false,
				})
			}
		}
	}

	if teamBotsEnabled {
		codeDec, codeErr := s.aclEngine.Check(ctx, teamID, member.ID, acl.Node{Path: "/team/code"}, acl.ActionView)
		if codeErr != nil || codeDec.Reason == acl.ReasonSourceUnavailable {
			return GetTeamTriageInbox503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "authorization source unavailable"}, nil
		}
		if codeDec.Allowed {
			manageDec, manageErr := s.aclEngine.Check(ctx, teamID, member.ID, acl.Node{Path: "/team/code"}, acl.ActionManage)
			if manageErr != nil || manageDec.Reason == acl.ReasonSourceUnavailable {
				return GetTeamTriageInbox503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "authorization source unavailable"}, nil
			}
			canApproveProposal := manageDec.Allowed && member.MemberType == "human"
			codePath := "/team/code"

			proposals, propErr := s.repo.ListRuleProposals(ctx, teamID, "pending")
			if propErr != nil {
				return GetTeamTriageInbox503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
			}
			for _, prop := range proposals {
				botLabel := strings.TrimSpace(prop.BotDisplayName)
				if botLabel == "" {
					botLabel = "Team Bot"
				}
				actionHint := "Awaiting maintainer review"
				if canApproveProposal {
					actionHint = "Accept or reject rule proposal"
				}
				items = append(items, TriageInboxItem{
					Id:           "rule_proposal:" + prop.ID,
					Kind:         TriageInboxItemKindRuleProposal,
					Title:        fmt.Sprintf("Rule proposal · %s", prop.TargetFile),
					Subtitle:     fmt.Sprintf("%s · %s", botLabel, prop.Summary),
					Status:       prop.Status,
					ActionHint:   actionHint,
					ResourcePath: &codePath,
					TargetId:     parseOpenAPIUUID(prop.ID),
					CreatedAt:    prop.CreatedAt,
					CanApprove:   canApproveProposal,
				})
			}

			if snapshotEnabled && canViewWorkspaces {
				conflictJobs, jobErr := s.repo.ListAsyncAgentJobs(ctx, store.ListAsyncAgentJobsParams{
					TeamID: teamID,
					Status: "conflict_handoff",
				})
				if jobErr != nil {
					return GetTeamTriageInbox503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
				}
				wsPath := "/team/workspaces"
				for _, job := range conflictJobs {
					if job.SnapshotID == "" {
						continue
					}
					if _, alreadySeen := seenSnapshotIDs[job.SnapshotID]; alreadySeen {
						continue
					}
					if job.SponsorMemberID != member.ID && !member.IsOwner {
						continue
					}
					seenSnapshotIDs[job.SnapshotID] = struct{}{}
					subtitle := strings.TrimSpace(job.StatusDetail)
					if subtitle == "" {
						subtitle = fmt.Sprintf("Conflict handoff from %s", job.BotDisplayName)
					}
					items = append(items, TriageInboxItem{
						Id:           "snapshot:" + job.SnapshotID,
						Kind:         TriageInboxItemKindSnapshot,
						Title:        fmt.Sprintf("Conflict Snapshot · %s", job.WorkingBranch),
						Subtitle:     subtitle,
						Status:       "ready",
						ActionHint:   "Clone to My Desk",
						ResourcePath: &wsPath,
						TargetId:     parseOpenAPIUUID(job.SnapshotID),
						CreatedAt:    job.CreatedAt,
						CanApprove:   false,
					})
				}
			}
		}
	}

	if releaseGateEnabled {
		delivDec, delivErr := s.aclEngine.Check(ctx, teamID, member.ID, acl.Node{Path: "/team/delivery"}, acl.ActionView)
		if delivErr != nil || delivDec.Reason == acl.ReasonSourceUnavailable {
			return GetTeamTriageInbox503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "authorization source unavailable"}, nil
		}
		if delivDec.Allowed {
			manageDec, manageErr := s.aclEngine.Check(ctx, teamID, member.ID, acl.Node{Path: "/team/delivery"}, acl.ActionManage)
			if manageErr != nil || manageDec.Reason == acl.ReasonSourceUnavailable {
				return GetTeamTriageInbox503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "authorization source unavailable"}, nil
			}
			teamRec, teamErr := s.repo.GetTeamForUser(ctx, teamID, user.ID)
			if teamErr != nil {
				return GetTeamTriageInbox503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
			}
			releases, relErr := s.repo.ListReleaseRecords(ctx, store.ListReleaseRecordsParams{
				TeamID: teamID,
				Status: "waiting_approval",
			})
			if relErr != nil {
				return GetTeamTriageInbox503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
			}
			delivPath := "/team/delivery"
			for _, rel := range releases {
				canApproveRelease := manageDec.Allowed && member.MemberType == "human" &&
					(teamRec.ACLMode == "egalitarian" || member.IsOwner || rel.RequestedByMemberID != member.ID)
				actionHint := "Awaiting release manager"
				if canApproveRelease {
					actionHint = "Approve or reject release"
				}
				reqBy := strings.TrimSpace(rel.RequestedByName)
				if reqBy == "" {
					reqBy = "Member"
				}
				items = append(items, TriageInboxItem{
					Id:           "release_gate:" + rel.ID,
					Kind:         TriageInboxItemKindReleaseGate,
					Title:        fmt.Sprintf("Release · %s -> %s", rel.VersionTag, rel.TargetEnvironment),
					Subtitle:     fmt.Sprintf("%s · %s (%s)", reqBy, rel.BranchName, rel.ImageOrArtifactRef),
					Status:       rel.Status,
					ActionHint:   actionHint,
					ResourcePath: &delivPath,
					TargetId:     parseOpenAPIUUID(rel.ID),
					CreatedAt:    rel.CreatedAt,
					CanApprove:   canApproveRelease,
				})
			}
		}
	}

	slices.SortStableFunc(items, func(a, b TriageInboxItem) int {
		if a.CanApprove != b.CanApprove {
			if a.CanApprove {
				return -1
			}
			return 1
		}
		return b.CreatedAt.Compare(a.CreatedAt)
	})

	return GetTeamTriageInbox200JSONResponse{
		PendingApprovalsCount: pendingApprovalsCount,
		Items:                 items,
	}, nil
}

// requiredACLActionForApproval derives whether an approved operation only requires ActionView
// (read-only SQL/SSH/container logs/inspect_health/HTTP GET-HEAD) vs ActionWrite.
func requiredACLActionForApproval(existing store.ApprovalRequestRecord) acl.Action {
	switch existing.Kind {
	case "ssh":
		var payload sshApprovalPayload
		if err := json.Unmarshal([]byte(existing.RequestPayloadJSON), &payload); err == nil {
			if verdict, err := sshproxy.ValidateCommand(payload.Command, true); err == nil && verdict.ActionClass == "read" {
				return acl.ActionView
			}
		}
	case "sql":
		var payload sqlApprovalPayload
		if err := json.Unmarshal([]byte(existing.RequestPayloadJSON), &payload); err == nil {
			if analysis, err := sqlast.AnalyzeAndRewrite(payload.SQL, sqlast.DefaultMaxRows, false); err == nil && analysis.IsReadOnly {
				return acl.ActionView
			}
		}
	case "container":
		var payload containerApprovalPayload
		if err := json.Unmarshal([]byte(existing.RequestPayloadJSON), &payload); err == nil {
			act := strings.ToLower(strings.TrimSpace(payload.Action))
			if act == string(containerproxy.ActionLogs) || act == string(containerproxy.ActionInspectHealth) {
				return acl.ActionView
			}
		}
	case "http":
		var payload httpApprovalPayload
		if err := json.Unmarshal([]byte(existing.RequestPayloadJSON), &payload); err == nil {
			m := strings.ToUpper(strings.TrimSpace(payload.Method))
			if m == http.MethodGet || m == http.MethodHead {
				return acl.ActionView
			}
		}
	}
	return acl.ActionWrite
}
