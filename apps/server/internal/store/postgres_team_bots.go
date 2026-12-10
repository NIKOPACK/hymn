package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/filelane"
	"github.com/hymn-dev/hymn/apps/server/internal/store/sqlcdb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func botMonthStartUTC(t time.Time) time.Time {
	if t.IsZero() {
		t = time.Now().UTC()
	}
	u := t.UTC()
	return time.Date(u.Year(), u.Month(), 1, 0, 0, 0, 0, time.UTC)
}

func toTeamBotProfileRecordFromList(row sqlcdb.ListTeamBotProfilesRow) TeamBotProfileRecord {
	allow := nonNilStringSlice(row.EgressAllowlist)
	return TeamBotProfileRecord{
		MemberID:            formatUUID(row.MemberID),
		TeamID:              formatUUID(row.TeamID),
		DisplayName:         row.DisplayName,
		Slug:                row.Slug,
		HarnessType:         row.HarnessType,
		ModelID:             row.ModelID,
		Status:              row.Status,
		MonthlyBudgetCents:  row.MonthlyBudgetCents,
		EgressAllowlist:     allow,
		RulesReadonlyLocked: row.RulesReadonlyLocked,
		MaxConcurrentJobs:   row.MaxConcurrentJobs,
		RunningJobCount:     row.RunningJobCount,
		QueuedJobCount:      row.QueuedJobCount,
		MonthSpendCents:     row.MonthSpendCents,
		CreatedByMemberID:   formatUUID(row.CreatedByMemberID),
		CreatedAt:           row.CreatedAt.Time,
		UpdatedAt:           row.UpdatedAt.Time,
	}
}

func toTeamBotProfileRecordFromGet(row sqlcdb.GetTeamBotProfileRow) TeamBotProfileRecord {
	allow := nonNilStringSlice(row.EgressAllowlist)
	return TeamBotProfileRecord{
		MemberID:            formatUUID(row.MemberID),
		TeamID:              formatUUID(row.TeamID),
		DisplayName:         row.DisplayName,
		Slug:                row.Slug,
		HarnessType:         row.HarnessType,
		ModelID:             row.ModelID,
		Status:              row.Status,
		MonthlyBudgetCents:  row.MonthlyBudgetCents,
		EgressAllowlist:     allow,
		RulesReadonlyLocked: row.RulesReadonlyLocked,
		MaxConcurrentJobs:   row.MaxConcurrentJobs,
		RunningJobCount:     row.RunningJobCount,
		QueuedJobCount:      row.QueuedJobCount,
		MonthSpendCents:     row.MonthSpendCents,
		CreatedByMemberID:   formatUUID(row.CreatedByMemberID),
		CreatedAt:           row.CreatedAt.Time,
		UpdatedAt:           row.UpdatedAt.Time,
	}
}

func toAsyncAgentJobRecordFromList(row sqlcdb.ListAsyncAgentJobsRow) AsyncAgentJobRecord {
	return AsyncAgentJobRecord{
		ID:                   formatUUID(row.ID),
		TeamID:               formatUUID(row.TeamID),
		BotMemberID:          formatUUID(row.BotMemberID),
		BotDisplayName:       row.BotDisplayName,
		BotSlug:              row.BotSlug,
		SponsorMemberID:      formatUUID(row.SponsorMemberID),
		SponsorDisplayName:   row.SponsorDisplayName,
		TaskID:               formatUUID(row.TaskID),
		BugID:                formatUUID(row.BugID),
		RepoID:               formatUUID(row.RepoID),
		Title:                row.Title,
		Instructions:         row.Instructions,
		BaseBranch:           row.BaseBranch,
		WorkingBranch:        row.WorkingBranch,
		Priority:             row.Priority,
		QueuePosition:        row.QueuePosition,
		DependsOnJobID:       formatUUID(row.DependsOnJobID),
		Status:               row.Status,
		StatusDetail:         row.StatusDetail,
		PRNumber:             row.PrNumber,
		PRURL:                row.PrUrl,
		PRCommitSHA:          row.PrCommitSha,
		SnapshotID:           formatUUID(row.SnapshotID),
		FileLaneClaimID:      formatUUID(row.FileLaneClaimID),
		TargetPaths:          nonNilStringSlice(row.TargetPaths),
		TouchedPaths:         nonNilStringSlice(row.TouchedPaths),
		RuleViolationBlocked: row.RuleViolationBlocked,
		EgressPolicyApplied:  row.EgressPolicyApplied,
		StartedAt:            fromPgTimestamptzPtr(row.StartedAt),
		FinishedAt:           fromPgTimestamptzPtr(row.FinishedAt),
		CancelledByMemberID:  formatUUID(row.CancelledByMemberID),
		CreatedAt:            row.CreatedAt.Time,
		UpdatedAt:            row.UpdatedAt.Time,
	}
}

func toAsyncAgentJobRecordFromGet(row sqlcdb.GetAsyncAgentJobRow) AsyncAgentJobRecord {
	return AsyncAgentJobRecord{
		ID:                   formatUUID(row.ID),
		TeamID:               formatUUID(row.TeamID),
		BotMemberID:          formatUUID(row.BotMemberID),
		BotDisplayName:       row.BotDisplayName,
		BotSlug:              row.BotSlug,
		SponsorMemberID:      formatUUID(row.SponsorMemberID),
		SponsorDisplayName:   row.SponsorDisplayName,
		TaskID:               formatUUID(row.TaskID),
		BugID:                formatUUID(row.BugID),
		RepoID:               formatUUID(row.RepoID),
		Title:                row.Title,
		Instructions:         row.Instructions,
		BaseBranch:           row.BaseBranch,
		WorkingBranch:        row.WorkingBranch,
		Priority:             row.Priority,
		QueuePosition:        row.QueuePosition,
		DependsOnJobID:       formatUUID(row.DependsOnJobID),
		Status:               row.Status,
		StatusDetail:         row.StatusDetail,
		PRNumber:             row.PrNumber,
		PRURL:                row.PrUrl,
		PRCommitSHA:          row.PrCommitSha,
		SnapshotID:           formatUUID(row.SnapshotID),
		FileLaneClaimID:      formatUUID(row.FileLaneClaimID),
		TargetPaths:          nonNilStringSlice(row.TargetPaths),
		TouchedPaths:         nonNilStringSlice(row.TouchedPaths),
		RuleViolationBlocked: row.RuleViolationBlocked,
		EgressPolicyApplied:  row.EgressPolicyApplied,
		StartedAt:            fromPgTimestamptzPtr(row.StartedAt),
		FinishedAt:           fromPgTimestamptzPtr(row.FinishedAt),
		CancelledByMemberID:  formatUUID(row.CancelledByMemberID),
		CreatedAt:            row.CreatedAt.Time,
		UpdatedAt:            row.UpdatedAt.Time,
	}
}

func toRuleProposalRecordFromList(row sqlcdb.ListRuleProposalsRow) RuleProposalRecord {
	return RuleProposalRecord{
		ID:                formatUUID(row.ID),
		TeamID:            formatUUID(row.TeamID),
		BotMemberID:       formatUUID(row.BotMemberID),
		BotDisplayName:    row.BotDisplayName,
		JobID:             formatUUID(row.JobID),
		TargetFile:        row.TargetFile,
		Summary:           row.Summary,
		DiffSnippet:       row.DiffSnippet,
		Rationale:         row.Rationale,
		Status:            row.Status,
		DecidedByMemberID: formatUUID(row.DecidedByMemberID),
		DecidedByName:     row.DecidedByName,
		DecisionNote:      row.DecisionNote,
		DecidedAt:         fromPgTimestamptzPtr(row.DecidedAt),
		CreatedAt:         row.CreatedAt.Time,
		UpdatedAt:         row.UpdatedAt.Time,
	}
}

func toRuleProposalRecordFromGet(row sqlcdb.GetRuleProposalRow) RuleProposalRecord {
	return RuleProposalRecord{
		ID:                formatUUID(row.ID),
		TeamID:            formatUUID(row.TeamID),
		BotMemberID:       formatUUID(row.BotMemberID),
		BotDisplayName:    row.BotDisplayName,
		JobID:             formatUUID(row.JobID),
		TargetFile:        row.TargetFile,
		Summary:           row.Summary,
		DiffSnippet:       row.DiffSnippet,
		Rationale:         row.Rationale,
		Status:            row.Status,
		DecidedByMemberID: formatUUID(row.DecidedByMemberID),
		DecidedByName:     row.DecidedByName,
		DecisionNote:      row.DecisionNote,
		DecidedAt:         fromPgTimestamptzPtr(row.DecidedAt),
		CreatedAt:         row.CreatedAt.Time,
		UpdatedAt:         row.UpdatedAt.Time,
	}
}

// ListTeamBotProfiles lists all team bot members and their live job/spend counters.
func (r *PostgresRepository) ListTeamBotProfiles(ctx context.Context, teamID string, monthStart time.Time) ([]TeamBotProfileRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return nil, ErrNotFound
	}
	rows, err := r.queries.ListTeamBotProfiles(ctx, sqlcdb.ListTeamBotProfilesParams{
		TeamID:     parsedTeamID,
		MonthStart: toPgTimestamptz(monthStart),
	})
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]TeamBotProfileRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toTeamBotProfileRecordFromList(row))
	}
	return out, nil
}

// GetTeamBotProfile loads one team bot profile and live counters.
func (r *PostgresRepository) GetTeamBotProfile(ctx context.Context, teamID, botMemberID string, monthStart time.Time) (TeamBotProfileRecord, error) {
	if r.queries == nil {
		return TeamBotProfileRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return TeamBotProfileRecord{}, ErrNotFound
	}
	parsedBotID, err := parseUUID(botMemberID)
	if err != nil {
		return TeamBotProfileRecord{}, ErrNotFound
	}
	row, err := r.queries.GetTeamBotProfile(ctx, sqlcdb.GetTeamBotProfileParams{
		TeamID:     parsedTeamID,
		MemberID:   parsedBotID,
		MonthStart: toPgTimestamptz(monthStart),
	})
	if err != nil {
		return TeamBotProfileRecord{}, mapDBError(err)
	}
	return toTeamBotProfileRecordFromGet(row), nil
}

// CreateTeamBot atomically creates a bot team_members row, team_bot_profiles row, and optional role bindings.
func (r *PostgresRepository) CreateTeamBot(ctx context.Context, params CreateTeamBotParams) (TeamBotProfileRecord, error) {
	if r.pool == nil {
		return TeamBotProfileRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return TeamBotProfileRecord{}, ErrNotFound
	}
	createdByUUID, err := parseOptionalUUID(params.CreatedByMemberID)
	if err != nil {
		return TeamBotProfileRecord{}, ErrInvalidInput
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return TeamBotProfileRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	memberRow, err := qtx.AddTeamMember(ctx, sqlcdb.AddTeamMemberParams{
		TeamID:     parsedTeamID,
		MemberType: "bot",
		UserID:     pgtype.UUID{},
		IsOwner:    false,
	})
	if err != nil {
		return TeamBotProfileRecord{}, mapDBError(err)
	}

	allowlist := nonNilStringSlice(params.EgressAllowlist)
	if _, err := qtx.CreateTeamBotProfile(ctx, sqlcdb.CreateTeamBotProfileParams{
		MemberID:            memberRow.ID,
		TeamID:              parsedTeamID,
		DisplayName:         params.DisplayName,
		Slug:                params.Slug,
		HarnessType:         params.HarnessType,
		ModelID:             params.ModelID,
		MonthlyBudgetCents:  params.MonthlyBudgetCents,
		EgressAllowlist:     allowlist,
		RulesReadonlyLocked: params.RulesReadonlyLocked,
		MaxConcurrentJobs:   params.MaxConcurrentJobs,
		CreatedByMemberID:   createdByUUID,
	}); err != nil {
		return TeamBotProfileRecord{}, mapDBError(err)
	}

	seenRoles := make(map[string]struct{}, len(params.RoleIDs))
	for _, rawRoleID := range params.RoleIDs {
		if _, dup := seenRoles[rawRoleID]; dup {
			continue
		}
		seenRoles[rawRoleID] = struct{}{}
		parsedRoleID, parseErr := parseUUID(rawRoleID)
		if parseErr != nil {
			return TeamBotProfileRecord{}, ErrInvalidInput
		}
		_, roleErr := qtx.GetTeamRole(ctx, sqlcdb.GetTeamRoleParams{
			TeamID: parsedTeamID,
			ID:     parsedRoleID,
		})
		if roleErr != nil {
			if errors.Is(roleErr, pgx.ErrNoRows) {
				return TeamBotProfileRecord{}, ErrInvalidInput
			}
			return TeamBotProfileRecord{}, mapDBError(roleErr)
		}
		if err := qtx.InsertMemberRole(ctx, sqlcdb.InsertMemberRoleParams{
			TeamID:   parsedTeamID,
			MemberID: memberRow.ID,
			RoleID:   parsedRoleID,
		}); err != nil {
			return TeamBotProfileRecord{}, mapDBError(err)
		}
	}

	fullRow, err := qtx.GetTeamBotProfile(ctx, sqlcdb.GetTeamBotProfileParams{
		TeamID:     parsedTeamID,
		MemberID:   memberRow.ID,
		MonthStart: toPgTimestamptz(time.Now().UTC()),
	})
	if err != nil {
		return TeamBotProfileRecord{}, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return TeamBotProfileRecord{}, mapDBError(err)
	}
	return toTeamBotProfileRecordFromGet(fullRow), nil
}

// UpdateTeamBot updates a team bot profile cleanly inside a transaction.
func (r *PostgresRepository) UpdateTeamBot(ctx context.Context, params UpdateTeamBotParams, monthStart time.Time) (TeamBotProfileRecord, error) {
	if r.pool == nil {
		return TeamBotProfileRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return TeamBotProfileRecord{}, ErrNotFound
	}
	parsedBotID, err := parseUUID(params.BotMemberID)
	if err != nil {
		return TeamBotProfileRecord{}, ErrNotFound
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return TeamBotProfileRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	if _, err := qtx.LockTeamSpaceForBots(ctx, parsedTeamID); err != nil {
		return TeamBotProfileRecord{}, mapDBError(err)
	}

	if _, err := qtx.GetTeamBotProfileForUpdate(ctx, sqlcdb.GetTeamBotProfileForUpdateParams{
		TeamID:   parsedTeamID,
		MemberID: parsedBotID,
	}); err != nil {
		return TeamBotProfileRecord{}, mapDBError(err)
	}

	nextStatus := params.Status
	if nextStatus == "idle" {
		activeCnt, cntErr := qtx.CountBotActiveJobs(ctx, sqlcdb.CountBotActiveJobsParams{
			TeamID:      parsedTeamID,
			BotMemberID: parsedBotID,
		})
		if cntErr != nil {
			return TeamBotProfileRecord{}, mapDBError(cntErr)
		}
		if activeCnt > 0 {
			nextStatus = "running"
		}
	}

	if _, err := qtx.UpdateTeamBotProfile(ctx, sqlcdb.UpdateTeamBotProfileParams{
		TeamID:              parsedTeamID,
		MemberID:            parsedBotID,
		DisplayName:         params.DisplayName,
		HarnessType:         params.HarnessType,
		ModelID:             params.ModelID,
		Status:              nextStatus,
		MonthlyBudgetCents:  params.MonthlyBudgetCents,
		EgressAllowlist:     nonNilStringSlice(params.EgressAllowlist),
		RulesReadonlyLocked: params.RulesReadonlyLocked,
		MaxConcurrentJobs:   params.MaxConcurrentJobs,
	}); err != nil {
		return TeamBotProfileRecord{}, mapDBError(err)
	}

	fullRow, err := qtx.GetTeamBotProfile(ctx, sqlcdb.GetTeamBotProfileParams{
		TeamID:     parsedTeamID,
		MemberID:   parsedBotID,
		MonthStart: toPgTimestamptz(monthStart),
	})
	if err != nil {
		return TeamBotProfileRecord{}, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return TeamBotProfileRecord{}, mapDBError(err)
	}
	return toTeamBotProfileRecordFromGet(fullRow), nil
}

// DeleteTeamBot deletes an idle/paused bot member, failing closed with ErrConflict if any job is active.
func (r *PostgresRepository) DeleteTeamBot(ctx context.Context, teamID, botMemberID string) error {
	if r.pool == nil {
		return ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return ErrNotFound
	}
	parsedBotID, err := parseUUID(botMemberID)
	if err != nil {
		return ErrNotFound
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	if _, err := qtx.LockTeamSpaceForBots(ctx, parsedTeamID); err != nil {
		return mapDBError(err)
	}

	if _, err := qtx.GetTeamBotProfileForUpdate(ctx, sqlcdb.GetTeamBotProfileForUpdateParams{
		TeamID:   parsedTeamID,
		MemberID: parsedBotID,
	}); err != nil {
		return mapDBError(err)
	}

	activeCnt, err := qtx.CountBotActiveJobs(ctx, sqlcdb.CountBotActiveJobsParams{
		TeamID:      parsedTeamID,
		BotMemberID: parsedBotID,
	})
	if err != nil {
		return mapDBError(err)
	}
	if activeCnt > 0 {
		return ErrConflict
	}

	depCnt, err := qtx.CountDependentJobsBlockingBotDelete(ctx, sqlcdb.CountDependentJobsBlockingBotDeleteParams{
		TeamID:      parsedTeamID,
		BotMemberID: parsedBotID,
	})
	if err != nil {
		return mapDBError(err)
	}
	if depCnt > 0 {
		return ErrConflict
	}

	affected, err := qtx.DeleteBotTeamMember(ctx, sqlcdb.DeleteBotTeamMemberParams{
		TeamID: parsedTeamID,
		ID:     parsedBotID,
	})
	if err != nil {
		return mapDBError(err)
	}
	if affected == 0 {
		return ErrNotFound
	}

	return tx.Commit(ctx)
}

// ListAsyncAgentJobs returns team bot jobs optionally filtered by botMemberID and status.
func (r *PostgresRepository) ListAsyncAgentJobs(ctx context.Context, params ListAsyncAgentJobsParams) ([]AsyncAgentJobRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return nil, ErrNotFound
	}
	botUUID, err := parseOptionalUUID(params.BotMemberID)
	if err != nil {
		return nil, ErrInvalidInput
	}
	var statusFilter pgtype.Text
	if strings.TrimSpace(params.Status) != "" {
		statusFilter = pgtype.Text{String: strings.TrimSpace(params.Status), Valid: true}
	}
	rows, err := r.queries.ListAsyncAgentJobs(ctx, sqlcdb.ListAsyncAgentJobsParams{
		TeamID:      parsedTeamID,
		BotMemberID: botUUID,
		Status:      statusFilter,
	})
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]AsyncAgentJobRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toAsyncAgentJobRecordFromList(row))
	}
	return out, nil
}

// GetAsyncAgentJob fetches a single async bot job scoped to teamID.
func (r *PostgresRepository) GetAsyncAgentJob(ctx context.Context, teamID, jobID string) (AsyncAgentJobRecord, error) {
	if r.queries == nil {
		return AsyncAgentJobRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return AsyncAgentJobRecord{}, ErrNotFound
	}
	parsedJobID, err := parseUUID(jobID)
	if err != nil {
		return AsyncAgentJobRecord{}, ErrNotFound
	}
	row, err := r.queries.GetAsyncAgentJob(ctx, sqlcdb.GetAsyncAgentJobParams{
		TeamID: parsedTeamID,
		ID:     parsedJobID,
	})
	if err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}
	return toAsyncAgentJobRecordFromGet(row), nil
}

// CreateAsyncAgentJob creates a queued bot job and links any associated task card assignee to the bot.
func (r *PostgresRepository) CreateAsyncAgentJob(ctx context.Context, params CreateAsyncAgentJobParams) (AsyncAgentJobRecord, error) {
	if r.pool == nil {
		return AsyncAgentJobRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return AsyncAgentJobRecord{}, ErrNotFound
	}
	parsedBotID, err := parseUUID(params.BotMemberID)
	if err != nil {
		return AsyncAgentJobRecord{}, ErrNotFound
	}
	parsedSponsorID, err := parseUUID(params.SponsorMemberID)
	if err != nil {
		return AsyncAgentJobRecord{}, ErrInvalidInput
	}
	taskUUID, err := parseOptionalUUID(params.TaskID)
	if err != nil {
		return AsyncAgentJobRecord{}, ErrInvalidInput
	}
	bugUUID, err := parseOptionalUUID(params.BugID)
	if err != nil {
		return AsyncAgentJobRecord{}, ErrInvalidInput
	}
	repoUUID, err := parseOptionalUUID(params.RepoID)
	if err != nil {
		return AsyncAgentJobRecord{}, ErrInvalidInput
	}
	depUUID, err := parseOptionalUUID(params.DependsOnJobID)
	if err != nil {
		return AsyncAgentJobRecord{}, ErrInvalidInput
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	if _, err := qtx.LockTeamSpaceForBots(ctx, parsedTeamID); err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}

	bot, err := qtx.GetTeamBotProfileForUpdate(ctx, sqlcdb.GetTeamBotProfileForUpdateParams{
		TeamID:   parsedTeamID,
		MemberID: parsedBotID,
	})
	if err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}
	if bot.Status == "paused" {
		return AsyncAgentJobRecord{}, ErrConflict
	}
	if bot.MonthlyBudgetCents > 0 {
		monthSpend, spendErr := qtx.GetBotMonthSpendCents(ctx, sqlcdb.GetBotMonthSpendCentsParams{
			TeamID:    parsedTeamID,
			MemberID:  parsedBotID,
			CreatedAt: toPgTimestamptz(botMonthStartUTC(params.Now)),
		})
		if spendErr != nil {
			return AsyncAgentJobRecord{}, mapDBError(spendErr)
		}
		if monthSpend >= int64(bot.MonthlyBudgetCents) {
			return AsyncAgentJobRecord{}, ErrBudgetExceeded
		}
	}

	jobID, err := qtx.CreateAsyncAgentJob(ctx, sqlcdb.CreateAsyncAgentJobParams{
		TeamID:          parsedTeamID,
		BotMemberID:     parsedBotID,
		SponsorMemberID: parsedSponsorID,
		TaskID:          taskUUID,
		BugID:           bugUUID,
		RepoID:          repoUUID,
		Title:           params.Title,
		Instructions:    params.Instructions,
		BaseBranch:      params.BaseBranch,
		WorkingBranch:   params.WorkingBranch,
		Priority:        params.Priority,
		QueuePosition:   params.QueuePosition,
		DependsOnJobID:  depUUID,
		TargetPaths:     nonNilStringSlice(params.TargetPaths),
	})
	if err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}

	if taskUUID.Valid {
		if err := qtx.LinkTaskCardToBot(ctx, sqlcdb.LinkTaskCardToBotParams{
			TeamID:           parsedTeamID,
			ID:               taskUUID,
			AssigneeMemberID: parsedBotID,
		}); err != nil {
			return AsyncAgentJobRecord{}, mapDBError(err)
		}
	}

	fullRow, err := qtx.GetAsyncAgentJob(ctx, sqlcdb.GetAsyncAgentJobParams{
		TeamID: parsedTeamID,
		ID:     jobID,
	})
	if err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}
	return toAsyncAgentJobRecordFromGet(fullRow), nil
}

// UpdateAsyncAgentJobWorkingBranch sets the working branch name on a bot job.
func (r *PostgresRepository) UpdateAsyncAgentJobWorkingBranch(ctx context.Context, teamID, jobID, workingBranch string) error {
	if r.queries == nil {
		return ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return ErrNotFound
	}
	parsedJobID, err := parseUUID(jobID)
	if err != nil {
		return ErrNotFound
	}
	if err := r.queries.UpdateAsyncAgentJobWorkingBranch(ctx, sqlcdb.UpdateAsyncAgentJobWorkingBranchParams{
		TeamID:        parsedTeamID,
		ID:            parsedJobID,
		WorkingBranch: workingBranch,
	}); err != nil {
		return mapDBError(err)
	}
	return nil
}

// UpdateAsyncAgentJobQueuePositions persists deterministic queue positions inside a single transaction.
func (r *PostgresRepository) UpdateAsyncAgentJobQueuePositions(ctx context.Context, teamID string, positions map[string]int32) error {
	if len(positions) == 0 {
		return nil
	}
	if r.pool == nil {
		return ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return ErrNotFound
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	ids := make([]string, 0, len(positions))
	for id := range positions {
		ids = append(ids, id)
	}
	slices.Sort(ids)

	for _, jobID := range ids {
		parsedJobID, parseErr := parseUUID(jobID)
		if parseErr != nil {
			continue
		}
		if err := qtx.UpdateAsyncAgentJobQueuePosition(ctx, sqlcdb.UpdateAsyncAgentJobQueuePositionParams{
			TeamID:        parsedTeamID,
			ID:            parsedJobID,
			QueuePosition: positions[jobID],
		}); err != nil {
			return mapDBError(err)
		}
	}

	return tx.Commit(ctx)
}

func refreshBotStatusTx(ctx context.Context, qtx *sqlcdb.Queries, teamID, botMemberID pgtype.UUID) error {
	bot, err := qtx.GetTeamBotProfileForUpdate(ctx, sqlcdb.GetTeamBotProfileForUpdateParams{
		TeamID:   teamID,
		MemberID: botMemberID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return mapDBError(err)
	}
	if bot.Status == "paused" {
		return nil
	}
	activeCnt, err := qtx.CountBotActiveJobs(ctx, sqlcdb.CountBotActiveJobsParams{
		TeamID:      teamID,
		BotMemberID: botMemberID,
	})
	if err != nil {
		return mapDBError(err)
	}
	nextStatus := "idle"
	if activeCnt > 0 {
		nextStatus = "running"
	}
	if bot.Status != nextStatus {
		if err := qtx.UpdateTeamBotProfileStatus(ctx, sqlcdb.UpdateTeamBotProfileStatusParams{
			TeamID:   teamID,
			MemberID: botMemberID,
			Status:   nextStatus,
		}); err != nil {
			return mapDBError(err)
		}
	}
	return nil
}

// validateBotJobPaths runs under the team row lock shared with hard-lane acquisition.
func validateBotJobPaths(ctx context.Context, q *sqlcdb.Queries, job sqlcdb.HymnAsyncAgentJob, branch string, paths []string, now time.Time) (bool, error) {
	if job.TaskID.Valid {
		assignee, err := q.LockBotTaskAssignee(ctx, sqlcdb.LockBotTaskAssigneeParams{TeamID: job.TeamID, ID: job.TaskID})
		if err != nil {
			return false, mapDBError(err)
		}
		if assignee.Valid && assignee != job.BotMemberID {
			return false, ErrConflict
		}
	}
	if len(paths) == 0 {
		return false, nil
	}
	enabled, err := q.IsCapabilityEnabled(ctx, sqlcdb.IsCapabilityEnabledParams{TeamID: job.TeamID, CapabilityKey: "file_lane_guard"})
	if err != nil || !enabled {
		return false, mapDBError(err)
	}
	claims, err := q.ListActiveFileLaneClaims(ctx, sqlcdb.ListActiveFileLaneClaimsParams{TeamID: job.TeamID, ExpiresAt: toPgTimestamptz(now)})
	if err != nil {
		return false, mapDBError(err)
	}
	for _, claim := range claims {
		if claim.LaneMode == "hard" && (claim.MemberID != job.BotMemberID || claim.BranchName != branch) && len(filelane.FindOverlaps(paths, claim.Paths)) > 0 {
			return false, ErrConflict
		}
	}
	return true, nil
}

// StartAsyncAgentJob atomically checks concurrency/dependency/bot status and starts a queued job.
func (r *PostgresRepository) StartAsyncAgentJob(ctx context.Context, params StartAsyncAgentJobParams) (AsyncAgentJobRecord, error) {
	if r.pool == nil {
		return AsyncAgentJobRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return AsyncAgentJobRecord{}, ErrNotFound
	}
	parsedJobID, err := parseUUID(params.JobID)
	if err != nil {
		return AsyncAgentJobRecord{}, ErrNotFound
	}
	claimUUID, err := parseOptionalUUID(params.FileLaneClaimID)
	if err != nil {
		return AsyncAgentJobRecord{}, ErrInvalidInput
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	if _, err := qtx.LockTeamSpaceForBots(ctx, parsedTeamID); err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}

	job, err := qtx.GetAsyncAgentJobForUpdate(ctx, sqlcdb.GetAsyncAgentJobForUpdateParams{
		TeamID: parsedTeamID,
		ID:     parsedJobID,
	})
	if err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}
	if job.Status != "queued" {
		return AsyncAgentJobRecord{}, ErrConflict
	}

	bot, err := qtx.GetTeamBotProfileForUpdate(ctx, sqlcdb.GetTeamBotProfileForUpdateParams{
		TeamID:   parsedTeamID,
		MemberID: job.BotMemberID,
	})
	if err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}
	if bot.Status == "paused" {
		return AsyncAgentJobRecord{}, ErrConflict
	}

	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if bot.MonthlyBudgetCents > 0 {
		monthSpend, spendErr := qtx.GetBotMonthSpendCents(ctx, sqlcdb.GetBotMonthSpendCentsParams{
			TeamID:    parsedTeamID,
			MemberID:  job.BotMemberID,
			CreatedAt: toPgTimestamptz(botMonthStartUTC(now)),
		})
		if spendErr != nil {
			return AsyncAgentJobRecord{}, mapDBError(spendErr)
		}
		if monthSpend >= int64(bot.MonthlyBudgetCents) {
			return AsyncAgentJobRecord{}, ErrBudgetExceeded
		}
	}

	activeCnt, err := qtx.CountBotActiveJobs(ctx, sqlcdb.CountBotActiveJobsParams{
		TeamID:      parsedTeamID,
		BotMemberID: job.BotMemberID,
	})
	if err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}
	if activeCnt >= bot.MaxConcurrentJobs {
		return AsyncAgentJobRecord{}, ErrConflict
	}

	if job.DependsOnJobID.Valid {
		dep, depErr := qtx.GetAsyncAgentJob(ctx, sqlcdb.GetAsyncAgentJobParams{
			TeamID: parsedTeamID,
			ID:     job.DependsOnJobID,
		})
		if depErr != nil || dep.Status != "pr_opened" {
			return AsyncAgentJobRecord{}, ErrConflict
		}
	}

	laneEnabled, err := validateBotJobPaths(ctx, qtx, job, params.WorkingBranch, job.TargetPaths, now)
	if err != nil {
		return AsyncAgentJobRecord{}, err
	}
	if laneEnabled && !claimUUID.Valid {
		claim, insErr := qtx.InsertFileLaneClaim(ctx, sqlcdb.InsertFileLaneClaimParams{
			TeamID: job.TeamID, MemberID: job.BotMemberID, TaskID: job.TaskID, BranchName: params.WorkingBranch,
			LaneMode: "soft", Paths: job.TargetPaths, HarnessType: bot.HarnessType, LastHeartbeatAt: toPgTimestamptz(now), ExpiresAt: toPgTimestamptz(now.Add(2 * time.Hour)),
		})
		if insErr != nil {
			return AsyncAgentJobRecord{}, mapDBError(insErr)
		}
		claimUUID = claim.ID
	}

	if err := qtx.StartAsyncAgentJob(ctx, sqlcdb.StartAsyncAgentJobParams{
		TeamID:          parsedTeamID,
		ID:              parsedJobID,
		WorkingBranch:   params.WorkingBranch,
		FileLaneClaimID: claimUUID,
		StartedAt:       toPgTimestamptz(now),
	}); err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}

	if err := qtx.UpdateTeamBotProfileStatus(ctx, sqlcdb.UpdateTeamBotProfileStatusParams{
		TeamID:   parsedTeamID,
		MemberID: job.BotMemberID,
		Status:   "running",
	}); err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}

	fullRow, err := qtx.GetAsyncAgentJob(ctx, sqlcdb.GetAsyncAgentJobParams{
		TeamID: parsedTeamID,
		ID:     parsedJobID,
	})
	if err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}
	return toAsyncAgentJobRecordFromGet(fullRow), nil
}

// StopAsyncAgentJob cancels an active or queued job, releases its file-lane claim, and refreshes bot status.
func (r *PostgresRepository) StopAsyncAgentJob(ctx context.Context, params StopAsyncAgentJobParams) (AsyncAgentJobRecord, error) {
	if r.pool == nil {
		return AsyncAgentJobRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return AsyncAgentJobRecord{}, ErrNotFound
	}
	parsedJobID, err := parseUUID(params.JobID)
	if err != nil {
		return AsyncAgentJobRecord{}, ErrNotFound
	}
	cancelledByUUID, err := parseOptionalUUID(params.CancelledByMemberID)
	if err != nil {
		return AsyncAgentJobRecord{}, ErrInvalidInput
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	if _, err := qtx.LockTeamSpaceForBots(ctx, parsedTeamID); err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}

	job, err := qtx.GetAsyncAgentJobForUpdate(ctx, sqlcdb.GetAsyncAgentJobForUpdateParams{
		TeamID: parsedTeamID,
		ID:     parsedJobID,
	})
	if err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}
	if job.Status != "queued" && job.Status != "running" && job.Status != "validating_pr" {
		return AsyncAgentJobRecord{}, ErrConflict
	}

	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	if err := qtx.StopAsyncAgentJob(ctx, sqlcdb.StopAsyncAgentJobParams{
		TeamID:              parsedTeamID,
		ID:                  parsedJobID,
		StatusDetail:        params.Detail,
		CancelledByMemberID: cancelledByUUID,
		FinishedAt:          toPgTimestamptz(now),
	}); err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}

	if job.FileLaneClaimID.Valid {
		if _, err := qtx.DeleteFileLaneClaim(ctx, sqlcdb.DeleteFileLaneClaimParams{
			TeamID: parsedTeamID,
			ID:     job.FileLaneClaimID,
		}); err != nil {
			return AsyncAgentJobRecord{}, mapDBError(err)
		}
	}

	if err := refreshBotStatusTx(ctx, qtx, parsedTeamID, job.BotMemberID); err != nil {
		return AsyncAgentJobRecord{}, err
	}

	fullRow, err := qtx.GetAsyncAgentJob(ctx, sqlcdb.GetAsyncAgentJobParams{
		TeamID: parsedTeamID,
		ID:     parsedJobID,
	})
	if err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}
	return toAsyncAgentJobRecordFromGet(fullRow), nil
}

// CompleteAsyncAgentJobConflict transitions an active job to conflict_handoff, links the sanitized snapshot, and releases the lane claim.
func (r *PostgresRepository) CompleteAsyncAgentJobConflict(ctx context.Context, params CompleteAsyncAgentJobConflictParams) (AsyncAgentJobRecord, error) {
	if r.pool == nil {
		return AsyncAgentJobRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return AsyncAgentJobRecord{}, ErrNotFound
	}
	parsedJobID, err := parseUUID(params.JobID)
	if err != nil {
		return AsyncAgentJobRecord{}, ErrNotFound
	}
	snapshotUUID, err := parseOptionalUUID(params.SnapshotID)
	if err != nil {
		return AsyncAgentJobRecord{}, ErrInvalidInput
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	if _, err := qtx.LockTeamSpaceForBots(ctx, parsedTeamID); err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}

	job, err := qtx.GetAsyncAgentJobForUpdate(ctx, sqlcdb.GetAsyncAgentJobForUpdateParams{
		TeamID: parsedTeamID,
		ID:     parsedJobID,
	})
	if err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}
	if job.Status != "running" && job.Status != "validating_pr" {
		return AsyncAgentJobRecord{}, ErrConflict
	}
	if job.RuleViolationBlocked {
		return AsyncAgentJobRecord{}, ErrConflict
	}

	if params.Snapshot != nil {
		snapRec, snapErr := createWorkspaceSnapshotWithQueries(ctx, qtx, *params.Snapshot)
		if snapErr != nil {
			return AsyncAgentJobRecord{}, snapErr
		}
		parsedSnapUUID, snapParseErr := parseOptionalUUID(snapRec.ID)
		if snapParseErr != nil {
			return AsyncAgentJobRecord{}, ErrInvalidInput
		}
		snapshotUUID = parsedSnapUUID
	}

	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	affected, err := qtx.CompleteAsyncAgentJobConflict(ctx, sqlcdb.CompleteAsyncAgentJobConflictParams{
		TeamID:       parsedTeamID,
		ID:           parsedJobID,
		StatusDetail: params.Detail,
		SnapshotID:   snapshotUUID,
		TouchedPaths: nonNilStringSlice(params.TouchedPaths),
		FinishedAt:   toPgTimestamptz(now),
	})
	if err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}
	if affected == 0 {
		return AsyncAgentJobRecord{}, ErrConflict
	}

	if job.FileLaneClaimID.Valid {
		if _, err := qtx.DeleteFileLaneClaim(ctx, sqlcdb.DeleteFileLaneClaimParams{
			TeamID: parsedTeamID,
			ID:     job.FileLaneClaimID,
		}); err != nil {
			return AsyncAgentJobRecord{}, mapDBError(err)
		}
	}

	if err := refreshBotStatusTx(ctx, qtx, parsedTeamID, job.BotMemberID); err != nil {
		return AsyncAgentJobRecord{}, err
	}

	fullRow, err := qtx.GetAsyncAgentJob(ctx, sqlcdb.GetAsyncAgentJobParams{
		TeamID: parsedTeamID,
		ID:     parsedJobID,
	})
	if err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}
	return toAsyncAgentJobRecordFromGet(fullRow), nil
}

// CompleteAsyncAgentJobPR records a verified remote PR receipt, updates any linked task card to in_review, releases the lane claim, and refreshes bot status.
func (r *PostgresRepository) CompleteAsyncAgentJobPR(ctx context.Context, params CompleteAsyncAgentJobPRParams) (AsyncAgentJobRecord, error) {
	if r.pool == nil {
		return AsyncAgentJobRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return AsyncAgentJobRecord{}, ErrNotFound
	}
	parsedJobID, err := parseUUID(params.JobID)
	if err != nil {
		return AsyncAgentJobRecord{}, ErrNotFound
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	if _, err := qtx.LockTeamSpaceForBots(ctx, parsedTeamID); err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}

	job, err := qtx.GetAsyncAgentJobForUpdate(ctx, sqlcdb.GetAsyncAgentJobForUpdateParams{
		TeamID: parsedTeamID,
		ID:     parsedJobID,
	})
	if err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}
	if job.Status != "running" && job.Status != "validating_pr" {
		return AsyncAgentJobRecord{}, ErrConflict
	}
	if job.RuleViolationBlocked {
		return AsyncAgentJobRecord{}, ErrConflict
	}

	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	if _, err := validateBotJobPaths(ctx, qtx, job, job.WorkingBranch, params.TouchedPaths, now); err != nil {
		return AsyncAgentJobRecord{}, err
	}

	affected, err := qtx.CompleteAsyncAgentJobPR(ctx, sqlcdb.CompleteAsyncAgentJobPRParams{
		TeamID:       parsedTeamID,
		ID:           parsedJobID,
		StatusDetail: params.Detail,
		PrNumber:     params.PRNumber,
		PrUrl:        params.PRURL,
		PrCommitSha:  params.PRCommitSHA,
		TouchedPaths: nonNilStringSlice(params.TouchedPaths),
		FinishedAt:   toPgTimestamptz(now),
	})
	if err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}
	if affected == 0 {
		return AsyncAgentJobRecord{}, ErrConflict
	}

	if job.TaskID.Valid {
		if err := qtx.CompleteTaskCardForBotPR(ctx, sqlcdb.CompleteTaskCardForBotPRParams{
			TeamID:     parsedTeamID,
			ID:         job.TaskID,
			BranchName: job.WorkingBranch,
			PrUrl:      params.PRURL,
		}); err != nil {
			return AsyncAgentJobRecord{}, mapDBError(err)
		}
	}

	if job.FileLaneClaimID.Valid {
		if _, err := qtx.DeleteFileLaneClaim(ctx, sqlcdb.DeleteFileLaneClaimParams{
			TeamID: parsedTeamID,
			ID:     job.FileLaneClaimID,
		}); err != nil {
			return AsyncAgentJobRecord{}, mapDBError(err)
		}
	}

	if err := refreshBotStatusTx(ctx, qtx, parsedTeamID, job.BotMemberID); err != nil {
		return AsyncAgentJobRecord{}, err
	}

	fullRow, err := qtx.GetAsyncAgentJob(ctx, sqlcdb.GetAsyncAgentJobParams{
		TeamID: parsedTeamID,
		ID:     parsedJobID,
	})
	if err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}
	return toAsyncAgentJobRecordFromGet(fullRow), nil
}

// MarkAsyncAgentJobRuleViolation atomically flags a bot job as rule-violation blocked, transitions it to
// terminal failed state, releases its file-lane claim, and refreshes bot status so no slot or claim leaks.
func (r *PostgresRepository) MarkAsyncAgentJobRuleViolation(ctx context.Context, teamID, jobID, detail string, touchedPaths []string) (AsyncAgentJobRecord, error) {
	if r.pool == nil {
		return AsyncAgentJobRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return AsyncAgentJobRecord{}, ErrNotFound
	}
	parsedJobID, err := parseUUID(jobID)
	if err != nil {
		return AsyncAgentJobRecord{}, ErrNotFound
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)
	if _, err := qtx.LockTeamSpaceForBots(ctx, parsedTeamID); err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}

	job, err := qtx.GetAsyncAgentJobForUpdate(ctx, sqlcdb.GetAsyncAgentJobForUpdateParams{
		TeamID: parsedTeamID,
		ID:     parsedJobID,
	})
	if err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}

	now := time.Now().UTC()
	if job.Status != "running" && job.Status != "validating_pr" {
		return AsyncAgentJobRecord{}, ErrConflict
	}
	if err := qtx.MarkAsyncAgentJobRuleViolation(ctx, sqlcdb.MarkAsyncAgentJobRuleViolationParams{
		TeamID:       parsedTeamID,
		ID:           parsedJobID,
		StatusDetail: detail,
		TouchedPaths: nonNilStringSlice(touchedPaths),
		FinishedAt:   toPgTimestamptz(now),
	}); err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}

	if job.FileLaneClaimID.Valid {
		if _, err := qtx.DeleteFileLaneClaim(ctx, sqlcdb.DeleteFileLaneClaimParams{
			TeamID: parsedTeamID,
			ID:     job.FileLaneClaimID,
		}); err != nil {
			return AsyncAgentJobRecord{}, mapDBError(err)
		}
	}

	if err := refreshBotStatusTx(ctx, qtx, parsedTeamID, job.BotMemberID); err != nil {
		return AsyncAgentJobRecord{}, err
	}

	row, err := qtx.GetAsyncAgentJob(ctx, sqlcdb.GetAsyncAgentJobParams{
		TeamID: parsedTeamID,
		ID:     parsedJobID,
	})
	if err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return AsyncAgentJobRecord{}, mapDBError(err)
	}
	return toAsyncAgentJobRecordFromGet(row), nil
}

// ListRuleProposals lists rule change proposals for a team space optionally filtered by status.
func (r *PostgresRepository) ListRuleProposals(ctx context.Context, teamID, status string) ([]RuleProposalRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return nil, ErrNotFound
	}
	var statusFilter pgtype.Text
	if strings.TrimSpace(status) != "" {
		statusFilter = pgtype.Text{String: strings.TrimSpace(status), Valid: true}
	}
	rows, err := r.queries.ListRuleProposals(ctx, sqlcdb.ListRuleProposalsParams{
		TeamID: parsedTeamID,
		Status: statusFilter,
	})
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]RuleProposalRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toRuleProposalRecordFromList(row))
	}
	return out, nil
}

// GetRuleProposal fetches a single rule proposal scoped to teamID.
func (r *PostgresRepository) GetRuleProposal(ctx context.Context, teamID, proposalID string) (RuleProposalRecord, error) {
	if r.queries == nil {
		return RuleProposalRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return RuleProposalRecord{}, ErrNotFound
	}
	parsedProposalID, err := parseUUID(proposalID)
	if err != nil {
		return RuleProposalRecord{}, ErrNotFound
	}
	row, err := r.queries.GetRuleProposal(ctx, sqlcdb.GetRuleProposalParams{
		TeamID: parsedTeamID,
		ID:     parsedProposalID,
	})
	if err != nil {
		return RuleProposalRecord{}, mapDBError(err)
	}
	return toRuleProposalRecordFromGet(row), nil
}

// CreateRuleProposal creates a pending rule proposal for human maintainer review.
func (r *PostgresRepository) CreateRuleProposal(ctx context.Context, params CreateRuleProposalParams) (RuleProposalRecord, error) {
	if r.queries == nil {
		return RuleProposalRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return RuleProposalRecord{}, ErrNotFound
	}
	botUUID, err := parseOptionalUUID(params.BotMemberID)
	if err != nil {
		return RuleProposalRecord{}, ErrInvalidInput
	}
	jobUUID, err := parseOptionalUUID(params.JobID)
	if err != nil {
		return RuleProposalRecord{}, ErrInvalidInput
	}
	proposalID, err := r.queries.CreateRuleProposal(ctx, sqlcdb.CreateRuleProposalParams{
		TeamID:      parsedTeamID,
		BotMemberID: botUUID,
		JobID:       jobUUID,
		TargetFile:  params.TargetFile,
		Summary:     params.Summary,
		DiffSnippet: params.DiffSnippet,
		Rationale:   params.Rationale,
	})
	if err != nil {
		return RuleProposalRecord{}, mapDBError(err)
	}
	row, err := r.queries.GetRuleProposal(ctx, sqlcdb.GetRuleProposalParams{
		TeamID: parsedTeamID,
		ID:     proposalID,
	})
	if err != nil {
		return RuleProposalRecord{}, mapDBError(err)
	}
	return toRuleProposalRecordFromGet(row), nil
}

// DecideRuleProposal atomically transitions a pending rule proposal to accepted or rejected under FOR UPDATE.
func (r *PostgresRepository) DecideRuleProposal(ctx context.Context, params DecideRuleProposalParams) (RuleProposalRecord, error) {
	if r.pool == nil {
		return RuleProposalRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return RuleProposalRecord{}, ErrNotFound
	}
	parsedProposalID, err := parseUUID(params.ProposalID)
	if err != nil {
		return RuleProposalRecord{}, ErrNotFound
	}
	decidedByUUID, err := parseUUID(params.DecidedByMemberID)
	if err != nil {
		return RuleProposalRecord{}, ErrInvalidInput
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return RuleProposalRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	locked, err := qtx.GetRuleProposalForUpdate(ctx, sqlcdb.GetRuleProposalForUpdateParams{
		TeamID: parsedTeamID,
		ID:     parsedProposalID,
	})
	if err != nil {
		return RuleProposalRecord{}, mapDBError(err)
	}
	if locked.Status != "pending" {
		return RuleProposalRecord{}, ErrConflict
	}

	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	if _, err := qtx.DecideRuleProposal(ctx, sqlcdb.DecideRuleProposalParams{
		TeamID:            parsedTeamID,
		ID:                parsedProposalID,
		Status:            params.Decision,
		DecidedByMemberID: decidedByUUID,
		DecisionNote:      params.DecisionNote,
		DecidedAt:         toPgTimestamptz(now),
	}); err != nil {
		return RuleProposalRecord{}, mapDBError(err)
	}

	fullRow, err := qtx.GetRuleProposal(ctx, sqlcdb.GetRuleProposalParams{
		TeamID: parsedTeamID,
		ID:     parsedProposalID,
	})
	if err != nil {
		return RuleProposalRecord{}, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return RuleProposalRecord{}, mapDBError(err)
	}
	return toRuleProposalRecordFromGet(fullRow), nil
}
