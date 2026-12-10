package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/store/sqlcdb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ReorderPipelineStages atomically reorders all stages of a team pipeline run.
func (r *PostgresRepository) ReorderPipelineStages(ctx context.Context, params ReorderPipelineStagesParams) (PipelineRunRecord, error) {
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

	runRow, err := qtx.GetPipelineRunForUpdate(ctx, sqlcdb.GetPipelineRunForUpdateParams{
		TeamID: parsedTeamID,
		ID:     parsedRunID,
	})
	if err != nil {
		return PipelineRunRecord{}, mapDBError(err)
	}

	existingRows, err := qtx.ListPipelineStagesByRun(ctx, sqlcdb.ListPipelineStagesByRunParams{
		TeamID: parsedTeamID,
		RunID:  parsedRunID,
	})
	if err != nil {
		return PipelineRunRecord{}, mapDBError(err)
	}
	if len(params.StageIDs) != len(existingRows) {
		return PipelineRunRecord{}, fmt.Errorf("%w: stageIds must include every stage in the pipeline run", ErrInvalidInput)
	}

	existingSet := make(map[string]pgtype.UUID, len(existingRows))
	for _, st := range existingRows {
		existingSet[formatUUID(st.ID)] = st.ID
	}
	seen := make(map[string]bool, len(params.StageIDs))
	orderedUUIDs := make([]pgtype.UUID, 0, len(params.StageIDs))
	for _, rawID := range params.StageIDs {
		trimmed := strings.TrimSpace(rawID)
		uid, ok := existingSet[trimmed]
		if !ok || seen[trimmed] {
			return PipelineRunRecord{}, fmt.Errorf("%w: stageIds must be an exact permutation of existing stage IDs", ErrInvalidInput)
		}
		seen[trimmed] = true
		orderedUUIDs = append(orderedUUIDs, uid)
	}

	for pos, stageUUID := range orderedUUIDs {
		if _, err := qtx.UpdatePipelineStagePosition(ctx, sqlcdb.UpdatePipelineStagePositionParams{
			TeamID:   parsedTeamID,
			RunID:    parsedRunID,
			Position: int32(pos),
			ID:       stageUUID,
		}); err != nil {
			return PipelineRunRecord{}, mapDBError(err)
		}
	}

	updatedRows, err := qtx.ListPipelineStagesByRun(ctx, sqlcdb.ListPipelineStagesByRunParams{
		TeamID: parsedTeamID,
		RunID:  parsedRunID,
	})
	if err != nil {
		return PipelineRunRecord{}, mapDBError(err)
	}
	stages := make([]PipelineStageRecord, 0, len(updatedRows))
	for _, st := range updatedRows {
		stages = append(stages, toPipelineStageRecord(st))
	}

	if err := tx.Commit(ctx); err != nil {
		return PipelineRunRecord{}, mapDBError(err)
	}
	return toPipelineRunRecord(runRow, stages), nil
}

// ListTrustProofCards lists Trust Proof Cards scoped to a team space with optional filters.
func (r *PostgresRepository) ListTrustProofCards(ctx context.Context, params ListTrustProofCardsParams) ([]TrustProofCardRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return []TrustProofCardRecord{}, nil
	}
	candUUID, err := parseOptionalUUID(params.CandidateID)
	if err != nil {
		return []TrustProofCardRecord{}, nil
	}
	runUUID, err := parseOptionalUUID(params.PipelineRunID)
	if err != nil {
		return []TrustProofCardRecord{}, nil
	}

	rows, err := r.queries.ListTrustProofCards(ctx, sqlcdb.ListTrustProofCardsParams{
		TeamID:        parsedTeamID,
		CandidateID:   candUUID,
		PipelineRunID: runUUID,
		BranchName:    toOptionalPgText(params.BranchName),
	})
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]TrustProofCardRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toTrustProofCardFromListRow(row))
	}
	return out, nil
}

// GetTrustProofCard loads a single Trust Proof Card scoped to a team space.
func (r *PostgresRepository) GetTrustProofCard(ctx context.Context, teamID, cardID string) (TrustProofCardRecord, error) {
	if r.queries == nil {
		return TrustProofCardRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return TrustProofCardRecord{}, ErrNotFound
	}
	parsedCardID, err := parseUUID(cardID)
	if err != nil {
		return TrustProofCardRecord{}, ErrNotFound
	}

	row, err := r.queries.GetTrustProofCard(ctx, sqlcdb.GetTrustProofCardParams{
		TeamID: parsedTeamID,
		ID:     parsedCardID,
	})
	if err != nil {
		return TrustProofCardRecord{}, mapDBError(err)
	}
	return toTrustProofCardFromGetRow(row), nil
}

// CreateTrustProofCard persists a Trust Proof Card scoped to a team space.
func (r *PostgresRepository) CreateTrustProofCard(ctx context.Context, params CreateTrustProofCardParams) (TrustProofCardRecord, error) {
	if r.queries == nil {
		return TrustProofCardRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return TrustProofCardRecord{}, ErrNotFound
	}
	repoUUID, err := parseOptionalUUID(params.RepoID)
	if err != nil {
		return TrustProofCardRecord{}, ErrInvalidInput
	}
	topicUUID, err := parseOptionalUUID(params.TopicID)
	if err != nil {
		return TrustProofCardRecord{}, ErrInvalidInput
	}
	candUUID, err := parseOptionalUUID(params.CandidateID)
	if err != nil {
		return TrustProofCardRecord{}, ErrInvalidInput
	}
	runUUID, err := parseOptionalUUID(params.PipelineRunID)
	if err != nil {
		return TrustProofCardRecord{}, ErrInvalidInput
	}
	memberUUID, err := parseOptionalUUID(params.GeneratedByMemberID)
	if err != nil {
		return TrustProofCardRecord{}, ErrInvalidInput
	}

	created, err := r.queries.CreateTrustProofCard(ctx, sqlcdb.CreateTrustProofCardParams{
		TeamID:                    parsedTeamID,
		RepoID:                    repoUUID,
		TopicID:                   topicUUID,
		CandidateID:               candUUID,
		PipelineRunID:             runUUID,
		BranchName:                params.BranchName,
		BaseBranch:                defaultNonEmpty(params.BaseBranch, "main"),
		CommitSha:                 params.CommitSHA,
		PrNumber:                  params.PRNumber,
		BuilderEngine:             params.BuilderEngine,
		VerifierEngine:            params.VerifierEngine,
		HeterogeneousVerified:     params.HeterogeneousVerified,
		FallbackSameOrigin:        params.FallbackSameOrigin,
		VerifierReadonly:          params.VerifierReadonly,
		VerifierEgressAllowlisted: params.VerifierEgressAllowlisted,
		OverallStatus:             params.OverallStatus,
		AcceptanceCriteriaJson:    defaultNonEmpty(params.AcceptanceCriteriaJSON, "[]"),
		VisualContractSummaryJson: defaultNonEmpty(params.VisualContractSummaryJSON, "{}"),
		QaSignalsJson:             defaultNonEmpty(params.QASignalsJSON, "{}"),
		TopRisksJson:              defaultNonEmpty(params.TopRisksJSON, "[]"),
		UnverifiedScopesJson:      defaultNonEmpty(params.UnverifiedScopesJSON, "[]"),
		RawDiffSummary:            params.RawDiffSummary,
		RawDiffLineCount:          params.RawDiffLineCount,
		DiffTruncated:             params.DiffTruncated,
		GeneratedByMemberID:       memberUUID,
	})
	if err != nil {
		return TrustProofCardRecord{}, mapDBError(err)
	}
	return r.GetTrustProofCard(ctx, params.TeamID, formatUUID(created.ID))
}

// ListDocCheckRules lists source-to-doc rules for a team space.
func (r *PostgresRepository) ListDocCheckRules(ctx context.Context, teamID string) ([]DocCheckRuleRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return []DocCheckRuleRecord{}, nil
	}
	rows, err := r.queries.ListDocCheckRules(ctx, parsedTeamID)
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]DocCheckRuleRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toDocCheckRuleRecord(row))
	}
	return out, nil
}

// GetDocCheckRule loads a single doc check rule scoped to a team space.
func (r *PostgresRepository) GetDocCheckRule(ctx context.Context, teamID, ruleID string) (DocCheckRuleRecord, error) {
	if r.queries == nil {
		return DocCheckRuleRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return DocCheckRuleRecord{}, ErrNotFound
	}
	parsedRuleID, err := parseUUID(ruleID)
	if err != nil {
		return DocCheckRuleRecord{}, ErrNotFound
	}
	row, err := r.queries.GetDocCheckRule(ctx, sqlcdb.GetDocCheckRuleParams{
		TeamID: parsedTeamID,
		ID:     parsedRuleID,
	})
	if err != nil {
		return DocCheckRuleRecord{}, mapDBError(err)
	}
	return toDocCheckRuleRecord(row), nil
}

// CreateDocCheckRule persists a new source-to-doc rule.
func (r *PostgresRepository) CreateDocCheckRule(ctx context.Context, params CreateDocCheckRuleParams) (DocCheckRuleRecord, error) {
	if r.queries == nil {
		return DocCheckRuleRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return DocCheckRuleRecord{}, ErrNotFound
	}
	repoUUID, err := parseOptionalUUID(params.RepoID)
	if err != nil {
		return DocCheckRuleRecord{}, ErrInvalidInput
	}
	memberUUID, err := parseOptionalUUID(params.CreatedByMemberID)
	if err != nil {
		return DocCheckRuleRecord{}, ErrInvalidInput
	}
	reqGlobs := nonNilStringSlice(params.RequiredDocGlobs)

	row, err := r.queries.CreateDocCheckRule(ctx, sqlcdb.CreateDocCheckRuleParams{
		TeamID:            parsedTeamID,
		RepoID:            repoUUID,
		Name:              params.Name,
		SourceGlob:        params.SourceGlob,
		RequiredDocGlobs:  reqGlobs,
		Enforcement:       defaultNonEmpty(params.Enforcement, "warn"),
		Enabled:           params.Enabled,
		CreatedByMemberID: memberUUID,
	})
	if err != nil {
		return DocCheckRuleRecord{}, mapDBError(err)
	}
	return toDocCheckRuleRecord(row), nil
}

// DeleteDocCheckRule deletes a doc check rule scoped to a team space.
func (r *PostgresRepository) DeleteDocCheckRule(ctx context.Context, teamID, ruleID string) error {
	if r.queries == nil {
		return ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return ErrNotFound
	}
	parsedRuleID, err := parseUUID(ruleID)
	if err != nil {
		return ErrNotFound
	}
	n, err := r.queries.DeleteDocCheckRule(ctx, sqlcdb.DeleteDocCheckRuleParams{
		TeamID: parsedTeamID,
		ID:     parsedRuleID,
	})
	if err != nil {
		return mapDBError(err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListDocCheckResults lists recent Doc Check results for a team space with optional filters.
func (r *PostgresRepository) ListDocCheckResults(ctx context.Context, params ListDocCheckResultsParams) ([]DocCheckResultRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return []DocCheckResultRecord{}, nil
	}
	runUUID, err := parseOptionalUUID(params.RunID)
	if err != nil {
		return []DocCheckResultRecord{}, nil
	}
	repoUUID, err := parseOptionalUUID(params.RepoID)
	if err != nil {
		return []DocCheckResultRecord{}, nil
	}
	rows, err := r.queries.ListDocCheckResults(ctx, sqlcdb.ListDocCheckResultsParams{
		TeamID:     parsedTeamID,
		BranchName: toOptionalPgText(params.BranchName),
		RunID:      runUUID,
		RepoID:     repoUUID,
	})
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]DocCheckResultRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toDocCheckResultRecord(row))
	}
	return out, nil
}

// CreateDocCheckResult persists a Doc Check execution result and optionally updates the linked pipeline stage atomically.
func (r *PostgresRepository) CreateDocCheckResult(ctx context.Context, params CreateDocCheckResultParams) (DocCheckResultRecord, error) {
	if r.queries == nil {
		return DocCheckResultRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return DocCheckResultRecord{}, ErrNotFound
	}
	repoUUID, err := parseOptionalUUID(params.RepoID)
	if err != nil {
		return DocCheckResultRecord{}, ErrInvalidInput
	}
	runUUID, err := parseOptionalUUID(params.RunID)
	if err != nil {
		return DocCheckResultRecord{}, ErrInvalidInput
	}
	memberUUID, err := parseOptionalUUID(params.CheckedByMemberID)
	if err != nil {
		return DocCheckResultRecord{}, ErrInvalidInput
	}

	if params.UpdatePipelineStage && runUUID.Valid && r.pool != nil {
		tx, txErr := r.pool.Begin(ctx)
		if txErr != nil {
			return DocCheckResultRecord{}, mapDBError(txErr)
		}
		defer func() {
			_ = tx.Rollback(ctx)
		}()
		qtx := r.queries.WithTx(tx)
		if _, lockErr := qtx.GetPipelineRunForUpdate(ctx, sqlcdb.GetPipelineRunForUpdateParams{
			TeamID: parsedTeamID,
			ID:     runUUID,
		}); lockErr != nil && !errors.Is(lockErr, pgx.ErrNoRows) {
			return DocCheckResultRecord{}, mapDBError(lockErr)
		}

		row, createErr := qtx.CreateDocCheckResult(ctx, sqlcdb.CreateDocCheckResultParams{
			BaseBranch:            params.BaseBranch,
			VerifiedDiff:          params.VerifiedDiff,
			TeamID:                parsedTeamID,
			RepoID:                repoUUID,
			RunID:                 runUUID,
			BranchName:            params.BranchName,
			CommitSha:             params.CommitSHA,
			Enforcement:           defaultNonEmpty(params.Enforcement, "warn"),
			Status:                params.Status,
			BrokenLinksJson:       defaultNonEmpty(params.BrokenLinksJSON, "[]"),
			LintIssuesJson:        defaultNonEmpty(params.LintIssuesJSON, "[]"),
			MissingDocUpdatesJson: defaultNonEmpty(params.MissingDocUpdatesJSON, "[]"),
			FreshnessStatus:       defaultNonEmpty(params.FreshnessStatus, "unknown"),
			Summary:               params.Summary,
			CheckedByMemberID:     memberUUID,
		})
		if createErr != nil {
			return DocCheckResultRecord{}, mapDBError(createErr)
		}

		metaJSON := strings.TrimSpace(params.StageMetadataJSON)
		if metaJSON == "" {
			metaJSON = "{}"
		}
		if _, updErr := qtx.UpdatePipelineStageByKey(ctx, sqlcdb.UpdatePipelineStageByKeyParams{
			TeamID:       parsedTeamID,
			RunID:        runUUID,
			Status:       defaultNonEmpty(params.Status, "pending"),
			Summary:      params.Summary,
			RawLog:       params.Summary,
			MetadataJson: metaJSON,
			StageKey:     "doc_check",
		}); updErr != nil && !errors.Is(updErr, pgx.ErrNoRows) {
			return DocCheckResultRecord{}, mapDBError(updErr)
		} else if updErr == nil {
			stageRows, stErr := qtx.ListPipelineStagesByRun(ctx, sqlcdb.ListPipelineStagesByRunParams{
				TeamID: parsedTeamID,
				RunID:  runUUID,
			})
			if stErr != nil {
				return DocCheckResultRecord{}, mapDBError(stErr)
			}
			stages := make([]PipelineStageRecord, 0, len(stageRows))
			for _, st := range stageRows {
				stages = append(stages, toPipelineStageRecord(st))
			}
			if _, runUpdErr := qtx.UpdatePipelineRunStatus(ctx, sqlcdb.UpdatePipelineRunStatusParams{
				TeamID: parsedTeamID,
				ID:     runUUID,
				Status: ComputePipelineRunStatus(stages),
			}); runUpdErr != nil {
				return DocCheckResultRecord{}, mapDBError(runUpdErr)
			}
		}

		if commitErr := tx.Commit(ctx); commitErr != nil {
			return DocCheckResultRecord{}, mapDBError(commitErr)
		}
		return toDocCheckResultRecord(row), nil
	}

	row, err := r.queries.CreateDocCheckResult(ctx, sqlcdb.CreateDocCheckResultParams{
		BaseBranch:            params.BaseBranch,
		VerifiedDiff:          params.VerifiedDiff,
		TeamID:                parsedTeamID,
		RepoID:                repoUUID,
		RunID:                 runUUID,
		BranchName:            params.BranchName,
		CommitSha:             params.CommitSHA,
		Enforcement:           defaultNonEmpty(params.Enforcement, "warn"),
		Status:                params.Status,
		BrokenLinksJson:       defaultNonEmpty(params.BrokenLinksJSON, "[]"),
		LintIssuesJson:        defaultNonEmpty(params.LintIssuesJSON, "[]"),
		MissingDocUpdatesJson: defaultNonEmpty(params.MissingDocUpdatesJSON, "[]"),
		FreshnessStatus:       defaultNonEmpty(params.FreshnessStatus, "unknown"),
		Summary:               params.Summary,
		CheckedByMemberID:     memberUUID,
	})
	if err != nil {
		return DocCheckResultRecord{}, mapDBError(err)
	}
	return toDocCheckResultRecord(row), nil
}

// ListReleaseRecords lists release records for a team space with optional environment/status filters.
func (r *PostgresRepository) ListReleaseRecords(ctx context.Context, params ListReleaseRecordsParams) ([]ReleaseRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return []ReleaseRecord{}, nil
	}
	rows, err := r.queries.ListReleaseRecords(ctx, sqlcdb.ListReleaseRecordsParams{
		TeamID:            parsedTeamID,
		TargetEnvironment: toOptionalPgText(params.TargetEnvironment),
		Status:            toOptionalPgText(params.Status),
	})
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]ReleaseRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toReleaseRecordFromListRow(row))
	}
	return out, nil
}

// GetReleaseRecord loads a single release record scoped to a team space.
func (r *PostgresRepository) GetReleaseRecord(ctx context.Context, teamID, releaseID string) (ReleaseRecord, error) {
	if r.queries == nil {
		return ReleaseRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return ReleaseRecord{}, ErrNotFound
	}
	parsedReleaseID, err := parseUUID(releaseID)
	if err != nil {
		return ReleaseRecord{}, ErrNotFound
	}
	row, err := r.queries.GetReleaseRecord(ctx, sqlcdb.GetReleaseRecordParams{
		TeamID: parsedTeamID,
		ID:     parsedReleaseID,
	})
	if err != nil {
		return ReleaseRecord{}, mapDBError(err)
	}
	return toReleaseRecordFromGetRow(row), nil
}

// CreateReleaseRecord atomically creates a waiting_approval release request, linking the previous
// released version and advancing any linked release_approval pipeline stage to waiting_approval.
func (r *PostgresRepository) CreateReleaseRecord(ctx context.Context, params CreateReleaseRecordParams) (ReleaseRecord, error) {
	if r.pool == nil {
		return ReleaseRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return ReleaseRecord{}, ErrNotFound
	}
	repoUUID, err := parseOptionalUUID(params.RepoID)
	if err != nil {
		return ReleaseRecord{}, ErrInvalidInput
	}
	runUUID, err := parseOptionalUUID(params.PipelineRunID)
	if err != nil {
		return ReleaseRecord{}, ErrInvalidInput
	}
	reqMemberUUID, err := parseOptionalUUID(params.RequestedByMemberID)
	if err != nil {
		return ReleaseRecord{}, ErrInvalidInput
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return ReleaseRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	if _, err := qtx.LockTeamSpaceForReleases(ctx, parsedTeamID); err != nil {
		return ReleaseRecord{}, mapDBError(err)
	}

	if runUUID.Valid {
		if _, err := qtx.GetPipelineRunForUpdate(ctx, sqlcdb.GetPipelineRunForUpdateParams{
			TeamID: parsedTeamID,
			ID:     runUUID,
		}); err != nil {
			return ReleaseRecord{}, mapDBError(err)
		}
		stageRows, err := qtx.ListPipelineStagesByRun(ctx, sqlcdb.ListPipelineStagesByRunParams{
			TeamID: parsedTeamID,
			RunID:  runUUID,
		})
		if err != nil {
			return ReleaseRecord{}, mapDBError(err)
		}
		for _, st := range stageRows {
			if st.Status == "failed" {
				return ReleaseRecord{}, fmt.Errorf("%w: pipeline run has a failed stage", ErrConflict)
			}
		}
		if err := setReleaseApprovalStageStatusTx(ctx, qtx, parsedTeamID, runUUID, "waiting_approval", "Waiting for human release approval: "+params.VersionTag+" -> "+params.TargetEnvironment); err != nil {
			return ReleaseRecord{}, err
		}
	}

	var prevReleaseUUID pgtype.UUID
	latestRel, latestErr := qtx.GetLatestReleasedForEnvironment(ctx, sqlcdb.GetLatestReleasedForEnvironmentParams{
		TeamID:            parsedTeamID,
		RepoID:            repoUUID,
		TargetEnvironment: params.TargetEnvironment,
	})
	if latestErr == nil {
		prevReleaseUUID = latestRel
	} else if !errors.Is(latestErr, pgx.ErrNoRows) {
		return ReleaseRecord{}, mapDBError(latestErr)
	}

	created, err := qtx.CreateReleaseRecord(ctx, sqlcdb.CreateReleaseRecordParams{
		TeamID:              parsedTeamID,
		RepoID:              repoUUID,
		PipelineRunID:       runUUID,
		TargetEnvironment:   params.TargetEnvironment,
		VersionTag:          params.VersionTag,
		CommitSha:           params.CommitSHA,
		BranchName:          defaultNonEmpty(params.BranchName, "main"),
		ImageOrArtifactRef:  params.ImageOrArtifactRef,
		Status:              "waiting_approval",
		PreviousReleaseID:   prevReleaseUUID,
		RequestedByMemberID: reqMemberUUID,
	})
	if err != nil {
		return ReleaseRecord{}, mapDBError(err)
	}

	row, err := qtx.GetReleaseRecord(ctx, sqlcdb.GetReleaseRecordParams{
		TeamID: parsedTeamID,
		ID:     created.ID,
	})
	if err != nil {
		return ReleaseRecord{}, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return ReleaseRecord{}, mapDBError(err)
	}
	return toReleaseRecordFromGetRow(row), nil
}

// DecideReleaseRecord atomically approves or rejects a waiting_approval release record.
func (r *PostgresRepository) DecideReleaseRecord(ctx context.Context, params DecideReleaseRecordParams) (ReleaseRecord, error) {
	if r.pool == nil {
		return ReleaseRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return ReleaseRecord{}, ErrNotFound
	}
	parsedReleaseID, err := parseUUID(params.ReleaseID)
	if err != nil {
		return ReleaseRecord{}, ErrNotFound
	}
	deciderUUID, err := parseOptionalUUID(params.ApprovedByMemberID)
	if err != nil {
		return ReleaseRecord{}, ErrInvalidInput
	}
	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return ReleaseRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	if _, err := qtx.LockTeamSpaceForReleases(ctx, parsedTeamID); err != nil {
		return ReleaseRecord{}, mapDBError(err)
	}

	existing, err := qtx.GetReleaseRecordForUpdate(ctx, sqlcdb.GetReleaseRecordForUpdateParams{
		TeamID: parsedTeamID,
		ID:     parsedReleaseID,
	})
	if err != nil {
		return ReleaseRecord{}, mapDBError(err)
	}
	if existing.Status != "waiting_approval" {
		return ReleaseRecord{}, fmt.Errorf("%w: release is already %s", ErrConflict, existing.Status)
	}

	if existing.PipelineRunID.Valid {
		if _, err := qtx.GetPipelineRunForUpdate(ctx, sqlcdb.GetPipelineRunForUpdateParams{
			TeamID: parsedTeamID,
			ID:     existing.PipelineRunID,
		}); err != nil {
			return ReleaseRecord{}, mapDBError(err)
		}
		if params.Decision == "released" {
			stageRows, err := qtx.ListPipelineStagesByRun(ctx, sqlcdb.ListPipelineStagesByRunParams{
				TeamID: parsedTeamID,
				RunID:  existing.PipelineRunID,
			})
			if err != nil {
				return ReleaseRecord{}, mapDBError(err)
			}
			for _, st := range stageRows {
				if st.StageKey == "release_approval" || st.StageKey == "ready" {
					continue
				}
				if params.IgnorePendingDCO && st.StageKey == "dco_check" && st.Status == "pending" {
					continue
				}
				if st.Status != "passed" && st.Status != "warning" {
					return ReleaseRecord{}, fmt.Errorf("%w: cannot approve release while prerequisite pipeline stage %q is %s", ErrConflict, st.StageKey, st.Status)
				}
			}
		}
		stageStatus := "failed"
		stageSummary := "Release rejected: " + existing.VersionTag + " (" + existing.TargetEnvironment + ")"
		if params.Decision == "released" {
			stageStatus = "passed"
			stageSummary = "Released " + existing.VersionTag + " to " + existing.TargetEnvironment
		}
		if err := setReleaseApprovalStageStatusTx(ctx, qtx, parsedTeamID, existing.PipelineRunID, stageStatus, stageSummary); err != nil {
			return ReleaseRecord{}, err
		}
	}

	refreshedPrevID := existing.PreviousReleaseID
	if params.Decision == "released" {
		refreshedPrevID = pgtype.UUID{}
		if latestRel, latestErr := qtx.GetLatestReleasedForEnvironment(ctx, sqlcdb.GetLatestReleasedForEnvironmentParams{
			TeamID:            parsedTeamID,
			RepoID:            existing.RepoID,
			TargetEnvironment: existing.TargetEnvironment,
		}); latestErr == nil {
			refreshedPrevID = latestRel
		} else if latestErr != nil && !errors.Is(latestErr, pgx.ErrNoRows) {
			return ReleaseRecord{}, mapDBError(latestErr)
		}
	}

	if _, err := qtx.DecideReleaseRecord(ctx, sqlcdb.DecideReleaseRecordParams{
		TeamID:             parsedTeamID,
		ID:                 parsedReleaseID,
		Status:             params.Decision,
		ApprovedByMemberID: deciderUUID,
		ApprovedAt:         pgtype.Timestamptz{Time: now.UTC(), Valid: true},
		DecisionNote:       params.DecisionNote,
		PreviousReleaseID:  refreshedPrevID,
	}); err != nil {
		return ReleaseRecord{}, mapDBError(err)
	}

	row, err := qtx.GetReleaseRecord(ctx, sqlcdb.GetReleaseRecordParams{
		TeamID: parsedTeamID,
		ID:     parsedReleaseID,
	})
	if err != nil {
		return ReleaseRecord{}, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return ReleaseRecord{}, mapDBError(err)
	}
	return toReleaseRecordFromGetRow(row), nil
}

// RollbackReleaseRecord atomically marks an active release rolled_back and inserts a new immutable
// released record restoring the target stable artifact/commit.
func (r *PostgresRepository) RollbackReleaseRecord(ctx context.Context, params RollbackReleaseRecordParams) (RollbackReleaseResult, error) {
	if r.pool == nil {
		return RollbackReleaseResult{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return RollbackReleaseResult{}, ErrNotFound
	}
	parsedReleaseID, err := parseUUID(params.ReleaseID)
	if err != nil {
		return RollbackReleaseResult{}, ErrNotFound
	}
	memberUUID, err := parseOptionalUUID(params.RolledBackByMemberID)
	if err != nil {
		return RollbackReleaseResult{}, ErrInvalidInput
	}
	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return RollbackReleaseResult{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	if _, err := qtx.LockTeamSpaceForReleases(ctx, parsedTeamID); err != nil {
		return RollbackReleaseResult{}, mapDBError(err)
	}

	orig, err := qtx.GetReleaseRecordForUpdate(ctx, sqlcdb.GetReleaseRecordForUpdateParams{
		TeamID: parsedTeamID,
		ID:     parsedReleaseID,
	})
	if err != nil {
		return RollbackReleaseResult{}, mapDBError(err)
	}
	if orig.Status != "released" {
		return RollbackReleaseResult{}, fmt.Errorf("%w: only an active released record can be rolled back", ErrConflict)
	}
	latestActive, latestErr := qtx.GetLatestReleasedForEnvironment(ctx, sqlcdb.GetLatestReleasedForEnvironmentParams{
		TeamID:            parsedTeamID,
		RepoID:            orig.RepoID,
		TargetEnvironment: orig.TargetEnvironment,
	})
	if latestErr != nil {
		return RollbackReleaseResult{}, mapDBError(latestErr)
	}
	if latestActive != orig.ID {
		return RollbackReleaseResult{}, fmt.Errorf("%w: only the current active release for %s can be rolled back", ErrConflict, orig.TargetEnvironment)
	}

	explicitTarget := strings.TrimSpace(params.TargetReleaseID) != ""
	var targetUUID pgtype.UUID
	if explicitTarget {
		parsedTargetID, tErr := parseUUID(params.TargetReleaseID)
		if tErr != nil {
			return RollbackReleaseResult{}, ErrNotFound
		}
		targetUUID = parsedTargetID
	} else {
		if !orig.PreviousReleaseID.Valid {
			return RollbackReleaseResult{}, fmt.Errorf("%w: no previous stable release available for rollback", ErrConflict)
		}
		targetUUID = orig.PreviousReleaseID
	}

	target, err := qtx.GetReleaseRecordForUpdate(ctx, sqlcdb.GetReleaseRecordForUpdateParams{
		TeamID: parsedTeamID,
		ID:     targetUUID,
	})
	if err != nil {
		return RollbackReleaseResult{}, mapDBError(err)
	}
	if formatUUID(target.ID) == formatUUID(orig.ID) {
		return RollbackReleaseResult{}, fmt.Errorf("%w: cannot roll back a release to itself", ErrConflict)
	}
	if target.TargetEnvironment != orig.TargetEnvironment || target.RepoID != orig.RepoID {
		return RollbackReleaseResult{}, fmt.Errorf("%w: target release belongs to a different repository or environment", ErrConflict)
	}
	if !explicitTarget && target.Status == "rolled_back" {
		return RollbackReleaseResult{}, fmt.Errorf("%w: previous release was rolled back; specify an explicit targetReleaseId", ErrConflict)
	}
	if target.Status != "released" && target.Status != "rolled_back" {
		return RollbackReleaseResult{}, fmt.Errorf("%w: target release was never released", ErrConflict)
	}

	nowTs := pgtype.Timestamptz{Time: now.UTC(), Valid: true}
	if _, err := qtx.MarkReleaseRolledBack(ctx, sqlcdb.MarkReleaseRolledBackParams{
		TeamID:                parsedTeamID,
		ID:                    orig.ID,
		RolledBackToReleaseID: target.ID,
		RolledBackByMemberID:  memberUUID,
		RolledBackAt:          nowTs,
		RollbackReason:        params.RollbackReason,
	}); err != nil {
		return RollbackReleaseResult{}, mapDBError(err)
	}

	restoredNote := "Rollback from " + orig.VersionTag
	if strings.TrimSpace(params.RollbackReason) != "" {
		restoredNote += ": " + strings.TrimSpace(params.RollbackReason)
	}
	restoredCreated, err := qtx.CreateReleaseRecord(ctx, sqlcdb.CreateReleaseRecordParams{
		TeamID:              parsedTeamID,
		RepoID:              target.RepoID,
		PipelineRunID:       pgtype.UUID{},
		TargetEnvironment:   orig.TargetEnvironment,
		VersionTag:          target.VersionTag,
		CommitSha:           target.CommitSha,
		BranchName:          target.BranchName,
		ImageOrArtifactRef:  target.ImageOrArtifactRef,
		Status:              "released",
		PreviousReleaseID:   orig.ID,
		RequestedByMemberID: memberUUID,
		ApprovedByMemberID:  memberUUID,
		ApprovedAt:          nowTs,
		DecisionNote:        restoredNote,
	})
	if err != nil {
		return RollbackReleaseResult{}, mapDBError(err)
	}

	origRow, err := qtx.GetReleaseRecord(ctx, sqlcdb.GetReleaseRecordParams{
		TeamID: parsedTeamID,
		ID:     orig.ID,
	})
	if err != nil {
		return RollbackReleaseResult{}, mapDBError(err)
	}
	restoredRow, err := qtx.GetReleaseRecord(ctx, sqlcdb.GetReleaseRecordParams{
		TeamID: parsedTeamID,
		ID:     restoredCreated.ID,
	})
	if err != nil {
		return RollbackReleaseResult{}, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return RollbackReleaseResult{}, mapDBError(err)
	}
	return RollbackReleaseResult{
		RolledBack: toReleaseRecordFromGetRow(origRow),
		Restored:   toReleaseRecordFromGetRow(restoredRow),
	}, nil
}

func setReleaseApprovalStageStatusTx(ctx context.Context, qtx *sqlcdb.Queries, teamID, runID pgtype.UUID, status, summary string) error {
	stageRows, err := qtx.ListPipelineStagesByRun(ctx, sqlcdb.ListPipelineStagesByRunParams{
		TeamID: teamID,
		RunID:  runID,
	})
	if err != nil {
		return mapDBError(err)
	}
	hasApprovalStage := false
	for _, st := range stageRows {
		if st.StageKey == "release_approval" {
			hasApprovalStage = true
			break
		}
	}
	if !hasApprovalStage {
		return nil
	}
	if _, err := qtx.UpdatePipelineStageByKey(ctx, sqlcdb.UpdatePipelineStageByKeyParams{
		TeamID:       teamID,
		RunID:        runID,
		Status:       status,
		Summary:      summary,
		RawLog:       summary,
		MetadataJson: "{}",
		StageKey:     "release_approval",
	}); err != nil {
		return mapDBError(err)
	}
	updatedRows, err := qtx.ListPipelineStagesByRun(ctx, sqlcdb.ListPipelineStagesByRunParams{
		TeamID: teamID,
		RunID:  runID,
	})
	if err != nil {
		return mapDBError(err)
	}
	stages := make([]PipelineStageRecord, 0, len(updatedRows))
	for _, st := range updatedRows {
		stages = append(stages, toPipelineStageRecord(st))
	}
	if _, err := qtx.UpdatePipelineRunStatus(ctx, sqlcdb.UpdatePipelineRunStatusParams{
		TeamID: teamID,
		ID:     runID,
		Status: ComputePipelineRunStatus(stages),
	}); err != nil {
		return mapDBError(err)
	}
	return nil
}

func toOptionalPgText(s string) pgtype.Text {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return pgtype.Text{}
	}
	return pgtype.Text{String: trimmed, Valid: true}
}

func toTrustProofCardFromListRow(row sqlcdb.ListTrustProofCardsRow) TrustProofCardRecord {
	return TrustProofCardRecord{
		ID:                        formatUUID(row.ID),
		TeamID:                    formatUUID(row.TeamID),
		RepoID:                    formatUUID(row.RepoID),
		TopicID:                   formatUUID(row.TopicID),
		CandidateID:               formatUUID(row.CandidateID),
		PipelineRunID:             formatUUID(row.PipelineRunID),
		BranchName:                row.BranchName,
		BaseBranch:                row.BaseBranch,
		CommitSHA:                 row.CommitSha,
		PRNumber:                  row.PrNumber,
		BuilderEngine:             row.BuilderEngine,
		VerifierEngine:            row.VerifierEngine,
		HeterogeneousVerified:     row.HeterogeneousVerified,
		FallbackSameOrigin:        row.FallbackSameOrigin,
		VerifierReadonly:          row.VerifierReadonly,
		VerifierEgressAllowlisted: row.VerifierEgressAllowlisted,
		OverallStatus:             row.OverallStatus,
		AcceptanceCriteriaJSON:    defaultNonEmpty(row.AcceptanceCriteriaJson, "[]"),
		VisualContractSummaryJSON: defaultNonEmpty(row.VisualContractSummaryJson, "{}"),
		QASignalsJSON:             defaultNonEmpty(row.QaSignalsJson, "{}"),
		TopRisksJSON:              defaultNonEmpty(row.TopRisksJson, "[]"),
		UnverifiedScopesJSON:      defaultNonEmpty(row.UnverifiedScopesJson, "[]"),
		RawDiffSummary:            row.RawDiffSummary,
		RawDiffLineCount:          row.RawDiffLineCount,
		DiffTruncated:             row.DiffTruncated,
		GeneratedByMemberID:       formatUUID(row.GeneratedByMemberID),
		GeneratedByName:           row.GeneratedByName,
		CreatedAt:                 row.CreatedAt.Time,
		UpdatedAt:                 row.UpdatedAt.Time,
	}
}

func toTrustProofCardFromGetRow(row sqlcdb.GetTrustProofCardRow) TrustProofCardRecord {
	return TrustProofCardRecord{
		ID:                        formatUUID(row.ID),
		TeamID:                    formatUUID(row.TeamID),
		RepoID:                    formatUUID(row.RepoID),
		TopicID:                   formatUUID(row.TopicID),
		CandidateID:               formatUUID(row.CandidateID),
		PipelineRunID:             formatUUID(row.PipelineRunID),
		BranchName:                row.BranchName,
		BaseBranch:                row.BaseBranch,
		CommitSHA:                 row.CommitSha,
		PRNumber:                  row.PrNumber,
		BuilderEngine:             row.BuilderEngine,
		VerifierEngine:            row.VerifierEngine,
		HeterogeneousVerified:     row.HeterogeneousVerified,
		FallbackSameOrigin:        row.FallbackSameOrigin,
		VerifierReadonly:          row.VerifierReadonly,
		VerifierEgressAllowlisted: row.VerifierEgressAllowlisted,
		OverallStatus:             row.OverallStatus,
		AcceptanceCriteriaJSON:    defaultNonEmpty(row.AcceptanceCriteriaJson, "[]"),
		VisualContractSummaryJSON: defaultNonEmpty(row.VisualContractSummaryJson, "{}"),
		QASignalsJSON:             defaultNonEmpty(row.QaSignalsJson, "{}"),
		TopRisksJSON:              defaultNonEmpty(row.TopRisksJson, "[]"),
		UnverifiedScopesJSON:      defaultNonEmpty(row.UnverifiedScopesJson, "[]"),
		RawDiffSummary:            row.RawDiffSummary,
		RawDiffLineCount:          row.RawDiffLineCount,
		DiffTruncated:             row.DiffTruncated,
		GeneratedByMemberID:       formatUUID(row.GeneratedByMemberID),
		GeneratedByName:           row.GeneratedByName,
		CreatedAt:                 row.CreatedAt.Time,
		UpdatedAt:                 row.UpdatedAt.Time,
	}
}

func toDocCheckRuleRecord(row sqlcdb.HymnDocCheckRule) DocCheckRuleRecord {
	return DocCheckRuleRecord{
		ID:                formatUUID(row.ID),
		TeamID:            formatUUID(row.TeamID),
		RepoID:            formatUUID(row.RepoID),
		Name:              row.Name,
		SourceGlob:        row.SourceGlob,
		RequiredDocGlobs:  nonNilStringSlice(row.RequiredDocGlobs),
		Enforcement:       row.Enforcement,
		Enabled:           row.Enabled,
		CreatedByMemberID: formatUUID(row.CreatedByMemberID),
		CreatedAt:         row.CreatedAt.Time,
		UpdatedAt:         row.UpdatedAt.Time,
	}
}

func toDocCheckResultRecord(row sqlcdb.HymnDocCheckResult) DocCheckResultRecord {
	return DocCheckResultRecord{
		BaseBranch:            row.BaseBranch,
		VerifiedDiff:          row.VerifiedDiff,
		ID:                    formatUUID(row.ID),
		TeamID:                formatUUID(row.TeamID),
		RepoID:                formatUUID(row.RepoID),
		RunID:                 formatUUID(row.RunID),
		BranchName:            row.BranchName,
		CommitSHA:             row.CommitSha,
		Enforcement:           row.Enforcement,
		Status:                row.Status,
		BrokenLinksJSON:       defaultNonEmpty(row.BrokenLinksJson, "[]"),
		LintIssuesJSON:        defaultNonEmpty(row.LintIssuesJson, "[]"),
		MissingDocUpdatesJSON: defaultNonEmpty(row.MissingDocUpdatesJson, "[]"),
		FreshnessStatus:       defaultNonEmpty(row.FreshnessStatus, "unknown"),
		Summary:               row.Summary,
		CheckedByMemberID:     formatUUID(row.CheckedByMemberID),
		CheckedAt:             row.CheckedAt.Time,
	}
}

func toReleaseRecordFromListRow(row sqlcdb.ListReleaseRecordsRow) ReleaseRecord {
	return ReleaseRecord{
		IsActive:              row.IsActive,
		ID:                    formatUUID(row.ID),
		TeamID:                formatUUID(row.TeamID),
		RepoID:                formatUUID(row.RepoID),
		PipelineRunID:         formatUUID(row.PipelineRunID),
		TargetEnvironment:     row.TargetEnvironment,
		VersionTag:            row.VersionTag,
		CommitSHA:             row.CommitSha,
		BranchName:            row.BranchName,
		ImageOrArtifactRef:    row.ImageOrArtifactRef,
		Status:                row.Status,
		PreviousReleaseID:     formatUUID(row.PreviousReleaseID),
		RolledBackToReleaseID: formatUUID(row.RolledBackToReleaseID),
		RequestedByMemberID:   formatUUID(row.RequestedByMemberID),
		RequestedByName:       row.RequestedByName,
		ApprovedByMemberID:    formatUUID(row.ApprovedByMemberID),
		ApprovedByName:        row.ApprovedByName,
		ApprovedAt:            fromPgTimestamptzPtr(row.ApprovedAt),
		DecisionNote:          row.DecisionNote,
		RolledBackByMemberID:  formatUUID(row.RolledBackByMemberID),
		RolledBackByName:      row.RolledBackByName,
		RolledBackAt:          fromPgTimestamptzPtr(row.RolledBackAt),
		RollbackReason:        row.RollbackReason,
		CreatedAt:             row.CreatedAt.Time,
		UpdatedAt:             row.UpdatedAt.Time,
	}
}

func toReleaseRecordFromGetRow(row sqlcdb.GetReleaseRecordRow) ReleaseRecord {
	return ReleaseRecord{
		IsActive:              row.IsActive,
		ID:                    formatUUID(row.ID),
		TeamID:                formatUUID(row.TeamID),
		RepoID:                formatUUID(row.RepoID),
		PipelineRunID:         formatUUID(row.PipelineRunID),
		TargetEnvironment:     row.TargetEnvironment,
		VersionTag:            row.VersionTag,
		CommitSHA:             row.CommitSha,
		BranchName:            row.BranchName,
		ImageOrArtifactRef:    row.ImageOrArtifactRef,
		Status:                row.Status,
		PreviousReleaseID:     formatUUID(row.PreviousReleaseID),
		RolledBackToReleaseID: formatUUID(row.RolledBackToReleaseID),
		RequestedByMemberID:   formatUUID(row.RequestedByMemberID),
		RequestedByName:       row.RequestedByName,
		ApprovedByMemberID:    formatUUID(row.ApprovedByMemberID),
		ApprovedByName:        row.ApprovedByName,
		ApprovedAt:            fromPgTimestamptzPtr(row.ApprovedAt),
		DecisionNote:          row.DecisionNote,
		RolledBackByMemberID:  formatUUID(row.RolledBackByMemberID),
		RolledBackByName:      row.RolledBackByName,
		RolledBackAt:          fromPgTimestamptzPtr(row.RolledBackAt),
		RollbackReason:        row.RollbackReason,
		CreatedAt:             row.CreatedAt.Time,
		UpdatedAt:             row.UpdatedAt.Time,
	}
}
