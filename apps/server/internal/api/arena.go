package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/dco"
	"github.com/hymn-dev/hymn/apps/server/internal/gitadapter"
	"github.com/hymn-dev/hymn/apps/server/internal/preview"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
)

// ListArenaTopics lists Branch Arena exploration topics scoped to a team space.
func (s *Server) ListArenaTopics(ctx context.Context, request ListArenaTopicsRequestObject) (ListArenaTopicsResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListArenaTopics401JSONResponse(errBody), nil
		}
		return ListArenaTopics503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/arena", acl.ActionView, "branch_arena_core")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListArenaTopics503JSONResponse(aclErr), nil
		}
		return ListArenaTopics403JSONResponse(aclErr), nil
	}

	topics, err := s.repo.ListArenaTopics(ctx, teamID)
	if err != nil {
		return ListArenaTopics503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	items := make([]ArenaTopicSummary, 0, len(topics))
	for _, topic := range topics {
		items = append(items, toAPIArenaTopicSummary(topic))
	}
	return ListArenaTopics200JSONResponse{Items: items}, nil
}

// CreateArenaTopic creates a same-baseline exploration topic and captures the base commit SHA if a repo is linked.
func (s *Server) CreateArenaTopic(ctx context.Context, request CreateArenaTopicRequestObject) (CreateArenaTopicResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return CreateArenaTopic401JSONResponse(errBody), nil
		}
		return CreateArenaTopic503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/arena", acl.ActionWrite, "branch_arena_core")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return CreateArenaTopic503JSONResponse(aclErr), nil
		}
		return CreateArenaTopic403JSONResponse(aclErr), nil
	}

	if request.Body == nil || strings.TrimSpace(request.Body.Title) == "" {
		return CreateArenaTopic400JSONResponse{Code: INVALIDARGUMENT, Message: "topic title is required"}, nil
	}
	title := strings.TrimSpace(request.Body.Title)
	if len(title) > 200 {
		return CreateArenaTopic400JSONResponse{Code: INVALIDARGUMENT, Message: "topic title must not exceed 200 characters"}, nil
	}

	description := ""
	if request.Body.Description != nil {
		description = strings.TrimSpace(*request.Body.Description)
		if len(description) > 4000 {
			return CreateArenaTopic400JSONResponse{Code: INVALIDARGUMENT, Message: "description must not exceed 4000 characters"}, nil
		}
	}

	baseBranch := "main"
	if request.Body.BaseBranch != nil && strings.TrimSpace(*request.Body.BaseBranch) != "" {
		baseBranch = strings.TrimSpace(*request.Body.BaseBranch)
		if branchErr := gitadapter.ValidateBranchName(baseBranch); branchErr != nil {
			return CreateArenaTopic400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid baseBranch"}, nil
		}
	}

	taskID := ""
	repoID := ""
	if request.Body.RepoId != nil {
		repoID = request.Body.RepoId.String()
	}
	if request.Body.TaskId != nil {
		taskID = request.Body.TaskId.String()
		taskRec, err := s.repo.GetTaskCard(ctx, teamID, taskID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return CreateArenaTopic400JSONResponse{Code: INVALIDARGUMENT, Message: "taskId does not belong to this team"}, nil
			}
			return CreateArenaTopic503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		if taskRec.RepoID != "" {
			if repoID != "" && repoID != taskRec.RepoID {
				return CreateArenaTopic400JSONResponse{Code: INVALIDARGUMENT, Message: "repoId does not match linked task repository"}, nil
			}
			if repoID == "" {
				repoID = taskRec.RepoID
			}
		}
	}

	baseSHA := ""
	if repoID != "" {
		repoRec, err := s.repo.GetGitRepository(ctx, teamID, repoID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return CreateArenaTopic400JSONResponse{Code: INVALIDARGUMENT, Message: "repoId does not belong to this team"}, nil
			}
			return CreateArenaTopic503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		if request.Body.BaseBranch == nil && repoRec.DefaultBranch != "" {
			baseBranch = repoRec.DefaultBranch
		}
		token, decErr := s.decryptRepoToken(repoRec)
		if decErr != nil {
			return CreateArenaTopic503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to decrypt repository access token"}, nil
		}
		headSHA, headErr := s.gitAdapter.GetHeadCommitSHA(ctx, toAdapterRepo(repoRec), token, baseBranch)
		if headErr != nil {
			slog.WarnContext(ctx, "arena base commit lookup failed", "repo_id", repoRec.ID, "branch", baseBranch, "error", headErr)
			return CreateArenaTopic503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "upstream git provider unavailable"}, nil
		}
		baseSHA = headSHA
	}

	created, err := s.repo.CreateArenaTopic(ctx, store.CreateArenaTopicParams{
		TeamID:            teamID,
		RepoID:            repoID,
		TaskID:            taskID,
		Title:             title,
		Description:       description,
		BaseBranch:        baseBranch,
		BaseCommitSHA:     baseSHA,
		CreatedByMemberID: member.ID,
	})
	if err != nil {
		return CreateArenaTopic503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	return CreateArenaTopic201JSONResponse(toAPIArenaTopicSummary(created)), nil
}

// GetArenaTopic returns a topic with candidates, preview artifacts, pin comments, and vote tallies.
func (s *Server) GetArenaTopic(ctx context.Context, request GetArenaTopicRequestObject) (GetArenaTopicResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return GetArenaTopic401JSONResponse(errBody), nil
		}
		return GetArenaTopic503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/arena", acl.ActionView, "branch_arena_core")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return GetArenaTopic503JSONResponse(aclErr), nil
		}
		return GetArenaTopic403JSONResponse(aclErr), nil
	}

	detail, errCode, errMsg, httpStatus := s.loadArenaTopicDetail(ctx, teamID, request.TopicId.String(), member.ID)
	if httpStatus != http.StatusOK {
		if httpStatus == http.StatusNotFound {
			return GetArenaTopic404JSONResponse{Code: errCode, Message: errMsg}, nil
		}
		return GetArenaTopic503JSONResponse{Code: errCode, Message: errMsg}, nil
	}
	return GetArenaTopic200JSONResponse(detail), nil
}

// JoinArenaTopic creates a candidate exploration branch from the topic's shared baseline and optionally launches My Desk.
func (s *Server) JoinArenaTopic(ctx context.Context, request JoinArenaTopicRequestObject) (JoinArenaTopicResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return JoinArenaTopic401JSONResponse(errBody), nil
		}
		return JoinArenaTopic503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/arena", acl.ActionWrite, "branch_arena_core")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return JoinArenaTopic503JSONResponse(aclErr), nil
		}
		return JoinArenaTopic403JSONResponse(aclErr), nil
	}

	if request.Body == nil || strings.TrimSpace(request.Body.Label) == "" {
		return JoinArenaTopic400JSONResponse{Code: INVALIDARGUMENT, Message: "candidate label is required"}, nil
	}
	label := strings.TrimSpace(request.Body.Label)
	if len(label) > 100 {
		return JoinArenaTopic400JSONResponse{Code: INVALIDARGUMENT, Message: "label must not exceed 100 characters"}, nil
	}

	launchDesk := request.Body.LaunchDesk != nil && *request.Body.LaunchDesk
	if launchDesk {
		if capStatus, capErr := s.requireTeamCapability(ctx, teamID, "my_desk_cli"); capStatus != http.StatusOK {
			if capStatus == http.StatusServiceUnavailable {
				return JoinArenaTopic503JSONResponse(capErr), nil
			}
			return JoinArenaTopic403JSONResponse(capErr), nil
		}
	}

	topic, err := s.repo.GetArenaTopic(ctx, teamID, request.TopicId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return JoinArenaTopic404JSONResponse{Code: NOTFOUND, Message: "topic not found"}, nil
		}
		return JoinArenaTopic503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if topic.Status != string(ArenaTopicStatusOpen) {
		return JoinArenaTopic409JSONResponse{Code: CONFLICT, Message: "topic is already adopted or archived"}, nil
	}

	branchName := ""
	if request.Body.BranchName != nil && strings.TrimSpace(*request.Body.BranchName) != "" {
		branchName = strings.TrimSpace(*request.Body.BranchName)
	} else {
		branchName = gitadapter.BuildArenaBranchName(topic.ID, label)
	}
	if branchErr := gitadapter.ValidateBranchName(branchName); branchErr != nil {
		return JoinArenaTopic400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid branchName"}, nil
	}

	existingCands, listErr := s.repo.ListArenaCandidatesByTopic(ctx, teamID, topic.ID)
	if listErr != nil {
		return JoinArenaTopic503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	for _, existing := range existingCands {
		if existing.BranchName == branchName {
			return JoinArenaTopic409JSONResponse{Code: CONFLICT, Message: "candidate branch already exists in this topic"}, nil
		}
	}

	if topic.RepoID != "" {
		repoRec, repoErr := s.repo.GetGitRepository(ctx, teamID, topic.RepoID)
		if repoErr != nil {
			return JoinArenaTopic503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to load topic repository"}, nil
		}
		token, decErr := s.decryptRepoToken(repoRec)
		if decErr != nil {
			return JoinArenaTopic503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to decrypt repository access token"}, nil
		}
		if _, brErr := s.gitAdapter.CreateBranch(ctx, toAdapterRepo(repoRec), token, topic.BaseBranch, topic.BaseCommitSHA, branchName); brErr != nil {
			slog.WarnContext(ctx, "arena branch creation failed", "topic_id", topic.ID, "branch", branchName, "error", brErr)
			return JoinArenaTopic503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to create remote candidate branch"}, nil
		}
	}

	workspaceID := ""
	if launchDesk {
		ws, _, errCode, errMsg, wsStatus := s.ensureOrStartMemberWorkspace(
			ctx,
			teamID,
			member.ID,
			topic.RepoID,
			label,
			branchName,
			2000,
			2048,
			30,
		)
		if wsStatus != http.StatusOK {
			if wsStatus == http.StatusConflict {
				return JoinArenaTopic409JSONResponse{Code: errCode, Message: errMsg}, nil
			}
			return JoinArenaTopic503JSONResponse{Code: errCode, Message: errMsg}, nil
		}
		workspaceID = ws.ID
	}

	slug, slugErr := preview.GeneratePreviewSlug()
	if slugErr != nil {
		return JoinArenaTopic503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to generate preview slug"}, nil
	}

	cand, err := s.repo.CreateArenaCandidate(ctx, store.CreateArenaCandidateParams{
		TeamID:           teamID,
		TopicID:          topic.ID,
		MemberID:         member.ID,
		BranchName:       branchName,
		Label:            label,
		WorkspaceID:      workspaceID,
		PreviewRouteSlug: slug,
		Status:           string(ArenaCandidateStatusExploring),
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			return JoinArenaTopic409JSONResponse{Code: CONFLICT, Message: "candidate branch already exists in this topic"}, nil
		}
		return JoinArenaTopic503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	return JoinArenaTopic201JSONResponse(toAPIArenaCandidate(s.domain, cand, nil, 0, false)), nil
}

// ReportPreviewArtifact validates and records a Web or API PreviewArtifact for a candidate branch.
func (s *Server) ReportPreviewArtifact(ctx context.Context, request ReportPreviewArtifactRequestObject) (ReportPreviewArtifactResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ReportPreviewArtifact401JSONResponse(errBody), nil
		}
		return ReportPreviewArtifact503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/arena", acl.ActionWrite, "preview_artifacts")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ReportPreviewArtifact503JSONResponse(aclErr), nil
		}
		return ReportPreviewArtifact403JSONResponse(aclErr), nil
	}

	if request.Body == nil || !request.Body.ArtifactType.Valid() || !request.Body.Status.Valid() {
		return ReportPreviewArtifact400JSONResponse{Code: INVALIDARGUMENT, Message: "valid artifactType and status are required"}, nil
	}

	cand, err := s.repo.GetArenaCandidate(ctx, teamID, request.CandidateId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ReportPreviewArtifact404JSONResponse{Code: NOTFOUND, Message: "candidate not found"}, nil
		}
		return ReportPreviewArtifact503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if cand.Status == string(ArenaCandidateStatusEliminated) {
		return ReportPreviewArtifact409JSONResponse{Code: CONFLICT, Message: "cannot report artifacts for an eliminated candidate"}, nil
	}

	validated, valErr := validateArtifactFields(artifactFieldInput{
		PreviewURL:          request.Body.PreviewUrl,
		ScreenshotURL:       request.Body.ScreenshotUrl,
		CommitSHA:           request.Body.CommitSha,
		Platform:            request.Body.Platform,
		Screenshots:         request.Body.Screenshots,
		PixelDiffHeatmapURL: request.Body.PixelDiffHeatmapUrl,
		RecordingURL:        request.Body.RecordingUrl,
		InstallBinaryURL:    request.Body.InstallBinaryUrl,
		OpenAPIDiffJSON:     request.Body.OpenapiDiffJson,
		PerfMetricsJSON:     request.Body.PerfMetricsJson,
		SampleResponseJSON:  request.Body.SampleResponseJson,
	})
	if valErr != "" {
		return ReportPreviewArtifact400JSONResponse{Code: INVALIDARGUMENT, Message: valErr}, nil
	}

	containerID := ""
	if request.Body.PreviewContainerId != nil {
		rawContainerID := strings.TrimSpace(*request.Body.PreviewContainerId)
		if len(rawContainerID) > 128 {
			return ReportPreviewArtifact400JSONResponse{Code: INVALIDARGUMENT, Message: "previewContainerId exceeds 128 characters"}, nil
		}
		if rawContainerID != "" {
			if cand.MemberID != member.ID && !member.IsOwner {
				return ReportPreviewArtifact403JSONResponse{Code: ACLDENIED, Message: "only candidate owner or team owner may bind a preview container"}, nil
			}
			teamWorkspaces, wsErr := s.repo.ListTeamWorkspaces(ctx, teamID)
			if wsErr != nil {
				return ReportPreviewArtifact503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
			}
			var matchedWS *store.WorkspaceRecord
			for i := range teamWorkspaces {
				ws := &teamWorkspaces[i]
				extID := strings.TrimSpace(ws.ExternalWorkspaceID)
				if extID == "" || ws.MemberID != cand.MemberID {
					continue
				}
				if ws.ID == rawContainerID || extID == rawContainerID {
					matchedWS = ws
					break
				}
			}
			if matchedWS == nil {
				return ReportPreviewArtifact400JSONResponse{Code: INVALIDARGUMENT, Message: "previewContainerId must reference an owned managed workspace in this team"}, nil
			}
			containerID = strings.TrimSpace(matchedWS.ExternalWorkspaceID)

			topicCands, candErr := s.repo.ListArenaCandidatesByTopic(ctx, teamID, cand.TopicID)
			if candErr != nil {
				return ReportPreviewArtifact503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
			}
			for _, other := range topicCands {
				if other.ID == cand.ID || other.Status == string(ArenaCandidateStatusEliminated) {
					continue
				}
				if strings.TrimSpace(other.PreviewContainerID) == containerID || (matchedWS.ID != "" && other.WorkspaceID == matchedWS.ID) {
					return ReportPreviewArtifact409JSONResponse{Code: CONFLICT, Message: "preview container is already bound to another active candidate"}, nil
				}
			}
		}
	}

	created, err := s.repo.CreatePreviewArtifact(ctx, store.CreatePreviewArtifactParams{
		TeamID:              teamID,
		CandidateID:         cand.ID,
		ArtifactType:        string(request.Body.ArtifactType),
		Status:              string(request.Body.Status),
		PreviewURL:          validated.PreviewURL,
		ScreenshotURL:       validated.ScreenshotURL,
		CommitSHA:           validated.CommitSHA,
		Platform:            validated.Platform,
		ScreenshotsJSON:     validated.ScreenshotsJSON,
		PixelDiffHeatmapURL: validated.PixelDiffHeatmapURL,
		RecordingURL:        validated.RecordingURL,
		InstallBinaryURL:    validated.InstallBinaryURL,
		OpenAPIDiffJSON:     validated.OpenAPIDiffJSON,
		PerfMetricsJSON:     validated.PerfMetricsJSON,
		SampleResponseJSON:  validated.SampleResponseJSON,
		PreviewContainerID:  containerID,
		CreatedByMemberID:   member.ID,
	})
	if err != nil {
		return ReportPreviewArtifact503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return ReportPreviewArtifact201JSONResponse(toAPIPreviewArtifact(created)), nil
}

// ResolveArenaPreviewRoute resolves a preview slug into canonical preview host, URL, and current artifact status.
func (s *Server) ResolveArenaPreviewRoute(ctx context.Context, request ResolveArenaPreviewRouteRequestObject) (ResolveArenaPreviewRouteResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ResolveArenaPreviewRoute401JSONResponse(errBody), nil
		}
		return ResolveArenaPreviewRoute503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/arena", acl.ActionView, "preview_artifacts")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ResolveArenaPreviewRoute503JSONResponse(aclErr), nil
		}
		return ResolveArenaPreviewRoute403JSONResponse(aclErr), nil
	}

	cand, err := s.repo.GetArenaCandidateByPreviewSlug(ctx, teamID, strings.TrimSpace(request.Slug))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ResolveArenaPreviewRoute404JSONResponse{Code: NOTFOUND, Message: "preview route not found"}, nil
		}
		return ResolveArenaPreviewRoute503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	artifacts, err := s.repo.ListPreviewArtifactsByCandidate(ctx, teamID, cand.ID)
	if err != nil {
		return ResolveArenaPreviewRoute503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	resolvedStatus := PreviewArtifactStatusBuilding
	previewURL := ""
	var selected *store.PreviewArtifactRecord
	for i := range artifacts {
		if artifacts[i].ArtifactType == string(Web) {
			selected = &artifacts[i]
			break
		}
	}
	if selected == nil && len(artifacts) > 0 {
		selected = &artifacts[0]
	}
	if selected != nil {
		resolvedStatus = PreviewArtifactStatus(selected.Status)
		previewURL = selected.PreviewURL
	}
	if cand.Status == string(ArenaCandidateStatusEliminated) {
		resolvedStatus = PreviewArtifactStatusDestroyed
	}

	return ResolveArenaPreviewRoute200JSONResponse{
		CandidateId:   parseOpenAPIUUID(cand.ID),
		TopicId:       parseOpenAPIUUID(cand.TopicID),
		BranchName:    cand.BranchName,
		Slug:          cand.PreviewRouteSlug,
		CanonicalHost: preview.BuildPreviewCanonicalHost(s.domain, cand.PreviewRouteSlug),
		PreviewUrl:    previewURL,
		Status:        resolvedStatus,
	}, nil
}

// CreateArenaPinComment records a coordinate or API path pin comment on a candidate preview.
func (s *Server) CreateArenaPinComment(ctx context.Context, request CreateArenaPinCommentRequestObject) (CreateArenaPinCommentResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return CreateArenaPinComment401JSONResponse(errBody), nil
		}
		return CreateArenaPinComment503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/arena", acl.ActionWrite, "arena_compare_pins")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return CreateArenaPinComment503JSONResponse(aclErr), nil
		}
		return CreateArenaPinComment403JSONResponse(aclErr), nil
	}

	if request.Body == nil || strings.TrimSpace(request.Body.Body) == "" {
		return CreateArenaPinComment400JSONResponse{Code: INVALIDARGUMENT, Message: "pin comment body is required"}, nil
	}
	body := strings.TrimSpace(request.Body.Body)
	if len(body) > 2000 {
		return CreateArenaPinComment400JSONResponse{Code: INVALIDARGUMENT, Message: "pin comment body must not exceed 2000 characters"}, nil
	}

	xPct := 50.0
	if request.Body.XPct != nil {
		xPct = *request.Body.XPct
	}
	yPct := 50.0
	if request.Body.YPct != nil {
		yPct = *request.Body.YPct
	}
	if math.IsNaN(xPct) || math.IsNaN(yPct) || xPct < 0 || xPct > 100 || yPct < 0 || yPct > 100 {
		return CreateArenaPinComment400JSONResponse{Code: INVALIDARGUMENT, Message: "xPct and yPct must be between 0 and 100"}, nil
	}

	anchorPath := ""
	if request.Body.AnchorPath != nil {
		anchorPath = strings.TrimSpace(*request.Body.AnchorPath)
		if len(anchorPath) > 256 {
			return CreateArenaPinComment400JSONResponse{Code: INVALIDARGUMENT, Message: "anchorPath must not exceed 256 characters"}, nil
		}
	}

	cand, err := s.repo.GetArenaCandidate(ctx, teamID, request.CandidateId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return CreateArenaPinComment404JSONResponse{Code: NOTFOUND, Message: "candidate not found"}, nil
		}
		return CreateArenaPinComment503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if cand.Status == string(ArenaCandidateStatusEliminated) {
		return CreateArenaPinComment409JSONResponse{Code: CONFLICT, Message: "cannot add pin comment to an eliminated candidate"}, nil
	}

	artifactID := ""
	if request.Body.ArtifactId != nil {
		artifactID = request.Body.ArtifactId.String()
		arts, artErr := s.repo.ListPreviewArtifactsByCandidate(ctx, teamID, cand.ID)
		if artErr != nil {
			return CreateArenaPinComment503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		foundArt := false
		for _, a := range arts {
			if a.ID == artifactID {
				foundArt = true
				break
			}
		}
		if !foundArt {
			return CreateArenaPinComment400JSONResponse{Code: INVALIDARGUMENT, Message: "artifactId does not belong to candidate"}, nil
		}
	}

	created, err := s.repo.CreateArenaPinComment(ctx, store.CreateArenaPinParams{
		TeamID:         teamID,
		TopicID:        cand.TopicID,
		CandidateID:    cand.ID,
		AuthorMemberID: member.ID,
		ArtifactID:     artifactID,
		XPct:           xPct,
		YPct:           yPct,
		AnchorPath:     anchorPath,
		Body:           body,
	})
	if err != nil {
		return CreateArenaPinComment503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return CreateArenaPinComment201JSONResponse(toAPIArenaPinComment(created)), nil
}

// UpdateArenaPinComment updates a pin comment's resolution or text (author or Team Owner for body edits; any team member may resolve).
func (s *Server) UpdateArenaPinComment(ctx context.Context, request UpdateArenaPinCommentRequestObject) (UpdateArenaPinCommentResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return UpdateArenaPinComment401JSONResponse(errBody), nil
		}
		return UpdateArenaPinComment503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/arena", acl.ActionWrite, "arena_compare_pins")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return UpdateArenaPinComment503JSONResponse(aclErr), nil
		}
		return UpdateArenaPinComment403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return UpdateArenaPinComment400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	existing, err := s.repo.GetArenaPinComment(ctx, teamID, request.PinId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return UpdateArenaPinComment404JSONResponse{Code: NOTFOUND, Message: "pin comment not found"}, nil
		}
		return UpdateArenaPinComment503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	body := existing.Body
	if request.Body.Body != nil {
		if existing.AuthorMemberID != member.ID && !member.IsOwner {
			return UpdateArenaPinComment403JSONResponse{Code: ACLDENIED, Message: "only comment author or team owner may edit pin text"}, nil
		}
		trimmed := strings.TrimSpace(*request.Body.Body)
		if trimmed == "" || len(trimmed) > 2000 {
			return UpdateArenaPinComment400JSONResponse{Code: INVALIDARGUMENT, Message: "pin comment body must be 1..2000 characters"}, nil
		}
		body = trimmed
	}

	resolved := existing.Resolved
	if request.Body.Resolved != nil {
		resolved = *request.Body.Resolved
	}

	updated, err := s.repo.UpdateArenaPinComment(ctx, teamID, existing.ID, body, resolved)
	if err != nil {
		return UpdateArenaPinComment503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return UpdateArenaPinComment200JSONResponse(toAPIArenaPinComment(updated)), nil
}

// ToggleArenaVote idempotently sets or removes the caller's vote on a candidate branch.
func (s *Server) ToggleArenaVote(ctx context.Context, request ToggleArenaVoteRequestObject) (ToggleArenaVoteResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ToggleArenaVote401JSONResponse(errBody), nil
		}
		return ToggleArenaVote503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/arena", acl.ActionWrite, "arena_compare_pins")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ToggleArenaVote503JSONResponse(aclErr), nil
		}
		return ToggleArenaVote403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return ToggleArenaVote400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	cand, err := s.repo.GetArenaCandidate(ctx, teamID, request.CandidateId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ToggleArenaVote404JSONResponse{Code: NOTFOUND, Message: "candidate not found"}, nil
		}
		return ToggleArenaVote503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if cand.Status == string(ArenaCandidateStatusEliminated) {
		return ToggleArenaVote409JSONResponse{Code: CONFLICT, Message: "cannot vote on an eliminated candidate"}, nil
	}
	topic, err := s.repo.GetArenaTopic(ctx, teamID, cand.TopicID)
	if err != nil {
		return ToggleArenaVote503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if topic.Status != string(ArenaTopicStatusOpen) {
		return ToggleArenaVote409JSONResponse{Code: CONFLICT, Message: "cannot vote on a closed topic"}, nil
	}

	voteCount, err := s.repo.SetArenaVote(ctx, teamID, cand.TopicID, cand.ID, member.ID, request.Body.Voted)
	if err != nil {
		return ToggleArenaVote503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return ToggleArenaVote200JSONResponse{
		CandidateId: parseOpenAPIUUID(cand.ID),
		VoteCount:   voteCount,
		CallerVoted: request.Body.Voted,
	}, nil
}

// AdoptArenaCandidate merges the winning candidate branch into baseBranch and cleans up sibling previews and workspaces.
func (s *Server) AdoptArenaCandidate(ctx context.Context, request AdoptArenaCandidateRequestObject) (AdoptArenaCandidateResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return AdoptArenaCandidate401JSONResponse(errBody), nil
		}
		return AdoptArenaCandidate503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/arena/adopt", acl.ActionApprove, "arena_adopt_cleanup")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return AdoptArenaCandidate503JSONResponse(aclErr), nil
		}
		return AdoptArenaCandidate403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return AdoptArenaCandidate400JSONResponse{Code: INVALIDARGUMENT, Message: "candidateId is required"}, nil
	}

	cleanupWorkspaces := true
	if request.Body.CleanupWorkspaces != nil {
		cleanupWorkspaces = *request.Body.CleanupWorkspaces
	}
	commitTitle := ""
	if request.Body.CommitTitle != nil {
		commitTitle = strings.TrimSpace(*request.Body.CommitTitle)
		if len(commitTitle) > 200 {
			return AdoptArenaCandidate400JSONResponse{Code: INVALIDARGUMENT, Message: "commitTitle must not exceed 200 characters"}, nil
		}
	}

	topicID := request.TopicId.String()
	s.arenaMu.Lock()
	if s.adoptingTopics == nil {
		s.adoptingTopics = make(map[string]struct{})
	}
	if _, busy := s.adoptingTopics[topicID]; busy {
		s.arenaMu.Unlock()
		return AdoptArenaCandidate409JSONResponse{Code: CONFLICT, Message: "topic adoption already in progress"}, nil
	}
	s.adoptingTopics[topicID] = struct{}{}
	s.arenaMu.Unlock()

	released := false
	releaseTopicLock := func() {
		if released {
			return
		}
		released = true
		s.arenaMu.Lock()
		delete(s.adoptingTopics, topicID)
		s.arenaMu.Unlock()
	}
	defer releaseTopicLock()

	winnerID := request.Body.CandidateId.String()
	lease := s.arenaAdoptionLease
	if lease <= 0 {
		lease = 15 * time.Second
	}
	topic, winner, err := s.repo.BeginArenaAdoption(ctx, teamID, topicID, winnerID, lease)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return AdoptArenaCandidate404JSONResponse{Code: NOTFOUND, Message: "topic or candidate not found"}, nil
		}
		if errors.Is(err, store.ErrConflict) {
			return AdoptArenaCandidate409JSONResponse{Code: CONFLICT, Message: "topic is already adopting, adopted, or archived"}, nil
		}
		return AdoptArenaCandidate503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	abortAdoption := func() {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if abortErr := s.repo.AbortArenaAdoption(cleanupCtx, teamID, topic.ID, winner.ID); abortErr != nil {
			slog.WarnContext(cleanupCtx, "failed to abort arena adoption lock", "topic_id", topic.ID, "winner_id", winner.ID, "error", abortErr)
		}
	}

	dcoEnabled, capErr := s.repo.IsCapabilityEnabled(ctx, teamID, "dco_gate")
	if capErr != nil {
		abortAdoption()
		return AdoptArenaCandidate503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to verify dco_gate capability"}, nil
	}
	docCheckEnabled, docCapErr := s.repo.IsCapabilityEnabled(ctx, teamID, "doc_check")
	if docCapErr != nil {
		abortAdoption()
		return AdoptArenaCandidate503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to verify doc_check capability"}, nil
	}

	var mergeRes gitadapter.MergeBranchResult
	expectedHeadSHA := ""
	if topic.RepoID != "" {
		repoRec, repoErr := s.repo.GetGitRepository(ctx, teamID, topic.RepoID)
		if repoErr != nil {
			abortAdoption()
			return AdoptArenaCandidate503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to load topic repository"}, nil
		}
		token, decErr := s.decryptRepoToken(repoRec)
		if decErr != nil {
			abortAdoption()
			return AdoptArenaCandidate503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to decrypt repository access token"}, nil
		}
		adapterRepo := toAdapterRepo(repoRec)
		if dcoEnabled || docCheckEnabled {
			headSHA, headErr := s.gitAdapter.GetHeadCommitSHA(ctx, adapterRepo, token, winner.BranchName)
			if headErr != nil || strings.TrimSpace(headSHA) == "" {
				abortAdoption()
				slog.WarnContext(ctx, "arena adopt HEAD SHA lookup failed upstream", "topic_id", topic.ID, "winner_id", winner.ID, "error", headErr)
				return AdoptArenaCandidate503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "upstream git provider unavailable for pre-merge checks"}, nil
			}
			expectedHeadSHA = strings.TrimSpace(headSHA)
		}
		if dcoEnabled {
			commits, listErr := s.gitAdapter.ListBranchCommits(ctx, adapterRepo, token, topic.BaseBranch, expectedHeadSHA)
			if listErr != nil {
				abortAdoption()
				slog.WarnContext(ctx, "arena adopt DCO check failed upstream", "topic_id", topic.ID, "winner_id", winner.ID, "error", listErr)
				return AdoptArenaCandidate503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "upstream git provider unavailable for DCO check"}, nil
			}
			dcoInputs := make([]dco.CommitInfo, 0, len(commits))
			for _, c := range commits {
				dcoInputs = append(dcoInputs, dco.CommitInfo{
					SHA:         c.SHA,
					AuthorName:  c.AuthorName,
					AuthorEmail: c.AuthorEmail,
					Message:     c.Message,
					ParentCount: c.ParentCount,
				})
			}
			dcoRes := dco.CheckCommits(dcoInputs)
			unsignedJSON, _ := json.Marshal(dcoRes.UnsignedCommits)
			if _, recErr := s.repo.CreateDCOCheckResult(ctx, store.CreateDCOCheckResultParams{
				CommitSHA:           expectedHeadSHA,
				TeamID:              teamID,
				RepoID:              topic.RepoID,
				BranchName:          winner.BranchName,
				BaseBranch:          topic.BaseBranch,
				Passed:              dcoRes.Passed,
				TotalCommits:        int32(dcoRes.TotalCommits),
				UnsignedCommitsJSON: string(unsignedJSON),
			}); recErr != nil {
				abortAdoption()
				return AdoptArenaCandidate503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
			}
			if !dcoRes.Passed {
				abortAdoption()
				shas := make([]string, 0, len(dcoRes.UnsignedCommits))
				for _, u := range dcoRes.UnsignedCommits {
					if u.SHA != "" {
						shas = append(shas, u.SHA)
					}
				}
				return AdoptArenaCandidate409JSONResponse{
					Code:    DCOCHECKFAILED,
					Message: fmt.Sprintf("DCO sign-off missing on %d commit(s): %s", len(dcoRes.UnsignedCommits), strings.Join(shas, ", ")),
				}, nil
			}
		}
		if docCheckEnabled {
			if docCode, docMsg, docStatus := s.verifyAdoptDocCheckGate(ctx, teamID, topic.RepoID, winner.BranchName, topic.BaseBranch, expectedHeadSHA); docStatus != http.StatusOK {
				abortAdoption()
				if docStatus == http.StatusConflict {
					return AdoptArenaCandidate409JSONResponse{Code: docCode, Message: docMsg}, nil
				}
				return AdoptArenaCandidate503JSONResponse{Code: docCode, Message: docMsg}, nil
			}
		}
		merged, mergeErr := s.gitAdapter.MergeBranch(ctx, adapterRepo, token, topic.BaseBranch, winner.BranchName, expectedHeadSHA, commitTitle)
		if mergeErr != nil {
			if errors.Is(mergeErr, gitadapter.ErrMergeConflict) {
				abortAdoption()
				return AdoptArenaCandidate409JSONResponse{Code: CONFLICT, Message: "merge conflict between candidate branch and baseBranch"}, nil
			}
			// Keep topic locked in 'adopting' for winner.ID when remote merge outcome is uncertain.
			slog.WarnContext(ctx, "arena merge failed", "topic_id", topic.ID, "winner_id", winner.ID, "error", mergeErr)
			return AdoptArenaCandidate503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "upstream git merge unavailable"}, nil
		}
		mergeRes = merged
	} else if docCheckEnabled {
		if docCode, docMsg, docStatus := s.verifyAdoptDocCheckGate(ctx, teamID, "", winner.BranchName, topic.BaseBranch, ""); docStatus != http.StatusOK {
			abortAdoption()
			if docStatus == http.StatusConflict {
				return AdoptArenaCandidate409JSONResponse{Code: docCode, Message: docMsg}, nil
			}
			return AdoptArenaCandidate503JSONResponse{Code: docCode, Message: docMsg}, nil
		}
	}

	adoptRes, err := s.repo.AdoptArenaCandidate(ctx, store.AdoptArenaParams{
		TeamID:      teamID,
		TopicID:     topic.ID,
		CandidateID: winner.ID,
		PRURL:       mergeRes.PRURL,
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			return AdoptArenaCandidate409JSONResponse{Code: CONFLICT, Message: "topic is already adopted or archived"}, nil
		}
		if errors.Is(err, store.ErrNotFound) {
			return AdoptArenaCandidate404JSONResponse{Code: NOTFOUND, Message: "topic or candidate not found"}, nil
		}
		// Preserve durable 'adopting' lock for winner.ID on DB write failure so no second branch can merge.
		return AdoptArenaCandidate503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	releaseTopicLock()
	cleanupResults := s.cleanupEliminatedCandidates(ctx, teamID, adoptRes.AdoptedCandidate, adoptRes.EliminatedCandidates, cleanupWorkspaces)

	detail, dCode, dMsg, dStatus := s.loadArenaTopicDetail(ctx, teamID, topic.ID, member.ID)
	if dStatus != http.StatusOK {
		return AdoptArenaCandidate503JSONResponse{Code: dCode, Message: dMsg}, nil
	}

	return AdoptArenaCandidate200JSONResponse{
		Detail:         detail,
		MergeCommitSha: mergeRes.MergeCommitSHA,
		PrUrl:          mergeRes.PRURL,
		CleanupResults: cleanupResults,
	}, nil
}

func (s *Server) cleanupEliminatedCandidates(
	ctx context.Context,
	teamID string,
	winner store.ArenaCandidateRecord,
	eliminated []store.ArenaCandidateRecord,
	cleanupWorkspaces bool,
) []ArenaCleanupResult {
	results := make([]ArenaCleanupResult, 0, len(eliminated))
	destroyedContainers := make(map[string]bool)

	teamWorkspaces, wsListErr := s.repo.ListTeamWorkspaces(ctx, teamID)
	ownedByExtID := make(map[string]store.WorkspaceRecord, len(teamWorkspaces))
	protectedExtIDs := make(map[string]bool)
	if winCtrID := strings.TrimSpace(winner.PreviewContainerID); winCtrID != "" {
		protectedExtIDs[winCtrID] = true
	}
	for _, ws := range teamWorkspaces {
		extID := strings.TrimSpace(ws.ExternalWorkspaceID)
		if ws.TeamID == teamID && extID != "" {
			ownedByExtID[extID] = ws
			if winner.WorkspaceID != "" && ws.ID == winner.WorkspaceID {
				protectedExtIDs[extID] = true
			}
		}
	}

	for _, sib := range eliminated {
		var errs []string
		previewDestroyed := false
		workspaceSlept := false

		ctrID := strings.TrimSpace(sib.PreviewContainerID)
		if ctrID != "" {
			switch {
			case protectedExtIDs[ctrID]:
				slog.WarnContext(ctx, "skipped preview teardown for winner container", "team_id", teamID, "candidate_id", sib.ID, "container_id", ctrID)
			case destroyedContainers[ctrID]:
				previewDestroyed = true
			case wsListErr != nil:
				errs = append(errs, "preview container ownership verification unavailable")
			default:
				ws, ok := ownedByExtID[ctrID]
				if !ok || ws.TeamID != teamID || ws.MemberID != sib.MemberID {
					slog.WarnContext(ctx, "refused to destroy unowned preview container", "team_id", teamID, "candidate_id", sib.ID, "container_id", ctrID)
					errs = append(errs, "preview container ownership verification failed")
				} else if err := s.previewRuntime.DestroyPreview(ctx, ctrID); err != nil {
					slog.WarnContext(ctx, "destroy eliminated preview container failed", "candidate_id", sib.ID, "container_id", ctrID, "error", err)
					errs = append(errs, "preview container destroy failed")
				} else {
					destroyedContainers[ctrID] = true
					previewDestroyed = true
					if ws.ID != sib.WorkspaceID || !cleanupWorkspaces {
						s.markWorkspaceStoppedIfRunning(ctx, teamID, ws.ID)
					}
				}
			}
		}

		if cleanupWorkspaces && sib.WorkspaceID != "" && sib.WorkspaceID != winner.WorkspaceID {
			slept, wsErrMsg := s.sleepSiblingWorkspace(ctx, teamID, sib.WorkspaceID, destroyedContainers)
			workspaceSlept = slept
			if wsErrMsg != "" {
				errs = append(errs, wsErrMsg)
			}
		}

		cleanupStatus := ArenaCleanupStatusCleaned
		cleanupError := ""
		if len(errs) > 0 {
			cleanupStatus = ArenaCleanupStatusCleanupFailed
			cleanupError = strings.Join(errs, "; ")
		}

		if _, updErr := s.repo.UpdateArenaCandidateCleanup(ctx, teamID, sib.ID, string(cleanupStatus), cleanupError); updErr != nil {
			slog.WarnContext(ctx, "persist candidate cleanup status failed", "candidate_id", sib.ID, "error", updErr)
		}

		results = append(results, ArenaCleanupResult{
			CandidateId:      parseOpenAPIUUID(sib.ID),
			BranchName:       sib.BranchName,
			CleanupStatus:    cleanupStatus,
			CleanupError:     cleanupError,
			WorkspaceSlept:   workspaceSlept,
			PreviewDestroyed: previewDestroyed,
		})
	}
	return results
}

func (s *Server) markWorkspaceStoppedIfRunning(ctx context.Context, teamID, workspaceID string) {
	s.workspaceMu.Lock()
	defer s.workspaceMu.Unlock()

	ws, err := s.repo.GetPersonalWorkspace(ctx, teamID, workspaceID)
	if err != nil || ws.Status != string(WorkspaceStatusRunning) {
		return
	}
	if _, updErr := s.repo.UpdateWorkspaceState(ctx, store.UpdateWorkspaceStateParams{
		TeamID:                teamID,
		WorkspaceID:           ws.ID,
		Status:                string(WorkspaceStatusStopped),
		HarnessURL:            ws.HarnessURL,
		ExternalWorkspaceID:   ws.ExternalWorkspaceID,
		CredentialMountPolicy: ws.CredentialMountPolicy,
		DirectLoginAllowed:    ws.DirectLoginAllowed,
	}); updErr != nil {
		slog.WarnContext(ctx, "mark stopped workspace state failed", "workspace_id", ws.ID, "error", updErr)
	}
}

func (s *Server) sleepSiblingWorkspace(ctx context.Context, teamID, workspaceID string, alreadyStopped map[string]bool) (bool, string) {
	s.workspaceMu.Lock()
	defer s.workspaceMu.Unlock()

	ws, err := s.repo.GetPersonalWorkspace(ctx, teamID, workspaceID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return false, ""
		}
		return false, "workspace lookup failed"
	}
	if ws.Status != string(WorkspaceStatusRunning) {
		return false, ""
	}
	extID := strings.TrimSpace(ws.ExternalWorkspaceID)
	if extID != "" && !alreadyStopped[extID] {
		if err := s.workspaceAdapter.Sleep(ctx, extID); err != nil {
			return false, "workspace sleep failed"
		}
	}
	if _, err := s.repo.UpdateWorkspaceState(ctx, store.UpdateWorkspaceStateParams{
		TeamID:                teamID,
		WorkspaceID:           ws.ID,
		Status:                string(WorkspaceStatusSleeping),
		HarnessURL:            ws.HarnessURL,
		ExternalWorkspaceID:   ws.ExternalWorkspaceID,
		CredentialMountPolicy: ws.CredentialMountPolicy,
		DirectLoginAllowed:    ws.DirectLoginAllowed,
	}); err != nil {
		return false, "workspace state update failed"
	}
	return true, ""
}

func (s *Server) loadArenaTopicDetail(ctx context.Context, teamID, topicID, callerMemberID string) (ArenaTopicDetail, ErrorCode, string, int) {
	topic, err := s.repo.GetArenaTopic(ctx, teamID, topicID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ArenaTopicDetail{}, NOTFOUND, "topic not found", http.StatusNotFound
		}
		return ArenaTopicDetail{}, SOURCEUNAVAILABLE, "database unavailable", http.StatusServiceUnavailable
	}

	candidates, err := s.repo.ListArenaCandidatesByTopic(ctx, teamID, topicID)
	if err != nil {
		return ArenaTopicDetail{}, SOURCEUNAVAILABLE, "database unavailable", http.StatusServiceUnavailable
	}
	artifacts, err := s.repo.ListPreviewArtifactsByTopic(ctx, teamID, topicID)
	if err != nil {
		return ArenaTopicDetail{}, SOURCEUNAVAILABLE, "database unavailable", http.StatusServiceUnavailable
	}
	pins, err := s.repo.ListArenaPinCommentsByTopic(ctx, teamID, topicID)
	if err != nil {
		return ArenaTopicDetail{}, SOURCEUNAVAILABLE, "database unavailable", http.StatusServiceUnavailable
	}
	votes, err := s.repo.ListArenaVotesByTopic(ctx, teamID, topicID)
	if err != nil {
		return ArenaTopicDetail{}, SOURCEUNAVAILABLE, "database unavailable", http.StatusServiceUnavailable
	}

	artifactsByCand := make(map[string][]PreviewArtifact)
	for _, a := range artifacts {
		artifactsByCand[a.CandidateID] = append(artifactsByCand[a.CandidateID], toAPIPreviewArtifact(a))
	}
	voteCounts := make(map[string]int32)
	callerVoted := make(map[string]bool)
	for _, v := range votes {
		voteCounts[v.CandidateID]++
		if v.MemberID == callerMemberID {
			callerVoted[v.CandidateID] = true
		}
	}

	apiCandidates := make([]ArenaCandidate, 0, len(candidates))
	for _, c := range candidates {
		apiCandidates = append(apiCandidates, toAPIArenaCandidate(s.domain, c, artifactsByCand[c.ID], voteCounts[c.ID], callerVoted[c.ID]))
	}
	apiPins := make([]ArenaPinComment, 0, len(pins))
	for _, p := range pins {
		apiPins = append(apiPins, toAPIArenaPinComment(p))
	}

	return ArenaTopicDetail{
		Topic:      toAPIArenaTopicSummary(topic),
		Candidates: apiCandidates,
		Pins:       apiPins,
	}, "", "", http.StatusOK
}

func toAPIArenaTopicSummary(t store.ArenaTopicRecord) ArenaTopicSummary {
	return ArenaTopicSummary{
		Id:                 parseOpenAPIUUID(t.ID),
		TeamId:             parseOpenAPIUUID(t.TeamID),
		RepoId:             parseOptionalOpenAPIUUID(t.RepoID),
		TaskId:             parseOptionalOpenAPIUUID(t.TaskID),
		Title:              t.Title,
		Description:        t.Description,
		BaseBranch:         t.BaseBranch,
		BaseCommitSha:      t.BaseCommitSHA,
		Status:             ArenaTopicStatus(t.Status),
		AdoptedCandidateId: parseOptionalOpenAPIUUID(t.AdoptedCandidateID),
		CandidateCount:     t.CandidateCount,
		VoteCount:          t.VoteCount,
		CreatedByMemberId:  parseOpenAPIUUID(t.CreatedByMemberID),
		CreatedAt:          t.CreatedAt,
		UpdatedAt:          t.UpdatedAt,
	}
}

func decodeScreenshotsJSON(raw string) []string {
	var out []string
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	if out == nil {
		return []string{}
	}
	return out
}

func toAPIPreviewArtifact(a store.PreviewArtifactRecord) PreviewArtifact {
	return PreviewArtifact{
		Id:                  parseOpenAPIUUID(a.ID),
		TeamId:              parseOpenAPIUUID(a.TeamID),
		CandidateId:         parseOpenAPIUUID(a.CandidateID),
		ArtifactType:        PreviewArtifactType(a.ArtifactType),
		Status:              PreviewArtifactStatus(a.Status),
		PreviewUrl:          a.PreviewURL,
		ScreenshotUrl:       a.ScreenshotURL,
		CommitSha:           a.CommitSHA,
		Platform:            a.Platform,
		Screenshots:         decodeScreenshotsJSON(a.ScreenshotsJSON),
		PixelDiffHeatmapUrl: a.PixelDiffHeatmapURL,
		RecordingUrl:        a.RecordingURL,
		InstallBinaryUrl:    a.InstallBinaryURL,
		OpenapiDiffJson:     a.OpenAPIDiffJSON,
		PerfMetricsJson:     a.PerfMetricsJSON,
		SampleResponseJson:  a.SampleResponseJSON,
		CreatedByMemberId:   parseOpenAPIUUID(a.CreatedByMemberID),
		CreatedAt:           a.CreatedAt,
	}
}

func toAPIArenaCandidate(domain string, c store.ArenaCandidateRecord, artifacts []PreviewArtifact, voteCount int32, callerVoted bool) ArenaCandidate {
	if artifacts == nil {
		artifacts = []PreviewArtifact{}
	}
	return ArenaCandidate{
		Id:                   parseOpenAPIUUID(c.ID),
		TeamId:               parseOpenAPIUUID(c.TeamID),
		TopicId:              parseOpenAPIUUID(c.TopicID),
		MemberId:             parseOpenAPIUUID(c.MemberID),
		MemberDisplayName:    c.MemberDisplayName,
		BranchName:           c.BranchName,
		Label:                c.Label,
		WorkspaceId:          parseOptionalOpenAPIUUID(c.WorkspaceID),
		PreviewContainerId:   c.PreviewContainerID,
		PreviewRouteSlug:     c.PreviewRouteSlug,
		CanonicalPreviewHost: preview.BuildPreviewCanonicalHost(domain, c.PreviewRouteSlug),
		Status:               ArenaCandidateStatus(c.Status),
		CleanupStatus:        ArenaCleanupStatus(c.CleanupStatus),
		CleanupError:         c.CleanupError,
		VoteCount:            voteCount,
		CallerVoted:          callerVoted,
		Artifacts:            artifacts,
		CreatedAt:            c.CreatedAt,
		UpdatedAt:            c.UpdatedAt,
	}
}

func toAPIArenaPinComment(p store.ArenaPinCommentRecord) ArenaPinComment {
	return ArenaPinComment{
		Id:                parseOpenAPIUUID(p.ID),
		TeamId:            parseOpenAPIUUID(p.TeamID),
		TopicId:           parseOpenAPIUUID(p.TopicID),
		CandidateId:       parseOpenAPIUUID(p.CandidateID),
		AuthorMemberId:    parseOpenAPIUUID(p.AuthorMemberID),
		AuthorDisplayName: p.AuthorDisplayName,
		ArtifactId:        parseOptionalOpenAPIUUID(p.ArtifactID),
		XPct:              p.XPct,
		YPct:              p.YPct,
		AnchorPath:        p.AnchorPath,
		Body:              p.Body,
		Resolved:          p.Resolved,
		CreatedAt:         p.CreatedAt,
		UpdatedAt:         p.UpdatedAt,
	}
}

func (s *Server) verifyAdoptDocCheckGate(ctx context.Context, teamID, repoID, branchName, baseBranch, headSHA string) (ErrorCode, string, int) {
	rules, err := s.repo.ListDocCheckRules(ctx, teamID)
	if err != nil {
		return SOURCEUNAVAILABLE, "database unavailable", http.StatusServiceUnavailable
	}
	hasBlockingRule := false
	var latestBlockingRuleChange time.Time
	for _, r := range rules {
		if !r.Enabled || r.Enforcement != "block" {
			continue
		}
		if r.RepoID == "" || (repoID != "" && r.RepoID == repoID) {
			hasBlockingRule = true
			if r.UpdatedAt.After(latestBlockingRuleChange) {
				latestBlockingRuleChange = r.UpdatedAt
			}
			if r.CreatedAt.After(latestBlockingRuleChange) {
				latestBlockingRuleChange = r.CreatedAt
			}
		}
	}

	results, err := s.repo.ListDocCheckResults(ctx, store.ListDocCheckResultsParams{
		TeamID:     teamID,
		BranchName: branchName,
		RepoID:     repoID,
	})
	if err != nil {
		return SOURCEUNAVAILABLE, "database unavailable", http.StatusServiceUnavailable
	}

	var branchResults []store.DocCheckResultRecord
	var shaMatched []store.DocCheckResultRecord
	for _, res := range results {
		if res.BranchName != branchName {
			continue
		}
		if res.RepoID != repoID {
			continue
		}
		if hasBlockingRule && (!res.VerifiedDiff || res.BaseBranch != baseBranch) {
			continue
		}
		branchResults = append(branchResults, res)
		if headSHA != "" && res.CommitSHA == headSHA {
			shaMatched = append(shaMatched, res)
		}
	}

	if headSHA != "" {
		if len(shaMatched) > 0 {
			if shaMatched[0].Status == "failed" {
				return DOCCHECKFAILED, fmt.Sprintf("Doc Check failed on %s (%s): %s", branchName, headSHA, shaMatched[0].Summary), http.StatusConflict
			}
			if hasBlockingRule && shaMatched[0].Status != "passed" {
				return DOCCHECKFAILED, fmt.Sprintf("Doc Check must pass cleanly on %s (%s) while blocking rules are active (got %s)", branchName, headSHA, shaMatched[0].Status), http.StatusConflict
			}
			if hasBlockingRule && !latestBlockingRuleChange.IsZero() && latestBlockingRuleChange.After(shaMatched[0].CheckedAt) {
				return DOCCHECKFAILED, fmt.Sprintf("Doc Check blocking rules changed since last check on %s (%s); re-run Doc Check before merge", branchName, headSHA), http.StatusConflict
			}
			return "", "", http.StatusOK
		}
		if hasBlockingRule {
			return DOCCHECKFAILED, fmt.Sprintf("Doc Check with passing commit %s required before merge", headSHA), http.StatusConflict
		}
		if len(branchResults) > 0 && branchResults[0].Status == "failed" {
			return DOCCHECKFAILED, fmt.Sprintf("Doc Check failed on %s: %s", branchName, branchResults[0].Summary), http.StatusConflict
		}
		return "", "", http.StatusOK
	}

	if len(branchResults) > 0 {
		if branchResults[0].Status == "failed" {
			return DOCCHECKFAILED, fmt.Sprintf("Doc Check failed on %s: %s", branchName, branchResults[0].Summary), http.StatusConflict
		}
		if hasBlockingRule && branchResults[0].Status != "passed" {
			return DOCCHECKFAILED, fmt.Sprintf("Doc Check must pass cleanly on %s while blocking rules are active (got %s)", branchName, branchResults[0].Status), http.StatusConflict
		}
		if hasBlockingRule && !latestBlockingRuleChange.IsZero() && latestBlockingRuleChange.After(branchResults[0].CheckedAt) {
			return DOCCHECKFAILED, fmt.Sprintf("Doc Check blocking rules changed since last check on %s; re-run Doc Check before merge", branchName), http.StatusConflict
		}
		return "", "", http.StatusOK
	}
	if hasBlockingRule {
		return DOCCHECKFAILED, fmt.Sprintf("Doc Check required for branch %s before merge", branchName), http.StatusConflict
	}
	return "", "", http.StatusOK
}
