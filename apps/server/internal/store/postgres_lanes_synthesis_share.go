package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/filelane"
	"github.com/hymn-dev/hymn/apps/server/internal/store/sqlcdb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func toPgTimestamptz(t time.Time) pgtype.Timestamptz {
	if t.IsZero() {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: t.UTC(), Valid: true}
}

func fromPgTimestamptzPtr(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	val := t.Time
	return &val
}

func parseUUIDSliceParam(ids []string) ([]pgtype.UUID, error) {
	out := make([]pgtype.UUID, 0, len(ids))
	for _, raw := range ids {
		u, err := parseUUID(raw)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, nil
}

func formatUUIDSlice(ids []pgtype.UUID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id.Valid {
			out = append(out, formatUUID(id))
		}
	}
	return out
}

func toFileLaneClaimFromList(row sqlcdb.ListActiveFileLaneClaimsRow) FileLaneClaimRecord {
	paths := row.Paths
	if paths == nil {
		paths = []string{}
	}
	return FileLaneClaimRecord{
		ID:                formatUUID(row.ID),
		TeamID:            formatUUID(row.TeamID),
		WorkspaceID:       formatUUID(row.WorkspaceID),
		MemberID:          formatUUID(row.MemberID),
		MemberDisplayName: row.MemberDisplayName,
		TaskID:            formatUUID(row.TaskID),
		BranchName:        row.BranchName,
		LaneMode:          row.LaneMode,
		Paths:             paths,
		HarnessType:       row.HarnessType,
		LastHeartbeatAt:   row.LastHeartbeatAt.Time,
		ExpiresAt:         row.ExpiresAt.Time,
		CreatedAt:         row.CreatedAt.Time,
		UpdatedAt:         row.UpdatedAt.Time,
	}
}

func toFileLaneClaimFromGet(row sqlcdb.GetFileLaneClaimRow) FileLaneClaimRecord {
	paths := row.Paths
	if paths == nil {
		paths = []string{}
	}
	return FileLaneClaimRecord{
		ID:                formatUUID(row.ID),
		TeamID:            formatUUID(row.TeamID),
		WorkspaceID:       formatUUID(row.WorkspaceID),
		MemberID:          formatUUID(row.MemberID),
		MemberDisplayName: row.MemberDisplayName,
		TaskID:            formatUUID(row.TaskID),
		BranchName:        row.BranchName,
		LaneMode:          row.LaneMode,
		Paths:             paths,
		HarnessType:       row.HarnessType,
		LastHeartbeatAt:   row.LastHeartbeatAt.Time,
		ExpiresAt:         row.ExpiresAt.Time,
		CreatedAt:         row.CreatedAt.Time,
		UpdatedAt:         row.UpdatedAt.Time,
	}
}

func toFileLaneCollisionFromList(row sqlcdb.ListFileLaneCollisionsRow) FileLaneCollisionRecord {
	return FileLaneCollisionRecord{
		ID:                         formatUUID(row.ID),
		TeamID:                     formatUUID(row.TeamID),
		Path:                       row.Path,
		ActiveClaimID:              formatUUID(row.ActiveClaimID),
		CollidingClaimID:           formatUUID(row.CollidingClaimID),
		ActiveMemberID:             formatUUID(row.ActiveMemberID),
		ActiveMemberDisplayName:    row.ActiveMemberDisplayName,
		CollidingMemberID:          formatUUID(row.CollidingMemberID),
		CollidingMemberDisplayName: row.CollidingMemberDisplayName,
		ActiveBranchName:           row.ActiveBranchName,
		CollidingBranchName:        row.CollidingBranchName,
		Severity:                   row.Severity,
		Status:                     row.Status,
		AvoidanceHint:              row.AvoidanceHint,
		ResolvedByMemberID:         formatUUID(row.ResolvedByMemberID),
		ResolvedAt:                 fromPgTimestamptzPtr(row.ResolvedAt),
		CreatedAt:                  row.CreatedAt.Time,
		UpdatedAt:                  row.UpdatedAt.Time,
	}
}

func toFileLaneCollisionFromGet(row sqlcdb.GetFileLaneCollisionRow) FileLaneCollisionRecord {
	return FileLaneCollisionRecord{
		ID:                         formatUUID(row.ID),
		TeamID:                     formatUUID(row.TeamID),
		Path:                       row.Path,
		ActiveClaimID:              formatUUID(row.ActiveClaimID),
		CollidingClaimID:           formatUUID(row.CollidingClaimID),
		ActiveMemberID:             formatUUID(row.ActiveMemberID),
		ActiveMemberDisplayName:    row.ActiveMemberDisplayName,
		CollidingMemberID:          formatUUID(row.CollidingMemberID),
		CollidingMemberDisplayName: row.CollidingMemberDisplayName,
		ActiveBranchName:           row.ActiveBranchName,
		CollidingBranchName:        row.CollidingBranchName,
		Severity:                   row.Severity,
		Status:                     row.Status,
		AvoidanceHint:              row.AvoidanceHint,
		ResolvedByMemberID:         formatUUID(row.ResolvedByMemberID),
		ResolvedAt:                 fromPgTimestamptzPtr(row.ResolvedAt),
		CreatedAt:                  row.CreatedAt.Time,
		UpdatedAt:                  row.UpdatedAt.Time,
	}
}

func toArenaSynthesisRecord(row sqlcdb.HymnArenaSynthesis) ArenaSynthesisRecord {
	return ArenaSynthesisRecord{
		ID:                 formatUUID(row.ID),
		TeamID:             formatUUID(row.TeamID),
		TopicID:            formatUUID(row.TopicID),
		ResultCandidateID:  formatUUID(row.ResultCandidateID),
		SourcePinIDs:       formatUUIDSlice(row.SourcePinIds),
		SourceCandidateIDs: formatUUIDSlice(row.SourceCandidateIds),
		SynthesisPrompt:    row.SynthesisPrompt,
		HarnessType:        row.HarnessType,
		Status:             row.Status,
		CreatedByMemberID:  formatUUID(row.CreatedByMemberID),
		CreatedAt:          row.CreatedAt.Time,
		UpdatedAt:          row.UpdatedAt.Time,
	}
}

func toArenaShareLinkRecord(row sqlcdb.HymnArenaShareLink, guestPins, guestVotes int32) ArenaShareLinkRecord {
	return ArenaShareLinkRecord{
		ID:                formatUUID(row.ID),
		TeamID:            formatUUID(row.TeamID),
		TopicID:           formatUUID(row.TopicID),
		TokenHash:         row.TokenHash,
		AccessCodeHash:    row.AccessCodeHash,
		Label:             row.Label,
		AllowPins:         row.AllowPins,
		AllowVotes:        row.AllowVotes,
		ExpiresAt:         row.ExpiresAt.Time,
		RevokedAt:         fromPgTimestamptzPtr(row.RevokedAt),
		FailedAttempts:    row.FailedAttempts,
		LockedUntil:       fromPgTimestamptzPtr(row.LockedUntil),
		CreatedByMemberID: formatUUID(row.CreatedByMemberID),
		LastAccessedAt:    fromPgTimestamptzPtr(row.LastAccessedAt),
		CreatedAt:         row.CreatedAt.Time,
		GuestPinCount:     guestPins,
		GuestVoteCount:    guestVotes,
	}
}

// ListActiveFileLaneClaims returns all non-expired file lane claims in a team space.
func (r *PostgresRepository) ListActiveFileLaneClaims(ctx context.Context, teamID, branchName string, now time.Time) ([]FileLaneClaimRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return []FileLaneClaimRecord{}, nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	rows, err := r.queries.ListActiveFileLaneClaims(ctx, sqlcdb.ListActiveFileLaneClaimsParams{
		TeamID:     parsedTeamID,
		ExpiresAt:  toPgTimestamptz(now),
		BranchName: branchName,
	})
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]FileLaneClaimRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toFileLaneClaimFromList(row))
	}
	return out, nil
}

// GetFileLaneClaim returns a single file lane claim scoped to a team space.
func (r *PostgresRepository) GetFileLaneClaim(ctx context.Context, teamID, claimID string) (FileLaneClaimRecord, error) {
	if r.queries == nil {
		return FileLaneClaimRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return FileLaneClaimRecord{}, ErrNotFound
	}
	parsedClaimID, err := parseUUID(claimID)
	if err != nil {
		return FileLaneClaimRecord{}, ErrNotFound
	}
	row, err := r.queries.GetFileLaneClaim(ctx, sqlcdb.GetFileLaneClaimParams{
		TeamID: parsedTeamID,
		ID:     parsedClaimID,
	})
	if err != nil {
		return FileLaneClaimRecord{}, mapDBError(err)
	}
	return toFileLaneClaimFromGet(row), nil
}

// UpsertFileLaneClaim creates or refreshes a caller's active soft or hard file lane claim transactionally.
func (r *PostgresRepository) UpsertFileLaneClaim(ctx context.Context, params UpsertFileLaneClaimParams) (FileLaneClaimRecord, error) {
	if r.pool == nil {
		return FileLaneClaimRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return FileLaneClaimRecord{}, ErrNotFound
	}
	parsedMemberID, err := parseUUID(params.MemberID)
	if err != nil {
		return FileLaneClaimRecord{}, ErrNotFound
	}
	wsUUID, err := parseOptionalUUID(params.WorkspaceID)
	if err != nil {
		return FileLaneClaimRecord{}, ErrInvalidInput
	}
	taskUUID, err := parseOptionalUUID(params.TaskID)
	if err != nil {
		return FileLaneClaimRecord{}, ErrInvalidInput
	}
	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	paths := params.Paths
	if paths == nil {
		paths = []string{}
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return FileLaneClaimRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)
	if _, lockErr := qtx.LockTeamSpaceForFileLanes(ctx, parsedTeamID); lockErr != nil {
		return FileLaneClaimRecord{}, mapDBError(lockErr)
	}
	existing, findErr := qtx.FindCallerFileLaneClaim(ctx, sqlcdb.FindCallerFileLaneClaimParams{
		TeamID:     parsedTeamID,
		MemberID:   parsedMemberID,
		LaneMode:   params.LaneMode,
		ExpiresAt:  toPgTimestamptz(now),
		Column5:    wsUUID,
		BranchName: params.BranchName,
	})
	var claimID string
	switch {
	case findErr == nil:
		updated, updErr := qtx.UpdateFileLaneClaim(ctx, sqlcdb.UpdateFileLaneClaimParams{
			TeamID:          parsedTeamID,
			ID:              existing.ID,
			WorkspaceID:     wsUUID,
			TaskID:          taskUUID,
			BranchName:      params.BranchName,
			LaneMode:        params.LaneMode,
			Paths:           paths,
			HarnessType:     params.HarnessType,
			LastHeartbeatAt: toPgTimestamptz(now),
			ExpiresAt:       toPgTimestamptz(params.ExpiresAt),
		})
		if updErr != nil {
			return FileLaneClaimRecord{}, mapDBError(updErr)
		}
		claimID = formatUUID(updated.ID)
	case errors.Is(mapDBError(findErr), ErrNotFound):
		inserted, insErr := qtx.InsertFileLaneClaim(ctx, sqlcdb.InsertFileLaneClaimParams{
			TeamID:          parsedTeamID,
			WorkspaceID:     wsUUID,
			MemberID:        parsedMemberID,
			TaskID:          taskUUID,
			BranchName:      params.BranchName,
			LaneMode:        params.LaneMode,
			Paths:           paths,
			HarnessType:     params.HarnessType,
			LastHeartbeatAt: toPgTimestamptz(now),
			ExpiresAt:       toPgTimestamptz(params.ExpiresAt),
		})
		if insErr != nil {
			return FileLaneClaimRecord{}, mapDBError(insErr)
		}
		claimID = formatUUID(inserted.ID)
	default:
		return FileLaneClaimRecord{}, mapDBError(findErr)
	}

	if err := tx.Commit(ctx); err != nil {
		return FileLaneClaimRecord{}, mapDBError(err)
	}
	return r.GetFileLaneClaim(ctx, params.TeamID, claimID)
}

// AcquireHardFileLaneLock atomically checks active hard-lock overlaps under a team lock and upserts the hard claim.
func (r *PostgresRepository) AcquireHardFileLaneLock(ctx context.Context, params AcquireHardFileLaneLockParams) (FileLaneClaimRecord, error) {
	if r.pool == nil {
		return FileLaneClaimRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return FileLaneClaimRecord{}, ErrNotFound
	}
	parsedMemberID, err := parseUUID(params.MemberID)
	if err != nil {
		return FileLaneClaimRecord{}, ErrNotFound
	}
	wsUUID, err := parseOptionalUUID(params.WorkspaceID)
	if err != nil {
		return FileLaneClaimRecord{}, ErrInvalidInput
	}
	taskUUID, err := parseOptionalUUID(params.TaskID)
	if err != nil {
		return FileLaneClaimRecord{}, ErrInvalidInput
	}
	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	paths := params.Paths
	if paths == nil {
		paths = []string{}
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return FileLaneClaimRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)
	if _, lockErr := qtx.LockTeamSpaceForFileLanes(ctx, parsedTeamID); lockErr != nil {
		return FileLaneClaimRecord{}, mapDBError(lockErr)
	}

	activeRows, err := qtx.ListActiveFileLaneClaims(ctx, sqlcdb.ListActiveFileLaneClaimsParams{
		TeamID:     parsedTeamID,
		ExpiresAt:  toPgTimestamptz(now),
		BranchName: "",
	})
	if err != nil {
		return FileLaneClaimRecord{}, mapDBError(err)
	}
	for _, row := range activeRows {
		other := toFileLaneClaimFromList(row)
		if other.LaneMode != "hard" {
			continue
		}
		if other.MemberID == params.MemberID && other.BranchName == params.BranchName {
			continue
		}
		overlaps := filelane.FindOverlaps(paths, other.Paths)
		if len(overlaps) > 0 && !params.Force {
			return FileLaneClaimRecord{}, fmt.Errorf("%w: exclusive hard lane already held by %s (%s) on %s", ErrConflict, other.MemberDisplayName, other.BranchName, overlaps[0])
		}
	}

	// Supersede any existing active soft claim for the same caller workspace/branch so soft->hard upgrades never leave orphaned soft claims.
	if softExisting, softErr := qtx.FindCallerFileLaneClaim(ctx, sqlcdb.FindCallerFileLaneClaimParams{
		TeamID:     parsedTeamID,
		MemberID:   parsedMemberID,
		LaneMode:   "soft",
		ExpiresAt:  toPgTimestamptz(now),
		Column5:    wsUUID,
		BranchName: params.BranchName,
	}); softErr == nil {
		_ = qtx.ResolveOpenFileLaneCollisionsByClaim(ctx, sqlcdb.ResolveOpenFileLaneCollisionsByClaimParams{
			TeamID:             parsedTeamID,
			ActiveClaimID:      softExisting.ID,
			ResolvedByMemberID: parsedMemberID,
			ResolvedAt:         toPgTimestamptz(now),
		})
		_, _ = qtx.DeleteFileLaneClaim(ctx, sqlcdb.DeleteFileLaneClaimParams{
			TeamID: parsedTeamID,
			ID:     softExisting.ID,
		})
	}

	existing, findErr := qtx.FindCallerFileLaneClaim(ctx, sqlcdb.FindCallerFileLaneClaimParams{
		TeamID:     parsedTeamID,
		MemberID:   parsedMemberID,
		LaneMode:   "hard",
		ExpiresAt:  toPgTimestamptz(now),
		Column5:    wsUUID,
		BranchName: params.BranchName,
	})
	var claimID string
	switch {
	case findErr == nil:
		updated, updErr := qtx.UpdateFileLaneClaim(ctx, sqlcdb.UpdateFileLaneClaimParams{
			TeamID:          parsedTeamID,
			ID:              existing.ID,
			WorkspaceID:     wsUUID,
			TaskID:          taskUUID,
			BranchName:      params.BranchName,
			LaneMode:        "hard",
			Paths:           paths,
			HarnessType:     params.HarnessType,
			LastHeartbeatAt: toPgTimestamptz(now),
			ExpiresAt:       toPgTimestamptz(params.ExpiresAt),
		})
		if updErr != nil {
			return FileLaneClaimRecord{}, mapDBError(updErr)
		}
		claimID = formatUUID(updated.ID)
	case errors.Is(mapDBError(findErr), ErrNotFound):
		inserted, insErr := qtx.InsertFileLaneClaim(ctx, sqlcdb.InsertFileLaneClaimParams{
			TeamID:          parsedTeamID,
			WorkspaceID:     wsUUID,
			MemberID:        parsedMemberID,
			TaskID:          taskUUID,
			BranchName:      params.BranchName,
			LaneMode:        "hard",
			Paths:           paths,
			HarnessType:     params.HarnessType,
			LastHeartbeatAt: toPgTimestamptz(now),
			ExpiresAt:       toPgTimestamptz(params.ExpiresAt),
		})
		if insErr != nil {
			return FileLaneClaimRecord{}, mapDBError(insErr)
		}
		claimID = formatUUID(inserted.ID)
	default:
		return FileLaneClaimRecord{}, mapDBError(findErr)
	}

	if err := tx.Commit(ctx); err != nil {
		return FileLaneClaimRecord{}, mapDBError(err)
	}
	return r.GetFileLaneClaim(ctx, params.TeamID, claimID)
}

// DeleteFileLaneClaim resolves open collisions tied to the claim and deletes the claim.
func (r *PostgresRepository) DeleteFileLaneClaim(ctx context.Context, teamID, claimID, resolvedByMemberID string, now time.Time) error {
	if r.pool == nil {
		return ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return ErrNotFound
	}
	parsedClaimID, err := parseUUID(claimID)
	if err != nil {
		return ErrNotFound
	}
	resolvedByUUID, err := parseOptionalUUID(resolvedByMemberID)
	if err != nil {
		return ErrInvalidInput
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)
	if err := qtx.ResolveOpenFileLaneCollisionsByClaim(ctx, sqlcdb.ResolveOpenFileLaneCollisionsByClaimParams{
		TeamID:             parsedTeamID,
		ActiveClaimID:      parsedClaimID,
		ResolvedByMemberID: resolvedByUUID,
		ResolvedAt:         toPgTimestamptz(now),
	}); err != nil {
		return mapDBError(err)
	}
	n, err := qtx.DeleteFileLaneClaim(ctx, sqlcdb.DeleteFileLaneClaimParams{
		TeamID: parsedTeamID,
		ID:     parsedClaimID,
	})
	if err != nil {
		return mapDBError(err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return tx.Commit(ctx)
}

// ListFileLaneCollisions returns open (only where both claims remain active at now) and recent non-open collisions in a team space.
func (r *PostgresRepository) ListFileLaneCollisions(ctx context.Context, teamID, branchName string, now time.Time) ([]FileLaneCollisionRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return []FileLaneCollisionRecord{}, nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	rows, err := r.queries.ListFileLaneCollisions(ctx, sqlcdb.ListFileLaneCollisionsParams{
		TeamID:     parsedTeamID,
		Now:        toPgTimestamptz(now),
		BranchName: branchName,
	})
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]FileLaneCollisionRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toFileLaneCollisionFromList(row))
	}
	return out, nil
}

// GetFileLaneCollision returns a single collision scoped to a team space.
func (r *PostgresRepository) GetFileLaneCollision(ctx context.Context, teamID, collisionID string) (FileLaneCollisionRecord, error) {
	if r.queries == nil {
		return FileLaneCollisionRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return FileLaneCollisionRecord{}, ErrNotFound
	}
	parsedColID, err := parseUUID(collisionID)
	if err != nil {
		return FileLaneCollisionRecord{}, ErrNotFound
	}
	row, err := r.queries.GetFileLaneCollision(ctx, sqlcdb.GetFileLaneCollisionParams{
		TeamID: parsedTeamID,
		ID:     parsedColID,
	})
	if err != nil {
		return FileLaneCollisionRecord{}, mapDBError(err)
	}
	return toFileLaneCollisionFromGet(row), nil
}

// UpsertFileLaneCollision inserts a new open collision or refreshes an existing open collision for the claim pair and path.
func (r *PostgresRepository) UpsertFileLaneCollision(ctx context.Context, params UpsertFileLaneCollisionParams) (FileLaneCollisionRecord, error) {
	if r.pool == nil {
		return FileLaneCollisionRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return FileLaneCollisionRecord{}, ErrNotFound
	}
	activeClaimUUID, err := parseUUID(params.ActiveClaimID)
	if err != nil {
		return FileLaneCollisionRecord{}, ErrInvalidInput
	}
	collidingClaimUUID, err := parseUUID(params.CollidingClaimID)
	if err != nil {
		return FileLaneCollisionRecord{}, ErrInvalidInput
	}
	activeMemberUUID, err := parseUUID(params.ActiveMemberID)
	if err != nil {
		return FileLaneCollisionRecord{}, ErrInvalidInput
	}
	collidingMemberUUID, err := parseUUID(params.CollidingMemberID)
	if err != nil {
		return FileLaneCollisionRecord{}, ErrInvalidInput
	}
	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return FileLaneCollisionRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)
	if _, lockErr := qtx.LockTeamSpaceForFileLanes(ctx, parsedTeamID); lockErr != nil {
		return FileLaneCollisionRecord{}, mapDBError(lockErr)
	}
	existingID, findErr := qtx.FindOpenFileLaneCollision(ctx, sqlcdb.FindOpenFileLaneCollisionParams{
		TeamID:           parsedTeamID,
		Path:             params.Path,
		ActiveClaimID:    activeClaimUUID,
		CollidingClaimID: collidingClaimUUID,
	})
	var collisionID string
	switch {
	case findErr == nil:
		if err := qtx.RefreshOpenFileLaneCollision(ctx, sqlcdb.RefreshOpenFileLaneCollisionParams{
			TeamID:            parsedTeamID,
			ID:                existingID,
			ActiveClaimID:     activeClaimUUID,
			CollidingClaimID:  collidingClaimUUID,
			ActiveMemberID:    activeMemberUUID,
			CollidingMemberID: collidingMemberUUID,
			Severity:          params.Severity,
			AvoidanceHint:     params.AvoidanceHint,
			UpdatedAt:         toPgTimestamptz(now),
		}); err != nil {
			return FileLaneCollisionRecord{}, mapDBError(err)
		}
		collisionID = formatUUID(existingID)
	case errors.Is(mapDBError(findErr), ErrNotFound):
		insertedID, insErr := qtx.InsertFileLaneCollision(ctx, sqlcdb.InsertFileLaneCollisionParams{
			TeamID:            parsedTeamID,
			Path:              params.Path,
			ActiveClaimID:     activeClaimUUID,
			CollidingClaimID:  collidingClaimUUID,
			ActiveMemberID:    activeMemberUUID,
			CollidingMemberID: collidingMemberUUID,
			Severity:          params.Severity,
			AvoidanceHint:     params.AvoidanceHint,
		})
		if insErr != nil {
			return FileLaneCollisionRecord{}, mapDBError(insErr)
		}
		collisionID = formatUUID(insertedID)
	default:
		return FileLaneCollisionRecord{}, mapDBError(findErr)
	}

	if err := tx.Commit(ctx); err != nil {
		return FileLaneCollisionRecord{}, mapDBError(err)
	}
	return r.GetFileLaneCollision(ctx, params.TeamID, collisionID)
}

// ResolveStaleOpenFileLaneCollisions resolves open collisions involving claimID that are no longer in activePairs.
func (r *PostgresRepository) ResolveStaleOpenFileLaneCollisions(ctx context.Context, teamID, claimID, resolvedByMemberID string, activePairs []FileLaneCollisionPair, now time.Time) error {
	if r.queries == nil {
		return ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return ErrNotFound
	}
	parsedClaimID, err := parseUUID(claimID)
	if err != nil {
		return ErrNotFound
	}
	resolvedByUUID, err := parseOptionalUUID(resolvedByMemberID)
	if err != nil {
		return ErrInvalidInput
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	rows, err := r.queries.ListOpenFileLaneCollisionsByClaim(ctx, sqlcdb.ListOpenFileLaneCollisionsByClaimParams{
		TeamID:        parsedTeamID,
		ActiveClaimID: parsedClaimID,
	})
	if err != nil {
		return mapDBError(err)
	}
	activeSet := make(map[string]struct{}, len(activePairs))
	for _, pair := range activePairs {
		activeSet[pair.OtherClaimID+"\x00"+pair.Path] = struct{}{}
	}
	var staleIDs []pgtype.UUID
	for _, row := range rows {
		otherClaimID := formatUUID(row.CollidingClaimID)
		if formatUUID(row.ActiveClaimID) != claimID {
			otherClaimID = formatUUID(row.ActiveClaimID)
		}
		if _, stillActive := activeSet[otherClaimID+"\x00"+row.Path]; !stillActive {
			staleIDs = append(staleIDs, row.ID)
		}
	}
	if len(staleIDs) == 0 {
		return nil
	}
	return mapDBError(r.queries.ResolveFileLaneCollisionsByIDs(ctx, sqlcdb.ResolveFileLaneCollisionsByIDsParams{
		TeamID:             parsedTeamID,
		ResolvedByMemberID: resolvedByUUID,
		ResolvedAt:         toPgTimestamptz(now),
		Ids:                staleIDs,
	}))
}

// ResolveFileLaneCollision updates a collision's status to acknowledged or resolved.
func (r *PostgresRepository) ResolveFileLaneCollision(ctx context.Context, params ResolveFileLaneCollisionParams) (FileLaneCollisionRecord, error) {
	if r.queries == nil {
		return FileLaneCollisionRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return FileLaneCollisionRecord{}, ErrNotFound
	}
	parsedColID, err := parseUUID(params.CollisionID)
	if err != nil {
		return FileLaneCollisionRecord{}, ErrNotFound
	}
	resolvedByUUID, err := parseOptionalUUID(params.ResolvedByMemberID)
	if err != nil {
		return FileLaneCollisionRecord{}, ErrInvalidInput
	}
	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var resolvedAt pgtype.Timestamptz
	if params.Status == "resolved" {
		resolvedAt = toPgTimestamptz(now)
	}
	if _, err := r.queries.ResolveFileLaneCollision(ctx, sqlcdb.ResolveFileLaneCollisionParams{
		TeamID:             parsedTeamID,
		ID:                 parsedColID,
		Status:             params.Status,
		ResolvedByMemberID: resolvedByUUID,
		ResolvedAt:         resolvedAt,
		UpdatedAt:          toPgTimestamptz(now),
	}); err != nil {
		return FileLaneCollisionRecord{}, mapDBError(err)
	}
	return r.GetFileLaneCollision(ctx, params.TeamID, params.CollisionID)
}

// CreateSynthesisCandidate commits a hybrid candidate together with its provenance.
func (r *PostgresRepository) CreateSynthesisCandidate(ctx context.Context, candidate CreateArenaCandidateParams, synthesis CreateArenaSynthesisParams) (ArenaCandidateRecord, ArenaSynthesisRecord, error) {
	if r.pool == nil {
		return ArenaCandidateRecord{}, ArenaSynthesisRecord{}, ErrDatabaseUnavailable
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return ArenaCandidateRecord{}, ArenaSynthesisRecord{}, mapDBError(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	repo := PostgresRepository{queries: r.queries.WithTx(tx)}
	cand, err := repo.CreateArenaCandidate(ctx, candidate)
	if err != nil {
		return ArenaCandidateRecord{}, ArenaSynthesisRecord{}, err
	}
	synthesis.TeamID, synthesis.TopicID, synthesis.ResultCandidateID = cand.TeamID, cand.TopicID, cand.ID
	syn, err := repo.CreateArenaSynthesis(ctx, synthesis)
	if err != nil {
		return ArenaCandidateRecord{}, ArenaSynthesisRecord{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ArenaCandidateRecord{}, ArenaSynthesisRecord{}, mapDBError(err)
	}
	return cand, syn, nil
}

// CreateArenaSynthesis persists a hybrid synthesis provenance record.
func (r *PostgresRepository) CreateArenaSynthesis(ctx context.Context, params CreateArenaSynthesisParams) (ArenaSynthesisRecord, error) {
	if r.queries == nil {
		return ArenaSynthesisRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return ArenaSynthesisRecord{}, ErrNotFound
	}
	parsedTopicID, err := parseUUID(params.TopicID)
	if err != nil {
		return ArenaSynthesisRecord{}, ErrNotFound
	}
	parsedCandID, err := parseUUID(params.ResultCandidateID)
	if err != nil {
		return ArenaSynthesisRecord{}, ErrInvalidInput
	}
	pinUUIDs, err := parseUUIDSliceParam(params.SourcePinIDs)
	if err != nil {
		return ArenaSynthesisRecord{}, ErrInvalidInput
	}
	candUUIDs, err := parseUUIDSliceParam(params.SourceCandidateIDs)
	if err != nil {
		return ArenaSynthesisRecord{}, ErrInvalidInput
	}
	createdByUUID, err := parseOptionalUUID(params.CreatedByMemberID)
	if err != nil {
		return ArenaSynthesisRecord{}, ErrInvalidInput
	}
	row, err := r.queries.CreateArenaSynthesis(ctx, sqlcdb.CreateArenaSynthesisParams{
		TeamID:             parsedTeamID,
		TopicID:            parsedTopicID,
		ResultCandidateID:  parsedCandID,
		SourcePinIds:       pinUUIDs,
		SourceCandidateIds: candUUIDs,
		SynthesisPrompt:    params.SynthesisPrompt,
		HarnessType:        defaultNonEmpty(params.HarnessType, "claude_code"),
		Status:             defaultNonEmpty(params.Status, "synthesizing"),
		CreatedByMemberID:  createdByUUID,
	})
	if err != nil {
		return ArenaSynthesisRecord{}, mapDBError(err)
	}
	return toArenaSynthesisRecord(row), nil
}

// ListArenaSynthesesByTopic lists hybrid synthesis records for a Branch Arena topic.
func (r *PostgresRepository) ListArenaSynthesesByTopic(ctx context.Context, teamID, topicID string) ([]ArenaSynthesisRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return []ArenaSynthesisRecord{}, nil
	}
	parsedTopicID, err := parseUUID(topicID)
	if err != nil {
		return []ArenaSynthesisRecord{}, nil
	}
	rows, err := r.queries.ListArenaSynthesesByTopic(ctx, sqlcdb.ListArenaSynthesesByTopicParams{
		TeamID:  parsedTeamID,
		TopicID: parsedTopicID,
	})
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]ArenaSynthesisRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toArenaSynthesisRecord(row))
	}
	return out, nil
}

// CreateArenaShareLink creates a hashed time-limited external review link for a topic.
func (r *PostgresRepository) CreateArenaShareLink(ctx context.Context, params CreateArenaShareLinkParams) (ArenaShareLinkRecord, error) {
	if r.queries == nil {
		return ArenaShareLinkRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return ArenaShareLinkRecord{}, ErrNotFound
	}
	parsedTopicID, err := parseUUID(params.TopicID)
	if err != nil {
		return ArenaShareLinkRecord{}, ErrNotFound
	}
	createdByUUID, err := parseOptionalUUID(params.CreatedByMemberID)
	if err != nil {
		return ArenaShareLinkRecord{}, ErrInvalidInput
	}
	row, err := r.queries.CreateArenaShareLink(ctx, sqlcdb.CreateArenaShareLinkParams{
		TeamID:            parsedTeamID,
		TopicID:           parsedTopicID,
		TokenHash:         params.TokenHash,
		AccessCodeHash:    params.AccessCodeHash,
		Label:             params.Label,
		AllowPins:         params.AllowPins,
		AllowVotes:        params.AllowVotes,
		ExpiresAt:         toPgTimestamptz(params.ExpiresAt),
		CreatedByMemberID: createdByUUID,
	})
	if err != nil {
		return ArenaShareLinkRecord{}, mapDBError(err)
	}
	return toArenaShareLinkRecord(row, 0, 0), nil
}

// ListArenaShareLinksByTopic lists share links and guest activity counts for a topic.
func (r *PostgresRepository) ListArenaShareLinksByTopic(ctx context.Context, teamID, topicID string) ([]ArenaShareLinkRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return []ArenaShareLinkRecord{}, nil
	}
	parsedTopicID, err := parseUUID(topicID)
	if err != nil {
		return []ArenaShareLinkRecord{}, nil
	}
	rows, err := r.queries.ListArenaShareLinksByTopic(ctx, sqlcdb.ListArenaShareLinksByTopicParams{
		TeamID:  parsedTeamID,
		TopicID: parsedTopicID,
	})
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]ArenaShareLinkRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, ArenaShareLinkRecord{
			ID:                formatUUID(row.ID),
			TeamID:            formatUUID(row.TeamID),
			TopicID:           formatUUID(row.TopicID),
			TokenHash:         row.TokenHash,
			AccessCodeHash:    row.AccessCodeHash,
			Label:             row.Label,
			AllowPins:         row.AllowPins,
			AllowVotes:        row.AllowVotes,
			ExpiresAt:         row.ExpiresAt.Time,
			RevokedAt:         fromPgTimestamptzPtr(row.RevokedAt),
			FailedAttempts:    row.FailedAttempts,
			LockedUntil:       fromPgTimestamptzPtr(row.LockedUntil),
			CreatedByMemberID: formatUUID(row.CreatedByMemberID),
			LastAccessedAt:    fromPgTimestamptzPtr(row.LastAccessedAt),
			CreatedAt:         row.CreatedAt.Time,
			GuestPinCount:     row.GuestPinCount,
			GuestVoteCount:    row.GuestVoteCount,
		})
	}
	return out, nil
}

// GetArenaShareLinkByID retrieves a share link scoped to a team.
func (r *PostgresRepository) GetArenaShareLinkByID(ctx context.Context, teamID, linkID string) (ArenaShareLinkRecord, error) {
	if r.queries == nil {
		return ArenaShareLinkRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return ArenaShareLinkRecord{}, ErrNotFound
	}
	parsedLinkID, err := parseUUID(linkID)
	if err != nil {
		return ArenaShareLinkRecord{}, ErrNotFound
	}
	row, err := r.queries.GetArenaShareLinkByID(ctx, sqlcdb.GetArenaShareLinkByIDParams{
		TeamID: parsedTeamID,
		ID:     parsedLinkID,
	})
	if err != nil {
		return ArenaShareLinkRecord{}, mapDBError(err)
	}
	return ArenaShareLinkRecord{
		ID:                formatUUID(row.ID),
		TeamID:            formatUUID(row.TeamID),
		TopicID:           formatUUID(row.TopicID),
		TokenHash:         row.TokenHash,
		AccessCodeHash:    row.AccessCodeHash,
		Label:             row.Label,
		AllowPins:         row.AllowPins,
		AllowVotes:        row.AllowVotes,
		ExpiresAt:         row.ExpiresAt.Time,
		RevokedAt:         fromPgTimestamptzPtr(row.RevokedAt),
		FailedAttempts:    row.FailedAttempts,
		LockedUntil:       fromPgTimestamptzPtr(row.LockedUntil),
		CreatedByMemberID: formatUUID(row.CreatedByMemberID),
		LastAccessedAt:    fromPgTimestamptzPtr(row.LastAccessedAt),
		CreatedAt:         row.CreatedAt.Time,
		GuestPinCount:     row.GuestPinCount,
		GuestVoteCount:    row.GuestVoteCount,
	}, nil
}

// GetArenaShareLinkByTokenHash resolves a share link from its SHA-256 token digest.
func (r *PostgresRepository) GetArenaShareLinkByTokenHash(ctx context.Context, tokenHash string) (ArenaShareLinkRecord, error) {
	if r.queries == nil {
		return ArenaShareLinkRecord{}, ErrDatabaseUnavailable
	}
	row, err := r.queries.GetArenaShareLinkByTokenHash(ctx, tokenHash)
	if err != nil {
		return ArenaShareLinkRecord{}, mapDBError(err)
	}
	return toArenaShareLinkRecord(row, 0, 0), nil
}

// RevokeArenaShareLink marks a share link revoked immediately.
func (r *PostgresRepository) RevokeArenaShareLink(ctx context.Context, teamID, topicID, linkID string, now time.Time) error {
	if r.queries == nil {
		return ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return ErrNotFound
	}
	parsedTopicID, err := parseUUID(topicID)
	if err != nil {
		return ErrNotFound
	}
	parsedLinkID, err := parseUUID(linkID)
	if err != nil {
		return ErrNotFound
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if _, err := r.queries.RevokeArenaShareLink(ctx, sqlcdb.RevokeArenaShareLinkParams{
		TeamID:    parsedTeamID,
		TopicID:   parsedTopicID,
		ID:        parsedLinkID,
		RevokedAt: toPgTimestamptz(now),
	}); err != nil {
		return mapDBError(err)
	}
	return nil
}

// RecordArenaShareLinkFailedAttempt atomically increments failed_attempts (resetting after cooldown expiry) and locks out at threshold.
func (r *PostgresRepository) RecordArenaShareLinkFailedAttempt(ctx context.Context, linkID string, now time.Time, lockThreshold int32, lockUntil time.Time) (ArenaShareLinkRecord, error) {
	if r.queries == nil {
		return ArenaShareLinkRecord{}, ErrDatabaseUnavailable
	}
	parsedLinkID, err := parseUUID(linkID)
	if err != nil {
		return ArenaShareLinkRecord{}, ErrNotFound
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	row, err := r.queries.RecordArenaShareLinkFailedAttempt(ctx, sqlcdb.RecordArenaShareLinkFailedAttemptParams{
		Now:           toPgTimestamptz(now),
		LockThreshold: lockThreshold,
		LockUntil:     toPgTimestamptz(lockUntil),
		ID:            parsedLinkID,
	})
	if err != nil {
		return ArenaShareLinkRecord{}, mapDBError(err)
	}
	return toArenaShareLinkRecord(row, 0, 0), nil
}

// ResetArenaShareLinkAccess clears failed_attempts and locked_until and records last_accessed_at.
func (r *PostgresRepository) ResetArenaShareLinkAccess(ctx context.Context, linkID string, now time.Time) (ArenaShareLinkRecord, error) {
	if r.queries == nil {
		return ArenaShareLinkRecord{}, ErrDatabaseUnavailable
	}
	parsedLinkID, err := parseUUID(linkID)
	if err != nil {
		return ArenaShareLinkRecord{}, ErrNotFound
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	row, err := r.queries.ResetArenaShareLinkAccess(ctx, sqlcdb.ResetArenaShareLinkAccessParams{
		ID:             parsedLinkID,
		LastAccessedAt: toPgTimestamptz(now),
	})
	if err != nil {
		return ArenaShareLinkRecord{}, mapDBError(err)
	}
	return toArenaShareLinkRecord(row, 0, 0), nil
}

// VerifyArenaShareLinkAccess atomically locks the share link row FOR UPDATE, checks revocation/expiry/lockout,
// verifies the 4-digit access code, and either increments failure lockout or resets access state.
func (r *PostgresRepository) VerifyArenaShareLinkAccess(ctx context.Context, params VerifyArenaShareLinkAccessParams) (ArenaShareLinkRecord, bool, error) {
	if r.pool == nil {
		return ArenaShareLinkRecord{}, false, ErrDatabaseUnavailable
	}
	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return ArenaShareLinkRecord{}, false, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)
	row, err := qtx.GetArenaShareLinkByTokenHashForUpdate(ctx, params.TokenHash)
	if err != nil {
		return ArenaShareLinkRecord{}, false, mapDBError(err)
	}
	if row.RevokedAt.Valid || !row.ExpiresAt.Time.After(now) {
		return ArenaShareLinkRecord{}, false, ErrNotFound
	}
	if row.LockedUntil.Valid && row.LockedUntil.Time.After(now) {
		return toArenaShareLinkRecord(row, 0, 0), false, ErrShareLinkLocked
	}

	if params.AccessCodeHash != row.AccessCodeHash {
		return ArenaShareLinkRecord{}, false, ErrNotFound
	}
	if !params.CodeMatched {
		updated, recErr := qtx.RecordArenaShareLinkFailedAttempt(ctx, sqlcdb.RecordArenaShareLinkFailedAttemptParams{
			Now:           toPgTimestamptz(now),
			LockThreshold: params.LockThreshold,
			LockUntil:     toPgTimestamptz(params.LockUntil),
			ID:            row.ID,
		})
		if recErr != nil {
			return ArenaShareLinkRecord{}, false, mapDBError(recErr)
		}
		if err := tx.Commit(ctx); err != nil {
			return ArenaShareLinkRecord{}, false, mapDBError(err)
		}
		return toArenaShareLinkRecord(updated, 0, 0), false, nil
	}

	updated, err := qtx.ResetArenaShareLinkAccess(ctx, sqlcdb.ResetArenaShareLinkAccessParams{
		ID:             row.ID,
		LastAccessedAt: toPgTimestamptz(now),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ArenaShareLinkRecord{}, false, ErrShareLinkLocked
		}
		return ArenaShareLinkRecord{}, false, mapDBError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return ArenaShareLinkRecord{}, false, mapDBError(err)
	}
	return toArenaShareLinkRecord(updated, 0, 0), true, nil
}

// CreateArenaGuestPin persists an external reviewer coordinate pin comment.
func (r *PostgresRepository) CreateArenaGuestPin(ctx context.Context, params CreateArenaGuestPinParams) (ArenaGuestPinRecord, error) {
	if r.queries == nil {
		return ArenaGuestPinRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return ArenaGuestPinRecord{}, ErrNotFound
	}
	parsedTopicID, err := parseUUID(params.TopicID)
	if err != nil {
		return ArenaGuestPinRecord{}, ErrNotFound
	}
	parsedCandID, err := parseUUID(params.CandidateID)
	if err != nil {
		return ArenaGuestPinRecord{}, ErrNotFound
	}
	parsedLinkID, err := parseUUID(params.ShareLinkID)
	if err != nil {
		return ArenaGuestPinRecord{}, ErrNotFound
	}
	row, err := r.queries.CreateArenaGuestPin(ctx, sqlcdb.CreateArenaGuestPinParams{
		TeamID:      parsedTeamID,
		TopicID:     parsedTopicID,
		CandidateID: parsedCandID,
		ShareLinkID: parsedLinkID,
		GuestName:   params.GuestName,
		GuestKey:    params.GuestKey,
		XPct:        params.XPct,
		YPct:        params.YPct,
		Body:        params.Body,
	})
	if err != nil {
		return ArenaGuestPinRecord{}, mapDBError(err)
	}
	return ArenaGuestPinRecord{
		ID:          formatUUID(row.ID),
		TeamID:      formatUUID(row.TeamID),
		TopicID:     formatUUID(row.TopicID),
		CandidateID: formatUUID(row.CandidateID),
		ShareLinkID: formatUUID(row.ShareLinkID),
		GuestName:   row.GuestName,
		GuestKey:    row.GuestKey,
		XPct:        row.XPct,
		YPct:        row.YPct,
		Body:        row.Body,
		CreatedAt:   row.CreatedAt.Time,
	}, nil
}

// ListArenaGuestPinsByTopic lists external reviewer pins for a topic.
func (r *PostgresRepository) ListArenaGuestPinsByTopic(ctx context.Context, teamID, topicID string) ([]ArenaGuestPinRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return []ArenaGuestPinRecord{}, nil
	}
	parsedTopicID, err := parseUUID(topicID)
	if err != nil {
		return []ArenaGuestPinRecord{}, nil
	}
	rows, err := r.queries.ListArenaGuestPinsByTopic(ctx, sqlcdb.ListArenaGuestPinsByTopicParams{
		TeamID:  parsedTeamID,
		TopicID: parsedTopicID,
	})
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]ArenaGuestPinRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, ArenaGuestPinRecord{
			ID:          formatUUID(row.ID),
			TeamID:      formatUUID(row.TeamID),
			TopicID:     formatUUID(row.TopicID),
			CandidateID: formatUUID(row.CandidateID),
			ShareLinkID: formatUUID(row.ShareLinkID),
			GuestName:   row.GuestName,
			GuestKey:    row.GuestKey,
			XPct:        row.XPct,
			YPct:        row.YPct,
			Body:        row.Body,
			CreatedAt:   row.CreatedAt.Time,
		})
	}
	return out, nil
}

// SetArenaGuestVote toggles an external reviewer vote idempotently and returns total guest votes for that candidate.
func (r *PostgresRepository) SetArenaGuestVote(ctx context.Context, params SetArenaGuestVoteParams) (int32, error) {
	if r.pool == nil {
		return 0, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return 0, ErrNotFound
	}
	parsedTopicID, err := parseUUID(params.TopicID)
	if err != nil {
		return 0, ErrNotFound
	}
	parsedCandID, err := parseUUID(params.CandidateID)
	if err != nil {
		return 0, ErrNotFound
	}
	parsedLinkID, err := parseUUID(params.ShareLinkID)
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
	if params.Voted {
		if err := qtx.UpsertArenaGuestVote(ctx, sqlcdb.UpsertArenaGuestVoteParams{
			TeamID:      parsedTeamID,
			TopicID:     parsedTopicID,
			CandidateID: parsedCandID,
			ShareLinkID: parsedLinkID,
			GuestKey:    params.GuestKey,
			GuestName:   params.GuestName,
		}); err != nil {
			return 0, mapDBError(err)
		}
	} else {
		if err := qtx.DeleteArenaGuestVote(ctx, sqlcdb.DeleteArenaGuestVoteParams{
			ShareLinkID: parsedLinkID,
			CandidateID: parsedCandID,
			GuestKey:    params.GuestKey,
		}); err != nil {
			return 0, mapDBError(err)
		}
	}

	count, err := qtx.CountArenaCandidateGuestVotes(ctx, sqlcdb.CountArenaCandidateGuestVotesParams{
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

// ListArenaGuestVotesByTopic lists all external reviewer votes for a topic.
func (r *PostgresRepository) ListArenaGuestVotesByTopic(ctx context.Context, teamID, topicID string) ([]ArenaGuestVoteRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return []ArenaGuestVoteRecord{}, nil
	}
	parsedTopicID, err := parseUUID(topicID)
	if err != nil {
		return []ArenaGuestVoteRecord{}, nil
	}
	rows, err := r.queries.ListArenaGuestVotesByTopic(ctx, sqlcdb.ListArenaGuestVotesByTopicParams{
		TeamID:  parsedTeamID,
		TopicID: parsedTopicID,
	})
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]ArenaGuestVoteRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, ArenaGuestVoteRecord{
			ID:          formatUUID(row.ID),
			TeamID:      formatUUID(row.TeamID),
			TopicID:     formatUUID(row.TopicID),
			CandidateID: formatUUID(row.CandidateID),
			ShareLinkID: formatUUID(row.ShareLinkID),
			GuestKey:    row.GuestKey,
			GuestName:   row.GuestName,
			CreatedAt:   row.CreatedAt.Time,
		})
	}
	return out, nil
}
