package store

import (
	"context"
	"errors"

	"github.com/hymn-dev/hymn/apps/server/internal/store/sqlcdb"
	"github.com/jackc/pgx/v5"
)

// ListPipelineRuns lists pipeline runs and their stages scoped to a team space.
func (r *PostgresRepository) ListPipelineRuns(ctx context.Context, teamID string) ([]PipelineRunRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return []PipelineRunRecord{}, nil
	}

	runRows, err := r.queries.ListPipelineRuns(ctx, parsedTeamID)
	if err != nil {
		return nil, mapDBError(err)
	}
	stageRows, err := r.queries.ListPipelineStagesForTeam(ctx, parsedTeamID)
	if err != nil {
		return nil, mapDBError(err)
	}

	stagesByRun := make(map[string][]PipelineStageRecord)
	for _, st := range stageRows {
		runID := formatUUID(st.RunID)
		stagesByRun[runID] = append(stagesByRun[runID], toPipelineStageRecord(st))
	}

	out := make([]PipelineRunRecord, 0, len(runRows))
	for _, row := range runRows {
		runID := formatUUID(row.ID)
		stages := stagesByRun[runID]
		if stages == nil {
			stages = []PipelineStageRecord{}
		}
		out = append(out, toPipelineRunRecord(row, stages))
	}
	return out, nil
}

// GetPipelineRun loads a single pipeline run and its stages scoped to a team space.
func (r *PostgresRepository) GetPipelineRun(ctx context.Context, teamID, runID string) (PipelineRunRecord, error) {
	if r.queries == nil {
		return PipelineRunRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return PipelineRunRecord{}, ErrNotFound
	}
	parsedRunID, err := parseUUID(runID)
	if err != nil {
		return PipelineRunRecord{}, ErrNotFound
	}

	row, err := r.queries.GetPipelineRun(ctx, sqlcdb.GetPipelineRunParams{
		TeamID: parsedTeamID,
		ID:     parsedRunID,
	})
	if err != nil {
		return PipelineRunRecord{}, mapDBError(err)
	}
	stageRows, err := r.queries.ListPipelineStagesByRun(ctx, sqlcdb.ListPipelineStagesByRunParams{
		TeamID: parsedTeamID,
		RunID:  parsedRunID,
	})
	if err != nil {
		return PipelineRunRecord{}, mapDBError(err)
	}
	stages := make([]PipelineStageRecord, 0, len(stageRows))
	for _, st := range stageRows {
		stages = append(stages, toPipelineStageRecord(st))
	}
	return toPipelineRunRecord(row, stages), nil
}

// CreatePipelineRun transactionally creates a pipeline run and its initial stages.
func (r *PostgresRepository) CreatePipelineRun(ctx context.Context, params CreatePipelineRunParams) (PipelineRunRecord, error) {
	if r.pool == nil {
		return PipelineRunRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return PipelineRunRecord{}, ErrNotFound
	}
	repoUUID, err := parseOptionalUUID(params.RepoID)
	if err != nil {
		return PipelineRunRecord{}, ErrInvalidInput
	}
	memberUUID, err := parseOptionalUUID(params.TriggeredByMemberID)
	if err != nil {
		return PipelineRunRecord{}, ErrInvalidInput
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return PipelineRunRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	if repoUUID.Valid {
		if _, repoErr := qtx.GetGitRepository(ctx, sqlcdb.GetGitRepositoryParams{
			TeamID: parsedTeamID,
			ID:     repoUUID,
		}); repoErr != nil {
			if errors.Is(repoErr, pgx.ErrNoRows) {
				return PipelineRunRecord{}, ErrNotFound
			}
			return PipelineRunRecord{}, mapDBError(repoErr)
		}
	}

	initialStages := make([]PipelineStageRecord, 0, len(params.Stages))
	for _, st := range params.Stages {
		initialStages = append(initialStages, PipelineStageRecord{
			Status: defaultNonEmpty(st.Status, "pending"),
		})
	}
	initialStatus := ComputePipelineRunStatus(initialStages)

	runRow, err := qtx.CreatePipelineRun(ctx, sqlcdb.CreatePipelineRunParams{
		TeamID:              parsedTeamID,
		RepoID:              repoUUID,
		BranchName:          params.BranchName,
		BaseBranch:          defaultNonEmpty(params.BaseBranch, "main"),
		CommitSha:           params.CommitSHA,
		Status:              initialStatus,
		TriggerSource:       defaultNonEmpty(params.TriggerSource, "manual"),
		RawConfigYaml:       params.RawConfigYAML,
		TriggeredByMemberID: memberUUID,
	})
	if err != nil {
		return PipelineRunRecord{}, mapDBError(err)
	}

	stages := make([]PipelineStageRecord, 0, len(params.Stages))
	for _, st := range params.Stages {
		stRow, stErr := qtx.InsertPipelineStage(ctx, sqlcdb.InsertPipelineStageParams{
			RunID:        runRow.ID,
			StageKey:     st.StageKey,
			Label:        st.Label,
			Position:     st.Position,
			Status:       defaultNonEmpty(st.Status, "pending"),
			Summary:      st.Summary,
			RawLog:       st.RawLog,
			MetadataJson: defaultNonEmpty(st.MetadataJSON, "{}"),
		})
		if stErr != nil {
			return PipelineRunRecord{}, mapDBError(stErr)
		}
		stages = append(stages, toPipelineStageRecord(stRow))
	}

	if err := tx.Commit(ctx); err != nil {
		return PipelineRunRecord{}, mapDBError(err)
	}
	return toPipelineRunRecord(runRow, stages), nil
}

// UpdatePipelineStage atomically updates a stage within a team-scoped pipeline run and recomputes the run status.
func (r *PostgresRepository) UpdatePipelineStage(ctx context.Context, params UpdatePipelineStageParams) (PipelineRunRecord, error) {
	if r.pool == nil {
		return PipelineRunRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return PipelineRunRecord{}, ErrNotFound
	}
	parsedRunID, err := parseUUID(params.RunID)
	if err != nil {
		return PipelineRunRecord{}, ErrNotFound
	}
	parsedStageID, err := parseUUID(params.StageID)
	if err != nil {
		return PipelineRunRecord{}, ErrNotFound
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return PipelineRunRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	if _, err := qtx.GetPipelineRunForUpdate(ctx, sqlcdb.GetPipelineRunForUpdateParams{
		TeamID: parsedTeamID,
		ID:     parsedRunID,
	}); err != nil {
		return PipelineRunRecord{}, mapDBError(err)
	}

	existing, err := qtx.GetPipelineStageForTeam(ctx, sqlcdb.GetPipelineStageForTeamParams{
		TeamID: parsedTeamID,
		RunID:  parsedRunID,
		ID:     parsedStageID,
	})
	if err != nil {
		return PipelineRunRecord{}, mapDBError(err)
	}

	nextStatus := existing.Status
	if params.HasStatus {
		nextStatus = params.Status
	}
	nextSummary := existing.Summary
	if params.HasSummary {
		nextSummary = params.Summary
	}
	nextRawLog := existing.RawLog
	if params.HasRawLog {
		nextRawLog = params.RawLog
	}
	nextMeta := existing.MetadataJson
	if params.HasMetadataJSON {
		nextMeta = defaultNonEmpty(params.MetadataJSON, "{}")
	}

	if _, err := qtx.UpdatePipelineStage(ctx, sqlcdb.UpdatePipelineStageParams{
		TeamID:       parsedTeamID,
		RunID:        parsedRunID,
		Status:       nextStatus,
		Summary:      nextSummary,
		RawLog:       nextRawLog,
		MetadataJson: nextMeta,
		ID:           parsedStageID,
	}); err != nil {
		return PipelineRunRecord{}, mapDBError(err)
	}

	stageRows, err := qtx.ListPipelineStagesByRun(ctx, sqlcdb.ListPipelineStagesByRunParams{
		TeamID: parsedTeamID,
		RunID:  parsedRunID,
	})
	if err != nil {
		return PipelineRunRecord{}, mapDBError(err)
	}
	stages := make([]PipelineStageRecord, 0, len(stageRows))
	for _, st := range stageRows {
		stages = append(stages, toPipelineStageRecord(st))
	}

	runRow, err := qtx.UpdatePipelineRunStatus(ctx, sqlcdb.UpdatePipelineRunStatusParams{
		TeamID: parsedTeamID,
		ID:     parsedRunID,
		Status: ComputePipelineRunStatus(stages),
	})
	if err != nil {
		return PipelineRunRecord{}, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return PipelineRunRecord{}, mapDBError(err)
	}
	return toPipelineRunRecord(runRow, stages), nil
}

// UpdatePipelineStageByKey updates a named stage on a team-scoped pipeline run and recomputes the run status.
func (r *PostgresRepository) UpdatePipelineStageByKey(ctx context.Context, params UpdatePipelineStageByKeyParams) (PipelineRunRecord, error) {
	if r.pool == nil {
		return PipelineRunRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return PipelineRunRecord{}, ErrNotFound
	}
	parsedRunID, err := parseUUID(params.RunID)
	if err != nil {
		return PipelineRunRecord{}, ErrNotFound
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return PipelineRunRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	if _, err := qtx.GetPipelineRunForUpdate(ctx, sqlcdb.GetPipelineRunForUpdateParams{
		TeamID: parsedTeamID,
		ID:     parsedRunID,
	}); err != nil {
		return PipelineRunRecord{}, mapDBError(err)
	}

	_, updErr := qtx.UpdatePipelineStageByKey(ctx, sqlcdb.UpdatePipelineStageByKeyParams{
		TeamID:       parsedTeamID,
		RunID:        parsedRunID,
		Status:       defaultNonEmpty(params.Status, "pending"),
		Summary:      params.Summary,
		RawLog:       params.RawLog,
		MetadataJson: defaultNonEmpty(params.MetadataJSON, "{}"),
		StageKey:     params.StageKey,
	})
	if updErr != nil {
		return PipelineRunRecord{}, mapDBError(updErr)
	}

	stageRows, err := qtx.ListPipelineStagesByRun(ctx, sqlcdb.ListPipelineStagesByRunParams{
		TeamID: parsedTeamID,
		RunID:  parsedRunID,
	})
	if err != nil {
		return PipelineRunRecord{}, mapDBError(err)
	}
	stages := make([]PipelineStageRecord, 0, len(stageRows))
	for _, st := range stageRows {
		stages = append(stages, toPipelineStageRecord(st))
	}

	runRow, err := qtx.UpdatePipelineRunStatus(ctx, sqlcdb.UpdatePipelineRunStatusParams{
		TeamID: parsedTeamID,
		ID:     parsedRunID,
		Status: ComputePipelineRunStatus(stages),
	})
	if err != nil {
		return PipelineRunRecord{}, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return PipelineRunRecord{}, mapDBError(err)
	}
	return toPipelineRunRecord(runRow, stages), nil
}

// CreateDCOCheckResult persists a DCO check result scoped to a team space.
func (r *PostgresRepository) CreateDCOCheckResult(ctx context.Context, params CreateDCOCheckResultParams) (DCOCheckResultRecord, error) {
	if r.queries == nil {
		return DCOCheckResultRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return DCOCheckResultRecord{}, ErrNotFound
	}
	repoUUID, err := parseOptionalUUID(params.RepoID)
	if err != nil {
		return DCOCheckResultRecord{}, ErrInvalidInput
	}
	runUUID, err := parseOptionalUUID(params.RunID)
	if err != nil {
		return DCOCheckResultRecord{}, ErrInvalidInput
	}

	row, err := r.queries.CreateDCOCheckResult(ctx, sqlcdb.CreateDCOCheckResultParams{
		CommitSha:           params.CommitSHA,
		TeamID:              parsedTeamID,
		RepoID:              repoUUID,
		RunID:               runUUID,
		BranchName:          params.BranchName,
		BaseBranch:          defaultNonEmpty(params.BaseBranch, "main"),
		Passed:              params.Passed,
		TotalCommits:        params.TotalCommits,
		UnsignedCommitsJson: defaultNonEmpty(params.UnsignedCommitsJSON, "[]"),
	})
	if err != nil {
		return DCOCheckResultRecord{}, mapDBError(err)
	}
	return toDCOCheckResultRecord(row), nil
}

// ListDCOCheckResults lists DCO check results for a team space ordered newest first.
func (r *PostgresRepository) ListDCOCheckResults(ctx context.Context, teamID string) ([]DCOCheckResultRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return []DCOCheckResultRecord{}, nil
	}
	rows, err := r.queries.ListDCOCheckResults(ctx, parsedTeamID)
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]DCOCheckResultRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toDCOCheckResultRecord(row))
	}
	return out, nil
}

func toPipelineStageRecord(row sqlcdb.HymnPipelineStage) PipelineStageRecord {
	return PipelineStageRecord{
		ID:           formatUUID(row.ID),
		RunID:        formatUUID(row.RunID),
		StageKey:     row.StageKey,
		Label:        row.Label,
		Position:     row.Position,
		Status:       row.Status,
		Summary:      row.Summary,
		RawLog:       row.RawLog,
		MetadataJSON: defaultNonEmpty(row.MetadataJson, "{}"),
		UpdatedAt:    row.UpdatedAt.Time,
	}
}

func toPipelineRunRecord(row sqlcdb.HymnPipelineRun, stages []PipelineStageRecord) PipelineRunRecord {
	return PipelineRunRecord{
		ID:                  formatUUID(row.ID),
		TeamID:              formatUUID(row.TeamID),
		RepoID:              formatUUID(row.RepoID),
		BranchName:          row.BranchName,
		BaseBranch:          row.BaseBranch,
		CommitSHA:           row.CommitSha,
		Status:              row.Status,
		TriggerSource:       row.TriggerSource,
		RawConfigYAML:       row.RawConfigYaml,
		TriggeredByMemberID: formatUUID(row.TriggeredByMemberID),
		Stages:              stages,
		CreatedAt:           row.CreatedAt.Time,
		UpdatedAt:           row.UpdatedAt.Time,
	}
}

func toDCOCheckResultRecord(row sqlcdb.HymnDcoCheckResult) DCOCheckResultRecord {
	return DCOCheckResultRecord{
		CommitSHA:           row.CommitSha,
		ID:                  formatUUID(row.ID),
		TeamID:              formatUUID(row.TeamID),
		RepoID:              formatUUID(row.RepoID),
		RunID:               formatUUID(row.RunID),
		BranchName:          row.BranchName,
		BaseBranch:          row.BaseBranch,
		Passed:              row.Passed,
		TotalCommits:        row.TotalCommits,
		UnsignedCommitsJSON: defaultNonEmpty(row.UnsignedCommitsJson, "[]"),
		CheckedAt:           row.CheckedAt.Time,
	}
}
