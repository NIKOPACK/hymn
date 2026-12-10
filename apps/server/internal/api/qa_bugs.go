package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/gitadapter"
	"github.com/hymn-dev/hymn/apps/server/internal/preview"
	"github.com/hymn-dev/hymn/apps/server/internal/replay"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
)

// ListQAPreviews lists ready/exploring preview candidates across open topics for QA Dual Desk review.
func (s *Server) ListQAPreviews(ctx context.Context, request ListQAPreviewsRequestObject) (ListQAPreviewsResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListQAPreviews401JSONResponse(errBody), nil
		}
		return ListQAPreviews503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/qa", acl.ActionView, "qa_desk_view")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListQAPreviews503JSONResponse(aclErr), nil
		}
		return ListQAPreviews403JSONResponse(aclErr), nil
	}

	rows, err := s.repo.ListQAPreviewCandidates(ctx, teamID)
	if err != nil {
		return ListQAPreviews503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	items := make([]QAPreviewCandidate, 0, len(rows))
	for _, r := range rows {
		apiArts := make([]PreviewArtifact, 0, len(r.Artifacts))
		for _, a := range r.Artifacts {
			apiArts = append(apiArts, toAPIPreviewArtifact(a))
		}

		artType := Web
		artStatus := PreviewArtifactStatusBuilding
		platform := ""
		commitSHA := ""
		previewURL := ""
		screenshotURL := ""
		screenshots := []string{}
		installBinaryURL := ""
		recordingURL := ""
		pixelDiffURL := ""

		if len(apiArts) > 0 {
			latest := apiArts[0]
			artType = latest.ArtifactType
			artStatus = latest.Status
			platform = latest.Platform
			commitSHA = latest.CommitSha
			previewURL = latest.PreviewUrl
			screenshotURL = latest.ScreenshotUrl
			screenshots = latest.Screenshots
			installBinaryURL = latest.InstallBinaryUrl
			recordingURL = latest.RecordingUrl
			pixelDiffURL = latest.PixelDiffHeatmapUrl
		}
		if previewURL == "" && r.PreviewRouteSlug != "" {
			host := preview.BuildPreviewCanonicalHost(s.domain, r.PreviewRouteSlug)
			if host != "" {
				previewURL = "https://" + host
			}
		}

		wsStatus := r.WorkspaceStatus
		if wsStatus == "" {
			wsStatus = "none"
		}

		items = append(items, QAPreviewCandidate{
			CandidateId:          parseOpenAPIUUID(r.CandidateID),
			TeamId:               parseOpenAPIUUID(r.TeamID),
			TopicId:              parseOpenAPIUUID(r.TopicID),
			TopicTitle:           r.TopicTitle,
			RepoId:               parseOptionalOpenAPIUUID(r.RepoID),
			MemberId:             parseOpenAPIUUID(r.MemberID),
			MemberDisplayName:    r.MemberDisplayName,
			BranchName:           r.BranchName,
			Label:                r.Label,
			WorkspaceId:          parseOptionalOpenAPIUUID(r.WorkspaceID),
			WorkspaceStatus:      wsStatus,
			PreviewRouteSlug:     r.PreviewRouteSlug,
			CanonicalPreviewHost: preview.BuildPreviewCanonicalHost(s.domain, r.PreviewRouteSlug),
			CandidateStatus:      ArenaCandidateStatus(r.CandidateStatus),
			ArtifactType:         artType,
			ArtifactStatus:       artStatus,
			Platform:             platform,
			CommitSha:            commitSHA,
			PreviewUrl:           previewURL,
			ScreenshotUrl:        screenshotURL,
			Screenshots:          screenshots,
			InstallBinaryUrl:     installBinaryURL,
			RecordingUrl:         recordingURL,
			PixelDiffHeatmapUrl:  pixelDiffURL,
			OpenBugCount:         r.OpenBugCount,
			Artifacts:            apiArts,
			CreatedAt:            r.CreatedAt,
			UpdatedAt:            r.UpdatedAt,
		})
	}
	return ListQAPreviews200JSONResponse{Items: items}, nil
}

// ListBugReports lists bug reports captured via QA Dual Desk or Bug Floating Ball.
func (s *Server) ListBugReports(ctx context.Context, request ListBugReportsRequestObject) (ListBugReportsResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListBugReports401JSONResponse(errBody), nil
		}
		return ListBugReports503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	if _, aclStatus, aclErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team/qa", acl.ActionView); aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListBugReports503JSONResponse(aclErr), nil
		}
		return ListBugReports403JSONResponse(aclErr), nil
	}
	if capStatus, capErr := s.requireAnyTeamCapability(ctx, teamID, "qa_desk_view", "bug_floating_ball", "rrweb_replay", "bug_to_ai_fix"); capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return ListBugReports503JSONResponse(capErr), nil
		}
		return ListBugReports403JSONResponse(capErr), nil
	}

	rows, err := s.repo.ListBugReports(ctx, teamID)
	if err != nil {
		return ListBugReports503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	filterTaskID := ""
	if request.Params.TaskId != nil {
		filterTaskID = request.Params.TaskId.String()
	}

	items := make([]BugReport, 0, len(rows))
	for _, r := range rows {
		if filterTaskID != "" && r.TaskID != filterTaskID {
			continue
		}
		items = append(items, toAPIBugReport(r))
	}
	return ListBugReports200JSONResponse{Items: items}, nil
}

// CreateBugReport atomically creates a bug TaskCard and linked BugReport record.
func (s *Server) CreateBugReport(ctx context.Context, request CreateBugReportRequestObject) (CreateBugReportResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return CreateBugReport401JSONResponse(errBody), nil
		}
		return CreateBugReport503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team/qa", acl.ActionWrite)
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return CreateBugReport503JSONResponse(aclErr), nil
		}
		return CreateBugReport403JSONResponse(aclErr), nil
	}
	if capStatus, capErr := s.requireAnyTeamCapability(ctx, teamID, "bug_floating_ball", "qa_desk_view"); capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return CreateBugReport503JSONResponse(capErr), nil
		}
		return CreateBugReport403JSONResponse(capErr), nil
	}

	if request.Body == nil || strings.TrimSpace(request.Body.Title) == "" {
		return CreateBugReport400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "bug title is required",
		}, nil
	}
	title := strings.TrimSpace(request.Body.Title)
	if len(title) > 200 {
		return CreateBugReport400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "bug title must not exceed 200 characters",
		}, nil
	}

	description := ""
	if request.Body.Description != nil {
		description = strings.TrimSpace(*request.Body.Description)
		if len(description) > 4000 {
			return CreateBugReport400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "description must not exceed 4000 characters",
			}, nil
		}
	}

	priority := string(TaskPriorityMedium)
	if request.Body.Priority != nil {
		if !request.Body.Priority.Valid() {
			return CreateBugReport400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "priority must be low, medium, high, or urgent",
			}, nil
		}
		priority = string(*request.Body.Priority)
	}

	repoID := ""
	if request.Body.RepoId != nil {
		repoID = request.Body.RepoId.String()
	}
	candidateID := ""
	if request.Body.CandidateId != nil {
		candidateID = request.Body.CandidateId.String()
	}

	previewURL := ""
	if request.Body.PreviewUrl != nil {
		cleanURL, err := preview.ValidateArtifactURL(*request.Body.PreviewUrl)
		if err != nil {
			return CreateBugReport400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "invalid previewUrl: " + err.Error(),
			}, nil
		}
		previewURL = replay.ScrubURL(cleanURL)
	}

	branchName := ""
	if request.Body.BranchName != nil && strings.TrimSpace(*request.Body.BranchName) != "" {
		branchName = strings.TrimSpace(*request.Body.BranchName)
		if err := gitadapter.ValidateBranchName(branchName); err != nil {
			return CreateBugReport400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "invalid branchName",
			}, nil
		}
	}

	commitSHA := ""
	if request.Body.CommitSha != nil {
		commitSHA = strings.TrimSpace(*request.Body.CommitSha)
		if len(commitSHA) > 64 {
			return CreateBugReport400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "commitSha must not exceed 64 characters",
			}, nil
		}
	}
	viewport := ""
	if request.Body.Viewport != nil {
		viewport = strings.TrimSpace(*request.Body.Viewport)
		if len(viewport) > 64 {
			return CreateBugReport400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "viewport must not exceed 64 characters",
			}, nil
		}
	}
	userAgent := ""
	if request.Body.UserAgent != nil {
		userAgent = strings.TrimSpace(*request.Body.UserAgent)
		if len(userAgent) > 512 {
			return CreateBugReport400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "userAgent must not exceed 512 characters",
			}, nil
		}
	}
	reproSteps := ""
	if request.Body.ReproSteps != nil {
		reproSteps = strings.TrimSpace(*request.Body.ReproSteps)
		if len(reproSteps) > 4000 {
			return CreateBugReport400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "reproSteps must not exceed 4000 characters",
			}, nil
		}
	}

	screenshotDataURL := ""
	if request.Body.ScreenshotDataUrl != nil {
		cleanShot, err := preview.ValidateScreenshotDataURL(*request.Body.ScreenshotDataUrl)
		if err != nil {
			return CreateBugReport400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: err.Error(),
			}, nil
		}
		screenshotDataURL = cleanShot
	}

	annotationsJSON := "[]"
	if request.Body.AnnotationsJson != nil {
		clean, err := preview.ValidateJSONArrayPayload(*request.Body.AnnotationsJson, preview.MaxBugJSONArrayBytes)
		if err != nil {
			return CreateBugReport400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "annotationsJson: " + err.Error(),
			}, nil
		}
		annotationsJSON = clean
	}
	consoleErrorsJSON := "[]"
	if request.Body.ConsoleErrorsJson != nil {
		clean, err := preview.ValidateJSONArrayPayload(*request.Body.ConsoleErrorsJson, preview.MaxBugJSONArrayBytes)
		if err != nil {
			return CreateBugReport400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "consoleErrorsJson: " + err.Error(),
			}, nil
		}
		scrubbed, scrubErr := replay.ScrubJSONArraySecrets(clean)
		if scrubErr != nil {
			return CreateBugReport400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "consoleErrorsJson: " + scrubErr.Error(),
			}, nil
		}
		consoleErrorsJSON = scrubbed
	}
	networkErrorsJSON := "[]"
	if request.Body.NetworkErrorsJson != nil {
		clean, err := preview.ValidateJSONArrayPayload(*request.Body.NetworkErrorsJson, preview.MaxBugJSONArrayBytes)
		if err != nil {
			return CreateBugReport400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "networkErrorsJson: " + err.Error(),
			}, nil
		}
		scrubbed, scrubErr := replay.ScrubJSONArraySecrets(clean)
		if scrubErr != nil {
			return CreateBugReport400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "networkErrorsJson: " + scrubErr.Error(),
			}, nil
		}
		networkErrorsJSON = scrubbed
	}

	replayEventsJSON := "[]"
	var replayDurationMs int32
	var replayEventCount int32
	replaySummary := ""
	if request.Body.ReplayEventsJson != nil {
		trimmedReplay := strings.TrimSpace(*request.Body.ReplayEventsJson)
		if !replay.IsEmptyReplayPayload(trimmedReplay) {
			if capStatus, capErr := s.requireTeamCapability(ctx, teamID, "rrweb_replay"); capStatus != http.StatusOK {
				if capStatus == http.StatusServiceUnavailable {
					return CreateBugReport503JSONResponse(capErr), nil
				}
				return CreateBugReport403JSONResponse(capErr), nil
			}
			sanitizedReplay, replayErr := replay.SanitizeAndValidate(trimmedReplay)
			if replayErr != nil {
				return CreateBugReport400JSONResponse{
					Code:    INVALIDARGUMENT,
					Message: replayErr.Error(),
				}, nil
			}
			replayEventsJSON = sanitizedReplay.EventsJSON
			replayDurationMs = sanitizedReplay.DurationMs
			replayEventCount = sanitizedReplay.EventCount
			replaySummary = replay.BuildTimelineSummary(replayEventsJSON, 25)
		}
	}

	if description == "" && reproSteps != "" {
		description = reproSteps
	}

	created, err := s.repo.CreateBugReportWithTask(ctx, store.CreateBugReportParams{
		TeamID:            teamID,
		ReporterMemberID:  member.ID,
		RepoID:            repoID,
		CandidateID:       candidateID,
		Title:             title,
		Description:       description,
		Priority:          priority,
		PreviewURL:        previewURL,
		BranchName:        branchName,
		CommitSHA:         commitSHA,
		Viewport:          viewport,
		UserAgent:         userAgent,
		ReproSteps:        reproSteps,
		ScreenshotDataURL: screenshotDataURL,
		AnnotationsJSON:   annotationsJSON,
		ConsoleErrorsJSON: consoleErrorsJSON,
		NetworkErrorsJSON: networkErrorsJSON,
		ReplayEventsJSON:  replayEventsJSON,
		ReplayDurationMs:  replayDurationMs,
		ReplayEventCount:  replayEventCount,
		ReplaySummary:     replaySummary,
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return CreateBugReport404JSONResponse{
				Code:    NOTFOUND,
				Message: "linked repository or candidate not found",
			}, nil
		}
		if errors.Is(err, store.ErrInvalidInput) {
			return CreateBugReport400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "invalid bug report input",
			}, nil
		}
		return CreateBugReport503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	return CreateBugReport201JSONResponse(toAPIBugReport(created)), nil
}

// GetBugReport returns full detail for a single BugReport.
func (s *Server) GetBugReport(ctx context.Context, request GetBugReportRequestObject) (GetBugReportResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return GetBugReport401JSONResponse(errBody), nil
		}
		return GetBugReport503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	if _, aclStatus, aclErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team/qa", acl.ActionView); aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return GetBugReport503JSONResponse(aclErr), nil
		}
		return GetBugReport403JSONResponse(aclErr), nil
	}
	if capStatus, capErr := s.requireAnyTeamCapability(ctx, teamID, "qa_desk_view", "bug_floating_ball", "rrweb_replay", "bug_to_ai_fix"); capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return GetBugReport503JSONResponse(capErr), nil
		}
		return GetBugReport403JSONResponse(capErr), nil
	}

	rec, err := s.repo.GetBugReport(ctx, teamID, request.BugId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return GetBugReport404JSONResponse{
				Code:    NOTFOUND,
				Message: "bug report not found",
			}, nil
		}
		return GetBugReport503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	return GetBugReport200JSONResponse(toAPIBugReport(rec)), nil
}

func toAPIBugReport(r store.BugReportRecord) BugReport {
	aiFixStatus := BugAIFixStatus(r.AIFixStatus)
	if aiFixStatus == "" {
		aiFixStatus = BugAIFixStatusNone
	}
	var triggeredByName *string
	if r.AIFixTriggeredByName != "" {
		name := r.AIFixTriggeredByName
		triggeredByName = &name
	}
	replayEvents := r.ReplayEventsJSON
	if replayEvents == "" {
		replayEvents = "[]"
	}
	return BugReport{
		Id:                       parseOpenAPIUUID(r.ID),
		TeamId:                   parseOpenAPIUUID(r.TeamID),
		TaskId:                   parseOpenAPIUUID(r.TaskID),
		CandidateId:              parseOptionalOpenAPIUUID(r.CandidateID),
		ReporterMemberId:         parseOpenAPIUUID(r.ReporterMemberID),
		ReporterDisplayName:      r.ReporterDisplayName,
		PreviewUrl:               replay.ScrubURL(r.PreviewURL),
		BranchName:               r.BranchName,
		CommitSha:                r.CommitSHA,
		Viewport:                 r.Viewport,
		UserAgent:                r.UserAgent,
		ReproSteps:               r.ReproSteps,
		ScreenshotDataUrl:        r.ScreenshotDataURL,
		AnnotationsJson:          r.AnnotationsJSON,
		ConsoleErrorsJson:        r.ConsoleErrorsJSON,
		NetworkErrorsJson:        r.NetworkErrorsJSON,
		ReplayEventsJson:         replayEvents,
		ReplayDurationMs:         r.ReplayDurationMs,
		ReplayEventCount:         r.ReplayEventCount,
		ReplaySummary:            r.ReplaySummary,
		AiFixStatus:              aiFixStatus,
		AiFixBranch:              r.AIFixBranch,
		AiFixWorkspaceId:         parseOptionalOpenAPIUUID(r.AIFixWorkspaceID),
		AiFixHarness:             r.AIFixHarness,
		AiFixPromptSummary:       r.AIFixPromptSummary,
		AiFixPreviewUrl:          replay.ScrubURL(r.AIFixPreviewURL),
		AiFixTriggeredByMemberId: parseOptionalOpenAPIUUID(r.AIFixTriggeredByMemberID),
		AiFixTriggeredByName:     triggeredByName,
		AiFixTriggeredAt:         r.AIFixTriggeredAt,
		TaskSeqNumber:            r.TaskSeqNumber,
		TaskTitle:                r.TaskTitle,
		TaskDescription:          r.TaskDescription,
		TaskStatus:               TaskStatus(r.TaskStatus),
		TaskPriority:             TaskPriority(r.TaskPriority),
		TaskRepoId:               parseOptionalOpenAPIUUID(r.TaskRepoID),
		CreatedAt:                r.CreatedAt,
	}
}
