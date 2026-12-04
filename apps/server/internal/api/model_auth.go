package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/modelauth"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/budget"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
)

// GetTeamModelAuth returns the team's dual-track model auth config and workspace zero-secret policy.
func (s *Server) GetTeamModelAuth(ctx context.Context, request GetTeamModelAuthRequestObject) (GetTeamModelAuthResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return GetTeamModelAuth401JSONResponse(errBody), nil
		}
		return GetTeamModelAuth503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/workspaces", acl.ActionView, "model_auth_core")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return GetTeamModelAuth503JSONResponse(aclErr), nil
		}
		return GetTeamModelAuth403JSONResponse(aclErr), nil
	}

	rec, err := s.repo.GetTeamModelAuth(ctx, teamID)
	if err != nil {
		return GetTeamModelAuth503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	resp, err := toAPIModelAuthConfig(rec, s.liteLLMBaseURL, s.allowedLiteLLMURLs)
	if err != nil {
		return GetTeamModelAuth503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "invalid stored model auth policy",
		}, nil
	}

	return GetTeamModelAuth200JSONResponse(resp), nil
}

// UpdateTeamModelAuth updates the team's BYOS vs LiteLLM Gateway track (Team Owner governance only).
func (s *Server) UpdateTeamModelAuth(ctx context.Context, request UpdateTeamModelAuthRequestObject) (UpdateTeamModelAuthResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return UpdateTeamModelAuth401JSONResponse(errBody), nil
		}
		return UpdateTeamModelAuth503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/governance/model-auth", acl.ActionManage, "model_auth_core")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return UpdateTeamModelAuth503JSONResponse(aclErr), nil
		}
		return UpdateTeamModelAuth403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return UpdateTeamModelAuth400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "request body is required",
		}, nil
	}
	if !request.Body.ModelAuthMode.Valid() {
		return UpdateTeamModelAuth400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "modelAuthMode must be byos or litellm_gateway",
		}, nil
	}
	if !request.Body.ByosAccountSharing.Valid() {
		return UpdateTeamModelAuth400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "byosAccountSharing must be strict_personal or team_shared",
		}, nil
	}

	existing, err := s.repo.GetTeamModelAuth(ctx, teamID)
	if err != nil {
		return UpdateTeamModelAuth503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	gatewayURL := existing.GatewayBaseURL
	if request.Body.GatewayBaseUrl != nil {
		validatedURL, urlErr := s.validateTeamGatewayURL(*request.Body.GatewayBaseUrl)
		if urlErr != nil {
			return UpdateTeamModelAuth400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: urlErr.Error(),
			}, nil
		}
		gatewayURL = validatedURL
	}

	defaultModel := existing.DefaultModel
	if request.Body.DefaultModel != nil {
		defaultModel = strings.TrimSpace(*request.Body.DefaultModel)
	}

	rpmLimit := existing.RPMLimit
	if request.Body.RpmLimit != nil {
		if *request.Body.RpmLimit < 0 {
			return UpdateTeamModelAuth400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "rpmLimit must be non-negative",
			}, nil
		}
		rpmLimit = *request.Body.RpmLimit
	}

	monthlyBudgetCents := existing.MonthlyBudgetCents
	if request.Body.MonthlyBudgetCents != nil {
		if *request.Body.MonthlyBudgetCents < 0 {
			return UpdateTeamModelAuth400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "monthlyBudgetCents must be non-negative",
			}, nil
		}
		monthlyBudgetCents = *request.Body.MonthlyBudgetCents
	}

	updated, err := s.repo.UpdateTeamModelAuth(ctx, store.UpdateTeamModelAuthParams{
		TeamID:             teamID,
		ModelAuthMode:      string(request.Body.ModelAuthMode),
		ByosAccountSharing: string(request.Body.ByosAccountSharing),
		GatewayBaseURL:     gatewayURL,
		DefaultModel:       defaultModel,
		RPMLimit:           rpmLimit,
		MonthlyBudgetCents: monthlyBudgetCents,
	})
	if err != nil {
		return UpdateTeamModelAuth503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	resp, err := toAPIModelAuthConfig(updated, s.liteLLMBaseURL, s.allowedLiteLLMURLs)
	if err != nil {
		return UpdateTeamModelAuth400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: err.Error(),
		}, nil
	}

	return UpdateTeamModelAuth200JSONResponse(resp), nil
}

// CheckTeamModelGateway checks LiteLLM gateway health when litellm_gateway mode is active.
func (s *Server) CheckTeamModelGateway(ctx context.Context, request CheckTeamModelGatewayRequestObject) (CheckTeamModelGatewayResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return CheckTeamModelGateway401JSONResponse(errBody), nil
		}
		return CheckTeamModelGateway503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/workspaces", acl.ActionView, "model_auth_core")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return CheckTeamModelGateway503JSONResponse(aclErr), nil
		}
		return CheckTeamModelGateway403JSONResponse(aclErr), nil
	}

	rec, err := s.repo.GetTeamModelAuth(ctx, teamID)
	if err != nil {
		return CheckTeamModelGateway503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	if rec.ModelAuthMode != string(ModelAuthModeLitellmGateway) {
		return CheckTeamModelGateway200JSONResponse{
			Status:  ModelGatewayCheckStatusNotApplicable,
			Message: "BYOS mode active; workspaces use isolated subscription volumes",
		}, nil
	}

	baseURL := rec.GatewayBaseURL
	if baseURL == "" {
		baseURL = s.liteLLMBaseURL
	}
	if baseURL == "" {
		return CheckTeamModelGateway503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "LiteLLM gateway is not configured",
		}, nil
	}
	cleanURL, ok := modelauth.IsAllowedGatewayURL(baseURL, s.allowedLiteLLMURLs)
	if !ok {
		return CheckTeamModelGateway503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "LiteLLM gateway URL is not permitted by deployment policy",
		}, nil
	}

	if err := s.gatewayAdapter.CheckHealth(ctx, cleanURL); err != nil {
		slog.WarnContext(ctx, "litellm gateway health check failed", "team_id", teamID, "error", err)
		return CheckTeamModelGateway503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "LiteLLM gateway unavailable",
		}, nil
	}

	return CheckTeamModelGateway200JSONResponse{
		Status:  ModelGatewayCheckStatusOk,
		Message: "LiteLLM gateway reachable",
	}, nil
}

// GetTeamModelBudget returns the team's monthly AI spend, RPM usage, and budget threshold state.
func (s *Server) GetTeamModelBudget(ctx context.Context, request GetTeamModelBudgetRequestObject) (GetTeamModelBudgetResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return GetTeamModelBudget401JSONResponse(errBody), nil
		}
		return GetTeamModelBudget503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/workspaces", acl.ActionView, "model_auth_core")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return GetTeamModelBudget503JSONResponse(aclErr), nil
		}
		return GetTeamModelBudget403JSONResponse(aclErr), nil
	}

	cfg, err := s.repo.GetTeamModelAuth(ctx, teamID)
	if err != nil {
		return GetTeamModelBudget503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	now := time.Now().UTC()
	monthStart := budget.MonthStartUTC(now)
	summary, err := s.repo.GetModelBudgetSummary(ctx, teamID, monthStart, now.Add(-1*time.Minute))
	if err != nil {
		return GetTeamModelBudget503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	eval := budget.Evaluate(summary.UsedCents, cfg.MonthlyBudgetCents, summary.CurrentRPM, cfg.RPMLimit, monthStart)
	return GetTeamModelBudget200JSONResponse(toAPIModelBudget(teamID, eval)), nil
}

// RecordTeamModelUsage records a model usage event while enforcing monthly budget and RPM limits fail-closed.
func (s *Server) RecordTeamModelUsage(ctx context.Context, request RecordTeamModelUsageRequestObject) (RecordTeamModelUsageResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return RecordTeamModelUsage401JSONResponse(errBody), nil
		}
		return RecordTeamModelUsage503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/workspaces", acl.ActionUse, "model_auth_core")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return RecordTeamModelUsage503JSONResponse(aclErr), nil
		}
		return RecordTeamModelUsage403JSONResponse(aclErr), nil
	}

	if request.Body == nil || strings.TrimSpace(request.Body.ModelName) == "" {
		return RecordTeamModelUsage400JSONResponse{Code: INVALIDARGUMENT, Message: "modelName is required"}, nil
	}
	if !request.Body.ProviderKind.Valid() {
		return RecordTeamModelUsage400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid providerKind"}, nil
	}
	if request.Body.InputTokens < 0 || request.Body.OutputTokens < 0 || request.Body.CostCents < 0 {
		return RecordTeamModelUsage400JSONResponse{Code: INVALIDARGUMENT, Message: "token and cost fields must be non-negative"}, nil
	}

	cfg, err := s.repo.GetTeamModelAuth(ctx, teamID)
	if err != nil {
		return RecordTeamModelUsage503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	now := time.Now().UTC()
	monthStart := budget.MonthStartUTC(now)
	summary, err := s.repo.GetModelBudgetSummary(ctx, teamID, monthStart, now.Add(-1*time.Minute))
	if err != nil {
		return RecordTeamModelUsage503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	if checkErr := budget.CheckBeforeRecord(summary.UsedCents, request.Body.CostCents, cfg.MonthlyBudgetCents, summary.CurrentRPM, cfg.RPMLimit); errors.Is(checkErr, budget.ErrBudgetExceeded) {
		msg := fmt.Sprintf("model budget or RPM limit exceeded (used=%dc/%dc, rpm=%d/%d)", summary.UsedCents, cfg.MonthlyBudgetCents, summary.CurrentRPM, cfg.RPMLimit)
		_, _ = s.repo.InsertProxyAuditLog(ctx, store.CreateProxyAuditLogParams{
			TeamID:         teamID,
			MemberID:       member.ID,
			Kind:           "model_budget",
			Action:         "record_usage",
			RequestSummary: strings.TrimSpace(request.Body.ModelName),
			Decision:       "budget_exceeded",
			ErrorMessage:   msg,
		})
		return RecordTeamModelUsage429JSONResponse{
			Code:    BUDGETEXCEEDED,
			Message: msg,
		}, nil
	}

	entry, err := s.repo.InsertModelUsage(ctx, store.CreateModelUsageParams{
		TeamID:       teamID,
		MemberID:     member.ID,
		ModelName:    strings.TrimSpace(request.Body.ModelName),
		ProviderKind: string(request.Body.ProviderKind),
		InputTokens:  request.Body.InputTokens,
		OutputTokens: request.Body.OutputTokens,
		CostCents:    request.Body.CostCents,
	})
	if err != nil {
		return RecordTeamModelUsage503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	eval := budget.Evaluate(summary.UsedCents+int64(entry.CostCents), cfg.MonthlyBudgetCents, summary.CurrentRPM+1, cfg.RPMLimit, monthStart)
	return RecordTeamModelUsage201JSONResponse{
		Record: ModelUsageEntry{
			Id:           parseOpenAPIUUID(entry.ID),
			TeamId:       parseOpenAPIUUID(entry.TeamID),
			MemberId:     parseOptionalOpenAPIUUID(entry.MemberID),
			ModelName:    entry.ModelName,
			ProviderKind: ModelUsageProviderKind(entry.ProviderKind),
			InputTokens:  entry.InputTokens,
			OutputTokens: entry.OutputTokens,
			CostCents:    entry.CostCents,
			CreatedAt:    entry.CreatedAt,
		},
		Budget: toAPIModelBudget(teamID, eval),
	}, nil
}

func toAPIModelBudget(teamID string, eval budget.Status) ModelBudgetResponse {
	return ModelBudgetResponse{
		TeamId:      parseOpenAPIUUID(teamID),
		UsedCents:   eval.UsedCents,
		LimitCents:  eval.LimitCents,
		PercentUsed: eval.PercentUsed,
		CurrentRpm:  eval.CurrentRPM,
		RpmLimit:    eval.RPMLimit,
		Status:      ModelBudgetStatus(eval.State),
		MonthStart:  eval.MonthStart,
	}
}
