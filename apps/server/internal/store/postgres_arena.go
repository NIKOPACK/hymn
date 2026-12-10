package store

import (
	"context"
	"errors"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/store/sqlcdb"
	"github.com/jackc/pgx/v5/pgtype"
)

// ListArenaTopics lists exploration topics within a team space.
func (r *PostgresRepository) ListArenaTopics(ctx context.Context, teamID string) ([]ArenaTopicRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return []ArenaTopicRecord{}, nil
	}
	rows, err := r.queries.ListArenaTopics(ctx, parsedTeamID)
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]ArenaTopicRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toArenaTopicFromList(row))
	}
	return out, nil
}

// CreateArenaTopic inserts a new exploration topic scoped to a team space.
func (r *PostgresRepository) CreateArenaTopic(ctx context.Context, params CreateArenaTopicParams) (ArenaTopicRecord, error) {
	if r.queries == nil {
		return ArenaTopicRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return ArenaTopicRecord{}, ErrNotFound
	}
	parsedMemberID, err := parseUUID(params.CreatedByMemberID)
	if err != nil {
		return ArenaTopicRecord{}, ErrNotFound
	}
	repoUUID, err := parseOptionalUUID(params.RepoID)
	if err != nil {
		return ArenaTopicRecord{}, ErrNotFound
	}
	taskUUID, err := parseOptionalUUID(params.TaskID)
	if err != nil {
		return ArenaTopicRecord{}, ErrNotFound
	}
	created, err := r.queries.CreateArenaTopic(ctx, sqlcdb.CreateArenaTopicParams{
		TeamID:            parsedTeamID,
		RepoID:            repoUUID,
		TaskID:            taskUUID,
		Title:             params.Title,
		Description:       params.Description,
		BaseBranch:        defaultNonEmpty(params.BaseBranch, "main"),
		BaseCommitSha:     params.BaseCommitSHA,
		Status:            "open",
		CreatedByMemberID: parsedMemberID,
	})
	if err != nil {
		return ArenaTopicRecord{}, mapDBError(err)
	}
	return r.GetArenaTopic(ctx, params.TeamID, formatUUID(created.ID))
}

// GetArenaTopic returns a single exploration topic with candidate and vote aggregates.
func (r *PostgresRepository) GetArenaTopic(ctx context.Context, teamID, topicID string) (ArenaTopicRecord, error) {
	if r.queries == nil {
		return ArenaTopicRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return ArenaTopicRecord{}, ErrNotFound
	}
	parsedTopicID, err := parseUUID(topicID)
	if err != nil {
		return ArenaTopicRecord{}, ErrNotFound
	}
	row, err := r.queries.GetArenaTopic(ctx, sqlcdb.GetArenaTopicParams{
		TeamID: parsedTeamID,
		ID:     parsedTopicID,
	})
	if err != nil {
		return ArenaTopicRecord{}, mapDBError(err)
	}
	return ArenaTopicRecord{
		ID:                 formatUUID(row.ID),
		TeamID:             formatUUID(row.TeamID),
		RepoID:             formatUUID(row.RepoID),
		TaskID:             formatUUID(row.TaskID),
		Title:              row.Title,
		Description:        row.Description,
		BaseBranch:         row.BaseBranch,
		BaseCommitSHA:      row.BaseCommitSha,
		Status:             row.Status,
		AdoptedCandidateID: formatUUID(row.AdoptedCandidateID),
		CandidateCount:     row.CandidateCount,
		VoteCount:          row.VoteCount,
		CreatedByMemberID:  formatUUID(row.CreatedByMemberID),
		CreatedAt:          row.CreatedAt.Time,
		UpdatedAt:          row.UpdatedAt.Time,
	}, nil
}

// CreateArenaCandidate inserts a candidate exploration branch for a topic.
func (r *PostgresRepository) CreateArenaCandidate(ctx context.Context, params CreateArenaCandidateParams) (ArenaCandidateRecord, error) {
	if r.queries == nil {
		return ArenaCandidateRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return ArenaCandidateRecord{}, ErrNotFound
	}
	parsedTopicID, err := parseUUID(params.TopicID)
	if err != nil {
		return ArenaCandidateRecord{}, ErrNotFound
	}
	parsedMemberID, err := parseUUID(params.MemberID)
	if err != nil {
		return ArenaCandidateRecord{}, ErrNotFound
	}
	wsUUID, err := parseOptionalUUID(params.WorkspaceID)
	if err != nil {
		return ArenaCandidateRecord{}, ErrNotFound
	}
	created, err := r.queries.CreateArenaCandidate(ctx, sqlcdb.CreateArenaCandidateParams{
		TeamID:             parsedTeamID,
		TopicID:            parsedTopicID,
		MemberID:           parsedMemberID,
		BranchName:         params.BranchName,
		Label:              params.Label,
		WorkspaceID:        wsUUID,
		PreviewContainerID: params.PreviewContainerID,
		PreviewRouteSlug:   params.PreviewRouteSlug,
		Status:             defaultNonEmpty(params.Status, "exploring"),
	})
	if err != nil {
		return ArenaCandidateRecord{}, mapDBError(err)
	}
	return r.GetArenaCandidate(ctx, params.TeamID, formatUUID(created.ID))
}

// GetArenaCandidate retrieves a single candidate scoped to a team space.
func (r *PostgresRepository) GetArenaCandidate(ctx context.Context, teamID, candidateID string) (ArenaCandidateRecord, error) {
	if r.queries == nil {
		return ArenaCandidateRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return ArenaCandidateRecord{}, ErrNotFound
	}
	parsedCandID, err := parseUUID(candidateID)
	if err != nil {
		return ArenaCandidateRecord{}, ErrNotFound
	}
	row, err := r.queries.GetArenaCandidate(ctx, sqlcdb.GetArenaCandidateParams{
		TeamID: parsedTeamID,
		ID:     parsedCandID,
	})
	if err != nil {
		return ArenaCandidateRecord{}, mapDBError(err)
	}
	return ArenaCandidateRecord{
		ID:                 formatUUID(row.ID),
		TeamID:             formatUUID(row.TeamID),
		TopicID:            formatUUID(row.TopicID),
		MemberID:           formatUUID(row.MemberID),
		MemberDisplayName:  row.MemberDisplayName,
		BranchName:         row.BranchName,
		Label:              row.Label,
		WorkspaceID:        formatUUID(row.WorkspaceID),
		PreviewContainerID: row.PreviewContainerID,
		PreviewRouteSlug:   row.PreviewRouteSlug,
		Status:             row.Status,
		CleanupStatus:      row.CleanupStatus,
		CleanupError:       row.CleanupError,
		CreatedAt:          row.CreatedAt.Time,
		UpdatedAt:          row.UpdatedAt.Time,
	}, nil
}

// GetArenaCandidateByPreviewSlug resolves a preview route slug within a team space.
func (r *PostgresRepository) GetArenaCandidateByPreviewSlug(ctx context.Context, teamID, slug string) (ArenaCandidateRecord, error) {
	if r.queries == nil {
		return ArenaCandidateRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return ArenaCandidateRecord{}, ErrNotFound
	}
	row, err := r.queries.GetArenaCandidateByPreviewSlug(ctx, sqlcdb.GetArenaCandidateByPreviewSlugParams{
		TeamID:           parsedTeamID,
		PreviewRouteSlug: slug,
	})
	if err != nil {
		return ArenaCandidateRecord{}, mapDBError(err)
	}
	return ArenaCandidateRecord{
		ID:                 formatUUID(row.ID),
		TeamID:             formatUUID(row.TeamID),
		TopicID:            formatUUID(row.TopicID),
		MemberID:           formatUUID(row.MemberID),
		MemberDisplayName:  row.MemberDisplayName,
		BranchName:         row.BranchName,
		Label:              row.Label,
		WorkspaceID:        formatUUID(row.WorkspaceID),
		PreviewContainerID: row.PreviewContainerID,
		PreviewRouteSlug:   row.PreviewRouteSlug,
		Status:             row.Status,
		CleanupStatus:      row.CleanupStatus,
		CleanupError:       row.CleanupError,
		CreatedAt:          row.CreatedAt.Time,
		UpdatedAt:          row.UpdatedAt.Time,
	}, nil
}

// ListArenaCandidatesByTopic lists candidates ordered deterministically within a topic.
func (r *PostgresRepository) ListArenaCandidatesByTopic(ctx context.Context, teamID, topicID string) ([]ArenaCandidateRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return []ArenaCandidateRecord{}, nil
	}
	parsedTopicID, err := parseUUID(topicID)
	if err != nil {
		return []ArenaCandidateRecord{}, nil
	}
	rows, err := r.queries.ListArenaCandidatesByTopic(ctx, sqlcdb.ListArenaCandidatesByTopicParams{
		TeamID:  parsedTeamID,
		TopicID: parsedTopicID,
	})
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]ArenaCandidateRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toArenaCandidateFromList(row))
	}
	return out, nil
}

// UpdateArenaCandidateCleanup persists post-adopt container/workspace teardown status.
func (r *PostgresRepository) UpdateArenaCandidateCleanup(ctx context.Context, teamID, candidateID, cleanupStatus, cleanupError string) (ArenaCandidateRecord, error) {
	if r.queries == nil {
		return ArenaCandidateRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return ArenaCandidateRecord{}, ErrNotFound
	}
	parsedCandID, err := parseUUID(candidateID)
	if err != nil {
		return ArenaCandidateRecord{}, ErrNotFound
	}
	if _, err := r.queries.UpdateArenaCandidateCleanup(ctx, sqlcdb.UpdateArenaCandidateCleanupParams{
		TeamID:        parsedTeamID,
		ID:            parsedCandID,
		CleanupStatus: cleanupStatus,
		CleanupError:  cleanupError,
	}); err != nil {
		return ArenaCandidateRecord{}, mapDBError(err)
	}
	return r.GetArenaCandidate(ctx, teamID, candidateID)
}

// CreatePreviewArtifact transactionally records a PreviewArtifact and updates candidate readiness/container metadata.
func (r *PostgresRepository) CreatePreviewArtifact(ctx context.Context, params CreatePreviewArtifactParams) (PreviewArtifactRecord, error) {
	if r.pool == nil {
		return PreviewArtifactRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return PreviewArtifactRecord{}, ErrNotFound
	}
	parsedCandID, err := parseUUID(params.CandidateID)
	if err != nil {
		return PreviewArtifactRecord{}, ErrNotFound
	}
	parsedMemberID, err := parseUUID(params.CreatedByMemberID)
	if err != nil {
		return PreviewArtifactRecord{}, ErrNotFound
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return PreviewArtifactRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)
	cand, err := qtx.LockArenaCandidateForArtifact(ctx, sqlcdb.LockArenaCandidateForArtifactParams{
		TeamID: parsedTeamID,
		ID:     parsedCandID,
	})
	if err != nil {
		return PreviewArtifactRecord{}, mapDBError(err)
	}

	created, err := qtx.CreatePreviewArtifact(ctx, sqlcdb.CreatePreviewArtifactParams{
		TeamID:              parsedTeamID,
		CandidateID:         parsedCandID,
		ArtifactType:        params.ArtifactType,
		Status:              params.Status,
		PreviewUrl:          params.PreviewURL,
		ScreenshotUrl:       params.ScreenshotURL,
		CommitSha:           params.CommitSHA,
		Platform:            params.Platform,
		ScreenshotsJson:     defaultNonEmpty(params.ScreenshotsJSON, "[]"),
		PixelDiffHeatmapUrl: params.PixelDiffHeatmapURL,
		RecordingUrl:        params.RecordingURL,
		InstallBinaryUrl:    params.InstallBinaryURL,
		OpenapiDiffJson:     params.OpenAPIDiffJSON,
		PerfMetricsJson:     params.PerfMetricsJSON,
		SampleResponseJson:  params.SampleResponseJSON,
		CreatedByMemberID:   parsedMemberID,
	})
	if err != nil {
		return PreviewArtifactRecord{}, mapDBError(err)
	}

	nextCandStatus := cand.Status
	if params.Status == "failed" && cand.Status == "synthesizing" {
		nextCandStatus = "failed"
	}
	if params.Status == "ready" && (cand.Status == "exploring" || cand.Status == "synthesizing" || cand.Status == "failed") {
		nextCandStatus = "ready"
	}
	containerID := cand.PreviewContainerID
	if params.PreviewContainerID != "" {
		containerID = params.PreviewContainerID
	}
	if nextCandStatus != cand.Status || containerID != cand.PreviewContainerID {
		if _, err := qtx.UpdateArenaCandidateMetadata(ctx, sqlcdb.UpdateArenaCandidateMetadataParams{
			TeamID:             parsedTeamID,
			ID:                 parsedCandID,
			Status:             nextCandStatus,
			PreviewContainerID: containerID,
		}); err != nil {
			return PreviewArtifactRecord{}, mapDBError(err)
		}
	}
	if params.Status == "ready" || params.Status == "failed" {
		if err := qtx.UpdateArenaSynthesisStatusByCandidate(ctx, sqlcdb.UpdateArenaSynthesisStatusByCandidateParams{
			TeamID:            parsedTeamID,
			ResultCandidateID: parsedCandID,
			Status:            params.Status,
		}); err != nil {
			return PreviewArtifactRecord{}, mapDBError(err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return PreviewArtifactRecord{}, mapDBError(err)
	}
	return toPreviewArtifactRecord(created), nil
}

// ListPreviewArtifactsByCandidate lists artifacts belonging to a single candidate branch.
func (r *PostgresRepository) ListPreviewArtifactsByCandidate(ctx context.Context, teamID, candidateID string) ([]PreviewArtifactRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return []PreviewArtifactRecord{}, nil
	}
	parsedCandID, err := parseUUID(candidateID)
	if err != nil {
		return []PreviewArtifactRecord{}, nil
	}
	rows, err := r.queries.ListPreviewArtifactsByCandidate(ctx, sqlcdb.ListPreviewArtifactsByCandidateParams{
		TeamID:      parsedTeamID,
		CandidateID: parsedCandID,
	})
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]PreviewArtifactRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toPreviewArtifactRecord(row))
	}
	return out, nil
}

// ListPreviewArtifactsByTopic lists all preview artifacts within a topic.
func (r *PostgresRepository) ListPreviewArtifactsByTopic(ctx context.Context, teamID, topicID string) ([]PreviewArtifactRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return []PreviewArtifactRecord{}, nil
	}
	parsedTopicID, err := parseUUID(topicID)
	if err != nil {
		return []PreviewArtifactRecord{}, nil
	}
	rows, err := r.queries.ListPreviewArtifactsByTopic(ctx, sqlcdb.ListPreviewArtifactsByTopicParams{
		TeamID:  parsedTeamID,
		TopicID: parsedTopicID,
	})
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]PreviewArtifactRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toPreviewArtifactRecord(row))
	}
	return out, nil
}

// FindOpenArenaCandidatesByBranch finds non-eliminated candidates in open topics matching branchName.
func (r *PostgresRepository) FindOpenArenaCandidatesByBranch(ctx context.Context, teamID, branchName string) ([]OpenArenaCandidateMatch, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return []OpenArenaCandidateMatch{}, nil
	}
	rows, err := r.queries.FindOpenArenaCandidatesByBranch(ctx, sqlcdb.FindOpenArenaCandidatesByBranchParams{
		TeamID:     parsedTeamID,
		BranchName: branchName,
	})
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]OpenArenaCandidateMatch, 0, len(rows))
	for _, row := range rows {
		out = append(out, OpenArenaCandidateMatch{
			Candidate: ArenaCandidateRecord{
				ID:                 formatUUID(row.ID),
				TeamID:             formatUUID(row.TeamID),
				TopicID:            formatUUID(row.TopicID),
				MemberID:           formatUUID(row.MemberID),
				MemberDisplayName:  row.MemberDisplayName,
				BranchName:         row.BranchName,
				Label:              row.Label,
				WorkspaceID:        formatUUID(row.WorkspaceID),
				PreviewContainerID: row.PreviewContainerID,
				PreviewRouteSlug:   row.PreviewRouteSlug,
				Status:             row.Status,
				CleanupStatus:      row.CleanupStatus,
				CleanupError:       row.CleanupError,
				CreatedAt:          row.CreatedAt.Time,
				UpdatedAt:          row.UpdatedAt.Time,
			},
			TopicRepoID: formatUUID(row.TopicRepoID),
		})
	}
	return out, nil
}

// GetArenaCandidateByTopicAndBranch retrieves a candidate within a topic by exact branchName.
func (r *PostgresRepository) GetArenaCandidateByTopicAndBranch(ctx context.Context, teamID, topicID, branchName string) (ArenaCandidateRecord, error) {
	if r.queries == nil {
		return ArenaCandidateRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return ArenaCandidateRecord{}, ErrNotFound
	}
	parsedTopicID, err := parseUUID(topicID)
	if err != nil {
		return ArenaCandidateRecord{}, ErrNotFound
	}
	row, err := r.queries.GetArenaCandidateByTopicAndBranch(ctx, sqlcdb.GetArenaCandidateByTopicAndBranchParams{
		TeamID:     parsedTeamID,
		TopicID:    parsedTopicID,
		BranchName: branchName,
	})
	if err != nil {
		return ArenaCandidateRecord{}, mapDBError(err)
	}
	return ArenaCandidateRecord{
		ID:                 formatUUID(row.ID),
		TeamID:             formatUUID(row.TeamID),
		TopicID:            formatUUID(row.TopicID),
		MemberID:           formatUUID(row.MemberID),
		MemberDisplayName:  row.MemberDisplayName,
		BranchName:         row.BranchName,
		Label:              row.Label,
		WorkspaceID:        formatUUID(row.WorkspaceID),
		PreviewContainerID: row.PreviewContainerID,
		PreviewRouteSlug:   row.PreviewRouteSlug,
		Status:             row.Status,
		CleanupStatus:      row.CleanupStatus,
		CleanupError:       row.CleanupError,
		CreatedAt:          row.CreatedAt.Time,
		UpdatedAt:          row.UpdatedAt.Time,
	}, nil
}

// CreateArenaPinComment persists a pin comment on a candidate preview or contract path.
func (r *PostgresRepository) CreateArenaPinComment(ctx context.Context, params CreateArenaPinParams) (ArenaPinCommentRecord, error) {
	if r.queries == nil {
		return ArenaPinCommentRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return ArenaPinCommentRecord{}, ErrNotFound
	}
	parsedTopicID, err := parseUUID(params.TopicID)
	if err != nil {
		return ArenaPinCommentRecord{}, ErrNotFound
	}
	parsedCandID, err := parseUUID(params.CandidateID)
	if err != nil {
		return ArenaPinCommentRecord{}, ErrNotFound
	}
	parsedAuthorID, err := parseUUID(params.AuthorMemberID)
	if err != nil {
		return ArenaPinCommentRecord{}, ErrNotFound
	}
	artifactUUID, err := parseOptionalUUID(params.ArtifactID)
	if err != nil {
		return ArenaPinCommentRecord{}, ErrNotFound
	}
	created, err := r.queries.CreateArenaPinComment(ctx, sqlcdb.CreateArenaPinCommentParams{
		TeamID:         parsedTeamID,
		TopicID:        parsedTopicID,
		CandidateID:    parsedCandID,
		AuthorMemberID: parsedAuthorID,
		ArtifactID:     artifactUUID,
		XPct:           params.XPct,
		YPct:           params.YPct,
		AnchorPath:     params.AnchorPath,
		Body:           params.Body,
	})
	if err != nil {
		return ArenaPinCommentRecord{}, mapDBError(err)
	}
	return r.GetArenaPinComment(ctx, params.TeamID, formatUUID(created.ID))
}

// GetArenaPinComment returns a pin comment scoped to a team space.
func (r *PostgresRepository) GetArenaPinComment(ctx context.Context, teamID, pinID string) (ArenaPinCommentRecord, error) {
	if r.queries == nil {
		return ArenaPinCommentRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return ArenaPinCommentRecord{}, ErrNotFound
	}
	parsedPinID, err := parseUUID(pinID)
	if err != nil {
		return ArenaPinCommentRecord{}, ErrNotFound
	}
	row, err := r.queries.GetArenaPinComment(ctx, sqlcdb.GetArenaPinCommentParams{
		TeamID: parsedTeamID,
		ID:     parsedPinID,
	})
	if err != nil {
		return ArenaPinCommentRecord{}, mapDBError(err)
	}
	return ArenaPinCommentRecord{
		ID:                formatUUID(row.ID),
		TeamID:            formatUUID(row.TeamID),
		TopicID:           formatUUID(row.TopicID),
		CandidateID:       formatUUID(row.CandidateID),
		AuthorMemberID:    formatUUID(row.AuthorMemberID),
		AuthorDisplayName: row.AuthorDisplayName,
		ArtifactID:        formatUUID(row.ArtifactID),
		XPct:              row.XPct,
		YPct:              row.YPct,
		AnchorPath:        row.AnchorPath,
		Body:              row.Body,
		Resolved:          row.Resolved,
		CreatedAt:         row.CreatedAt.Time,
		UpdatedAt:         row.UpdatedAt.Time,
	}, nil
}

// ListArenaPinCommentsByTopic lists pin comments across all candidates in a topic.
func (r *PostgresRepository) ListArenaPinCommentsByTopic(ctx context.Context, teamID, topicID string) ([]ArenaPinCommentRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return []ArenaPinCommentRecord{}, nil
	}
	parsedTopicID, err := parseUUID(topicID)
	if err != nil {
		return []ArenaPinCommentRecord{}, nil
	}
	rows, err := r.queries.ListArenaPinCommentsByTopic(ctx, sqlcdb.ListArenaPinCommentsByTopicParams{
		TeamID:  parsedTeamID,
		TopicID: parsedTopicID,
	})
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]ArenaPinCommentRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, ArenaPinCommentRecord{
			ID:                formatUUID(row.ID),
			TeamID:            formatUUID(row.TeamID),
			TopicID:           formatUUID(row.TopicID),
			CandidateID:       formatUUID(row.CandidateID),
			AuthorMemberID:    formatUUID(row.AuthorMemberID),
			AuthorDisplayName: row.AuthorDisplayName,
			ArtifactID:        formatUUID(row.ArtifactID),
			XPct:              row.XPct,
			YPct:              row.YPct,
			AnchorPath:        row.AnchorPath,
			Body:              row.Body,
			Resolved:          row.Resolved,
			CreatedAt:         row.CreatedAt.Time,
			UpdatedAt:         row.UpdatedAt.Time,
		})
	}
	return out, nil
}

// UpdateArenaPinComment updates a pin comment's body or resolution state.
func (r *PostgresRepository) UpdateArenaPinComment(ctx context.Context, teamID, pinID, body string, resolved bool) (ArenaPinCommentRecord, error) {
	if r.queries == nil {
		return ArenaPinCommentRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return ArenaPinCommentRecord{}, ErrNotFound
	}
	parsedPinID, err := parseUUID(pinID)
	if err != nil {
		return ArenaPinCommentRecord{}, ErrNotFound
	}
	if _, err := r.queries.UpdateArenaPinComment(ctx, sqlcdb.UpdateArenaPinCommentParams{
		TeamID:   parsedTeamID,
		ID:       parsedPinID,
		Body:     body,
		Resolved: resolved,
	}); err != nil {
		return ArenaPinCommentRecord{}, mapDBError(err)
	}
	return r.GetArenaPinComment(ctx, teamID, pinID)
}

// SetArenaVote toggles a member vote for a candidate idempotently and returns the updated candidate vote count.
func (r *PostgresRepository) SetArenaVote(ctx context.Context, teamID, topicID, candidateID, memberID string, voted bool) (int32, error) {
	if r.pool == nil {
		return 0, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return 0, ErrNotFound
	}
	parsedTopicID, err := parseUUID(topicID)
	if err != nil {
		return 0, ErrNotFound
	}
	parsedCandID, err := parseUUID(candidateID)
	if err != nil {
		return 0, ErrNotFound
	}
	parsedMemberID, err := parseUUID(memberID)
	if err != nil {
		return 0, ErrNotFound
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)
	if voted {
		if err := qtx.UpsertArenaVote(ctx, sqlcdb.UpsertArenaVoteParams{
			TeamID:      parsedTeamID,
			TopicID:     parsedTopicID,
			CandidateID: parsedCandID,
			MemberID:    parsedMemberID,
		}); err != nil {
			return 0, mapDBError(err)
		}
	} else {
		if err := qtx.DeleteArenaVote(ctx, sqlcdb.DeleteArenaVoteParams{
			TeamID:      parsedTeamID,
			CandidateID: parsedCandID,
			MemberID:    parsedMemberID,
		}); err != nil {
			return 0, mapDBError(err)
		}
	}

	count, err := qtx.CountArenaCandidateVotes(ctx, sqlcdb.CountArenaCandidateVotesParams{
		TeamID:      parsedTeamID,
		CandidateID: parsedCandID,
	})
	if err != nil {
		return 0, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, mapDBError(err)
	}
	return count, nil
}

// ListArenaVotesByTopic lists all votes cast inside a topic.
func (r *PostgresRepository) ListArenaVotesByTopic(ctx context.Context, teamID, topicID string) ([]ArenaVoteRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return []ArenaVoteRecord{}, nil
	}
	parsedTopicID, err := parseUUID(topicID)
	if err != nil {
		return []ArenaVoteRecord{}, nil
	}
	rows, err := r.queries.ListArenaVotesByTopic(ctx, sqlcdb.ListArenaVotesByTopicParams{
		TeamID:  parsedTeamID,
		TopicID: parsedTopicID,
	})
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]ArenaVoteRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, ArenaVoteRecord{
			ID:          formatUUID(row.ID),
			TeamID:      formatUUID(row.TeamID),
			TopicID:     formatUUID(row.TopicID),
			CandidateID: formatUUID(row.CandidateID),
			MemberID:    formatUUID(row.MemberID),
			CreatedAt:   row.CreatedAt.Time,
		})
	}
	return out, nil
}

// BeginArenaAdoption durably claims a topic in 'adopting' status before upstream Git merging.
func (r *PostgresRepository) BeginArenaAdoption(ctx context.Context, teamID, topicID, candidateID string, lease time.Duration) (ArenaTopicRecord, ArenaCandidateRecord, error) {
	if r.pool == nil {
		return ArenaTopicRecord{}, ArenaCandidateRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return ArenaTopicRecord{}, ArenaCandidateRecord{}, ErrNotFound
	}
	parsedTopicID, err := parseUUID(topicID)
	if err != nil {
		return ArenaTopicRecord{}, ArenaCandidateRecord{}, ErrNotFound
	}
	parsedCandID, err := parseUUID(candidateID)
	if err != nil {
		return ArenaTopicRecord{}, ArenaCandidateRecord{}, ErrNotFound
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return ArenaTopicRecord{}, ArenaCandidateRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)
	topicRow, err := qtx.GetArenaTopicForUpdate(ctx, sqlcdb.GetArenaTopicForUpdateParams{
		TeamID: parsedTeamID,
		ID:     parsedTopicID,
	})
	if err != nil {
		return ArenaTopicRecord{}, ArenaCandidateRecord{}, mapDBError(err)
	}

	candRow, err := qtx.GetArenaCandidate(ctx, sqlcdb.GetArenaCandidateParams{
		TeamID: parsedTeamID,
		ID:     parsedCandID,
	})
	if err != nil || candRow.TopicID != topicRow.ID {
		if err != nil && !errors.Is(mapDBError(err), ErrNotFound) {
			return ArenaTopicRecord{}, ArenaCandidateRecord{}, mapDBError(err)
		}
		return ArenaTopicRecord{}, ArenaCandidateRecord{}, ErrNotFound
	}

	if candRow.Status != "exploring" && candRow.Status != "ready" {
		return ArenaTopicRecord{}, ArenaCandidateRecord{}, ErrConflict
	}
	switch topicRow.Status {
	case "open":
		// Ready to claim.
	case "adopting":
		if formatUUID(topicRow.AdoptedCandidateID) != candidateID {
			return ArenaTopicRecord{}, ArenaCandidateRecord{}, ErrConflict
		}
		if lease > 0 && time.Since(topicRow.UpdatedAt.Time) < lease {
			return ArenaTopicRecord{}, ArenaCandidateRecord{}, ErrConflict
		}
	default:
		return ArenaTopicRecord{}, ArenaCandidateRecord{}, ErrConflict
	}

	if _, err := qtx.BeginArenaTopicAdoption(ctx, sqlcdb.BeginArenaTopicAdoptionParams{
		TeamID:             parsedTeamID,
		ID:                 parsedTopicID,
		AdoptedCandidateID: parsedCandID,
	}); err != nil {
		mapped := mapDBError(err)
		if errors.Is(mapped, ErrNotFound) {
			return ArenaTopicRecord{}, ArenaCandidateRecord{}, ErrConflict
		}
		return ArenaTopicRecord{}, ArenaCandidateRecord{}, mapped
	}

	if err := tx.Commit(ctx); err != nil {
		return ArenaTopicRecord{}, ArenaCandidateRecord{}, mapDBError(err)
	}

	topicRec, err := r.GetArenaTopic(ctx, teamID, topicID)
	if err != nil {
		return ArenaTopicRecord{}, ArenaCandidateRecord{}, err
	}
	candRec, err := r.GetArenaCandidate(ctx, teamID, candidateID)
	if err != nil {
		return ArenaTopicRecord{}, ArenaCandidateRecord{}, err
	}
	return topicRec, candRec, nil
}

// AbortArenaAdoption releases an 'adopting' lock back to 'open' when pre-merge validation or merge conflict guarantees no merge occurred.
func (r *PostgresRepository) AbortArenaAdoption(ctx context.Context, teamID, topicID, candidateID string) error {
	if r.queries == nil {
		return ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return nil
	}
	parsedTopicID, err := parseUUID(topicID)
	if err != nil {
		return nil
	}
	parsedCandID, err := parseUUID(candidateID)
	if err != nil {
		return nil
	}
	if _, err := r.queries.AbortArenaTopicAdoption(ctx, sqlcdb.AbortArenaTopicAdoptionParams{
		TeamID:             parsedTeamID,
		ID:                 parsedTopicID,
		AdoptedCandidateID: parsedCandID,
	}); err != nil {
		mapped := mapDBError(err)
		if errors.Is(mapped, ErrNotFound) {
			return nil
		}
		return mapped
	}
	return nil
}

// AdoptArenaCandidate transactionally marks the winning candidate adopted, eliminates siblings, destroys sibling artifacts, and updates any linked task.
func (r *PostgresRepository) AdoptArenaCandidate(ctx context.Context, params AdoptArenaParams) (AdoptArenaResult, error) {
	if r.pool == nil {
		return AdoptArenaResult{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return AdoptArenaResult{}, ErrNotFound
	}
	parsedTopicID, err := parseUUID(params.TopicID)
	if err != nil {
		return AdoptArenaResult{}, ErrNotFound
	}
	parsedWinnerID, err := parseUUID(params.CandidateID)
	if err != nil {
		return AdoptArenaResult{}, ErrNotFound
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return AdoptArenaResult{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)
	topicRow, err := qtx.GetArenaTopicForUpdate(ctx, sqlcdb.GetArenaTopicForUpdateParams{
		TeamID: parsedTeamID,
		ID:     parsedTopicID,
	})
	if err != nil {
		return AdoptArenaResult{}, mapDBError(err)
	}
	if topicRow.Status != "open" && (topicRow.Status != "adopting" || formatUUID(topicRow.AdoptedCandidateID) != params.CandidateID) {
		return AdoptArenaResult{}, ErrConflict
	}

	candidates, err := qtx.ListArenaCandidatesByTopic(ctx, sqlcdb.ListArenaCandidatesByTopicParams{
		TeamID:  parsedTeamID,
		TopicID: parsedTopicID,
	})
	if err != nil {
		return AdoptArenaResult{}, mapDBError(err)
	}

	winnerFound := false
	eliminated := make([]ArenaCandidateRecord, 0, len(candidates))
	for _, cand := range candidates {
		if cand.ID == parsedWinnerID {
			winnerFound = true
			if _, err := qtx.MarkArenaCandidateAdopted(ctx, sqlcdb.MarkArenaCandidateAdoptedParams{
				TeamID: parsedTeamID,
				ID:     cand.ID,
			}); err != nil {
				return AdoptArenaResult{}, mapDBError(err)
			}
			continue
		}
		if _, err := qtx.MarkArenaCandidateEliminated(ctx, sqlcdb.MarkArenaCandidateEliminatedParams{
			TeamID: parsedTeamID,
			ID:     cand.ID,
		}); err != nil {
			return AdoptArenaResult{}, mapDBError(err)
		}
		if err := qtx.MarkCandidatePreviewArtifactsDestroyed(ctx, sqlcdb.MarkCandidatePreviewArtifactsDestroyedParams{
			TeamID:      parsedTeamID,
			CandidateID: cand.ID,
		}); err != nil {
			return AdoptArenaResult{}, mapDBError(err)
		}
		rec := toArenaCandidateFromList(cand)
		rec.Status = "eliminated"
		eliminated = append(eliminated, rec)
	}
	if !winnerFound {
		return AdoptArenaResult{}, ErrNotFound
	}

	if _, err := qtx.MarkArenaTopicAdopted(ctx, sqlcdb.MarkArenaTopicAdoptedParams{
		TeamID:             parsedTeamID,
		ID:                 parsedTopicID,
		AdoptedCandidateID: parsedWinnerID,
	}); err != nil {
		mapped := mapDBError(err)
		if errors.Is(mapped, ErrNotFound) {
			return AdoptArenaResult{}, ErrConflict
		}
		return AdoptArenaResult{}, mapped
	}

	if topicRow.TaskID.Valid {
		taskRow, taskErr := qtx.GetTaskCard(ctx, sqlcdb.GetTaskCardParams{
			TeamID: parsedTeamID,
			ID:     topicRow.TaskID,
		})
		if taskErr == nil {
			prURL := taskRow.PrUrl
			prStatus := taskRow.PrStatus
			if params.PRURL != "" {
				prURL = params.PRURL
				prStatus = "pr_merged"
			} else if prStatus == "pr_open" {
				prStatus = "pr_merged"
			}
			winnerCand, _ := qtx.GetArenaCandidate(ctx, sqlcdb.GetArenaCandidateParams{
				TeamID: parsedTeamID,
				ID:     parsedWinnerID,
			})
			if _, updErr := qtx.UpdateTaskCard(ctx, sqlcdb.UpdateTaskCardParams{
				TeamID:           parsedTeamID,
				ID:               topicRow.TaskID,
				Title:            taskRow.Title,
				Description:      taskRow.Description,
				Kind:             taskRow.Kind,
				Status:           "done",
				Priority:         taskRow.Priority,
				AssigneeMemberID: taskRow.AssigneeMemberID,
				BranchName:       defaultNonEmpty(winnerCand.BranchName, taskRow.BranchName),
				PrUrl:            prURL,
				PrStatus:         prStatus,
			}); updErr != nil {
				return AdoptArenaResult{}, mapDBError(updErr)
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return AdoptArenaResult{}, mapDBError(err)
	}

	updatedTopic, err := r.GetArenaTopic(ctx, params.TeamID, params.TopicID)
	if err != nil {
		return AdoptArenaResult{}, err
	}
	adoptedCand, err := r.GetArenaCandidate(ctx, params.TeamID, params.CandidateID)
	if err != nil {
		return AdoptArenaResult{}, err
	}
	return AdoptArenaResult{
		Topic:                updatedTopic,
		AdoptedCandidate:     adoptedCand,
		EliminatedCandidates: eliminated,
	}, nil
}

func toArenaTopicFromList(row sqlcdb.ListArenaTopicsRow) ArenaTopicRecord {
	return ArenaTopicRecord{
		ID:                 formatUUID(row.ID),
		TeamID:             formatUUID(row.TeamID),
		RepoID:             formatUUID(row.RepoID),
		TaskID:             formatUUID(row.TaskID),
		Title:              row.Title,
		Description:        row.Description,
		BaseBranch:         row.BaseBranch,
		BaseCommitSHA:      row.BaseCommitSha,
		Status:             row.Status,
		AdoptedCandidateID: formatUUID(row.AdoptedCandidateID),
		CandidateCount:     row.CandidateCount,
		VoteCount:          row.VoteCount,
		CreatedByMemberID:  formatUUID(row.CreatedByMemberID),
		CreatedAt:          row.CreatedAt.Time,
		UpdatedAt:          row.UpdatedAt.Time,
	}
}

func toArenaCandidateFromList(row sqlcdb.ListArenaCandidatesByTopicRow) ArenaCandidateRecord {
	return ArenaCandidateRecord{
		ID:                 formatUUID(row.ID),
		TeamID:             formatUUID(row.TeamID),
		TopicID:            formatUUID(row.TopicID),
		MemberID:           formatUUID(row.MemberID),
		MemberDisplayName:  row.MemberDisplayName,
		BranchName:         row.BranchName,
		Label:              row.Label,
		WorkspaceID:        formatUUID(row.WorkspaceID),
		PreviewContainerID: row.PreviewContainerID,
		PreviewRouteSlug:   row.PreviewRouteSlug,
		Status:             row.Status,
		CleanupStatus:      row.CleanupStatus,
		CleanupError:       row.CleanupError,
		CreatedAt:          row.CreatedAt.Time,
		UpdatedAt:          row.UpdatedAt.Time,
	}
}

func toPreviewArtifactRecord(row sqlcdb.HymnPreviewArtifact) PreviewArtifactRecord {
	return PreviewArtifactRecord{
		ID:                  formatUUID(row.ID),
		TeamID:              formatUUID(row.TeamID),
		CandidateID:         formatUUID(row.CandidateID),
		ArtifactType:        row.ArtifactType,
		Status:              row.Status,
		PreviewURL:          row.PreviewUrl,
		ScreenshotURL:       row.ScreenshotUrl,
		CommitSHA:           row.CommitSha,
		Platform:            row.Platform,
		ScreenshotsJSON:     defaultNonEmpty(row.ScreenshotsJson, "[]"),
		PixelDiffHeatmapURL: row.PixelDiffHeatmapUrl,
		RecordingURL:        row.RecordingUrl,
		InstallBinaryURL:    row.InstallBinaryUrl,
		OpenAPIDiffJSON:     row.OpenapiDiffJson,
		PerfMetricsJSON:     row.PerfMetricsJson,
		SampleResponseJSON:  row.SampleResponseJson,
		CreatedByMemberID:   formatUUID(row.CreatedByMemberID),
		CreatedAt:           row.CreatedAt.Time,
	}
}

// Keep pgtype referenced cleanly when compiled standalone.
var _ = pgtype.UUID{}
