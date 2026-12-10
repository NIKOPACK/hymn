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

func toApprovalRequestRecord(
	row sqlcdb.HymnApprovalRequest,
	requesterName string,
	decidedByName string,
) ApprovalRequestRecord {
	var decidedAt *time.Time
	if row.DecidedAt.Valid {
		t := row.DecidedAt.Time
		decidedAt = &t
	}
	var executedAt *time.Time
	if row.ExecutedAt.Valid {
		t := row.ExecutedAt.Time
		executedAt = &t
	}
	payload := strings.TrimSpace(row.RequestPayloadJson)
	if payload == "" {
		payload = "{}"
	}
	execResult := strings.TrimSpace(row.ExecutionResultJson)
	if execResult == "" {
		execResult = "{}"
	}
	return ApprovalRequestRecord{
		ID:                  formatUUID(row.ID),
		TeamID:              formatUUID(row.TeamID),
		ResourceID:          formatUUID(row.ResourceID),
		ResourceName:        row.ResourceName,
		PermissionNodePath:  row.PermissionNodePath,
		Kind:                row.Kind,
		RequesterMemberID:   formatUUID(row.RequesterMemberID),
		RequesterName:       requesterName,
		WorkspaceID:         formatUUID(row.WorkspaceID),
		RequesterHarness:    row.RequesterHarness,
		ActionSummary:       row.ActionSummary,
		RequestPayloadJSON:  payload,
		Status:              row.Status,
		TimeoutSeconds:      row.TimeoutSeconds,
		ExpiresAt:           row.ExpiresAt.Time,
		DecidedByMemberID:   formatUUID(row.DecidedByMemberID),
		DecidedByName:       decidedByName,
		DecisionNote:        row.DecisionNote,
		DecidedAt:           decidedAt,
		ExecutedAt:          executedAt,
		ExecutionStatus:     row.ExecutionStatus,
		ExecutionResultJSON: execResult,
		CreatedAt:           row.CreatedAt.Time,
		UpdatedAt:           row.UpdatedAt.Time,
	}
}

func fromGetApprovalRequestRow(row sqlcdb.GetApprovalRequestRow) ApprovalRequestRecord {
	return toApprovalRequestRecord(sqlcdb.HymnApprovalRequest{
		ID:                  row.ID,
		TeamID:              row.TeamID,
		ResourceID:          row.ResourceID,
		ResourceName:        row.ResourceName,
		PermissionNodePath:  row.PermissionNodePath,
		Kind:                row.Kind,
		RequesterMemberID:   row.RequesterMemberID,
		WorkspaceID:         row.WorkspaceID,
		RequesterHarness:    row.RequesterHarness,
		ActionSummary:       row.ActionSummary,
		RequestPayloadJson:  row.RequestPayloadJson,
		Status:              row.Status,
		TimeoutSeconds:      row.TimeoutSeconds,
		ExpiresAt:           row.ExpiresAt,
		DecidedByMemberID:   row.DecidedByMemberID,
		DecisionNote:        row.DecisionNote,
		DecidedAt:           row.DecidedAt,
		ExecutedAt:          row.ExecutedAt,
		ExecutionStatus:     row.ExecutionStatus,
		ExecutionResultJson: row.ExecutionResultJson,
		CreatedAt:           row.CreatedAt,
		UpdatedAt:           row.UpdatedAt,
	}, row.RequesterName, row.DecidedByName)
}

func fromListApprovalRequestsRow(row sqlcdb.ListApprovalRequestsRow) ApprovalRequestRecord {
	return toApprovalRequestRecord(sqlcdb.HymnApprovalRequest{
		ID:                  row.ID,
		TeamID:              row.TeamID,
		ResourceID:          row.ResourceID,
		ResourceName:        row.ResourceName,
		PermissionNodePath:  row.PermissionNodePath,
		Kind:                row.Kind,
		RequesterMemberID:   row.RequesterMemberID,
		WorkspaceID:         row.WorkspaceID,
		RequesterHarness:    row.RequesterHarness,
		ActionSummary:       row.ActionSummary,
		RequestPayloadJson:  row.RequestPayloadJson,
		Status:              row.Status,
		TimeoutSeconds:      row.TimeoutSeconds,
		ExpiresAt:           row.ExpiresAt,
		DecidedByMemberID:   row.DecidedByMemberID,
		DecisionNote:        row.DecisionNote,
		DecidedAt:           row.DecidedAt,
		ExecutedAt:          row.ExecutedAt,
		ExecutionStatus:     row.ExecutionStatus,
		ExecutionResultJson: row.ExecutionResultJson,
		CreatedAt:           row.CreatedAt,
		UpdatedAt:           row.UpdatedAt,
	}, row.RequesterName, row.DecidedByName)
}

// CreateApprovalRequest persists a new pending high-risk approval ticket.
func (r *PostgresRepository) CreateApprovalRequest(ctx context.Context, params CreateApprovalRequestParams) (ApprovalRequestRecord, error) {
	if r.queries == nil {
		return ApprovalRequestRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return ApprovalRequestRecord{}, ErrNotFound
	}
	parsedRequesterID, err := parseUUID(params.RequesterMemberID)
	if err != nil {
		return ApprovalRequestRecord{}, ErrInvalidInput
	}
	var parsedResourceID pgtype.UUID
	if strings.TrimSpace(params.ResourceID) != "" {
		pid, pErr := parseUUID(params.ResourceID)
		if pErr != nil {
			return ApprovalRequestRecord{}, ErrInvalidInput
		}
		parsedResourceID = pid
	}
	var parsedWorkspaceID pgtype.UUID
	if strings.TrimSpace(params.WorkspaceID) != "" {
		wid, wErr := parseUUID(params.WorkspaceID)
		if wErr != nil {
			return ApprovalRequestRecord{}, ErrInvalidInput
		}
		parsedWorkspaceID = wid
	}

	timeout := params.TimeoutSeconds
	if timeout < 30 {
		timeout = 30
	}
	if timeout > 3600 {
		timeout = 3600
	}
	expiresAt := params.ExpiresAt
	if expiresAt.IsZero() {
		expiresAt = time.Now().UTC().Add(time.Duration(timeout) * time.Second)
	}
	payload := strings.TrimSpace(params.RequestPayloadJSON)
	if payload == "" {
		payload = "{}"
	}

	created, err := r.queries.CreateApprovalRequest(ctx, sqlcdb.CreateApprovalRequestParams{
		TeamID:             parsedTeamID,
		ResourceID:         parsedResourceID,
		ResourceName:       strings.TrimSpace(params.ResourceName),
		PermissionNodePath: strings.TrimSpace(params.PermissionNodePath),
		Kind:               params.Kind,
		RequesterMemberID:  parsedRequesterID,
		WorkspaceID:        parsedWorkspaceID,
		RequesterHarness:   strings.TrimSpace(params.RequesterHarness),
		ActionSummary:      strings.TrimSpace(params.ActionSummary),
		RequestPayloadJson: payload,
		TimeoutSeconds:     timeout,
		ExpiresAt:          pgtype.Timestamptz{Time: expiresAt.UTC(), Valid: true},
	})
	if err != nil {
		return ApprovalRequestRecord{}, mapDBError(err)
	}

	hydrated, err := r.queries.GetApprovalRequest(ctx, sqlcdb.GetApprovalRequestParams{
		TeamID: parsedTeamID,
		ID:     created.ID,
	})
	if err != nil {
		return toApprovalRequestRecord(created, "", ""), nil
	}
	return fromGetApprovalRequestRow(hydrated), nil
}

// ListApprovalRequests lists approval requests for a team with optional status filtering.
func (r *PostgresRepository) ListApprovalRequests(ctx context.Context, params ListApprovalRequestsParams) ([]ApprovalRequestRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return nil, ErrNotFound
	}
	var statusFilter pgtype.Text
	if strings.TrimSpace(params.Status) != "" {
		statusFilter = pgtype.Text{String: strings.TrimSpace(params.Status), Valid: true}
	}
	rows, err := r.queries.ListApprovalRequests(ctx, sqlcdb.ListApprovalRequestsParams{
		TeamID: parsedTeamID,
		Status: statusFilter,
	})
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]ApprovalRequestRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, fromListApprovalRequestsRow(row))
	}
	return out, nil
}

// GetApprovalRequest returns a single team-scoped approval request.
func (r *PostgresRepository) GetApprovalRequest(ctx context.Context, teamID, approvalID string) (ApprovalRequestRecord, error) {
	if r.queries == nil {
		return ApprovalRequestRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return ApprovalRequestRecord{}, ErrNotFound
	}
	parsedID, err := parseUUID(approvalID)
	if err != nil {
		return ApprovalRequestRecord{}, ErrNotFound
	}
	row, err := r.queries.GetApprovalRequest(ctx, sqlcdb.GetApprovalRequestParams{
		TeamID: parsedTeamID,
		ID:     parsedID,
	})
	if err != nil {
		return ApprovalRequestRecord{}, mapDBError(err)
	}
	return fromGetApprovalRequestRow(row), nil
}

// ExpireStaleApprovalRequests marks pending or approved requests past expires_at as expired.
func (r *PostgresRepository) ExpireStaleApprovalRequests(ctx context.Context, teamID string, now time.Time) ([]ApprovalRequestRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return nil, ErrNotFound
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	rows, err := r.queries.ExpireStaleApprovalRequests(ctx, sqlcdb.ExpireStaleApprovalRequestsParams{
		TeamID:    parsedTeamID,
		ExpiresAt: pgtype.Timestamptz{Time: now.UTC(), Valid: true},
	})
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]ApprovalRequestRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toApprovalRequestRecord(row, "", ""))
	}
	return out, nil
}

// DecideApprovalRequest atomically transitions a pending non-expired request to approved or rejected.
func (r *PostgresRepository) DecideApprovalRequest(ctx context.Context, params DecideApprovalRequestParams) (ApprovalRequestRecord, error) {
	if r.pool == nil {
		return ApprovalRequestRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return ApprovalRequestRecord{}, ErrNotFound
	}
	parsedID, err := parseUUID(params.ApprovalID)
	if err != nil {
		return ApprovalRequestRecord{}, ErrNotFound
	}
	parsedDeciderID, err := parseUUID(params.DecidedByMemberID)
	if err != nil {
		return ApprovalRequestRecord{}, ErrInvalidInput
	}
	if params.Decision != "approved" && params.Decision != "rejected" {
		return ApprovalRequestRecord{}, ErrInvalidInput
	}
	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return ApprovalRequestRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	existing, err := qtx.GetApprovalRequestForUpdate(ctx, sqlcdb.GetApprovalRequestForUpdateParams{
		TeamID: parsedTeamID,
		ID:     parsedID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ApprovalRequestRecord{}, ErrNotFound
		}
		return ApprovalRequestRecord{}, mapDBError(err)
	}

	if existing.Status == "expired" {
		return ApprovalRequestRecord{}, ErrApprovalExpired
	}
	if existing.Status != "pending" {
		return ApprovalRequestRecord{}, ErrConflict
	}

	if !existing.ExpiresAt.Time.After(now.UTC()) {
		if _, expErr := qtx.MarkApprovalRequestExpiredByID(ctx, sqlcdb.MarkApprovalRequestExpiredByIDParams{
			TeamID: parsedTeamID,
			ID:     parsedID,
		}); expErr != nil {
			return ApprovalRequestRecord{}, mapDBError(expErr)
		}
		if commitErr := tx.Commit(ctx); commitErr != nil {
			return ApprovalRequestRecord{}, mapDBError(commitErr)
		}
		return ApprovalRequestRecord{}, ErrApprovalExpired
	}

	if _, err := qtx.UpdateApprovalRequestDecision(ctx, sqlcdb.UpdateApprovalRequestDecisionParams{
		TeamID:            parsedTeamID,
		ID:                parsedID,
		Status:            params.Decision,
		DecidedByMemberID: parsedDeciderID,
		DecisionNote:      strings.TrimSpace(params.DecisionNote),
		DecidedAt:         pgtype.Timestamptz{Time: now.UTC(), Valid: true},
	}); err != nil {
		return ApprovalRequestRecord{}, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return ApprovalRequestRecord{}, mapDBError(err)
	}

	hydrated, err := r.queries.GetApprovalRequest(ctx, sqlcdb.GetApprovalRequestParams{
		TeamID: parsedTeamID,
		ID:     parsedID,
	})
	if err != nil {
		return ApprovalRequestRecord{}, mapDBError(err)
	}
	return fromGetApprovalRequestRow(hydrated), nil
}

// ClaimApprovalRequestForExecution atomically claims an approved, non-expired ticket for single-use execution.
func (r *PostgresRepository) ClaimApprovalRequestForExecution(ctx context.Context, params ClaimApprovalRequestParams) (ApprovalRequestRecord, error) {
	if r.pool == nil {
		return ApprovalRequestRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return ApprovalRequestRecord{}, ErrNotFound
	}
	parsedID, err := parseUUID(params.ApprovalID)
	if err != nil {
		return ApprovalRequestRecord{}, ErrNotFound
	}
	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return ApprovalRequestRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	existing, err := qtx.GetApprovalRequestForUpdate(ctx, sqlcdb.GetApprovalRequestForUpdateParams{
		TeamID: parsedTeamID,
		ID:     parsedID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ApprovalRequestRecord{}, ErrNotFound
		}
		return ApprovalRequestRecord{}, mapDBError(err)
	}

	if existing.Status == "expired" {
		return ApprovalRequestRecord{}, ErrApprovalExpired
	}
	if existing.Status != "approved" {
		return ApprovalRequestRecord{}, ErrConflict
	}
	if !existing.ExpiresAt.Time.After(now.UTC()) {
		if _, expErr := qtx.MarkApprovalRequestExpiredByID(ctx, sqlcdb.MarkApprovalRequestExpiredByIDParams{
			TeamID: parsedTeamID,
			ID:     parsedID,
		}); expErr != nil {
			return ApprovalRequestRecord{}, mapDBError(expErr)
		}
		if commitErr := tx.Commit(ctx); commitErr != nil {
			return ApprovalRequestRecord{}, mapDBError(commitErr)
		}
		return ApprovalRequestRecord{}, ErrApprovalExpired
	}

	if _, err := qtx.ClaimApprovalRequestForExecution(ctx, sqlcdb.ClaimApprovalRequestForExecutionParams{
		TeamID:     parsedTeamID,
		ID:         parsedID,
		ExecutedAt: pgtype.Timestamptz{Time: now.UTC(), Valid: true},
	}); err != nil {
		return ApprovalRequestRecord{}, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return ApprovalRequestRecord{}, mapDBError(err)
	}

	hydrated, err := r.queries.GetApprovalRequest(ctx, sqlcdb.GetApprovalRequestParams{
		TeamID: parsedTeamID,
		ID:     parsedID,
	})
	if err != nil {
		return ApprovalRequestRecord{}, mapDBError(err)
	}
	return fromGetApprovalRequestRow(hydrated), nil
}

// CompleteApprovalRequestExecution persists the execution status and sanitized result metadata.
func (r *PostgresRepository) CompleteApprovalRequestExecution(ctx context.Context, params CompleteApprovalRequestExecutionParams) (ApprovalRequestRecord, error) {
	if r.queries == nil {
		return ApprovalRequestRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return ApprovalRequestRecord{}, ErrNotFound
	}
	parsedID, err := parseUUID(params.ApprovalID)
	if err != nil {
		return ApprovalRequestRecord{}, ErrNotFound
	}
	resultJSON := strings.TrimSpace(params.ExecutionResultJSON)
	if resultJSON == "" {
		resultJSON = "{}"
	}
	if _, err := r.queries.CompleteApprovalRequestExecution(ctx, sqlcdb.CompleteApprovalRequestExecutionParams{
		TeamID:              parsedTeamID,
		ID:                  parsedID,
		ExecutionStatus:     params.ExecutionStatus,
		ExecutionResultJson: resultJSON,
	}); err != nil {
		return ApprovalRequestRecord{}, mapDBError(err)
	}
	hydrated, err := r.queries.GetApprovalRequest(ctx, sqlcdb.GetApprovalRequestParams{
		TeamID: parsedTeamID,
		ID:     parsedID,
	})
	if err != nil {
		return ApprovalRequestRecord{}, mapDBError(err)
	}
	return fromGetApprovalRequestRow(hydrated), nil
}
