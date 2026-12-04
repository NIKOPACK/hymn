package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/auth"
	"github.com/hymn-dev/hymn/apps/server/internal/capability"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
)

func (s *Server) authorizeTeamAction(
	ctx context.Context,
	teamID string,
	userID string,
	nodePath string,
	action acl.Action,
) (store.TeamMemberRecord, int, Error) {
	if s.repo == nil || s.aclEngine == nil {
		return store.TeamMemberRecord{}, http.StatusServiceUnavailable, Error{
			Code:    SOURCEUNAVAILABLE,
			Message: "authorization source unavailable",
		}
	}

	member, err := s.repo.GetTeamMemberByUser(ctx, teamID, userID)
	memberID := ""
	if err != nil {
		if isSourceUnavailable(err) {
			return store.TeamMemberRecord{}, http.StatusServiceUnavailable, Error{
				Code:    SOURCEUNAVAILABLE,
				Message: "authorization source unavailable",
			}
		}
		if !errors.Is(err, store.ErrNotFound) {
			return store.TeamMemberRecord{}, http.StatusServiceUnavailable, Error{
				Code:    SOURCEUNAVAILABLE,
				Message: "authorization source unavailable",
			}
		}
	} else {
		memberID = member.ID
	}

	decision, checkErr := s.aclEngine.Check(ctx, teamID, memberID, acl.Node{Path: nodePath}, action)
	if decision.Reason == acl.ReasonSourceUnavailable {
		return store.TeamMemberRecord{}, http.StatusServiceUnavailable, Error{
			Code:    SOURCEUNAVAILABLE,
			Message: "authorization source unavailable",
		}
	}
	if checkErr == nil && !decision.Allowed && decision.Reason == acl.ReasonApprovalRequired {
		return store.TeamMemberRecord{}, http.StatusForbidden, Error{
			Code:    APPROVALREQUIRED,
			Message: "approval required for team resource",
		}
	}
	if checkErr != nil || !decision.Allowed {
		return store.TeamMemberRecord{}, http.StatusForbidden, Error{
			Code:    ACLDENIED,
			Message: "access denied for team resource",
		}
	}

	return member, http.StatusOK, Error{}
}

func (s *Server) requireTeamCapability(ctx context.Context, teamID, capabilityKey string) (int, Error) {
	if s.repo == nil {
		return http.StatusServiceUnavailable, Error{
			Code:    SOURCEUNAVAILABLE,
			Message: "capability store unavailable",
		}
	}
	if _, ok := capability.Lookup(capabilityKey); !ok {
		return http.StatusForbidden, Error{
			Code:    CAPABILITYDISABLED,
			Message: "unknown capability " + capabilityKey,
		}
	}
	enabled, err := s.repo.IsCapabilityEnabled(ctx, teamID, capabilityKey)
	if err != nil {
		return http.StatusServiceUnavailable, Error{
			Code:    SOURCEUNAVAILABLE,
			Message: "failed to verify team capability",
		}
	}
	if !enabled {
		return http.StatusForbidden, Error{
			Code:    CAPABILITYDISABLED,
			Message: "capability " + capabilityKey + " is disabled for this team",
		}
	}
	return http.StatusOK, Error{}
}

func (s *Server) requireAnyTeamCapability(ctx context.Context, teamID string, capabilityKeys ...string) (int, Error) {
	if s.repo == nil {
		return http.StatusServiceUnavailable, Error{
			Code:    SOURCEUNAVAILABLE,
			Message: "capability store unavailable",
		}
	}
	for _, capabilityKey := range capabilityKeys {
		if _, ok := capability.Lookup(capabilityKey); !ok {
			continue
		}
		enabled, err := s.repo.IsCapabilityEnabled(ctx, teamID, capabilityKey)
		if err != nil {
			return http.StatusServiceUnavailable, Error{
				Code:    SOURCEUNAVAILABLE,
				Message: "failed to verify team capability",
			}
		}
		if enabled {
			return http.StatusOK, Error{}
		}
	}
	return http.StatusForbidden, Error{
		Code:    CAPABILITYDISABLED,
		Message: "required capability (" + strings.Join(capabilityKeys, " or ") + ") is disabled for this team",
	}
}

func (s *Server) authorizeTeamCapability(
	ctx context.Context,
	teamID string,
	userID string,
	nodePath string,
	action acl.Action,
	capabilityKey string,
) (store.TeamMemberRecord, int, Error) {
	member, aclStatus, aclErr := s.authorizeTeamAction(ctx, teamID, userID, nodePath, action)
	if aclStatus != http.StatusOK {
		return store.TeamMemberRecord{}, aclStatus, aclErr
	}
	capStatus, capErr := s.requireTeamCapability(ctx, teamID, capabilityKey)
	if capStatus != http.StatusOK {
		return store.TeamMemberRecord{}, capStatus, capErr
	}
	return member, http.StatusOK, Error{}
}

// ListTeams lists all team spaces the authenticated user belongs to.
func (s *Server) ListTeams(ctx context.Context, _ ListTeamsRequestObject) (ListTeamsResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListTeams401JSONResponse(errBody), nil
		}
		return ListTeams503JSONResponse(errBody), nil
	}

	teams, err := s.repo.ListTeamsForUser(ctx, user.ID)
	if err != nil {
		return ListTeams503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	return ListTeams200JSONResponse{
		Items: toAPITeamList(teams),
	}, nil
}

// CreateTeam creates a new isolated team space in Day-0 egalitarian mode.
func (s *Server) CreateTeam(ctx context.Context, request CreateTeamRequestObject) (CreateTeamResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return CreateTeam401JSONResponse(errBody), nil
		}
		return CreateTeam503JSONResponse(errBody), nil
	}
	if request.Body == nil {
		return CreateTeam400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "request body is required",
		}, nil
	}

	teamName := strings.TrimSpace(request.Body.Name)
	if len(teamName) == 0 || len(teamName) > 64 {
		return CreateTeam400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "team name must be between 1 and 64 characters",
		}, nil
	}
	if !request.Body.GitProvider.Valid() {
		return CreateTeam400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "gitProvider must be github, gitlab, or forgejo",
		}, nil
	}
	if !request.Body.ModelAuthMode.Valid() {
		return CreateTeam400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "modelAuthMode must be byos or litellm_gateway",
		}, nil
	}

	sharing := StrictPersonal
	if request.Body.ByosAccountSharing != nil {
		if !request.Body.ByosAccountSharing.Valid() {
			return CreateTeam400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "byosAccountSharing must be strict_personal or team_shared",
			}, nil
		}
		sharing = *request.Body.ByosAccountSharing
	}

	gatewayURL := ""
	if request.Body.GatewayBaseUrl != nil {
		validatedURL, urlErr := s.validateTeamGatewayURL(*request.Body.GatewayBaseUrl)
		if urlErr != nil {
			return CreateTeam400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: urlErr.Error(),
			}, nil
		}
		gatewayURL = validatedURL
	}

	defaultModel := ""
	if request.Body.DefaultModel != nil {
		defaultModel = strings.TrimSpace(*request.Body.DefaultModel)
	}

	team, err := s.repo.CreateTeam(ctx, store.CreateTeamParams{
		UserID:              user.ID,
		Name:                teamName,
		GitProvider:         string(request.Body.GitProvider),
		ModelAuthMode:       string(request.Body.ModelAuthMode),
		ByosAccountSharing:  string(sharing),
		GatewayBaseURL:      gatewayURL,
		DefaultModel:        defaultModel,
		DefaultCapabilities: capability.DefaultEnabled(),
	})
	if err != nil {
		return CreateTeam503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	return CreateTeam201JSONResponse(toAPITeam(team)), nil
}

// JoinTeamByInvite joins an existing team space using an invite code.
func (s *Server) JoinTeamByInvite(ctx context.Context, request JoinTeamByInviteRequestObject) (JoinTeamByInviteResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return JoinTeamByInvite401JSONResponse(errBody), nil
		}
		return JoinTeamByInvite503JSONResponse(errBody), nil
	}
	if request.Body == nil {
		return JoinTeamByInvite400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "request body is required",
		}, nil
	}

	code := strings.ToUpper(strings.TrimSpace(request.Body.Code))
	if code == "" {
		return JoinTeamByInvite400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "invite code is required",
		}, nil
	}

	team, err := s.repo.JoinTeamByInvite(ctx, user.ID, code)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			return JoinTeamByInvite404JSONResponse{
				Code:    NOTFOUND,
				Message: "invite code not found",
			}, nil
		case errors.Is(err, store.ErrInvalidInvite):
			return JoinTeamByInvite400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "invite code is expired, revoked, or exhausted",
			}, nil
		case errors.Is(err, store.ErrConflict):
			return JoinTeamByInvite409JSONResponse{
				Code:    CONFLICT,
				Message: "you are already a member of this team space",
			}, nil
		default:
			return JoinTeamByInvite503JSONResponse{
				Code:    SOURCEUNAVAILABLE,
				Message: "database unavailable",
			}, nil
		}
	}

	if s.aclEngine != nil {
		s.aclEngine.InvalidateTeam(team.ID)
	}
	return JoinTeamByInvite200JSONResponse(toAPITeam(team)), nil
}

// GetTeam returns details for a team space the caller belongs to.
func (s *Server) GetTeam(ctx context.Context, request GetTeamRequestObject) (GetTeamResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return GetTeam401JSONResponse(errBody), nil
		}
		return GetTeam503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team", acl.ActionView)
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return GetTeam503JSONResponse(aclErr), nil
		}
		return GetTeam403JSONResponse(aclErr), nil
	}

	team, err := s.repo.GetTeamForUser(ctx, teamID, user.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return GetTeam403JSONResponse{
				Code:    ACLDENIED,
				Message: "access denied for team resource",
			}, nil
		}
		return GetTeam503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	return GetTeam200JSONResponse(toAPITeam(team)), nil
}

// ListTeamMembers returns members of a team space.
func (s *Server) ListTeamMembers(ctx context.Context, request ListTeamMembersRequestObject) (ListTeamMembersResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListTeamMembers401JSONResponse(errBody), nil
		}
		return ListTeamMembers503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/members", acl.ActionView, "team_space_core")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListTeamMembers503JSONResponse(aclErr), nil
		}
		return ListTeamMembers403JSONResponse(aclErr), nil
	}

	members, err := s.repo.ListTeamMembers(ctx, teamID)
	if err != nil {
		return ListTeamMembers503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	items := make([]TeamMember, 0, len(members))
	for _, m := range members {
		items = append(items, toAPITeamMember(m))
	}
	return ListTeamMembers200JSONResponse{Items: items}, nil
}

// ListTeamInvites returns invites for a team space.
func (s *Server) ListTeamInvites(ctx context.Context, request ListTeamInvitesRequestObject) (ListTeamInvitesResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListTeamInvites401JSONResponse(errBody), nil
		}
		return ListTeamInvites503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/invites", acl.ActionView, "team_space_core")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListTeamInvites503JSONResponse(aclErr), nil
		}
		return ListTeamInvites403JSONResponse(aclErr), nil
	}

	invites, err := s.repo.ListTeamInvites(ctx, teamID)
	if err != nil {
		return ListTeamInvites503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	items := make([]TeamInvite, 0, len(invites))
	for _, inv := range invites {
		items = append(items, toAPITeamInvite(inv))
	}
	return ListTeamInvites200JSONResponse{Items: items}, nil
}

// CreateTeamInvite generates an invite code for a team space.
func (s *Server) CreateTeamInvite(ctx context.Context, request CreateTeamInviteRequestObject) (CreateTeamInviteResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return CreateTeamInvite401JSONResponse(errBody), nil
		}
		return CreateTeamInvite503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/invites", acl.ActionWrite, "team_space_core")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return CreateTeamInvite503JSONResponse(aclErr), nil
		}
		return CreateTeamInvite403JSONResponse(aclErr), nil
	}

	maxUses := int32(5)
	expiresInHours := int32(72)
	if request.Body != nil {
		if request.Body.MaxUses != nil {
			if *request.Body.MaxUses < 1 || *request.Body.MaxUses > 100 {
				return CreateTeamInvite400JSONResponse{
					Code:    INVALIDARGUMENT,
					Message: "maxUses must be between 1 and 100",
				}, nil
			}
			maxUses = *request.Body.MaxUses
		}
		if request.Body.ExpiresInHours != nil {
			if *request.Body.ExpiresInHours < 1 || *request.Body.ExpiresInHours > 720 {
				return CreateTeamInvite400JSONResponse{
					Code:    INVALIDARGUMENT,
					Message: "expiresInHours must be between 1 and 720",
				}, nil
			}
			expiresInHours = *request.Body.ExpiresInHours
		}
	}

	code, err := auth.GenerateInviteCode()
	if err != nil {
		return CreateTeamInvite503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "failed to generate invite code",
		}, nil
	}

	invite, err := s.repo.CreateTeamInvite(ctx, store.CreateInviteParams{
		TeamID:            teamID,
		CreatedByMemberID: member.ID,
		Code:              code,
		MaxUses:           maxUses,
		ExpiresAt:         time.Now().UTC().Add(time.Duration(expiresInHours) * time.Hour),
	})
	if err != nil {
		return CreateTeamInvite503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	return CreateTeamInvite201JSONResponse(toAPITeamInvite(invite)), nil
}

// RevokeTeamInvite revokes a team invite code (Team Owner governance only).
func (s *Server) RevokeTeamInvite(ctx context.Context, request RevokeTeamInviteRequestObject) (RevokeTeamInviteResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return RevokeTeamInvite401JSONResponse(errBody), nil
		}
		return RevokeTeamInvite503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/governance/invites", acl.ActionManage, "team_space_core")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return RevokeTeamInvite503JSONResponse(aclErr), nil
		}
		return RevokeTeamInvite403JSONResponse(aclErr), nil
	}

	if err := s.repo.RevokeTeamInvite(ctx, teamID, request.InviteId.String()); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return RevokeTeamInvite404JSONResponse{
				Code:    NOTFOUND,
				Message: "invite not found",
			}, nil
		}
		return RevokeTeamInvite503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	return RevokeTeamInvite204Response{}, nil
}

// SetTeamCapability toggles a v0.1 capability block for a team space (Team Owner governance only).
func (s *Server) SetTeamCapability(ctx context.Context, request SetTeamCapabilityRequestObject) (SetTeamCapabilityResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return SetTeamCapability401JSONResponse(errBody), nil
		}
		return SetTeamCapability503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team/governance/capabilities", acl.ActionManage)
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return SetTeamCapability503JSONResponse(aclErr), nil
		}
		return SetTeamCapability403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return SetTeamCapability400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "request body is required",
		}, nil
	}

	if !request.CapabilityKey.Valid() {
		return SetTeamCapability400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "unknown capability key",
		}, nil
	}

	def, ok := capability.Lookup(string(request.CapabilityKey))
	if !ok {
		return SetTeamCapability400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "unknown capability key",
		}, nil
	}

	if request.CapabilityKey == CapabilityKeyTeamSpaceCore && !request.Body.Enabled {
		return SetTeamCapability400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "team_space_core cannot be disabled",
		}, nil
	}

	if request.Body.Enabled && !def.Shipped {
		return SetTeamCapability400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "capability is reserved for " + def.Release + " and not yet shipped",
		}, nil
	}

	updated, err := s.repo.SetTeamCapability(ctx, teamID, user.ID, def.Key, request.Body.Enabled)
	if err != nil {
		return SetTeamCapability503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	if def.Key == "tree_acl" {
		s.aclEngine.InvalidateTeam(teamID)
	}

	return SetTeamCapability200JSONResponse(toAPITeam(updated)), nil
}
