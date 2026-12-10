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
	"github.com/hymn-dev/hymn/apps/server/internal/gitadapter"
	"github.com/hymn-dev/hymn/apps/server/internal/modelauth"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
	"github.com/hymn-dev/hymn/apps/server/internal/workspace"
	openapi_types "github.com/oapi-codegen/runtime/types"
)

// RepoSleepStore bridges store.Repository to workspace.SleepStore without creating package cycles.
type RepoSleepStore struct {
	repo store.Repository
}

// NewRepoSleepStore constructs a workspace.SleepStore adapter backed by store.Repository.
func NewRepoSleepStore(repo store.Repository) *RepoSleepStore {
	return &RepoSleepStore{repo: repo}
}

// SumRunningWorkspaceMemoryMB returns total allocated memory of currently running workspaces.
func (s *RepoSleepStore) SumRunningWorkspaceMemoryMB(ctx context.Context) (int64, error) {
	if s.repo == nil {
		return 0, workspace.ErrWorkspaceBackendUnavailable
	}
	return s.repo.SumRunningWorkspaceMemoryMB(ctx)
}

// ListRunningWorkspacesLRU lists running workspaces ordered oldest-activity-first.
func (s *RepoSleepStore) ListRunningWorkspacesLRU(ctx context.Context) ([]workspace.RunningWorkspace, error) {
	if s.repo == nil {
		return nil, workspace.ErrWorkspaceBackendUnavailable
	}
	rows, err := s.repo.ListRunningWorkspacesLRU(ctx)
	if err != nil {
		return nil, err
	}
	return toRunningWorkspaces(rows), nil
}

// ListIdleRunningWorkspaces lists running workspaces whose idle timeout has expired by cutoff.
func (s *RepoSleepStore) ListIdleRunningWorkspaces(ctx context.Context, cutoff time.Time) ([]workspace.RunningWorkspace, error) {
	if s.repo == nil {
		return nil, workspace.ErrWorkspaceBackendUnavailable
	}
	rows, err := s.repo.ListIdleRunningWorkspaces(ctx, cutoff)
	if err != nil {
		return nil, err
	}
	return toRunningWorkspaces(rows), nil
}

// MarkWorkspaceSleeping transitions a running workspace row to sleeping.
func (s *RepoSleepStore) MarkWorkspaceSleeping(ctx context.Context, teamID, workspaceID string) error {
	if s.repo == nil {
		return workspace.ErrWorkspaceBackendUnavailable
	}
	ws, err := s.repo.GetPersonalWorkspace(ctx, teamID, workspaceID)
	if err != nil {
		return err
	}
	_, err = s.repo.UpdateWorkspaceState(ctx, store.UpdateWorkspaceStateParams{
		TeamID:                teamID,
		WorkspaceID:           workspaceID,
		Status:                string(WorkspaceStatusSleeping),
		HarnessURL:            ws.HarnessURL,
		ExternalWorkspaceID:   ws.ExternalWorkspaceID,
		CredentialMountPolicy: ws.CredentialMountPolicy,
		DirectLoginAllowed:    ws.DirectLoginAllowed,
	})
	return err
}

func toRunningWorkspaces(rows []store.WorkspaceRecord) []workspace.RunningWorkspace {
	out := make([]workspace.RunningWorkspace, 0, len(rows))
	for _, r := range rows {
		out = append(out, workspace.RunningWorkspace{
			ID:                    r.ID,
			TeamID:                r.TeamID,
			ExternalWorkspaceID:   r.ExternalWorkspaceID,
			HarnessURL:            r.HarnessURL,
			CredentialMountPolicy: r.CredentialMountPolicy,
			DirectLoginAllowed:    r.DirectLoginAllowed,
			MemoryMB:              r.MemoryMB,
		})
	}
	return out
}

// ListTeamWorkspaces lists personal workspaces within a team space.
func (s *Server) ListTeamWorkspaces(ctx context.Context, request ListTeamWorkspacesRequestObject) (ListTeamWorkspacesResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListTeamWorkspaces401JSONResponse(errBody), nil
		}
		return ListTeamWorkspaces503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/workspaces", acl.ActionView, "my_desk_cli")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListTeamWorkspaces503JSONResponse(aclErr), nil
		}
		return ListTeamWorkspaces403JSONResponse(aclErr), nil
	}

	workspaces, err := s.repo.ListTeamWorkspaces(ctx, teamID)
	if err != nil {
		return ListTeamWorkspaces503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	items := make([]PersonalWorkspace, 0, len(workspaces))
	for _, ws := range workspaces {
		items = append(items, toAPIWorkspace(ws))
	}
	return ListTeamWorkspaces200JSONResponse{Items: items}, nil
}

// CreateWorkspace creates and provisions a personal My Desk workspace with T3 Code and Coder isolation.
func (s *Server) CreateWorkspace(ctx context.Context, request CreateWorkspaceRequestObject) (CreateWorkspaceResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return CreateWorkspace401JSONResponse(errBody), nil
		}
		return CreateWorkspace503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/workspaces", acl.ActionWrite, "my_desk_cli")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return CreateWorkspace503JSONResponse(aclErr), nil
		}
		return CreateWorkspace403JSONResponse(aclErr), nil
	}

	wsName := ""
	if request.Body != nil {
		wsName = strings.TrimSpace(request.Body.Name)
	}
	if wsName == "" {
		return CreateWorkspace400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "workspace name is required",
		}, nil
	}
	if len(wsName) > 100 {
		return CreateWorkspace400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "workspace name must not exceed 100 characters",
		}, nil
	}

	branchName := strings.TrimSpace(request.Body.BranchName)
	if err := gitadapter.ValidateBranchName(branchName); err != nil {
		return CreateWorkspace400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "invalid branchName",
		}, nil
	}

	repoID := ""
	if request.Body.RepoId != nil {
		repoID = request.Body.RepoId.String()
		if _, err := s.repo.GetGitRepository(ctx, teamID, repoID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return CreateWorkspace400JSONResponse{
					Code:    INVALIDARGUMENT,
					Message: "repoId does not belong to this team",
				}, nil
			}
			return CreateWorkspace503JSONResponse{
				Code:    SOURCEUNAVAILABLE,
				Message: "database unavailable",
			}, nil
		}
	}

	blueprintID := ""
	blueprintPreset := ""
	var blueprintStacks []string
	var blueprintPorts []int32
	blueprintAIToolsJSON := ""
	var blueprintCachePaths []string
	cpuMillicores := int32(2000)
	memoryMB := int32(2048)
	idleTimeout := int32(30)
	if request.Body.BlueprintId != nil {
		blueprintID = request.Body.BlueprintId.String()
		bp, bpCode, bpMsg, bpStatus := s.resolveBlueprintForLaunch(ctx, teamID, blueprintID)
		if bpStatus != http.StatusOK {
			switch bpStatus {
			case http.StatusForbidden:
				return CreateWorkspace403JSONResponse{Code: bpCode, Message: bpMsg}, nil
			case http.StatusBadRequest:
				return CreateWorkspace400JSONResponse{Code: bpCode, Message: bpMsg}, nil
			default:
				return CreateWorkspace503JSONResponse{Code: bpCode, Message: bpMsg}, nil
			}
		}
		blueprintPreset = bp.RolePreset
		blueprintStacks = bp.LanguageStacks
		blueprintPorts = bp.ExposedPorts
		if len(bp.AIToolsJSON) > 0 {
			blueprintAIToolsJSON = string(bp.AIToolsJSON)
		}
		blueprintCachePaths = bp.SharedCachePaths
		cpuMillicores = bp.CPUMillicores
		memoryMB = bp.MemoryMB
		idleTimeout = bp.IdleTimeoutMinutes
	}
	if request.Body.CpuMillicores != nil {
		cpuMillicores = *request.Body.CpuMillicores
	}
	if request.Body.MemoryMb != nil {
		memoryMB = *request.Body.MemoryMb
	}
	if request.Body.IdleTimeoutMinutes != nil {
		idleTimeout = *request.Body.IdleTimeoutMinutes
	}
	if limitErr := validateWorkspaceLimits(cpuMillicores, memoryMB, idleTimeout); limitErr != "" {
		return CreateWorkspace400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: limitErr,
		}, nil
	}

	ws, sleptIDs, code, msg, launchStatus := s.provisionAndStartWorkspace(
		ctx,
		provisionWorkspaceOptions{
			TeamID:                    teamID,
			MemberID:                  member.ID,
			RepoID:                    repoID,
			BlueprintID:               blueprintID,
			BlueprintPreset:           blueprintPreset,
			BlueprintLanguageStacks:   blueprintStacks,
			BlueprintExposedPorts:     blueprintPorts,
			BlueprintAIToolsJSON:      blueprintAIToolsJSON,
			BlueprintSharedCachePaths: blueprintCachePaths,
			Name:                      wsName,
			BranchName:                branchName,
			CPUMillicores:             cpuMillicores,
			MemoryMB:                  memoryMB,
			IdleTimeoutMinutes:        idleTimeout,
		},
	)
	if launchStatus != http.StatusCreated {
		switch launchStatus {
		case http.StatusConflict:
			return CreateWorkspace409JSONResponse{Code: code, Message: msg}, nil
		default:
			return CreateWorkspace503JSONResponse{Code: code, Message: msg}, nil
		}
	}

	return CreateWorkspace201JSONResponse{
		Workspace:         toAPIWorkspace(ws),
		SleptWorkspaceIds: parseUUIDSlice(sleptIDs),
	}, nil
}

// StartWorkspace wakes or starts a sleeping/stopped workspace within host memory budget.
func (s *Server) StartWorkspace(ctx context.Context, request StartWorkspaceRequestObject) (StartWorkspaceResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return StartWorkspace401JSONResponse(errBody), nil
		}
		return StartWorkspace503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/workspaces", acl.ActionWrite, "my_desk_cli")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return StartWorkspace503JSONResponse(aclErr), nil
		}
		return StartWorkspace403JSONResponse(aclErr), nil
	}

	ws, err := s.repo.GetPersonalWorkspace(ctx, teamID, request.WorkspaceId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return StartWorkspace404JSONResponse{Code: NOTFOUND, Message: "workspace not found"}, nil
		}
		return StartWorkspace503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if !canControlWorkspace(member, ws) {
		return StartWorkspace403JSONResponse{
			Code:    ACLDENIED,
			Message: "only workspace owner or team owner may control this workspace",
		}, nil
	}

	sleptIDs, updated, code, msg, startStatus := s.startExistingWorkspace(ctx, ws)
	if startStatus != http.StatusOK {
		switch startStatus {
		case http.StatusConflict:
			return StartWorkspace409JSONResponse{Code: code, Message: msg}, nil
		default:
			return StartWorkspace503JSONResponse{Code: code, Message: msg}, nil
		}
	}

	return StartWorkspace200JSONResponse{
		Workspace:         toAPIWorkspace(updated),
		SleptWorkspaceIds: parseUUIDSlice(sleptIDs),
	}, nil
}

// SleepWorkspace transitions a running workspace to sleeping (0 MB active memory).
func (s *Server) SleepWorkspace(ctx context.Context, request SleepWorkspaceRequestObject) (SleepWorkspaceResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return SleepWorkspace401JSONResponse(errBody), nil
		}
		return SleepWorkspace503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/workspaces", acl.ActionWrite, "workspace_sleep_limit")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return SleepWorkspace503JSONResponse(aclErr), nil
		}
		return SleepWorkspace403JSONResponse(aclErr), nil
	}

	ws, err := s.repo.GetPersonalWorkspace(ctx, teamID, request.WorkspaceId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return SleepWorkspace404JSONResponse{Code: NOTFOUND, Message: "workspace not found"}, nil
		}
		return SleepWorkspace503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if !canControlWorkspace(member, ws) {
		return SleepWorkspace403JSONResponse{
			Code:    ACLDENIED,
			Message: "only workspace owner or team owner may control this workspace",
		}, nil
	}

	if strings.TrimSpace(ws.ExternalWorkspaceID) != "" {
		if err := s.workspaceAdapter.Sleep(ctx, ws.ExternalWorkspaceID); err != nil {
			slog.WarnContext(ctx, "workspace sleep failed", "workspace_id", ws.ID, "error", err)
			return SleepWorkspace503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "workspace backend unavailable"}, nil
		}
	}

	updated, err := s.repo.UpdateWorkspaceState(ctx, store.UpdateWorkspaceStateParams{
		TeamID:                teamID,
		WorkspaceID:           ws.ID,
		Status:                string(WorkspaceStatusSleeping),
		HarnessURL:            ws.HarnessURL,
		ExternalWorkspaceID:   ws.ExternalWorkspaceID,
		CredentialMountPolicy: ws.CredentialMountPolicy,
		DirectLoginAllowed:    ws.DirectLoginAllowed,
	})
	if err != nil {
		return SleepWorkspace503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	return SleepWorkspace200JSONResponse{
		Workspace:         toAPIWorkspace(updated),
		SleptWorkspaceIds: []openapi_types.UUID{},
	}, nil
}

// StopWorkspace stops a personal workspace instance.
func (s *Server) StopWorkspace(ctx context.Context, request StopWorkspaceRequestObject) (StopWorkspaceResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return StopWorkspace401JSONResponse(errBody), nil
		}
		return StopWorkspace503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/workspaces", acl.ActionWrite, "my_desk_cli")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return StopWorkspace503JSONResponse(aclErr), nil
		}
		return StopWorkspace403JSONResponse(aclErr), nil
	}

	ws, err := s.repo.GetPersonalWorkspace(ctx, teamID, request.WorkspaceId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return StopWorkspace404JSONResponse{Code: NOTFOUND, Message: "workspace not found"}, nil
		}
		return StopWorkspace503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if !canControlWorkspace(member, ws) {
		return StopWorkspace403JSONResponse{
			Code:    ACLDENIED,
			Message: "only workspace owner or team owner may control this workspace",
		}, nil
	}

	if strings.TrimSpace(ws.ExternalWorkspaceID) != "" {
		if err := s.workspaceAdapter.Stop(ctx, ws.ExternalWorkspaceID); err != nil {
			slog.WarnContext(ctx, "workspace stop failed", "workspace_id", ws.ID, "error", err)
			return StopWorkspace503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "workspace backend unavailable"}, nil
		}
	}

	updated, err := s.repo.UpdateWorkspaceState(ctx, store.UpdateWorkspaceStateParams{
		TeamID:                teamID,
		WorkspaceID:           ws.ID,
		Status:                string(WorkspaceStatusStopped),
		HarnessURL:            ws.HarnessURL,
		ExternalWorkspaceID:   ws.ExternalWorkspaceID,
		CredentialMountPolicy: ws.CredentialMountPolicy,
		DirectLoginAllowed:    ws.DirectLoginAllowed,
	})
	if err != nil {
		return StopWorkspace503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	return StopWorkspace200JSONResponse{
		Workspace:         toAPIWorkspace(updated),
		SleptWorkspaceIds: []openapi_types.UUID{},
	}, nil
}

// UpdateWorkspaceLimits updates CPU, RAM, and auto-sleep timeout limits on a workspace.
func (s *Server) UpdateWorkspaceLimits(ctx context.Context, request UpdateWorkspaceLimitsRequestObject) (UpdateWorkspaceLimitsResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return UpdateWorkspaceLimits401JSONResponse(errBody), nil
		}
		return UpdateWorkspaceLimits503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/workspaces", acl.ActionWrite, "workspace_sleep_limit")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return UpdateWorkspaceLimits503JSONResponse(aclErr), nil
		}
		return UpdateWorkspaceLimits403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return UpdateWorkspaceLimits400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	s.workspaceMu.Lock()
	defer s.workspaceMu.Unlock()

	ws, err := s.repo.GetPersonalWorkspace(ctx, teamID, request.WorkspaceId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return UpdateWorkspaceLimits404JSONResponse{Code: NOTFOUND, Message: "workspace not found"}, nil
		}
		return UpdateWorkspaceLimits503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if !canControlWorkspace(member, ws) {
		return UpdateWorkspaceLimits403JSONResponse{
			Code:    ACLDENIED,
			Message: "only workspace owner or team owner may update limits",
		}, nil
	}

	cpu := ws.CPUMillicores
	mem := ws.MemoryMB
	idle := ws.IdleTimeoutMinutes
	if request.Body.CpuMillicores != nil {
		cpu = *request.Body.CpuMillicores
	}
	if request.Body.MemoryMb != nil {
		mem = *request.Body.MemoryMb
	}
	if request.Body.IdleTimeoutMinutes != nil {
		idle = *request.Body.IdleTimeoutMinutes
	}
	if limitErr := validateWorkspaceLimits(cpu, mem, idle); limitErr != "" {
		return UpdateWorkspaceLimits400JSONResponse{Code: INVALIDARGUMENT, Message: limitErr}, nil
	}

	isRunning := ws.Status == string(WorkspaceStatusRunning)
	if isRunning && mem > ws.MemoryMB {
		if _, budgetErr := s.sleepManager.EnsureMemoryBudget(ctx, mem-ws.MemoryMB, ws.ID); budgetErr != nil {
			if errors.Is(budgetErr, workspace.ErrMemoryBudgetExceeded) {
				return UpdateWorkspaceLimits409JSONResponse{Code: CONFLICT, Message: budgetErr.Error()}, nil
			}
			return UpdateWorkspaceLimits503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "workspace backend unavailable"}, nil
		}
	}

	if strings.TrimSpace(ws.ExternalWorkspaceID) != "" {
		if syncErr := s.workspaceAdapter.UpdateLimits(ctx, ws.ExternalWorkspaceID, workspace.LimitsUpdate{
			CPUMillicores:      cpu,
			MemoryMB:           mem,
			IdleTimeoutMinutes: idle,
			Running:            isRunning,
		}); syncErr != nil {
			slog.WarnContext(ctx, "workspace limits sync to coder failed", "workspace_id", ws.ID, "error", syncErr)
			return UpdateWorkspaceLimits503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "workspace backend unavailable"}, nil
		}
	}

	updated, err := s.repo.UpdateWorkspaceLimits(ctx, store.UpdateWorkspaceLimitsParams{
		TeamID:             teamID,
		WorkspaceID:        ws.ID,
		CPUMillicores:      cpu,
		MemoryMB:           mem,
		IdleTimeoutMinutes: idle,
	})
	if err != nil {
		return UpdateWorkspaceLimits503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return UpdateWorkspaceLimits200JSONResponse(toAPIWorkspace(updated)), nil
}

// HeartbeatWorkspace records active use on a workspace to defer auto-sleep.
func (s *Server) HeartbeatWorkspace(ctx context.Context, request HeartbeatWorkspaceRequestObject) (HeartbeatWorkspaceResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return HeartbeatWorkspace401JSONResponse(errBody), nil
		}
		return HeartbeatWorkspace503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/workspaces", acl.ActionWrite, "my_desk_cli")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return HeartbeatWorkspace503JSONResponse(aclErr), nil
		}
		return HeartbeatWorkspace403JSONResponse(aclErr), nil
	}

	ws, err := s.repo.GetPersonalWorkspace(ctx, teamID, request.WorkspaceId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return HeartbeatWorkspace404JSONResponse{Code: NOTFOUND, Message: "workspace not found"}, nil
		}
		return HeartbeatWorkspace503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if !canControlWorkspace(member, ws) {
		return HeartbeatWorkspace403JSONResponse{
			Code:    ACLDENIED,
			Message: "only workspace owner or team owner may heartbeat this workspace",
		}, nil
	}

	updated, err := s.repo.TouchWorkspaceHeartbeat(ctx, teamID, ws.ID)
	if err != nil {
		return HeartbeatWorkspace503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return HeartbeatWorkspace200JSONResponse(toAPIWorkspace(updated)), nil
}

type provisionWorkspaceOptions struct {
	TeamID                    string
	MemberID                  string
	RepoID                    string
	BlueprintID               string
	BlueprintPreset           string
	BlueprintLanguageStacks   []string
	BlueprintExposedPorts     []int32
	BlueprintAIToolsJSON      string
	BlueprintSharedCachePaths []string
	ClonedFromSnapshotID      string
	SnapshotCommitSHA         string
	SnapshotBundleB64         string
	Name                      string
	BranchName                string
	CPUMillicores             int32
	MemoryMB                  int32
	IdleTimeoutMinutes        int32
}

func (s *Server) provisionAndStartWorkspace(
	ctx context.Context,
	opts provisionWorkspaceOptions,
) (store.WorkspaceRecord, []string, ErrorCode, string, int) {
	teamID := opts.TeamID
	memberID := opts.MemberID
	repoID := opts.RepoID
	name := opts.Name
	branchName := opts.BranchName
	cpuMillicores := opts.CPUMillicores
	memoryMB := opts.MemoryMB
	idleTimeout := opts.IdleTimeoutMinutes

	modelAuthCfg, authErr := s.repo.GetTeamModelAuth(ctx, teamID)
	if authErr != nil {
		return store.WorkspaceRecord{}, nil, SOURCEUNAVAILABLE, "failed to load team model auth configuration", http.StatusServiceUnavailable
	}
	policy, polErr := modelauth.ResolveWorkspacePolicy(modelAuthCfg.ModelAuthMode, modelAuthCfg.ByosAccountSharing)
	if polErr != nil {
		return store.WorkspaceRecord{}, nil, SOURCEUNAVAILABLE, "failed to resolve team model auth policy", http.StatusServiceUnavailable
	}

	created, err := s.repo.CreatePersonalWorkspace(ctx, store.CreateWorkspaceParams{
		TeamID:                     teamID,
		MemberID:                   memberID,
		RepoID:                     repoID,
		BlueprintID:                opts.BlueprintID,
		ClonedFromSnapshotID:       opts.ClonedFromSnapshotID,
		Name:                       name,
		BranchName:                 branchName,
		Status:                     string(WorkspaceStatusCreating),
		HarnessType:                string(HarnessTypeT3Code),
		CredentialMountPolicy:      string(policy.CredentialMountPolicy),
		DirectLoginAllowed:         policy.DirectLoginAllowed,
		UpstreamSecretsInWorkspace: policy.UpstreamSecretsInWorkspace,
		CPUMillicores:              cpuMillicores,
		MemoryMB:                   memoryMB,
		IdleTimeoutMinutes:         idleTimeout,
	})
	if err != nil {
		return store.WorkspaceRecord{}, nil, SOURCEUNAVAILABLE, "database unavailable", http.StatusServiceUnavailable
	}

	spec, code, msg, specStatus := s.buildHarnessLaunchSpec(ctx, teamID, memberID, created.ID, branchName)
	if specStatus != http.StatusOK {
		_, _ = s.repo.UpdateWorkspaceState(ctx, store.UpdateWorkspaceStateParams{
			TeamID:                teamID,
			WorkspaceID:           created.ID,
			Status:                string(WorkspaceStatusError),
			HarnessURL:            created.HarnessURL,
			ExternalWorkspaceID:   created.ExternalWorkspaceID,
			CredentialMountPolicy: created.CredentialMountPolicy,
			DirectLoginAllowed:    created.DirectLoginAllowed,
		})
		return store.WorkspaceRecord{}, nil, code, msg, specStatus
	}

	repoURL := ""
	if repoID != "" {
		if repoRec, repoErr := s.repo.GetGitRepository(ctx, teamID, repoID); repoErr == nil {
			repoURL = repoRec.RemoteURL
		}
	}

	s.workspaceMu.Lock()
	defer s.workspaceMu.Unlock()

	evicted, err := s.sleepManager.EnsureMemoryBudget(ctx, memoryMB, created.ID)
	if err != nil {
		_, _ = s.repo.UpdateWorkspaceState(ctx, store.UpdateWorkspaceStateParams{
			TeamID:                teamID,
			WorkspaceID:           created.ID,
			Status:                string(WorkspaceStatusError),
			HarnessURL:            created.HarnessURL,
			ExternalWorkspaceID:   created.ExternalWorkspaceID,
			CredentialMountPolicy: created.CredentialMountPolicy,
			DirectLoginAllowed:    created.DirectLoginAllowed,
		})
		errCode, errMsg, httpStatus := mapWorkspaceLaunchError(err)
		return store.WorkspaceRecord{}, nil, errCode, errMsg, httpStatus
	}

	inst, err := s.workspaceAdapter.Provision(ctx, workspace.ProvisionRequest{
		TeamID:                    teamID,
		MemberID:                  memberID,
		WorkspaceID:               created.ID,
		Name:                      created.Name,
		RepoRemoteURL:             repoURL,
		BranchName:                branchName,
		BlueprintPreset:           opts.BlueprintPreset,
		BlueprintLanguageStacks:   opts.BlueprintLanguageStacks,
		BlueprintExposedPorts:     opts.BlueprintExposedPorts,
		BlueprintAIToolsJSON:      opts.BlueprintAIToolsJSON,
		BlueprintSharedCachePaths: opts.BlueprintSharedCachePaths,
		ClonedFromSnapshotID:      opts.ClonedFromSnapshotID,
		SnapshotCommitSHA:         opts.SnapshotCommitSHA,
		SnapshotBundleB64:         opts.SnapshotBundleB64,
		CPUMillicores:             cpuMillicores,
		MemoryMB:                  memoryMB,
		IdleTimeoutMinutes:        idleTimeout,
		HarnessSpec:               spec,
	})
	if err != nil {
		_, _ = s.repo.UpdateWorkspaceState(ctx, store.UpdateWorkspaceStateParams{
			TeamID:                teamID,
			WorkspaceID:           created.ID,
			Status:                string(WorkspaceStatusError),
			HarnessURL:            created.HarnessURL,
			ExternalWorkspaceID:   created.ExternalWorkspaceID,
			CredentialMountPolicy: created.CredentialMountPolicy,
			DirectLoginAllowed:    created.DirectLoginAllowed,
		})
		slog.WarnContext(ctx, "workspace provision failed", "workspace_id", created.ID, "error", err)
		return store.WorkspaceRecord{}, nil, SOURCEUNAVAILABLE, "workspace backend unavailable", http.StatusServiceUnavailable
	}

	updated, err := s.repo.UpdateWorkspaceState(ctx, store.UpdateWorkspaceStateParams{
		TeamID:                teamID,
		WorkspaceID:           created.ID,
		Status:                string(WorkspaceStatusRunning),
		HarnessURL:            inst.HarnessURL,
		ExternalWorkspaceID:   inst.ExternalWorkspaceID,
		CredentialMountPolicy: string(spec.CredentialMountPolicy),
		DirectLoginAllowed:    spec.DirectLoginAllowed,
	})
	if err != nil {
		return store.WorkspaceRecord{}, nil, SOURCEUNAVAILABLE, "database unavailable", http.StatusServiceUnavailable
	}

	return updated, filterTeamEvictedIDs(evicted, teamID), "", "", http.StatusCreated
}

func (s *Server) startExistingWorkspace(ctx context.Context, ws store.WorkspaceRecord) ([]string, store.WorkspaceRecord, ErrorCode, string, int) {
	if ws.Status == string(WorkspaceStatusRunning) {
		touched, touchErr := s.repo.TouchWorkspaceHeartbeat(ctx, ws.TeamID, ws.ID)
		if touchErr != nil {
			return nil, store.WorkspaceRecord{}, SOURCEUNAVAILABLE, "database unavailable", http.StatusServiceUnavailable
		}
		return []string{}, touched, "", "", http.StatusOK
	}

	spec, code, msg, specStatus := s.buildHarnessLaunchSpec(ctx, ws.TeamID, ws.MemberID, ws.ID, ws.BranchName)
	if specStatus != http.StatusOK {
		return nil, store.WorkspaceRecord{}, code, msg, specStatus
	}

	s.workspaceMu.Lock()
	defer s.workspaceMu.Unlock()

	freshWS, err := s.repo.GetPersonalWorkspace(ctx, ws.TeamID, ws.ID)
	if err != nil {
		return nil, store.WorkspaceRecord{}, SOURCEUNAVAILABLE, "database unavailable", http.StatusServiceUnavailable
	}
	if freshWS.Status == string(WorkspaceStatusRunning) {
		touched, touchErr := s.repo.TouchWorkspaceHeartbeat(ctx, freshWS.TeamID, freshWS.ID)
		if touchErr != nil {
			return nil, store.WorkspaceRecord{}, SOURCEUNAVAILABLE, "database unavailable", http.StatusServiceUnavailable
		}
		return []string{}, touched, "", "", http.StatusOK
	}

	evicted, err := s.sleepManager.EnsureMemoryBudget(ctx, freshWS.MemoryMB, freshWS.ID)
	if err != nil {
		errCode, errMsg, httpStatus := mapWorkspaceLaunchError(err)
		return nil, store.WorkspaceRecord{}, errCode, errMsg, httpStatus
	}

	extID := freshWS.ExternalWorkspaceID
	var inst workspace.InstanceStatus
	if extID == "" {
		repoURL := ""
		if freshWS.RepoID != "" {
			if repoRec, repoErr := s.repo.GetGitRepository(ctx, freshWS.TeamID, freshWS.RepoID); repoErr == nil {
				repoURL = repoRec.RemoteURL
			}
		}
		provReq := workspace.ProvisionRequest{
			TeamID:               freshWS.TeamID,
			MemberID:             freshWS.MemberID,
			WorkspaceID:          freshWS.ID,
			Name:                 freshWS.Name,
			RepoRemoteURL:        repoURL,
			BranchName:           freshWS.BranchName,
			ClonedFromSnapshotID: freshWS.ClonedFromSnapshotID,
			CPUMillicores:        freshWS.CPUMillicores,
			MemoryMB:             freshWS.MemoryMB,
			IdleTimeoutMinutes:   freshWS.IdleTimeoutMinutes,
			HarnessSpec:          spec,
		}
		if freshWS.BlueprintID != "" {
			if bpRec, bpErr := s.repo.GetWorkspaceBlueprint(ctx, freshWS.TeamID, freshWS.BlueprintID); bpErr == nil {
				provReq.BlueprintPreset = bpRec.RolePreset
				provReq.BlueprintLanguageStacks = bpRec.LanguageStacks
				provReq.BlueprintExposedPorts = bpRec.ExposedPorts
				provReq.BlueprintAIToolsJSON = string(bpRec.AIToolsJSON)
				provReq.BlueprintSharedCachePaths = bpRec.SharedCachePaths
			}
		}
		if freshWS.ClonedFromSnapshotID != "" {
			snap, snapErr := s.repo.GetWorkspaceSnapshot(ctx, freshWS.TeamID, freshWS.ClonedFromSnapshotID)
			if snapErr != nil {
				slog.WarnContext(ctx, "failed to load handoff snapshot before workspace provision", "workspace_id", freshWS.ID, "snapshot_id", freshWS.ClonedFromSnapshotID, "error", snapErr)
				return nil, store.WorkspaceRecord{}, SOURCEUNAVAILABLE, "handoff snapshot unavailable for workspace restore", http.StatusServiceUnavailable
			}
			provReq.SnapshotCommitSHA = snap.CommitSHA
			var snapContents map[string]string
			if len(snap.UntrackedFileContentsJSON) > 0 {
				if err := json.Unmarshal(snap.UntrackedFileContentsJSON, &snapContents); err != nil {
					slog.WarnContext(ctx, "failed to decode snapshot untracked files", "workspace_id", freshWS.ID, "snapshot_id", snap.ID, "error", err)
					return nil, store.WorkspaceRecord{}, SOURCEUNAVAILABLE, "handoff snapshot payload corrupted", http.StatusServiceUnavailable
				}
			}
			var snapT3State any
			if len(snap.SanitizedT3StateJSON) > 0 {
				if err := json.Unmarshal(snap.SanitizedT3StateJSON, &snapT3State); err != nil {
					slog.WarnContext(ctx, "failed to decode snapshot T3 state", "workspace_id", freshWS.ID, "snapshot_id", snap.ID, "error", err)
					return nil, store.WorkspaceRecord{}, SOURCEUNAVAILABLE, "handoff snapshot state corrupted", http.StatusServiceUnavailable
				}
			}
			bundleB64, bundleErr := workspace.EncodeSnapshotRestoreBundle(workspace.SnapshotRestoreBundle{
				SnapshotID:            snap.ID,
				BranchName:            freshWS.BranchName,
				CommitSHA:             snap.CommitSHA,
				HandoffNote:           snap.HandoffNote,
				DirtyDiffSummary:      snap.DirtyDiffSummary,
				UntrackedFiles:        snap.UntrackedFiles,
				UntrackedFileContents: snapContents,
				CachePaths:            snap.CachePaths,
				SanitizedT3State:      snapT3State,
			})
			if bundleErr != nil {
				slog.WarnContext(ctx, "failed to encode snapshot restore bundle", "workspace_id", freshWS.ID, "snapshot_id", snap.ID, "error", bundleErr)
				return nil, store.WorkspaceRecord{}, SOURCEUNAVAILABLE, "failed to prepare snapshot restore bundle", http.StatusServiceUnavailable
			}
			provReq.SnapshotBundleB64 = bundleB64
		}
		inst, err = s.workspaceAdapter.Provision(ctx, provReq)
	} else {
		inst, err = s.workspaceAdapter.Start(ctx, workspace.StartRequest{
			ExternalWorkspaceID: extID,
			CPUMillicores:       freshWS.CPUMillicores,
			MemoryMB:            freshWS.MemoryMB,
			IdleTimeoutMinutes:  freshWS.IdleTimeoutMinutes,
			HarnessSpec:         spec,
		})
	}
	if err != nil {
		_, _ = s.repo.UpdateWorkspaceState(ctx, store.UpdateWorkspaceStateParams{
			TeamID:                freshWS.TeamID,
			WorkspaceID:           freshWS.ID,
			Status:                string(WorkspaceStatusError),
			HarnessURL:            freshWS.HarnessURL,
			ExternalWorkspaceID:   freshWS.ExternalWorkspaceID,
			CredentialMountPolicy: freshWS.CredentialMountPolicy,
			DirectLoginAllowed:    freshWS.DirectLoginAllowed,
		})
		slog.WarnContext(ctx, "workspace start failed", "workspace_id", freshWS.ID, "error", err)
		return nil, store.WorkspaceRecord{}, SOURCEUNAVAILABLE, "workspace backend unavailable", http.StatusServiceUnavailable
	}

	updated, err := s.repo.UpdateWorkspaceState(ctx, store.UpdateWorkspaceStateParams{
		TeamID:                freshWS.TeamID,
		WorkspaceID:           freshWS.ID,
		Status:                string(WorkspaceStatusRunning),
		HarnessURL:            inst.HarnessURL,
		ExternalWorkspaceID:   inst.ExternalWorkspaceID,
		CredentialMountPolicy: string(spec.CredentialMountPolicy),
		DirectLoginAllowed:    spec.DirectLoginAllowed,
	})
	if err != nil {
		return nil, store.WorkspaceRecord{}, SOURCEUNAVAILABLE, "database unavailable", http.StatusServiceUnavailable
	}

	return filterTeamEvictedIDs(evicted, freshWS.TeamID), updated, "", "", http.StatusOK
}

func filterTeamEvictedIDs(evicted []workspace.EvictedWorkspace, teamID string) []string {
	ids := make([]string, 0, len(evicted))
	for _, ev := range evicted {
		if ev.TeamID == teamID {
			ids = append(ids, ev.ID)
		}
	}
	return ids
}

func validateWorkspaceLimits(cpuMillicores, memoryMB, idleTimeoutMinutes int32) string {
	if cpuMillicores < 500 || cpuMillicores > 8000 {
		return "cpuMillicores must be between 500 and 8000"
	}
	if memoryMB < 512 || memoryMB > 8192 {
		return "memoryMb must be between 512 and 8192"
	}
	if idleTimeoutMinutes < 5 || idleTimeoutMinutes > 240 {
		return "idleTimeoutMinutes must be between 5 and 240"
	}
	return ""
}

func canControlWorkspace(member store.TeamMemberRecord, ws store.WorkspaceRecord) bool {
	return ws.MemberID == member.ID || member.IsOwner
}
