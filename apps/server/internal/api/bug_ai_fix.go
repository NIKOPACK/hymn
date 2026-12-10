package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/gitadapter"
	"github.com/hymn-dev/hymn/apps/server/internal/preview"
	"github.com/hymn-dev/hymn/apps/server/internal/replay"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
)

// HandoffBugToAIFix creates a fix branch, packages zero-secret replay/log context,
// and optionally launches a personal My Desk workspace for Claude Code, Codex, or T3 Code.
func (s *Server) HandoffBugToAIFix(ctx context.Context, request HandoffBugToAIFixRequestObject) (HandoffBugToAIFixResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return HandoffBugToAIFix401JSONResponse(errBody), nil
		}
		return HandoffBugToAIFix503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/qa", acl.ActionWrite, "bug_to_ai_fix")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return HandoffBugToAIFix503JSONResponse(aclErr), nil
		}
		return HandoffBugToAIFix403JSONResponse(aclErr), nil
	}
	if _, codeACLStatus, codeACLErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team/code", acl.ActionWrite); codeACLStatus != http.StatusOK {
		if codeACLStatus == http.StatusServiceUnavailable {
			return HandoffBugToAIFix503JSONResponse(codeACLErr), nil
		}
		return HandoffBugToAIFix403JSONResponse(codeACLErr), nil
	}

	harnessType := BugAIFixHarnessTypeClaudeCode
	instructions := ""
	launchDesk := false
	reqRepoID := ""
	reqBaseBranch := ""
	reqBranchName := ""
	blueprintID := ""

	if request.Body != nil {
		if request.Body.HarnessType != nil {
			if !request.Body.HarnessType.Valid() {
				return HandoffBugToAIFix400JSONResponse{
					Code:    INVALIDARGUMENT,
					Message: "harnessType must be claude_code, codex, or t3_code",
				}, nil
			}
			harnessType = *request.Body.HarnessType
		}
		if request.Body.Instructions != nil {
			instructions = strings.TrimSpace(*request.Body.Instructions)
			if len(instructions) > 2000 {
				return HandoffBugToAIFix400JSONResponse{
					Code:    INVALIDARGUMENT,
					Message: "instructions must not exceed 2000 characters",
				}, nil
			}
		}
		if request.Body.LaunchDesk != nil {
			launchDesk = *request.Body.LaunchDesk
		}
		if request.Body.RepoId != nil {
			reqRepoID = request.Body.RepoId.String()
		}
		if request.Body.BaseBranch != nil {
			reqBaseBranch = strings.TrimSpace(*request.Body.BaseBranch)
			if reqBaseBranch != "" {
				if err := gitadapter.ValidateBranchName(reqBaseBranch); err != nil {
					return HandoffBugToAIFix400JSONResponse{
						Code:    INVALIDARGUMENT,
						Message: "invalid baseBranch",
					}, nil
				}
			}
		}
		if request.Body.BranchName != nil {
			reqBranchName = strings.TrimSpace(*request.Body.BranchName)
			if reqBranchName != "" {
				if err := gitadapter.ValidateBranchName(reqBranchName); err != nil {
					return HandoffBugToAIFix400JSONResponse{
						Code:    INVALIDARGUMENT,
						Message: "invalid branchName",
					}, nil
				}
			}
		}
		if request.Body.BlueprintId != nil {
			blueprintID = request.Body.BlueprintId.String()
		}
	}

	if launchDesk {
		if capStatus, capErr := s.requireTeamCapability(ctx, teamID, "my_desk_cli"); capStatus != http.StatusOK {
			if capStatus == http.StatusServiceUnavailable {
				return HandoffBugToAIFix503JSONResponse(capErr), nil
			}
			return HandoffBugToAIFix403JSONResponse(capErr), nil
		}
		if _, wsACLStatus, wsACLErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team/workspaces", acl.ActionWrite); wsACLStatus != http.StatusOK {
			if wsACLStatus == http.StatusServiceUnavailable {
				return HandoffBugToAIFix503JSONResponse(wsACLErr), nil
			}
			return HandoffBugToAIFix403JSONResponse(wsACLErr), nil
		}
	}

	blueprintPreset := ""
	var blueprintRec *store.WorkspaceBlueprintRecord
	cpuMillicores := int32(2000)
	memoryMB := int32(2048)
	idleTimeout := int32(30)
	if blueprintID != "" {
		bp, bpCode, bpMsg, bpStatus := s.resolveBlueprintForLaunch(ctx, teamID, blueprintID)
		if bpStatus != http.StatusOK {
			switch bpStatus {
			case http.StatusForbidden:
				return HandoffBugToAIFix403JSONResponse{Code: bpCode, Message: bpMsg}, nil
			case http.StatusBadRequest:
				return HandoffBugToAIFix400JSONResponse{Code: bpCode, Message: bpMsg}, nil
			default:
				return HandoffBugToAIFix503JSONResponse{Code: bpCode, Message: bpMsg}, nil
			}
		}
		bpCopy := bp
		blueprintRec = &bpCopy
		blueprintPreset = bp.RolePreset
		cpuMillicores = bp.CPUMillicores
		memoryMB = bp.MemoryMB
		idleTimeout = bp.IdleTimeoutMinutes
	}

	bugID := request.BugId.String()

	bug, err := s.repo.GetBugReport(ctx, teamID, bugID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return HandoffBugToAIFix404JSONResponse{Code: NOTFOUND, Message: "bug report not found"}, nil
		}
		return HandoffBugToAIFix503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if bug.AIFixStatus == string(BugAIFixStatusRunning) {
		return HandoffBugToAIFix409JSONResponse{
			Code:    CONFLICT,
			Message: "AI fix is already running for this bug report",
		}, nil
	}

	task, err := s.repo.GetTaskCard(ctx, teamID, bug.TaskID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return HandoffBugToAIFix404JSONResponse{Code: NOTFOUND, Message: "linked task not found"}, nil
		}
		return HandoffBugToAIFix503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	targetRepoID := reqRepoID
	if targetRepoID == "" {
		targetRepoID = bug.TaskRepoID
	}
	var targetRepo *store.GitRepoRecord
	if targetRepoID != "" {
		repoRec, repoErr := s.repo.GetGitRepository(ctx, teamID, targetRepoID)
		if repoErr != nil {
			if errors.Is(repoErr, store.ErrNotFound) {
				return HandoffBugToAIFix400JSONResponse{
					Code:    INVALIDARGUMENT,
					Message: "repoId does not belong to this team",
				}, nil
			}
			return HandoffBugToAIFix503JSONResponse{
				Code:    SOURCEUNAVAILABLE,
				Message: "database unavailable",
			}, nil
		}
		targetRepo = &repoRec
	}

	baseBranch := reqBaseBranch
	if baseBranch == "" && bug.BranchName != "" && gitadapter.ValidateBranchName(bug.BranchName) == nil {
		baseBranch = bug.BranchName
	}
	if baseBranch == "" && targetRepo != nil && targetRepo.DefaultBranch != "" {
		baseBranch = targetRepo.DefaultBranch
	}
	if baseBranch == "" {
		baseBranch = "main"
	}

	branchName := reqBranchName
	if branchName == "" {
		branchName = gitadapter.BuildBugFixBranchName(bug.TaskSeqNumber, bug.TaskTitle)
	}
	if err := gitadapter.ValidateBranchName(branchName); err != nil {
		return HandoffBugToAIFix400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "failed to derive valid fix branch name",
		}, nil
	}

	replaySummary := bug.ReplaySummary
	if replaySummary == "" && bug.ReplayEventsJSON != "" && bug.ReplayEventsJSON != "[]" {
		replaySummary = replay.BuildTimelineSummary(bug.ReplayEventsJSON, 25)
	}
	promptSummary := replay.BuildAIFixPrompt(replay.AIFixPromptInput{
		BugSeqNumber:      bug.TaskSeqNumber,
		Title:             bug.TaskTitle,
		Description:       bug.TaskDescription,
		ReproSteps:        bug.ReproSteps,
		BranchName:        branchName,
		CommitSHA:         bug.CommitSHA,
		PreviewURL:        bug.PreviewURL,
		Viewport:          bug.Viewport,
		HarnessType:       string(harnessType),
		HasScreenshot:     bug.ScreenshotDataURL != "",
		ReplayDurationMs:  bug.ReplayDurationMs,
		ReplayEventCount:  bug.ReplayEventCount,
		ReplaySummary:     replaySummary,
		ConsoleErrorsJSON: bug.ConsoleErrorsJSON,
		NetworkErrorsJSON: bug.NetworkErrorsJSON,
		Instructions:      instructions,
	})

	dispatchID, err := s.repo.ReserveBugAIFix(ctx, teamID, bug.ID)
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			return HandoffBugToAIFix409JSONResponse{Code: CONFLICT, Message: "AI fix dispatch is already in progress"}, nil
		}
		return HandoffBugToAIFix503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to reserve AI fix"}, nil
	}
	defer func() {
		if dispatchID == "" {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := s.repo.ReleaseBugAIFixReservation(cleanupCtx, teamID, bug.ID, dispatchID); err != nil {
			slog.WarnContext(cleanupCtx, "failed to release AI fix reservation", "bug_id", bug.ID, "error", err)
		}
	}()

	if targetRepo != nil {
		token, decErr := s.decryptRepoToken(*targetRepo)
		if decErr != nil {
			return HandoffBugToAIFix503JSONResponse{
				Code:    SOURCEUNAVAILABLE,
				Message: "failed to decrypt repository access token",
			}, nil
		}
		if _, brErr := s.gitAdapter.CreateBranch(ctx, toAdapterRepo(*targetRepo), token, baseBranch, "", branchName); brErr != nil {
			slog.WarnContext(ctx, "bug ai-fix branch creation failed", "bug_id", bug.ID, "branch", branchName, "error", brErr)
			return HandoffBugToAIFix503JSONResponse{
				Code:    SOURCEUNAVAILABLE,
				Message: "failed to create remote fix branch",
			}, nil
		}
	}

	aiFixStatus := string(BugAIFixStatusQueued)
	workspaceID := ""
	var launchedWS *PersonalWorkspace
	if launchDesk {
		ws, _, _, errCode, errMsg, wsStatus := s.ensureOrStartMemberWorkspaceWithBlueprint(
			ctx,
			teamID,
			member.ID,
			targetRepoID,
			blueprintID,
			blueprintPreset,
			blueprintRec,
			branchName,
			branchName,
			cpuMillicores,
			memoryMB,
			idleTimeout,
		)
		if wsStatus != http.StatusOK {
			switch wsStatus {
			case http.StatusConflict:
				return HandoffBugToAIFix409JSONResponse{Code: errCode, Message: errMsg}, nil
			default:
				return HandoffBugToAIFix503JSONResponse{Code: errCode, Message: errMsg}, nil
			}
		}
		aiFixStatus = string(BugAIFixStatusRunning)
		workspaceID = ws.ID
		apiWS := toAPIWorkspace(ws)
		launchedWS = &apiWS
	}

	updatedBug, err := s.repo.UpdateBugReportAIFix(ctx, store.UpdateBugReportAIFixParams{
		TeamID:              teamID,
		BugID:               bug.ID,
		DispatchID:          dispatchID,
		Status:              aiFixStatus,
		BranchName:          branchName,
		WorkspaceID:         workspaceID,
		Harness:             string(harnessType),
		PromptSummary:       promptSummary,
		TriggeredByMemberID: member.ID,
		TriggeredAt:         s.now().UTC(),
	})
	if err != nil {
		// A lost commit acknowledgement can leave the handoff committed. The
		// personal workspace remains subject to its configured idle timeout.
		if errors.Is(err, store.ErrConflict) {
			return HandoffBugToAIFix409JSONResponse{
				Code:    CONFLICT,
				Message: "AI fix is already running for this bug report",
			}, nil
		}
		if errors.Is(err, store.ErrNotFound) {
			return HandoffBugToAIFix404JSONResponse{Code: NOTFOUND, Message: "bug report not found"}, nil
		}
		return HandoffBugToAIFix503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	dispatchID = ""
	updatedTask, taskErr := s.repo.GetTaskCard(ctx, teamID, task.ID)
	if taskErr != nil {
		return HandoffBugToAIFix503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	updatedBug.TaskStatus = updatedTask.Status
	updatedBug.TaskTitle = updatedTask.Title
	updatedBug.TaskPriority = updatedTask.Priority

	return HandoffBugToAIFix200JSONResponse{
		Bug:           toAPIBugReport(updatedBug),
		Task:          toAPITaskCard(updatedTask),
		BranchName:    branchName,
		PromptSummary: promptSummary,
		Workspace:     launchedWS,
	}, nil
}

// UpdateBugAIFixStatus updates the AI fix lifecycle status and optional SSRF-validated retest preview URL.
func (s *Server) UpdateBugAIFixStatus(ctx context.Context, request UpdateBugAIFixStatusRequestObject) (UpdateBugAIFixStatusResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return UpdateBugAIFixStatus401JSONResponse(errBody), nil
		}
		return UpdateBugAIFixStatus503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	if _, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/qa", acl.ActionWrite, "bug_to_ai_fix"); aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return UpdateBugAIFixStatus503JSONResponse(aclErr), nil
		}
		return UpdateBugAIFixStatus403JSONResponse(aclErr), nil
	}
	if _, codeACLStatus, codeACLErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team/code", acl.ActionWrite); codeACLStatus != http.StatusOK {
		if codeACLStatus == http.StatusServiceUnavailable {
			return UpdateBugAIFixStatus503JSONResponse(codeACLErr), nil
		}
		return UpdateBugAIFixStatus403JSONResponse(codeACLErr), nil
	}

	if request.Body == nil || !request.Body.Status.Valid() || request.Body.Status == BugAIFixStatusNone {
		return UpdateBugAIFixStatus400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "status must be queued, running, ready_for_retest, or failed",
		}, nil
	}

	hasPreviewURL := false
	previewURL := ""
	if request.Body.PreviewUrl != nil {
		hasPreviewURL = true
		cleanURL, urlErr := preview.ValidateArtifactURL(*request.Body.PreviewUrl)
		if urlErr != nil {
			return UpdateBugAIFixStatus400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "invalid previewUrl: " + urlErr.Error(),
			}, nil
		}
		previewURL = replay.ScrubURL(cleanURL)
	}

	updated, err := s.repo.UpdateBugReportAIFixStatus(ctx, store.UpdateBugReportAIFixStatusParams{
		TeamID:        teamID,
		BugID:         request.BugId.String(),
		Status:        string(request.Body.Status),
		HasPreviewURL: hasPreviewURL,
		PreviewURL:    previewURL,
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			return UpdateBugAIFixStatus409JSONResponse{Code: CONFLICT, Message: "AI fix dispatch in progress"}, nil
		}
		if errors.Is(err, store.ErrNotFound) {
			return UpdateBugAIFixStatus404JSONResponse{Code: NOTFOUND, Message: "bug report not found"}, nil
		}
		return UpdateBugAIFixStatus503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	return UpdateBugAIFixStatus200JSONResponse(toAPIBugReport(updated)), nil
}
