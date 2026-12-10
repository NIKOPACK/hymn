package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/dco"
	"github.com/hymn-dev/hymn/apps/server/internal/gitadapter"
	"github.com/hymn-dev/hymn/apps/server/internal/preview"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
)

const (
	maxPipelineYAMLBytes = 64 * 1024
	maxPipelineLogBytes  = 256 * 1024
	maxPipelineMetaBytes = 64 * 1024
)

func systemStageCapability(key string) (string, bool) {
	switch key {
	case "dco_check":
		return "dco_gate", true
	case "doc_check":
		return "doc_check", true
	case "trust_proof":
		return "trust_proof_card", true
	case "release_approval":
		return "release_gate_rollback", true
	default:
		return "", false
	}
}

func (s *Server) authorizeManualStage(ctx context.Context, teamID, userID string) (int, Error) {
	enabled, err := s.repo.IsCapabilityEnabled(ctx, teamID, "release_gate_rollback")
	if err != nil {
		return http.StatusServiceUnavailable, Error{Code: SOURCEUNAVAILABLE, Message: "unable to check release gate"}
	}
	if !enabled {
		return http.StatusOK, Error{}
	}
	_, status, errBody := s.authorizeTeamAction(ctx, teamID, userID, "/team/delivery", acl.ActionManage)
	return status, errBody
}

func (s *Server) defaultPipelineStagesForTeam(ctx context.Context, teamID string) ([]store.CreatePipelineStageParams, error) {
	stages := []store.CreatePipelineStageParams{
		{StageKey: "checkout", Label: "Checkout", Status: string(PipelineStatusPending)},
		{StageKey: "build_preview", Label: "Build Preview", Status: string(PipelineStatusPending)},
		{StageKey: "tests", Label: "Tests", Status: string(PipelineStatusPending)},
		{StageKey: "dco_check", Label: "DCO Check", Status: string(PipelineStatusPending)},
	}

	docEnabled, err := s.repo.IsCapabilityEnabled(ctx, teamID, "doc_check")
	if err != nil {
		return nil, err
	}
	if docEnabled {
		stages = append(stages, store.CreatePipelineStageParams{
			StageKey: "doc_check",
			Label:    "Doc Check",
			Status:   string(PipelineStatusPending),
		})
	}

	proofEnabled, err := s.repo.IsCapabilityEnabled(ctx, teamID, "trust_proof_card")
	if err != nil {
		return nil, err
	}
	if proofEnabled {
		stages = append(stages, store.CreatePipelineStageParams{
			StageKey: "trust_proof",
			Label:    "Trust Proof",
			Status:   string(PipelineStatusPending),
		})
	}

	releaseEnabled, err := s.repo.IsCapabilityEnabled(ctx, teamID, "release_gate_rollback")
	if err != nil {
		return nil, err
	}
	if releaseEnabled {
		stages = append(stages, store.CreatePipelineStageParams{
			StageKey: "release_approval",
			Label:    "Release Gate",
			Status:   string(PipelineStatusPending),
		})
	}

	stages = append(stages, store.CreatePipelineStageParams{
		StageKey: "ready",
		Label:    "Ready",
		Status:   string(PipelineStatusPending),
	})
	for idx := range stages {
		stages[idx].Position = int32(idx)
	}
	return stages, nil
}

// ListTeamPipelines lists visual pipeline runs for a team space.
func (s *Server) ListTeamPipelines(ctx context.Context, request ListTeamPipelinesRequestObject) (ListTeamPipelinesResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListTeamPipelines401JSONResponse(errBody), nil
		}
		return ListTeamPipelines503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/delivery", acl.ActionView, "pipeline_track")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListTeamPipelines503JSONResponse(aclErr), nil
		}
		return ListTeamPipelines403JSONResponse(aclErr), nil
	}

	runs, err := s.repo.ListPipelineRuns(ctx, teamID)
	if err != nil {
		return ListTeamPipelines503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	items := make([]PipelineRun, 0, len(runs))
	for _, r := range runs {
		items = append(items, toAPIPipelineRun(r))
	}
	return ListTeamPipelines200JSONResponse{Items: items}, nil
}

// CreatePipelineRun creates a visual pipeline run with default or custom ordered stages.
func (s *Server) CreatePipelineRun(ctx context.Context, request CreatePipelineRunRequestObject) (CreatePipelineRunResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return CreatePipelineRun401JSONResponse(errBody), nil
		}
		return CreatePipelineRun503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/delivery", acl.ActionWrite, "pipeline_track")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return CreatePipelineRun503JSONResponse(aclErr), nil
		}
		return CreatePipelineRun403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return CreatePipelineRun400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}
	branchName := strings.TrimSpace(request.Body.BranchName)
	if err := gitadapter.ValidateBranchName(branchName); err != nil {
		return CreatePipelineRun400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid branchName"}, nil
	}

	baseBranch := "main"
	if request.Body.BaseBranch != nil && strings.TrimSpace(*request.Body.BaseBranch) != "" {
		baseBranch = strings.TrimSpace(*request.Body.BaseBranch)
		if err := gitadapter.ValidateBranchName(baseBranch); err != nil {
			return CreatePipelineRun400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid baseBranch"}, nil
		}
	}

	repoID := ""
	if request.Body.RepoId != nil {
		repoID = request.Body.RepoId.String()
		repoRec, repoErr := s.repo.GetGitRepository(ctx, teamID, repoID)
		if repoErr != nil {
			if errors.Is(repoErr, store.ErrNotFound) {
				return CreatePipelineRun400JSONResponse{Code: INVALIDARGUMENT, Message: "repoId does not belong to this team"}, nil
			}
			return CreatePipelineRun503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		if request.Body.BaseBranch == nil && repoRec.DefaultBranch != "" {
			baseBranch = repoRec.DefaultBranch
		}
	}

	commitSHA := ""
	if request.Body.CommitSha != nil {
		commitSHA = strings.TrimSpace(*request.Body.CommitSha)
		if len(commitSHA) > 64 {
			return CreatePipelineRun400JSONResponse{Code: INVALIDARGUMENT, Message: "commitSha exceeds 64 characters"}, nil
		}
	}

	triggerSource := string(Manual)
	if request.Body.TriggerSource != nil {
		if !request.Body.TriggerSource.Valid() {
			return CreatePipelineRun400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid triggerSource"}, nil
		}
		triggerSource = string(*request.Body.TriggerSource)
	}

	rawConfigYAML := ""
	if request.Body.RawConfigYaml != nil {
		if len(*request.Body.RawConfigYaml) > maxPipelineYAMLBytes {
			return CreatePipelineRun400JSONResponse{Code: INVALIDARGUMENT, Message: "rawConfigYaml exceeds 64 KiB"}, nil
		}
		rawConfigYAML = *request.Body.RawConfigYaml
	}

	var stages []store.CreatePipelineStageParams
	if request.Body.Stages != nil && len(*request.Body.Stages) > 0 {
		if st, e := s.authorizeManualStage(ctx, teamID, user.ID); st != http.StatusOK {
			if st == http.StatusServiceUnavailable {
				return CreatePipelineRun503JSONResponse(e), nil
			}
			return CreatePipelineRun403JSONResponse(e), nil
		}
		if len(*request.Body.Stages) > 20 {
			return CreatePipelineRun400JSONResponse{Code: INVALIDARGUMENT, Message: "stages must not exceed 20 entries"}, nil
		}
		seen := make(map[string]bool, len(*request.Body.Stages))
		custom := make([]store.CreatePipelineStageParams, 0, len(*request.Body.Stages))
		for idx, st := range *request.Body.Stages {
			key := strings.TrimSpace(st.StageKey)
			label := strings.TrimSpace(st.Label)
			if key == "" || len(key) > 64 || label == "" || len(label) > 120 {
				return CreatePipelineRun400JSONResponse{Code: INVALIDARGUMENT, Message: "stageKey (1..64) and label (1..120) are required"}, nil
			}
			if seen[key] {
				return CreatePipelineRun400JSONResponse{Code: INVALIDARGUMENT, Message: "duplicate stageKey: " + key}, nil
			}
			seen[key] = true

			stStatus := string(PipelineStatusPending)
			if st.Status != nil {
				if !st.Status.Valid() {
					return CreatePipelineRun400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid stage status"}, nil
				}
				stStatus = string(*st.Status)
			}
			if capKey, isGate := systemStageCapability(key); isGate && stStatus != string(PipelineStatusPending) {
				gateEnabled, capErr := s.repo.IsCapabilityEnabled(ctx, teamID, capKey)
				if capErr != nil {
					return CreatePipelineRun503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "unable to verify gate capability"}, nil
				}
				if gateEnabled {
					return CreatePipelineRun400JSONResponse{Code: INVALIDARGUMENT, Message: "system-managed stages must start pending"}, nil
				}
			}
			summary := ""
			if st.Summary != nil {
				summary = strings.TrimSpace(*st.Summary)
				if len(summary) > 1000 {
					return CreatePipelineRun400JSONResponse{Code: INVALIDARGUMENT, Message: "stage summary exceeds 1000 characters"}, nil
				}
			}
			rawLog := ""
			if st.RawLog != nil {
				if len(*st.RawLog) > maxPipelineLogBytes {
					return CreatePipelineRun400JSONResponse{Code: INVALIDARGUMENT, Message: "stage rawLog exceeds 256 KiB"}, nil
				}
				rawLog = *st.RawLog
			}
			metaJSON := "{}"
			if st.MetadataJson != nil {
				cleanMeta, metaErr := preview.ValidateJSONPayload(*st.MetadataJson, maxPipelineMetaBytes)
				if metaErr != nil {
					return CreatePipelineRun400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid stage metadataJson"}, nil
				}
				metaJSON = cleanMeta
			}
			custom = append(custom, store.CreatePipelineStageParams{
				StageKey:     key,
				Label:        label,
				Position:     int32(idx),
				Status:       stStatus,
				Summary:      summary,
				RawLog:       rawLog,
				MetadataJSON: metaJSON,
			})
		}
		stages = custom
	} else {
		var defErr error
		stages, defErr = s.defaultPipelineStagesForTeam(ctx, teamID)
		if defErr != nil {
			return CreatePipelineRun503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to verify capabilities"}, nil
		}
	}

	created, err := s.repo.CreatePipelineRun(ctx, store.CreatePipelineRunParams{
		TeamID:              teamID,
		RepoID:              repoID,
		BranchName:          branchName,
		BaseBranch:          baseBranch,
		CommitSHA:           commitSHA,
		TriggerSource:       triggerSource,
		RawConfigYAML:       rawConfigYAML,
		TriggeredByMemberID: member.ID,
		Stages:              stages,
	})
	if err != nil {
		return CreatePipelineRun503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return CreatePipelineRun201JSONResponse(toAPIPipelineRun(created)), nil
}

// GetPipelineRun returns a single pipeline run and its ordered stages.
func (s *Server) GetPipelineRun(ctx context.Context, request GetPipelineRunRequestObject) (GetPipelineRunResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return GetPipelineRun401JSONResponse(errBody), nil
		}
		return GetPipelineRun503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/delivery", acl.ActionView, "pipeline_track")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return GetPipelineRun503JSONResponse(aclErr), nil
		}
		return GetPipelineRun403JSONResponse(aclErr), nil
	}

	run, err := s.repo.GetPipelineRun(ctx, teamID, request.RunId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return GetPipelineRun404JSONResponse{Code: NOTFOUND, Message: "pipeline run not found"}, nil
		}
		return GetPipelineRun503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return GetPipelineRun200JSONResponse(toAPIPipelineRun(run)), nil
}

// UpdatePipelineStage updates a pipeline stage and recomputes the parent pipeline run status.
func (s *Server) UpdatePipelineStage(ctx context.Context, request UpdatePipelineStageRequestObject) (UpdatePipelineStageResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return UpdatePipelineStage401JSONResponse(errBody), nil
		}
		return UpdatePipelineStage503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/delivery", acl.ActionWrite, "pipeline_track")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return UpdatePipelineStage503JSONResponse(aclErr), nil
		}
		return UpdatePipelineStage403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return UpdatePipelineStage400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}
	run, err := s.repo.GetPipelineRun(ctx, teamID, request.RunId.String())
	if errors.Is(err, store.ErrNotFound) {
		return UpdatePipelineStage404JSONResponse{Code: NOTFOUND, Message: "pipeline run not found"}, nil
	}
	if err != nil {
		return UpdatePipelineStage503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	for _, stage := range run.Stages {
		if stage.ID != request.StageId.String() {
			continue
		}
		if capKey, isGate := systemStageCapability(stage.StageKey); isGate {
			gateEnabled, capErr := s.repo.IsCapabilityEnabled(ctx, teamID, capKey)
			if capErr != nil {
				return UpdatePipelineStage503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "unable to verify gate capability"}, nil
			}
			if gateEnabled {
				return UpdatePipelineStage403JSONResponse{Code: ACLDENIED, Message: "this stage is updated by its dedicated gate"}, nil
			}
		}
	}
	if st, e := s.authorizeManualStage(ctx, teamID, user.ID); st != http.StatusOK {
		if st == http.StatusServiceUnavailable {
			return UpdatePipelineStage503JSONResponse(e), nil
		}
		return UpdatePipelineStage403JSONResponse(e), nil
	}

	params := store.UpdatePipelineStageParams{
		TeamID:  teamID,
		RunID:   request.RunId.String(),
		StageID: request.StageId.String(),
	}
	if request.Body.Status != nil {
		if !request.Body.Status.Valid() {
			return UpdatePipelineStage400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid stage status"}, nil
		}
		params.HasStatus = true
		params.Status = string(*request.Body.Status)
	}
	if request.Body.Summary != nil {
		summary := strings.TrimSpace(*request.Body.Summary)
		if len(summary) > 1000 {
			return UpdatePipelineStage400JSONResponse{Code: INVALIDARGUMENT, Message: "summary exceeds 1000 characters"}, nil
		}
		params.HasSummary = true
		params.Summary = summary
	}
	if request.Body.RawLog != nil {
		if len(*request.Body.RawLog) > maxPipelineLogBytes {
			return UpdatePipelineStage400JSONResponse{Code: INVALIDARGUMENT, Message: "rawLog exceeds 256 KiB"}, nil
		}
		params.HasRawLog = true
		params.RawLog = *request.Body.RawLog
	}
	if request.Body.MetadataJson != nil {
		cleanMeta, metaErr := preview.ValidateJSONPayload(*request.Body.MetadataJson, maxPipelineMetaBytes)
		if metaErr != nil {
			return UpdatePipelineStage400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid metadataJson"}, nil
		}
		params.HasMetadataJSON = true
		params.MetadataJSON = cleanMeta
	}

	updated, err := s.repo.UpdatePipelineStage(ctx, params)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return UpdatePipelineStage404JSONResponse{Code: NOTFOUND, Message: "pipeline run or stage not found"}, nil
		}
		return UpdatePipelineStage503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return UpdatePipelineStage200JSONResponse(toAPIPipelineRun(updated)), nil
}

// ListDCOChecks lists recent DCO commit sign-off check results for a team space.
func (s *Server) ListDCOChecks(ctx context.Context, request ListDCOChecksRequestObject) (ListDCOChecksResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListDCOChecks401JSONResponse(errBody), nil
		}
		return ListDCOChecks503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/delivery", acl.ActionView, "dco_gate")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListDCOChecks503JSONResponse(aclErr), nil
		}
		return ListDCOChecks403JSONResponse(aclErr), nil
	}

	records, err := s.repo.ListDCOCheckResults(ctx, teamID)
	if err != nil {
		return ListDCOChecks503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	items := make([]DCOCheckResult, 0, len(records))
	for _, rec := range records {
		items = append(items, toAPIDCOCheckResult(rec, nil))
	}
	return ListDCOChecks200JSONResponse{Items: items}, nil
}

// RunDCOCheck verifies Signed-off-by trailers on upstream branch commits or inline commits.
func (s *Server) RunDCOCheck(ctx context.Context, request RunDCOCheckRequestObject) (RunDCOCheckResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return RunDCOCheck401JSONResponse(errBody), nil
		}
		return RunDCOCheck503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/delivery", acl.ActionWrite, "dco_gate")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return RunDCOCheck503JSONResponse(aclErr), nil
		}
		return RunDCOCheck403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return RunDCOCheck400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	baseBranch := "main"
	if request.Body.BaseBranch != nil && strings.TrimSpace(*request.Body.BaseBranch) != "" {
		baseBranch = strings.TrimSpace(*request.Body.BaseBranch)
		if err := gitadapter.ValidateBranchName(baseBranch); err != nil {
			return RunDCOCheck400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid baseBranch"}, nil
		}
	}

	headBranch := ""
	if request.Body.HeadBranch != nil && strings.TrimSpace(*request.Body.HeadBranch) != "" {
		headBranch = strings.TrimSpace(*request.Body.HeadBranch)
		if err := gitadapter.ValidateBranchName(headBranch); err != nil {
			return RunDCOCheck400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid headBranch"}, nil
		}
	}

	runID := ""
	runRepoID := ""
	commitSHA := ""
	if request.Body.RunId != nil {
		runID = request.Body.RunId.String()
		runRec, runErr := s.repo.GetPipelineRun(ctx, teamID, runID)
		if runErr != nil {
			if errors.Is(runErr, store.ErrNotFound) {
				return RunDCOCheck404JSONResponse{Code: NOTFOUND, Message: "pipeline run not found"}, nil
			}
			return RunDCOCheck503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		if headBranch != "" && runRec.BranchName != "" && headBranch != runRec.BranchName {
			return RunDCOCheck400JSONResponse{Code: INVALIDARGUMENT, Message: "headBranch does not match pipeline run branch"}, nil
		}
		if request.Body.BaseBranch != nil && strings.TrimSpace(*request.Body.BaseBranch) != "" && runRec.BaseBranch != "" && baseBranch != runRec.BaseBranch {
			return RunDCOCheck400JSONResponse{Code: INVALIDARGUMENT, Message: "baseBranch does not match pipeline run baseBranch"}, nil
		}
		if request.Body.RepoId != nil && runRec.RepoID != "" && request.Body.RepoId.String() != runRec.RepoID {
			return RunDCOCheck400JSONResponse{Code: INVALIDARGUMENT, Message: "repoId does not match pipeline run repository"}, nil
		}
		if runRec.RepoID != "" && request.Body.Commits != nil {
			return RunDCOCheck400JSONResponse{Code: INVALIDARGUMENT, Message: "inline commits cannot override repository-backed pipeline run"}, nil
		}
		if runRec.BranchName != "" {
			headBranch = runRec.BranchName
		}
		if runRec.BaseBranch != "" {
			baseBranch = runRec.BaseBranch
		}
		runRepoID = runRec.RepoID
		commitSHA = runRec.CommitSHA
	}

	effectiveRepoID := ""
	if request.Body.RepoId != nil {
		effectiveRepoID = request.Body.RepoId.String()
	} else if request.Body.Commits == nil && runRepoID != "" {
		effectiveRepoID = runRepoID
	}

	repoID := ""
	var commits []dco.CommitInfo
	switch {
	case request.Body.Commits != nil:
		if len(*request.Body.Commits) == 0 {
			return RunDCOCheck400JSONResponse{Code: INVALIDARGUMENT, Message: "commits must not be empty"}, nil
		}
		if headBranch == "" {
			headBranch = "working-branch"
		}
		commits = make([]dco.CommitInfo, 0, len(*request.Body.Commits))
		for _, c := range *request.Body.Commits {
			sha := strings.TrimSpace(c.Sha)
			if sha == "" || len(sha) > 64 {
				return RunDCOCheck400JSONResponse{Code: INVALIDARGUMENT, Message: "each commit requires a valid sha"}, nil
			}
			authorName := ""
			if c.AuthorName != nil {
				authorName = strings.TrimSpace(*c.AuthorName)
			}
			authorEmail := ""
			if c.AuthorEmail != nil {
				authorEmail = strings.TrimSpace(*c.AuthorEmail)
			}
			parentCount := 1
			if c.ParentCount != nil && *c.ParentCount >= 0 {
				parentCount = int(*c.ParentCount)
			}
			commits = append(commits, dco.CommitInfo{
				SHA:         sha,
				AuthorName:  authorName,
				AuthorEmail: authorEmail,
				Message:     c.Message,
				ParentCount: parentCount,
			})
		}
	case effectiveRepoID != "":
		repoID = effectiveRepoID
		if headBranch == "" {
			return RunDCOCheck400JSONResponse{Code: INVALIDARGUMENT, Message: "headBranch is required when checking a repository"}, nil
		}
		repoRec, repoErr := s.repo.GetGitRepository(ctx, teamID, repoID)
		if repoErr != nil {
			if errors.Is(repoErr, store.ErrNotFound) {
				return RunDCOCheck400JSONResponse{Code: INVALIDARGUMENT, Message: "repoId does not belong to this team"}, nil
			}
			return RunDCOCheck503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		if request.Body.BaseBranch == nil && repoRec.DefaultBranch != "" {
			baseBranch = repoRec.DefaultBranch
		}
		token, decErr := s.decryptRepoToken(repoRec)
		if decErr != nil {
			return RunDCOCheck503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to decrypt repository access token"}, nil
		}
		if commitSHA == "" {
			commitSHA, repoErr = s.gitAdapter.GetHeadCommitSHA(ctx, toAdapterRepo(repoRec), token, headBranch)
			if repoErr != nil || commitSHA == "" {
				return RunDCOCheck503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "unable to resolve branch head"}, nil
			}
		}
		gitCommits, gitErr := s.gitAdapter.ListBranchCommits(ctx, toAdapterRepo(repoRec), token, baseBranch, commitSHA)
		if gitErr != nil {
			slog.WarnContext(ctx, "dco branch commit lookup failed", "team_id", teamID, "repo_id", repoRec.ID, "branch", headBranch, "error", gitErr)
			return RunDCOCheck503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "upstream git provider unavailable"}, nil
		}
		commits = make([]dco.CommitInfo, 0, len(gitCommits))
		for _, gc := range gitCommits {
			commits = append(commits, dco.CommitInfo{
				SHA:         gc.SHA,
				AuthorName:  gc.AuthorName,
				AuthorEmail: gc.AuthorEmail,
				Message:     gc.Message,
				ParentCount: gc.ParentCount,
			})
		}
	default:
		return RunDCOCheck400JSONResponse{Code: INVALIDARGUMENT, Message: "either repoId with headBranch or non-empty commits is required"}, nil
	}

	dcoRes := dco.CheckCommits(commits)
	remCmd, _ := dco.RemediationCommand(baseBranch)
	unsignedJSONBytes, _ := json.Marshal(dcoRes.UnsignedCommits)

	saved, err := s.repo.CreateDCOCheckResult(ctx, store.CreateDCOCheckResultParams{
		CommitSHA:           commitSHA,
		TeamID:              teamID,
		RepoID:              repoID,
		RunID:               runID,
		BranchName:          headBranch,
		BaseBranch:          baseBranch,
		Passed:              dcoRes.Passed,
		TotalCommits:        int32(dcoRes.TotalCommits),
		UnsignedCommitsJSON: string(unsignedJSONBytes),
	})
	if err != nil {
		return RunDCOCheck503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	var updatedRun *store.PipelineRunRecord
	if runID != "" {
		stStatus := string(PipelineStatusPassed)
		stSummary := fmt.Sprintf("All %d commit(s) carry Signed-off-by", dcoRes.TotalCommits)
		if !dcoRes.Passed {
			stStatus = string(PipelineStatusFailed)
			stSummary = fmt.Sprintf("%d of %d commit(s) missing Signed-off-by", len(dcoRes.UnsignedCommits), dcoRes.TotalCommits)
		}
		metaBytes, _ := json.Marshal(map[string]any{
			"passed":             dcoRes.Passed,
			"totalCommits":       dcoRes.TotalCommits,
			"signedCount":        dcoRes.SignedCount,
			"unsignedCommits":    dcoRes.UnsignedCommits,
			"remediationCommand": remCmd,
		})
		runRec, updErr := s.repo.UpdatePipelineStageByKey(ctx, store.UpdatePipelineStageByKeyParams{
			TeamID:       teamID,
			RunID:        runID,
			StageKey:     "dco_check",
			Status:       stStatus,
			Summary:      stSummary,
			RawLog:       stSummary,
			MetadataJSON: string(metaBytes),
		})
		if updErr == nil {
			updatedRun = &runRec
		} else if !errors.Is(updErr, store.ErrNotFound) {
			return RunDCOCheck503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	return RunDCOCheck200JSONResponse(toAPIDCOCheckResult(saved, updatedRun)), nil
}

// SignoffDCO prepares a shell-safe sign-off remediation command and optionally verifies workspace readiness.
func (s *Server) SignoffDCO(ctx context.Context, request SignoffDCORequestObject) (SignoffDCOResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return SignoffDCO401JSONResponse(errBody), nil
		}
		return SignoffDCO503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/delivery", acl.ActionWrite, "dco_gate")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return SignoffDCO503JSONResponse(aclErr), nil
		}
		return SignoffDCO403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return SignoffDCO400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}
	branchName := strings.TrimSpace(request.Body.BranchName)
	if err := gitadapter.ValidateBranchName(branchName); err != nil {
		return SignoffDCO400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid branchName"}, nil
	}

	baseBranch := "main"
	if request.Body.BaseBranch != nil && strings.TrimSpace(*request.Body.BaseBranch) != "" {
		baseBranch = strings.TrimSpace(*request.Body.BaseBranch)
		if err := gitadapter.ValidateBranchName(baseBranch); err != nil {
			return SignoffDCO400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid baseBranch"}, nil
		}
	}
	cmd, cmdErr := dco.RemediationCommand(baseBranch)
	if cmdErr != nil {
		return SignoffDCO400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid baseBranch"}, nil
	}

	dispatch := request.Body.DispatchToWorkspace != nil && *request.Body.DispatchToWorkspace
	workspaceID := ""
	if request.Body.WorkspaceId != nil {
		workspaceID = request.Body.WorkspaceId.String()
		ws, wsErr := s.repo.GetPersonalWorkspace(ctx, teamID, workspaceID)
		if wsErr != nil {
			if errors.Is(wsErr, store.ErrNotFound) {
				return SignoffDCO404JSONResponse{Code: NOTFOUND, Message: "workspace not found"}, nil
			}
			return SignoffDCO503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		if ws.MemberID != member.ID && !member.IsOwner {
			return SignoffDCO403JSONResponse{Code: ACLDENIED, Message: "only workspace owner or team owner may access this workspace"}, nil
		}
		if dispatch {
			if ws.Status != string(WorkspaceStatusRunning) || strings.TrimSpace(ws.ExternalWorkspaceID) == "" {
				return SignoffDCO503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "workspace must be running to dispatch sign-off"}, nil
			}
			if s.workspaceAdapter == nil {
				return SignoffDCO503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "workspace orchestrator unavailable"}, nil
			}
			if checker, ok := s.workspaceAdapter.(interface{ CheckAvailable(context.Context) error }); ok {
				if availErr := checker.CheckAvailable(ctx); availErr != nil {
					slog.WarnContext(ctx, "dco signoff workspace availability check failed", "workspace_id", ws.ID, "error", availErr)
					return SignoffDCO503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "workspace orchestrator unavailable"}, nil
				}
			}
			if _, touchErr := s.repo.TouchWorkspaceHeartbeat(ctx, teamID, ws.ID); touchErr != nil {
				return SignoffDCO503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
			}
		}
	} else if dispatch {
		return SignoffDCO400JSONResponse{Code: INVALIDARGUMENT, Message: "workspaceId is required when dispatchToWorkspace is true"}, nil
	}

	unsigned := []UnsignedCommit{}
	if request.Body.UnsignedCommits != nil {
		unsigned = *request.Body.UnsignedCommits
	}

	msg := "Run the DCO sign-off command in your local or workspace terminal, then re-run DCO Check."
	if dispatch {
		msg = "Workspace heartbeat and Coder backend verified; execute the sign-off command in your My Desk terminal and re-run DCO Check."
	}

	return SignoffDCOResponseObject(SignoffDCO200JSONResponse{
		BranchName:      branchName,
		BaseBranch:      baseBranch,
		WorkspaceId:     parseOptionalOpenAPIUUID(workspaceID),
		Command:         cmd,
		Dispatched:      dispatch,
		UnsignedCommits: unsigned,
		Message:         msg,
	}), nil
}

func toAPIPipelineStage(s store.PipelineStageRecord) PipelineStage {
	return PipelineStage{
		Id:           parseOpenAPIUUID(s.ID),
		RunId:        parseOpenAPIUUID(s.RunID),
		StageKey:     s.StageKey,
		Label:        s.Label,
		Position:     s.Position,
		Status:       PipelineStatus(s.Status),
		Summary:      s.Summary,
		RawLog:       s.RawLog,
		MetadataJson: s.MetadataJSON,
		UpdatedAt:    s.UpdatedAt,
	}
}

func toAPIPipelineRun(r store.PipelineRunRecord) PipelineRun {
	stages := make([]PipelineStage, 0, len(r.Stages))
	for _, st := range r.Stages {
		stages = append(stages, toAPIPipelineStage(st))
	}
	return PipelineRun{
		Id:                  parseOpenAPIUUID(r.ID),
		TeamId:              parseOpenAPIUUID(r.TeamID),
		RepoId:              parseOptionalOpenAPIUUID(r.RepoID),
		BranchName:          r.BranchName,
		BaseBranch:          r.BaseBranch,
		CommitSha:           r.CommitSHA,
		Status:              PipelineStatus(r.Status),
		TriggerSource:       PipelineTriggerSource(r.TriggerSource),
		RawConfigYaml:       r.RawConfigYAML,
		TriggeredByMemberId: parseOptionalOpenAPIUUID(r.TriggeredByMemberID),
		Stages:              stages,
		CreatedAt:           r.CreatedAt,
		UpdatedAt:           r.UpdatedAt,
	}
}

func toAPIDCOCheckResult(rec store.DCOCheckResultRecord, run *store.PipelineRunRecord) DCOCheckResult {
	var unsigned []dco.UnsignedCommit
	if strings.TrimSpace(rec.UnsignedCommitsJSON) != "" {
		_ = json.Unmarshal([]byte(rec.UnsignedCommitsJSON), &unsigned)
	}
	apiUnsigned := make([]UnsignedCommit, 0, len(unsigned))
	for _, u := range unsigned {
		apiUnsigned = append(apiUnsigned, UnsignedCommit{
			Sha:         u.SHA,
			AuthorName:  u.AuthorName,
			AuthorEmail: u.AuthorEmail,
			Subject:     u.Subject,
		})
	}
	signedCount := rec.TotalCommits - int32(len(apiUnsigned))
	if signedCount < 0 {
		signedCount = 0
	}
	remCmd, err := dco.RemediationCommand(rec.BaseBranch)
	if err != nil {
		remCmd = "git rebase --signoff main && git push --force-with-lease"
	}
	var apiRun *PipelineRun
	if run != nil {
		converted := toAPIPipelineRun(*run)
		apiRun = &converted
	}
	return DCOCheckResult{
		Id:                 parseOpenAPIUUID(rec.ID),
		TeamId:             parseOpenAPIUUID(rec.TeamID),
		RepoId:             parseOptionalOpenAPIUUID(rec.RepoID),
		RunId:              parseOptionalOpenAPIUUID(rec.RunID),
		BranchName:         rec.BranchName,
		BaseBranch:         rec.BaseBranch,
		Passed:             rec.Passed,
		TotalCommits:       rec.TotalCommits,
		SignedCount:        signedCount,
		UnsignedCommits:    apiUnsigned,
		RemediationCommand: remCmd,
		CheckedAt:          rec.CheckedAt,
		PipelineRun:        apiRun,
	}
}
