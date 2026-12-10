package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/gitadapter"
	"github.com/hymn-dev/hymn/apps/server/internal/harness"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
	"github.com/hymn-dev/hymn/apps/server/internal/workspace"
)

// ListTeamRepos lists connected git repositories for a team space.
func (s *Server) ListTeamRepos(ctx context.Context, request ListTeamReposRequestObject) (ListTeamReposResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListTeamRepos401JSONResponse(errBody), nil
		}
		return ListTeamRepos503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/repos", acl.ActionView, "simple_task_board")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListTeamRepos503JSONResponse(aclErr), nil
		}
		return ListTeamRepos403JSONResponse(aclErr), nil
	}

	repos, err := s.repo.ListTeamRepos(ctx, teamID)
	if err != nil {
		return ListTeamRepos503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	items := make([]GitRepository, 0, len(repos))
	for _, r := range repos {
		items = append(items, toAPIGitRepo(r))
	}
	return ListTeamRepos200JSONResponse{Items: items}, nil
}

// ConnectTeamRepo validates and connects a git repository to the team space, sealing any access token.
func (s *Server) ConnectTeamRepo(ctx context.Context, request ConnectTeamRepoRequestObject) (ConnectTeamRepoResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ConnectTeamRepo401JSONResponse(errBody), nil
		}
		return ConnectTeamRepo503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/repos", acl.ActionWrite, "simple_task_board")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ConnectTeamRepo503JSONResponse(aclErr), nil
		}
		return ConnectTeamRepo403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return ConnectTeamRepo400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "request body is required",
		}, nil
	}

	name := strings.TrimSpace(request.Body.Name)
	owner := strings.TrimSpace(request.Body.Owner)
	repoName := strings.TrimSpace(request.Body.RepoName)
	if name == "" || owner == "" || repoName == "" {
		return ConnectTeamRepo400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "name, owner, and repoName are required",
		}, nil
	}
	if len(name) > 120 || len(owner) > 100 || len(repoName) > 100 {
		return ConnectTeamRepo400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "name, owner, or repoName exceeds maximum length",
		}, nil
	}

	team, err := s.repo.GetTeamForUser(ctx, teamID, user.ID)
	if err != nil {
		return ConnectTeamRepo503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	rawRemoteURL := strings.TrimSpace(request.Body.RemoteUrl)
	if rawRemoteURL == "" && team.GitProvider == "forgejo" && s.forgejoBaseURL != "" {
		rawRemoteURL = fmt.Sprintf("%s/%s/%s", strings.TrimRight(s.forgejoBaseURL, "/"), owner, repoName)
	}
	if len(rawRemoteURL) > 512 {
		return ConnectTeamRepo400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "remoteUrl exceeds maximum length",
		}, nil
	}
	normalizedURL, err := gitadapter.ValidateRepoURL(rawRemoteURL)
	if err != nil {
		return ConnectTeamRepo400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "invalid remoteUrl",
		}, nil
	}

	defaultBranch := "main"
	if request.Body.DefaultBranch != nil && strings.TrimSpace(*request.Body.DefaultBranch) != "" {
		defaultBranch = strings.TrimSpace(*request.Body.DefaultBranch)
		if err := gitadapter.ValidateBranchName(defaultBranch); err != nil {
			return ConnectTeamRepo400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "invalid defaultBranch",
			}, nil
		}
	}

	sealedToken := ""
	if request.Body.AccessToken != nil && strings.TrimSpace(*request.Body.AccessToken) != "" {
		trimmedToken := strings.TrimSpace(*request.Body.AccessToken)
		if len(trimmedToken) > 512 {
			return ConnectTeamRepo400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "accessToken exceeds maximum length",
			}, nil
		}
		if s.sealer == nil {
			return ConnectTeamRepo503JSONResponse{
				Code:    SOURCEUNAVAILABLE,
				Message: "master encryption key not configured",
			}, nil
		}
		encrypted, sealErr := s.sealer.Seal(trimmedToken)
		if sealErr != nil {
			return ConnectTeamRepo503JSONResponse{
				Code:    SOURCEUNAVAILABLE,
				Message: "failed to seal repository access token",
			}, nil
		}
		sealedToken = encrypted
	}

	created, err := s.repo.CreateGitRepository(ctx, store.CreateRepoParams{
		TeamID:               teamID,
		Provider:             team.GitProvider,
		Name:                 name,
		RemoteURL:            normalizedURL,
		Owner:                owner,
		RepoName:             repoName,
		DefaultBranch:        defaultBranch,
		EncryptedAccessToken: sealedToken,
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			return ConnectTeamRepo409JSONResponse{
				Code:    CONFLICT,
				Message: "repository is already connected to this team",
			}, nil
		}
		return ConnectTeamRepo503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	return ConnectTeamRepo201JSONResponse(toAPIGitRepo(created)), nil
}

// SyncTeamRepo incrementally syncs upstream issues and PRs using the persisted bookmark cursor.
func (s *Server) SyncTeamRepo(ctx context.Context, request SyncTeamRepoRequestObject) (SyncTeamRepoResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return SyncTeamRepo401JSONResponse(errBody), nil
		}
		return SyncTeamRepo503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/repos", acl.ActionWrite, "simple_task_board")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return SyncTeamRepo503JSONResponse(aclErr), nil
		}
		return SyncTeamRepo403JSONResponse(aclErr), nil
	}

	repoRec, err := s.repo.GetGitRepository(ctx, teamID, request.RepoId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return SyncTeamRepo404JSONResponse{
				Code:    NOTFOUND,
				Message: "repository not found",
			}, nil
		}
		return SyncTeamRepo503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	accessToken, tokenErr := s.decryptRepoToken(repoRec)
	if tokenErr != nil {
		return SyncTeamRepo503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "failed to decrypt repository access token",
		}, nil
	}

	syncResult, err := s.gitAdapter.SyncSince(
		ctx,
		toAdapterRepo(repoRec),
		accessToken,
		gitadapter.SyncBookmark{
			LastSyncedEventCursor: repoRec.LastSyncedEventCursor,
			LastCommitSHA:         repoRec.LastCommitSHA,
		},
	)
	if err != nil {
		slog.WarnContext(ctx, "git repository sync failed", "team_id", teamID, "repo_id", repoRec.ID, "error", err)
		return SyncTeamRepo503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "upstream git provider unavailable",
		}, nil
	}

	events := make([]store.SyncEventInput, 0, len(syncResult.Events))
	for _, ev := range syncResult.Events {
		events = append(events, store.SyncEventInput{
			ExternalEventID: ev.ExternalEventID,
			EventType:       ev.EventType,
			ExternalIssueID: ev.ExternalIssueID,
			Title:           ev.Title,
			Description:     ev.Description,
			Kind:            ev.Kind,
			Status:          ev.Status,
			PRURL:           ev.PRURL,
			PRStatus:        ev.PRStatus,
			CursorValue:     ev.CursorValue,
			CommitSHA:       ev.CommitSHA,
		})
	}

	applied, err := s.repo.ApplyRepoSync(ctx, store.ApplyRepoSyncParams{
		TeamID:       teamID,
		RepoID:       repoRec.ID,
		MemberID:     member.ID,
		NewCursor:    syncResult.NewBookmark.LastSyncedEventCursor,
		NewCommitSHA: syncResult.NewBookmark.LastCommitSHA,
		Events:       events,
	})
	if err != nil {
		return SyncTeamRepo503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	duplicatesSkipped := int32(len(syncResult.Events)) - applied.EventsApplied
	if duplicatesSkipped < 0 {
		duplicatesSkipped = 0
	}

	return SyncTeamRepo200JSONResponse{
		Repo:              toAPIGitRepo(applied.Repo),
		EventsProcessed:   applied.EventsApplied,
		DuplicatesSkipped: duplicatesSkipped,
		TasksUpserted:     applied.TasksUpserted,
	}, nil
}

// ListTeamTasks lists all task cards for a team space.
func (s *Server) ListTeamTasks(ctx context.Context, request ListTeamTasksRequestObject) (ListTeamTasksResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListTeamTasks401JSONResponse(errBody), nil
		}
		return ListTeamTasks503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/tasks", acl.ActionView, "simple_task_board")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListTeamTasks503JSONResponse(aclErr), nil
		}
		return ListTeamTasks403JSONResponse(aclErr), nil
	}

	tasks, err := s.repo.ListTeamTasks(ctx, teamID)
	if err != nil {
		return ListTeamTasks503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	items := make([]TaskCard, 0, len(tasks))
	for _, t := range tasks {
		items = append(items, toAPITaskCard(t))
	}
	return ListTeamTasks200JSONResponse{Items: items}, nil
}

// CreateTeamTask creates a lightweight task card in the team space.
func (s *Server) CreateTeamTask(ctx context.Context, request CreateTeamTaskRequestObject) (CreateTeamTaskResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return CreateTeamTask401JSONResponse(errBody), nil
		}
		return CreateTeamTask503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/tasks", acl.ActionWrite, "simple_task_board")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return CreateTeamTask503JSONResponse(aclErr), nil
		}
		return CreateTeamTask403JSONResponse(aclErr), nil
	}

	if request.Body == nil || strings.TrimSpace(request.Body.Title) == "" {
		return CreateTeamTask400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "task title is required",
		}, nil
	}
	taskTitle := strings.TrimSpace(request.Body.Title)
	if len(taskTitle) > 200 {
		return CreateTeamTask400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "task title must not exceed 200 characters",
		}, nil
	}

	kind := string(TaskKindTask)
	if request.Body.Kind != nil {
		if !request.Body.Kind.Valid() {
			return CreateTeamTask400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "invalid task kind",
			}, nil
		}
		kind = string(*request.Body.Kind)
	}

	priority := string(TaskPriorityMedium)
	if request.Body.Priority != nil {
		if !request.Body.Priority.Valid() {
			return CreateTeamTask400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "invalid task priority",
			}, nil
		}
		priority = string(*request.Body.Priority)
	}

	repoID := ""
	if request.Body.RepoId != nil {
		repoID = request.Body.RepoId.String()
		if _, err := s.repo.GetGitRepository(ctx, teamID, repoID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return CreateTeamTask400JSONResponse{
					Code:    INVALIDARGUMENT,
					Message: "repoId does not belong to this team",
				}, nil
			}
			return CreateTeamTask503JSONResponse{
				Code:    SOURCEUNAVAILABLE,
				Message: "database unavailable",
			}, nil
		}
	}

	assigneeID := ""
	if request.Body.AssigneeMemberId != nil {
		assigneeID = request.Body.AssigneeMemberId.String()
		found, memberErr := s.teamHasMember(ctx, teamID, assigneeID)
		if memberErr != nil {
			return CreateTeamTask503JSONResponse{
				Code:    SOURCEUNAVAILABLE,
				Message: "database unavailable",
			}, nil
		}
		if !found {
			return CreateTeamTask400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "assigneeMemberId does not belong to this team",
			}, nil
		}
	}

	description := ""
	if request.Body.Description != nil {
		description = strings.TrimSpace(*request.Body.Description)
		if len(description) > 8000 {
			return CreateTeamTask400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "task description must not exceed 8000 characters",
			}, nil
		}
	}

	created, err := s.repo.CreateTaskCard(ctx, store.CreateTaskParams{
		TeamID:            teamID,
		RepoID:            repoID,
		Title:             taskTitle,
		Description:       description,
		Kind:              kind,
		Status:            string(Todo),
		Priority:          priority,
		AssigneeMemberID:  assigneeID,
		CreatedByMemberID: member.ID,
	})
	if err != nil {
		return CreateTeamTask503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	return CreateTeamTask201JSONResponse(toAPITaskCard(created)), nil
}

// UpdateTeamTask partially updates mutable task card attributes.
func (s *Server) UpdateTeamTask(ctx context.Context, request UpdateTeamTaskRequestObject) (UpdateTeamTaskResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return UpdateTeamTask401JSONResponse(errBody), nil
		}
		return UpdateTeamTask503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/tasks", acl.ActionWrite, "simple_task_board")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return UpdateTeamTask503JSONResponse(aclErr), nil
		}
		return UpdateTeamTask403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return UpdateTeamTask400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "request body is required",
		}, nil
	}

	existing, err := s.repo.GetTaskCard(ctx, teamID, request.TaskId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return UpdateTeamTask404JSONResponse{
				Code:    NOTFOUND,
				Message: "task not found",
			}, nil
		}
		return UpdateTeamTask503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	title := existing.Title
	if request.Body.Title != nil {
		trimmed := strings.TrimSpace(*request.Body.Title)
		if trimmed == "" {
			return UpdateTeamTask400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "title cannot be empty",
			}, nil
		}
		if len(trimmed) > 200 {
			return UpdateTeamTask400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "title must not exceed 200 characters",
			}, nil
		}
		title = trimmed
	}

	description := existing.Description
	if request.Body.Description != nil {
		trimmedDesc := strings.TrimSpace(*request.Body.Description)
		if len(trimmedDesc) > 8000 {
			return UpdateTeamTask400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "description must not exceed 8000 characters",
			}, nil
		}
		description = trimmedDesc
	}

	kind := existing.Kind
	if request.Body.Kind != nil {
		if !request.Body.Kind.Valid() {
			return UpdateTeamTask400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "invalid task kind",
			}, nil
		}
		kind = string(*request.Body.Kind)
	}

	taskStatus := existing.Status
	if request.Body.Status != nil {
		if !request.Body.Status.Valid() {
			return UpdateTeamTask400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "invalid task status",
			}, nil
		}
		taskStatus = string(*request.Body.Status)
	}

	priority := existing.Priority
	if request.Body.Priority != nil {
		if !request.Body.Priority.Valid() {
			return UpdateTeamTask400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "invalid task priority",
			}, nil
		}
		priority = string(*request.Body.Priority)
	}

	assigneeID := existing.AssigneeMemberID
	if request.Body.ClearAssignee != nil && *request.Body.ClearAssignee {
		assigneeID = ""
	} else if request.Body.AssigneeMemberId != nil {
		candidate := request.Body.AssigneeMemberId.String()
		found, memberErr := s.teamHasMember(ctx, teamID, candidate)
		if memberErr != nil {
			return UpdateTeamTask503JSONResponse{
				Code:    SOURCEUNAVAILABLE,
				Message: "database unavailable",
			}, nil
		}
		if !found {
			return UpdateTeamTask400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "assigneeMemberId does not belong to this team",
			}, nil
		}
		assigneeID = candidate
	}

	branchName := existing.BranchName
	if request.Body.BranchName != nil {
		candidate := strings.TrimSpace(*request.Body.BranchName)
		if candidate != "" {
			if branchErr := gitadapter.ValidateBranchName(candidate); branchErr != nil {
				return UpdateTeamTask400JSONResponse{
					Code:    INVALIDARGUMENT,
					Message: "invalid branchName",
				}, nil
			}
		}
		branchName = candidate
	}

	prURL := existing.PRURL
	if request.Body.PrUrl != nil {
		candidate := strings.TrimSpace(*request.Body.PrUrl)
		if len(candidate) > 512 {
			return UpdateTeamTask400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "prUrl must not exceed 512 characters",
			}, nil
		}
		if candidate != "" {
			parsedPR, parseErr := url.Parse(candidate)
			if parseErr != nil || parsedPR.Host == "" || (!strings.EqualFold(parsedPR.Scheme, "http") && !strings.EqualFold(parsedPR.Scheme, "https")) {
				return UpdateTeamTask400JSONResponse{
					Code:    INVALIDARGUMENT,
					Message: "prUrl must be an http or https URL",
				}, nil
			}
		}
		prURL = candidate
	}

	prStatus := existing.PRStatus
	if request.Body.PrStatus != nil {
		if !request.Body.PrStatus.Valid() {
			return UpdateTeamTask400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "invalid prStatus",
			}, nil
		}
		prStatus = string(*request.Body.PrStatus)
	}

	updated, err := s.repo.UpdateTaskCard(ctx, store.UpdateTaskParams{
		TeamID:           teamID,
		TaskID:           existing.ID,
		Title:            title,
		Description:      description,
		Kind:             kind,
		Status:           taskStatus,
		Priority:         priority,
		AssigneeMemberID: assigneeID,
		BranchName:       branchName,
		PRURL:            prURL,
		PRStatus:         prStatus,
	})
	if err != nil {
		return UpdateTeamTask503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	return UpdateTeamTask200JSONResponse(toAPITaskCard(updated)), nil
}

// LaunchTaskDesk creates or reuses the task branch and starts or resumes a My Desk workspace.
func (s *Server) LaunchTaskDesk(ctx context.Context, request LaunchTaskDeskRequestObject) (LaunchTaskDeskResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return LaunchTaskDesk401JSONResponse(errBody), nil
		}
		return LaunchTaskDesk503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/tasks", acl.ActionWrite, "task_branch_launch")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return LaunchTaskDesk503JSONResponse(aclErr), nil
		}
		return LaunchTaskDesk403JSONResponse(aclErr), nil
	}
	if capStatus, capErr := s.requireTeamCapability(ctx, teamID, "my_desk_cli"); capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return LaunchTaskDesk503JSONResponse(capErr), nil
		}
		return LaunchTaskDesk403JSONResponse(capErr), nil
	}

	task, err := s.repo.GetTaskCard(ctx, teamID, request.TaskId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return LaunchTaskDesk404JSONResponse{
				Code:    NOTFOUND,
				Message: "task not found",
			}, nil
		}
		return LaunchTaskDesk503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	branchName := task.BranchName
	if request.Body != nil && request.Body.BranchName != nil && strings.TrimSpace(*request.Body.BranchName) != "" {
		branchName = strings.TrimSpace(*request.Body.BranchName)
	}
	if branchName == "" {
		branchName = gitadapter.BuildTaskBranchName(task.Kind, task.SeqNumber, task.Title)
	}
	if branchErr := gitadapter.ValidateBranchName(branchName); branchErr != nil {
		return LaunchTaskDesk400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "invalid branchName",
		}, nil
	}

	blueprintID := ""
	blueprintPreset := ""
	var blueprintRec *store.WorkspaceBlueprintRecord
	cpuMillicores := int32(2000)
	memoryMB := int32(2048)
	idleTimeout := int32(30)
	if request.Body != nil {
		if request.Body.BlueprintId != nil {
			blueprintID = request.Body.BlueprintId.String()
			bp, bpCode, bpMsg, bpStatus := s.resolveBlueprintForLaunch(ctx, teamID, blueprintID)
			if bpStatus != http.StatusOK {
				switch bpStatus {
				case http.StatusForbidden:
					return LaunchTaskDesk403JSONResponse{Code: bpCode, Message: bpMsg}, nil
				case http.StatusBadRequest:
					return LaunchTaskDesk400JSONResponse{Code: bpCode, Message: bpMsg}, nil
				default:
					return LaunchTaskDesk503JSONResponse{Code: bpCode, Message: bpMsg}, nil
				}
			}
			bpCopy := bp
			blueprintRec = &bpCopy
			blueprintPreset = bp.RolePreset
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
	}
	if limitErr := validateWorkspaceLimits(cpuMillicores, memoryMB, idleTimeout); limitErr != "" {
		return LaunchTaskDesk400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: limitErr,
		}, nil
	}

	if task.RepoID != "" {
		repoRec, repoErr := s.repo.GetGitRepository(ctx, teamID, task.RepoID)
		if repoErr != nil {
			return LaunchTaskDesk503JSONResponse{
				Code:    SOURCEUNAVAILABLE,
				Message: "failed to load connected repository",
			}, nil
		}
		token, decErr := s.decryptRepoToken(repoRec)
		if decErr != nil {
			return LaunchTaskDesk503JSONResponse{
				Code:    SOURCEUNAVAILABLE,
				Message: "failed to decrypt repository access token",
			}, nil
		}
		baseBranch := repoRec.DefaultBranch
		if baseBranch == "" {
			baseBranch = "main"
		}
		if _, brErr := s.gitAdapter.CreateBranch(ctx, toAdapterRepo(repoRec), token, baseBranch, "", branchName); brErr != nil {
			slog.WarnContext(ctx, "task branch creation failed", "task_id", task.ID, "branch", branchName, "error", brErr)
			return LaunchTaskDesk503JSONResponse{
				Code:    SOURCEUNAVAILABLE,
				Message: "failed to create remote branch",
			}, nil
		}
	}

	ws, sleptIDs, _, errCode, errMsg, httpStatus := s.ensureOrStartMemberWorkspaceWithBlueprint(
		ctx,
		teamID,
		member.ID,
		task.RepoID,
		blueprintID,
		blueprintPreset,
		blueprintRec,
		branchName,
		branchName,
		cpuMillicores,
		memoryMB,
		idleTimeout,
	)
	if httpStatus != http.StatusOK {
		switch httpStatus {
		case http.StatusConflict:
			return LaunchTaskDesk409JSONResponse{Code: errCode, Message: errMsg}, nil
		default:
			return LaunchTaskDesk503JSONResponse{Code: errCode, Message: errMsg}, nil
		}
	}

	targetStatus := task.Status
	if targetStatus == string(Todo) {
		targetStatus = string(InProgress)
	}
	updatedTask, err := s.repo.LinkTaskBranchAndWorkspace(ctx, store.LinkTaskBranchWorkspaceParams{
		TeamID:      teamID,
		TaskID:      task.ID,
		BranchName:  branchName,
		WorkspaceID: ws.ID,
		Status:      targetStatus,
	})
	if err != nil {
		return LaunchTaskDesk503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	return LaunchTaskDesk200JSONResponse{
		Task:              toAPITaskCard(updatedTask),
		Workspace:         toAPIWorkspace(ws),
		SleptWorkspaceIds: parseUUIDSlice(sleptIDs),
	}, nil
}

func (s *Server) decryptRepoToken(repoRec store.GitRepoRecord) (string, error) {
	if repoRec.EncryptedAccessToken == "" {
		return "", nil
	}
	if s.sealer == nil {
		return "", errors.New("master key not configured")
	}
	return s.sealer.Open(repoRec.EncryptedAccessToken)
}

func toAdapterRepo(repoRec store.GitRepoRecord) gitadapter.Repository {
	return gitadapter.Repository{
		ID:            repoRec.ID,
		Provider:      repoRec.Provider,
		RemoteURL:     repoRec.RemoteURL,
		Owner:         repoRec.Owner,
		RepoName:      repoRec.RepoName,
		DefaultBranch: repoRec.DefaultBranch,
	}
}

func (s *Server) teamHasMember(ctx context.Context, teamID, memberID string) (bool, error) {
	members, err := s.repo.ListTeamMembers(ctx, teamID)
	if err != nil {
		return false, err
	}
	for _, m := range members {
		if m.ID == memberID {
			return true, nil
		}
	}
	return false, nil
}

// buildHarnessLaunchSpec compiles a zero-secret T3 Code specification matching the team's model auth mode.
func (s *Server) buildHarnessLaunchSpec(ctx context.Context, teamID, memberID, workspaceID, branchName string) (harness.LaunchEnvSpec, ErrorCode, string, int) {
	modelAuthCfg, err := s.repo.GetTeamModelAuth(ctx, teamID)
	if err != nil {
		return harness.LaunchEnvSpec{}, SOURCEUNAVAILABLE, "failed to load team model auth configuration", http.StatusServiceUnavailable
	}

	req := harness.LaunchSpecRequest{
		TeamID:             teamID,
		MemberID:           memberID,
		WorkspaceID:        workspaceID,
		BranchName:         branchName,
		ModelAuthMode:      modelAuthCfg.ModelAuthMode,
		ByosAccountSharing: modelAuthCfg.ByosAccountSharing,
		GatewayBaseURL:     modelAuthCfg.GatewayBaseURL,
		DefaultModel:       modelAuthCfg.DefaultModel,
		RPMLimit:           modelAuthCfg.RPMLimit,
		MonthlyBudgetCents: modelAuthCfg.MonthlyBudgetCents,
	}

	if localEnabled, capErr := s.repo.IsCapabilityEnabled(ctx, teamID, "local_llm"); capErr == nil && localEnabled {
		if providers, listErr := s.repo.ListLocalLLMProviders(ctx, teamID); listErr == nil {
			var chosen *store.LocalLLMProviderRecord
			for i := range providers {
				if !providers[i].Enabled {
					continue
				}
				if chosen == nil || (providers[i].AirGappedFallback && !chosen.AirGappedFallback) {
					chosen = &providers[i]
				}
			}
			if chosen != nil {
				req.LocalLLMEnabled = true
				req.LocalLLMProviderType = chosen.ProviderType
				req.LocalLLMBaseURL = chosen.BaseURL
				req.LocalLLMAirGappedFallback = chosen.AirGappedFallback
				if len(chosen.ModelIDs) > 0 {
					req.LocalLLMDefaultModel = chosen.ModelIDs[0]
				}
			}
		}
	}

	if ssEnabled, capErr := s.repo.IsCapabilityEnabled(ctx, teamID, "skillshare_sync"); capErr == nil && ssEnabled {
		cfg, cfgErr := s.repo.GetSkillshareConfig(ctx, teamID)
		if cfgErr == nil {
			// Fail closed: never sync a blocked skillshare manifest into workspaces.
			if cfg.LastAuditStatus != "blocked" {
				req.SkillshareSyncEnabled = true
				req.SkillshareSourceDir = cfg.SourceDir
				req.SkillshareTargets = cfg.Targets
				req.SkillshareRulesLocked = cfg.RulesReadonlyLocked
			}
		} else if errors.Is(cfgErr, store.ErrNotFound) {
			req.SkillshareSyncEnabled = true
			req.SkillshareSourceDir = ".skillshare"
			req.SkillshareTargets = []string{"claude_code", "codex", "local_ide"}
			req.SkillshareRulesLocked = true
		}
		// Unlock rules read-only lock temporarily when launching a workspace on an active Context Freshness sync branch.
		if req.SkillshareRulesLocked && branchName != "" {
			if cfEnabled, cfErr := s.repo.IsCapabilityEnabled(ctx, teamID, "context_freshness"); cfErr == nil && cfEnabled {
				if docs, docsErr := s.repo.ListContextFreshnessDocs(ctx, teamID); docsErr == nil {
					for _, doc := range docs {
						if doc.SyncBranchName != "" && doc.SyncBranchName == branchName {
							req.SkillshareRulesLocked = false
							break
						}
					}
				}
			}
		}
	}

	spec, err := s.harnessAdapter.BuildLaunchSpec(ctx, req)
	if err != nil {
		return harness.LaunchEnvSpec{}, SOURCEUNAVAILABLE, "failed to resolve AI model credentials for workspace", http.StatusServiceUnavailable
	}
	return spec, "", "", http.StatusOK
}

// ensureOrStartMemberWorkspace finds an existing branch workspace for the member or provisions and starts a new one.
func (s *Server) ensureOrStartMemberWorkspace(
	ctx context.Context,
	teamID string,
	memberID string,
	repoID string,
	name string,
	branchName string,
	cpuMillicores int32,
	memoryMB int32,
	idleTimeout int32,
) (store.WorkspaceRecord, []string, ErrorCode, string, int) {
	ws, sleptIDs, _, code, msg, status := s.ensureOrStartMemberWorkspaceWithBlueprint(ctx, teamID, memberID, repoID, "", "", nil, name, branchName, cpuMillicores, memoryMB, idleTimeout)
	return ws, sleptIDs, code, msg, status
}

func (s *Server) ensureOrStartMemberWorkspaceWithBlueprint(
	ctx context.Context,
	teamID string,
	memberID string,
	repoID string,
	blueprintID string,
	blueprintPreset string,
	bp *store.WorkspaceBlueprintRecord,
	name string,
	branchName string,
	cpuMillicores int32,
	memoryMB int32,
	idleTimeout int32,
) (store.WorkspaceRecord, []string, bool, ErrorCode, string, int) {
	existing, err := s.repo.FindMemberWorkspaceByBranchAndRepo(ctx, teamID, memberID, branchName, repoID)
	if err == nil {
		if existing.Status == string(WorkspaceStatusRunning) {
			touched, touchErr := s.repo.TouchWorkspaceHeartbeat(ctx, teamID, existing.ID)
			if touchErr != nil {
				return store.WorkspaceRecord{}, nil, false, SOURCEUNAVAILABLE, "database unavailable", http.StatusServiceUnavailable
			}
			return touched, []string{}, false, "", "", http.StatusOK
		}
		sleptIDs, woken, code, msg, status := s.startExistingWorkspace(ctx, existing)
		return woken, sleptIDs, status == http.StatusOK, code, msg, status
	}
	if !errors.Is(err, store.ErrNotFound) {
		return store.WorkspaceRecord{}, nil, false, SOURCEUNAVAILABLE, "database unavailable", http.StatusServiceUnavailable
	}

	opts := provisionWorkspaceOptions{
		TeamID:             teamID,
		MemberID:           memberID,
		RepoID:             repoID,
		BlueprintID:        blueprintID,
		BlueprintPreset:    blueprintPreset,
		Name:               name,
		BranchName:         branchName,
		CPUMillicores:      cpuMillicores,
		MemoryMB:           memoryMB,
		IdleTimeoutMinutes: idleTimeout,
	}
	if bp != nil {
		opts.BlueprintLanguageStacks = bp.LanguageStacks
		opts.BlueprintExposedPorts = bp.ExposedPorts
		if len(bp.AIToolsJSON) > 0 {
			opts.BlueprintAIToolsJSON = string(bp.AIToolsJSON)
		}
		opts.BlueprintSharedCachePaths = bp.SharedCachePaths
	}

	ws, sleptIDs, code, msg, status := s.provisionAndStartWorkspace(ctx, opts)
	if status == http.StatusCreated {
		status = http.StatusOK
	}
	return ws, sleptIDs, status == http.StatusOK, code, msg, status
}

func mapWorkspaceLaunchError(err error) (ErrorCode, string, int) {
	if errors.Is(err, workspace.ErrMemoryBudgetExceeded) {
		return CONFLICT, err.Error(), http.StatusConflict
	}
	return SOURCEUNAVAILABLE, "workspace backend unavailable", http.StatusServiceUnavailable
}
