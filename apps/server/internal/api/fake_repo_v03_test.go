package api_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/filelane"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
)

func (f *fakeRepo) AddBotMemberForTest(teamID, displayName string) store.TeamMemberRecord {
	f.mu.Lock()
	defer f.mu.Unlock()
	rec := store.TeamMemberRecord{
		ID:          f.nextUUID(),
		TeamID:      teamID,
		MemberType:  "bot",
		DisplayName: displayName,
		IsOwner:     false,
		CreatedAt:   time.Now().UTC(),
	}
	f.members[teamID+":bot:"+rec.ID] = rec
	return rec
}

func (f *fakeRepo) memberDisplayNameLocked(memberID string) string {
	if memberID == "" {
		return ""
	}
	if bot, ok := f.teamBots[memberID]; ok && bot.DisplayName != "" {
		return bot.DisplayName
	}
	for _, m := range f.members {
		if m.ID == memberID {
			if m.DisplayName != "" {
				return m.DisplayName
			}
			if m.MemberType == "bot" {
				return "Bot"
			}
			return ""
		}
	}
	return ""
}

func (f *fakeRepo) CreateApprovalRequest(_ context.Context, params store.CreateApprovalRequestParams) (store.ApprovalRequestRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ApprovalRequestRecord{}, store.ErrDatabaseUnavailable
	}
	now := time.Now().UTC()
	timeout := params.TimeoutSeconds
	if timeout < 30 {
		timeout = 30
	}
	if timeout > 3600 {
		timeout = 3600
	}
	expiresAt := params.ExpiresAt
	if expiresAt.IsZero() {
		expiresAt = now.Add(time.Duration(timeout) * time.Second)
	}
	rec := store.ApprovalRequestRecord{
		ID:                  f.nextUUID(),
		TeamID:              params.TeamID,
		ResourceID:          params.ResourceID,
		ResourceName:        strings.TrimSpace(params.ResourceName),
		PermissionNodePath:  strings.TrimSpace(params.PermissionNodePath),
		Kind:                params.Kind,
		RequesterMemberID:   params.RequesterMemberID,
		RequesterName:       f.memberDisplayNameLocked(params.RequesterMemberID),
		WorkspaceID:         params.WorkspaceID,
		RequesterHarness:    strings.TrimSpace(params.RequesterHarness),
		ActionSummary:       strings.TrimSpace(params.ActionSummary),
		RequestPayloadJSON:  defaultNonEmptyFake(params.RequestPayloadJSON, "{}"),
		Status:              "pending",
		TimeoutSeconds:      timeout,
		ExpiresAt:           expiresAt.UTC(),
		ExecutionResultJSON: "{}",
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	f.approvals[rec.ID] = rec
	return rec, nil
}

func (f *fakeRepo) ListApprovalRequests(_ context.Context, params store.ListApprovalRequestsParams) ([]store.ApprovalRequestRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.ApprovalRequestRecord
	for _, rec := range f.approvals {
		if rec.TeamID != params.TeamID {
			continue
		}
		if params.Status != "" && rec.Status != params.Status {
			continue
		}
		rec.RequesterName = f.memberDisplayNameLocked(rec.RequesterMemberID)
		rec.DecidedByName = f.memberDisplayNameLocked(rec.DecidedByMemberID)
		out = append(out, rec)
	}
	slices.SortFunc(out, func(a, b store.ApprovalRequestRecord) int {
		if cmp := b.CreatedAt.Compare(a.CreatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) GetApprovalRequest(_ context.Context, teamID, approvalID string) (store.ApprovalRequestRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ApprovalRequestRecord{}, store.ErrDatabaseUnavailable
	}
	rec, ok := f.approvals[approvalID]
	if !ok || rec.TeamID != teamID {
		return store.ApprovalRequestRecord{}, store.ErrNotFound
	}
	rec.RequesterName = f.memberDisplayNameLocked(rec.RequesterMemberID)
	rec.DecidedByName = f.memberDisplayNameLocked(rec.DecidedByMemberID)
	return rec, nil
}

func (f *fakeRepo) ExpireStaleApprovalRequests(_ context.Context, teamID string, now time.Time) ([]store.ApprovalRequestRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var expired []store.ApprovalRequestRecord
	for id, rec := range f.approvals {
		if rec.TeamID != teamID {
			continue
		}
		if (rec.Status == "pending" || rec.Status == "approved") && !rec.ExpiresAt.After(now.UTC()) {
			rec.Status = "expired"
			rec.UpdatedAt = now.UTC()
			f.approvals[id] = rec
			expired = append(expired, rec)
		}
	}
	return expired, nil
}

func (f *fakeRepo) DecideApprovalRequest(_ context.Context, params store.DecideApprovalRequestParams) (store.ApprovalRequestRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ApprovalRequestRecord{}, store.ErrDatabaseUnavailable
	}
	rec, ok := f.approvals[params.ApprovalID]
	if !ok || rec.TeamID != params.TeamID {
		return store.ApprovalRequestRecord{}, store.ErrNotFound
	}
	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if rec.Status == "expired" {
		return store.ApprovalRequestRecord{}, store.ErrApprovalExpired
	}
	if rec.Status != "pending" {
		return store.ApprovalRequestRecord{}, store.ErrConflict
	}
	if !rec.ExpiresAt.After(now.UTC()) {
		rec.Status = "expired"
		rec.UpdatedAt = now.UTC()
		f.approvals[rec.ID] = rec
		return store.ApprovalRequestRecord{}, store.ErrApprovalExpired
	}
	decidedAt := now.UTC()
	rec.Status = params.Decision
	rec.DecidedByMemberID = params.DecidedByMemberID
	rec.DecidedByName = f.memberDisplayNameLocked(params.DecidedByMemberID)
	rec.DecisionNote = strings.TrimSpace(params.DecisionNote)
	rec.DecidedAt = &decidedAt
	rec.UpdatedAt = decidedAt
	f.approvals[rec.ID] = rec
	rec.RequesterName = f.memberDisplayNameLocked(rec.RequesterMemberID)
	return rec, nil
}

func (f *fakeRepo) ClaimApprovalRequestForExecution(_ context.Context, params store.ClaimApprovalRequestParams) (store.ApprovalRequestRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ApprovalRequestRecord{}, store.ErrDatabaseUnavailable
	}
	rec, ok := f.approvals[params.ApprovalID]
	if !ok || rec.TeamID != params.TeamID {
		return store.ApprovalRequestRecord{}, store.ErrNotFound
	}
	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if rec.Status == "expired" {
		return store.ApprovalRequestRecord{}, store.ErrApprovalExpired
	}
	if rec.Status != "approved" {
		return store.ApprovalRequestRecord{}, store.ErrConflict
	}
	if !rec.ExpiresAt.After(now.UTC()) {
		rec.Status = "expired"
		rec.UpdatedAt = now.UTC()
		f.approvals[rec.ID] = rec
		return store.ApprovalRequestRecord{}, store.ErrApprovalExpired
	}
	execAt := now.UTC()
	rec.Status = "executed"
	rec.ExecutedAt = &execAt
	rec.UpdatedAt = execAt
	f.approvals[rec.ID] = rec
	rec.RequesterName = f.memberDisplayNameLocked(rec.RequesterMemberID)
	rec.DecidedByName = f.memberDisplayNameLocked(rec.DecidedByMemberID)
	return rec, nil
}

func (f *fakeRepo) CompleteApprovalRequestExecution(_ context.Context, params store.CompleteApprovalRequestExecutionParams) (store.ApprovalRequestRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ApprovalRequestRecord{}, store.ErrDatabaseUnavailable
	}
	rec, ok := f.approvals[params.ApprovalID]
	if !ok || rec.TeamID != params.TeamID {
		return store.ApprovalRequestRecord{}, store.ErrNotFound
	}
	rec.ExecutionStatus = params.ExecutionStatus
	rec.ExecutionResultJSON = defaultNonEmptyFake(params.ExecutionResultJSON, "{}")
	rec.UpdatedAt = time.Now().UTC()
	f.approvals[rec.ID] = rec
	rec.RequesterName = f.memberDisplayNameLocked(rec.RequesterMemberID)
	rec.DecidedByName = f.memberDisplayNameLocked(rec.DecidedByMemberID)
	return rec, nil
}

func (f *fakeRepo) GetSkillshareConfig(_ context.Context, teamID string) (store.SkillshareConfigRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.SkillshareConfigRecord{}, store.ErrDatabaseUnavailable
	}
	f.skillshareGets++
	rec, ok := f.skillshareConfigs[teamID]
	if !ok {
		return store.SkillshareConfigRecord{}, store.ErrNotFound
	}
	return rec, nil
}

func (f *fakeRepo) UpsertSkillshareConfig(_ context.Context, params store.UpsertSkillshareConfigParams) (store.SkillshareConfigRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.SkillshareConfigRecord{}, store.ErrDatabaseUnavailable
	}
	now := time.Now().UTC()
	existing, hasExisting := f.skillshareConfigs[params.TeamID]
	id := f.nextUUID()
	createdAt := now
	lastSyncedSHA := ""
	var lastSyncedAt *time.Time
	if hasExisting {
		id = existing.ID
		createdAt = existing.CreatedAt
		lastSyncedSHA = existing.LastSyncedCommitSHA
		lastSyncedAt = existing.LastSyncedAt
	}
	manifestCopy := append([]byte(nil), params.ManifestJSON...)
	if len(manifestCopy) == 0 {
		manifestCopy = []byte("{}")
	}
	rec := store.SkillshareConfigRecord{
		ID:                    id,
		TeamID:                params.TeamID,
		RepoID:                params.RepoID,
		SourceDir:             params.SourceDir,
		Targets:               append([]string(nil), params.Targets...),
		RulesReadonlyLocked:   params.RulesReadonlyLocked,
		ManifestJSON:          manifestCopy,
		LastAuditStatus:       params.LastAuditStatus,
		LastAuditFindingsJSON: defaultNonEmptyFake(params.LastAuditFindingsJSON, "[]"),
		LastSyncedCommitSHA:   lastSyncedSHA,
		LastSyncedAt:          lastSyncedAt,
		UpdatedByMemberID:     params.UpdatedByMemberID,
		CreatedAt:             createdAt,
		UpdatedAt:             now,
	}
	f.skillshareConfigs[params.TeamID] = rec
	return rec, nil
}

func (f *fakeRepo) UpdateSkillshareSyncState(_ context.Context, params store.UpdateSkillshareSyncStateParams) (store.SkillshareConfigRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.SkillshareConfigRecord{}, store.ErrDatabaseUnavailable
	}
	rec, ok := f.skillshareConfigs[params.TeamID]
	if !ok {
		return store.SkillshareConfigRecord{}, store.ErrNotFound
	}
	syncedAt := params.LastSyncedAt
	if syncedAt.IsZero() {
		syncedAt = time.Now().UTC()
	}
	rec.LastAuditStatus = params.LastAuditStatus
	rec.LastAuditFindingsJSON = defaultNonEmptyFake(params.LastAuditFindingsJSON, "[]")
	rec.LastSyncedCommitSHA = params.LastSyncedCommitSHA
	rec.LastSyncedAt = &syncedAt
	rec.UpdatedByMemberID = params.UpdatedByMemberID
	rec.UpdatedAt = time.Now().UTC()
	f.skillshareConfigs[params.TeamID] = rec
	return rec, nil
}

func (f *fakeRepo) CreateSkillshareAuditRun(_ context.Context, params store.CreateSkillshareAuditRunParams) (store.SkillshareAuditRunRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.SkillshareAuditRunRecord{}, store.ErrDatabaseUnavailable
	}
	rec := store.SkillshareAuditRunRecord{
		ID:                f.nextUUID(),
		TeamID:            params.TeamID,
		SourceLabel:       params.SourceLabel,
		Status:            params.Status,
		FindingsJSON:      defaultNonEmptyFake(params.FindingsJSON, "[]"),
		BlockedCount:      params.BlockedCount,
		WarningCount:      params.WarningCount,
		ScannedByMemberID: params.ScannedByMemberID,
		CreatedAt:         time.Now().UTC(),
	}
	f.skillshareAudits[rec.ID] = rec
	return rec, nil
}

func (f *fakeRepo) ListSkillshareAuditRuns(_ context.Context, teamID string, limit int32) ([]store.SkillshareAuditRunRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.SkillshareAuditRunRecord
	for _, rec := range f.skillshareAudits {
		if rec.TeamID == teamID {
			out = append(out, rec)
		}
	}
	slices.SortFunc(out, func(a, b store.SkillshareAuditRunRecord) int {
		if cmp := b.CreatedAt.Compare(a.CreatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID, b.ID)
	})
	if limit > 0 && int(limit) < len(out) {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeRepo) ListContextFreshnessDocs(_ context.Context, teamID string) ([]store.ContextFreshnessDocRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.ContextFreshnessDocRecord
	for _, rec := range f.freshnessDocs {
		if rec.TeamID == teamID {
			out = append(out, rec)
		}
	}
	slices.SortFunc(out, func(a, b store.ContextFreshnessDocRecord) int {
		if cmp := b.UpdatedAt.Compare(a.UpdatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.DocPath, b.DocPath)
	})
	return out, nil
}

func (f *fakeRepo) GetContextFreshnessDoc(_ context.Context, teamID, docID string) (store.ContextFreshnessDocRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ContextFreshnessDocRecord{}, store.ErrDatabaseUnavailable
	}
	rec, ok := f.freshnessDocs[docID]
	if !ok || rec.TeamID != teamID {
		return store.ContextFreshnessDocRecord{}, store.ErrNotFound
	}
	return rec, nil
}

func (f *fakeRepo) UpsertContextFreshnessDoc(_ context.Context, params store.UpsertContextFreshnessDocParams) (store.ContextFreshnessDocRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ContextFreshnessDocRecord{}, store.ErrDatabaseUnavailable
	}
	now := time.Now().UTC()
	var existing *store.ContextFreshnessDocRecord
	for _, doc := range f.freshnessDocs {
		if doc.TeamID == params.TeamID && doc.DocPath == params.DocPath {
			copyDoc := doc
			existing = &copyDoc
			break
		}
	}
	id := f.nextUUID()
	createdAt := now
	syncBranch := params.SyncBranchName
	if existing != nil {
		id = existing.ID
		createdAt = existing.CreatedAt
		if syncBranch == "" {
			syncBranch = existing.SyncBranchName
		}
	}
	rec := store.ContextFreshnessDocRecord{
		ID:                  id,
		TeamID:              params.TeamID,
		RepoID:              params.RepoID,
		DocPath:             params.DocPath,
		DocKind:             params.DocKind,
		VerifiedAtCommitSHA: params.VerifiedAtCommitSHA,
		LatestCommitSHA:     params.LatestCommitSHA,
		Status:              params.Status,
		LineCount:           params.LineCount,
		LineBudget:          params.LineBudget,
		WatchedSymbolsJSON:  defaultNonEmptyFake(params.WatchedSymbolsJSON, "[]"),
		DriftReasonsJSON:    defaultNonEmptyFake(params.DriftReasonsJSON, "[]"),
		SyncBranchName:      syncBranch,
		LastCheckedAt:       now,
		CreatedAt:           createdAt,
		UpdatedAt:           now,
	}
	f.freshnessDocs[rec.ID] = rec
	return rec, nil
}

func (f *fakeRepo) UpdateContextFreshnessDocSync(_ context.Context, params store.UpdateContextFreshnessDocSyncParams) (store.ContextFreshnessDocRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ContextFreshnessDocRecord{}, store.ErrDatabaseUnavailable
	}
	rec, ok := f.freshnessDocs[params.DocID]
	if !ok || rec.TeamID != params.TeamID {
		return store.ContextFreshnessDocRecord{}, store.ErrNotFound
	}
	now := time.Now().UTC()
	rec.VerifiedAtCommitSHA = params.VerifiedAtCommitSHA
	rec.Status = params.Status
	rec.DriftReasonsJSON = defaultNonEmptyFake(params.DriftReasonsJSON, "[]")
	rec.SyncBranchName = params.SyncBranchName
	rec.LastCheckedAt = now
	rec.UpdatedAt = now
	f.freshnessDocs[rec.ID] = rec
	return rec, nil
}

func (f *fakeRepo) ListRuleLintDistillations(_ context.Context, teamID string) ([]store.RuleLintDistillationRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.RuleLintDistillationRecord
	for _, rec := range f.ruleDistillations {
		if rec.TeamID == teamID {
			out = append(out, rec)
		}
	}
	slices.SortFunc(out, func(a, b store.RuleLintDistillationRecord) int {
		if cmp := b.CreatedAt.Compare(a.CreatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) GetRuleLintDistillation(_ context.Context, teamID, distillationID string) (store.RuleLintDistillationRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.RuleLintDistillationRecord{}, store.ErrDatabaseUnavailable
	}
	rec, ok := f.ruleDistillations[distillationID]
	if !ok || rec.TeamID != teamID {
		return store.RuleLintDistillationRecord{}, store.ErrNotFound
	}
	return rec, nil
}

func (f *fakeRepo) CreateRuleLintDistillation(_ context.Context, params store.CreateRuleLintDistillationParams) (store.RuleLintDistillationRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.RuleLintDistillationRecord{}, store.ErrDatabaseUnavailable
	}
	now := time.Now().UTC()
	rec := store.RuleLintDistillationRecord{
		ID:                   f.nextUUID(),
		TeamID:               params.TeamID,
		DocID:                params.DocID,
		RuleText:             params.RuleText,
		ViolationCount:       params.ViolationCount,
		TargetLinter:         params.TargetLinter,
		GeneratedLintSnippet: params.GeneratedLintSnippet,
		PromptLinesSaved:     params.PromptLinesSaved,
		Status:               "proposed",
		CreatedByMemberID:    params.CreatedByMemberID,
		CreatedAt:            now,
		UpdatedAt:            now,
	}
	f.ruleDistillations[rec.ID] = rec
	return rec, nil
}

func (f *fakeRepo) UpdateRuleLintDistillationStatus(_ context.Context, teamID, distillationID, status string) (store.RuleLintDistillationRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.RuleLintDistillationRecord{}, store.ErrDatabaseUnavailable
	}
	rec, ok := f.ruleDistillations[distillationID]
	if !ok || rec.TeamID != teamID {
		return store.RuleLintDistillationRecord{}, store.ErrNotFound
	}
	rec.Status = status
	rec.UpdatedAt = time.Now().UTC()
	f.ruleDistillations[rec.ID] = rec
	return rec, nil
}

func (f *fakeRepo) ListActiveFileLaneClaims(_ context.Context, teamID, branchName string, now time.Time) ([]store.FileLaneClaimRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var out []store.FileLaneClaimRecord
	for _, c := range f.fileLaneClaims {
		if c.TeamID != teamID || !c.ExpiresAt.After(now) {
			continue
		}
		if branchName != "" && c.BranchName != branchName {
			continue
		}
		c.MemberDisplayName = f.memberDisplayNameLocked(c.MemberID)
		c.Paths = append([]string(nil), c.Paths...)
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b store.FileLaneClaimRecord) int {
		if cmp := b.UpdatedAt.Compare(a.UpdatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) GetFileLaneClaim(_ context.Context, teamID, claimID string) (store.FileLaneClaimRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.FileLaneClaimRecord{}, store.ErrDatabaseUnavailable
	}
	rec, ok := f.fileLaneClaims[claimID]
	if !ok || rec.TeamID != teamID {
		return store.FileLaneClaimRecord{}, store.ErrNotFound
	}
	rec.MemberDisplayName = f.memberDisplayNameLocked(rec.MemberID)
	rec.Paths = append([]string(nil), rec.Paths...)
	return rec, nil
}

func (f *fakeRepo) UpsertFileLaneClaim(_ context.Context, params store.UpsertFileLaneClaimParams) (store.FileLaneClaimRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.FileLaneClaimRecord{}, store.ErrDatabaseUnavailable
	}
	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var existingID string
	for id, c := range f.fileLaneClaims {
		if c.TeamID != params.TeamID || c.MemberID != params.MemberID || c.LaneMode != params.LaneMode || !c.ExpiresAt.After(now) {
			continue
		}
		if params.WorkspaceID != "" && c.WorkspaceID == params.WorkspaceID {
			existingID = id
			break
		}
		if params.WorkspaceID == "" && c.WorkspaceID == "" && c.BranchName == params.BranchName {
			existingID = id
			break
		}
	}
	if existingID != "" {
		rec := f.fileLaneClaims[existingID]
		rec.WorkspaceID = params.WorkspaceID
		rec.TaskID = params.TaskID
		rec.BranchName = params.BranchName
		rec.Paths = append([]string(nil), params.Paths...)
		rec.HarnessType = params.HarnessType
		rec.LastHeartbeatAt = now
		rec.ExpiresAt = params.ExpiresAt
		rec.UpdatedAt = now
		f.fileLaneClaims[existingID] = rec
		rec.MemberDisplayName = f.memberDisplayNameLocked(rec.MemberID)
		return rec, nil
	}
	rec := store.FileLaneClaimRecord{
		ID:                f.nextUUID(),
		TeamID:            params.TeamID,
		WorkspaceID:       params.WorkspaceID,
		MemberID:          params.MemberID,
		MemberDisplayName: f.memberDisplayNameLocked(params.MemberID),
		TaskID:            params.TaskID,
		BranchName:        params.BranchName,
		LaneMode:          params.LaneMode,
		Paths:             append([]string(nil), params.Paths...),
		HarnessType:       params.HarnessType,
		LastHeartbeatAt:   now,
		ExpiresAt:         params.ExpiresAt,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	f.fileLaneClaims[rec.ID] = rec
	return rec, nil
}

func (f *fakeRepo) AcquireHardFileLaneLock(_ context.Context, params store.AcquireHardFileLaneLockParams) (store.FileLaneClaimRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.FileLaneClaimRecord{}, store.ErrDatabaseUnavailable
	}
	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	for _, other := range f.fileLaneClaims {
		if other.TeamID != params.TeamID || other.LaneMode != "hard" || !other.ExpiresAt.After(now) {
			continue
		}
		if other.MemberID == params.MemberID && other.BranchName == params.BranchName {
			continue
		}
		overlaps := filelane.FindOverlaps(params.Paths, other.Paths)
		if len(overlaps) > 0 && !params.Force {
			otherName := f.memberDisplayNameLocked(other.MemberID)
			return store.FileLaneClaimRecord{}, fmt.Errorf("%w: exclusive hard lane already held by %s (%s) on %s", store.ErrConflict, otherName, other.BranchName, overlaps[0])
		}
	}

	// Supersede any existing active soft claim for the same caller workspace/branch so soft->hard upgrades never leave orphaned soft claims.
	for id, c := range f.fileLaneClaims {
		if c.TeamID != params.TeamID || c.MemberID != params.MemberID || c.LaneMode != "soft" || !c.ExpiresAt.After(now) {
			continue
		}
		if (params.WorkspaceID != "" && c.WorkspaceID == params.WorkspaceID) ||
			(params.WorkspaceID == "" && c.WorkspaceID == "" && c.BranchName == params.BranchName) {
			for cid, col := range f.fileLaneCollisions {
				if col.TeamID == params.TeamID && (col.Status == "open" || col.Status == "acknowledged") &&
					(col.ActiveClaimID == id || col.CollidingClaimID == id) {
					col.Status = "resolved"
					col.ResolvedByMemberID = params.MemberID
					col.ResolvedAt = &now
					col.UpdatedAt = now
					f.fileLaneCollisions[cid] = col
				}
			}
			delete(f.fileLaneClaims, id)
		}
	}

	var existingID string
	for id, c := range f.fileLaneClaims {
		if c.TeamID != params.TeamID || c.MemberID != params.MemberID || c.LaneMode != "hard" || !c.ExpiresAt.After(now) {
			continue
		}
		if params.WorkspaceID != "" && c.WorkspaceID == params.WorkspaceID {
			existingID = id
			break
		}
		if params.WorkspaceID == "" && c.WorkspaceID == "" && c.BranchName == params.BranchName {
			existingID = id
			break
		}
	}
	if existingID != "" {
		rec := f.fileLaneClaims[existingID]
		rec.WorkspaceID = params.WorkspaceID
		rec.TaskID = params.TaskID
		rec.BranchName = params.BranchName
		rec.Paths = append([]string(nil), params.Paths...)
		rec.HarnessType = params.HarnessType
		rec.LastHeartbeatAt = now
		rec.ExpiresAt = params.ExpiresAt
		rec.UpdatedAt = now
		f.fileLaneClaims[existingID] = rec
		rec.MemberDisplayName = f.memberDisplayNameLocked(rec.MemberID)
		return rec, nil
	}
	rec := store.FileLaneClaimRecord{
		ID:                f.nextUUID(),
		TeamID:            params.TeamID,
		WorkspaceID:       params.WorkspaceID,
		MemberID:          params.MemberID,
		MemberDisplayName: f.memberDisplayNameLocked(params.MemberID),
		TaskID:            params.TaskID,
		BranchName:        params.BranchName,
		LaneMode:          "hard",
		Paths:             append([]string(nil), params.Paths...),
		HarnessType:       params.HarnessType,
		LastHeartbeatAt:   now,
		ExpiresAt:         params.ExpiresAt,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	f.fileLaneClaims[rec.ID] = rec
	return rec, nil
}

func (f *fakeRepo) DeleteFileLaneClaim(_ context.Context, teamID, claimID, resolvedByMemberID string, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ErrDatabaseUnavailable
	}
	rec, ok := f.fileLaneClaims[claimID]
	if !ok || rec.TeamID != teamID {
		return store.ErrNotFound
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	for id, col := range f.fileLaneCollisions {
		if col.TeamID == teamID && (col.ActiveClaimID == claimID || col.CollidingClaimID == claimID) {
			delete(f.fileLaneCollisions, id)
		}
	}
	_ = resolvedByMemberID
	_ = now
	delete(f.fileLaneClaims, claimID)
	return nil
}

func (f *fakeRepo) ListFileLaneCollisions(_ context.Context, teamID, branchName string, now time.Time) ([]store.FileLaneCollisionRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var out []store.FileLaneCollisionRecord
	for _, col := range f.fileLaneCollisions {
		if col.TeamID != teamID {
			continue
		}
		ac, acOK := f.fileLaneClaims[col.ActiveClaimID]
		cc, ccOK := f.fileLaneClaims[col.CollidingClaimID]
		if col.Status == "open" && (!acOK || !ccOK || !ac.ExpiresAt.After(now) || !cc.ExpiresAt.After(now)) {
			continue
		}
		col.ActiveMemberDisplayName = f.memberDisplayNameLocked(col.ActiveMemberID)
		col.CollidingMemberDisplayName = f.memberDisplayNameLocked(col.CollidingMemberID)
		if acOK {
			col.ActiveBranchName = ac.BranchName
		}
		if ccOK {
			col.CollidingBranchName = cc.BranchName
		}
		if branchName != "" && col.ActiveBranchName != branchName && col.CollidingBranchName != branchName {
			continue
		}
		out = append(out, col)
	}
	slices.SortFunc(out, func(a, b store.FileLaneCollisionRecord) int {
		aOpen := a.Status == "open"
		bOpen := b.Status == "open"
		if aOpen != bOpen {
			if aOpen {
				return -1
			}
			return 1
		}
		if cmp := b.CreatedAt.Compare(a.CreatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) GetFileLaneCollision(_ context.Context, teamID, collisionID string) (store.FileLaneCollisionRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.FileLaneCollisionRecord{}, store.ErrDatabaseUnavailable
	}
	col, ok := f.fileLaneCollisions[collisionID]
	if !ok || col.TeamID != teamID {
		return store.FileLaneCollisionRecord{}, store.ErrNotFound
	}
	col.ActiveMemberDisplayName = f.memberDisplayNameLocked(col.ActiveMemberID)
	col.CollidingMemberDisplayName = f.memberDisplayNameLocked(col.CollidingMemberID)
	if ac, ok := f.fileLaneClaims[col.ActiveClaimID]; ok {
		col.ActiveBranchName = ac.BranchName
	}
	if cc, ok := f.fileLaneClaims[col.CollidingClaimID]; ok {
		col.CollidingBranchName = cc.BranchName
	}
	return col, nil
}

func (f *fakeRepo) UpsertFileLaneCollision(_ context.Context, params store.UpsertFileLaneCollisionParams) (store.FileLaneCollisionRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.FileLaneCollisionRecord{}, store.ErrDatabaseUnavailable
	}
	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	for id, col := range f.fileLaneCollisions {
		if col.TeamID == params.TeamID && (col.Status == "open" || col.Status == "acknowledged") && col.Path == params.Path &&
			((col.ActiveClaimID == params.ActiveClaimID && col.CollidingClaimID == params.CollidingClaimID) ||
				(col.ActiveClaimID == params.CollidingClaimID && col.CollidingClaimID == params.ActiveClaimID)) {
			col.ActiveClaimID = params.ActiveClaimID
			col.CollidingClaimID = params.CollidingClaimID
			col.ActiveMemberID = params.ActiveMemberID
			col.CollidingMemberID = params.CollidingMemberID
			col.Severity = params.Severity
			col.AvoidanceHint = params.AvoidanceHint
			col.UpdatedAt = now
			f.fileLaneCollisions[id] = col
			col.ActiveMemberDisplayName = f.memberDisplayNameLocked(col.ActiveMemberID)
			col.CollidingMemberDisplayName = f.memberDisplayNameLocked(col.CollidingMemberID)
			if ac, ok := f.fileLaneClaims[col.ActiveClaimID]; ok {
				col.ActiveBranchName = ac.BranchName
			}
			if cc, ok := f.fileLaneClaims[col.CollidingClaimID]; ok {
				col.CollidingBranchName = cc.BranchName
			}
			return col, nil
		}
	}
	rec := store.FileLaneCollisionRecord{
		ID:                         f.nextUUID(),
		TeamID:                     params.TeamID,
		Path:                       params.Path,
		ActiveClaimID:              params.ActiveClaimID,
		CollidingClaimID:           params.CollidingClaimID,
		ActiveMemberID:             params.ActiveMemberID,
		ActiveMemberDisplayName:    f.memberDisplayNameLocked(params.ActiveMemberID),
		CollidingMemberID:          params.CollidingMemberID,
		CollidingMemberDisplayName: f.memberDisplayNameLocked(params.CollidingMemberID),
		Severity:                   params.Severity,
		Status:                     "open",
		AvoidanceHint:              params.AvoidanceHint,
		CreatedAt:                  now,
		UpdatedAt:                  now,
	}
	if ac, ok := f.fileLaneClaims[rec.ActiveClaimID]; ok {
		rec.ActiveBranchName = ac.BranchName
	}
	if cc, ok := f.fileLaneClaims[rec.CollidingClaimID]; ok {
		rec.CollidingBranchName = cc.BranchName
	}
	f.fileLaneCollisions[rec.ID] = rec
	return rec, nil
}

func (f *fakeRepo) ResolveStaleOpenFileLaneCollisions(_ context.Context, teamID, claimID, resolvedByMemberID string, activePairs []store.FileLaneCollisionPair, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ErrDatabaseUnavailable
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	activeSet := make(map[string]struct{}, len(activePairs))
	for _, pair := range activePairs {
		activeSet[pair.OtherClaimID+"\x00"+pair.Path] = struct{}{}
	}
	for id, col := range f.fileLaneCollisions {
		if col.TeamID != teamID || (col.Status != "open" && col.Status != "acknowledged") {
			continue
		}
		if col.ActiveClaimID != claimID && col.CollidingClaimID != claimID {
			continue
		}
		otherClaimID := col.CollidingClaimID
		if col.ActiveClaimID != claimID {
			otherClaimID = col.ActiveClaimID
		}
		if _, ok := activeSet[otherClaimID+"\x00"+col.Path]; !ok {
			col.Status = "resolved"
			col.ResolvedByMemberID = resolvedByMemberID
			resolvedAt := now
			col.ResolvedAt = &resolvedAt
			col.UpdatedAt = now
			f.fileLaneCollisions[id] = col
		}
	}
	return nil
}

func (f *fakeRepo) ResolveFileLaneCollision(_ context.Context, params store.ResolveFileLaneCollisionParams) (store.FileLaneCollisionRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.FileLaneCollisionRecord{}, store.ErrDatabaseUnavailable
	}
	col, ok := f.fileLaneCollisions[params.CollisionID]
	if !ok || col.TeamID != params.TeamID {
		return store.FileLaneCollisionRecord{}, store.ErrNotFound
	}
	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	col.Status = params.Status
	col.ResolvedByMemberID = params.ResolvedByMemberID
	if params.Status == "resolved" {
		col.ResolvedAt = &now
	}
	col.UpdatedAt = now
	f.fileLaneCollisions[col.ID] = col
	col.ActiveMemberDisplayName = f.memberDisplayNameLocked(col.ActiveMemberID)
	col.CollidingMemberDisplayName = f.memberDisplayNameLocked(col.CollidingMemberID)
	if ac, ok := f.fileLaneClaims[col.ActiveClaimID]; ok {
		col.ActiveBranchName = ac.BranchName
	}
	if cc, ok := f.fileLaneClaims[col.CollidingClaimID]; ok {
		col.CollidingBranchName = cc.BranchName
	}
	return col, nil
}

func (f *fakeRepo) CreateSynthesisCandidate(ctx context.Context, candidate store.CreateArenaCandidateParams, synthesis store.CreateArenaSynthesisParams) (store.ArenaCandidateRecord, store.ArenaSynthesisRecord, error) {
	cand, err := f.CreateArenaCandidate(ctx, candidate)
	if err != nil {
		return store.ArenaCandidateRecord{}, store.ArenaSynthesisRecord{}, err
	}
	synthesis.TeamID, synthesis.TopicID, synthesis.ResultCandidateID = cand.TeamID, cand.TopicID, cand.ID
	syn, err := f.CreateArenaSynthesis(ctx, synthesis)
	return cand, syn, err
}

func (f *fakeRepo) CreateArenaSynthesis(_ context.Context, params store.CreateArenaSynthesisParams) (store.ArenaSynthesisRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ArenaSynthesisRecord{}, store.ErrDatabaseUnavailable
	}
	now := time.Now().UTC()
	rec := store.ArenaSynthesisRecord{
		ID:                 f.nextUUID(),
		TeamID:             params.TeamID,
		TopicID:            params.TopicID,
		ResultCandidateID:  params.ResultCandidateID,
		SourcePinIDs:       append([]string(nil), params.SourcePinIDs...),
		SourceCandidateIDs: append([]string(nil), params.SourceCandidateIDs...),
		SynthesisPrompt:    params.SynthesisPrompt,
		HarnessType:        defaultNonEmptyFake(params.HarnessType, "claude_code"),
		Status:             defaultNonEmptyFake(params.Status, "synthesizing"),
		CreatedByMemberID:  params.CreatedByMemberID,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	f.arenaSyntheses[rec.ID] = rec
	return rec, nil
}

func (f *fakeRepo) ListArenaSynthesesByTopic(_ context.Context, teamID, topicID string) ([]store.ArenaSynthesisRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.ArenaSynthesisRecord
	for _, rec := range f.arenaSyntheses {
		if rec.TeamID == teamID && rec.TopicID == topicID {
			out = append(out, rec)
		}
	}
	slices.SortFunc(out, func(a, b store.ArenaSynthesisRecord) int {
		if cmp := b.CreatedAt.Compare(a.CreatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) shareLinkCountsLocked(linkID string) (int32, int32) {
	var pins, votes int32
	for _, p := range f.arenaGuestPins {
		if p.ShareLinkID == linkID {
			pins++
		}
	}
	for _, v := range f.arenaGuestVotes {
		if v.ShareLinkID == linkID {
			votes++
		}
	}
	return pins, votes
}

func (f *fakeRepo) CreateArenaShareLink(_ context.Context, params store.CreateArenaShareLinkParams) (store.ArenaShareLinkRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ArenaShareLinkRecord{}, store.ErrDatabaseUnavailable
	}
	now := time.Now().UTC()
	rec := store.ArenaShareLinkRecord{
		ID:                f.nextUUID(),
		TeamID:            params.TeamID,
		TopicID:           params.TopicID,
		TokenHash:         params.TokenHash,
		AccessCodeHash:    params.AccessCodeHash,
		Label:             params.Label,
		AllowPins:         params.AllowPins,
		AllowVotes:        params.AllowVotes,
		ExpiresAt:         params.ExpiresAt,
		CreatedByMemberID: params.CreatedByMemberID,
		CreatedAt:         now,
	}
	f.arenaShareLinks[rec.ID] = rec
	return rec, nil
}

func (f *fakeRepo) ListArenaShareLinksByTopic(_ context.Context, teamID, topicID string) ([]store.ArenaShareLinkRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.ArenaShareLinkRecord
	for _, l := range f.arenaShareLinks {
		if l.TeamID == teamID && l.TopicID == topicID {
			l.GuestPinCount, l.GuestVoteCount = f.shareLinkCountsLocked(l.ID)
			out = append(out, l)
		}
	}
	slices.SortFunc(out, func(a, b store.ArenaShareLinkRecord) int {
		if cmp := b.CreatedAt.Compare(a.CreatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) GetArenaShareLinkByID(_ context.Context, teamID, linkID string) (store.ArenaShareLinkRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ArenaShareLinkRecord{}, store.ErrDatabaseUnavailable
	}
	l, ok := f.arenaShareLinks[linkID]
	if !ok || l.TeamID != teamID {
		return store.ArenaShareLinkRecord{}, store.ErrNotFound
	}
	l.GuestPinCount, l.GuestVoteCount = f.shareLinkCountsLocked(l.ID)
	return l, nil
}

func (f *fakeRepo) GetArenaShareLinkByTokenHash(_ context.Context, tokenHash string) (store.ArenaShareLinkRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ArenaShareLinkRecord{}, store.ErrDatabaseUnavailable
	}
	for _, l := range f.arenaShareLinks {
		if l.TokenHash == tokenHash {
			return l, nil
		}
	}
	return store.ArenaShareLinkRecord{}, store.ErrNotFound
}

func (f *fakeRepo) RevokeArenaShareLink(_ context.Context, teamID, topicID, linkID string, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ErrDatabaseUnavailable
	}
	l, ok := f.arenaShareLinks[linkID]
	if !ok || l.TeamID != teamID || l.TopicID != topicID || l.RevokedAt != nil {
		return store.ErrNotFound
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	l.RevokedAt = &now
	f.arenaShareLinks[linkID] = l
	return nil
}

func (f *fakeRepo) RecordArenaShareLinkFailedAttempt(_ context.Context, linkID string, now time.Time, lockThreshold int32, lockUntil time.Time) (store.ArenaShareLinkRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ArenaShareLinkRecord{}, store.ErrDatabaseUnavailable
	}
	l, ok := f.arenaShareLinks[linkID]
	if !ok {
		return store.ArenaShareLinkRecord{}, store.ErrNotFound
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	switch {
	case l.LockedUntil != nil && l.LockedUntil.After(now):
		// Active lock: keep failed_attempts and existing lock expiry untouched.
	case l.LockedUntil != nil && !l.LockedUntil.After(now):
		l.FailedAttempts = 1
		if lockThreshold <= 1 {
			lu := lockUntil
			l.LockedUntil = &lu
		} else {
			l.LockedUntil = nil
		}
	default:
		l.FailedAttempts++
		if l.FailedAttempts >= lockThreshold {
			lu := lockUntil
			l.LockedUntil = &lu
		}
	}
	f.arenaShareLinks[linkID] = l
	return l, nil
}

func (f *fakeRepo) ResetArenaShareLinkAccess(_ context.Context, linkID string, now time.Time) (store.ArenaShareLinkRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ArenaShareLinkRecord{}, store.ErrDatabaseUnavailable
	}
	l, ok := f.arenaShareLinks[linkID]
	if !ok {
		return store.ArenaShareLinkRecord{}, store.ErrNotFound
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if l.RevokedAt != nil || !l.ExpiresAt.After(now) {
		return store.ArenaShareLinkRecord{}, store.ErrNotFound
	}
	if l.LockedUntil != nil && l.LockedUntil.After(now) {
		return store.ArenaShareLinkRecord{}, store.ErrShareLinkLocked
	}
	l.FailedAttempts = 0
	l.LockedUntil = nil
	l.LastAccessedAt = &now
	f.arenaShareLinks[linkID] = l
	return l, nil
}

func (f *fakeRepo) VerifyArenaShareLinkAccess(_ context.Context, params store.VerifyArenaShareLinkAccessParams) (store.ArenaShareLinkRecord, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ArenaShareLinkRecord{}, false, store.ErrDatabaseUnavailable
	}
	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var foundID string
	var l store.ArenaShareLinkRecord
	for id, rec := range f.arenaShareLinks {
		if rec.TokenHash == params.TokenHash {
			foundID = id
			l = rec
			break
		}
	}
	if foundID == "" || l.RevokedAt != nil || !l.ExpiresAt.After(now) {
		return store.ArenaShareLinkRecord{}, false, store.ErrNotFound
	}
	if l.LockedUntil != nil && l.LockedUntil.After(now) {
		return l, false, store.ErrShareLinkLocked
	}
	if params.AccessCodeHash != l.AccessCodeHash {
		return store.ArenaShareLinkRecord{}, false, store.ErrNotFound
	}
	if !params.CodeMatched {
		l.FailedAttempts++
		l.LockedUntil = nil
		switch {
		case l.FailedAttempts >= 3*params.LockThreshold:
			l.LockedUntil = &l.ExpiresAt
		case l.FailedAttempts%params.LockThreshold == 0:
			l.LockedUntil = &params.LockUntil
		}
		f.arenaShareLinks[foundID] = l
		return l, false, nil
	}
	l.LockedUntil = nil
	l.LastAccessedAt = &now
	f.arenaShareLinks[foundID] = l
	return l, true, nil
}

func (f *fakeRepo) CreateArenaGuestPin(_ context.Context, params store.CreateArenaGuestPinParams) (store.ArenaGuestPinRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ArenaGuestPinRecord{}, store.ErrDatabaseUnavailable
	}
	rec := store.ArenaGuestPinRecord{
		ID:          f.nextUUID(),
		TeamID:      params.TeamID,
		TopicID:     params.TopicID,
		CandidateID: params.CandidateID,
		ShareLinkID: params.ShareLinkID,
		GuestName:   params.GuestName,
		GuestKey:    params.GuestKey,
		XPct:        params.XPct,
		YPct:        params.YPct,
		Body:        params.Body,
		CreatedAt:   time.Now().UTC(),
	}
	f.arenaGuestPins[rec.ID] = rec
	return rec, nil
}

func (f *fakeRepo) ListArenaGuestPinsByTopic(_ context.Context, teamID, topicID string) ([]store.ArenaGuestPinRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.ArenaGuestPinRecord
	for _, p := range f.arenaGuestPins {
		if p.TeamID == teamID && p.TopicID == topicID {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b store.ArenaGuestPinRecord) int {
		if cmp := a.CreatedAt.Compare(b.CreatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) SetArenaGuestVote(_ context.Context, params store.SetArenaGuestVoteParams) (int32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return 0, store.ErrDatabaseUnavailable
	}
	key := params.ShareLinkID + ":" + params.CandidateID + ":" + params.GuestKey
	if params.Voted {
		if _, ok := f.arenaGuestVotes[key]; !ok {
			f.arenaGuestVotes[key] = store.ArenaGuestVoteRecord{
				ID:          f.nextUUID(),
				TeamID:      params.TeamID,
				TopicID:     params.TopicID,
				CandidateID: params.CandidateID,
				ShareLinkID: params.ShareLinkID,
				GuestKey:    params.GuestKey,
				GuestName:   params.GuestName,
				CreatedAt:   time.Now().UTC(),
			}
		}
	} else {
		delete(f.arenaGuestVotes, key)
	}
	var count int32
	for _, v := range f.arenaGuestVotes {
		if v.TeamID == params.TeamID && v.CandidateID == params.CandidateID {
			count++
		}
	}
	return count, nil
}

func (f *fakeRepo) ListArenaGuestVotesByTopic(_ context.Context, teamID, topicID string) ([]store.ArenaGuestVoteRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.ArenaGuestVoteRecord
	for _, v := range f.arenaGuestVotes {
		if v.TeamID == teamID && v.TopicID == topicID {
			out = append(out, v)
		}
	}
	slices.SortFunc(out, func(a, b store.ArenaGuestVoteRecord) int {
		if cmp := a.CreatedAt.Compare(b.CreatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) hydrateBotProfileLocked(b store.TeamBotProfileRecord, monthStart time.Time) store.TeamBotProfileRecord {
	var running, queued int32
	for _, j := range f.botJobs {
		if j.TeamID != b.TeamID || j.BotMemberID != b.MemberID {
			continue
		}
		switch j.Status {
		case "running", "validating_pr":
			running++
		case "queued":
			queued++
		}
	}
	var spend int64
	for _, u := range f.modelUsage {
		if u.TeamID == b.TeamID && u.MemberID == b.MemberID && !u.CreatedAt.Before(monthStart) {
			spend += int64(u.CostCents)
		}
	}
	b.RunningJobCount = running
	b.QueuedJobCount = queued
	b.MonthSpendCents = spend
	b.EgressAllowlist = append([]string(nil), b.EgressAllowlist...)
	return b
}

func (f *fakeRepo) refreshFakeBotStatusLocked(teamID, botMemberID string) {
	b, ok := f.teamBots[botMemberID]
	if !ok || b.TeamID != teamID || b.Status == "paused" {
		return
	}
	active := false
	for _, j := range f.botJobs {
		if j.TeamID == teamID && j.BotMemberID == botMemberID && (j.Status == "running" || j.Status == "validating_pr") {
			active = true
			break
		}
	}
	if active {
		b.Status = "running"
	} else {
		b.Status = "idle"
	}
	b.UpdatedAt = time.Now().UTC()
	f.teamBots[botMemberID] = b
}

func (f *fakeRepo) hydrateBotJobLocked(j store.AsyncAgentJobRecord) store.AsyncAgentJobRecord {
	if bot, ok := f.teamBots[j.BotMemberID]; ok {
		j.BotDisplayName = bot.DisplayName
		j.BotSlug = bot.Slug
	}
	j.SponsorDisplayName = f.memberDisplayNameLocked(j.SponsorMemberID)
	j.TargetPaths = append([]string(nil), j.TargetPaths...)
	j.TouchedPaths = append([]string(nil), j.TouchedPaths...)
	return j
}

func (f *fakeRepo) ListTeamBotProfiles(_ context.Context, teamID string, monthStart time.Time) ([]store.TeamBotProfileRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.TeamBotProfileRecord
	for _, b := range f.teamBots {
		if b.TeamID == teamID {
			out = append(out, f.hydrateBotProfileLocked(b, monthStart))
		}
	}
	slices.SortFunc(out, func(a, b store.TeamBotProfileRecord) int {
		if cmp := a.CreatedAt.Compare(b.CreatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.MemberID, b.MemberID)
	})
	return out, nil
}

func (f *fakeRepo) GetTeamBotProfile(_ context.Context, teamID, botMemberID string, monthStart time.Time) (store.TeamBotProfileRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.TeamBotProfileRecord{}, store.ErrDatabaseUnavailable
	}
	b, ok := f.teamBots[botMemberID]
	if !ok || b.TeamID != teamID {
		return store.TeamBotProfileRecord{}, store.ErrNotFound
	}
	return f.hydrateBotProfileLocked(b, monthStart), nil
}

func (f *fakeRepo) CreateTeamBot(_ context.Context, params store.CreateTeamBotParams) (store.TeamBotProfileRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.TeamBotProfileRecord{}, store.ErrDatabaseUnavailable
	}
	for _, existing := range f.teamBots {
		if existing.TeamID == params.TeamID && existing.Slug == params.Slug {
			return store.TeamBotProfileRecord{}, store.ErrConflict
		}
	}
	for _, rid := range params.RoleIDs {
		role, ok := f.aclRoles[rid]
		if !ok || role.TeamID != params.TeamID {
			return store.TeamBotProfileRecord{}, store.ErrInvalidInput
		}
		if strings.EqualFold(role.Slug, "admin") ||
			strings.EqualFold(role.Slug, "owner") ||
			strings.EqualFold(role.Slug, "team_owner") ||
			strings.EqualFold(role.Name, "admin") ||
			strings.EqualFold(role.Name, "team owner") {
			return store.TeamBotProfileRecord{}, store.ErrBotOwnerForbidden
		}
	}
	now := time.Now().UTC()
	memberID := f.nextUUID()
	f.members[params.TeamID+":bot:"+memberID] = store.TeamMemberRecord{
		ID:          memberID,
		TeamID:      params.TeamID,
		MemberType:  "bot",
		DisplayName: params.DisplayName,
		IsOwner:     false,
		CreatedAt:   now,
	}
	rec := store.TeamBotProfileRecord{
		MemberID:            memberID,
		TeamID:              params.TeamID,
		DisplayName:         params.DisplayName,
		Slug:                params.Slug,
		HarnessType:         params.HarnessType,
		ModelID:             params.ModelID,
		Status:              "idle",
		MonthlyBudgetCents:  params.MonthlyBudgetCents,
		EgressAllowlist:     append([]string(nil), params.EgressAllowlist...),
		RulesReadonlyLocked: params.RulesReadonlyLocked,
		MaxConcurrentJobs:   params.MaxConcurrentJobs,
		CreatedByMemberID:   params.CreatedByMemberID,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	f.teamBots[memberID] = rec
	if len(params.RoleIDs) > 0 {
		cp := append([]string(nil), params.RoleIDs...)
		slices.Sort(cp)
		f.memberRoles[memberID] = cp
	}
	return f.hydrateBotProfileLocked(rec, now), nil
}

func (f *fakeRepo) UpdateTeamBot(_ context.Context, params store.UpdateTeamBotParams, monthStart time.Time) (store.TeamBotProfileRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.TeamBotProfileRecord{}, store.ErrDatabaseUnavailable
	}
	b, ok := f.teamBots[params.BotMemberID]
	if !ok || b.TeamID != params.TeamID {
		return store.TeamBotProfileRecord{}, store.ErrNotFound
	}
	nextStatus := params.Status
	if nextStatus == "idle" {
		for _, j := range f.botJobs {
			if j.TeamID == params.TeamID && j.BotMemberID == params.BotMemberID && (j.Status == "running" || j.Status == "validating_pr") {
				nextStatus = "running"
				break
			}
		}
	}
	b.DisplayName = params.DisplayName
	b.HarnessType = params.HarnessType
	b.ModelID = params.ModelID
	b.Status = nextStatus
	b.MonthlyBudgetCents = params.MonthlyBudgetCents
	b.EgressAllowlist = append([]string(nil), params.EgressAllowlist...)
	b.RulesReadonlyLocked = params.RulesReadonlyLocked
	b.MaxConcurrentJobs = params.MaxConcurrentJobs
	b.UpdatedAt = time.Now().UTC()
	f.teamBots[params.BotMemberID] = b
	if m, ok := f.members[params.TeamID+":bot:"+params.BotMemberID]; ok {
		m.DisplayName = params.DisplayName
		f.members[params.TeamID+":bot:"+params.BotMemberID] = m
	}
	return f.hydrateBotProfileLocked(b, monthStart), nil
}

func (f *fakeRepo) DeleteTeamBot(_ context.Context, teamID, botMemberID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ErrDatabaseUnavailable
	}
	b, ok := f.teamBots[botMemberID]
	if !ok || b.TeamID != teamID {
		return store.ErrNotFound
	}
	for _, j := range f.botJobs {
		if j.TeamID == teamID && j.BotMemberID == botMemberID && (j.Status == "running" || j.Status == "validating_pr") {
			return store.ErrConflict
		}
	}
	for _, dep := range f.botJobs {
		if dep.TeamID != teamID || dep.BotMemberID == botMemberID || dep.DependsOnJobID == "" {
			continue
		}
		if dep.Status != "queued" && dep.Status != "running" && dep.Status != "validating_pr" {
			continue
		}
		if parent, ok := f.botJobs[dep.DependsOnJobID]; ok && parent.TeamID == teamID && parent.BotMemberID == botMemberID && parent.Status != "pr_opened" {
			return store.ErrConflict
		}
	}
	for id, j := range f.botJobs {
		if j.TeamID == teamID && j.BotMemberID == botMemberID {
			delete(f.botJobs, id)
		}
	}
	for id, c := range f.fileLaneClaims {
		if c.TeamID == teamID && c.MemberID == botMemberID {
			delete(f.fileLaneClaims, id)
		}
	}
	delete(f.memberRoles, botMemberID)
	delete(f.teamBots, botMemberID)
	delete(f.members, teamID+":bot:"+botMemberID)
	return nil
}

func (f *fakeRepo) ListAsyncAgentJobs(_ context.Context, params store.ListAsyncAgentJobsParams) ([]store.AsyncAgentJobRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.AsyncAgentJobRecord
	for _, j := range f.botJobs {
		if j.TeamID != params.TeamID {
			continue
		}
		if params.BotMemberID != "" && j.BotMemberID != params.BotMemberID {
			continue
		}
		if params.Status != "" && j.Status != params.Status {
			continue
		}
		out = append(out, f.hydrateBotJobLocked(j))
	}
	slices.SortFunc(out, func(a, b store.AsyncAgentJobRecord) int {
		aQueued := a.Status == "queued"
		bQueued := b.Status == "queued"
		if aQueued != bQueued {
			if aQueued {
				return -1
			}
			return 1
		}
		if a.QueuePosition != b.QueuePosition {
			if a.QueuePosition < b.QueuePosition {
				return -1
			}
			return 1
		}
		if cmp := b.CreatedAt.Compare(a.CreatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) GetAsyncAgentJob(_ context.Context, teamID, jobID string) (store.AsyncAgentJobRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.AsyncAgentJobRecord{}, store.ErrDatabaseUnavailable
	}
	j, ok := f.botJobs[jobID]
	if !ok || j.TeamID != teamID {
		return store.AsyncAgentJobRecord{}, store.ErrNotFound
	}
	return f.hydrateBotJobLocked(j), nil
}

func (f *fakeRepo) CreateAsyncAgentJob(_ context.Context, params store.CreateAsyncAgentJobParams) (store.AsyncAgentJobRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.AsyncAgentJobRecord{}, store.ErrDatabaseUnavailable
	}
	bot, ok := f.teamBots[params.BotMemberID]
	if !ok || bot.TeamID != params.TeamID {
		return store.AsyncAgentJobRecord{}, store.ErrNotFound
	}
	if bot.Status == "paused" {
		return store.AsyncAgentJobRecord{}, store.ErrConflict
	}
	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if bot.MonthlyBudgetCents > 0 {
		monthStart := time.Date(now.UTC().Year(), now.UTC().Month(), 1, 0, 0, 0, 0, time.UTC)
		var spend int64
		for _, u := range f.modelUsage {
			if u.TeamID == params.TeamID && u.MemberID == params.BotMemberID && !u.CreatedAt.Before(monthStart) {
				spend += int64(u.CostCents)
			}
		}
		if spend >= int64(bot.MonthlyBudgetCents) {
			return store.AsyncAgentJobRecord{}, store.ErrBudgetExceeded
		}
	}
	rec := store.AsyncAgentJobRecord{
		ID:                  f.nextUUID(),
		TeamID:              params.TeamID,
		BotMemberID:         params.BotMemberID,
		SponsorMemberID:     params.SponsorMemberID,
		TaskID:              params.TaskID,
		BugID:               params.BugID,
		RepoID:              params.RepoID,
		Title:               params.Title,
		Instructions:        params.Instructions,
		BaseBranch:          params.BaseBranch,
		WorkingBranch:       params.WorkingBranch,
		Priority:            params.Priority,
		QueuePosition:       params.QueuePosition,
		DependsOnJobID:      params.DependsOnJobID,
		Status:              "queued",
		TargetPaths:         append([]string(nil), params.TargetPaths...),
		TouchedPaths:        []string{},
		EgressPolicyApplied: true,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	f.botJobs[rec.ID] = rec
	if params.TaskID != "" {
		if t, ok := f.tasks[params.TaskID]; ok && t.TeamID == params.TeamID {
			t.AssigneeMemberID = params.BotMemberID
			t.AssigneeDisplayName = f.memberDisplayNameLocked(params.BotMemberID)
			t.UpdatedAt = now
			f.tasks[params.TaskID] = t
		}
	}
	return f.hydrateBotJobLocked(rec), nil
}

func (f *fakeRepo) UpdateAsyncAgentJobWorkingBranch(_ context.Context, teamID, jobID, workingBranch string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ErrDatabaseUnavailable
	}
	j, ok := f.botJobs[jobID]
	if !ok || j.TeamID != teamID {
		return store.ErrNotFound
	}
	j.WorkingBranch = workingBranch
	j.UpdatedAt = time.Now().UTC()
	f.botJobs[jobID] = j
	return nil
}

func (f *fakeRepo) UpdateAsyncAgentJobQueuePositions(_ context.Context, teamID string, positions map[string]int32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ErrDatabaseUnavailable
	}
	for id, pos := range positions {
		if j, ok := f.botJobs[id]; ok && j.TeamID == teamID {
			j.QueuePosition = pos
			f.botJobs[id] = j
		}
	}
	return nil
}

func (f *fakeRepo) StartAsyncAgentJob(_ context.Context, params store.StartAsyncAgentJobParams) (store.AsyncAgentJobRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.AsyncAgentJobRecord{}, store.ErrDatabaseUnavailable
	}
	j, ok := f.botJobs[params.JobID]
	if !ok || j.TeamID != params.TeamID {
		return store.AsyncAgentJobRecord{}, store.ErrNotFound
	}
	if j.Status != "queued" {
		return store.AsyncAgentJobRecord{}, store.ErrConflict
	}
	bot, ok := f.teamBots[j.BotMemberID]
	if !ok || bot.TeamID != params.TeamID {
		return store.AsyncAgentJobRecord{}, store.ErrNotFound
	}
	if bot.Status == "paused" {
		return store.AsyncAgentJobRecord{}, store.ErrConflict
	}
	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if bot.MonthlyBudgetCents > 0 {
		monthStart := time.Date(now.UTC().Year(), now.UTC().Month(), 1, 0, 0, 0, 0, time.UTC)
		var spend int64
		for _, u := range f.modelUsage {
			if u.TeamID == params.TeamID && u.MemberID == j.BotMemberID && !u.CreatedAt.Before(monthStart) {
				spend += int64(u.CostCents)
			}
		}
		if spend >= int64(bot.MonthlyBudgetCents) {
			return store.AsyncAgentJobRecord{}, store.ErrBudgetExceeded
		}
	}
	var active int32
	for _, other := range f.botJobs {
		if other.TeamID == params.TeamID && other.BotMemberID == j.BotMemberID && (other.Status == "running" || other.Status == "validating_pr") {
			active++
		}
	}
	if active >= bot.MaxConcurrentJobs {
		return store.AsyncAgentJobRecord{}, store.ErrConflict
	}
	if j.DependsOnJobID != "" {
		dep, depOK := f.botJobs[j.DependsOnJobID]
		if !depOK || dep.TeamID != params.TeamID || dep.Status != "pr_opened" {
			return store.AsyncAgentJobRecord{}, store.ErrConflict
		}
	}
	if f.caps[params.TeamID]["file_lane_guard"] && len(j.TargetPaths) > 0 && params.FileLaneClaimID == "" {
		for _, c := range f.fileLaneClaims {
			if c.TeamID == j.TeamID && c.LaneMode == "hard" && c.ExpiresAt.After(now) && (c.MemberID != j.BotMemberID || c.BranchName != params.WorkingBranch) && len(filelane.FindOverlaps(c.Paths, j.TargetPaths)) > 0 {
				return store.AsyncAgentJobRecord{}, store.ErrConflict
			}
		}
		id := f.nextUUID()
		f.fileLaneClaims[id] = store.FileLaneClaimRecord{ID: id, TeamID: j.TeamID, MemberID: j.BotMemberID, TaskID: j.TaskID, BranchName: params.WorkingBranch, LaneMode: "soft", Paths: j.TargetPaths, HarnessType: bot.HarnessType, LastHeartbeatAt: now, ExpiresAt: now.Add(2 * time.Hour), CreatedAt: now}
		params.FileLaneClaimID = id
	}
	j.Status = "running"
	j.WorkingBranch = params.WorkingBranch
	j.FileLaneClaimID = params.FileLaneClaimID
	j.QueuePosition = 0
	j.StartedAt = &now
	j.UpdatedAt = now
	f.botJobs[j.ID] = j
	bot.Status = "running"
	bot.UpdatedAt = now
	f.teamBots[bot.MemberID] = bot
	return f.hydrateBotJobLocked(j), nil
}

func (f *fakeRepo) StopAsyncAgentJob(_ context.Context, params store.StopAsyncAgentJobParams) (store.AsyncAgentJobRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.AsyncAgentJobRecord{}, store.ErrDatabaseUnavailable
	}
	j, ok := f.botJobs[params.JobID]
	if !ok || j.TeamID != params.TeamID {
		return store.AsyncAgentJobRecord{}, store.ErrNotFound
	}
	if j.Status != "queued" && j.Status != "running" && j.Status != "validating_pr" {
		return store.AsyncAgentJobRecord{}, store.ErrConflict
	}
	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if j.FileLaneClaimID != "" {
		delete(f.fileLaneClaims, j.FileLaneClaimID)
	}
	j.Status = "cancelled"
	j.StatusDetail = params.Detail
	j.CancelledByMemberID = params.CancelledByMemberID
	j.FinishedAt = &now
	j.QueuePosition = 0
	j.FileLaneClaimID = ""
	j.UpdatedAt = now
	f.botJobs[j.ID] = j
	f.refreshFakeBotStatusLocked(params.TeamID, j.BotMemberID)
	return f.hydrateBotJobLocked(j), nil
}

func (f *fakeRepo) CompleteAsyncAgentJobConflict(_ context.Context, params store.CompleteAsyncAgentJobConflictParams) (store.AsyncAgentJobRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.AsyncAgentJobRecord{}, store.ErrDatabaseUnavailable
	}
	j, ok := f.botJobs[params.JobID]
	if !ok || j.TeamID != params.TeamID {
		return store.AsyncAgentJobRecord{}, store.ErrNotFound
	}
	if j.Status != "running" && j.Status != "validating_pr" {
		return store.AsyncAgentJobRecord{}, store.ErrConflict
	}
	if j.RuleViolationBlocked {
		return store.AsyncAgentJobRecord{}, store.ErrConflict
	}
	snapshotID := params.SnapshotID
	if params.Snapshot != nil {
		snap := store.WorkspaceSnapshotRecord{
			ID:                        f.nextUUID(),
			TeamID:                    params.Snapshot.TeamID,
			SourceWorkspaceID:         params.Snapshot.SourceWorkspaceID,
			CreatorMemberID:           params.Snapshot.CreatorMemberID,
			RecipientMemberID:         params.Snapshot.RecipientMemberID,
			BranchName:                params.Snapshot.BranchName,
			CommitSHA:                 params.Snapshot.CommitSHA,
			HandoffNote:               params.Snapshot.HandoffNote,
			DirtyDiffSummary:          params.Snapshot.DirtyDiffSummary,
			UntrackedFiles:            append([]string(nil), params.Snapshot.UntrackedFiles...),
			UntrackedFileContentsJSON: append([]byte(nil), params.Snapshot.UntrackedFileContentsJSON...),
			CachePaths:                append([]string(nil), params.Snapshot.CachePaths...),
			SanitizedT3StateJSON:      append([]byte(nil), params.Snapshot.SanitizedT3StateJSON...),
			StrippedSecretPaths:       append([]string(nil), params.Snapshot.StrippedSecretPaths...),
			SizeBytes:                 params.Snapshot.SizeBytes,
			Status:                    defaultNonEmptyFake(params.Snapshot.Status, "ready"),
			CreatedAt:                 time.Now().UTC(),
		}
		f.snapshots[snap.ID] = snap
		snapshotID = snap.ID
	}
	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if j.FileLaneClaimID != "" {
		delete(f.fileLaneClaims, j.FileLaneClaimID)
	}
	j.Status = "conflict_handoff"
	j.StatusDetail = params.Detail
	j.SnapshotID = snapshotID
	j.TouchedPaths = append([]string(nil), params.TouchedPaths...)
	j.FinishedAt = &now
	j.FileLaneClaimID = ""
	j.UpdatedAt = now
	f.botJobs[j.ID] = j
	f.refreshFakeBotStatusLocked(params.TeamID, j.BotMemberID)
	return f.hydrateBotJobLocked(j), nil
}

func (f *fakeRepo) CompleteAsyncAgentJobPR(_ context.Context, params store.CompleteAsyncAgentJobPRParams) (store.AsyncAgentJobRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.AsyncAgentJobRecord{}, store.ErrDatabaseUnavailable
	}
	j, ok := f.botJobs[params.JobID]
	if !ok || j.TeamID != params.TeamID {
		return store.AsyncAgentJobRecord{}, store.ErrNotFound
	}
	if (j.Status != "running" && j.Status != "validating_pr") || j.RuleViolationBlocked {
		return store.AsyncAgentJobRecord{}, store.ErrConflict
	}
	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if j.FileLaneClaimID != "" {
		delete(f.fileLaneClaims, j.FileLaneClaimID)
	}
	j.Status = "pr_opened"
	j.StatusDetail = params.Detail
	j.PRNumber = params.PRNumber
	j.PRURL = params.PRURL
	j.PRCommitSHA = params.PRCommitSHA
	j.TouchedPaths = append([]string(nil), params.TouchedPaths...)
	j.FinishedAt = &now
	j.FileLaneClaimID = ""
	j.UpdatedAt = now
	f.botJobs[j.ID] = j
	if j.TaskID != "" {
		if t, tok := f.tasks[j.TaskID]; tok && t.TeamID == params.TeamID {
			t.BranchName = j.WorkingBranch
			t.PRURL = params.PRURL
			t.PRStatus = "pr_open"
			if t.Status == "todo" || t.Status == "in_progress" {
				t.Status = "in_review"
			}
			t.UpdatedAt = now
			f.tasks[j.TaskID] = t
		}
	}
	f.refreshFakeBotStatusLocked(params.TeamID, j.BotMemberID)
	return f.hydrateBotJobLocked(j), nil
}

func (f *fakeRepo) MarkAsyncAgentJobRuleViolation(_ context.Context, teamID, jobID, detail string, touchedPaths []string) (store.AsyncAgentJobRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.AsyncAgentJobRecord{}, store.ErrDatabaseUnavailable
	}
	j, ok := f.botJobs[jobID]
	if !ok || j.TeamID != teamID {
		return store.AsyncAgentJobRecord{}, store.ErrNotFound
	}
	now := time.Now().UTC()
	if j.FileLaneClaimID != "" {
		delete(f.fileLaneClaims, j.FileLaneClaimID)
	}
	j.Status = "failed"
	j.RuleViolationBlocked = true
	j.StatusDetail = detail
	j.TouchedPaths = append([]string(nil), touchedPaths...)
	j.FileLaneClaimID = ""
	j.QueuePosition = 0
	j.FinishedAt = &now
	j.UpdatedAt = now
	f.botJobs[jobID] = j
	f.refreshFakeBotStatusLocked(teamID, j.BotMemberID)
	return f.hydrateBotJobLocked(j), nil
}

func (f *fakeRepo) ListRuleProposals(_ context.Context, teamID, status string) ([]store.RuleProposalRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.RuleProposalRecord
	for _, p := range f.ruleProposals {
		if p.TeamID != teamID {
			continue
		}
		if status != "" && p.Status != status {
			continue
		}
		p.BotDisplayName = f.memberDisplayNameLocked(p.BotMemberID)
		p.DecidedByName = f.memberDisplayNameLocked(p.DecidedByMemberID)
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b store.RuleProposalRecord) int {
		if cmp := b.CreatedAt.Compare(a.CreatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) GetRuleProposal(_ context.Context, teamID, proposalID string) (store.RuleProposalRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.RuleProposalRecord{}, store.ErrDatabaseUnavailable
	}
	p, ok := f.ruleProposals[proposalID]
	if !ok || p.TeamID != teamID {
		return store.RuleProposalRecord{}, store.ErrNotFound
	}
	p.BotDisplayName = f.memberDisplayNameLocked(p.BotMemberID)
	p.DecidedByName = f.memberDisplayNameLocked(p.DecidedByMemberID)
	return p, nil
}

func (f *fakeRepo) CreateRuleProposal(_ context.Context, params store.CreateRuleProposalParams) (store.RuleProposalRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.RuleProposalRecord{}, store.ErrDatabaseUnavailable
	}
	now := time.Now().UTC()
	rec := store.RuleProposalRecord{
		ID:             f.nextUUID(),
		TeamID:         params.TeamID,
		BotMemberID:    params.BotMemberID,
		BotDisplayName: f.memberDisplayNameLocked(params.BotMemberID),
		JobID:          params.JobID,
		TargetFile:     params.TargetFile,
		Summary:        params.Summary,
		DiffSnippet:    params.DiffSnippet,
		Rationale:      params.Rationale,
		Status:         "pending",
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	f.ruleProposals[rec.ID] = rec
	return rec, nil
}

func (f *fakeRepo) DecideRuleProposal(_ context.Context, params store.DecideRuleProposalParams) (store.RuleProposalRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.RuleProposalRecord{}, store.ErrDatabaseUnavailable
	}
	p, ok := f.ruleProposals[params.ProposalID]
	if !ok || p.TeamID != params.TeamID {
		return store.RuleProposalRecord{}, store.ErrNotFound
	}
	if p.Status != "pending" {
		return store.RuleProposalRecord{}, store.ErrConflict
	}
	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	p.Status = params.Decision
	p.DecidedByMemberID = params.DecidedByMemberID
	p.DecidedByName = f.memberDisplayNameLocked(params.DecidedByMemberID)
	p.DecisionNote = params.DecisionNote
	p.DecidedAt = &now
	p.UpdatedAt = now
	f.ruleProposals[p.ID] = p
	return p, nil
}

func (f *fakeRepo) ReorderPipelineStages(_ context.Context, params store.ReorderPipelineStagesParams) (store.PipelineRunRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.PipelineRunRecord{}, store.ErrDatabaseUnavailable
	}
	run, ok := f.pipelineRuns[params.RunID]
	if !ok || run.TeamID != params.TeamID {
		return store.PipelineRunRecord{}, store.ErrNotFound
	}
	if len(params.StageIDs) != len(run.Stages) {
		return store.PipelineRunRecord{}, fmt.Errorf("%w: stageIds must include every stage", store.ErrInvalidInput)
	}
	byID := make(map[string]store.PipelineStageRecord, len(run.Stages))
	for _, st := range run.Stages {
		byID[st.ID] = st
	}
	seen := make(map[string]bool, len(params.StageIDs))
	reordered := make([]store.PipelineStageRecord, 0, len(params.StageIDs))
	now := time.Now().UTC()
	for pos, id := range params.StageIDs {
		st, exists := byID[id]
		if !exists || seen[id] {
			return store.PipelineRunRecord{}, fmt.Errorf("%w: stageIds must be an exact permutation", store.ErrInvalidInput)
		}
		seen[id] = true
		st.Position = int32(pos)
		st.UpdatedAt = now
		reordered = append(reordered, st)
	}
	run.Stages = reordered
	run.UpdatedAt = now
	f.pipelineRuns[run.ID] = run
	return clonePipelineRun(run), nil
}

func (f *fakeRepo) ListTrustProofCards(_ context.Context, params store.ListTrustProofCardsParams) ([]store.TrustProofCardRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.TrustProofCardRecord
	for _, c := range f.trustProofCards {
		if c.TeamID != params.TeamID {
			continue
		}
		if params.CandidateID != "" && c.CandidateID != params.CandidateID {
			continue
		}
		if params.PipelineRunID != "" && c.PipelineRunID != params.PipelineRunID {
			continue
		}
		if params.BranchName != "" && c.BranchName != params.BranchName {
			continue
		}
		c.GeneratedByName = f.memberDisplayNameLocked(c.GeneratedByMemberID)
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b store.TrustProofCardRecord) int {
		if cmp := b.CreatedAt.Compare(a.CreatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) GetTrustProofCard(_ context.Context, teamID, cardID string) (store.TrustProofCardRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.TrustProofCardRecord{}, store.ErrDatabaseUnavailable
	}
	c, ok := f.trustProofCards[cardID]
	if !ok || c.TeamID != teamID {
		return store.TrustProofCardRecord{}, store.ErrNotFound
	}
	c.GeneratedByName = f.memberDisplayNameLocked(c.GeneratedByMemberID)
	return c, nil
}

func (f *fakeRepo) CreateTrustProofCard(_ context.Context, params store.CreateTrustProofCardParams) (store.TrustProofCardRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.TrustProofCardRecord{}, store.ErrDatabaseUnavailable
	}
	now := time.Now().UTC()
	rec := store.TrustProofCardRecord{
		ID:                        f.nextUUID(),
		TeamID:                    params.TeamID,
		RepoID:                    params.RepoID,
		TopicID:                   params.TopicID,
		CandidateID:               params.CandidateID,
		PipelineRunID:             params.PipelineRunID,
		BranchName:                params.BranchName,
		BaseBranch:                defaultNonEmptyFake(params.BaseBranch, "main"),
		CommitSHA:                 params.CommitSHA,
		PRNumber:                  params.PRNumber,
		BuilderEngine:             params.BuilderEngine,
		VerifierEngine:            params.VerifierEngine,
		HeterogeneousVerified:     params.HeterogeneousVerified,
		FallbackSameOrigin:        params.FallbackSameOrigin,
		VerifierReadonly:          params.VerifierReadonly,
		VerifierEgressAllowlisted: params.VerifierEgressAllowlisted,
		OverallStatus:             params.OverallStatus,
		AcceptanceCriteriaJSON:    defaultNonEmptyFake(params.AcceptanceCriteriaJSON, "[]"),
		VisualContractSummaryJSON: defaultNonEmptyFake(params.VisualContractSummaryJSON, "{}"),
		QASignalsJSON:             defaultNonEmptyFake(params.QASignalsJSON, "{}"),
		TopRisksJSON:              defaultNonEmptyFake(params.TopRisksJSON, "[]"),
		UnverifiedScopesJSON:      defaultNonEmptyFake(params.UnverifiedScopesJSON, "[]"),
		RawDiffSummary:            params.RawDiffSummary,
		RawDiffLineCount:          params.RawDiffLineCount,
		DiffTruncated:             params.DiffTruncated,
		GeneratedByMemberID:       params.GeneratedByMemberID,
		GeneratedByName:           f.memberDisplayNameLocked(params.GeneratedByMemberID),
		CreatedAt:                 now,
		UpdatedAt:                 now,
	}
	f.trustProofCards[rec.ID] = rec
	return rec, nil
}

func (f *fakeRepo) ListDocCheckRules(_ context.Context, teamID string) ([]store.DocCheckRuleRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	f.docCheckQueries++
	var out []store.DocCheckRuleRecord
	for _, r := range f.docCheckRules {
		if r.TeamID == teamID {
			r.RequiredDocGlobs = append([]string(nil), r.RequiredDocGlobs...)
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b store.DocCheckRuleRecord) int {
		if cmp := a.CreatedAt.Compare(b.CreatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) GetDocCheckRule(_ context.Context, teamID, ruleID string) (store.DocCheckRuleRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.DocCheckRuleRecord{}, store.ErrDatabaseUnavailable
	}
	r, ok := f.docCheckRules[ruleID]
	if !ok || r.TeamID != teamID {
		return store.DocCheckRuleRecord{}, store.ErrNotFound
	}
	r.RequiredDocGlobs = append([]string(nil), r.RequiredDocGlobs...)
	return r, nil
}

func (f *fakeRepo) CreateDocCheckRule(_ context.Context, params store.CreateDocCheckRuleParams) (store.DocCheckRuleRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.DocCheckRuleRecord{}, store.ErrDatabaseUnavailable
	}
	now := time.Now().UTC()
	rec := store.DocCheckRuleRecord{
		ID:                f.nextUUID(),
		TeamID:            params.TeamID,
		RepoID:            params.RepoID,
		Name:              params.Name,
		SourceGlob:        params.SourceGlob,
		RequiredDocGlobs:  append([]string(nil), params.RequiredDocGlobs...),
		Enforcement:       defaultNonEmptyFake(params.Enforcement, "warn"),
		Enabled:           params.Enabled,
		CreatedByMemberID: params.CreatedByMemberID,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	f.docCheckRules[rec.ID] = rec
	return rec, nil
}

func (f *fakeRepo) DeleteDocCheckRule(_ context.Context, teamID, ruleID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ErrDatabaseUnavailable
	}
	r, ok := f.docCheckRules[ruleID]
	if !ok || r.TeamID != teamID {
		return store.ErrNotFound
	}
	delete(f.docCheckRules, ruleID)
	return nil
}

func (f *fakeRepo) ListDocCheckResults(_ context.Context, params store.ListDocCheckResultsParams) ([]store.DocCheckResultRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	f.docCheckQueries++
	var out []store.DocCheckResultRecord
	for _, r := range f.docCheckResults {
		if r.TeamID != params.TeamID {
			continue
		}
		if params.BranchName != "" && r.BranchName != params.BranchName {
			continue
		}
		if params.RunID != "" && r.RunID != params.RunID {
			continue
		}
		if params.RepoID != "" && r.RepoID != params.RepoID {
			continue
		}
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b store.DocCheckResultRecord) int {
		if cmp := b.CheckedAt.Compare(a.CheckedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) CreateDocCheckResult(_ context.Context, params store.CreateDocCheckResultParams) (store.DocCheckResultRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.DocCheckResultRecord{}, store.ErrDatabaseUnavailable
	}
	rec := store.DocCheckResultRecord{
		BaseBranch:            params.BaseBranch,
		VerifiedDiff:          params.VerifiedDiff,
		ID:                    f.nextUUID(),
		TeamID:                params.TeamID,
		RepoID:                params.RepoID,
		RunID:                 params.RunID,
		BranchName:            params.BranchName,
		CommitSHA:             params.CommitSHA,
		Enforcement:           defaultNonEmptyFake(params.Enforcement, "warn"),
		Status:                params.Status,
		BrokenLinksJSON:       defaultNonEmptyFake(params.BrokenLinksJSON, "[]"),
		LintIssuesJSON:        defaultNonEmptyFake(params.LintIssuesJSON, "[]"),
		MissingDocUpdatesJSON: defaultNonEmptyFake(params.MissingDocUpdatesJSON, "[]"),
		FreshnessStatus:       defaultNonEmptyFake(params.FreshnessStatus, "unknown"),
		Summary:               params.Summary,
		CheckedByMemberID:     params.CheckedByMemberID,
		CheckedAt:             time.Now().UTC(),
	}
	f.docCheckResults[rec.ID] = rec
	if params.UpdatePipelineStage && params.RunID != "" {
		if run, ok := f.pipelineRuns[params.RunID]; ok && run.TeamID == params.TeamID {
			for i := range run.Stages {
				if run.Stages[i].StageKey == "doc_check" {
					run.Stages[i].Status = defaultNonEmptyFake(params.Status, "pending")
					run.Stages[i].Summary = params.Summary
					run.Stages[i].RawLog = params.Summary
					if strings.TrimSpace(params.StageMetadataJSON) != "" {
						run.Stages[i].MetadataJSON = params.StageMetadataJSON
					}
					run.Stages[i].UpdatedAt = rec.CheckedAt
					run.Status = store.ComputePipelineRunStatus(run.Stages)
					run.UpdatedAt = rec.CheckedAt
					f.pipelineRuns[params.RunID] = run
					break
				}
			}
		}
	}
	return rec, nil
}

func (f *fakeRepo) activeReleaseIDLocked(teamID, repoID, env string) string {
	var latest store.ReleaseRecord
	for _, r := range f.releaseRecords {
		if r.TeamID != teamID || r.RepoID != repoID || r.TargetEnvironment != env || r.Status != "released" {
			continue
		}
		if latest.ID == "" || (r.ApprovedAt != nil && latest.ApprovedAt == nil) {
			latest = r
			continue
		}
		if r.ApprovedAt != nil && latest.ApprovedAt != nil && !r.ApprovedAt.Equal(*latest.ApprovedAt) {
			if r.ApprovedAt.After(*latest.ApprovedAt) {
				latest = r
			}
			continue
		}
		if (r.ApprovedAt == nil) == (latest.ApprovedAt == nil) && (r.CreatedAt.After(latest.CreatedAt) || r.CreatedAt.Equal(latest.CreatedAt) && r.ID < latest.ID) {
			latest = r
		}
	}
	return latest.ID
}

func (f *fakeRepo) hydrateReleaseLocked(r store.ReleaseRecord) store.ReleaseRecord {
	r.IsActive = r.ID == f.activeReleaseIDLocked(r.TeamID, r.RepoID, r.TargetEnvironment)
	r.RequestedByName = f.memberDisplayNameLocked(r.RequestedByMemberID)
	r.ApprovedByName = f.memberDisplayNameLocked(r.ApprovedByMemberID)
	r.RolledBackByName = f.memberDisplayNameLocked(r.RolledBackByMemberID)
	return r
}

func (f *fakeRepo) setReleaseApprovalStageFakeLocked(teamID, runID, status, summary string, now time.Time) {
	run, ok := f.pipelineRuns[runID]
	if !ok || run.TeamID != teamID {
		return
	}
	changed := false
	for i := range run.Stages {
		if run.Stages[i].StageKey == "release_approval" {
			run.Stages[i].Status = status
			run.Stages[i].Summary = summary
			run.Stages[i].RawLog = summary
			run.Stages[i].UpdatedAt = now
			changed = true
			break
		}
	}
	if changed {
		run.Status = store.ComputePipelineRunStatus(run.Stages)
		run.UpdatedAt = now
		f.pipelineRuns[runID] = run
	}
}

func (f *fakeRepo) ListReleaseRecords(_ context.Context, params store.ListReleaseRecordsParams) ([]store.ReleaseRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.ReleaseRecord
	for _, r := range f.releaseRecords {
		if r.TeamID != params.TeamID {
			continue
		}
		if params.TargetEnvironment != "" && r.TargetEnvironment != params.TargetEnvironment {
			continue
		}
		if params.Status != "" && r.Status != params.Status {
			continue
		}
		out = append(out, f.hydrateReleaseLocked(r))
	}
	slices.SortFunc(out, func(a, b store.ReleaseRecord) int {
		if cmp := b.CreatedAt.Compare(a.CreatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) GetReleaseRecord(_ context.Context, teamID, releaseID string) (store.ReleaseRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ReleaseRecord{}, store.ErrDatabaseUnavailable
	}
	r, ok := f.releaseRecords[releaseID]
	if !ok || r.TeamID != teamID {
		return store.ReleaseRecord{}, store.ErrNotFound
	}
	return f.hydrateReleaseLocked(r), nil
}

func (f *fakeRepo) CreateReleaseRecord(_ context.Context, params store.CreateReleaseRecordParams) (store.ReleaseRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ReleaseRecord{}, store.ErrDatabaseUnavailable
	}
	now := time.Now().UTC()
	if params.PipelineRunID != "" {
		run, ok := f.pipelineRuns[params.PipelineRunID]
		if !ok || run.TeamID != params.TeamID {
			return store.ReleaseRecord{}, store.ErrNotFound
		}
		for _, st := range run.Stages {
			if st.Status == "failed" {
				return store.ReleaseRecord{}, fmt.Errorf("%w: pipeline run has a failed stage", store.ErrConflict)
			}
		}
		f.setReleaseApprovalStageFakeLocked(params.TeamID, params.PipelineRunID, "waiting_approval", "Waiting for human release approval", now)
	}
	prevID := f.activeReleaseIDLocked(params.TeamID, params.RepoID, params.TargetEnvironment)
	rec := store.ReleaseRecord{
		ID:                  f.nextUUID(),
		TeamID:              params.TeamID,
		RepoID:              params.RepoID,
		PipelineRunID:       params.PipelineRunID,
		TargetEnvironment:   params.TargetEnvironment,
		VersionTag:          params.VersionTag,
		CommitSHA:           params.CommitSHA,
		BranchName:          defaultNonEmptyFake(params.BranchName, "main"),
		ImageOrArtifactRef:  params.ImageOrArtifactRef,
		Status:              "waiting_approval",
		PreviousReleaseID:   prevID,
		RequestedByMemberID: params.RequestedByMemberID,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	f.releaseRecords[rec.ID] = rec
	return f.hydrateReleaseLocked(rec), nil
}

func (f *fakeRepo) DecideReleaseRecord(_ context.Context, params store.DecideReleaseRecordParams) (store.ReleaseRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ReleaseRecord{}, store.ErrDatabaseUnavailable
	}
	r, ok := f.releaseRecords[params.ReleaseID]
	if !ok || r.TeamID != params.TeamID {
		return store.ReleaseRecord{}, store.ErrNotFound
	}
	if r.Status != "waiting_approval" {
		return store.ReleaseRecord{}, fmt.Errorf("%w: release is already %s", store.ErrConflict, r.Status)
	}
	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if r.PipelineRunID != "" {
		run, runOK := f.pipelineRuns[r.PipelineRunID]
		if !runOK || run.TeamID != params.TeamID {
			return store.ReleaseRecord{}, store.ErrNotFound
		}
		if params.Decision == "released" {
			for _, st := range run.Stages {
				if st.StageKey == "release_approval" || st.StageKey == "ready" {
					continue
				}
				if params.IgnorePendingDCO && st.StageKey == "dco_check" && st.Status == "pending" {
					continue
				}
				if st.Status != "passed" && st.Status != "warning" {
					return store.ReleaseRecord{}, fmt.Errorf("%w: cannot approve release while prerequisite pipeline stage %q is %s", store.ErrConflict, st.StageKey, st.Status)
				}
			}
		}
		stStatus := "failed"
		stSummary := "Release rejected"
		if params.Decision == "released" {
			stStatus = "passed"
			stSummary = "Released " + r.VersionTag
		}
		f.setReleaseApprovalStageFakeLocked(params.TeamID, r.PipelineRunID, stStatus, stSummary, now)
	}
	if params.Decision == "released" {
		r.PreviousReleaseID = f.activeReleaseIDLocked(params.TeamID, r.RepoID, r.TargetEnvironment)
	}
	r.Status = params.Decision
	r.ApprovedByMemberID = params.ApprovedByMemberID
	r.ApprovedAt = &now
	r.DecisionNote = params.DecisionNote
	r.UpdatedAt = now
	f.releaseRecords[r.ID] = r
	return f.hydrateReleaseLocked(r), nil
}

func (f *fakeRepo) RollbackReleaseRecord(_ context.Context, params store.RollbackReleaseRecordParams) (store.RollbackReleaseResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.RollbackReleaseResult{}, store.ErrDatabaseUnavailable
	}
	orig, ok := f.releaseRecords[params.ReleaseID]
	if !ok || orig.TeamID != params.TeamID {
		return store.RollbackReleaseResult{}, store.ErrNotFound
	}
	if orig.Status != "released" {
		return store.RollbackReleaseResult{}, fmt.Errorf("%w: only an active released record can be rolled back", store.ErrConflict)
	}
	if f.activeReleaseIDLocked(params.TeamID, orig.RepoID, orig.TargetEnvironment) != orig.ID {
		return store.RollbackReleaseResult{}, fmt.Errorf("%w: only the current active release for %s can be rolled back", store.ErrConflict, orig.TargetEnvironment)
	}
	explicitTarget := strings.TrimSpace(params.TargetReleaseID) != ""
	targetID := strings.TrimSpace(params.TargetReleaseID)
	if !explicitTarget {
		if orig.PreviousReleaseID == "" {
			return store.RollbackReleaseResult{}, fmt.Errorf("%w: no previous stable release available for rollback", store.ErrConflict)
		}
		targetID = orig.PreviousReleaseID
	}
	target, ok := f.releaseRecords[targetID]
	if !ok || target.TeamID != params.TeamID {
		return store.RollbackReleaseResult{}, store.ErrNotFound
	}
	if target.ID == orig.ID {
		return store.RollbackReleaseResult{}, fmt.Errorf("%w: cannot roll back a release to itself", store.ErrConflict)
	}
	if target.TargetEnvironment != orig.TargetEnvironment || target.RepoID != orig.RepoID {
		return store.RollbackReleaseResult{}, fmt.Errorf("%w: target release belongs to a different environment", store.ErrConflict)
	}
	if !explicitTarget && target.Status == "rolled_back" {
		return store.RollbackReleaseResult{}, fmt.Errorf("%w: previous release was rolled back; specify an explicit targetReleaseId", store.ErrConflict)
	}
	if target.Status != "released" && target.Status != "rolled_back" {
		return store.RollbackReleaseResult{}, fmt.Errorf("%w: target release was never released", store.ErrConflict)
	}
	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	orig.Status = "rolled_back"
	orig.RolledBackToReleaseID = target.ID
	orig.RolledBackByMemberID = params.RolledBackByMemberID
	orig.RolledBackAt = &now
	orig.RollbackReason = params.RollbackReason
	orig.UpdatedAt = now
	f.releaseRecords[orig.ID] = orig

	note := "Rollback from " + orig.VersionTag
	if strings.TrimSpace(params.RollbackReason) != "" {
		note += ": " + strings.TrimSpace(params.RollbackReason)
	}
	restored := store.ReleaseRecord{
		ID:                  f.nextUUID(),
		TeamID:              params.TeamID,
		RepoID:              target.RepoID,
		TargetEnvironment:   orig.TargetEnvironment,
		VersionTag:          target.VersionTag,
		CommitSHA:           target.CommitSHA,
		BranchName:          target.BranchName,
		ImageOrArtifactRef:  target.ImageOrArtifactRef,
		Status:              "released",
		PreviousReleaseID:   orig.ID,
		RequestedByMemberID: params.RolledBackByMemberID,
		ApprovedByMemberID:  params.RolledBackByMemberID,
		ApprovedAt:          &now,
		DecisionNote:        note,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	f.releaseRecords[restored.ID] = restored
	return store.RollbackReleaseResult{
		RolledBack: f.hydrateReleaseLocked(orig),
		Restored:   f.hydrateReleaseLocked(restored),
	}, nil
}
