package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/filelane"
	"github.com/hymn-dev/hymn/apps/server/internal/gitadapter"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
	"github.com/hymn-dev/hymn/apps/server/internal/teambot"
	"github.com/hymn-dev/hymn/apps/server/internal/workspace"
)

func monthStartUTC(now time.Time) time.Time {
	u := now.UTC()
	return time.Date(u.Year(), u.Month(), 1, 0, 0, 0, 0, time.UTC)
}

func extractSafeEgressHost(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Hostname() == "" {
		return ""
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if _, err := teambot.BuildAndValidateEgressAllowlist(nil, host, ""); err != nil {
		return ""
	}
	return host
}

func (s *Server) teamDefaultEgressHosts(ctx context.Context, teamID string) (string, string) {
	gitHost := ""
	if repos, err := s.repo.ListTeamRepos(ctx, teamID); err == nil {
		for _, r := range repos {
			if h := extractSafeEgressHost(r.RemoteURL); h != "" {
				gitHost = h
				break
			}
		}
	}
	gatewayHost := ""
	if authCfg, err := s.repo.GetTeamModelAuth(ctx, teamID); err == nil {
		gatewayHost = extractSafeEgressHost(authCfg.GatewayBaseURL)
	}
	return gitHost, gatewayHost
}

func toAPITeamBotProfile(rec store.TeamBotProfileRecord) TeamBotProfile {
	allow := rec.EgressAllowlist
	if allow == nil {
		allow = []string{}
	}
	return TeamBotProfile{
		MemberId:            parseOpenAPIUUID(rec.MemberID),
		TeamId:              parseOpenAPIUUID(rec.TeamID),
		DisplayName:         rec.DisplayName,
		Slug:                rec.Slug,
		HarnessType:         BotHarnessType(rec.HarnessType),
		ModelId:             rec.ModelID,
		Status:              TeamBotStatus(rec.Status),
		MonthlyBudgetCents:  rec.MonthlyBudgetCents,
		EgressAllowlist:     allow,
		RulesReadonlyLocked: rec.RulesReadonlyLocked,
		MaxConcurrentJobs:   rec.MaxConcurrentJobs,
		RunningJobCount:     rec.RunningJobCount,
		QueuedJobCount:      rec.QueuedJobCount,
		MonthSpendCents:     rec.MonthSpendCents,
		CreatedByMemberId:   parseOptionalOpenAPIUUID(rec.CreatedByMemberID),
		CreatedAt:           rec.CreatedAt,
		UpdatedAt:           rec.UpdatedAt,
	}
}

func toAPIAsyncAgentJob(rec store.AsyncAgentJobRecord, slot *teambot.ScheduledSlot) AsyncAgentJob {
	targetPaths := rec.TargetPaths
	if targetPaths == nil {
		targetPaths = []string{}
	}
	touchedPaths := rec.TouchedPaths
	if touchedPaths == nil {
		touchedPaths = []string{}
	}
	queuePos := rec.QueuePosition
	blockedReason := rec.BlockedReason
	if slot != nil {
		queuePos = slot.QueuePosition
		blockedReason = slot.BlockedReason
	}
	return AsyncAgentJob{
		Id:                   parseOpenAPIUUID(rec.ID),
		TeamId:               parseOpenAPIUUID(rec.TeamID),
		BotMemberId:          parseOpenAPIUUID(rec.BotMemberID),
		BotDisplayName:       rec.BotDisplayName,
		BotSlug:              rec.BotSlug,
		SponsorMemberId:      parseOpenAPIUUID(rec.SponsorMemberID),
		SponsorDisplayName:   rec.SponsorDisplayName,
		TaskId:               parseOptionalOpenAPIUUID(rec.TaskID),
		BugId:                parseOptionalOpenAPIUUID(rec.BugID),
		RepoId:               parseOptionalOpenAPIUUID(rec.RepoID),
		Title:                rec.Title,
		Instructions:         rec.Instructions,
		BaseBranch:           rec.BaseBranch,
		WorkingBranch:        rec.WorkingBranch,
		Priority:             AsyncAgentJobPriority(rec.Priority),
		QueuePosition:        queuePos,
		BlockedReason:        blockedReason,
		DependsOnJobId:       parseOptionalOpenAPIUUID(rec.DependsOnJobID),
		Status:               AsyncAgentJobStatus(rec.Status),
		StatusDetail:         rec.StatusDetail,
		PrNumber:             rec.PRNumber,
		PrUrl:                rec.PRURL,
		PrCommitSha:          rec.PRCommitSHA,
		SnapshotId:           parseOptionalOpenAPIUUID(rec.SnapshotID),
		FileLaneClaimId:      parseOptionalOpenAPIUUID(rec.FileLaneClaimID),
		TargetPaths:          targetPaths,
		TouchedPaths:         touchedPaths,
		RuleViolationBlocked: rec.RuleViolationBlocked,
		EgressPolicyApplied:  rec.EgressPolicyApplied,
		StartedAt:            rec.StartedAt,
		FinishedAt:           rec.FinishedAt,
		CancelledByMemberId:  parseOptionalOpenAPIUUID(rec.CancelledByMemberID),
		CreatedAt:            rec.CreatedAt,
		UpdatedAt:            rec.UpdatedAt,
	}
}

func toAPIRuleProposal(rec store.RuleProposalRecord) RuleProposal {
	return RuleProposal{
		Id:                parseOpenAPIUUID(rec.ID),
		TeamId:            parseOpenAPIUUID(rec.TeamID),
		BotMemberId:       parseOptionalOpenAPIUUID(rec.BotMemberID),
		BotDisplayName:    rec.BotDisplayName,
		JobId:             parseOptionalOpenAPIUUID(rec.JobID),
		TargetFile:        rec.TargetFile,
		Summary:           rec.Summary,
		DiffSnippet:       rec.DiffSnippet,
		Rationale:         rec.Rationale,
		Status:            RuleProposalStatus(rec.Status),
		DecidedByMemberId: parseOptionalOpenAPIUUID(rec.DecidedByMemberID),
		DecidedByName:     rec.DecidedByName,
		DecisionNote:      rec.DecisionNote,
		DecidedAt:         rec.DecidedAt,
		CreatedAt:         rec.CreatedAt,
		UpdatedAt:         rec.UpdatedAt,
	}
}

func (s *Server) computeTeamBotSchedule(ctx context.Context, teamID string, persist bool) (map[string]teambot.ScheduledSlot, error) {
	allJobs, err := s.repo.ListAsyncAgentJobs(ctx, store.ListAsyncAgentJobsParams{TeamID: teamID})
	if err != nil {
		return nil, err
	}

	activeJobClaimIDs := make(map[string]struct{})
	schedulable := make([]teambot.SchedulableJob, 0, len(allJobs))
	for _, j := range allJobs {
		if j.FileLaneClaimID != "" && (j.Status == "running" || j.Status == "validating_pr") {
			activeJobClaimIDs[j.FileLaneClaimID] = struct{}{}
		}
		schedulable = append(schedulable, teambot.SchedulableJob{
			ID:             j.ID,
			Status:         j.Status,
			Priority:       j.Priority,
			DependsOnJobID: j.DependsOnJobID,
			TargetPaths:    j.TargetPaths,
			CreatedAt:      j.CreatedAt,
		})
	}

	var externalLanePaths []string
	laneEnabled, laneErr := s.repo.IsCapabilityEnabled(ctx, teamID, "file_lane_guard")
	if laneErr != nil {
		return nil, laneErr
	}
	if laneEnabled {
		claims, claimsErr := s.repo.ListActiveFileLaneClaims(ctx, teamID, "", s.now().UTC())
		if claimsErr != nil {
			return nil, claimsErr
		}
		for _, c := range claims {
			if _, isBotJobClaim := activeJobClaimIDs[c.ID]; isBotJobClaim {
				continue
			}
			externalLanePaths = append(externalLanePaths, c.Paths...)
		}
	}

	slots := teambot.ComputeQueueSchedule(schedulable, externalLanePaths)
	slotByID := make(map[string]teambot.ScheduledSlot, len(slots))
	posMap := make(map[string]int32, len(slots))
	for _, sl := range slots {
		slotByID[sl.JobID] = sl
		posMap[sl.JobID] = sl.QueuePosition
	}
	if persist && len(posMap) > 0 {
		if err := s.repo.UpdateAsyncAgentJobQueuePositions(ctx, teamID, posMap); err != nil {
			return nil, err
		}
	}
	return slotByID, nil
}

// ListTeamBots returns all shared team bot profiles with live job counts and monthly spend.
func (s *Server) ListTeamBots(ctx context.Context, request ListTeamBotsRequestObject) (ListTeamBotsResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListTeamBots401JSONResponse(errBody), nil
		}
		return ListTeamBots503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team", acl.ActionView, "team_bots")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListTeamBots503JSONResponse(aclErr), nil
		}
		return ListTeamBots403JSONResponse(aclErr), nil
	}

	bots, err := s.repo.ListTeamBotProfiles(ctx, teamID, monthStartUTC(s.now()))
	if err != nil {
		return ListTeamBots503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	items := make([]TeamBotProfile, 0, len(bots))
	for _, b := range bots {
		items = append(items, toAPITeamBotProfile(b))
	}
	return ListTeamBots200JSONResponse{Items: items}, nil
}

// CreateTeamBot creates a shared team bot member, profile, and optional role bindings.
func (s *Server) CreateTeamBot(ctx context.Context, request CreateTeamBotRequestObject) (CreateTeamBotResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return CreateTeamBot401JSONResponse(errBody), nil
		}
		return CreateTeamBot503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/governance", acl.ActionManage, "team_bots")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return CreateTeamBot503JSONResponse(aclErr), nil
		}
		return CreateTeamBot403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return CreateTeamBot400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	displayName := strings.TrimSpace(request.Body.DisplayName)
	if len(displayName) == 0 || len(displayName) > 60 {
		return CreateTeamBot400JSONResponse{Code: INVALIDARGUMENT, Message: "displayName must be between 1 and 60 characters"}, nil
	}

	slug, slugErr := teambot.ValidateSlug(request.Body.Slug)
	if slugErr != nil {
		return CreateTeamBot400JSONResponse{Code: INVALIDARGUMENT, Message: "slug must match ^[a-z0-9][a-z0-9-]{1,39}$"}, nil
	}

	harnessType := string(BotHarnessTypeClaudeCode)
	if request.Body.HarnessType != nil {
		if !request.Body.HarnessType.Valid() {
			return CreateTeamBot400JSONResponse{Code: INVALIDARGUMENT, Message: "harnessType must be claude_code, codex, or openhands"}, nil
		}
		harnessType = string(*request.Body.HarnessType)
	}

	modelID := ""
	if request.Body.ModelId != nil {
		modelID = strings.TrimSpace(*request.Body.ModelId)
		if len(modelID) > 120 {
			return CreateTeamBot400JSONResponse{Code: INVALIDARGUMENT, Message: "modelId must not exceed 120 characters"}, nil
		}
	}

	budgetCents := int32(0)
	if request.Body.MonthlyBudgetCents != nil {
		if *request.Body.MonthlyBudgetCents < 0 {
			return CreateTeamBot400JSONResponse{Code: INVALIDARGUMENT, Message: "monthlyBudgetCents must be >= 0"}, nil
		}
		budgetCents = *request.Body.MonthlyBudgetCents
	}

	maxConcurrent := int32(1)
	if request.Body.MaxConcurrentJobs != nil {
		if *request.Body.MaxConcurrentJobs < 1 || *request.Body.MaxConcurrentJobs > 4 {
			return CreateTeamBot400JSONResponse{Code: INVALIDARGUMENT, Message: "maxConcurrentJobs must be between 1 and 4"}, nil
		}
		maxConcurrent = *request.Body.MaxConcurrentJobs
	}

	rulesLocked := true
	if request.Body.RulesReadonlyLocked != nil {
		rulesLocked = *request.Body.RulesReadonlyLocked
	}

	var customHosts []string
	if request.Body.EgressAllowlist != nil {
		customHosts = *request.Body.EgressAllowlist
	}
	gitHost, gatewayHost := s.teamDefaultEgressHosts(ctx, teamID)
	allowlist, allowErr := teambot.BuildAndValidateEgressAllowlist(customHosts, gitHost, gatewayHost)
	if allowErr != nil {
		return CreateTeamBot400JSONResponse{Code: INVALIDARGUMENT, Message: allowErr.Error()}, nil
	}

	var roleIDs []string
	if request.Body.RoleIds != nil {
		roleIDs = make([]string, 0, len(*request.Body.RoleIds))
		for _, rid := range *request.Body.RoleIds {
			roleIDs = append(roleIDs, rid.String())
		}
	}

	created, err := s.repo.CreateTeamBot(ctx, store.CreateTeamBotParams{
		TeamID:              teamID,
		DisplayName:         displayName,
		Slug:                slug,
		HarnessType:         harnessType,
		ModelID:             modelID,
		MonthlyBudgetCents:  budgetCents,
		EgressAllowlist:     allowlist,
		RulesReadonlyLocked: rulesLocked,
		MaxConcurrentJobs:   maxConcurrent,
		RoleIDs:             roleIDs,
		CreatedByMemberID:   member.ID,
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrInvalidInput):
			return CreateTeamBot400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid roleIds or bot parameters"}, nil
		case errors.Is(err, store.ErrBotOwnerForbidden):
			return CreateTeamBot403JSONResponse{Code: ACLDENIED, Message: "bot members cannot be assigned Admin or Team Owner roles"}, nil
		case errors.Is(err, store.ErrConflict):
			return CreateTeamBot409JSONResponse{Code: CONFLICT, Message: "bot slug already exists in team"}, nil
		default:
			return CreateTeamBot503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	s.aclEngine.InvalidateTeam(teamID)
	return CreateTeamBot201JSONResponse(toAPITeamBotProfile(created)), nil
}

// UpdateTeamBot updates mutable bot profile fields and pause/resume status.
func (s *Server) UpdateTeamBot(ctx context.Context, request UpdateTeamBotRequestObject) (UpdateTeamBotResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return UpdateTeamBot401JSONResponse(errBody), nil
		}
		return UpdateTeamBot503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/governance", acl.ActionManage, "team_bots")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return UpdateTeamBot503JSONResponse(aclErr), nil
		}
		return UpdateTeamBot403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return UpdateTeamBot400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	s.botMu.Lock()
	defer s.botMu.Unlock()

	monthStart := monthStartUTC(s.now())
	existing, err := s.repo.GetTeamBotProfile(ctx, teamID, request.BotMemberId.String(), monthStart)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return UpdateTeamBot404JSONResponse{Code: NOTFOUND, Message: "team bot not found"}, nil
		}
		return UpdateTeamBot503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	displayName := existing.DisplayName
	if request.Body.DisplayName != nil {
		trimmed := strings.TrimSpace(*request.Body.DisplayName)
		if len(trimmed) == 0 || len(trimmed) > 60 {
			return UpdateTeamBot400JSONResponse{Code: INVALIDARGUMENT, Message: "displayName must be between 1 and 60 characters"}, nil
		}
		displayName = trimmed
	}

	harnessType := existing.HarnessType
	if request.Body.HarnessType != nil {
		if !request.Body.HarnessType.Valid() {
			return UpdateTeamBot400JSONResponse{Code: INVALIDARGUMENT, Message: "harnessType must be claude_code, codex, or openhands"}, nil
		}
		harnessType = string(*request.Body.HarnessType)
	}

	modelID := existing.ModelID
	if request.Body.ModelId != nil {
		trimmed := strings.TrimSpace(*request.Body.ModelId)
		if len(trimmed) > 120 {
			return UpdateTeamBot400JSONResponse{Code: INVALIDARGUMENT, Message: "modelId must not exceed 120 characters"}, nil
		}
		modelID = trimmed
	}

	nextStatus := existing.Status
	if request.Body.Status != nil {
		if !request.Body.Status.Valid() {
			return UpdateTeamBot400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid bot status"}, nil
		}
		if *request.Body.Status == TeamBotStatusRunning {
			return UpdateTeamBot400JSONResponse{Code: INVALIDARGUMENT, Message: "bot status cannot be manually set to running"}, nil
		}
		nextStatus = string(*request.Body.Status)
	}

	budgetCents := existing.MonthlyBudgetCents
	if request.Body.MonthlyBudgetCents != nil {
		if *request.Body.MonthlyBudgetCents < 0 {
			return UpdateTeamBot400JSONResponse{Code: INVALIDARGUMENT, Message: "monthlyBudgetCents must be >= 0"}, nil
		}
		budgetCents = *request.Body.MonthlyBudgetCents
	}

	maxConcurrent := existing.MaxConcurrentJobs
	if request.Body.MaxConcurrentJobs != nil {
		if *request.Body.MaxConcurrentJobs < 1 || *request.Body.MaxConcurrentJobs > 4 {
			return UpdateTeamBot400JSONResponse{Code: INVALIDARGUMENT, Message: "maxConcurrentJobs must be between 1 and 4"}, nil
		}
		maxConcurrent = *request.Body.MaxConcurrentJobs
	}

	rulesLocked := existing.RulesReadonlyLocked
	if request.Body.RulesReadonlyLocked != nil {
		rulesLocked = *request.Body.RulesReadonlyLocked
	}

	allowlist := existing.EgressAllowlist
	if request.Body.EgressAllowlist != nil {
		gitHost, gatewayHost := s.teamDefaultEgressHosts(ctx, teamID)
		validated, allowErr := teambot.BuildAndValidateEgressAllowlist(*request.Body.EgressAllowlist, gitHost, gatewayHost)
		if allowErr != nil {
			return UpdateTeamBot400JSONResponse{Code: INVALIDARGUMENT, Message: allowErr.Error()}, nil
		}
		allowlist = validated
	}

	updated, err := s.repo.UpdateTeamBot(ctx, store.UpdateTeamBotParams{
		TeamID:              teamID,
		BotMemberID:         existing.MemberID,
		DisplayName:         displayName,
		HarnessType:         harnessType,
		ModelID:             modelID,
		Status:              nextStatus,
		MonthlyBudgetCents:  budgetCents,
		EgressAllowlist:     allowlist,
		RulesReadonlyLocked: rulesLocked,
		MaxConcurrentJobs:   maxConcurrent,
	}, monthStart)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			return UpdateTeamBot404JSONResponse{Code: NOTFOUND, Message: "team bot not found"}, nil
		case errors.Is(err, store.ErrConflict):
			return UpdateTeamBot409JSONResponse{Code: CONFLICT, Message: "bot update conflicted"}, nil
		default:
			return UpdateTeamBot503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	return UpdateTeamBot200JSONResponse(toAPITeamBotProfile(updated)), nil
}

// DeleteTeamBot deletes a shared bot member when no active jobs are running or validating.
func (s *Server) DeleteTeamBot(ctx context.Context, request DeleteTeamBotRequestObject) (DeleteTeamBotResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return DeleteTeamBot401JSONResponse(errBody), nil
		}
		return DeleteTeamBot503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/governance", acl.ActionManage, "team_bots")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return DeleteTeamBot503JSONResponse(aclErr), nil
		}
		return DeleteTeamBot403JSONResponse(aclErr), nil
	}

	s.botMu.Lock()
	defer s.botMu.Unlock()

	err := s.repo.DeleteTeamBot(ctx, teamID, request.BotMemberId.String())
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			return DeleteTeamBot404JSONResponse{Code: NOTFOUND, Message: "team bot not found"}, nil
		case errors.Is(err, store.ErrConflict):
			return DeleteTeamBot409JSONResponse{Code: CONFLICT, Message: "cannot delete bot while running, validating, or dependency-referenced jobs exist"}, nil
		default:
			return DeleteTeamBot503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	s.aclEngine.InvalidateTeam(teamID)
	return DeleteTeamBot204Response{}, nil
}

// ListBotJobs returns async bot jobs with computed deterministic queue positions and blocked reasons.
func (s *Server) ListBotJobs(ctx context.Context, request ListBotJobsRequestObject) (ListBotJobsResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListBotJobs401JSONResponse(errBody), nil
		}
		return ListBotJobs503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionView, "team_bots")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListBotJobs503JSONResponse(aclErr), nil
		}
		return ListBotJobs403JSONResponse(aclErr), nil
	}

	botFilter := ""
	if request.Params.BotMemberId != nil {
		botFilter = request.Params.BotMemberId.String()
	}
	statusFilter := ""
	if request.Params.Status != nil {
		if !request.Params.Status.Valid() {
			return ListBotJobs400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid job status filter"}, nil
		}
		statusFilter = string(*request.Params.Status)
	}

	s.botMu.Lock()
	slotByID, schedErr := s.computeTeamBotSchedule(ctx, teamID, false)
	s.botMu.Unlock()
	if schedErr != nil {
		return ListBotJobs503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	jobs, err := s.repo.ListAsyncAgentJobs(ctx, store.ListAsyncAgentJobsParams{
		TeamID:      teamID,
		BotMemberID: botFilter,
		Status:      statusFilter,
	})
	if err != nil {
		return ListBotJobs503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	items := make([]AsyncAgentJob, 0, len(jobs))
	for _, j := range jobs {
		var slotPtr *teambot.ScheduledSlot
		if sl, ok := slotByID[j.ID]; ok {
			copySlot := sl
			slotPtr = &copySlot
		}
		items = append(items, toAPIAsyncAgentJob(j, slotPtr))
	}
	return ListBotJobs200JSONResponse{Items: items}, nil
}

// CreateBotJob enqueues a new async bot job sponsored by a human member and recomputes queue positions.
func (s *Server) CreateBotJob(ctx context.Context, request CreateBotJobRequestObject) (CreateBotJobResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return CreateBotJob401JSONResponse(errBody), nil
		}
		return CreateBotJob503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionWrite, "team_bots")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return CreateBotJob503JSONResponse(aclErr), nil
		}
		return CreateBotJob403JSONResponse(aclErr), nil
	}

	if member.MemberType != "human" {
		return CreateBotJob403JSONResponse{Code: ACLDENIED, Message: "only human members may sponsor bot jobs"}, nil
	}

	if request.Body == nil {
		return CreateBotJob400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	title := strings.TrimSpace(request.Body.Title)
	if len(title) == 0 || len(title) > 200 {
		return CreateBotJob400JSONResponse{Code: INVALIDARGUMENT, Message: "title must be between 1 and 200 characters"}, nil
	}

	instructions := ""
	if request.Body.Instructions != nil {
		instructions = strings.TrimSpace(*request.Body.Instructions)
		if len(instructions) > 8000 {
			return CreateBotJob400JSONResponse{Code: INVALIDARGUMENT, Message: "instructions must not exceed 8000 characters"}, nil
		}
	}

	priority := string(AsyncAgentJobPriorityNormal)
	if request.Body.Priority != nil {
		if !request.Body.Priority.Valid() {
			return CreateBotJob400JSONResponse{Code: INVALIDARGUMENT, Message: "priority must be urgent, high, normal, or low"}, nil
		}
		priority = string(*request.Body.Priority)
	}

	s.botMu.Lock()
	defer s.botMu.Unlock()

	now := s.now().UTC()
	botMemberID := request.Body.BotMemberId.String()
	bot, err := s.repo.GetTeamBotProfile(ctx, teamID, botMemberID, monthStartUTC(now))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return CreateBotJob404JSONResponse{Code: NOTFOUND, Message: "bot member not found in team"}, nil
		}
		return CreateBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if bot.Status == "paused" {
		return CreateBotJob409JSONResponse{Code: CONFLICT, Message: "bot is paused and cannot accept new jobs"}, nil
	}
	if bot.MonthlyBudgetCents > 0 && bot.MonthSpendCents >= int64(bot.MonthlyBudgetCents) {
		return CreateBotJob429JSONResponse{Code: BUDGETEXCEEDED, Message: "bot monthly budget exceeded"}, nil
	}

	var targetPaths []string
	if request.Body.TargetPaths != nil && len(*request.Body.TargetPaths) > 0 {
		normPaths, normErr := filelane.NormalizePaths(*request.Body.TargetPaths)
		if normErr != nil {
			return CreateBotJob400JSONResponse{Code: INVALIDARGUMENT, Message: normErr.Error()}, nil
		}
		if bot.RulesReadonlyLocked {
			blocked, blockErr := teambot.CheckProtectedRulePaths(normPaths)
			if blockErr != nil {
				return CreateBotJob400JSONResponse{Code: INVALIDARGUMENT, Message: blockErr.Error()}, nil
			}
			if len(blocked) > 0 {
				return CreateBotJob403JSONResponse{
					Code:    POLICYBLOCKED,
					Message: "protected rule files are read-only for bots; submit a rule proposal instead: " + strings.Join(blocked, ", "),
				}, nil
			}
		}
		targetPaths = normPaths
	}

	taskID := ""
	if request.Body.TaskId != nil {
		if capStatus, capErr := s.requireTeamCapability(ctx, teamID, "simple_task_board"); capStatus != http.StatusOK {
			if capStatus == http.StatusServiceUnavailable {
				return CreateBotJob503JSONResponse(capErr), nil
			}
			return CreateBotJob403JSONResponse(capErr), nil
		}
		if _, taskACLStatus, taskACLErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team/tasks", acl.ActionWrite); taskACLStatus != http.StatusOK {
			if taskACLStatus == http.StatusServiceUnavailable {
				return CreateBotJob503JSONResponse(taskACLErr), nil
			}
			return CreateBotJob403JSONResponse(taskACLErr), nil
		}
		taskID = request.Body.TaskId.String()
		if _, taskErr := s.repo.GetTaskCard(ctx, teamID, taskID); taskErr != nil {
			if errors.Is(taskErr, store.ErrNotFound) {
				return CreateBotJob400JSONResponse{Code: INVALIDARGUMENT, Message: "taskId does not belong to this team"}, nil
			}
			return CreateBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	bugID := ""
	if request.Body.BugId != nil {
		bugID = request.Body.BugId.String()
		if _, bugErr := s.repo.GetBugReport(ctx, teamID, bugID); bugErr != nil {
			if errors.Is(bugErr, store.ErrNotFound) {
				return CreateBotJob400JSONResponse{Code: INVALIDARGUMENT, Message: "bugId does not belong to this team"}, nil
			}
			return CreateBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	repoID := ""
	defaultBaseBranch := "main"
	if request.Body.RepoId != nil {
		repoID = request.Body.RepoId.String()
		repoRec, repoErr := s.repo.GetGitRepository(ctx, teamID, repoID)
		if repoErr != nil {
			if errors.Is(repoErr, store.ErrNotFound) {
				return CreateBotJob400JSONResponse{Code: INVALIDARGUMENT, Message: "repoId does not belong to this team"}, nil
			}
			return CreateBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		if strings.TrimSpace(repoRec.DefaultBranch) != "" {
			defaultBaseBranch = repoRec.DefaultBranch
		}
	}

	baseBranch := defaultBaseBranch
	if request.Body.BaseBranch != nil && strings.TrimSpace(*request.Body.BaseBranch) != "" {
		candidate := strings.TrimSpace(*request.Body.BaseBranch)
		if branchErr := gitadapter.ValidateBranchName(candidate); branchErr != nil {
			return CreateBotJob400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid baseBranch"}, nil
		}
		baseBranch = candidate
	}

	dependsOnJobID := ""
	if request.Body.DependsOnJobId != nil {
		dependsOnJobID = request.Body.DependsOnJobId.String()
		if _, depErr := s.repo.GetAsyncAgentJob(ctx, teamID, dependsOnJobID); depErr != nil {
			if errors.Is(depErr, store.ErrNotFound) {
				return CreateBotJob400JSONResponse{Code: INVALIDARGUMENT, Message: "dependsOnJobId does not belong to this team"}, nil
			}
			return CreateBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	created, err := s.repo.CreateAsyncAgentJob(ctx, store.CreateAsyncAgentJobParams{
		TeamID:          teamID,
		BotMemberID:     bot.MemberID,
		SponsorMemberID: member.ID,
		TaskID:          taskID,
		BugID:           bugID,
		RepoID:          repoID,
		Title:           title,
		Instructions:    instructions,
		BaseBranch:      baseBranch,
		Priority:        priority,
		QueuePosition:   1,
		DependsOnJobID:  dependsOnJobID,
		TargetPaths:     targetPaths,
		Now:             now,
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			return CreateBotJob404JSONResponse{Code: NOTFOUND, Message: "bot member not found in team"}, nil
		case errors.Is(err, store.ErrConflict):
			return CreateBotJob409JSONResponse{Code: CONFLICT, Message: "bot is paused and cannot accept new jobs"}, nil
		case errors.Is(err, store.ErrBudgetExceeded):
			return CreateBotJob429JSONResponse{Code: BUDGETEXCEEDED, Message: "bot monthly budget exceeded"}, nil
		default:
			return CreateBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	workingBranch := gitadapter.BuildBotBranchName(bot.Slug, created.ID, created.Title)
	if err := s.repo.UpdateAsyncAgentJobWorkingBranch(ctx, teamID, created.ID, workingBranch); err != nil {
		return CreateBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	created.WorkingBranch = workingBranch

	slotByID, schedErr := s.computeTeamBotSchedule(ctx, teamID, true)
	if schedErr != nil {
		return CreateBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	var slotPtr *teambot.ScheduledSlot
	if sl, ok := slotByID[created.ID]; ok {
		copySlot := sl
		slotPtr = &copySlot
	}
	return CreateBotJob201JSONResponse(toAPIAsyncAgentJob(created, slotPtr)), nil
}

// StartBotJob validates concurrency, dependency, and hard file lanes, creates an optional Git branch,
// registers a soft file lane claim for collision visibility, and transitions the job to running.
func (s *Server) StartBotJob(ctx context.Context, request StartBotJobRequestObject) (StartBotJobResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return StartBotJob401JSONResponse(errBody), nil
		}
		return StartBotJob503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionWrite, "team_bots")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return StartBotJob503JSONResponse(aclErr), nil
		}
		return StartBotJob403JSONResponse(aclErr), nil
	}

	createBranch := request.Body != nil && request.Body.CreateBranch != nil && *request.Body.CreateBranch

	s.botMu.Lock()
	defer s.botMu.Unlock()

	s.fileLaneMu.Lock()
	defer s.fileLaneMu.Unlock()

	now := s.now().UTC()
	job, err := s.repo.GetAsyncAgentJob(ctx, teamID, request.JobId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return StartBotJob404JSONResponse{Code: NOTFOUND, Message: "bot job not found"}, nil
		}
		return StartBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if job.Status != "queued" {
		return StartBotJob409JSONResponse{Code: CONFLICT, Message: "job is not in queued state"}, nil
	}

	bot, err := s.repo.GetTeamBotProfile(ctx, teamID, job.BotMemberID, monthStartUTC(now))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return StartBotJob404JSONResponse{Code: NOTFOUND, Message: "bot member not found"}, nil
		}
		return StartBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if bot.Status == "paused" {
		return StartBotJob409JSONResponse{Code: CONFLICT, Message: "bot is paused"}, nil
	}
	if bot.MonthlyBudgetCents > 0 && bot.MonthSpendCents >= int64(bot.MonthlyBudgetCents) {
		return StartBotJob429JSONResponse{Code: BUDGETEXCEEDED, Message: "bot monthly budget exceeded"}, nil
	}
	if bot.RunningJobCount >= bot.MaxConcurrentJobs {
		return StartBotJob409JSONResponse{Code: CONFLICT, Message: "bot reached maxConcurrentJobs capacity"}, nil
	}

	if job.DependsOnJobID != "" {
		dep, depErr := s.repo.GetAsyncAgentJob(ctx, teamID, job.DependsOnJobID)
		if depErr != nil {
			if errors.Is(depErr, store.ErrNotFound) {
				return StartBotJob409JSONResponse{Code: CONFLICT, Message: "dependency job no longer exists"}, nil
			}
			return StartBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		if dep.Status != "pr_opened" {
			return StartBotJob409JSONResponse{Code: CONFLICT, Message: "dependency job has not opened a PR yet"}, nil
		}
	}

	workingBranch := strings.TrimSpace(job.WorkingBranch)
	if workingBranch == "" {
		workingBranch = gitadapter.BuildBotBranchName(bot.Slug, job.ID, job.Title)
	}

	laneEnabled, laneErr := s.repo.IsCapabilityEnabled(ctx, teamID, "file_lane_guard")
	if laneErr != nil {
		return StartBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if laneEnabled && len(job.TargetPaths) > 0 {
		claims, claimsErr := s.repo.ListActiveFileLaneClaims(ctx, teamID, "", now)
		if claimsErr != nil {
			return StartBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		for _, other := range claims {
			if other.LaneMode != "hard" {
				continue
			}
			if other.MemberID == job.BotMemberID && other.BranchName == workingBranch {
				continue
			}
			if overlaps := filelane.FindOverlaps(job.TargetPaths, other.Paths); len(overlaps) > 0 {
				return StartBotJob409JSONResponse{
					Code:    CONFLICT,
					Message: "blocked by active hard file lane lock on " + overlaps[0],
				}, nil
			}
		}
	}

	if createBranch && job.RepoID != "" {
		repoRec, repoErr := s.repo.GetGitRepository(ctx, teamID, job.RepoID)
		if repoErr != nil {
			if errors.Is(repoErr, store.ErrNotFound) {
				return StartBotJob400JSONResponse{Code: INVALIDARGUMENT, Message: "linked repository not found"}, nil
			}
			return StartBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		token, decErr := s.decryptRepoToken(repoRec)
		if decErr != nil {
			return StartBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to decrypt repository access token"}, nil
		}
		// Release global mutexes before remote Git network I/O so slow upstream providers do not stall other teams.
		s.fileLaneMu.Unlock()
		s.botMu.Unlock()
		_, brErr := s.gitAdapter.CreateBranch(ctx, toAdapterRepo(repoRec), token, job.BaseBranch, "", workingBranch)
		s.botMu.Lock()
		s.fileLaneMu.Lock()
		if brErr != nil {
			slog.WarnContext(ctx, "bot job branch creation failed", "job_id", job.ID, "branch", workingBranch, "error", brErr)
			return StartBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "upstream git provider unavailable"}, nil
		}
	}

	started, startErr := s.repo.StartAsyncAgentJob(ctx, store.StartAsyncAgentJobParams{
		TeamID:        teamID,
		JobID:         job.ID,
		WorkingBranch: workingBranch,
		Now:           s.now().UTC(),
	})
	if startErr != nil {
		switch {
		case errors.Is(startErr, store.ErrNotFound):
			return StartBotJob404JSONResponse{Code: NOTFOUND, Message: "bot job not found"}, nil
		case errors.Is(startErr, store.ErrBudgetExceeded):
			return StartBotJob429JSONResponse{Code: BUDGETEXCEEDED, Message: "bot monthly budget exceeded"}, nil
		case errors.Is(startErr, store.ErrConflict):
			return StartBotJob409JSONResponse{Code: CONFLICT, Message: "cannot start bot job due to concurrency, pause, or dependency state"}, nil
		default:
			return StartBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	if started.FileLaneClaimID != "" {
		claim, err := s.repo.GetFileLaneClaim(ctx, teamID, started.FileLaneClaimID)
		if err != nil {
			return StartBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to load file lane claim"}, nil
		}
		if _, _, _, err := s.detectAndRecordLaneCollisions(ctx, teamID, claim, s.now().UTC()); err != nil {
			return StartBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to record lane collisions"}, nil
		}
	}

	if _, schedErr := s.computeTeamBotSchedule(ctx, teamID, true); schedErr != nil {
		return StartBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return StartBotJob200JSONResponse(toAPIAsyncAgentJob(started, nil)), nil
}

// StopBotJob immediately yields/cancels a queued or active bot job, releases its file-lane claim,
// and returns the bot to idle when no other active jobs remain.
func (s *Server) StopBotJob(ctx context.Context, request StopBotJobRequestObject) (StopBotJobResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return StopBotJob401JSONResponse(errBody), nil
		}
		return StopBotJob503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionWrite, "team_bots")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return StopBotJob503JSONResponse(aclErr), nil
		}
		return StopBotJob403JSONResponse(aclErr), nil
	}
	if member.MemberType != "human" {
		return StopBotJob403JSONResponse{Code: ACLDENIED, Message: "only human members may stop bot jobs"}, nil
	}

	detail := "stopped by human"
	if request.Body != nil && request.Body.Reason != nil && strings.TrimSpace(*request.Body.Reason) != "" {
		detail = truncateSummary(*request.Body.Reason, 240)
	}

	s.botMu.Lock()
	defer s.botMu.Unlock()

	s.fileLaneMu.Lock()
	defer s.fileLaneMu.Unlock()

	stopped, err := s.repo.StopAsyncAgentJob(ctx, store.StopAsyncAgentJobParams{
		TeamID:              teamID,
		JobID:               request.JobId.String(),
		CancelledByMemberID: member.ID,
		Detail:              detail,
		Now:                 s.now().UTC(),
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			return StopBotJob404JSONResponse{Code: NOTFOUND, Message: "bot job not found"}, nil
		case errors.Is(err, store.ErrConflict):
			return StopBotJob409JSONResponse{Code: CONFLICT, Message: "bot job is already in a terminal state"}, nil
		default:
			return StopBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	if _, schedErr := s.computeTeamBotSchedule(ctx, teamID, true); schedErr != nil {
		return StopBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return StopBotJob200JSONResponse(toAPIAsyncAgentJob(stopped, nil)), nil
}

// CompleteBotJob executes Pre-PR re-validation, blocks protected rule writes, freezes sanitized
// conflict snapshots to the human sponsor on conflict, and records PR receipts on success.
func (s *Server) CompleteBotJob(ctx context.Context, request CompleteBotJobRequestObject) (CompleteBotJobResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return CompleteBotJob401JSONResponse(errBody), nil
		}
		return CompleteBotJob503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionWrite, "team_bots")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return CompleteBotJob503JSONResponse(aclErr), nil
		}
		return CompleteBotJob403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return CompleteBotJob400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	s.botMu.Lock()
	defer s.botMu.Unlock()

	s.fileLaneMu.Lock()
	defer s.fileLaneMu.Unlock()

	now := s.now().UTC()
	job, err := s.repo.GetAsyncAgentJob(ctx, teamID, request.JobId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return CompleteBotJob404JSONResponse{Code: NOTFOUND, Message: "bot job not found"}, nil
		}
		return CompleteBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if job.Status != "running" && job.Status != "validating_pr" {
		return CompleteBotJob409JSONResponse{Code: CONFLICT, Message: "bot job is not running or validating PR"}, nil
	}
	if job.RuleViolationBlocked {
		return CompleteBotJob403JSONResponse{Code: POLICYBLOCKED, Message: "bot job was blocked due to protected rule file violation"}, nil
	}

	bot, err := s.repo.GetTeamBotProfile(ctx, teamID, job.BotMemberID, monthStartUTC(now))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return CompleteBotJob404JSONResponse{Code: NOTFOUND, Message: "bot member not found"}, nil
		}
		return CompleteBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	// Pre-PR Re-validation Step 1: check linked task was not reassigned away from this bot.
	if job.TaskID != "" {
		task, taskErr := s.repo.GetTaskCard(ctx, teamID, job.TaskID)
		if taskErr != nil && !errors.Is(taskErr, store.ErrNotFound) {
			return CompleteBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		if taskErr == nil && task.AssigneeMemberID != "" && task.AssigneeMemberID != job.BotMemberID {
			if _, cancelErr := s.repo.StopAsyncAgentJob(ctx, store.StopAsyncAgentJobParams{
				TeamID: teamID,
				JobID:  job.ID,
				Detail: "task reassigned before PR",
				Now:    now,
			}); cancelErr != nil {
				return CompleteBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
			}
			_, _ = s.computeTeamBotSchedule(ctx, teamID, true)
			return CompleteBotJob409JSONResponse{Code: CONFLICT, Message: "linked task was reassigned before PR; job cancelled"}, nil
		}
	}

	// Reported paths are used for a conflict handoff. A completed PR gets its
	// changed paths and final commit from the configured remote repository.
	hasConflict := request.Body.HasConflict != nil && *request.Body.HasConflict
	var touchedPaths []string
	if request.Body.TouchedPaths != nil && len(*request.Body.TouchedPaths) > 0 {
		paths, err := teambot.ValidateConcretePaths(*request.Body.TouchedPaths)
		if err != nil {
			return CompleteBotJob400JSONResponse{Code: INVALIDARGUMENT, Message: err.Error()}, nil
		}
		touchedPaths = paths
	}
	prNumber, prURL, prCommitSHA := int32(0), "", ""
	if !hasConflict && job.RepoID != "" {
		if request.Body.PrNumber == nil || request.Body.PrUrl == nil || request.Body.PrCommitSha == nil {
			return CompleteBotJob400JSONResponse{Code: INVALIDARGUMENT, Message: "a remote PR receipt is required"}, nil
		}
		prNumber, prURL, prCommitSHA = *request.Body.PrNumber, strings.TrimSpace(*request.Body.PrUrl), strings.TrimSpace(*request.Body.PrCommitSha)
		repoRec, err := s.repo.GetGitRepository(ctx, teamID, job.RepoID)
		if err != nil {
			return CompleteBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "linked repository unavailable"}, nil
		}
		if err := teambot.ValidateRepositoryPRReceipt(prNumber, prURL, prCommitSHA, repoRec.RemoteURL); err != nil {
			return CompleteBotJob400JSONResponse{Code: INVALIDARGUMENT, Message: err.Error()}, nil
		}
		token, err := s.decryptRepoToken(repoRec)
		if err != nil {
			return CompleteBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "linked repository credentials unavailable"}, nil
		}
		s.fileLaneMu.Unlock()
		s.botMu.Unlock()
		receipt, err := s.gitAdapter.GetPullRequestReceipt(ctx, toAdapterRepo(repoRec), token, prNumber)
		s.botMu.Lock()
		s.fileLaneMu.Lock()
		if errors.Is(err, gitadapter.ErrInvalidReceipt) {
			return CompleteBotJob409JSONResponse{Code: CONFLICT, Message: "pull request does not match job"}, nil
		}
		if err != nil {
			return CompleteBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "unable to verify remote pull request"}, nil
		}
		if receipt.URL != prURL || receipt.HeadBranch != job.WorkingBranch || receipt.BaseBranch != job.BaseBranch || !strings.HasPrefix(strings.ToLower(receipt.HeadSHA), strings.ToLower(prCommitSHA)) {
			return CompleteBotJob409JSONResponse{Code: CONFLICT, Message: "pull request differs from job branch, target, commit or URL"}, nil
		}
		touchedPaths, err = teambot.ValidateConcretePaths(receipt.Paths)
		if err != nil {
			return CompleteBotJob409JSONResponse{Code: CONFLICT, Message: "pull request has an unsupported changed path set"}, nil
		}
		prCommitSHA = receipt.HeadSHA
	}
	if bot.RulesReadonlyLocked && len(touchedPaths) > 0 {
		blocked, err := teambot.CheckProtectedRulePaths(touchedPaths)
		if err != nil {
			return CompleteBotJob400JSONResponse{Code: INVALIDARGUMENT, Message: err.Error()}, nil
		}
		if len(blocked) > 0 {
			detail := "protected rule files are read-only for bots: " + strings.Join(blocked, ", ")
			if _, err := s.repo.MarkAsyncAgentJobRuleViolation(ctx, teamID, job.ID, detail, touchedPaths); err != nil {
				return CompleteBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to record rule violation"}, nil
			}
			return CompleteBotJob403JSONResponse{Code: POLICYBLOCKED, Message: "protected rule files are read-only for bots; submit a rule proposal instead"}, nil
		}
	}

	// Revalidate overlapping hard locks before publishing the PR receipt.
	conflictDetail := ""
	if request.Body.ConflictDetail != nil {
		conflictDetail = strings.TrimSpace(*request.Body.ConflictDetail)
	}
	if !hasConflict && len(touchedPaths) > 0 {
		laneEnabled, laneErr := s.repo.IsCapabilityEnabled(ctx, teamID, "file_lane_guard")
		if laneErr != nil {
			return CompleteBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		if laneEnabled {
			claims, claimsErr := s.repo.ListActiveFileLaneClaims(ctx, teamID, "", now)
			if claimsErr != nil {
				return CompleteBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
			}
			for _, other := range claims {
				if other.LaneMode != "hard" || other.ID == job.FileLaneClaimID {
					continue
				}
				if other.MemberID == job.BotMemberID && other.BranchName == job.WorkingBranch {
					continue
				}
				if overlaps := filelane.FindOverlaps(touchedPaths, other.Paths); len(overlaps) > 0 {
					hasConflict = true
					if conflictDetail == "" {
						conflictDetail = "hard file lane overlap on " + overlaps[0]
					}
					break
				}
			}
		}
	}

	if hasConflict {
		dirtyDiff := ""
		if request.Body.DirtyDiffSummary != nil {
			dirtyDiff = *request.Body.DirtyDiffSummary
		}
		var untracked []string
		if request.Body.UntrackedFiles != nil {
			untracked = *request.Body.UntrackedFiles
		}
		sanitized, sanErr := workspace.SanitizeSnapshotPayload(workspace.SanitizeSnapshotInput{
			DirtyDiffSummary: dirtyDiff,
			UntrackedFiles:   untracked,
			T3StateJSON:      []byte("{}"),
			SizeBytes:        int64(len(dirtyDiff)),
		})
		if sanErr != nil {
			return CompleteBotJob400JSONResponse{Code: INVALIDARGUMENT, Message: sanErr.Error()}, nil
		}
		handoffNote := conflictDetail
		if handoffNote == "" {
			handoffNote = "Merge conflict handoff from bot job: " + job.Title
		}
		snapParams := store.CreateWorkspaceSnapshotParams{
			TeamID:                    teamID,
			SourceWorkspaceID:         "",
			CreatorMemberID:           job.BotMemberID,
			RecipientMemberID:         job.SponsorMemberID,
			BranchName:                job.WorkingBranch,
			HandoffNote:               truncateSummary(handoffNote, 500),
			DirtyDiffSummary:          sanitized.DirtyDiffSummary,
			UntrackedFiles:            sanitized.UntrackedFiles,
			UntrackedFileContentsJSON: sanitized.UntrackedFileContentsJSON,
			CachePaths:                sanitized.CachePaths,
			SanitizedT3StateJSON:      sanitized.SanitizedT3StateJSON,
			StrippedSecretPaths:       sanitized.StrippedSecretPaths,
			SizeBytes:                 sanitized.SizeBytes,
			Status:                    "ready",
		}

		updatedJob, compErr := s.repo.CompleteAsyncAgentJobConflict(ctx, store.CompleteAsyncAgentJobConflictParams{
			TeamID:       teamID,
			JobID:        job.ID,
			Snapshot:     &snapParams,
			TouchedPaths: touchedPaths,
			Detail:       truncateSummary(handoffNote, 500),
			Now:          now,
		})
		if compErr != nil {
			if errors.Is(compErr, store.ErrConflict) {
				return CompleteBotJob409JSONResponse{Code: CONFLICT, Message: "bot job is no longer active"}, nil
			}
			return CompleteBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}

		snap, snapErr := s.repo.GetWorkspaceSnapshot(ctx, teamID, updatedJob.SnapshotID)
		if snapErr != nil {
			return CompleteBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}

		if _, schedErr := s.computeTeamBotSchedule(ctx, teamID, true); schedErr != nil {
			return CompleteBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}

		apiSnap := toAPIWorkspaceSnapshot(snap)
		return CompleteBotJob200JSONResponse{
			Outcome:  CompleteBotJobOutcomeConflictHandoff,
			Job:      toAPIAsyncAgentJob(updatedJob, nil),
			Snapshot: &apiSnap,
		}, nil
	}

	if job.RepoID == "" {
		return CompleteBotJob400JSONResponse{Code: INVALIDARGUMENT, Message: "link a repository to verify a PR receipt"}, nil
	}

	statusDetail := ""
	if request.Body.StatusDetail != nil {
		statusDetail = truncateSummary(*request.Body.StatusDetail, 500)
	}
	updatedJob, compErr := s.repo.CompleteAsyncAgentJobPR(ctx, store.CompleteAsyncAgentJobPRParams{
		TeamID:       teamID,
		JobID:        job.ID,
		PRNumber:     prNumber,
		PRURL:        prURL,
		PRCommitSHA:  prCommitSHA,
		TouchedPaths: touchedPaths,
		Detail:       statusDetail,
		Now:          now,
	})
	if compErr != nil {
		if errors.Is(compErr, store.ErrConflict) {
			return CompleteBotJob409JSONResponse{Code: CONFLICT, Message: "bot job is no longer active"}, nil
		}
		return CompleteBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	if _, schedErr := s.computeTeamBotSchedule(ctx, teamID, true); schedErr != nil {
		return CompleteBotJob503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return CompleteBotJob200JSONResponse{
		Outcome: CompleteBotJobOutcomePrOpened,
		Job:     toAPIAsyncAgentJob(updatedJob, nil),
	}, nil
}

// ListRuleProposals returns rule proposals for a team space optionally filtered by status.
func (s *Server) ListRuleProposals(ctx context.Context, request ListRuleProposalsRequestObject) (ListRuleProposalsResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListRuleProposals401JSONResponse(errBody), nil
		}
		return ListRuleProposals503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionView, "team_bots")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListRuleProposals503JSONResponse(aclErr), nil
		}
		return ListRuleProposals403JSONResponse(aclErr), nil
	}

	statusFilter := ""
	if request.Params.Status != nil {
		if !request.Params.Status.Valid() {
			return ListRuleProposals400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid rule proposal status filter"}, nil
		}
		statusFilter = string(*request.Params.Status)
	}

	rows, err := s.repo.ListRuleProposals(ctx, teamID, statusFilter)
	if err != nil {
		return ListRuleProposals503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	items := make([]RuleProposal, 0, len(rows))
	for _, r := range rows {
		items = append(items, toAPIRuleProposal(r))
	}
	return ListRuleProposals200JSONResponse{Items: items}, nil
}

// CreateRuleProposal submits a sanitized rule change proposal for human maintainer review.
func (s *Server) CreateRuleProposal(ctx context.Context, request CreateRuleProposalRequestObject) (CreateRuleProposalResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return CreateRuleProposal401JSONResponse(errBody), nil
		}
		return CreateRuleProposal503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionWrite, "team_bots")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return CreateRuleProposal503JSONResponse(aclErr), nil
		}
		return CreateRuleProposal403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return CreateRuleProposal400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	targetFile, targetErr := teambot.ValidateProposalTargetFile(request.Body.TargetFile)
	if targetErr != nil {
		return CreateRuleProposal400JSONResponse{Code: INVALIDARGUMENT, Message: targetErr.Error()}, nil
	}

	summary := strings.TrimSpace(request.Body.Summary)
	if len(summary) == 0 || len(summary) > 240 {
		return CreateRuleProposal400JSONResponse{Code: INVALIDARGUMENT, Message: "summary must be between 1 and 240 characters"}, nil
	}

	diffSnippet := ""
	if request.Body.DiffSnippet != nil {
		diffSnippet = strings.TrimSpace(*request.Body.DiffSnippet)
		if len(diffSnippet) > 16000 {
			return CreateRuleProposal400JSONResponse{Code: INVALIDARGUMENT, Message: "diffSnippet must not exceed 16000 characters"}, nil
		}
	}
	rationale := ""
	if request.Body.Rationale != nil {
		rationale = strings.TrimSpace(*request.Body.Rationale)
		if len(rationale) > 4000 {
			return CreateRuleProposal400JSONResponse{Code: INVALIDARGUMENT, Message: "rationale must not exceed 4000 characters"}, nil
		}
	}

	if teambot.DetectPlaintextSecret(summary) || teambot.DetectPlaintextSecret(diffSnippet) || teambot.DetectPlaintextSecret(rationale) {
		return CreateRuleProposal403JSONResponse{Code: POLICYBLOCKED, Message: "plaintext secrets are forbidden in rule proposals"}, nil
	}

	botMemberID := ""
	if request.Body.BotMemberId != nil {
		botMemberID = request.Body.BotMemberId.String()
		if _, botErr := s.repo.GetTeamBotProfile(ctx, teamID, botMemberID, monthStartUTC(s.now())); botErr != nil {
			if errors.Is(botErr, store.ErrNotFound) {
				return CreateRuleProposal400JSONResponse{Code: INVALIDARGUMENT, Message: "botMemberId does not belong to this team"}, nil
			}
			return CreateRuleProposal503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	jobID := ""
	if request.Body.JobId != nil {
		jobID = request.Body.JobId.String()
		if _, jobErr := s.repo.GetAsyncAgentJob(ctx, teamID, jobID); jobErr != nil {
			if errors.Is(jobErr, store.ErrNotFound) {
				return CreateRuleProposal400JSONResponse{Code: INVALIDARGUMENT, Message: "jobId does not belong to this team"}, nil
			}
			return CreateRuleProposal503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	created, err := s.repo.CreateRuleProposal(ctx, store.CreateRuleProposalParams{
		TeamID:      teamID,
		BotMemberID: botMemberID,
		JobID:       jobID,
		TargetFile:  targetFile,
		Summary:     summary,
		DiffSnippet: diffSnippet,
		Rationale:   rationale,
	})
	if err != nil {
		return CreateRuleProposal503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return CreateRuleProposal201JSONResponse(toAPIRuleProposal(created)), nil
}

// DecideRuleProposal lets a human maintainer accept or reject a pending rule proposal atomically.
func (s *Server) DecideRuleProposal(ctx context.Context, request DecideRuleProposalRequestObject) (DecideRuleProposalResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return DecideRuleProposal401JSONResponse(errBody), nil
		}
		return DecideRuleProposal503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionManage, "team_bots")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return DecideRuleProposal503JSONResponse(aclErr), nil
		}
		return DecideRuleProposal403JSONResponse(aclErr), nil
	}
	if member.MemberType != "human" {
		return DecideRuleProposal403JSONResponse{Code: ACLDENIED, Message: "only human maintainers may decide rule proposals"}, nil
	}

	if request.Body == nil || !request.Body.Decision.Valid() {
		return DecideRuleProposal400JSONResponse{Code: INVALIDARGUMENT, Message: "decision must be accept or reject"}, nil
	}

	nextStatus := "rejected"
	if request.Body.Decision == RuleProposalDecisionAccept {
		nextStatus = "accepted"
	}

	note := ""
	if request.Body.Note != nil {
		note = truncateSummary(*request.Body.Note, 500)
	}

	decided, err := s.repo.DecideRuleProposal(ctx, store.DecideRuleProposalParams{
		TeamID:            teamID,
		ProposalID:        request.ProposalId.String(),
		DecidedByMemberID: member.ID,
		Decision:          nextStatus,
		DecisionNote:      note,
		Now:               s.now().UTC(),
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			return DecideRuleProposal404JSONResponse{Code: NOTFOUND, Message: "rule proposal not found"}, nil
		case errors.Is(err, store.ErrConflict):
			return DecideRuleProposal409JSONResponse{Code: CONFLICT, Message: "rule proposal has already been decided"}, nil
		default:
			return DecideRuleProposal503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}
	return DecideRuleProposal200JSONResponse(toAPIRuleProposal(decided)), nil
}
