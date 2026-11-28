package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/modelauth"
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
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/model-auth", acl.ActionView, "model_auth_core")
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
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/model-auth", acl.ActionView, "model_auth_core")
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

	if rec.ModelAuthMode != string(LitellmGateway) {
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
