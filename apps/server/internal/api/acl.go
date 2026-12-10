package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
)

func (s *Server) explainNodes(
	ctx context.Context,
	teamID string,
	memberID string,
	nodes []store.PermissionNodeRecord,
) ([]EffectivePermission, error) {
	items := make([]EffectivePermission, 0, len(nodes))
	for _, n := range nodes {
		eff, err := s.aclEngine.Explain(ctx, teamID, memberID, n.Path)
		if err != nil {
			return nil, err
		}
		roleNames := eff.SourceRoleNames
		if roleNames == nil {
			roleNames = []string{}
		}
		items = append(items, EffectivePermission{
			NodeId:          parseOpenAPIUUID(n.ID),
			NodePath:        n.Path,
			Permission:      AclPermission(eff.Permission),
			SourceType:      AclEffectiveSourceType(eff.SourceType),
			SourceNodePath:  eff.SourceNodePath,
			SourceRoleNames: roleNames,
			Inherited:       eff.Inherited,
		})
	}
	return items, nil
}

// GetACLOverview returns the Tree ACL overview for a team space.
func (s *Server) GetACLOverview(ctx context.Context, request GetACLOverviewRequestObject) (GetACLOverviewResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return GetACLOverview401JSONResponse(errBody), nil
		}
		return GetACLOverview503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team", acl.ActionView, "team_space_core")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return GetACLOverview503JSONResponse(aclErr), nil
		}
		return GetACLOverview403JSONResponse(aclErr), nil
	}

	capStatus, capErr := s.requireAnyTeamCapability(ctx, teamID, "tree_acl", "access_resource_map")
	if capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return GetACLOverview503JSONResponse(capErr), nil
		}
		return GetACLOverview403JSONResponse(capErr), nil
	}

	team, err := s.repo.GetTeamForUser(ctx, teamID, user.ID)
	if err != nil {
		return GetACLOverview503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	nodes, err := s.repo.ListPermissionNodes(ctx, teamID)
	if err != nil {
		return GetACLOverview503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	roles, err := s.repo.ListTeamRoles(ctx, teamID)
	if err != nil {
		return GetACLOverview503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	members, err := s.repo.ListTeamMembers(ctx, teamID)
	if err != nil {
		return GetACLOverview503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	memberRoles, err := s.repo.ListTeamMemberRoles(ctx, teamID)
	if err != nil {
		return GetACLOverview503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	entries, err := s.repo.ListACLEntries(ctx, teamID)
	if err != nil {
		return GetACLOverview503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	callerEff, err := s.explainNodes(ctx, teamID, member.ID, nodes)
	if err != nil {
		return GetACLOverview503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "authorization source unavailable"}, nil
	}

	manageDec, manageErr := s.aclEngine.Check(ctx, teamID, member.ID, acl.Node{Path: "/team/governance/acl"}, acl.ActionManage)
	if manageErr != nil || manageDec.Reason == acl.ReasonSourceUnavailable {
		return GetACLOverview503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "authorization source unavailable"}, nil
	}
	canManage := manageDec.Allowed

	govViewDec, govViewErr := s.aclEngine.Check(ctx, teamID, member.ID, acl.Node{Path: "/team/governance/acl"}, acl.ActionView)
	if govViewErr != nil || govViewDec.Reason == acl.ReasonSourceUnavailable {
		return GetACLOverview503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "authorization source unavailable"}, nil
	}
	canViewGov := govViewDec.Allowed

	rolesByMember := make(map[string][]string)
	for _, mr := range memberRoles {
		rolesByMember[mr.MemberID] = append(rolesByMember[mr.MemberID], mr.RoleID)
	}
	callerRoleSet := make(map[string]struct{}, len(rolesByMember[member.ID]))
	for _, rid := range rolesByMember[member.ID] {
		callerRoleSet[rid] = struct{}{}
	}
	overrideCounts := make(map[string]int32)
	for _, e := range entries {
		if e.SubjectType == "member" && e.MemberID != "" {
			overrideCounts[e.MemberID]++
		}
	}

	visibleNodeIDs := make(map[string]struct{}, len(nodes))
	filteredCallerEff := make([]EffectivePermission, 0, len(callerEff))
	for _, eff := range callerEff {
		if team.ACLMode == "tree_acl" && eff.Permission == AclPermissionDeny {
			continue
		}
		visibleNodeIDs[eff.NodeId.String()] = struct{}{}
		filteredCallerEff = append(filteredCallerEff, eff)
	}

	apiNodes := make([]PermissionNode, 0, len(nodes))
	for _, n := range nodes {
		if _, visible := visibleNodeIDs[n.ID]; !visible {
			continue
		}
		apiNodes = append(apiNodes, toAPIPermissionNode(n))
	}
	apiRoles := make([]TeamRole, 0, len(roles))
	for _, r := range roles {
		if team.ACLMode == "tree_acl" && !canViewGov {
			if _, bound := callerRoleSet[r.ID]; !bound {
				continue
			}
		}
		apiRoles = append(apiRoles, toAPITeamRole(r))
	}
	apiMembers := make([]AclMemberSummary, 0, len(members))
	for _, m := range members {
		if team.ACLMode == "tree_acl" && !canViewGov && m.ID != member.ID {
			continue
		}
		apiMembers = append(apiMembers, AclMemberSummary{
			Id:            parseOpenAPIUUID(m.ID),
			TeamId:        parseOpenAPIUUID(m.TeamID),
			MemberType:    TeamMemberType(m.MemberType),
			DisplayName:   m.DisplayName,
			Email:         m.Email,
			IsOwner:       m.IsOwner,
			RoleIds:       parseUUIDSlice(rolesByMember[m.ID]),
			OverrideCount: overrideCounts[m.ID],
			CreatedAt:     m.CreatedAt,
		})
	}
	apiEntries := make([]AclEntry, 0, len(entries))
	if team.ACLMode != "tree_acl" || canViewGov {
		for _, e := range entries {
			if _, visible := visibleNodeIDs[e.NodeID]; !visible {
				continue
			}
			apiEntries = append(apiEntries, toAPIACLEntry(e))
		}
	}

	return GetACLOverview200JSONResponse{
		AclMode:         AclMode(team.ACLMode),
		Nodes:           apiNodes,
		Roles:           apiRoles,
		Members:         apiMembers,
		Entries:         apiEntries,
		CallerEffective: filteredCallerEff,
		CanManage:       canManage,
	}, nil
}

// GetACLEffective explains effective permissions and provenance for a team member across all nodes.
func (s *Server) GetACLEffective(ctx context.Context, request GetACLEffectiveRequestObject) (GetACLEffectiveResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return GetACLEffective401JSONResponse(errBody), nil
		}
		return GetACLEffective503JSONResponse(errBody), nil
	}

	if s.repo == nil || s.aclEngine == nil {
		return GetACLEffective503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "authorization source unavailable"}, nil
	}

	teamID := request.TeamId.String()
	caller, err := s.repo.GetTeamMemberByUser(ctx, teamID, user.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return GetACLEffective403JSONResponse{Code: ACLDENIED, Message: "access denied for team resource"}, nil
		}
		return GetACLEffective503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "authorization source unavailable"}, nil
	}

	capStatus, capErr := s.requireAnyTeamCapability(ctx, teamID, "tree_acl", "access_resource_map")
	if capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return GetACLEffective503JSONResponse(capErr), nil
		}
		return GetACLEffective403JSONResponse(capErr), nil
	}

	targetMemberID := caller.ID
	if request.Params.MemberId != nil && request.Params.MemberId.String() != caller.ID {
		_, aclStatus, aclErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team/governance/acl", acl.ActionView)
		if aclStatus != http.StatusOK {
			if aclStatus == http.StatusServiceUnavailable {
				return GetACLEffective503JSONResponse(aclErr), nil
			}
			return GetACLEffective403JSONResponse(aclErr), nil
		}
		targetMemberID = request.Params.MemberId.String()
		members, listErr := s.repo.ListTeamMembers(ctx, teamID)
		if listErr != nil {
			return GetACLEffective503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		found := false
		for _, m := range members {
			if m.ID == targetMemberID {
				found = true
				break
			}
		}
		if !found {
			return GetACLEffective404JSONResponse{Code: NOTFOUND, Message: "team member not found"}, nil
		}
	}

	team, err := s.repo.GetTeamForUser(ctx, teamID, user.ID)
	if err != nil {
		return GetACLEffective503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	nodes, err := s.repo.ListPermissionNodes(ctx, teamID)
	if err != nil {
		return GetACLEffective503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	items, err := s.explainNodes(ctx, teamID, targetMemberID, nodes)
	if err != nil {
		return GetACLEffective503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "authorization source unavailable"}, nil
	}

	if team.ACLMode == "tree_acl" && targetMemberID == caller.ID {
		govViewDec, govViewErr := s.aclEngine.Check(ctx, teamID, caller.ID, acl.Node{Path: "/team/governance/acl"}, acl.ActionView)
		if govViewErr != nil || govViewDec.Reason == acl.ReasonSourceUnavailable {
			return GetACLEffective503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "authorization source unavailable"}, nil
		}
		if !govViewDec.Allowed {
			visible := make([]EffectivePermission, 0, len(items))
			for _, it := range items {
				if it.Permission != AclPermissionDeny {
					visible = append(visible, it)
				}
			}
			items = visible
		}
	}

	return GetACLEffective200JSONResponse{
		AclMode:  AclMode(team.ACLMode),
		MemberId: parseOpenAPIUUID(targetMemberID),
		Items:    items,
	}, nil
}

// CreateTeamRole creates a custom ACL role inside a team space.
func (s *Server) CreateTeamRole(ctx context.Context, request CreateTeamRoleRequestObject) (CreateTeamRoleResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return CreateTeamRole401JSONResponse(errBody), nil
		}
		return CreateTeamRole503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team/governance/acl", acl.ActionManage)
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return CreateTeamRole503JSONResponse(aclErr), nil
		}
		return CreateTeamRole403JSONResponse(aclErr), nil
	}
	capStatus, capErr := s.requireAnyTeamCapability(ctx, teamID, "tree_acl", "access_resource_map")
	if capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return CreateTeamRole503JSONResponse(capErr), nil
		}
		return CreateTeamRole403JSONResponse(capErr), nil
	}

	if request.Body == nil || strings.TrimSpace(request.Body.Name) == "" {
		return CreateTeamRole400JSONResponse{Code: INVALIDARGUMENT, Message: "role name is required"}, nil
	}

	landing := "desk"
	if request.Body.DefaultLandingView != nil {
		if !request.Body.DefaultLandingView.Valid() {
			return CreateTeamRole400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid defaultLandingView"}, nil
		}
		landing = string(*request.Body.DefaultLandingView)
	}
	slug := ""
	if request.Body.Slug != nil {
		slug = *request.Body.Slug
	}

	role, err := s.repo.CreateTeamRole(ctx, store.CreateTeamRoleParams{
		TeamID:             teamID,
		Name:               strings.TrimSpace(request.Body.Name),
		Slug:               slug,
		DefaultLandingView: landing,
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrInvalidInput):
			return CreateTeamRole400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid role name or slug"}, nil
		case errors.Is(err, store.ErrConflict):
			return CreateTeamRole409JSONResponse{Code: CONFLICT, Message: "role name or slug already exists"}, nil
		default:
			return CreateTeamRole503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	s.aclEngine.InvalidateTeam(teamID)
	return CreateTeamRole201JSONResponse(toAPITeamRole(role)), nil
}

// UpdateTeamRole updates an existing ACL role's name or default landing view.
func (s *Server) UpdateTeamRole(ctx context.Context, request UpdateTeamRoleRequestObject) (UpdateTeamRoleResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return UpdateTeamRole401JSONResponse(errBody), nil
		}
		return UpdateTeamRole503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team/governance/acl", acl.ActionManage)
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return UpdateTeamRole503JSONResponse(aclErr), nil
		}
		return UpdateTeamRole403JSONResponse(aclErr), nil
	}
	capStatus, capErr := s.requireAnyTeamCapability(ctx, teamID, "tree_acl", "access_resource_map")
	if capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return UpdateTeamRole503JSONResponse(capErr), nil
		}
		return UpdateTeamRole403JSONResponse(capErr), nil
	}

	if request.Body == nil || (request.Body.Name == nil && request.Body.DefaultLandingView == nil) {
		return UpdateTeamRole400JSONResponse{Code: INVALIDARGUMENT, Message: "at least one field must be provided"}, nil
	}

	name := ""
	if request.Body.Name != nil {
		name = strings.TrimSpace(*request.Body.Name)
		if name == "" || len(name) > 64 {
			return UpdateTeamRole400JSONResponse{Code: INVALIDARGUMENT, Message: "role name must be between 1 and 64 characters"}, nil
		}
	}
	landing := ""
	if request.Body.DefaultLandingView != nil {
		if !request.Body.DefaultLandingView.Valid() {
			return UpdateTeamRole400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid defaultLandingView"}, nil
		}
		landing = string(*request.Body.DefaultLandingView)
	}

	role, err := s.repo.UpdateTeamRole(ctx, store.UpdateTeamRoleParams{
		TeamID:             teamID,
		RoleID:             request.RoleId.String(),
		Name:               name,
		DefaultLandingView: landing,
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrInvalidInput):
			return UpdateTeamRole400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid role update payload"}, nil
		case errors.Is(err, store.ErrBotOwnerForbidden):
			return UpdateTeamRole403JSONResponse{Code: ACLDENIED, Message: "bot members cannot hold reserved roles"}, nil
		case errors.Is(err, store.ErrNotFound):
			return UpdateTeamRole404JSONResponse{Code: NOTFOUND, Message: "role not found"}, nil
		case errors.Is(err, store.ErrConflict):
			return UpdateTeamRole409JSONResponse{Code: CONFLICT, Message: "role name or slug already exists"}, nil
		default:
			return UpdateTeamRole503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	s.aclEngine.InvalidateTeam(teamID)
	return UpdateTeamRole200JSONResponse(toAPITeamRole(role)), nil
}

// CloneTeamRole duplicates an existing role and its ACL entries.
func (s *Server) CloneTeamRole(ctx context.Context, request CloneTeamRoleRequestObject) (CloneTeamRoleResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return CloneTeamRole401JSONResponse(errBody), nil
		}
		return CloneTeamRole503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team/governance/acl", acl.ActionManage)
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return CloneTeamRole503JSONResponse(aclErr), nil
		}
		return CloneTeamRole403JSONResponse(aclErr), nil
	}
	capStatus, capErr := s.requireAnyTeamCapability(ctx, teamID, "tree_acl", "access_resource_map")
	if capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return CloneTeamRole503JSONResponse(capErr), nil
		}
		return CloneTeamRole403JSONResponse(capErr), nil
	}

	if request.Body == nil || strings.TrimSpace(request.Body.Name) == "" {
		return CloneTeamRole400JSONResponse{Code: INVALIDARGUMENT, Message: "clone role name is required"}, nil
	}
	slug := ""
	if request.Body.Slug != nil {
		slug = *request.Body.Slug
	}

	role, err := s.repo.CloneTeamRole(ctx, store.CloneTeamRoleParams{
		TeamID:       teamID,
		SourceRoleID: request.RoleId.String(),
		Name:         strings.TrimSpace(request.Body.Name),
		Slug:         slug,
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrInvalidInput):
			return CloneTeamRole400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid role name or slug"}, nil
		case errors.Is(err, store.ErrNotFound):
			return CloneTeamRole404JSONResponse{Code: NOTFOUND, Message: "source role not found"}, nil
		case errors.Is(err, store.ErrConflict):
			return CloneTeamRole409JSONResponse{Code: CONFLICT, Message: "role name or slug already exists"}, nil
		default:
			return CloneTeamRole503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	s.aclEngine.InvalidateTeam(teamID)
	return CloneTeamRole201JSONResponse(toAPITeamRole(role)), nil
}

// DeleteTeamRole deletes an ACL role, migrating or stripping bound members when requested.
func (s *Server) DeleteTeamRole(ctx context.Context, request DeleteTeamRoleRequestObject) (DeleteTeamRoleResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return DeleteTeamRole401JSONResponse(errBody), nil
		}
		return DeleteTeamRole503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team/governance/acl", acl.ActionManage)
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return DeleteTeamRole503JSONResponse(aclErr), nil
		}
		return DeleteTeamRole403JSONResponse(aclErr), nil
	}
	capStatus, capErr := s.requireAnyTeamCapability(ctx, teamID, "tree_acl", "access_resource_map")
	if capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return DeleteTeamRole503JSONResponse(capErr), nil
		}
		return DeleteTeamRole403JSONResponse(capErr), nil
	}

	var migrateTo string
	var stripRole bool
	if request.Body != nil {
		if request.Body.MigrateToRoleId != nil {
			migrateTo = request.Body.MigrateToRoleId.String()
		}
		if request.Body.StripRole != nil {
			stripRole = *request.Body.StripRole
		}
	}
	if migrateTo != "" && stripRole {
		return DeleteTeamRole400JSONResponse{Code: INVALIDARGUMENT, Message: "specify either migrateToRoleId or stripRole, not both"}, nil
	}

	err := s.repo.DeleteTeamRole(ctx, store.DeleteTeamRoleParams{
		TeamID:          teamID,
		RoleID:          request.RoleId.String(),
		MigrateToRoleID: migrateTo,
		StripRole:       stripRole,
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrInvalidInput):
			return DeleteTeamRole400JSONResponse{Code: INVALIDARGUMENT, Message: "cannot migrate a role onto itself"}, nil
		case errors.Is(err, store.ErrBotOwnerForbidden):
			return DeleteTeamRole403JSONResponse{Code: ACLDENIED, Message: "bot members cannot hold reserved roles"}, nil
		case errors.Is(err, store.ErrNotFound):
			return DeleteTeamRole404JSONResponse{Code: NOTFOUND, Message: "role not found"}, nil
		case errors.Is(err, store.ErrConflict):
			return DeleteTeamRole409JSONResponse{Code: CONFLICT, Message: "role still has bound members; specify migrateToRoleId or stripRole"}, nil
		default:
			return DeleteTeamRole503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	s.aclEngine.InvalidateTeam(teamID)
	return DeleteTeamRole204Response{}, nil
}

// SetTeamMemberRoles replaces a team member's bound ACL roles.
func (s *Server) SetTeamMemberRoles(ctx context.Context, request SetTeamMemberRolesRequestObject) (SetTeamMemberRolesResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return SetTeamMemberRoles401JSONResponse(errBody), nil
		}
		return SetTeamMemberRoles503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team/governance/acl", acl.ActionManage)
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return SetTeamMemberRoles503JSONResponse(aclErr), nil
		}
		return SetTeamMemberRoles403JSONResponse(aclErr), nil
	}
	capStatus, capErr := s.requireAnyTeamCapability(ctx, teamID, "tree_acl", "access_resource_map")
	if capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return SetTeamMemberRoles503JSONResponse(capErr), nil
		}
		return SetTeamMemberRoles403JSONResponse(capErr), nil
	}

	if request.Body == nil {
		return SetTeamMemberRoles400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	roleIDs := make([]string, 0, len(request.Body.RoleIds))
	for _, rid := range request.Body.RoleIds {
		roleIDs = append(roleIDs, rid.String())
	}

	updatedRoleIDs, err := s.repo.SetTeamMemberRoles(ctx, teamID, request.MemberId.String(), roleIDs)
	if err != nil {
		if errors.Is(err, store.ErrBotOwnerForbidden) {
			return SetTeamMemberRoles403JSONResponse{Code: ACLDENIED, Message: "bot members cannot hold reserved roles"}, nil
		}
		if errors.Is(err, store.ErrNotFound) {
			return SetTeamMemberRoles404JSONResponse{Code: NOTFOUND, Message: "member or role not found"}, nil
		}
		return SetTeamMemberRoles503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	s.aclEngine.InvalidateTeam(teamID)
	return SetTeamMemberRoles200JSONResponse{
		MemberId: request.MemberId,
		RoleIds:  parseUUIDSlice(updatedRoleIDs),
	}, nil
}

// UpdateTeamMemberOwner promotes or demotes a human member as Team Owner while protecting the last owner.
func (s *Server) UpdateTeamMemberOwner(ctx context.Context, request UpdateTeamMemberOwnerRequestObject) (UpdateTeamMemberOwnerResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return UpdateTeamMemberOwner401JSONResponse(errBody), nil
		}
		return UpdateTeamMemberOwner503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/governance/acl", acl.ActionManage, "team_space_core")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return UpdateTeamMemberOwner503JSONResponse(aclErr), nil
		}
		return UpdateTeamMemberOwner403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return UpdateTeamMemberOwner400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	updated, err := s.repo.UpdateTeamMemberOwner(ctx, teamID, request.MemberId.String(), request.Body.IsOwner)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			return UpdateTeamMemberOwner404JSONResponse{Code: NOTFOUND, Message: "team member not found"}, nil
		case errors.Is(err, store.ErrLastOwnerProtected):
			return UpdateTeamMemberOwner409JSONResponse{Code: LASTOWNERPROTECTED, Message: "cannot demote the last team owner"}, nil
		case errors.Is(err, store.ErrBotOwnerForbidden):
			return UpdateTeamMemberOwner409JSONResponse{Code: CONFLICT, Message: "bot members cannot be team owner"}, nil
		default:
			return UpdateTeamMemberOwner503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	s.aclEngine.InvalidateTeam(teamID)
	return UpdateTeamMemberOwner200JSONResponse(toAPITeamMember(updated)), nil
}

// CreatePermissionNode creates a custom resource folder or target under /team/resources/.
func (s *Server) CreatePermissionNode(ctx context.Context, request CreatePermissionNodeRequestObject) (CreatePermissionNodeResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return CreatePermissionNode401JSONResponse(errBody), nil
		}
		return CreatePermissionNode503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team/governance/acl", acl.ActionManage)
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return CreatePermissionNode503JSONResponse(aclErr), nil
		}
		return CreatePermissionNode403JSONResponse(aclErr), nil
	}
	capStatus, capErr := s.requireAnyTeamCapability(ctx, teamID, "tree_acl", "access_resource_map")
	if capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return CreatePermissionNode503JSONResponse(capErr), nil
		}
		return CreatePermissionNode403JSONResponse(capErr), nil
	}

	if request.Body == nil {
		return CreatePermissionNode400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	nodeKind := "folder"
	if request.Body.NodeKind != nil {
		if !request.Body.NodeKind.Valid() || *request.Body.NodeKind == Root {
			return CreatePermissionNode400JSONResponse{Code: INVALIDARGUMENT, Message: "nodeKind must be folder or resource"}, nil
		}
		nodeKind = string(*request.Body.NodeKind)
	}

	node, err := s.repo.CreatePermissionNode(ctx, store.CreatePermissionNodeParams{
		TeamID:   teamID,
		Path:     request.Body.Path,
		Name:     request.Body.Name,
		NodeKind: nodeKind,
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrInvalidInput):
			return CreatePermissionNode400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid resource node path or name"}, nil
		case errors.Is(err, store.ErrNotFound):
			return CreatePermissionNode404JSONResponse{Code: NOTFOUND, Message: "parent resource folder not found"}, nil
		case errors.Is(err, store.ErrConflict):
			return CreatePermissionNode409JSONResponse{Code: CONFLICT, Message: "permission node path already exists"}, nil
		default:
			return CreatePermissionNode503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	s.aclEngine.InvalidateTeam(teamID)
	return CreatePermissionNode201JSONResponse(toAPIPermissionNode(node)), nil
}

// DeletePermissionNode removes a custom non-system permission node.
func (s *Server) DeletePermissionNode(ctx context.Context, request DeletePermissionNodeRequestObject) (DeletePermissionNodeResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return DeletePermissionNode401JSONResponse(errBody), nil
		}
		return DeletePermissionNode503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team/governance/acl", acl.ActionManage)
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return DeletePermissionNode503JSONResponse(aclErr), nil
		}
		return DeletePermissionNode403JSONResponse(aclErr), nil
	}
	capStatus, capErr := s.requireAnyTeamCapability(ctx, teamID, "tree_acl", "access_resource_map")
	if capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return DeletePermissionNode503JSONResponse(capErr), nil
		}
		return DeletePermissionNode403JSONResponse(capErr), nil
	}

	err := s.repo.DeletePermissionNode(ctx, teamID, request.NodeId.String())
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			return DeletePermissionNode404JSONResponse{Code: NOTFOUND, Message: "permission node not found"}, nil
		case errors.Is(err, store.ErrSystemNodeProtected):
			return DeletePermissionNode409JSONResponse{Code: CONFLICT, Message: "system permission nodes cannot be deleted"}, nil
		case errors.Is(err, store.ErrNodeInUse):
			return DeletePermissionNode409JSONResponse{Code: CONFLICT, Message: "permission node or its subtree still has bound managed resources"}, nil
		default:
			return DeletePermissionNode503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	s.aclEngine.InvalidateTeam(teamID)
	return DeletePermissionNode204Response{}, nil
}

// UpsertACLEntry sets or updates an explicit ACL entry for a role or member on a node.
func (s *Server) UpsertACLEntry(ctx context.Context, request UpsertACLEntryRequestObject) (UpsertACLEntryResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return UpsertACLEntry401JSONResponse(errBody), nil
		}
		return UpsertACLEntry503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team/governance/acl", acl.ActionManage)
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return UpsertACLEntry503JSONResponse(aclErr), nil
		}
		return UpsertACLEntry403JSONResponse(aclErr), nil
	}
	capStatus, capErr := s.requireAnyTeamCapability(ctx, teamID, "tree_acl", "access_resource_map")
	if capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return UpsertACLEntry503JSONResponse(capErr), nil
		}
		return UpsertACLEntry403JSONResponse(capErr), nil
	}

	if request.Body == nil || !request.Body.SubjectType.Valid() || !request.Body.Permission.Valid() {
		return UpsertACLEntry400JSONResponse{Code: INVALIDARGUMENT, Message: "valid subjectType and permission are required"}, nil
	}

	var roleID, memberID string
	if request.Body.RoleId != nil {
		roleID = request.Body.RoleId.String()
	}
	if request.Body.MemberId != nil {
		memberID = request.Body.MemberId.String()
	}

	entry, err := s.repo.UpsertACLEntry(ctx, store.UpsertACLEntryParams{
		TeamID:      teamID,
		NodeID:      request.Body.NodeId.String(),
		SubjectType: string(request.Body.SubjectType),
		RoleID:      roleID,
		MemberID:    memberID,
		Permission:  string(request.Body.Permission),
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrInvalidInput):
			return UpsertACLEntry400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid ACL entry subject or permission"}, nil
		case errors.Is(err, store.ErrNotFound):
			return UpsertACLEntry404JSONResponse{Code: NOTFOUND, Message: "node, role, or member not found"}, nil
		default:
			return UpsertACLEntry503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	s.aclEngine.InvalidateTeam(teamID)
	return UpsertACLEntry200JSONResponse(toAPIACLEntry(entry)), nil
}

// DeleteACLEntry deletes an explicit ACL entry to restore parent inheritance.
func (s *Server) DeleteACLEntry(ctx context.Context, request DeleteACLEntryRequestObject) (DeleteACLEntryResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return DeleteACLEntry401JSONResponse(errBody), nil
		}
		return DeleteACLEntry503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team/governance/acl", acl.ActionManage)
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return DeleteACLEntry503JSONResponse(aclErr), nil
		}
		return DeleteACLEntry403JSONResponse(aclErr), nil
	}
	capStatus, capErr := s.requireAnyTeamCapability(ctx, teamID, "tree_acl", "access_resource_map")
	if capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return DeleteACLEntry503JSONResponse(capErr), nil
		}
		return DeleteACLEntry403JSONResponse(capErr), nil
	}

	if !request.Params.SubjectType.Valid() {
		return DeleteACLEntry400JSONResponse{Code: INVALIDARGUMENT, Message: "valid subjectType is required"}, nil
	}
	var roleID, memberID string
	if request.Params.RoleId != nil {
		roleID = request.Params.RoleId.String()
	}
	if request.Params.MemberId != nil {
		memberID = request.Params.MemberId.String()
	}
	if (request.Params.SubjectType == Role && roleID == "") ||
		(request.Params.SubjectType == Member && memberID == "") {
		return DeleteACLEntry400JSONResponse{Code: INVALIDARGUMENT, Message: "roleId or memberId is required for subjectType"}, nil
	}

	err := s.repo.DeleteACLEntry(ctx, store.DeleteACLEntryParams{
		TeamID:      teamID,
		NodeID:      request.Params.NodeId.String(),
		SubjectType: string(request.Params.SubjectType),
		RoleID:      roleID,
		MemberID:    memberID,
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrInvalidInput):
			return DeleteACLEntry400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid subject parameters"}, nil
		case errors.Is(err, store.ErrNotFound):
			return DeleteACLEntry404JSONResponse{Code: NOTFOUND, Message: "ACL subject or node not found"}, nil
		default:
			return DeleteACLEntry503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	s.aclEngine.InvalidateTeam(teamID)
	return DeleteACLEntry204Response{}, nil
}

func toAPIPermissionNode(n store.PermissionNodeRecord) PermissionNode {
	return PermissionNode{
		Id:        parseOpenAPIUUID(n.ID),
		TeamId:    parseOpenAPIUUID(n.TeamID),
		ParentId:  parseOptionalOpenAPIUUID(n.ParentID),
		Path:      n.Path,
		Name:      n.Name,
		NodeKind:  AclNodeKind(n.NodeKind),
		IsSystem:  n.IsSystem,
		CreatedAt: n.CreatedAt,
	}
}

func toAPITeamRole(r store.TeamRoleRecord) TeamRole {
	return TeamRole{
		Id:                 parseOpenAPIUUID(r.ID),
		TeamId:             parseOpenAPIUUID(r.TeamID),
		Name:               r.Name,
		Slug:               r.Slug,
		IsPreset:           r.IsPreset,
		DefaultLandingView: AclLandingView(r.DefaultLandingView),
		MemberCount:        r.MemberCount,
		CreatedAt:          r.CreatedAt,
		UpdatedAt:          r.UpdatedAt,
	}
}

func toAPIACLEntry(e store.ACLEntryRecord) AclEntry {
	return AclEntry{
		Id:          parseOpenAPIUUID(e.ID),
		TeamId:      parseOpenAPIUUID(e.TeamID),
		NodeId:      parseOpenAPIUUID(e.NodeID),
		SubjectType: AclSubjectType(e.SubjectType),
		RoleId:      parseOptionalOpenAPIUUID(e.RoleID),
		MemberId:    parseOptionalOpenAPIUUID(e.MemberID),
		Permission:  AclPermission(e.Permission),
		CreatedAt:   e.CreatedAt,
		UpdatedAt:   e.UpdatedAt,
	}
}
