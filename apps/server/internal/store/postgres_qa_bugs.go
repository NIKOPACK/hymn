package store

import (
	"context"
	"errors"

	"github.com/hymn-dev/hymn/apps/server/internal/store/sqlcdb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ListQAPreviewCandidates lists ready/exploring candidates across open Arena topics along with their artifacts and open bug counts.
func (r *PostgresRepository) ListQAPreviewCandidates(ctx context.Context, teamID string) ([]QAPreviewCandidateRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return []QAPreviewCandidateRecord{}, nil
	}

	candRows, err := r.queries.ListQAPreviewCandidates(ctx, parsedTeamID)
	if err != nil {
		return nil, mapDBError(err)
	}
	artRows, err := r.queries.ListPreviewArtifactsForOpenTopics(ctx, parsedTeamID)
	if err != nil {
		return nil, mapDBError(err)
	}

	artsByCand := make(map[string][]PreviewArtifactRecord)
	for _, row := range artRows {
		candID := formatUUID(row.CandidateID)
		artsByCand[candID] = append(artsByCand[candID], toPreviewArtifactRecord(sqlcdb.HymnPreviewArtifact{
			ID:                  row.ID,
			TeamID:              row.TeamID,
			CandidateID:         row.CandidateID,
			ArtifactType:        row.ArtifactType,
			Status:              row.Status,
			PreviewUrl:          row.PreviewUrl,
			ScreenshotUrl:       row.ScreenshotUrl,
			CommitSha:           row.CommitSha,
			Platform:            row.Platform,
			ScreenshotsJson:     row.ScreenshotsJson,
			PixelDiffHeatmapUrl: row.PixelDiffHeatmapUrl,
			RecordingUrl:        row.RecordingUrl,
			InstallBinaryUrl:    row.InstallBinaryUrl,
			OpenapiDiffJson:     row.OpenapiDiffJson,
			PerfMetricsJson:     row.PerfMetricsJson,
			SampleResponseJson:  row.SampleResponseJson,
			CreatedByMemberID:   row.CreatedByMemberID,
			CreatedAt:           row.CreatedAt,
		}))
	}

	out := make([]QAPreviewCandidateRecord, 0, len(candRows))
	for _, row := range candRows {
		candID := formatUUID(row.ID)
		arts := artsByCand[candID]
		if arts == nil {
			arts = []PreviewArtifactRecord{}
		}
		out = append(out, QAPreviewCandidateRecord{
			CandidateID:       candID,
			TeamID:            formatUUID(row.TeamID),
			TopicID:           formatUUID(row.TopicID),
			TopicTitle:        row.TopicTitle,
			RepoID:            formatUUID(row.RepoID),
			MemberID:          formatUUID(row.MemberID),
			MemberDisplayName: row.MemberDisplayName,
			BranchName:        row.BranchName,
			Label:             row.Label,
			WorkspaceID:       formatUUID(row.WorkspaceID),
			WorkspaceStatus:   row.WorkspaceStatus,
			PreviewRouteSlug:  row.PreviewRouteSlug,
			CandidateStatus:   row.CandidateStatus,
			OpenBugCount:      row.OpenBugCount,
			Artifacts:         arts,
			CreatedAt:         row.CreatedAt.Time,
			UpdatedAt:         row.UpdatedAt.Time,
		})
	}
	return out, nil
}

// CreateBugReportWithTask atomically creates a bug task card and its linked BugReport record.
func (r *PostgresRepository) CreateBugReportWithTask(ctx context.Context, params CreateBugReportParams) (BugReportRecord, error) {
	if r.pool == nil {
		return BugReportRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return BugReportRecord{}, ErrNotFound
	}
	parsedReporterID, err := parseUUID(params.ReporterMemberID)
	if err != nil {
		return BugReportRecord{}, ErrNotFound
	}
	repoUUID, err := parseOptionalUUID(params.RepoID)
	if err != nil {
		return BugReportRecord{}, ErrInvalidInput
	}
	candUUID, err := parseOptionalUUID(params.CandidateID)
	if err != nil {
		return BugReportRecord{}, ErrInvalidInput
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return BugReportRecord{}, mapDBError(err)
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
				return BugReportRecord{}, ErrNotFound
			}
			return BugReportRecord{}, mapDBError(repoErr)
		}
	}

	branchName := params.BranchName
	if candUUID.Valid {
		candRow, candErr := qtx.GetArenaCandidate(ctx, sqlcdb.GetArenaCandidateParams{
			TeamID: parsedTeamID,
			ID:     candUUID,
		})
		if candErr != nil {
			if errors.Is(candErr, pgx.ErrNoRows) {
				return BugReportRecord{}, ErrNotFound
			}
			return BugReportRecord{}, mapDBError(candErr)
		}
		if branchName == "" {
			branchName = candRow.BranchName
		}
	}

	if err := qtx.AcquireTaskSequenceLock(ctx); err != nil {
		return BugReportRecord{}, mapDBError(err)
	}
	nextSeq, err := qtx.NextTeamTaskSeqNumber(ctx, parsedTeamID)
	if err != nil {
		return BugReportRecord{}, mapDBError(err)
	}

	taskRow, err := qtx.CreateTaskCard(ctx, sqlcdb.CreateTaskCardParams{
		TeamID:            parsedTeamID,
		RepoID:            repoUUID,
		SeqNumber:         nextSeq,
		ExternalIssueID:   "",
		Title:             params.Title,
		Description:       params.Description,
		Kind:              "bug",
		Status:            "todo",
		Priority:          defaultNonEmpty(params.Priority, "medium"),
		AssigneeMemberID:  pgtype.UUID{},
		BranchName:        branchName,
		PrUrl:             "",
		PrStatus:          "none",
		WorkspaceID:       pgtype.UUID{},
		CreatedByMemberID: parsedReporterID,
	})
	if err != nil {
		return BugReportRecord{}, mapDBError(err)
	}

	bugRow, err := qtx.CreateBugReport(ctx, sqlcdb.CreateBugReportParams{
		TeamID:            parsedTeamID,
		TaskID:            taskRow.ID,
		CandidateID:       candUUID,
		ReporterMemberID:  parsedReporterID,
		PreviewUrl:        params.PreviewURL,
		BranchName:        branchName,
		CommitSha:         params.CommitSHA,
		Viewport:          params.Viewport,
		UserAgent:         params.UserAgent,
		ReproSteps:        params.ReproSteps,
		ScreenshotDataUrl: params.ScreenshotDataURL,
		AnnotationsJson:   defaultNonEmpty(params.AnnotationsJSON, "[]"),
		ConsoleErrorsJson: defaultNonEmpty(params.ConsoleErrorsJSON, "[]"),
		NetworkErrorsJson: defaultNonEmpty(params.NetworkErrorsJSON, "[]"),
	})
	if err != nil {
		return BugReportRecord{}, mapDBError(err)
	}

	fullRow, err := qtx.GetBugReport(ctx, sqlcdb.GetBugReportParams{
		TeamID: parsedTeamID,
		ID:     bugRow.ID,
	})
	if err != nil {
		return BugReportRecord{}, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return BugReportRecord{}, mapDBError(err)
	}
	return toBugReportFromGet(fullRow), nil
}

// ListBugReports lists all bug reports for a team ordered newest first.
func (r *PostgresRepository) ListBugReports(ctx context.Context, teamID string) ([]BugReportRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return []BugReportRecord{}, nil
	}
	rows, err := r.queries.ListBugReports(ctx, parsedTeamID)
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]BugReportRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toBugReportFromList(row))
	}
	return out, nil
}

// GetBugReport returns a single bug report scoped to a team.
func (r *PostgresRepository) GetBugReport(ctx context.Context, teamID, bugID string) (BugReportRecord, error) {
	if r.queries == nil {
		return BugReportRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return BugReportRecord{}, ErrNotFound
	}
	parsedBugID, err := parseUUID(bugID)
	if err != nil {
		return BugReportRecord{}, ErrNotFound
	}
	row, err := r.queries.GetBugReport(ctx, sqlcdb.GetBugReportParams{
		TeamID: parsedTeamID,
		ID:     parsedBugID,
	})
	if err != nil {
		return BugReportRecord{}, mapDBError(err)
	}
	return toBugReportFromGet(row), nil
}

func toBugReportFromList(row sqlcdb.ListBugReportsRow) BugReportRecord {
	return BugReportRecord{
		ID:                  formatUUID(row.ID),
		TeamID:              formatUUID(row.TeamID),
		TaskID:              formatUUID(row.TaskID),
		CandidateID:         formatUUID(row.CandidateID),
		ReporterMemberID:    formatUUID(row.ReporterMemberID),
		ReporterDisplayName: row.ReporterDisplayName,
		PreviewURL:          row.PreviewUrl,
		BranchName:          row.BranchName,
		CommitSHA:           row.CommitSha,
		Viewport:            row.Viewport,
		UserAgent:           row.UserAgent,
		ReproSteps:          row.ReproSteps,
		ScreenshotDataURL:   row.ScreenshotDataUrl,
		AnnotationsJSON:     defaultNonEmpty(row.AnnotationsJson, "[]"),
		ConsoleErrorsJSON:   defaultNonEmpty(row.ConsoleErrorsJson, "[]"),
		NetworkErrorsJSON:   defaultNonEmpty(row.NetworkErrorsJson, "[]"),
		CreatedAt:           row.CreatedAt.Time,
		TaskSeqNumber:       row.TaskSeqNumber,
		TaskTitle:           row.TaskTitle,
		TaskDescription:     row.TaskDescription,
		TaskStatus:          row.TaskStatus,
		TaskPriority:        row.TaskPriority,
		TaskRepoID:          formatUUID(row.TaskRepoID),
	}
}

func toBugReportFromGet(row sqlcdb.GetBugReportRow) BugReportRecord {
	return BugReportRecord{
		ID:                  formatUUID(row.ID),
		TeamID:              formatUUID(row.TeamID),
		TaskID:              formatUUID(row.TaskID),
		CandidateID:         formatUUID(row.CandidateID),
		ReporterMemberID:    formatUUID(row.ReporterMemberID),
		ReporterDisplayName: row.ReporterDisplayName,
		PreviewURL:          row.PreviewUrl,
		BranchName:          row.BranchName,
		CommitSHA:           row.CommitSha,
		Viewport:            row.Viewport,
		UserAgent:           row.UserAgent,
		ReproSteps:          row.ReproSteps,
		ScreenshotDataURL:   row.ScreenshotDataUrl,
		AnnotationsJSON:     defaultNonEmpty(row.AnnotationsJson, "[]"),
		ConsoleErrorsJSON:   defaultNonEmpty(row.ConsoleErrorsJson, "[]"),
		NetworkErrorsJSON:   defaultNonEmpty(row.NetworkErrorsJson, "[]"),
		CreatedAt:           row.CreatedAt.Time,
		TaskSeqNumber:       row.TaskSeqNumber,
		TaskTitle:           row.TaskTitle,
		TaskDescription:     row.TaskDescription,
		TaskStatus:          row.TaskStatus,
		TaskPriority:        row.TaskPriority,
		TaskRepoID:          formatUUID(row.TaskRepoID),
	}
}
