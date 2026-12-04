package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/localllm"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
)

func toAPILocalLLMProvider(rec store.LocalLLMProviderRecord) LocalLLMProvider {
	models := rec.ModelIDs
	if models == nil {
		models = []string{}
	}
	return LocalLLMProvider{
		Id:                parseOpenAPIUUID(rec.ID),
		TeamId:            parseOpenAPIUUID(rec.TeamID),
		Name:              rec.Name,
		ProviderType:      LocalLLMProviderType(rec.ProviderType),
		BaseUrl:           rec.BaseURL,
		ModelIds:          models,
		HasApiKey:         rec.EncryptedAPIKey != "",
		AirGappedFallback: rec.AirGappedFallback,
		Enabled:           rec.Enabled,
		LastHealthStatus:  LocalLLMHealthStatus(rec.LastHealthStatus),
		LastCheckedAt:     rec.LastCheckedAt,
		CreatedAt:         rec.CreatedAt,
		UpdatedAt:         rec.UpdatedAt,
	}
}

// ListLocalLLMProviders lists local/LAN LLM endpoints configured for a team.
func (s *Server) ListLocalLLMProviders(ctx context.Context, request ListLocalLLMProvidersRequestObject) (ListLocalLLMProvidersResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListLocalLLMProviders401JSONResponse(errBody), nil
		}
		return ListLocalLLMProviders503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	if _, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/workspaces", acl.ActionView, "local_llm"); aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListLocalLLMProviders503JSONResponse(aclErr), nil
		}
		return ListLocalLLMProviders403JSONResponse(aclErr), nil
	}

	rows, err := s.repo.ListLocalLLMProviders(ctx, teamID)
	if err != nil {
		return ListLocalLLMProviders503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	items := make([]LocalLLMProvider, 0, len(rows))
	for _, row := range rows {
		items = append(items, toAPILocalLLMProvider(row))
	}
	return ListLocalLLMProviders200JSONResponse{Items: items}, nil
}

// CreateLocalLLMProvider registers a local/LAN LLM endpoint for a team.
func (s *Server) CreateLocalLLMProvider(ctx context.Context, request CreateLocalLLMProviderRequestObject) (CreateLocalLLMProviderResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return CreateLocalLLMProvider401JSONResponse(errBody), nil
		}
		return CreateLocalLLMProvider503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	if _, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/governance/model-auth", acl.ActionManage, "local_llm"); aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return CreateLocalLLMProvider503JSONResponse(aclErr), nil
		}
		return CreateLocalLLMProvider403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return CreateLocalLLMProvider400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}
	if !request.Body.ProviderType.Valid() {
		return CreateLocalLLMProvider400JSONResponse{Code: INVALIDARGUMENT, Message: "providerType must be ollama, vllm, or openai_compatible"}, nil
	}
	name := strings.TrimSpace(request.Body.Name)
	if name == "" {
		return CreateLocalLLMProvider400JSONResponse{Code: INVALIDARGUMENT, Message: "provider name is required"}, nil
	}

	cleanURL, urlErr := localllm.ValidateEndpointURL(request.Body.BaseUrl)
	if urlErr != nil {
		return CreateLocalLLMProvider400JSONResponse{Code: INVALIDARGUMENT, Message: urlErr.Error()}, nil
	}

	sealedKey, sealStatus, sealErr := s.sealOptionalSecret(derefString(request.Body.ApiKey))
	if sealStatus != http.StatusOK {
		return CreateLocalLLMProvider503JSONResponse(sealErr), nil
	}

	var modelIDs []string
	if request.Body.ModelIds != nil {
		modelIDs = *request.Body.ModelIds
	}
	airGapped := false
	if request.Body.AirGappedFallback != nil {
		airGapped = *request.Body.AirGappedFallback
	}
	enabled := true
	if request.Body.Enabled != nil {
		enabled = *request.Body.Enabled
	}

	created, err := s.repo.CreateLocalLLMProvider(ctx, store.CreateLocalLLMProviderParams{
		TeamID:            teamID,
		Name:              name,
		ProviderType:      string(request.Body.ProviderType),
		BaseURL:           cleanURL,
		ModelIDs:          modelIDs,
		EncryptedAPIKey:   sealedKey,
		AirGappedFallback: airGapped,
		Enabled:           enabled,
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			return CreateLocalLLMProvider409JSONResponse{Code: CONFLICT, Message: "a local LLM provider with that name already exists"}, nil
		}
		if errors.Is(err, store.ErrInvalidInput) {
			return CreateLocalLLMProvider400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid provider parameters"}, nil
		}
		return CreateLocalLLMProvider503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	return CreateLocalLLMProvider201JSONResponse(toAPILocalLLMProvider(created)), nil
}

// UpdateLocalLLMProvider updates a local/LAN LLM endpoint configuration.
func (s *Server) UpdateLocalLLMProvider(ctx context.Context, request UpdateLocalLLMProviderRequestObject) (UpdateLocalLLMProviderResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return UpdateLocalLLMProvider401JSONResponse(errBody), nil
		}
		return UpdateLocalLLMProvider503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	providerID := request.ProviderId.String()
	if _, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/governance/model-auth", acl.ActionManage, "local_llm"); aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return UpdateLocalLLMProvider503JSONResponse(aclErr), nil
		}
		return UpdateLocalLLMProvider403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return UpdateLocalLLMProvider400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	existing, err := s.repo.GetLocalLLMProvider(ctx, teamID, providerID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return UpdateLocalLLMProvider404JSONResponse{Code: NOTFOUND, Message: "local LLM provider not found"}, nil
		}
		return UpdateLocalLLMProvider503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	name := existing.Name
	if request.Body.Name != nil && strings.TrimSpace(*request.Body.Name) != "" {
		name = strings.TrimSpace(*request.Body.Name)
	}
	providerType := existing.ProviderType
	if request.Body.ProviderType != nil {
		if !request.Body.ProviderType.Valid() {
			return UpdateLocalLLMProvider400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid providerType"}, nil
		}
		providerType = string(*request.Body.ProviderType)
	}
	baseURL := existing.BaseURL
	if request.Body.BaseUrl != nil && strings.TrimSpace(*request.Body.BaseUrl) != "" {
		cleanURL, urlErr := localllm.ValidateEndpointURL(*request.Body.BaseUrl)
		if urlErr != nil {
			return UpdateLocalLLMProvider400JSONResponse{Code: INVALIDARGUMENT, Message: urlErr.Error()}, nil
		}
		baseURL = cleanURL
	}
	modelIDs := existing.ModelIDs
	if request.Body.ModelIds != nil {
		modelIDs = *request.Body.ModelIds
	}
	replaceKey := false
	sealedKey := ""
	if request.Body.ApiKey != nil {
		replaceKey = true
		var sealStatus int
		var sealErr Error
		sealedKey, sealStatus, sealErr = s.sealOptionalSecret(*request.Body.ApiKey)
		if sealStatus != http.StatusOK {
			return UpdateLocalLLMProvider503JSONResponse(sealErr), nil
		}
	}
	airGapped := existing.AirGappedFallback
	if request.Body.AirGappedFallback != nil {
		airGapped = *request.Body.AirGappedFallback
	}
	enabled := existing.Enabled
	if request.Body.Enabled != nil {
		enabled = *request.Body.Enabled
	}

	updated, err := s.repo.UpdateLocalLLMProvider(ctx, store.UpdateLocalLLMProviderParams{
		TeamID:            teamID,
		ProviderID:        providerID,
		Name:              name,
		ProviderType:      providerType,
		BaseURL:           baseURL,
		ModelIDs:          modelIDs,
		EncryptedAPIKey:   sealedKey,
		ReplaceAPIKey:     replaceKey,
		AirGappedFallback: airGapped,
		Enabled:           enabled,
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			return UpdateLocalLLMProvider409JSONResponse{Code: CONFLICT, Message: "a local LLM provider with that name already exists"}, nil
		}
		if errors.Is(err, store.ErrInvalidInput) {
			return UpdateLocalLLMProvider400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid provider parameters"}, nil
		}
		if errors.Is(err, store.ErrNotFound) {
			return UpdateLocalLLMProvider404JSONResponse{Code: NOTFOUND, Message: "local LLM provider not found"}, nil
		}
		return UpdateLocalLLMProvider503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	return UpdateLocalLLMProvider200JSONResponse(toAPILocalLLMProvider(updated)), nil
}

// DeleteLocalLLMProvider deletes a local/LAN LLM endpoint.
func (s *Server) DeleteLocalLLMProvider(ctx context.Context, request DeleteLocalLLMProviderRequestObject) (DeleteLocalLLMProviderResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return DeleteLocalLLMProvider401JSONResponse(errBody), nil
		}
		return DeleteLocalLLMProvider503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	providerID := request.ProviderId.String()
	if _, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/governance/model-auth", acl.ActionManage, "local_llm"); aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return DeleteLocalLLMProvider503JSONResponse(aclErr), nil
		}
		return DeleteLocalLLMProvider403JSONResponse(aclErr), nil
	}

	if err := s.repo.DeleteLocalLLMProvider(ctx, teamID, providerID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return DeleteLocalLLMProvider404JSONResponse{Code: NOTFOUND, Message: "local LLM provider not found"}, nil
		}
		return DeleteLocalLLMProvider503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	return DeleteLocalLLMProvider204Response{}, nil
}

// CheckLocalLLMProvider probes a local/LAN LLM endpoint for health and available models.
func (s *Server) CheckLocalLLMProvider(ctx context.Context, request CheckLocalLLMProviderRequestObject) (CheckLocalLLMProviderResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return CheckLocalLLMProvider401JSONResponse(errBody), nil
		}
		return CheckLocalLLMProvider503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	providerID := request.ProviderId.String()
	if _, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/workspaces", acl.ActionView, "local_llm"); aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return CheckLocalLLMProvider503JSONResponse(aclErr), nil
		}
		return CheckLocalLLMProvider403JSONResponse(aclErr), nil
	}

	provider, err := s.repo.GetLocalLLMProvider(ctx, teamID, providerID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return CheckLocalLLMProvider404JSONResponse{Code: NOTFOUND, Message: "local LLM provider not found"}, nil
		}
		return CheckLocalLLMProvider503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	apiKey := ""
	if provider.EncryptedAPIKey != "" {
		if s.sealer == nil {
			_, _ = s.repo.UpdateLocalLLMProviderHealth(ctx, store.UpdateLocalLLMProviderHealthParams{
				TeamID:           teamID,
				ProviderID:       providerID,
				LastHealthStatus: "unavailable",
				ModelIDs:         provider.ModelIDs,
			})
			return CheckLocalLLMProvider503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "master key sealer unavailable"}, nil
		}
		opened, openErr := s.sealer.Open(provider.EncryptedAPIKey)
		if openErr != nil {
			return CheckLocalLLMProvider503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to unseal local LLM API key"}, nil
		}
		apiKey = opened
	}

	discovered, probeErr := s.localLLMProber.CheckHealth(ctx, provider.ProviderType, provider.BaseURL, apiKey)
	if probeErr != nil {
		_, _ = s.repo.UpdateLocalLLMProviderHealth(ctx, store.UpdateLocalLLMProviderHealthParams{
			TeamID:           teamID,
			ProviderID:       providerID,
			LastHealthStatus: "unavailable",
			ModelIDs:         provider.ModelIDs,
		})
		return CheckLocalLLMProvider503JSONResponse{Code: SOURCEUNAVAILABLE, Message: probeErr.Error()}, nil
	}

	modelsToSave := provider.ModelIDs
	if len(discovered) > 0 {
		modelsToSave = discovered
	}
	updated, updErr := s.repo.UpdateLocalLLMProviderHealth(ctx, store.UpdateLocalLLMProviderHealthParams{
		TeamID:           teamID,
		ProviderID:       providerID,
		LastHealthStatus: "ok",
		ModelIDs:         modelsToSave,
	})
	checkedAt := time.Now().UTC()
	if updErr == nil && updated.LastCheckedAt != nil {
		checkedAt = *updated.LastCheckedAt
	}

	return CheckLocalLLMProvider200JSONResponse{
		ProviderId:       parseOpenAPIUUID(providerID),
		Status:           LocalLLMHealthStatusOk,
		Message:          "local LLM endpoint reachable",
		DiscoveredModels: modelsToSave,
		CheckedAt:        checkedAt,
	}, nil
}
