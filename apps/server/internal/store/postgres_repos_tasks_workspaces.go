package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/store/sqlcdb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ListTeamRepos lists connected git repositories for a team space.
func (r *PostgresRepository) ListTeamRepos(ctx context.Context, teamID string) ([]GitRepoRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return []GitRepoRecord{}, nil
	}
	rows, err := r.queries.ListGitRepositories(ctx, parsedTeamID)
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]GitRepoRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toGitRepoRecord(row))
	}
	return out, nil
}

// CreateGitRepository persists a newly connected repository for a team space.
func (r *PostgresRepository) CreateGitRepository(ctx context.Context, params CreateRepoParams) (GitRepoRecord, error) {
	if r.queries == nil {
		return GitRepoRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return GitRepoRecord{}, ErrNotFound
	}
	row, err := r.queries.CreateGitRepository(ctx, sqlcdb.CreateGitRepositoryParams{
		TeamID:               parsedTeamID,
		Provider:             params.Provider,
		Name:                 params.Name,
		RemoteUrl:            params.RemoteURL,
		Owner:                params.Owner,
		RepoName:             params.RepoName,
		DefaultBranch:        params.DefaultBranch,
		EncryptedAccessToken: params.EncryptedAccessToken,
	})
	if err != nil {
		return GitRepoRecord{}, mapDBError(err)
	}
	return toGitRepoRecord(row), nil
}

// GetGitRepository returns a connected repository within a team space.
func (r *PostgresRepository) GetGitRepository(ctx context.Context, teamID, repoID string) (GitRepoRecord, error) {
	if r.queries == nil {
		return GitRepoRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return GitRepoRecord{}, ErrNotFound
	}
	parsedRepoID, err := parseUUID(repoID)
	if err != nil {
		return GitRepoRecord{}, ErrNotFound
	}
	row, err := r.queries.GetGitRepository(ctx, sqlcdb.GetGitRepositoryParams{
		TeamID: parsedTeamID,
		ID:     parsedRepoID,
	})
	if err != nil {
		return GitRepoRecord{}, mapDBError(err)
	}
	return toGitRepoRecord(row), nil
}

// GetGitRepositoryByID returns a connected repository by ID (for HMAC-authenticated CI webhooks).
func (r *PostgresRepository) GetGitRepositoryByID(ctx context.Context, repoID string) (GitRepoRecord, error) {
	if r.queries == nil {
		return GitRepoRecord{}, ErrDatabaseUnavailable
	}
	parsedRepoID, err := parseUUID(repoID)
	if err != nil {
		return GitRepoRecord{}, ErrNotFound
	}
	row, err := r.queries.GetGitRepositoryByID(ctx, parsedRepoID)
	if err != nil {
		return GitRepoRecord{}, mapDBError(err)
	}
	return toGitRepoRecord(row), nil
}

// SetGitRepositoryCIWebhookSecret stores the AES-GCM sealed CI webhook secret for a repository.
func (r *PostgresRepository) SetGitRepositoryCIWebhookSecret(ctx context.Context, teamID, repoID, encryptedSecret string) (GitRepoRecord, error) {
	if r.queries == nil {
		return GitRepoRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return GitRepoRecord{}, ErrNotFound
	}
	parsedRepoID, err := parseUUID(repoID)
	if err != nil {
		return GitRepoRecord{}, ErrNotFound
	}
	row, err := r.queries.SetGitRepositoryCIWebhookSecret(ctx, sqlcdb.SetGitRepositoryCIWebhookSecretParams{
		TeamID:                   parsedTeamID,
		ID:                       parsedRepoID,
		EncryptedCiWebhookSecret: encryptedSecret,
	})
	if err != nil {
		return GitRepoRecord{}, mapDBError(err)
	}
	return toGitRepoRecord(row), nil
}

// ApplyRepoSync transactionally deduplicates sync events, upserts task cards, and advances the repo bookmark.
func (r *PostgresRepository) ApplyRepoSync(ctx context.Context, params ApplyRepoSyncParams) (ApplyRepoSyncResult, error) {
	if r.pool == nil {
		return ApplyRepoSyncResult{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return ApplyRepoSyncResult{}, ErrNotFound
	}
	parsedRepoID, err := parseUUID(params.RepoID)
	if err != nil {
		return ApplyRepoSyncResult{}, ErrNotFound
	}
	parsedMemberID, err := parseUUID(params.MemberID)
	if err != nil {
		return ApplyRepoSyncResult{}, ErrNotFound
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return ApplyRepoSyncResult{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	if _, err := qtx.GetGitRepository(ctx, sqlcdb.GetGitRepositoryParams{
		TeamID: parsedTeamID,
		ID:     parsedRepoID,
	}); err != nil {
		return ApplyRepoSyncResult{}, mapDBError(err)
	}

	if len(params.Events) > 0 {
		if err := qtx.AcquireTaskSequenceLock(ctx); err != nil {
			return ApplyRepoSyncResult{}, mapDBError(err)
		}
	}

	var eventsApplied int32
	var tasksUpserted int32
	for _, ev := range params.Events {
		inserted, insErr := qtx.InsertGitSyncEvent(ctx, sqlcdb.InsertGitSyncEventParams{
			RepoID:          parsedRepoID,
			ExternalEventID: ev.ExternalEventID,
			EventType:       ev.EventType,
			CursorValue:     ev.CursorValue,
			CommitSha:       ev.CommitSHA,
		})
		if insErr != nil {
			return ApplyRepoSyncResult{}, mapDBError(insErr)
		}
		if inserted > 0 {
			eventsApplied++
		}
		if ev.ExternalIssueID == "" {
			continue
		}

		existing, findErr := qtx.GetTaskCardByExternalIssue(ctx, sqlcdb.GetTaskCardByExternalIssueParams{
			RepoID:          parsedRepoID,
			ExternalIssueID: ev.ExternalIssueID,
		})
		if errors.Is(findErr, pgx.ErrNoRows) {
			nextSeq, seqErr := qtx.NextTeamTaskSeqNumber(ctx, parsedTeamID)
			if seqErr != nil {
				return ApplyRepoSyncResult{}, mapDBError(seqErr)
			}
			_, createErr := qtx.CreateTaskCard(ctx, sqlcdb.CreateTaskCardParams{
				TeamID:            parsedTeamID,
				RepoID:            parsedRepoID,
				SeqNumber:         nextSeq,
				ExternalIssueID:   ev.ExternalIssueID,
				Title:             ev.Title,
				Description:       ev.Description,
				Kind:              defaultNonEmpty(ev.Kind, "task"),
				Status:            defaultNonEmpty(ev.Status, "todo"),
				Priority:          "medium",
				AssigneeMemberID:  pgtype.UUID{},
				BranchName:        "",
				PrUrl:             ev.PRURL,
				PrStatus:          defaultNonEmpty(ev.PRStatus, "none"),
				WorkspaceID:       pgtype.UUID{},
				CreatedByMemberID: parsedMemberID,
			})
			if createErr != nil {
				return ApplyRepoSyncResult{}, mapDBError(createErr)
			}
			tasksUpserted++
			continue
		}
		if findErr != nil {
			return ApplyRepoSyncResult{}, mapDBError(findErr)
		}

		if inserted == 0 {
			continue
		}
		prURL := existing.PrUrl
		if ev.PRURL != "" {
			prURL = ev.PRURL
		}
		prStatus := existing.PrStatus
		if ev.PRStatus != "" && ev.PRStatus != "none" {
			prStatus = ev.PRStatus
		}
		if _, updErr := qtx.UpdateTaskCard(ctx, sqlcdb.UpdateTaskCardParams{
			TeamID:           parsedTeamID,
			ID:               existing.ID,
			Title:            defaultNonEmpty(ev.Title, existing.Title),
			Description:      ev.Description,
			Kind:             defaultNonEmpty(ev.Kind, existing.Kind),
			Status:           MergeSyncedTaskStatus(existing.Status, ev.Status),
			Priority:         existing.Priority,
			AssigneeMemberID: existing.AssigneeMemberID,
			BranchName:       existing.BranchName,
			PrUrl:            prURL,
			PrStatus:         prStatus,
		}); updErr != nil {
			return ApplyRepoSyncResult{}, mapDBError(updErr)
		}
		tasksUpserted++
	}

	updatedRepo, err := qtx.UpdateGitRepositoryBookmark(ctx, sqlcdb.UpdateGitRepositoryBookmarkParams{
		ID:                    parsedRepoID,
		LastSyncedEventCursor: params.NewCursor,
		LastCommitSha:         params.NewCommitSHA,
	})
	if err != nil {
		return ApplyRepoSyncResult{}, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return ApplyRepoSyncResult{}, mapDBError(err)
	}

	return ApplyRepoSyncResult{
		Repo:          toGitRepoRecord(updatedRepo),
		EventsApplied: eventsApplied,
		TasksUpserted: tasksUpserted,
	}, nil
}

// ListTeamTasks lists all task cards for a team ordered newest sequence first.
func (r *PostgresRepository) ListTeamTasks(ctx context.Context, teamID string) ([]TaskCardRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return []TaskCardRecord{}, nil
	}
	rows, err := r.queries.ListTeamTaskCards(ctx, parsedTeamID)
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]TaskCardRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, TaskCardRecord{
			ID:                  formatUUID(row.ID),
			TeamID:              formatUUID(row.TeamID),
			RepoID:              formatUUID(row.RepoID),
			SeqNumber:           row.SeqNumber,
			ExternalIssueID:     row.ExternalIssueID,
			Title:               row.Title,
			Description:         row.Description,
			Kind:                row.Kind,
			Status:              row.Status,
			Priority:            row.Priority,
			AssigneeMemberID:    formatUUID(row.AssigneeMemberID),
			AssigneeDisplayName: row.AssigneeDisplayName,
			BranchName:          row.BranchName,
			PRURL:               row.PrUrl,
			PRStatus:            row.PrStatus,
			WorkspaceID:         formatUUID(row.WorkspaceID),
			CreatedByMemberID:   formatUUID(row.CreatedByMemberID),
			CreatedAt:           row.CreatedAt.Time,
			UpdatedAt:           row.UpdatedAt.Time,
		})
	}
	return out, nil
}

// CreateTaskCard creates a task card with a race-safe sequential number per team.
func (r *PostgresRepository) CreateTaskCard(ctx context.Context, params CreateTaskParams) (TaskCardRecord, error) {
	if r.pool == nil {
		return TaskCardRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return TaskCardRecord{}, ErrNotFound
	}
	parsedCreatedBy, err := parseUUID(params.CreatedByMemberID)
	if err != nil {
		return TaskCardRecord{}, ErrNotFound
	}
	repoUUID, err := parseOptionalUUID(params.RepoID)
	if err != nil {
		return TaskCardRecord{}, ErrNotFound
	}
	assigneeUUID, err := parseOptionalUUID(params.AssigneeMemberID)
	if err != nil {
		return TaskCardRecord{}, ErrNotFound
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return TaskCardRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)
	if err := qtx.AcquireTaskSequenceLock(ctx); err != nil {
		return TaskCardRecord{}, mapDBError(err)
	}
	nextSeq, err := qtx.NextTeamTaskSeqNumber(ctx, parsedTeamID)
	if err != nil {
		return TaskCardRecord{}, mapDBError(err)
	}

	created, err := qtx.CreateTaskCard(ctx, sqlcdb.CreateTaskCardParams{
		TeamID:            parsedTeamID,
		RepoID:            repoUUID,
		SeqNumber:         nextSeq,
		ExternalIssueID:   params.ExternalIssueID,
		Title:             params.Title,
		Description:       params.Description,
		Kind:              defaultNonEmpty(params.Kind, "task"),
		Status:            defaultNonEmpty(params.Status, "todo"),
		Priority:          defaultNonEmpty(params.Priority, "medium"),
		AssigneeMemberID:  assigneeUUID,
		BranchName:        params.BranchName,
		PrUrl:             "",
		PrStatus:          "none",
		WorkspaceID:       pgtype.UUID{},
		CreatedByMemberID: parsedCreatedBy,
	})
	if err != nil {
		return TaskCardRecord{}, mapDBError(err)
	}

	full, err := qtx.GetTaskCard(ctx, sqlcdb.GetTaskCardParams{
		TeamID: parsedTeamID,
		ID:     created.ID,
	})
	if err != nil {
		return TaskCardRecord{}, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return TaskCardRecord{}, mapDBError(err)
	}
	return toTaskCardRecordFromGet(full), nil
}

// GetTaskCard retrieves a task card scoped to a team space.
func (r *PostgresRepository) GetTaskCard(ctx context.Context, teamID, taskID string) (TaskCardRecord, error) {
	if r.queries == nil {
		return TaskCardRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return TaskCardRecord{}, ErrNotFound
	}
	parsedTaskID, err := parseUUID(taskID)
	if err != nil {
		return TaskCardRecord{}, ErrNotFound
	}
	row, err := r.queries.GetTaskCard(ctx, sqlcdb.GetTaskCardParams{
		TeamID: parsedTeamID,
		ID:     parsedTaskID,
	})
	if err != nil {
		return TaskCardRecord{}, mapDBError(err)
	}
	return toTaskCardRecordFromGet(row), nil
}

// UpdateTaskCard updates mutable task fields and reloads assignee display metadata.
func (r *PostgresRepository) UpdateTaskCard(ctx context.Context, params UpdateTaskParams) (TaskCardRecord, error) {
	if r.queries == nil {
		return TaskCardRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return TaskCardRecord{}, ErrNotFound
	}
	parsedTaskID, err := parseUUID(params.TaskID)
	if err != nil {
		return TaskCardRecord{}, ErrNotFound
	}
	assigneeUUID, err := parseOptionalUUID(params.AssigneeMemberID)
	if err != nil {
		return TaskCardRecord{}, ErrNotFound
	}
	if _, err := r.queries.UpdateTaskCard(ctx, sqlcdb.UpdateTaskCardParams{
		TeamID:           parsedTeamID,
		ID:               parsedTaskID,
		Title:            params.Title,
		Description:      params.Description,
		Kind:             params.Kind,
		Status:           params.Status,
		Priority:         params.Priority,
		AssigneeMemberID: assigneeUUID,
		BranchName:       params.BranchName,
		PrUrl:            params.PRURL,
		PrStatus:         defaultNonEmpty(params.PRStatus, "none"),
	}); err != nil {
		return TaskCardRecord{}, mapDBError(err)
	}
	return r.GetTaskCard(ctx, params.TeamID, params.TaskID)
}

// LinkTaskBranchAndWorkspace attaches a branch and personal workspace to a task card.
func (r *PostgresRepository) LinkTaskBranchAndWorkspace(ctx context.Context, params LinkTaskBranchWorkspaceParams) (TaskCardRecord, error) {
	if r.queries == nil {
		return TaskCardRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return TaskCardRecord{}, ErrNotFound
	}
	parsedTaskID, err := parseUUID(params.TaskID)
	if err != nil {
		return TaskCardRecord{}, ErrNotFound
	}
	workspaceUUID, err := parseOptionalUUID(params.WorkspaceID)
	if err != nil {
		return TaskCardRecord{}, ErrNotFound
	}
	if _, err := r.queries.LinkTaskBranchAndWorkspace(ctx, sqlcdb.LinkTaskBranchAndWorkspaceParams{
		TeamID:      parsedTeamID,
		ID:          parsedTaskID,
		BranchName:  params.BranchName,
		WorkspaceID: workspaceUUID,
		Status:      params.Status,
	}); err != nil {
		return TaskCardRecord{}, mapDBError(err)
	}
	return r.GetTaskCard(ctx, params.TeamID, params.TaskID)
}

// ListTeamWorkspaces lists personal workspaces within a team space.
func (r *PostgresRepository) ListTeamWorkspaces(ctx context.Context, teamID string) ([]WorkspaceRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return []WorkspaceRecord{}, nil
	}
	rows, err := r.queries.ListTeamWorkspaces(ctx, parsedTeamID)
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]WorkspaceRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toWorkspaceRecord(row))
	}
	return out, nil
}

// CreatePersonalWorkspace inserts a personal workspace record.
func (r *PostgresRepository) CreatePersonalWorkspace(ctx context.Context, params CreateWorkspaceParams) (WorkspaceRecord, error) {
	if r.queries == nil {
		return WorkspaceRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return WorkspaceRecord{}, ErrNotFound
	}
	parsedMemberID, err := parseUUID(params.MemberID)
	if err != nil {
		return WorkspaceRecord{}, ErrNotFound
	}
	repoUUID, err := parseOptionalUUID(params.RepoID)
	if err != nil {
		return WorkspaceRecord{}, ErrNotFound
	}
	blueprintUUID, err := parseOptionalUUID(params.BlueprintID)
	if err != nil {
		return WorkspaceRecord{}, ErrNotFound
	}
	snapshotUUID, err := parseOptionalUUID(params.ClonedFromSnapshotID)
	if err != nil {
		return WorkspaceRecord{}, ErrNotFound
	}
	row, err := r.queries.CreatePersonalWorkspace(ctx, sqlcdb.CreatePersonalWorkspaceParams{
		TeamID:                     parsedTeamID,
		MemberID:                   parsedMemberID,
		RepoID:                     repoUUID,
		BlueprintID:                blueprintUUID,
		ClonedFromSnapshotID:       snapshotUUID,
		Name:                       params.Name,
		BranchName:                 params.BranchName,
		Status:                     params.Status,
		HarnessType:                defaultNonEmpty(params.HarnessType, "t3_code"),
		HarnessUrl:                 params.HarnessURL,
		ExternalWorkspaceID:        params.ExternalWorkspaceID,
		CredentialMountPolicy:      params.CredentialMountPolicy,
		DirectLoginAllowed:         params.DirectLoginAllowed,
		UpstreamSecretsInWorkspace: params.UpstreamSecretsInWorkspace,
		CpuMillicores:              params.CPUMillicores,
		MemoryMb:                   params.MemoryMB,
		IdleTimeoutMinutes:         params.IdleTimeoutMinutes,
	})
	if err != nil {
		return WorkspaceRecord{}, mapDBError(err)
	}
	return toWorkspaceRecord(row), nil
}

// GetPersonalWorkspace retrieves a workspace scoped to a team space.
func (r *PostgresRepository) GetPersonalWorkspace(ctx context.Context, teamID, workspaceID string) (WorkspaceRecord, error) {
	if r.queries == nil {
		return WorkspaceRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return WorkspaceRecord{}, ErrNotFound
	}
	parsedWSID, err := parseUUID(workspaceID)
	if err != nil {
		return WorkspaceRecord{}, ErrNotFound
	}
	row, err := r.queries.GetPersonalWorkspace(ctx, sqlcdb.GetPersonalWorkspaceParams{
		TeamID: parsedTeamID,
		ID:     parsedWSID,
	})
	if err != nil {
		return WorkspaceRecord{}, mapDBError(err)
	}
	return toWorkspaceRecord(row), nil
}

// GetPersonalWorkspaceByID retrieves a workspace by its globally unique ID.
func (r *PostgresRepository) GetPersonalWorkspaceByID(ctx context.Context, workspaceID string) (WorkspaceRecord, error) {
	if r.queries == nil {
		return WorkspaceRecord{}, ErrDatabaseUnavailable
	}
	parsedWSID, err := parseUUID(workspaceID)
	if err != nil {
		return WorkspaceRecord{}, ErrNotFound
	}
	row, err := r.queries.GetPersonalWorkspaceByID(ctx, parsedWSID)
	if err != nil {
		return WorkspaceRecord{}, mapDBError(err)
	}
	return toWorkspaceRecord(row), nil
}

// ExistsPreviewSlugInTeam reports whether a preview route slug belongs to an arena candidate in teamID.
func (r *PostgresRepository) ExistsPreviewSlugInTeam(ctx context.Context, teamID, slug string) (bool, error) {
	if r.queries == nil {
		return false, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return false, nil
	}
	cleanSlug := strings.TrimSpace(slug)
	if cleanSlug == "" {
		return false, nil
	}
	exists, err := r.queries.ExistsPreviewSlugInTeam(ctx, sqlcdb.ExistsPreviewSlugInTeamParams{
		TeamID:           parsedTeamID,
		PreviewRouteSlug: cleanSlug,
	})
	if err != nil {
		return false, mapDBError(err)
	}
	return exists, nil
}

// FindMemberWorkspaceByBranch finds the member's most recent workspace matching branchName.
func (r *PostgresRepository) FindMemberWorkspaceByBranch(ctx context.Context, teamID, memberID, branchName string) (WorkspaceRecord, error) {
	if r.queries == nil {
		return WorkspaceRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return WorkspaceRecord{}, ErrNotFound
	}
	parsedMemberID, err := parseUUID(memberID)
	if err != nil {
		return WorkspaceRecord{}, ErrNotFound
	}
	row, err := r.queries.FindMemberWorkspaceByBranch(ctx, sqlcdb.FindMemberWorkspaceByBranchParams{
		TeamID:     parsedTeamID,
		MemberID:   parsedMemberID,
		BranchName: branchName,
	})
	if err != nil {
		return WorkspaceRecord{}, mapDBError(err)
	}
	return toWorkspaceRecord(row), nil
}

// FindMemberWorkspaceByBranchAndRepo finds the member's most recent workspace matching both branchName and repoID (empty repoID matches NULL).
func (r *PostgresRepository) FindMemberWorkspaceByBranchAndRepo(ctx context.Context, teamID, memberID, branchName, repoID string) (WorkspaceRecord, error) {
	if r.queries == nil {
		return WorkspaceRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return WorkspaceRecord{}, ErrNotFound
	}
	parsedMemberID, err := parseUUID(memberID)
	if err != nil {
		return WorkspaceRecord{}, ErrNotFound
	}
	repoUUID, err := parseOptionalUUID(repoID)
	if err != nil {
		return WorkspaceRecord{}, ErrNotFound
	}
	row, err := r.queries.FindMemberWorkspaceByBranchAndRepo(ctx, sqlcdb.FindMemberWorkspaceByBranchAndRepoParams{
		TeamID:     parsedTeamID,
		MemberID:   parsedMemberID,
		BranchName: branchName,
		RepoID:     repoUUID,
	})
	if err != nil {
		return WorkspaceRecord{}, mapDBError(err)
	}
	return toWorkspaceRecord(row), nil
}

// UpdateWorkspaceState updates status, harness URL, external ID, and credential policy fields.
func (r *PostgresRepository) UpdateWorkspaceState(ctx context.Context, params UpdateWorkspaceStateParams) (WorkspaceRecord, error) {
	if r.queries == nil {
		return WorkspaceRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return WorkspaceRecord{}, ErrNotFound
	}
	parsedWSID, err := parseUUID(params.WorkspaceID)
	if err != nil {
		return WorkspaceRecord{}, ErrNotFound
	}
	row, err := r.queries.UpdateWorkspaceState(ctx, sqlcdb.UpdateWorkspaceStateParams{
		TeamID:                parsedTeamID,
		ID:                    parsedWSID,
		Status:                params.Status,
		HarnessUrl:            params.HarnessURL,
		ExternalWorkspaceID:   params.ExternalWorkspaceID,
		CredentialMountPolicy: params.CredentialMountPolicy,
		DirectLoginAllowed:    params.DirectLoginAllowed,
	})
	if err != nil {
		return WorkspaceRecord{}, mapDBError(err)
	}
	return toWorkspaceRecord(row), nil
}

// UpdateWorkspaceLimits updates CPU, memory, and idle timeout limits on a workspace.
func (r *PostgresRepository) UpdateWorkspaceLimits(ctx context.Context, params UpdateWorkspaceLimitsParams) (WorkspaceRecord, error) {
	if r.queries == nil {
		return WorkspaceRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return WorkspaceRecord{}, ErrNotFound
	}
	parsedWSID, err := parseUUID(params.WorkspaceID)
	if err != nil {
		return WorkspaceRecord{}, ErrNotFound
	}
	row, err := r.queries.UpdateWorkspaceLimits(ctx, sqlcdb.UpdateWorkspaceLimitsParams{
		TeamID:             parsedTeamID,
		ID:                 parsedWSID,
		CpuMillicores:      params.CPUMillicores,
		MemoryMb:           params.MemoryMB,
		IdleTimeoutMinutes: params.IdleTimeoutMinutes,
	})
	if err != nil {
		return WorkspaceRecord{}, mapDBError(err)
	}
	return toWorkspaceRecord(row), nil
}

// TouchWorkspaceHeartbeat updates last_active_at to defer idle sleep.
func (r *PostgresRepository) TouchWorkspaceHeartbeat(ctx context.Context, teamID, workspaceID string) (WorkspaceRecord, error) {
	if r.queries == nil {
		return WorkspaceRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return WorkspaceRecord{}, ErrNotFound
	}
	parsedWSID, err := parseUUID(workspaceID)
	if err != nil {
		return WorkspaceRecord{}, ErrNotFound
	}
	row, err := r.queries.TouchWorkspaceHeartbeat(ctx, sqlcdb.TouchWorkspaceHeartbeatParams{
		TeamID: parsedTeamID,
		ID:     parsedWSID,
	})
	if err != nil {
		return WorkspaceRecord{}, mapDBError(err)
	}
	return toWorkspaceRecord(row), nil
}

// SumRunningWorkspaceMemoryMB returns total allocated RAM in MB across all running workspaces.
func (r *PostgresRepository) SumRunningWorkspaceMemoryMB(ctx context.Context) (int64, error) {
	if r.queries == nil {
		return 0, ErrDatabaseUnavailable
	}
	total, err := r.queries.SumRunningWorkspaceMemoryMB(ctx)
	if err != nil {
		return 0, mapDBError(err)
	}
	return total, nil
}

// ListRunningWorkspacesLRU lists running workspaces oldest-activity-first for budget eviction.
func (r *PostgresRepository) ListRunningWorkspacesLRU(ctx context.Context) ([]WorkspaceRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	rows, err := r.queries.ListRunningWorkspacesLRU(ctx)
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]WorkspaceRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toWorkspaceRecord(row))
	}
	return out, nil
}

// ListIdleRunningWorkspaces lists running workspaces whose last activity plus idle timeout <= cutoff.
func (r *PostgresRepository) ListIdleRunningWorkspaces(ctx context.Context, cutoff time.Time) ([]WorkspaceRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	rows, err := r.queries.ListIdleRunningWorkspaces(ctx, pgtype.Timestamptz{
		Time:  cutoff.UTC(),
		Valid: true,
	})
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]WorkspaceRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toWorkspaceRecord(row))
	}
	return out, nil
}

func parseOptionalUUID(raw string) (pgtype.UUID, error) {
	if raw == "" {
		return pgtype.UUID{}, nil
	}
	return parseUUID(raw)
}

func defaultNonEmpty(val, fallback string) string {
	if val != "" {
		return val
	}
	return fallback
}

// MergeSyncedTaskStatus preserves local board progress (in_progress/in_review) on open issue updates while honoring done/reopened transitions.
func MergeSyncedTaskStatus(existingStatus, incomingStatus string) string {
	switch incomingStatus {
	case "done":
		return "done"
	case "todo":
		if existingStatus == "in_progress" || existingStatus == "in_review" {
			return existingStatus
		}
		if existingStatus == "done" {
			return "todo"
		}
		return defaultNonEmpty(existingStatus, "todo")
	default:
		return defaultNonEmpty(existingStatus, "todo")
	}
}

func toTimePtr(ts pgtype.Timestamptz) *time.Time {
	if !ts.Valid {
		return nil
	}
	t := ts.Time
	return &t
}

func toGitRepoRecord(row sqlcdb.HymnGitRepository) GitRepoRecord {
	return GitRepoRecord{
		ID:                       formatUUID(row.ID),
		TeamID:                   formatUUID(row.TeamID),
		Provider:                 row.Provider,
		Name:                     row.Name,
		RemoteURL:                row.RemoteUrl,
		Owner:                    row.Owner,
		RepoName:                 row.RepoName,
		DefaultBranch:            row.DefaultBranch,
		EncryptedAccessToken:     row.EncryptedAccessToken,
		EncryptedCIWebhookSecret: row.EncryptedCiWebhookSecret,
		LastSyncedEventCursor:    row.LastSyncedEventCursor,
		LastCommitSHA:            row.LastCommitSha,
		LastSyncedAt:             toTimePtr(row.LastSyncedAt),
		CreatedAt:                row.CreatedAt.Time,
	}
}

func toTaskCardRecordFromGet(row sqlcdb.GetTaskCardRow) TaskCardRecord {
	return TaskCardRecord{
		ID:                  formatUUID(row.ID),
		TeamID:              formatUUID(row.TeamID),
		RepoID:              formatUUID(row.RepoID),
		SeqNumber:           row.SeqNumber,
		ExternalIssueID:     row.ExternalIssueID,
		Title:               row.Title,
		Description:         row.Description,
		Kind:                row.Kind,
		Status:              row.Status,
		Priority:            row.Priority,
		AssigneeMemberID:    formatUUID(row.AssigneeMemberID),
		AssigneeDisplayName: row.AssigneeDisplayName,
		BranchName:          row.BranchName,
		PRURL:               row.PrUrl,
		PRStatus:            row.PrStatus,
		WorkspaceID:         formatUUID(row.WorkspaceID),
		CreatedByMemberID:   formatUUID(row.CreatedByMemberID),
		CreatedAt:           row.CreatedAt.Time,
		UpdatedAt:           row.UpdatedAt.Time,
	}
}

func toWorkspaceRecord(row sqlcdb.HymnPersonalWorkspace) WorkspaceRecord {
	return WorkspaceRecord{
		ID:                         formatUUID(row.ID),
		TeamID:                     formatUUID(row.TeamID),
		MemberID:                   formatUUID(row.MemberID),
		RepoID:                     formatUUID(row.RepoID),
		BlueprintID:                formatUUID(row.BlueprintID),
		ClonedFromSnapshotID:       formatUUID(row.ClonedFromSnapshotID),
		Name:                       row.Name,
		BranchName:                 row.BranchName,
		Status:                     row.Status,
		HarnessType:                row.HarnessType,
		HarnessURL:                 row.HarnessUrl,
		ExternalWorkspaceID:        row.ExternalWorkspaceID,
		CredentialMountPolicy:      row.CredentialMountPolicy,
		DirectLoginAllowed:         row.DirectLoginAllowed,
		UpstreamSecretsInWorkspace: row.UpstreamSecretsInWorkspace,
		CPUMillicores:              row.CpuMillicores,
		MemoryMB:                   row.MemoryMb,
		IdleTimeoutMinutes:         row.IdleTimeoutMinutes,
		LastActiveAt:               toTimePtr(row.LastActiveAt),
		LastSleptAt:                toTimePtr(row.LastSleptAt),
		CreatedAt:                  row.CreatedAt.Time,
		UpdatedAt:                  row.UpdatedAt.Time,
	}
}
