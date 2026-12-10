package store

import (
	"context"
	"strings"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/store/sqlcdb"
	"github.com/jackc/pgx/v5/pgtype"
)

func toSkillshareConfigRecord(row sqlcdb.HymnSkillshareConfig) SkillshareConfigRecord {
	var syncedAt *time.Time
	if row.LastSyncedAt.Valid {
		t := row.LastSyncedAt.Time
		syncedAt = &t
	}
	manifest := row.ManifestJson
	if len(manifest) == 0 {
		manifest = []byte("{}")
	}
	findings := strings.TrimSpace(row.LastAuditFindingsJson)
	if findings == "" {
		findings = "[]"
	}
	targets := row.Targets
	if targets == nil {
		targets = []string{}
	}
	return SkillshareConfigRecord{
		ID:                    formatUUID(row.ID),
		TeamID:                formatUUID(row.TeamID),
		RepoID:                formatUUID(row.RepoID),
		SourceDir:             row.SourceDir,
		Targets:               targets,
		RulesReadonlyLocked:   row.RulesReadonlyLocked,
		ManifestJSON:          manifest,
		LastAuditStatus:       row.LastAuditStatus,
		LastAuditFindingsJSON: findings,
		LastSyncedCommitSHA:   row.LastSyncedCommitSha,
		LastSyncedAt:          syncedAt,
		UpdatedByMemberID:     formatUUID(row.UpdatedByMemberID),
		CreatedAt:             row.CreatedAt.Time,
		UpdatedAt:             row.UpdatedAt.Time,
	}
}

func toSkillshareAuditRunRecord(row sqlcdb.HymnSkillshareAuditRun) SkillshareAuditRunRecord {
	findings := strings.TrimSpace(row.FindingsJson)
	if findings == "" {
		findings = "[]"
	}
	return SkillshareAuditRunRecord{
		ID:                formatUUID(row.ID),
		TeamID:            formatUUID(row.TeamID),
		SourceLabel:       row.SourceLabel,
		Status:            row.Status,
		FindingsJSON:      findings,
		BlockedCount:      row.BlockedCount,
		WarningCount:      row.WarningCount,
		ScannedByMemberID: formatUUID(row.ScannedByMemberID),
		CreatedAt:         row.CreatedAt.Time,
	}
}

func toContextFreshnessDocRecord(row sqlcdb.HymnContextFreshnessDoc) ContextFreshnessDocRecord {
	watched := strings.TrimSpace(row.WatchedSymbolsJson)
	if watched == "" {
		watched = "[]"
	}
	drift := strings.TrimSpace(row.DriftReasonsJson)
	if drift == "" {
		drift = "[]"
	}
	return ContextFreshnessDocRecord{
		ID:                  formatUUID(row.ID),
		TeamID:              formatUUID(row.TeamID),
		RepoID:              formatUUID(row.RepoID),
		DocPath:             row.DocPath,
		DocKind:             row.DocKind,
		VerifiedAtCommitSHA: row.VerifiedAtCommitSha,
		LatestCommitSHA:     row.LatestCommitSha,
		Status:              row.Status,
		LineCount:           row.LineCount,
		LineBudget:          row.LineBudget,
		WatchedSymbolsJSON:  watched,
		DriftReasonsJSON:    drift,
		SyncBranchName:      row.SyncBranchName,
		LastCheckedAt:       row.LastCheckedAt.Time,
		CreatedAt:           row.CreatedAt.Time,
		UpdatedAt:           row.UpdatedAt.Time,
	}
}

func toRuleLintDistillationRecord(row sqlcdb.HymnRuleLintDistillation) RuleLintDistillationRecord {
	return RuleLintDistillationRecord{
		ID:                   formatUUID(row.ID),
		TeamID:               formatUUID(row.TeamID),
		DocID:                formatUUID(row.DocID),
		RuleText:             row.RuleText,
		ViolationCount:       row.ViolationCount,
		TargetLinter:         row.TargetLinter,
		GeneratedLintSnippet: row.GeneratedLintSnippet,
		PromptLinesSaved:     row.PromptLinesSaved,
		Status:               row.Status,
		CreatedByMemberID:    formatUUID(row.CreatedByMemberID),
		CreatedAt:            row.CreatedAt.Time,
		UpdatedAt:            row.UpdatedAt.Time,
	}
}

// GetSkillshareConfig returns the team's persisted skillshare configuration.
func (r *PostgresRepository) GetSkillshareConfig(ctx context.Context, teamID string) (SkillshareConfigRecord, error) {
	if r.queries == nil {
		return SkillshareConfigRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return SkillshareConfigRecord{}, ErrNotFound
	}
	row, err := r.queries.GetSkillshareConfig(ctx, parsedTeamID)
	if err != nil {
		return SkillshareConfigRecord{}, mapDBError(err)
	}
	return toSkillshareConfigRecord(row), nil
}

// UpsertSkillshareConfig creates or updates a team's skillshare configuration.
func (r *PostgresRepository) UpsertSkillshareConfig(ctx context.Context, params UpsertSkillshareConfigParams) (SkillshareConfigRecord, error) {
	if r.queries == nil {
		return SkillshareConfigRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return SkillshareConfigRecord{}, ErrNotFound
	}
	var parsedRepoID pgtype.UUID
	if strings.TrimSpace(params.RepoID) != "" {
		pid, rErr := parseUUID(params.RepoID)
		if rErr != nil {
			return SkillshareConfigRecord{}, ErrInvalidInput
		}
		parsedRepoID = pid
	}
	var parsedMemberID pgtype.UUID
	if strings.TrimSpace(params.UpdatedByMemberID) != "" {
		mid, mErr := parseUUID(params.UpdatedByMemberID)
		if mErr != nil {
			return SkillshareConfigRecord{}, ErrInvalidInput
		}
		parsedMemberID = mid
	}
	manifest := params.ManifestJSON
	if len(manifest) == 0 {
		manifest = []byte("{}")
	}
	findings := strings.TrimSpace(params.LastAuditFindingsJSON)
	if findings == "" {
		findings = "[]"
	}
	targets := params.Targets
	if len(targets) == 0 {
		targets = []string{"claude_code", "codex", "local_ide"}
	}
	row, err := r.queries.UpsertSkillshareConfig(ctx, sqlcdb.UpsertSkillshareConfigParams{
		TeamID:                parsedTeamID,
		RepoID:                parsedRepoID,
		SourceDir:             strings.TrimSpace(params.SourceDir),
		Targets:               targets,
		RulesReadonlyLocked:   params.RulesReadonlyLocked,
		ManifestJson:          manifest,
		LastAuditStatus:       params.LastAuditStatus,
		LastAuditFindingsJson: findings,
		UpdatedByMemberID:     parsedMemberID,
	})
	if err != nil {
		return SkillshareConfigRecord{}, mapDBError(err)
	}
	return toSkillshareConfigRecord(row), nil
}

// UpdateSkillshareSyncState records the latest audit status and sync commit SHA on a skillshare config.
func (r *PostgresRepository) UpdateSkillshareSyncState(ctx context.Context, params UpdateSkillshareSyncStateParams) (SkillshareConfigRecord, error) {
	if r.queries == nil {
		return SkillshareConfigRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return SkillshareConfigRecord{}, ErrNotFound
	}
	var parsedMemberID pgtype.UUID
	if strings.TrimSpace(params.UpdatedByMemberID) != "" {
		mid, mErr := parseUUID(params.UpdatedByMemberID)
		if mErr != nil {
			return SkillshareConfigRecord{}, ErrInvalidInput
		}
		parsedMemberID = mid
	}
	findings := strings.TrimSpace(params.LastAuditFindingsJSON)
	if findings == "" {
		findings = "[]"
	}
	syncedAt := params.LastSyncedAt
	if syncedAt.IsZero() {
		syncedAt = time.Now().UTC()
	}
	row, err := r.queries.UpdateSkillshareSyncState(ctx, sqlcdb.UpdateSkillshareSyncStateParams{
		TeamID:                parsedTeamID,
		LastAuditStatus:       params.LastAuditStatus,
		LastAuditFindingsJson: findings,
		LastSyncedCommitSha:   strings.TrimSpace(params.LastSyncedCommitSHA),
		LastSyncedAt:          pgtype.Timestamptz{Time: syncedAt.UTC(), Valid: true},
		UpdatedByMemberID:     parsedMemberID,
	})
	if err != nil {
		return SkillshareConfigRecord{}, mapDBError(err)
	}
	return toSkillshareConfigRecord(row), nil
}

// CreateSkillshareAuditRun persists a skillshare security audit scan record.
func (r *PostgresRepository) CreateSkillshareAuditRun(ctx context.Context, params CreateSkillshareAuditRunParams) (SkillshareAuditRunRecord, error) {
	if r.queries == nil {
		return SkillshareAuditRunRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return SkillshareAuditRunRecord{}, ErrNotFound
	}
	var parsedMemberID pgtype.UUID
	if strings.TrimSpace(params.ScannedByMemberID) != "" {
		mid, mErr := parseUUID(params.ScannedByMemberID)
		if mErr != nil {
			return SkillshareAuditRunRecord{}, ErrInvalidInput
		}
		parsedMemberID = mid
	}
	findings := strings.TrimSpace(params.FindingsJSON)
	if findings == "" {
		findings = "[]"
	}
	row, err := r.queries.CreateSkillshareAuditRun(ctx, sqlcdb.CreateSkillshareAuditRunParams{
		TeamID:            parsedTeamID,
		SourceLabel:       strings.TrimSpace(params.SourceLabel),
		Status:            params.Status,
		FindingsJson:      findings,
		BlockedCount:      params.BlockedCount,
		WarningCount:      params.WarningCount,
		ScannedByMemberID: parsedMemberID,
	})
	if err != nil {
		return SkillshareAuditRunRecord{}, mapDBError(err)
	}
	return toSkillshareAuditRunRecord(row), nil
}

// ListSkillshareAuditRuns lists recent skillshare security audit runs for a team.
func (r *PostgresRepository) ListSkillshareAuditRuns(ctx context.Context, teamID string, limit int32) ([]SkillshareAuditRunRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return nil, ErrNotFound
	}
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	rows, err := r.queries.ListSkillshareAuditRuns(ctx, sqlcdb.ListSkillshareAuditRunsParams{
		TeamID: parsedTeamID,
		Limit:  limit,
	})
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]SkillshareAuditRunRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toSkillshareAuditRunRecord(row))
	}
	return out, nil
}

// ListContextFreshnessDocs returns all tracked context freshness docs for a team.
func (r *PostgresRepository) ListContextFreshnessDocs(ctx context.Context, teamID string) ([]ContextFreshnessDocRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return nil, ErrNotFound
	}
	rows, err := r.queries.ListContextFreshnessDocs(ctx, parsedTeamID)
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]ContextFreshnessDocRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toContextFreshnessDocRecord(row))
	}
	return out, nil
}

// GetContextFreshnessDoc returns one team-scoped context freshness document.
func (r *PostgresRepository) GetContextFreshnessDoc(ctx context.Context, teamID, docID string) (ContextFreshnessDocRecord, error) {
	if r.queries == nil {
		return ContextFreshnessDocRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return ContextFreshnessDocRecord{}, ErrNotFound
	}
	parsedDocID, err := parseUUID(docID)
	if err != nil {
		return ContextFreshnessDocRecord{}, ErrNotFound
	}
	row, err := r.queries.GetContextFreshnessDoc(ctx, sqlcdb.GetContextFreshnessDocParams{
		TeamID: parsedTeamID,
		ID:     parsedDocID,
	})
	if err != nil {
		return ContextFreshnessDocRecord{}, mapDBError(err)
	}
	return toContextFreshnessDocRecord(row), nil
}

// UpsertContextFreshnessDoc creates or updates a tracked context freshness document.
func (r *PostgresRepository) UpsertContextFreshnessDoc(ctx context.Context, params UpsertContextFreshnessDocParams) (ContextFreshnessDocRecord, error) {
	if r.queries == nil {
		return ContextFreshnessDocRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return ContextFreshnessDocRecord{}, ErrNotFound
	}
	var parsedRepoID pgtype.UUID
	if strings.TrimSpace(params.RepoID) != "" {
		pid, rErr := parseUUID(params.RepoID)
		if rErr != nil {
			return ContextFreshnessDocRecord{}, ErrInvalidInput
		}
		parsedRepoID = pid
	}
	watched := strings.TrimSpace(params.WatchedSymbolsJSON)
	if watched == "" {
		watched = "[]"
	}
	drift := strings.TrimSpace(params.DriftReasonsJSON)
	if drift == "" {
		drift = "[]"
	}
	row, err := r.queries.UpsertContextFreshnessDoc(ctx, sqlcdb.UpsertContextFreshnessDocParams{
		TeamID:              parsedTeamID,
		RepoID:              parsedRepoID,
		DocPath:             strings.TrimSpace(params.DocPath),
		DocKind:             params.DocKind,
		VerifiedAtCommitSha: strings.TrimSpace(params.VerifiedAtCommitSHA),
		LatestCommitSha:     strings.TrimSpace(params.LatestCommitSHA),
		Status:              params.Status,
		LineCount:           params.LineCount,
		LineBudget:          params.LineBudget,
		WatchedSymbolsJson:  watched,
		DriftReasonsJson:    drift,
		SyncBranchName:      strings.TrimSpace(params.SyncBranchName),
	})
	if err != nil {
		return ContextFreshnessDocRecord{}, mapDBError(err)
	}
	return toContextFreshnessDocRecord(row), nil
}

// UpdateContextFreshnessDocSync updates a freshness document's bookmark SHA, status, and sync branch.
func (r *PostgresRepository) UpdateContextFreshnessDocSync(ctx context.Context, params UpdateContextFreshnessDocSyncParams) (ContextFreshnessDocRecord, error) {
	if r.queries == nil {
		return ContextFreshnessDocRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return ContextFreshnessDocRecord{}, ErrNotFound
	}
	parsedDocID, err := parseUUID(params.DocID)
	if err != nil {
		return ContextFreshnessDocRecord{}, ErrNotFound
	}
	drift := strings.TrimSpace(params.DriftReasonsJSON)
	if drift == "" {
		drift = "[]"
	}
	row, err := r.queries.UpdateContextFreshnessDocSync(ctx, sqlcdb.UpdateContextFreshnessDocSyncParams{
		TeamID:              parsedTeamID,
		ID:                  parsedDocID,
		VerifiedAtCommitSha: strings.TrimSpace(params.VerifiedAtCommitSHA),
		Status:              params.Status,
		DriftReasonsJson:    drift,
		SyncBranchName:      strings.TrimSpace(params.SyncBranchName),
	})
	if err != nil {
		return ContextFreshnessDocRecord{}, mapDBError(err)
	}
	return toContextFreshnessDocRecord(row), nil
}

// ListRuleLintDistillations lists rule-to-lint distillation items for a team.
func (r *PostgresRepository) ListRuleLintDistillations(ctx context.Context, teamID string) ([]RuleLintDistillationRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return nil, ErrNotFound
	}
	rows, err := r.queries.ListRuleLintDistillations(ctx, parsedTeamID)
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]RuleLintDistillationRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toRuleLintDistillationRecord(row))
	}
	return out, nil
}

// GetRuleLintDistillation returns one rule-to-lint distillation record.
func (r *PostgresRepository) GetRuleLintDistillation(ctx context.Context, teamID, distillationID string) (RuleLintDistillationRecord, error) {
	if r.queries == nil {
		return RuleLintDistillationRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return RuleLintDistillationRecord{}, ErrNotFound
	}
	parsedID, err := parseUUID(distillationID)
	if err != nil {
		return RuleLintDistillationRecord{}, ErrNotFound
	}
	row, err := r.queries.GetRuleLintDistillation(ctx, sqlcdb.GetRuleLintDistillationParams{
		TeamID: parsedTeamID,
		ID:     parsedID,
	})
	if err != nil {
		return RuleLintDistillationRecord{}, mapDBError(err)
	}
	return toRuleLintDistillationRecord(row), nil
}

// CreateRuleLintDistillation persists a newly distilled lint guardrail.
func (r *PostgresRepository) CreateRuleLintDistillation(ctx context.Context, params CreateRuleLintDistillationParams) (RuleLintDistillationRecord, error) {
	if r.queries == nil {
		return RuleLintDistillationRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return RuleLintDistillationRecord{}, ErrNotFound
	}
	var parsedDocID pgtype.UUID
	if strings.TrimSpace(params.DocID) != "" {
		did, dErr := parseUUID(params.DocID)
		if dErr != nil {
			return RuleLintDistillationRecord{}, ErrInvalidInput
		}
		parsedDocID = did
	}
	var parsedMemberID pgtype.UUID
	if strings.TrimSpace(params.CreatedByMemberID) != "" {
		mid, mErr := parseUUID(params.CreatedByMemberID)
		if mErr != nil {
			return RuleLintDistillationRecord{}, ErrInvalidInput
		}
		parsedMemberID = mid
	}
	row, err := r.queries.CreateRuleLintDistillation(ctx, sqlcdb.CreateRuleLintDistillationParams{
		TeamID:               parsedTeamID,
		DocID:                parsedDocID,
		RuleText:             strings.TrimSpace(params.RuleText),
		ViolationCount:       params.ViolationCount,
		TargetLinter:         params.TargetLinter,
		GeneratedLintSnippet: params.GeneratedLintSnippet,
		PromptLinesSaved:     params.PromptLinesSaved,
		CreatedByMemberID:    parsedMemberID,
	})
	if err != nil {
		return RuleLintDistillationRecord{}, mapDBError(err)
	}
	return toRuleLintDistillationRecord(row), nil
}

// UpdateRuleLintDistillationStatus updates a distillation item's status (proposed/applied/dismissed).
func (r *PostgresRepository) UpdateRuleLintDistillationStatus(ctx context.Context, teamID, distillationID, status string) (RuleLintDistillationRecord, error) {
	if r.queries == nil {
		return RuleLintDistillationRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return RuleLintDistillationRecord{}, ErrNotFound
	}
	parsedID, err := parseUUID(distillationID)
	if err != nil {
		return RuleLintDistillationRecord{}, ErrNotFound
	}
	row, err := r.queries.UpdateRuleLintDistillationStatus(ctx, sqlcdb.UpdateRuleLintDistillationStatusParams{
		TeamID: parsedTeamID,
		ID:     parsedID,
		Status: status,
	})
	if err != nil {
		return RuleLintDistillationRecord{}, mapDBError(err)
	}
	return toRuleLintDistillationRecord(row), nil
}
