package store

import (
	"context"
	"strings"

	"github.com/hymn-dev/hymn/apps/server/internal/store/sqlcdb"
	"github.com/jackc/pgx/v5/pgtype"
)

func nonNilStringSlice(in []string) []string {
	if in == nil {
		return []string{}
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func nonNilInt32Slice(in []int32) []int32 {
	if in == nil {
		return []int32{}
	}
	out := make([]int32, len(in))
	copy(out, in)
	return out
}

func defaultJSONBytes(raw []byte) []byte {
	if len(raw) == 0 {
		return []byte("{}")
	}
	out := make([]byte, len(raw))
	copy(out, raw)
	return out
}

func toWorkspaceBlueprintRecord(row sqlcdb.HymnWorkspaceBlueprint) WorkspaceBlueprintRecord {
	return WorkspaceBlueprintRecord{
		ID:                 formatUUID(row.ID),
		TeamID:             formatUUID(row.TeamID),
		Name:               row.Name,
		RolePreset:         row.RolePreset,
		LanguageStacks:     nonNilStringSlice(row.LanguageStacks),
		ExposedPorts:       nonNilInt32Slice(row.ExposedPorts),
		AIToolsJSON:        defaultJSONBytes(row.AiToolsJson),
		SharedCachePaths:   nonNilStringSlice(row.SharedCachePaths),
		CPUMillicores:      row.CpuMillicores,
		MemoryMB:           row.MemoryMb,
		IdleTimeoutMinutes: row.IdleTimeoutMinutes,
		SourceSnapshotID:   formatUUID(row.SourceSnapshotID),
		CreatedByMemberID:  formatUUID(row.CreatedByMemberID),
		CreatedAt:          row.CreatedAt.Time,
		UpdatedAt:          row.UpdatedAt.Time,
	}
}

func toWorkspaceSnapshotRecord(row sqlcdb.HymnWorkspaceSnapshot) WorkspaceSnapshotRecord {
	return WorkspaceSnapshotRecord{
		ID:                        formatUUID(row.ID),
		TeamID:                    formatUUID(row.TeamID),
		SourceWorkspaceID:         formatUUID(row.SourceWorkspaceID),
		CreatorMemberID:           formatUUID(row.CreatorMemberID),
		RecipientMemberID:         formatUUID(row.RecipientMemberID),
		BranchName:                row.BranchName,
		CommitSHA:                 row.CommitSha,
		HandoffNote:               row.HandoffNote,
		DirtyDiffSummary:          row.DirtyDiffSummary,
		UntrackedFiles:            nonNilStringSlice(row.UntrackedFiles),
		UntrackedFileContentsJSON: defaultJSONBytes(row.UntrackedFileContentsJson),
		CachePaths:                nonNilStringSlice(row.CachePaths),
		SanitizedT3StateJSON:      defaultJSONBytes(row.SanitizedT3StateJson),
		StrippedSecretPaths:       nonNilStringSlice(row.StrippedSecretPaths),
		SizeBytes:                 row.SizeBytes,
		Status:                    row.Status,
		CreatedAt:                 row.CreatedAt.Time,
	}
}

func toWorkspaceIDESessionRecord(row sqlcdb.HymnWorkspaceIdeSession) WorkspaceIDESessionRecord {
	return WorkspaceIDESessionRecord{
		ID:              formatUUID(row.ID),
		TeamID:          formatUUID(row.TeamID),
		WorkspaceID:     formatUUID(row.WorkspaceID),
		MemberID:        formatUUID(row.MemberID),
		ClientKind:      row.ClientKind,
		TokenHash:       row.TokenHash,
		ExternalTokenID: row.ExternalTokenID,
		SSHPublicKey:    row.SshPublicKey,
		ExpiresAt:       row.ExpiresAt.Time,
		RevokedAt:       toTimePtr(row.RevokedAt),
		CreatedAt:       row.CreatedAt.Time,
	}
}

// ListWorkspaceBlueprints lists all workspace blueprints in a team space.
func (r *PostgresRepository) ListWorkspaceBlueprints(ctx context.Context, teamID string) ([]WorkspaceBlueprintRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return nil, ErrNotFound
	}
	rows, err := r.queries.ListWorkspaceBlueprints(ctx, parsedTeamID)
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]WorkspaceBlueprintRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toWorkspaceBlueprintRecord(row))
	}
	return out, nil
}

// GetWorkspaceBlueprint retrieves a single blueprint scoped to teamID.
func (r *PostgresRepository) GetWorkspaceBlueprint(ctx context.Context, teamID, blueprintID string) (WorkspaceBlueprintRecord, error) {
	if r.queries == nil {
		return WorkspaceBlueprintRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return WorkspaceBlueprintRecord{}, ErrNotFound
	}
	parsedID, err := parseUUID(blueprintID)
	if err != nil {
		return WorkspaceBlueprintRecord{}, ErrNotFound
	}
	row, err := r.queries.GetWorkspaceBlueprint(ctx, sqlcdb.GetWorkspaceBlueprintParams{
		TeamID: parsedTeamID,
		ID:     parsedID,
	})
	if err != nil {
		return WorkspaceBlueprintRecord{}, mapDBError(err)
	}
	return toWorkspaceBlueprintRecord(row), nil
}

// CreateWorkspaceBlueprint inserts a new workspace blueprint for a team space.
func (r *PostgresRepository) CreateWorkspaceBlueprint(ctx context.Context, params CreateWorkspaceBlueprintParams) (WorkspaceBlueprintRecord, error) {
	if r.queries == nil {
		return WorkspaceBlueprintRecord{}, ErrDatabaseUnavailable
	}
	name := strings.TrimSpace(params.Name)
	if name == "" {
		return WorkspaceBlueprintRecord{}, ErrInvalidInput
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return WorkspaceBlueprintRecord{}, ErrNotFound
	}
	sourceSnapUUID, err := parseOptionalUUID(params.SourceSnapshotID)
	if err != nil {
		return WorkspaceBlueprintRecord{}, ErrInvalidInput
	}
	creatorUUID, err := parseOptionalUUID(params.CreatedByMemberID)
	if err != nil {
		return WorkspaceBlueprintRecord{}, ErrInvalidInput
	}
	row, err := r.queries.CreateWorkspaceBlueprint(ctx, sqlcdb.CreateWorkspaceBlueprintParams{
		TeamID:             parsedTeamID,
		Name:               name,
		RolePreset:         params.RolePreset,
		LanguageStacks:     nonNilStringSlice(params.LanguageStacks),
		ExposedPorts:       nonNilInt32Slice(params.ExposedPorts),
		AiToolsJson:        defaultJSONBytes(params.AIToolsJSON),
		SharedCachePaths:   nonNilStringSlice(params.SharedCachePaths),
		CpuMillicores:      params.CPUMillicores,
		MemoryMb:           params.MemoryMB,
		IdleTimeoutMinutes: params.IdleTimeoutMinutes,
		SourceSnapshotID:   sourceSnapUUID,
		CreatedByMemberID:  creatorUUID,
	})
	if err != nil {
		return WorkspaceBlueprintRecord{}, mapDBError(err)
	}
	return toWorkspaceBlueprintRecord(row), nil
}

// UpdateWorkspaceBlueprint updates mutable fields on a workspace blueprint.
func (r *PostgresRepository) UpdateWorkspaceBlueprint(ctx context.Context, params UpdateWorkspaceBlueprintParams) (WorkspaceBlueprintRecord, error) {
	if r.queries == nil {
		return WorkspaceBlueprintRecord{}, ErrDatabaseUnavailable
	}
	name := strings.TrimSpace(params.Name)
	if name == "" {
		return WorkspaceBlueprintRecord{}, ErrInvalidInput
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return WorkspaceBlueprintRecord{}, ErrNotFound
	}
	parsedID, err := parseUUID(params.BlueprintID)
	if err != nil {
		return WorkspaceBlueprintRecord{}, ErrNotFound
	}
	row, err := r.queries.UpdateWorkspaceBlueprint(ctx, sqlcdb.UpdateWorkspaceBlueprintParams{
		TeamID:             parsedTeamID,
		ID:                 parsedID,
		Name:               name,
		RolePreset:         params.RolePreset,
		LanguageStacks:     nonNilStringSlice(params.LanguageStacks),
		ExposedPorts:       nonNilInt32Slice(params.ExposedPorts),
		AiToolsJson:        defaultJSONBytes(params.AIToolsJSON),
		SharedCachePaths:   nonNilStringSlice(params.SharedCachePaths),
		CpuMillicores:      params.CPUMillicores,
		MemoryMb:           params.MemoryMB,
		IdleTimeoutMinutes: params.IdleTimeoutMinutes,
	})
	if err != nil {
		return WorkspaceBlueprintRecord{}, mapDBError(err)
	}
	return toWorkspaceBlueprintRecord(row), nil
}

// DeleteWorkspaceBlueprint removes a workspace blueprint scoped to teamID.
func (r *PostgresRepository) DeleteWorkspaceBlueprint(ctx context.Context, teamID, blueprintID string) error {
	if r.queries == nil {
		return ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return ErrNotFound
	}
	parsedID, err := parseUUID(blueprintID)
	if err != nil {
		return ErrNotFound
	}
	rows, err := r.queries.DeleteWorkspaceBlueprint(ctx, sqlcdb.DeleteWorkspaceBlueprintParams{
		TeamID: parsedTeamID,
		ID:     parsedID,
	})
	if err != nil {
		return mapDBError(err)
	}
	if rows == 0 {
		return ErrNotFound
	}
	return nil
}

// ListWorkspaceSnapshots lists sanitized workspace handoff snapshots for a team space.
func (r *PostgresRepository) ListWorkspaceSnapshots(ctx context.Context, teamID string) ([]WorkspaceSnapshotRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return nil, ErrNotFound
	}
	rows, err := r.queries.ListWorkspaceSnapshots(ctx, parsedTeamID)
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]WorkspaceSnapshotRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toWorkspaceSnapshotRecord(row))
	}
	return out, nil
}

// GetWorkspaceSnapshot retrieves a workspace handoff snapshot scoped to teamID.
func (r *PostgresRepository) GetWorkspaceSnapshot(ctx context.Context, teamID, snapshotID string) (WorkspaceSnapshotRecord, error) {
	if r.queries == nil {
		return WorkspaceSnapshotRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return WorkspaceSnapshotRecord{}, ErrNotFound
	}
	parsedID, err := parseUUID(snapshotID)
	if err != nil {
		return WorkspaceSnapshotRecord{}, ErrNotFound
	}
	row, err := r.queries.GetWorkspaceSnapshot(ctx, sqlcdb.GetWorkspaceSnapshotParams{
		TeamID: parsedTeamID,
		ID:     parsedID,
	})
	if err != nil {
		return WorkspaceSnapshotRecord{}, mapDBError(err)
	}
	return toWorkspaceSnapshotRecord(row), nil
}

// CreateWorkspaceSnapshot inserts a sanitized workspace handoff snapshot.
func (r *PostgresRepository) CreateWorkspaceSnapshot(ctx context.Context, params CreateWorkspaceSnapshotParams) (WorkspaceSnapshotRecord, error) {
	if r.queries == nil {
		return WorkspaceSnapshotRecord{}, ErrDatabaseUnavailable
	}
	return createWorkspaceSnapshotWithQueries(ctx, r.queries, params)
}

func createWorkspaceSnapshotWithQueries(ctx context.Context, q *sqlcdb.Queries, params CreateWorkspaceSnapshotParams) (WorkspaceSnapshotRecord, error) {
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return WorkspaceSnapshotRecord{}, ErrNotFound
	}
	sourceWSUUID, err := parseOptionalUUID(params.SourceWorkspaceID)
	if err != nil {
		return WorkspaceSnapshotRecord{}, ErrInvalidInput
	}
	creatorUUID, err := parseUUID(params.CreatorMemberID)
	if err != nil {
		return WorkspaceSnapshotRecord{}, ErrInvalidInput
	}
	recipientUUID, err := parseOptionalUUID(params.RecipientMemberID)
	if err != nil {
		return WorkspaceSnapshotRecord{}, ErrInvalidInput
	}
	status := defaultNonEmpty(params.Status, "ready")
	row, err := q.CreateWorkspaceSnapshot(ctx, sqlcdb.CreateWorkspaceSnapshotParams{
		TeamID:                    parsedTeamID,
		SourceWorkspaceID:         sourceWSUUID,
		CreatorMemberID:           creatorUUID,
		RecipientMemberID:         recipientUUID,
		BranchName:                params.BranchName,
		CommitSha:                 params.CommitSHA,
		HandoffNote:               params.HandoffNote,
		DirtyDiffSummary:          params.DirtyDiffSummary,
		UntrackedFiles:            nonNilStringSlice(params.UntrackedFiles),
		UntrackedFileContentsJson: defaultJSONBytes(params.UntrackedFileContentsJSON),
		CachePaths:                nonNilStringSlice(params.CachePaths),
		SanitizedT3StateJson:      defaultJSONBytes(params.SanitizedT3StateJSON),
		StrippedSecretPaths:       nonNilStringSlice(params.StrippedSecretPaths),
		SizeBytes:                 params.SizeBytes,
		Status:                    status,
	})
	if err != nil {
		return WorkspaceSnapshotRecord{}, mapDBError(err)
	}
	return toWorkspaceSnapshotRecord(row), nil
}

// UpdateWorkspaceSnapshotStatus updates snapshot status (e.g. ready -> promoted).
func (r *PostgresRepository) UpdateWorkspaceSnapshotStatus(ctx context.Context, teamID, snapshotID, status string) (WorkspaceSnapshotRecord, error) {
	if r.queries == nil {
		return WorkspaceSnapshotRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return WorkspaceSnapshotRecord{}, ErrNotFound
	}
	parsedID, err := parseUUID(snapshotID)
	if err != nil {
		return WorkspaceSnapshotRecord{}, ErrNotFound
	}
	row, err := r.queries.UpdateWorkspaceSnapshotStatus(ctx, sqlcdb.UpdateWorkspaceSnapshotStatusParams{
		TeamID: parsedTeamID,
		ID:     parsedID,
		Status: status,
	})
	if err != nil {
		return WorkspaceSnapshotRecord{}, mapDBError(err)
	}
	return toWorkspaceSnapshotRecord(row), nil
}

// ListWorkspaceIDESessions lists local IDE bridge sessions for a workspace.
func (r *PostgresRepository) ListWorkspaceIDESessions(ctx context.Context, teamID, workspaceID string) ([]WorkspaceIDESessionRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return nil, ErrNotFound
	}
	parsedWSID, err := parseUUID(workspaceID)
	if err != nil {
		return nil, ErrNotFound
	}
	rows, err := r.queries.ListWorkspaceIDESessions(ctx, sqlcdb.ListWorkspaceIDESessionsParams{
		TeamID:      parsedTeamID,
		WorkspaceID: parsedWSID,
	})
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]WorkspaceIDESessionRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toWorkspaceIDESessionRecord(row))
	}
	return out, nil
}

// GetWorkspaceIDESession retrieves a single local IDE bridge session scoped to team and workspace.
func (r *PostgresRepository) GetWorkspaceIDESession(ctx context.Context, teamID, workspaceID, sessionID string) (WorkspaceIDESessionRecord, error) {
	if r.queries == nil {
		return WorkspaceIDESessionRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return WorkspaceIDESessionRecord{}, ErrNotFound
	}
	parsedWSID, err := parseUUID(workspaceID)
	if err != nil {
		return WorkspaceIDESessionRecord{}, ErrNotFound
	}
	parsedID, err := parseUUID(sessionID)
	if err != nil {
		return WorkspaceIDESessionRecord{}, ErrNotFound
	}
	row, err := r.queries.GetWorkspaceIDESession(ctx, sqlcdb.GetWorkspaceIDESessionParams{
		TeamID:      parsedTeamID,
		WorkspaceID: parsedWSID,
		ID:          parsedID,
	})
	if err != nil {
		return WorkspaceIDESessionRecord{}, mapDBError(err)
	}
	return toWorkspaceIDESessionRecord(row), nil
}

// GetWorkspaceIDESessionByTokenHash retrieves a local IDE bridge session by its SHA-256 token hash.
func (r *PostgresRepository) GetWorkspaceIDESessionByTokenHash(ctx context.Context, tokenHash string) (WorkspaceIDESessionRecord, error) {
	if r.queries == nil {
		return WorkspaceIDESessionRecord{}, ErrDatabaseUnavailable
	}
	clean := strings.TrimSpace(tokenHash)
	if clean == "" {
		return WorkspaceIDESessionRecord{}, ErrNotFound
	}
	row, err := r.queries.GetWorkspaceIDESessionByTokenHash(ctx, clean)
	if err != nil {
		return WorkspaceIDESessionRecord{}, mapDBError(err)
	}
	return toWorkspaceIDESessionRecord(row), nil
}

// ListActiveWorkspaceIDEPublicKeys lists active non-expired, non-revoked SSH public keys for a workspace.
func (r *PostgresRepository) ListActiveWorkspaceIDEPublicKeys(ctx context.Context, workspaceID string) ([]ActiveWorkspaceIDEPublicKey, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedWSID, err := parseUUID(workspaceID)
	if err != nil {
		return nil, ErrNotFound
	}
	rows, err := r.queries.ListActiveWorkspaceIDEPublicKeys(ctx, parsedWSID)
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]ActiveWorkspaceIDEPublicKey, 0, len(rows))
	for _, row := range rows {
		out = append(out, ActiveWorkspaceIDEPublicKey{
			MemberID:     formatUUID(row.MemberID),
			SSHPublicKey: row.SshPublicKey,
		})
	}
	return out, nil
}

// CreateWorkspaceIDESession persists a hashed short-lived local IDE bridge session.
func (r *PostgresRepository) CreateWorkspaceIDESession(ctx context.Context, params CreateWorkspaceIDESessionParams) (WorkspaceIDESessionRecord, error) {
	if r.queries == nil {
		return WorkspaceIDESessionRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return WorkspaceIDESessionRecord{}, ErrNotFound
	}
	parsedWSID, err := parseUUID(params.WorkspaceID)
	if err != nil {
		return WorkspaceIDESessionRecord{}, ErrNotFound
	}
	parsedMemberID, err := parseUUID(params.MemberID)
	if err != nil {
		return WorkspaceIDESessionRecord{}, ErrNotFound
	}
	row, err := r.queries.CreateWorkspaceIDESession(ctx, sqlcdb.CreateWorkspaceIDESessionParams{
		TeamID:          parsedTeamID,
		WorkspaceID:     parsedWSID,
		MemberID:        parsedMemberID,
		ClientKind:      params.ClientKind,
		TokenHash:       params.TokenHash,
		ExternalTokenID: params.ExternalTokenID,
		SshPublicKey:    params.SSHPublicKey,
		ExpiresAt:       pgtype.Timestamptz{Time: params.ExpiresAt.UTC(), Valid: true},
	})
	if err != nil {
		return WorkspaceIDESessionRecord{}, mapDBError(err)
	}
	return toWorkspaceIDESessionRecord(row), nil
}

// RevokeWorkspaceIDESession revokes a local IDE bridge session.
func (r *PostgresRepository) RevokeWorkspaceIDESession(ctx context.Context, teamID, workspaceID, sessionID string) (WorkspaceIDESessionRecord, error) {
	if r.queries == nil {
		return WorkspaceIDESessionRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return WorkspaceIDESessionRecord{}, ErrNotFound
	}
	parsedWSID, err := parseUUID(workspaceID)
	if err != nil {
		return WorkspaceIDESessionRecord{}, ErrNotFound
	}
	parsedID, err := parseUUID(sessionID)
	if err != nil {
		return WorkspaceIDESessionRecord{}, ErrNotFound
	}
	row, err := r.queries.RevokeWorkspaceIDESession(ctx, sqlcdb.RevokeWorkspaceIDESessionParams{
		TeamID:      parsedTeamID,
		WorkspaceID: parsedWSID,
		ID:          parsedID,
	})
	if err != nil {
		return WorkspaceIDESessionRecord{}, mapDBError(err)
	}
	return toWorkspaceIDESessionRecord(row), nil
}
