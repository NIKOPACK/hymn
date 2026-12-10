package store

import (
	"context"
	"encoding/json"
	"errors"
	"path"
	"strings"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/budget"
	"github.com/hymn-dev/hymn/apps/server/internal/store/sqlcdb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func normalizeResourceSlug(name string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
		} else if (r == '-' || r == '_' || r == ' ' || r == '.') && b.Len() > 0 && !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
		if b.Len() >= 48 {
			break
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		return "resource"
	}
	return slug
}

func defaultResourceParentPath(kind string) string {
	if kind == "http_api" {
		return "/team/resources/api-gateway"
	}
	return "/team/resources/staging"
}

func normalizePolicyJSON(raw string) ([]byte, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return []byte("{}"), nil
	}
	if !json.Valid([]byte(trimmed)) {
		return nil, ErrInvalidInput
	}
	return []byte(trimmed), nil
}

func toManagedResourceRecord(row sqlcdb.HymnManagedResource, nodePath string) ManagedResourceRecord {
	policy := string(row.PolicyJson)
	if strings.TrimSpace(policy) == "" {
		policy = "{}"
	}
	return ManagedResourceRecord{
		ID:                 formatUUID(row.ID),
		TeamID:             formatUUID(row.TeamID),
		PermissionNodeID:   formatUUID(row.PermissionNodeID),
		PermissionNodePath: nodePath,
		Name:               row.Name,
		Kind:               row.Kind,
		TargetHost:         row.TargetHost,
		TargetPort:         row.TargetPort,
		TargetUser:         row.TargetUser,
		TargetDatabase:     row.TargetDatabase,
		BaseURL:            row.BaseUrl,
		EncryptedSecret:    row.EncryptedSecret,
		HostKeyFingerprint: row.HostKeyFingerprint,
		PolicyJSON:         policy,
		CreatedByMemberID:  formatUUID(row.CreatedByMemberID),
		CreatedAt:          row.CreatedAt.Time,
		UpdatedAt:          row.UpdatedAt.Time,
	}
}

func toProxyAuditLogRecord(row sqlcdb.HymnProxyAuditLog) ProxyAuditLogRecord {
	return ProxyAuditLogRecord{
		ID:                 formatUUID(row.ID),
		TeamID:             formatUUID(row.TeamID),
		ResourceID:         formatUUID(row.ResourceID),
		MemberID:           formatUUID(row.MemberID),
		Kind:               row.Kind,
		Action:             row.Action,
		RequestSummary:     row.RequestSummary,
		Decision:           row.Decision,
		RewrittenSummary:   row.RewrittenSummary,
		ErrorMessage:       row.ErrorMessage,
		DurationMS:         row.DurationMs,
		CreatedAt:          row.CreatedAt.Time,
		PermissionNodePath: row.PermissionNodePath,
	}
}

func toLocalLLMProviderRecord(row sqlcdb.HymnLocalLlmProvider) LocalLLMProviderRecord {
	models := make([]string, len(row.ModelIds))
	copy(models, row.ModelIds)
	var checkedAt *time.Time
	if row.LastCheckedAt.Valid {
		t := row.LastCheckedAt.Time
		checkedAt = &t
	}
	return LocalLLMProviderRecord{
		ID:                formatUUID(row.ID),
		TeamID:            formatUUID(row.TeamID),
		Name:              row.Name,
		ProviderType:      row.ProviderType,
		BaseURL:           row.BaseUrl,
		ModelIDs:          models,
		EncryptedAPIKey:   row.EncryptedApiKey,
		AirGappedFallback: row.AirGappedFallback,
		Enabled:           row.Enabled,
		LastHealthStatus:  row.LastHealthStatus,
		LastCheckedAt:     checkedAt,
		CreatedAt:         row.CreatedAt.Time,
		UpdatedAt:         row.UpdatedAt.Time,
	}
}

// ListManagedResources returns all managed resources for a team ordered by creation time.
func (r *PostgresRepository) ListManagedResources(ctx context.Context, teamID string) ([]ManagedResourceRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return nil, ErrNotFound
	}
	rows, err := r.queries.ListManagedResources(ctx, parsedTeamID)
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]ManagedResourceRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toManagedResourceRecord(sqlcdb.HymnManagedResource{
			ID:                 row.ID,
			TeamID:             row.TeamID,
			PermissionNodeID:   row.PermissionNodeID,
			Name:               row.Name,
			Kind:               row.Kind,
			TargetHost:         row.TargetHost,
			TargetPort:         row.TargetPort,
			TargetUser:         row.TargetUser,
			TargetDatabase:     row.TargetDatabase,
			BaseUrl:            row.BaseUrl,
			EncryptedSecret:    row.EncryptedSecret,
			HostKeyFingerprint: row.HostKeyFingerprint,
			PolicyJson:         row.PolicyJson,
			CreatedByMemberID:  row.CreatedByMemberID,
			CreatedAt:          row.CreatedAt,
			UpdatedAt:          row.UpdatedAt,
		}, row.PermissionNodePath))
	}
	return out, nil
}

// GetManagedResource returns a single managed resource by team and resource ID.
func (r *PostgresRepository) GetManagedResource(ctx context.Context, teamID, resourceID string) (ManagedResourceRecord, error) {
	if r.queries == nil {
		return ManagedResourceRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return ManagedResourceRecord{}, ErrNotFound
	}
	parsedResourceID, err := parseUUID(resourceID)
	if err != nil {
		return ManagedResourceRecord{}, ErrNotFound
	}
	row, err := r.queries.GetManagedResource(ctx, sqlcdb.GetManagedResourceParams{
		TeamID: parsedTeamID,
		ID:     parsedResourceID,
	})
	if err != nil {
		return ManagedResourceRecord{}, mapDBError(err)
	}
	return toManagedResourceRecord(sqlcdb.HymnManagedResource{
		ID:                 row.ID,
		TeamID:             row.TeamID,
		PermissionNodeID:   row.PermissionNodeID,
		Name:               row.Name,
		Kind:               row.Kind,
		TargetHost:         row.TargetHost,
		TargetPort:         row.TargetPort,
		TargetUser:         row.TargetUser,
		TargetDatabase:     row.TargetDatabase,
		BaseUrl:            row.BaseUrl,
		EncryptedSecret:    row.EncryptedSecret,
		HostKeyFingerprint: row.HostKeyFingerprint,
		PolicyJson:         row.PolicyJson,
		CreatedByMemberID:  row.CreatedByMemberID,
		CreatedAt:          row.CreatedAt,
		UpdatedAt:          row.UpdatedAt,
	}, row.PermissionNodePath), nil
}

// CreateManagedResource creates a managed resource and its linked permission node under /team/resources.
func (r *PostgresRepository) CreateManagedResource(ctx context.Context, params CreateManagedResourceParams) (ManagedResourceRecord, error) {
	if r.pool == nil {
		return ManagedResourceRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return ManagedResourceRecord{}, ErrNotFound
	}
	name := strings.TrimSpace(params.Name)
	if name == "" || len(name) > 80 {
		return ManagedResourceRecord{}, ErrInvalidInput
	}
	switch params.Kind {
	case "ssh", "sql", "container", "http_api":
	default:
		return ManagedResourceRecord{}, ErrInvalidInput
	}
	policyBytes, err := normalizePolicyJSON(params.PolicyJSON)
	if err != nil {
		return ManagedResourceRecord{}, err
	}

	parentPath := strings.TrimSpace(params.ParentNodePath)
	if parentPath == "" {
		parentPath = defaultResourceParentPath(params.Kind)
	}
	parentPath = path.Clean(parentPath)
	if parentPath != "/team/resources" && !strings.HasPrefix(parentPath, "/team/resources/") {
		return ManagedResourceRecord{}, ErrInvalidInput
	}
	nodePath := parentPath + "/" + normalizeResourceSlug(name)
	if _, err := ValidateResourceNodePath(nodePath); err != nil {
		return ManagedResourceRecord{}, ErrInvalidInput
	}

	var createdByMemberID pgtype.UUID
	if params.CreatedByMemberID != "" {
		parsedMemberID, err := parseUUID(params.CreatedByMemberID)
		if err != nil {
			return ManagedResourceRecord{}, ErrInvalidInput
		}
		createdByMemberID = parsedMemberID
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return ManagedResourceRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	if _, err := seedCanonicalPermissionNodesTx(ctx, qtx, parsedTeamID); err != nil {
		return ManagedResourceRecord{}, err
	}

	parentNode, err := qtx.GetPermissionNodeByPath(ctx, sqlcdb.GetPermissionNodeByPathParams{
		TeamID: parsedTeamID,
		Path:   parentPath,
	})
	if err != nil {
		return ManagedResourceRecord{}, mapDBError(err)
	}

	nodeRow, err := qtx.CreatePermissionNode(ctx, sqlcdb.CreatePermissionNodeParams{
		TeamID:   parsedTeamID,
		ParentID: parentNode.ID,
		Path:     nodePath,
		Name:     name,
		NodeKind: "resource",
		IsSystem: false,
	})
	if err != nil {
		return ManagedResourceRecord{}, mapDBError(err)
	}

	resRow, err := qtx.CreateManagedResource(ctx, sqlcdb.CreateManagedResourceParams{
		TeamID:             parsedTeamID,
		PermissionNodeID:   nodeRow.ID,
		Name:               name,
		Kind:               params.Kind,
		TargetHost:         strings.TrimSpace(params.TargetHost),
		TargetPort:         params.TargetPort,
		TargetUser:         strings.TrimSpace(params.TargetUser),
		TargetDatabase:     strings.TrimSpace(params.TargetDatabase),
		BaseUrl:            strings.TrimSpace(params.BaseURL),
		EncryptedSecret:    params.EncryptedSecret,
		HostKeyFingerprint: strings.TrimSpace(params.HostKeyFingerprint),
		PolicyJson:         policyBytes,
		CreatedByMemberID:  createdByMemberID,
	})
	if err != nil {
		return ManagedResourceRecord{}, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return ManagedResourceRecord{}, mapDBError(err)
	}

	return toManagedResourceRecord(resRow, nodeRow.Path), nil
}

// UpdateManagedResource updates an existing managed resource while optionally replacing its sealed secret.
func (r *PostgresRepository) UpdateManagedResource(ctx context.Context, params UpdateManagedResourceParams) (ManagedResourceRecord, error) {
	if r.pool == nil {
		return ManagedResourceRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return ManagedResourceRecord{}, ErrNotFound
	}
	parsedResourceID, err := parseUUID(params.ResourceID)
	if err != nil {
		return ManagedResourceRecord{}, ErrNotFound
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return ManagedResourceRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	existing, err := qtx.GetManagedResourceForUpdate(ctx, sqlcdb.GetManagedResourceForUpdateParams{
		TeamID: parsedTeamID,
		ID:     parsedResourceID,
	})
	if err != nil {
		return ManagedResourceRecord{}, mapDBError(err)
	}

	name := existing.Name
	if strings.TrimSpace(params.Name) != "" {
		name = strings.TrimSpace(params.Name)
		if len(name) > 80 {
			return ManagedResourceRecord{}, ErrInvalidInput
		}
	}

	encryptedSecret := existing.EncryptedSecret
	if params.ReplaceSecret {
		encryptedSecret = params.EncryptedSecret
	}

	policyBytes := existing.PolicyJson
	if strings.TrimSpace(params.PolicyJSON) != "" {
		normalized, normErr := normalizePolicyJSON(params.PolicyJSON)
		if normErr != nil {
			return ManagedResourceRecord{}, normErr
		}
		policyBytes = normalized
	}

	updated, err := qtx.UpdateManagedResource(ctx, sqlcdb.UpdateManagedResourceParams{
		TeamID:             parsedTeamID,
		ID:                 parsedResourceID,
		Name:               name,
		TargetHost:         strings.TrimSpace(params.TargetHost),
		TargetPort:         params.TargetPort,
		TargetUser:         strings.TrimSpace(params.TargetUser),
		TargetDatabase:     strings.TrimSpace(params.TargetDatabase),
		BaseUrl:            strings.TrimSpace(params.BaseURL),
		EncryptedSecret:    encryptedSecret,
		HostKeyFingerprint: strings.TrimSpace(params.HostKeyFingerprint),
		PolicyJson:         policyBytes,
	})
	if err != nil {
		return ManagedResourceRecord{}, mapDBError(err)
	}

	nodePath := ""
	if updated.PermissionNodeID.Valid {
		if nodeRow, nodeErr := qtx.GetPermissionNode(ctx, sqlcdb.GetPermissionNodeParams{
			TeamID: parsedTeamID,
			ID:     updated.PermissionNodeID,
		}); nodeErr == nil {
			nodePath = nodeRow.Path
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return ManagedResourceRecord{}, mapDBError(err)
	}

	return toManagedResourceRecord(updated, nodePath), nil
}

// DeleteManagedResource deletes a managed resource and its linked non-system permission node.
func (r *PostgresRepository) DeleteManagedResource(ctx context.Context, teamID, resourceID string) error {
	if r.pool == nil {
		return ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return ErrNotFound
	}
	parsedResourceID, err := parseUUID(resourceID)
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

	existing, err := qtx.GetManagedResourceForUpdate(ctx, sqlcdb.GetManagedResourceForUpdateParams{
		TeamID: parsedTeamID,
		ID:     parsedResourceID,
	})
	if err != nil {
		return mapDBError(err)
	}

	affected, err := qtx.DeleteManagedResource(ctx, sqlcdb.DeleteManagedResourceParams{
		TeamID: parsedTeamID,
		ID:     parsedResourceID,
	})
	if err != nil {
		return mapDBError(err)
	}
	if affected == 0 {
		return ErrNotFound
	}

	if existing.PermissionNodeID.Valid {
		if _, err := qtx.DeletePermissionNode(ctx, sqlcdb.DeletePermissionNodeParams{
			TeamID: parsedTeamID,
			ID:     existing.PermissionNodeID,
		}); err != nil {
			return mapDBError(err)
		}
	}

	return tx.Commit(ctx)
}

// InsertProxyAuditLog records a proxy execution or policy denial audit entry.
func (r *PostgresRepository) InsertProxyAuditLog(ctx context.Context, params CreateProxyAuditLogParams) (ProxyAuditLogRecord, error) {
	if r.queries == nil {
		return ProxyAuditLogRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return ProxyAuditLogRecord{}, ErrNotFound
	}

	var parsedResourceID pgtype.UUID
	if params.ResourceID != "" {
		pid, err := parseUUID(params.ResourceID)
		if err != nil {
			return ProxyAuditLogRecord{}, ErrInvalidInput
		}
		parsedResourceID = pid
	}

	var parsedMemberID pgtype.UUID
	if params.MemberID != "" {
		mid, err := parseUUID(params.MemberID)
		if err != nil {
			return ProxyAuditLogRecord{}, ErrInvalidInput
		}
		parsedMemberID = mid
	}

	row, err := r.queries.InsertProxyAuditLog(ctx, sqlcdb.InsertProxyAuditLogParams{
		TeamID:             parsedTeamID,
		ResourceID:         parsedResourceID,
		MemberID:           parsedMemberID,
		Kind:               params.Kind,
		Action:             params.Action,
		RequestSummary:     params.RequestSummary,
		Decision:           params.Decision,
		RewrittenSummary:   params.RewrittenSummary,
		ErrorMessage:       params.ErrorMessage,
		DurationMs:         params.DurationMS,
		PermissionNodePath: strings.TrimSpace(params.PermissionNodePath),
	})
	if err != nil {
		return ProxyAuditLogRecord{}, mapDBError(err)
	}
	return toProxyAuditLogRecord(row), nil
}

// ListProxyAuditLogs lists recent proxy audit logs for a team with optional kind/resource filtering.
func (r *PostgresRepository) ListProxyAuditLogs(ctx context.Context, params ListProxyAuditLogsParams) ([]ProxyAuditLogRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return nil, ErrNotFound
	}
	limit := params.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}

	var kindFilter pgtype.Text
	if strings.TrimSpace(params.Kind) != "" {
		kindFilter = pgtype.Text{String: strings.TrimSpace(params.Kind), Valid: true}
	}
	var resourceFilter pgtype.UUID
	if strings.TrimSpace(params.ResourceID) != "" {
		pid, err := parseUUID(params.ResourceID)
		if err != nil {
			return nil, ErrInvalidInput
		}
		resourceFilter = pid
	}

	rows, err := r.queries.ListProxyAuditLogs(ctx, sqlcdb.ListProxyAuditLogsParams{
		TeamID:     parsedTeamID,
		Limit:      limit,
		Kind:       kindFilter,
		ResourceID: resourceFilter,
	})
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]ProxyAuditLogRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toProxyAuditLogRecord(row))
	}
	return out, nil
}

// InsertModelUsage appends a model usage entry to the team's usage ledger.
func (r *PostgresRepository) InsertModelUsage(ctx context.Context, params CreateModelUsageParams) (ModelUsageRecord, error) {
	if r.queries == nil {
		return ModelUsageRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return ModelUsageRecord{}, ErrNotFound
	}
	var parsedMemberID pgtype.UUID
	if params.MemberID != "" {
		mid, err := parseUUID(params.MemberID)
		if err != nil {
			return ModelUsageRecord{}, ErrInvalidInput
		}
		parsedMemberID = mid
	}
	row, err := r.queries.InsertModelUsageLedger(ctx, sqlcdb.InsertModelUsageLedgerParams{
		TeamID:       parsedTeamID,
		MemberID:     parsedMemberID,
		ModelName:    strings.TrimSpace(params.ModelName),
		ProviderKind: params.ProviderKind,
		InputTokens:  params.InputTokens,
		OutputTokens: params.OutputTokens,
		CostCents:    params.CostCents,
	})
	if err != nil {
		return ModelUsageRecord{}, mapDBError(err)
	}
	return ModelUsageRecord{
		ID:           formatUUID(row.ID),
		TeamID:       formatUUID(row.TeamID),
		MemberID:     formatUUID(row.MemberID),
		ModelName:    row.ModelName,
		ProviderKind: row.ProviderKind,
		InputTokens:  row.InputTokens,
		OutputTokens: row.OutputTokens,
		CostCents:    row.CostCents,
		CreatedAt:    row.CreatedAt.Time,
	}, nil
}

// GetModelBudgetSummary computes monthly cost cents and recent 60s request count for a team.
func (r *PostgresRepository) GetModelBudgetSummary(ctx context.Context, teamID string, monthStart, rpmWindowStart time.Time) (ModelBudgetSummary, error) {
	if r.queries == nil {
		return ModelBudgetSummary{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return ModelBudgetSummary{}, ErrNotFound
	}
	usedCents, err := r.queries.SumTeamMonthlyModelCost(ctx, sqlcdb.SumTeamMonthlyModelCostParams{
		TeamID:    parsedTeamID,
		CreatedAt: pgtype.Timestamptz{Time: monthStart.UTC(), Valid: true},
	})
	if err != nil {
		return ModelBudgetSummary{}, mapDBError(err)
	}
	currentRPM, err := r.queries.CountTeamRecentModelRequests(ctx, sqlcdb.CountTeamRecentModelRequestsParams{
		TeamID:    parsedTeamID,
		CreatedAt: pgtype.Timestamptz{Time: rpmWindowStart.UTC(), Valid: true},
	})
	if err != nil {
		return ModelBudgetSummary{}, mapDBError(err)
	}
	return ModelBudgetSummary{
		UsedCents:  usedCents,
		CurrentRPM: currentRPM,
	}, nil
}

// RecordTeamModelUsageAtomic serializes team model quota checks and ledger insertion inside a single transaction.
func (r *PostgresRepository) RecordTeamModelUsageAtomic(ctx context.Context, params RecordModelUsageAtomicParams) (RecordModelUsageAtomicResult, error) {
	if r.pool == nil {
		return RecordModelUsageAtomicResult{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return RecordModelUsageAtomicResult{}, ErrNotFound
	}
	var parsedMemberID pgtype.UUID
	if params.MemberID != "" {
		mid, err := parseUUID(params.MemberID)
		if err != nil {
			return RecordModelUsageAtomicResult{}, ErrInvalidInput
		}
		parsedMemberID = mid
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return RecordModelUsageAtomicResult{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	if _, err := qtx.LockTeamSpaceForUpdate(ctx, parsedTeamID); err != nil {
		return RecordModelUsageAtomicResult{}, mapDBError(err)
	}

	var monthlyBudgetCents, rpmLimit int32
	cfgRow, cfgErr := qtx.GetTeamModelConfig(ctx, parsedTeamID)
	if cfgErr == nil {
		monthlyBudgetCents = cfgRow.MonthlyBudgetCents
		rpmLimit = cfgRow.RpmLimit
	} else if !errors.Is(cfgErr, pgx.ErrNoRows) {
		return RecordModelUsageAtomicResult{}, mapDBError(cfgErr)
	}

	usedCents, err := qtx.SumTeamMonthlyModelCost(ctx, sqlcdb.SumTeamMonthlyModelCostParams{
		TeamID:    parsedTeamID,
		CreatedAt: pgtype.Timestamptz{Time: params.MonthStart.UTC(), Valid: true},
	})
	if err != nil {
		return RecordModelUsageAtomicResult{}, mapDBError(err)
	}
	currentRPM, err := qtx.CountTeamRecentModelRequests(ctx, sqlcdb.CountTeamRecentModelRequestsParams{
		TeamID:    parsedTeamID,
		CreatedAt: pgtype.Timestamptz{Time: params.RPMWindowStart.UTC(), Valid: true},
	})
	if err != nil {
		return RecordModelUsageAtomicResult{}, mapDBError(err)
	}

	if checkErr := budget.CheckBeforeRecord(usedCents, params.CostCents, monthlyBudgetCents, currentRPM, rpmLimit); errors.Is(checkErr, budget.ErrBudgetExceeded) {
		return RecordModelUsageAtomicResult{
			Exceeded:           true,
			UsedCents:          usedCents,
			MonthlyBudgetCents: monthlyBudgetCents,
			CurrentRPM:         currentRPM,
			RPMLimit:           rpmLimit,
		}, nil
	}

	row, err := qtx.InsertModelUsageLedger(ctx, sqlcdb.InsertModelUsageLedgerParams{
		TeamID:       parsedTeamID,
		MemberID:     parsedMemberID,
		ModelName:    strings.TrimSpace(params.ModelName),
		ProviderKind: params.ProviderKind,
		InputTokens:  params.InputTokens,
		OutputTokens: params.OutputTokens,
		CostCents:    params.CostCents,
	})
	if err != nil {
		return RecordModelUsageAtomicResult{}, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return RecordModelUsageAtomicResult{}, mapDBError(err)
	}

	return RecordModelUsageAtomicResult{
		Record: ModelUsageRecord{
			ID:           formatUUID(row.ID),
			TeamID:       formatUUID(row.TeamID),
			MemberID:     formatUUID(row.MemberID),
			ModelName:    row.ModelName,
			ProviderKind: row.ProviderKind,
			InputTokens:  row.InputTokens,
			OutputTokens: row.OutputTokens,
			CostCents:    row.CostCents,
			CreatedAt:    row.CreatedAt.Time,
		},
		Exceeded:           false,
		UsedCents:          usedCents + int64(row.CostCents),
		MonthlyBudgetCents: monthlyBudgetCents,
		CurrentRPM:         currentRPM + 1,
		RPMLimit:           rpmLimit,
	}, nil
}

// ListLocalLLMProviders lists local/LAN LLM endpoints configured for a team.
func (r *PostgresRepository) ListLocalLLMProviders(ctx context.Context, teamID string) ([]LocalLLMProviderRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return nil, ErrNotFound
	}
	rows, err := r.queries.ListLocalLLMProviders(ctx, parsedTeamID)
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]LocalLLMProviderRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toLocalLLMProviderRecord(row))
	}
	return out, nil
}

// GetLocalLLMProvider returns a single local LLM provider by ID.
func (r *PostgresRepository) GetLocalLLMProvider(ctx context.Context, teamID, providerID string) (LocalLLMProviderRecord, error) {
	if r.queries == nil {
		return LocalLLMProviderRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return LocalLLMProviderRecord{}, ErrNotFound
	}
	parsedProviderID, err := parseUUID(providerID)
	if err != nil {
		return LocalLLMProviderRecord{}, ErrNotFound
	}
	row, err := r.queries.GetLocalLLMProvider(ctx, sqlcdb.GetLocalLLMProviderParams{
		TeamID: parsedTeamID,
		ID:     parsedProviderID,
	})
	if err != nil {
		return LocalLLMProviderRecord{}, mapDBError(err)
	}
	return toLocalLLMProviderRecord(row), nil
}

// CreateLocalLLMProvider registers a local/LAN LLM endpoint for a team.
func (r *PostgresRepository) CreateLocalLLMProvider(ctx context.Context, params CreateLocalLLMProviderParams) (LocalLLMProviderRecord, error) {
	if r.queries == nil {
		return LocalLLMProviderRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return LocalLLMProviderRecord{}, ErrNotFound
	}
	name := strings.TrimSpace(params.Name)
	if name == "" || len(name) > 80 {
		return LocalLLMProviderRecord{}, ErrInvalidInput
	}
	models := params.ModelIDs
	if models == nil {
		models = []string{}
	}
	row, err := r.queries.CreateLocalLLMProvider(ctx, sqlcdb.CreateLocalLLMProviderParams{
		TeamID:            parsedTeamID,
		Name:              name,
		ProviderType:      params.ProviderType,
		BaseUrl:           strings.TrimSpace(params.BaseURL),
		ModelIds:          models,
		EncryptedApiKey:   params.EncryptedAPIKey,
		AirGappedFallback: params.AirGappedFallback,
		Enabled:           params.Enabled,
	})
	if err != nil {
		return LocalLLMProviderRecord{}, mapDBError(err)
	}
	return toLocalLLMProviderRecord(row), nil
}

// UpdateLocalLLMProvider updates a local LLM provider configuration.
func (r *PostgresRepository) UpdateLocalLLMProvider(ctx context.Context, params UpdateLocalLLMProviderParams) (LocalLLMProviderRecord, error) {
	if r.pool == nil {
		return LocalLLMProviderRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return LocalLLMProviderRecord{}, ErrNotFound
	}
	parsedProviderID, err := parseUUID(params.ProviderID)
	if err != nil {
		return LocalLLMProviderRecord{}, ErrNotFound
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return LocalLLMProviderRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	existing, err := qtx.GetLocalLLMProviderForUpdate(ctx, sqlcdb.GetLocalLLMProviderForUpdateParams{
		TeamID: parsedTeamID,
		ID:     parsedProviderID,
	})
	if err != nil {
		return LocalLLMProviderRecord{}, mapDBError(err)
	}

	name := existing.Name
	if strings.TrimSpace(params.Name) != "" {
		name = strings.TrimSpace(params.Name)
		if len(name) > 80 {
			return LocalLLMProviderRecord{}, ErrInvalidInput
		}
	}
	providerType := existing.ProviderType
	if params.ProviderType != "" {
		providerType = params.ProviderType
	}
	baseURL := existing.BaseUrl
	if strings.TrimSpace(params.BaseURL) != "" {
		baseURL = strings.TrimSpace(params.BaseURL)
	}
	models := existing.ModelIds
	if params.ModelIDs != nil {
		models = params.ModelIDs
	}
	if models == nil {
		models = []string{}
	}
	apiKey := existing.EncryptedApiKey
	if params.ReplaceAPIKey {
		apiKey = params.EncryptedAPIKey
	}

	updated, err := qtx.UpdateLocalLLMProvider(ctx, sqlcdb.UpdateLocalLLMProviderParams{
		TeamID:            parsedTeamID,
		ID:                parsedProviderID,
		Name:              name,
		ProviderType:      providerType,
		BaseUrl:           baseURL,
		ModelIds:          models,
		EncryptedApiKey:   apiKey,
		AirGappedFallback: params.AirGappedFallback,
		Enabled:           params.Enabled,
	})
	if err != nil {
		return LocalLLMProviderRecord{}, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return LocalLLMProviderRecord{}, mapDBError(err)
	}
	return toLocalLLMProviderRecord(updated), nil
}

// UpdateLocalLLMProviderHealth persists the latest health probe status and discovered model IDs.
func (r *PostgresRepository) UpdateLocalLLMProviderHealth(ctx context.Context, params UpdateLocalLLMProviderHealthParams) (LocalLLMProviderRecord, error) {
	if r.queries == nil {
		return LocalLLMProviderRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return LocalLLMProviderRecord{}, ErrNotFound
	}
	parsedProviderID, err := parseUUID(params.ProviderID)
	if err != nil {
		return LocalLLMProviderRecord{}, ErrNotFound
	}
	models := params.ModelIDs
	if models == nil {
		models = []string{}
	}
	row, err := r.queries.UpdateLocalLLMProviderHealth(ctx, sqlcdb.UpdateLocalLLMProviderHealthParams{
		TeamID:           parsedTeamID,
		ID:               parsedProviderID,
		LastHealthStatus: params.LastHealthStatus,
		ModelIds:         models,
	})
	if err != nil {
		return LocalLLMProviderRecord{}, mapDBError(err)
	}
	return toLocalLLMProviderRecord(row), nil
}

// DeleteLocalLLMProvider removes a local LLM provider configuration.
func (r *PostgresRepository) DeleteLocalLLMProvider(ctx context.Context, teamID, providerID string) error {
	if r.queries == nil {
		return ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return ErrNotFound
	}
	parsedProviderID, err := parseUUID(providerID)
	if err != nil {
		return ErrNotFound
	}
	affected, err := r.queries.DeleteLocalLLMProvider(ctx, sqlcdb.DeleteLocalLLMProviderParams{
		TeamID: parsedTeamID,
		ID:     parsedProviderID,
	})
	if err != nil {
		return mapDBError(err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}
