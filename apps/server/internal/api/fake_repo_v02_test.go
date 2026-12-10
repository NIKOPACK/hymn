package api_test

import (
	"context"
	"errors"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/budget"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
)

func fakeSlug(name string) string {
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

func (f *fakeRepo) ClearResourceNodeForTest(resourceID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r, ok := f.resources[resourceID]; ok {
		r.PermissionNodeID = ""
		r.PermissionNodePath = ""
		f.resources[resourceID] = r
	}
}

func (f *fakeRepo) ListManagedResources(_ context.Context, teamID string) ([]store.ManagedResourceRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.ManagedResourceRecord
	for _, r := range f.resources {
		if r.TeamID == teamID {
			if n, ok := f.aclNodes[r.PermissionNodeID]; ok {
				r.PermissionNodePath = n.Path
			}
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b store.ManagedResourceRecord) int {
		if cmp := a.CreatedAt.Compare(b.CreatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out, nil
}

func (f *fakeRepo) GetManagedResource(_ context.Context, teamID, resourceID string) (store.ManagedResourceRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ManagedResourceRecord{}, store.ErrDatabaseUnavailable
	}
	r, ok := f.resources[resourceID]
	if !ok || r.TeamID != teamID {
		return store.ManagedResourceRecord{}, store.ErrNotFound
	}
	if n, ok := f.aclNodes[r.PermissionNodeID]; ok {
		r.PermissionNodePath = n.Path
	}
	return r, nil
}

func (f *fakeRepo) CreateManagedResource(_ context.Context, params store.CreateManagedResourceParams) (store.ManagedResourceRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ManagedResourceRecord{}, store.ErrDatabaseUnavailable
	}
	name := strings.TrimSpace(params.Name)
	if name == "" {
		return store.ManagedResourceRecord{}, store.ErrInvalidInput
	}
	for _, existing := range f.resources {
		if existing.TeamID == params.TeamID && existing.Name == name {
			return store.ManagedResourceRecord{}, store.ErrConflict
		}
	}

	parentPath := strings.TrimSpace(params.ParentNodePath)
	if parentPath == "" {
		if params.Kind == "http_api" {
			parentPath = "/team/resources/api-gateway"
		} else {
			parentPath = "/team/resources/staging"
		}
	}
	parentPath = path.Clean(parentPath)
	nodesByPath := f.seedCanonicalNodesLocked(params.TeamID)
	parentID, ok := nodesByPath[parentPath]
	if !ok {
		return store.ManagedResourceRecord{}, store.ErrNotFound
	}
	nodePath := parentPath + "/" + fakeSlug(name)
	if _, dup := nodesByPath[nodePath]; dup {
		return store.ManagedResourceRecord{}, store.ErrConflict
	}

	now := time.Now().UTC()
	nodeID := f.nextUUID()
	f.aclNodes[nodeID] = store.PermissionNodeRecord{
		ID:        nodeID,
		TeamID:    params.TeamID,
		ParentID:  parentID,
		Path:      nodePath,
		Name:      name,
		NodeKind:  "resource",
		IsSystem:  false,
		CreatedAt: now,
	}

	policy := strings.TrimSpace(params.PolicyJSON)
	if policy == "" {
		policy = "{}"
	}
	res := store.ManagedResourceRecord{
		ID:                 f.nextUUID(),
		TeamID:             params.TeamID,
		PermissionNodeID:   nodeID,
		PermissionNodePath: nodePath,
		Name:               name,
		Kind:               params.Kind,
		TargetHost:         strings.TrimSpace(params.TargetHost),
		TargetPort:         params.TargetPort,
		TargetUser:         strings.TrimSpace(params.TargetUser),
		TargetDatabase:     strings.TrimSpace(params.TargetDatabase),
		BaseURL:            strings.TrimSpace(params.BaseURL),
		EncryptedSecret:    params.EncryptedSecret,
		HostKeyFingerprint: strings.TrimSpace(params.HostKeyFingerprint),
		PolicyJSON:         policy,
		CreatedByMemberID:  params.CreatedByMemberID,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	f.resources[res.ID] = res
	return res, nil
}

func (f *fakeRepo) UpdateManagedResource(_ context.Context, params store.UpdateManagedResourceParams) (store.ManagedResourceRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ManagedResourceRecord{}, store.ErrDatabaseUnavailable
	}
	r, ok := f.resources[params.ResourceID]
	if !ok || r.TeamID != params.TeamID {
		return store.ManagedResourceRecord{}, store.ErrNotFound
	}
	name := r.Name
	if strings.TrimSpace(params.Name) != "" {
		name = strings.TrimSpace(params.Name)
	}
	for id, other := range f.resources {
		if id != r.ID && other.TeamID == params.TeamID && other.Name == name {
			return store.ManagedResourceRecord{}, store.ErrConflict
		}
	}
	r.Name = name
	r.TargetHost = strings.TrimSpace(params.TargetHost)
	r.TargetPort = params.TargetPort
	r.TargetUser = strings.TrimSpace(params.TargetUser)
	r.TargetDatabase = strings.TrimSpace(params.TargetDatabase)
	r.BaseURL = strings.TrimSpace(params.BaseURL)
	r.HostKeyFingerprint = strings.TrimSpace(params.HostKeyFingerprint)
	if params.ReplaceSecret {
		r.EncryptedSecret = params.EncryptedSecret
	}
	if strings.TrimSpace(params.PolicyJSON) != "" {
		r.PolicyJSON = params.PolicyJSON
	}
	r.UpdatedAt = time.Now().UTC()
	f.resources[r.ID] = r
	if n, ok := f.aclNodes[r.PermissionNodeID]; ok {
		r.PermissionNodePath = n.Path
	}
	return r, nil
}

func (f *fakeRepo) DeleteManagedResource(_ context.Context, teamID, resourceID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ErrDatabaseUnavailable
	}
	r, ok := f.resources[resourceID]
	if !ok || r.TeamID != teamID {
		return store.ErrNotFound
	}
	delete(f.resources, resourceID)
	if n, ok := f.aclNodes[r.PermissionNodeID]; ok && !n.IsSystem {
		delete(f.aclNodes, r.PermissionNodeID)
	}
	return nil
}

func (f *fakeRepo) InsertProxyAuditLog(_ context.Context, params store.CreateProxyAuditLogParams) (store.ProxyAuditLogRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ProxyAuditLogRecord{}, store.ErrDatabaseUnavailable
	}
	rec := store.ProxyAuditLogRecord{
		ID:                 f.nextUUID(),
		TeamID:             params.TeamID,
		ResourceID:         params.ResourceID,
		MemberID:           params.MemberID,
		Kind:               params.Kind,
		Action:             params.Action,
		RequestSummary:     params.RequestSummary,
		Decision:           params.Decision,
		RewrittenSummary:   params.RewrittenSummary,
		ErrorMessage:       params.ErrorMessage,
		DurationMS:         params.DurationMS,
		CreatedAt:          time.Now().UTC(),
		PermissionNodePath: params.PermissionNodePath,
	}
	f.auditLogs = append(f.auditLogs, rec)
	return rec, nil
}

func (f *fakeRepo) ListProxyAuditLogs(_ context.Context, params store.ListProxyAuditLogsParams) ([]store.ProxyAuditLogRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	limit := int(params.Limit)
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var out []store.ProxyAuditLogRecord
	for i := len(f.auditLogs) - 1; i >= 0; i-- {
		rec := f.auditLogs[i]
		if rec.TeamID != params.TeamID {
			continue
		}
		if params.Kind != "" && rec.Kind != params.Kind {
			continue
		}
		if params.ResourceID != "" && rec.ResourceID != params.ResourceID {
			continue
		}
		out = append(out, rec)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (f *fakeRepo) InsertModelUsage(_ context.Context, params store.CreateModelUsageParams) (store.ModelUsageRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ModelUsageRecord{}, store.ErrDatabaseUnavailable
	}
	rec := store.ModelUsageRecord{
		ID:           f.nextUUID(),
		TeamID:       params.TeamID,
		MemberID:     params.MemberID,
		ModelName:    params.ModelName,
		ProviderKind: params.ProviderKind,
		InputTokens:  params.InputTokens,
		OutputTokens: params.OutputTokens,
		CostCents:    params.CostCents,
		CreatedAt:    time.Now().UTC(),
	}
	f.modelUsage = append(f.modelUsage, rec)
	return rec, nil
}

func (f *fakeRepo) GetModelBudgetSummary(_ context.Context, teamID string, monthStart, rpmWindowStart time.Time) (store.ModelBudgetSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ModelBudgetSummary{}, store.ErrDatabaseUnavailable
	}
	var sum store.ModelBudgetSummary
	for _, u := range f.modelUsage {
		if u.TeamID != teamID {
			continue
		}
		if !u.CreatedAt.Before(monthStart) {
			sum.UsedCents += int64(u.CostCents)
		}
		if !u.CreatedAt.Before(rpmWindowStart) {
			sum.CurrentRPM++
		}
	}
	return sum, nil
}

func (f *fakeRepo) RecordTeamModelUsageAtomic(_ context.Context, params store.RecordModelUsageAtomicParams) (store.RecordModelUsageAtomicResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.RecordModelUsageAtomicResult{}, store.ErrDatabaseUnavailable
	}
	cfg := f.modelAuth[params.TeamID]
	var usedCents int64
	var currentRPM int64
	for _, u := range f.modelUsage {
		if u.TeamID != params.TeamID {
			continue
		}
		if !u.CreatedAt.Before(params.MonthStart) {
			usedCents += int64(u.CostCents)
		}
		if !u.CreatedAt.Before(params.RPMWindowStart) {
			currentRPM++
		}
	}
	if checkErr := budget.CheckBeforeRecord(usedCents, params.CostCents, cfg.MonthlyBudgetCents, currentRPM, cfg.RPMLimit); errors.Is(checkErr, budget.ErrBudgetExceeded) {
		return store.RecordModelUsageAtomicResult{
			Exceeded:           true,
			UsedCents:          usedCents,
			MonthlyBudgetCents: cfg.MonthlyBudgetCents,
			CurrentRPM:         currentRPM,
			RPMLimit:           cfg.RPMLimit,
		}, nil
	}
	rec := store.ModelUsageRecord{
		ID:           f.nextUUID(),
		TeamID:       params.TeamID,
		MemberID:     params.MemberID,
		ModelName:    strings.TrimSpace(params.ModelName),
		ProviderKind: params.ProviderKind,
		InputTokens:  params.InputTokens,
		OutputTokens: params.OutputTokens,
		CostCents:    params.CostCents,
		CreatedAt:    time.Now().UTC(),
	}
	f.modelUsage = append(f.modelUsage, rec)
	return store.RecordModelUsageAtomicResult{
		Record:             rec,
		Exceeded:           false,
		UsedCents:          usedCents + int64(rec.CostCents),
		MonthlyBudgetCents: cfg.MonthlyBudgetCents,
		CurrentRPM:         currentRPM + 1,
		RPMLimit:           cfg.RPMLimit,
	}, nil
}

func (f *fakeRepo) ListLocalLLMProviders(_ context.Context, teamID string) ([]store.LocalLLMProviderRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.LocalLLMProviderRecord
	for _, p := range f.localLLMs {
		if p.TeamID == teamID {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b store.LocalLLMProviderRecord) int {
		if cmp := a.CreatedAt.Compare(b.CreatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out, nil
}

func (f *fakeRepo) GetLocalLLMProvider(_ context.Context, teamID, providerID string) (store.LocalLLMProviderRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.LocalLLMProviderRecord{}, store.ErrDatabaseUnavailable
	}
	p, ok := f.localLLMs[providerID]
	if !ok || p.TeamID != teamID {
		return store.LocalLLMProviderRecord{}, store.ErrNotFound
	}
	return p, nil
}

func (f *fakeRepo) CreateLocalLLMProvider(_ context.Context, params store.CreateLocalLLMProviderParams) (store.LocalLLMProviderRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.LocalLLMProviderRecord{}, store.ErrDatabaseUnavailable
	}
	name := strings.TrimSpace(params.Name)
	if name == "" {
		return store.LocalLLMProviderRecord{}, store.ErrInvalidInput
	}
	for _, existing := range f.localLLMs {
		if existing.TeamID == params.TeamID && existing.Name == name {
			return store.LocalLLMProviderRecord{}, store.ErrConflict
		}
	}
	now := time.Now().UTC()
	models := append([]string(nil), params.ModelIDs...)
	if models == nil {
		models = []string{}
	}
	rec := store.LocalLLMProviderRecord{
		ID:                f.nextUUID(),
		TeamID:            params.TeamID,
		Name:              name,
		ProviderType:      params.ProviderType,
		BaseURL:           params.BaseURL,
		ModelIDs:          models,
		EncryptedAPIKey:   params.EncryptedAPIKey,
		AirGappedFallback: params.AirGappedFallback,
		Enabled:           params.Enabled,
		LastHealthStatus:  "unknown",
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	f.localLLMs[rec.ID] = rec
	return rec, nil
}

func (f *fakeRepo) UpdateLocalLLMProvider(_ context.Context, params store.UpdateLocalLLMProviderParams) (store.LocalLLMProviderRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.LocalLLMProviderRecord{}, store.ErrDatabaseUnavailable
	}
	p, ok := f.localLLMs[params.ProviderID]
	if !ok || p.TeamID != params.TeamID {
		return store.LocalLLMProviderRecord{}, store.ErrNotFound
	}
	name := p.Name
	if strings.TrimSpace(params.Name) != "" {
		name = strings.TrimSpace(params.Name)
	}
	for id, other := range f.localLLMs {
		if id != p.ID && other.TeamID == params.TeamID && other.Name == name {
			return store.LocalLLMProviderRecord{}, store.ErrConflict
		}
	}
	p.Name = name
	if params.ProviderType != "" {
		p.ProviderType = params.ProviderType
	}
	if params.BaseURL != "" {
		p.BaseURL = params.BaseURL
	}
	if params.ModelIDs != nil {
		p.ModelIDs = append([]string(nil), params.ModelIDs...)
	}
	if params.ReplaceAPIKey {
		p.EncryptedAPIKey = params.EncryptedAPIKey
	}
	p.AirGappedFallback = params.AirGappedFallback
	p.Enabled = params.Enabled
	p.UpdatedAt = time.Now().UTC()
	f.localLLMs[p.ID] = p
	return p, nil
}

func (f *fakeRepo) UpdateLocalLLMProviderHealth(_ context.Context, params store.UpdateLocalLLMProviderHealthParams) (store.LocalLLMProviderRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.LocalLLMProviderRecord{}, store.ErrDatabaseUnavailable
	}
	p, ok := f.localLLMs[params.ProviderID]
	if !ok || p.TeamID != params.TeamID {
		return store.LocalLLMProviderRecord{}, store.ErrNotFound
	}
	now := time.Now().UTC()
	p.LastHealthStatus = params.LastHealthStatus
	p.LastCheckedAt = &now
	p.UpdatedAt = now
	if params.ModelIDs != nil {
		p.ModelIDs = append([]string(nil), params.ModelIDs...)
	}
	f.localLLMs[p.ID] = p
	return p, nil
}

func (f *fakeRepo) DeleteLocalLLMProvider(_ context.Context, teamID, providerID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ErrDatabaseUnavailable
	}
	p, ok := f.localLLMs[providerID]
	if !ok || p.TeamID != teamID {
		return store.ErrNotFound
	}
	delete(f.localLLMs, providerID)
	return nil
}

func (f *fakeRepo) ListWorkspaceBlueprints(_ context.Context, teamID string) ([]store.WorkspaceBlueprintRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.WorkspaceBlueprintRecord
	for _, bp := range f.blueprints {
		if bp.TeamID == teamID {
			out = append(out, bp)
		}
	}
	slices.SortFunc(out, func(a, b store.WorkspaceBlueprintRecord) int {
		if cmp := a.CreatedAt.Compare(b.CreatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out, nil
}

func (f *fakeRepo) GetWorkspaceBlueprint(_ context.Context, teamID, blueprintID string) (store.WorkspaceBlueprintRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.WorkspaceBlueprintRecord{}, store.ErrDatabaseUnavailable
	}
	bp, ok := f.blueprints[blueprintID]
	if !ok || bp.TeamID != teamID {
		return store.WorkspaceBlueprintRecord{}, store.ErrNotFound
	}
	return bp, nil
}

func (f *fakeRepo) CreateWorkspaceBlueprint(_ context.Context, params store.CreateWorkspaceBlueprintParams) (store.WorkspaceBlueprintRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.WorkspaceBlueprintRecord{}, store.ErrDatabaseUnavailable
	}
	name := strings.TrimSpace(params.Name)
	if name == "" {
		return store.WorkspaceBlueprintRecord{}, store.ErrInvalidInput
	}
	for _, existing := range f.blueprints {
		if existing.TeamID == params.TeamID && existing.Name == name {
			return store.WorkspaceBlueprintRecord{}, store.ErrConflict
		}
	}
	now := time.Now().UTC()
	rec := store.WorkspaceBlueprintRecord{
		ID:                 f.nextUUID(),
		TeamID:             params.TeamID,
		Name:               name,
		RolePreset:         params.RolePreset,
		LanguageStacks:     append([]string{}, params.LanguageStacks...),
		ExposedPorts:       append([]int32{}, params.ExposedPorts...),
		AIToolsJSON:        append([]byte{}, params.AIToolsJSON...),
		SharedCachePaths:   append([]string{}, params.SharedCachePaths...),
		CPUMillicores:      params.CPUMillicores,
		MemoryMB:           params.MemoryMB,
		IdleTimeoutMinutes: params.IdleTimeoutMinutes,
		SourceSnapshotID:   params.SourceSnapshotID,
		CreatedByMemberID:  params.CreatedByMemberID,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	f.blueprints[rec.ID] = rec
	return rec, nil
}

func (f *fakeRepo) UpdateWorkspaceBlueprint(_ context.Context, params store.UpdateWorkspaceBlueprintParams) (store.WorkspaceBlueprintRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.WorkspaceBlueprintRecord{}, store.ErrDatabaseUnavailable
	}
	bp, ok := f.blueprints[params.BlueprintID]
	if !ok || bp.TeamID != params.TeamID {
		return store.WorkspaceBlueprintRecord{}, store.ErrNotFound
	}
	name := strings.TrimSpace(params.Name)
	if name == "" {
		return store.WorkspaceBlueprintRecord{}, store.ErrInvalidInput
	}
	for id, other := range f.blueprints {
		if id != bp.ID && other.TeamID == params.TeamID && other.Name == name {
			return store.WorkspaceBlueprintRecord{}, store.ErrConflict
		}
	}
	bp.Name = name
	bp.RolePreset = params.RolePreset
	bp.LanguageStacks = append([]string{}, params.LanguageStacks...)
	bp.ExposedPorts = append([]int32{}, params.ExposedPorts...)
	bp.AIToolsJSON = append([]byte{}, params.AIToolsJSON...)
	bp.SharedCachePaths = append([]string{}, params.SharedCachePaths...)
	bp.CPUMillicores = params.CPUMillicores
	bp.MemoryMB = params.MemoryMB
	bp.IdleTimeoutMinutes = params.IdleTimeoutMinutes
	bp.UpdatedAt = time.Now().UTC()
	f.blueprints[bp.ID] = bp
	return bp, nil
}

func (f *fakeRepo) DeleteWorkspaceBlueprint(_ context.Context, teamID, blueprintID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ErrDatabaseUnavailable
	}
	bp, ok := f.blueprints[blueprintID]
	if !ok || bp.TeamID != teamID {
		return store.ErrNotFound
	}
	delete(f.blueprints, blueprintID)
	return nil
}

func (f *fakeRepo) ListWorkspaceSnapshots(_ context.Context, teamID string) ([]store.WorkspaceSnapshotRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.WorkspaceSnapshotRecord
	for _, snap := range f.snapshots {
		if snap.TeamID == teamID {
			out = append(out, snap)
		}
	}
	slices.SortFunc(out, func(a, b store.WorkspaceSnapshotRecord) int {
		if cmp := b.CreatedAt.Compare(a.CreatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) GetWorkspaceSnapshot(_ context.Context, teamID, snapshotID string) (store.WorkspaceSnapshotRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.WorkspaceSnapshotRecord{}, store.ErrDatabaseUnavailable
	}
	snap, ok := f.snapshots[snapshotID]
	if !ok || snap.TeamID != teamID {
		return store.WorkspaceSnapshotRecord{}, store.ErrNotFound
	}
	return snap, nil
}

func (f *fakeRepo) CreateWorkspaceSnapshot(_ context.Context, params store.CreateWorkspaceSnapshotParams) (store.WorkspaceSnapshotRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.WorkspaceSnapshotRecord{}, store.ErrDatabaseUnavailable
	}
	now := time.Now().UTC()
	status := params.Status
	if status == "" {
		status = "ready"
	}
	rec := store.WorkspaceSnapshotRecord{
		ID:                        f.nextUUID(),
		TeamID:                    params.TeamID,
		SourceWorkspaceID:         params.SourceWorkspaceID,
		CreatorMemberID:           params.CreatorMemberID,
		RecipientMemberID:         params.RecipientMemberID,
		BranchName:                params.BranchName,
		CommitSHA:                 params.CommitSHA,
		HandoffNote:               params.HandoffNote,
		DirtyDiffSummary:          params.DirtyDiffSummary,
		UntrackedFiles:            append([]string{}, params.UntrackedFiles...),
		UntrackedFileContentsJSON: append([]byte{}, params.UntrackedFileContentsJSON...),
		CachePaths:                append([]string{}, params.CachePaths...),
		SanitizedT3StateJSON:      append([]byte{}, params.SanitizedT3StateJSON...),
		StrippedSecretPaths:       append([]string{}, params.StrippedSecretPaths...),
		SizeBytes:                 params.SizeBytes,
		Status:                    status,
		CreatedAt:                 now,
	}
	f.snapshots[rec.ID] = rec
	return rec, nil
}

func (f *fakeRepo) UpdateWorkspaceSnapshotStatus(_ context.Context, teamID, snapshotID, status string) (store.WorkspaceSnapshotRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.WorkspaceSnapshotRecord{}, store.ErrDatabaseUnavailable
	}
	snap, ok := f.snapshots[snapshotID]
	if !ok || snap.TeamID != teamID {
		return store.WorkspaceSnapshotRecord{}, store.ErrNotFound
	}
	snap.Status = status
	f.snapshots[snap.ID] = snap
	return snap, nil
}

func (f *fakeRepo) ListWorkspaceIDESessions(_ context.Context, teamID, workspaceID string) ([]store.WorkspaceIDESessionRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.WorkspaceIDESessionRecord
	for _, s := range f.ideSessions {
		if s.TeamID == teamID && s.WorkspaceID == workspaceID {
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b store.WorkspaceIDESessionRecord) int {
		return b.CreatedAt.Compare(a.CreatedAt)
	})
	return out, nil
}

func (f *fakeRepo) GetWorkspaceIDESession(_ context.Context, teamID, workspaceID, sessionID string) (store.WorkspaceIDESessionRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.WorkspaceIDESessionRecord{}, store.ErrDatabaseUnavailable
	}
	s, ok := f.ideSessions[sessionID]
	if !ok || s.TeamID != teamID || s.WorkspaceID != workspaceID {
		return store.WorkspaceIDESessionRecord{}, store.ErrNotFound
	}
	return s, nil
}

func (f *fakeRepo) GetWorkspaceIDESessionByTokenHash(_ context.Context, tokenHash string) (store.WorkspaceIDESessionRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.WorkspaceIDESessionRecord{}, store.ErrDatabaseUnavailable
	}
	for _, s := range f.ideSessions {
		if s.TokenHash == tokenHash {
			return s, nil
		}
	}
	return store.WorkspaceIDESessionRecord{}, store.ErrNotFound
}

func (f *fakeRepo) ListActiveWorkspaceIDEPublicKeys(_ context.Context, workspaceID string) ([]store.ActiveWorkspaceIDEPublicKey, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	now := time.Now().UTC()
	var rows []store.WorkspaceIDESessionRecord
	for _, s := range f.ideSessions {
		if s.WorkspaceID == workspaceID && s.RevokedAt == nil && s.ExpiresAt.After(now) && strings.TrimSpace(s.SSHPublicKey) != "" {
			rows = append(rows, s)
		}
	}
	slices.SortFunc(rows, func(a, b store.WorkspaceIDESessionRecord) int {
		return b.CreatedAt.Compare(a.CreatedAt)
	})
	out := make([]store.ActiveWorkspaceIDEPublicKey, 0, len(rows))
	for _, s := range rows {
		out = append(out, store.ActiveWorkspaceIDEPublicKey{
			MemberID:     s.MemberID,
			SSHPublicKey: s.SSHPublicKey,
		})
	}
	return out, nil
}

func (f *fakeRepo) GetPersonalWorkspaceByID(_ context.Context, workspaceID string) (store.WorkspaceRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.WorkspaceRecord{}, store.ErrDatabaseUnavailable
	}
	ws, ok := f.workspaces[workspaceID]
	if !ok {
		return store.WorkspaceRecord{}, store.ErrNotFound
	}
	return ws, nil
}

func (f *fakeRepo) ExistsPreviewSlugInTeam(_ context.Context, teamID, slug string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return false, store.ErrDatabaseUnavailable
	}
	for _, c := range f.arenaCands {
		if c.TeamID == teamID && c.PreviewRouteSlug == slug {
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeRepo) CreateWorkspaceIDESession(_ context.Context, params store.CreateWorkspaceIDESessionParams) (store.WorkspaceIDESessionRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.WorkspaceIDESessionRecord{}, store.ErrDatabaseUnavailable
	}
	now := time.Now().UTC()
	rec := store.WorkspaceIDESessionRecord{
		ID:              f.nextUUID(),
		TeamID:          params.TeamID,
		WorkspaceID:     params.WorkspaceID,
		MemberID:        params.MemberID,
		ClientKind:      params.ClientKind,
		TokenHash:       params.TokenHash,
		ExternalTokenID: params.ExternalTokenID,
		SSHPublicKey:    params.SSHPublicKey,
		ExpiresAt:       params.ExpiresAt,
		CreatedAt:       now,
	}
	f.ideSessions[rec.ID] = rec
	return rec, nil
}

func (f *fakeRepo) RevokeWorkspaceIDESession(_ context.Context, teamID, workspaceID, sessionID string) (store.WorkspaceIDESessionRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.WorkspaceIDESessionRecord{}, store.ErrDatabaseUnavailable
	}
	s, ok := f.ideSessions[sessionID]
	if !ok || s.TeamID != teamID || s.WorkspaceID != workspaceID {
		return store.WorkspaceIDESessionRecord{}, store.ErrNotFound
	}
	if s.RevokedAt == nil {
		now := time.Now().UTC()
		s.RevokedAt = &now
		f.ideSessions[s.ID] = s
	}
	return s, nil
}

func defaultNonEmptyFake(val, fallback string) string {
	if val != "" {
		return val
	}
	return fallback
}

func (f *fakeRepo) GetGitRepositoryByID(_ context.Context, repoID string) (store.GitRepoRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.GitRepoRecord{}, store.ErrDatabaseUnavailable
	}
	r, ok := f.repos[repoID]
	if !ok {
		return store.GitRepoRecord{}, store.ErrNotFound
	}
	return r, nil
}

func (f *fakeRepo) SetGitRepositoryCIWebhookSecret(_ context.Context, teamID, repoID, encryptedSecret string) (store.GitRepoRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.GitRepoRecord{}, store.ErrDatabaseUnavailable
	}
	r, ok := f.repos[repoID]
	if !ok || r.TeamID != teamID {
		return store.GitRepoRecord{}, store.ErrNotFound
	}
	r.EncryptedCIWebhookSecret = encryptedSecret
	f.repos[repoID] = r
	return r, nil
}

func (f *fakeRepo) FindOpenArenaCandidatesByBranch(_ context.Context, teamID, branchName string) ([]store.OpenArenaCandidateMatch, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.OpenArenaCandidateMatch
	for _, c := range f.arenaCands {
		if c.TeamID != teamID || c.BranchName != branchName || c.Status == "eliminated" {
			continue
		}
		topic, ok := f.arenaTopics[c.TopicID]
		if !ok || topic.Status != "open" {
			continue
		}
		out = append(out, store.OpenArenaCandidateMatch{
			Candidate:   f.hydrateCandidateMember(c),
			TopicRepoID: topic.RepoID,
		})
	}
	slices.SortFunc(out, func(a, b store.OpenArenaCandidateMatch) int {
		if cmp := b.Candidate.CreatedAt.Compare(a.Candidate.CreatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.Candidate.ID, b.Candidate.ID)
	})
	return out, nil
}

func (f *fakeRepo) GetArenaCandidateByTopicAndBranch(_ context.Context, teamID, topicID, branchName string) (store.ArenaCandidateRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ArenaCandidateRecord{}, store.ErrDatabaseUnavailable
	}
	for _, c := range f.arenaCands {
		if c.TeamID == teamID && c.TopicID == topicID && c.BranchName == branchName {
			return f.hydrateCandidateMember(c), nil
		}
	}
	return store.ArenaCandidateRecord{}, store.ErrNotFound
}

func (f *fakeRepo) ListQAPreviewCandidates(_ context.Context, teamID string) ([]store.QAPreviewCandidateRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.QAPreviewCandidateRecord
	for _, c := range f.arenaCands {
		if c.TeamID != teamID || (c.Status != "ready" && c.Status != "exploring") {
			continue
		}
		topic, ok := f.arenaTopics[c.TopicID]
		if !ok || topic.Status != "open" {
			continue
		}
		hydrated := f.hydrateCandidateMember(c)
		wsStatus := ""
		if c.WorkspaceID != "" {
			if ws, wsOK := f.workspaces[c.WorkspaceID]; wsOK {
				wsStatus = ws.Status
			}
		}
		var arts []store.PreviewArtifactRecord
		for _, a := range f.arenaArts {
			if a.TeamID == teamID && a.CandidateID == c.ID {
				arts = append(arts, a)
			}
		}
		slices.SortFunc(arts, func(a, b store.PreviewArtifactRecord) int {
			if b.CreatedAt.After(a.CreatedAt) {
				return 1
			}
			if a.CreatedAt.After(b.CreatedAt) {
				return -1
			}
			return strings.Compare(a.ID, b.ID)
		})
		var openBugs int32
		for _, bug := range f.bugReports {
			if bug.TeamID != teamID {
				continue
			}
			task, tOK := f.tasks[bug.TaskID]
			if !tOK || task.Status == "done" {
				continue
			}
			if bug.CandidateID == c.ID || (bug.CandidateID == "" && bug.BranchName != "" && bug.BranchName == c.BranchName) {
				openBugs++
			}
		}
		out = append(out, store.QAPreviewCandidateRecord{
			CandidateID:       c.ID,
			TeamID:            c.TeamID,
			TopicID:           c.TopicID,
			TopicTitle:        topic.Title,
			RepoID:            topic.RepoID,
			MemberID:          c.MemberID,
			MemberDisplayName: hydrated.MemberDisplayName,
			BranchName:        c.BranchName,
			Label:             c.Label,
			WorkspaceID:       c.WorkspaceID,
			WorkspaceStatus:   wsStatus,
			PreviewRouteSlug:  c.PreviewRouteSlug,
			CandidateStatus:   c.Status,
			OpenBugCount:      openBugs,
			Artifacts:         arts,
			CreatedAt:         c.CreatedAt,
			UpdatedAt:         c.UpdatedAt,
		})
	}
	slices.SortFunc(out, func(a, b store.QAPreviewCandidateRecord) int {
		if cmp := b.UpdatedAt.Compare(a.UpdatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.CandidateID, b.CandidateID)
	})
	return out, nil
}

func (f *fakeRepo) CreateBugReportWithTask(_ context.Context, params store.CreateBugReportParams) (store.BugReportRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.BugReportRecord{}, store.ErrDatabaseUnavailable
	}
	if params.RepoID != "" {
		repo, ok := f.repos[params.RepoID]
		if !ok || repo.TeamID != params.TeamID {
			return store.BugReportRecord{}, store.ErrNotFound
		}
	}
	branchName := params.BranchName
	if params.CandidateID != "" {
		cand, ok := f.arenaCands[params.CandidateID]
		if !ok || cand.TeamID != params.TeamID {
			return store.BugReportRecord{}, store.ErrNotFound
		}
		if branchName == "" {
			branchName = cand.BranchName
		}
	}

	f.taskSeq[params.TeamID]++
	now := time.Now().UTC()
	task := store.TaskCardRecord{
		ID:                f.nextUUID(),
		TeamID:            params.TeamID,
		RepoID:            params.RepoID,
		SeqNumber:         f.taskSeq[params.TeamID],
		Title:             params.Title,
		Description:       params.Description,
		Kind:              "bug",
		Status:            "todo",
		Priority:          defaultNonEmptyFake(params.Priority, "medium"),
		BranchName:        branchName,
		PRStatus:          "none",
		CreatedByMemberID: params.ReporterMemberID,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	f.tasks[task.ID] = task

	reporterName := ""
	for _, m := range f.members {
		if m.ID == params.ReporterMemberID {
			reporterName = m.DisplayName
			break
		}
	}

	bug := store.BugReportRecord{
		ID:                  f.nextUUID(),
		TeamID:              params.TeamID,
		TaskID:              task.ID,
		CandidateID:         params.CandidateID,
		ReporterMemberID:    params.ReporterMemberID,
		ReporterDisplayName: reporterName,
		PreviewURL:          params.PreviewURL,
		BranchName:          branchName,
		CommitSHA:           params.CommitSHA,
		Viewport:            params.Viewport,
		UserAgent:           params.UserAgent,
		ReproSteps:          params.ReproSteps,
		ScreenshotDataURL:   params.ScreenshotDataURL,
		AnnotationsJSON:     defaultNonEmptyFake(params.AnnotationsJSON, "[]"),
		ConsoleErrorsJSON:   defaultNonEmptyFake(params.ConsoleErrorsJSON, "[]"),
		NetworkErrorsJSON:   defaultNonEmptyFake(params.NetworkErrorsJSON, "[]"),
		ReplayEventsJSON:    defaultNonEmptyFake(params.ReplayEventsJSON, "[]"),
		ReplayDurationMs:    params.ReplayDurationMs,
		ReplayEventCount:    params.ReplayEventCount,
		ReplaySummary:       params.ReplaySummary,
		AIFixStatus:         "none",
		CreatedAt:           now,
		TaskSeqNumber:       task.SeqNumber,
		TaskTitle:           task.Title,
		TaskDescription:     task.Description,
		TaskStatus:          task.Status,
		TaskPriority:        task.Priority,
		TaskRepoID:          task.RepoID,
	}
	f.bugReports[bug.ID] = bug
	return bug, nil
}

func (f *fakeRepo) ListBugReports(_ context.Context, teamID string) ([]store.BugReportRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.BugReportRecord
	for _, b := range f.bugReports {
		if b.TeamID == teamID {
			if t, ok := f.tasks[b.TaskID]; ok {
				b.TaskStatus = t.Status
				b.TaskTitle = t.Title
				b.TaskPriority = t.Priority
				b.TaskRepoID = t.RepoID
			}
			b.ReplayEventsJSON = "[]"
			out = append(out, b)
		}
	}
	slices.SortFunc(out, func(a, b store.BugReportRecord) int {
		if cmp := b.CreatedAt.Compare(a.CreatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) GetBugReport(_ context.Context, teamID, bugID string) (store.BugReportRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.BugReportRecord{}, store.ErrDatabaseUnavailable
	}
	b, ok := f.bugReports[bugID]
	if !ok || b.TeamID != teamID {
		return store.BugReportRecord{}, store.ErrNotFound
	}
	if t, tOK := f.tasks[b.TaskID]; tOK {
		b.TaskStatus = t.Status
		b.TaskTitle = t.Title
		b.TaskPriority = t.Priority
		b.TaskRepoID = t.RepoID
	}
	return b, nil
}

func (f *fakeRepo) GetBugReportByTask(_ context.Context, teamID, taskID string) (store.BugReportRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.BugReportRecord{}, store.ErrDatabaseUnavailable
	}
	var matches []store.BugReportRecord
	for _, b := range f.bugReports {
		if b.TeamID == teamID && b.TaskID == taskID {
			if t, tOK := f.tasks[b.TaskID]; tOK {
				b.TaskStatus = t.Status
				b.TaskTitle = t.Title
				b.TaskPriority = t.Priority
				b.TaskRepoID = t.RepoID
			}
			matches = append(matches, b)
		}
	}
	if len(matches) == 0 {
		return store.BugReportRecord{}, store.ErrNotFound
	}
	slices.SortFunc(matches, func(a, b store.BugReportRecord) int {
		if cmp := b.CreatedAt.Compare(a.CreatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID, b.ID)
	})
	return matches[0], nil
}

func (f *fakeRepo) ReserveBugAIFix(_ context.Context, teamID, bugID string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, ok := f.bugReports[bugID]
	if !ok || b.TeamID != teamID {
		return "", store.ErrNotFound
	}
	if f.aiFixDispatch == nil {
		f.aiFixDispatch = make(map[string]string)
	}
	if f.aiFixDispatch[bugID] != "" || b.AIFixStatus == "running" {
		return "", store.ErrConflict
	}
	id := f.nextUUID()
	f.aiFixDispatch[bugID] = id
	return id, nil
}

func (f *fakeRepo) ReleaseBugAIFixReservation(_ context.Context, _, bugID, dispatchID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.aiFixDispatch[bugID] == dispatchID {
		delete(f.aiFixDispatch, bugID)
	}
	return nil
}

func (f *fakeRepo) UpdateBugReportAIFix(_ context.Context, params store.UpdateBugReportAIFixParams) (store.BugReportRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.BugReportRecord{}, store.ErrDatabaseUnavailable
	}
	b, ok := f.bugReports[params.BugID]
	if !ok || b.TeamID != params.TeamID {
		return store.BugReportRecord{}, store.ErrNotFound
	}
	if b.AIFixStatus == "running" || f.aiFixDispatch[b.ID] != params.DispatchID {
		return store.BugReportRecord{}, store.ErrConflict
	}
	delete(f.aiFixDispatch, b.ID)
	b.AIFixStatus = params.Status
	b.AIFixBranch = params.BranchName
	b.AIFixWorkspaceID = params.WorkspaceID
	b.AIFixHarness = params.Harness
	b.AIFixPromptSummary = params.PromptSummary
	b.AIFixTriggeredByMemberID = params.TriggeredByMemberID
	b.AIFixTriggeredByName = f.memberDisplayNameLocked(params.TriggeredByMemberID)
	ts := params.TriggeredAt.UTC()
	b.AIFixTriggeredAt = &ts
	f.bugReports[b.ID] = b
	if t, tOK := f.tasks[b.TaskID]; tOK {
		t.BranchName = params.BranchName
		if params.WorkspaceID != "" {
			t.WorkspaceID = params.WorkspaceID
		}
		if t.Status == "todo" {
			t.Status = "in_progress"
		}
		f.tasks[t.ID] = t
		b.TaskStatus = t.Status
		b.TaskTitle = t.Title
		b.TaskPriority = t.Priority
		b.TaskRepoID = t.RepoID
	}
	return b, nil
}

func (f *fakeRepo) UpdateBugReportAIFixStatus(_ context.Context, params store.UpdateBugReportAIFixStatusParams) (store.BugReportRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.BugReportRecord{}, store.ErrDatabaseUnavailable
	}
	b, ok := f.bugReports[params.BugID]
	if !ok || b.TeamID != params.TeamID {
		return store.BugReportRecord{}, store.ErrNotFound
	}
	b.AIFixStatus = params.Status
	if params.HasPreviewURL {
		b.AIFixPreviewURL = params.PreviewURL
	}
	f.bugReports[b.ID] = b
	if t, tOK := f.tasks[b.TaskID]; tOK {
		b.TaskStatus = t.Status
		b.TaskTitle = t.Title
		b.TaskPriority = t.Priority
		b.TaskRepoID = t.RepoID
	}
	return b, nil
}

func clonePipelineRun(r store.PipelineRunRecord) store.PipelineRunRecord {
	stages := make([]store.PipelineStageRecord, len(r.Stages))
	copy(stages, r.Stages)
	r.Stages = stages
	return r
}

func (f *fakeRepo) ListPipelineRuns(_ context.Context, teamID string) ([]store.PipelineRunRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.PipelineRunRecord
	for _, r := range f.pipelineRuns {
		if r.TeamID == teamID {
			out = append(out, clonePipelineRun(r))
		}
	}
	slices.SortFunc(out, func(a, b store.PipelineRunRecord) int {
		if cmp := b.CreatedAt.Compare(a.CreatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) GetPipelineRun(_ context.Context, teamID, runID string) (store.PipelineRunRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.PipelineRunRecord{}, store.ErrDatabaseUnavailable
	}
	r, ok := f.pipelineRuns[runID]
	if !ok || r.TeamID != teamID {
		return store.PipelineRunRecord{}, store.ErrNotFound
	}
	return clonePipelineRun(r), nil
}

func (f *fakeRepo) CreatePipelineRun(_ context.Context, params store.CreatePipelineRunParams) (store.PipelineRunRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.PipelineRunRecord{}, store.ErrDatabaseUnavailable
	}
	if params.RepoID != "" {
		repo, ok := f.repos[params.RepoID]
		if !ok || repo.TeamID != params.TeamID {
			return store.PipelineRunRecord{}, store.ErrNotFound
		}
	}
	now := time.Now().UTC()
	runID := f.nextUUID()
	stages := make([]store.PipelineStageRecord, 0, len(params.Stages))
	for _, st := range params.Stages {
		stages = append(stages, store.PipelineStageRecord{
			ID:           f.nextUUID(),
			RunID:        runID,
			StageKey:     st.StageKey,
			Label:        st.Label,
			Position:     st.Position,
			Status:       defaultNonEmptyFake(st.Status, "pending"),
			Summary:      st.Summary,
			RawLog:       st.RawLog,
			MetadataJSON: defaultNonEmptyFake(st.MetadataJSON, "{}"),
			UpdatedAt:    now,
		})
	}
	rec := store.PipelineRunRecord{
		ID:                  runID,
		TeamID:              params.TeamID,
		RepoID:              params.RepoID,
		BranchName:          params.BranchName,
		BaseBranch:          defaultNonEmptyFake(params.BaseBranch, "main"),
		CommitSHA:           params.CommitSHA,
		Status:              store.ComputePipelineRunStatus(stages),
		TriggerSource:       defaultNonEmptyFake(params.TriggerSource, "manual"),
		RawConfigYAML:       params.RawConfigYAML,
		TriggeredByMemberID: params.TriggeredByMemberID,
		Stages:              stages,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	f.pipelineRuns[runID] = rec
	return clonePipelineRun(rec), nil
}

func (f *fakeRepo) UpdatePipelineStage(_ context.Context, params store.UpdatePipelineStageParams) (store.PipelineRunRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.PipelineRunRecord{}, store.ErrDatabaseUnavailable
	}
	run, ok := f.pipelineRuns[params.RunID]
	if !ok || run.TeamID != params.TeamID {
		return store.PipelineRunRecord{}, store.ErrNotFound
	}
	now := time.Now().UTC()
	found := false
	for i := range run.Stages {
		if run.Stages[i].ID == params.StageID {
			if params.HasStatus {
				run.Stages[i].Status = params.Status
			}
			if params.HasSummary {
				run.Stages[i].Summary = params.Summary
			}
			if params.HasRawLog {
				run.Stages[i].RawLog = params.RawLog
			}
			if params.HasMetadataJSON {
				run.Stages[i].MetadataJSON = defaultNonEmptyFake(params.MetadataJSON, "{}")
			}
			run.Stages[i].UpdatedAt = now
			found = true
			break
		}
	}
	if !found {
		return store.PipelineRunRecord{}, store.ErrNotFound
	}
	run.Status = store.ComputePipelineRunStatus(run.Stages)
	run.UpdatedAt = now
	f.pipelineRuns[run.ID] = run
	return clonePipelineRun(run), nil
}

func (f *fakeRepo) UpdatePipelineStageByKey(_ context.Context, params store.UpdatePipelineStageByKeyParams) (store.PipelineRunRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.PipelineRunRecord{}, store.ErrDatabaseUnavailable
	}
	run, ok := f.pipelineRuns[params.RunID]
	if !ok || run.TeamID != params.TeamID {
		return store.PipelineRunRecord{}, store.ErrNotFound
	}
	now := time.Now().UTC()
	found := false
	for i := range run.Stages {
		if run.Stages[i].StageKey == params.StageKey {
			run.Stages[i].Status = defaultNonEmptyFake(params.Status, "pending")
			run.Stages[i].Summary = params.Summary
			run.Stages[i].RawLog = params.RawLog
			run.Stages[i].MetadataJSON = defaultNonEmptyFake(params.MetadataJSON, "{}")
			run.Stages[i].UpdatedAt = now
			found = true
			break
		}
	}
	if !found {
		return store.PipelineRunRecord{}, store.ErrNotFound
	}
	run.Status = store.ComputePipelineRunStatus(run.Stages)
	run.UpdatedAt = now
	f.pipelineRuns[run.ID] = run
	return clonePipelineRun(run), nil
}

func (f *fakeRepo) CreateDCOCheckResult(_ context.Context, params store.CreateDCOCheckResultParams) (store.DCOCheckResultRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.DCOCheckResultRecord{}, store.ErrDatabaseUnavailable
	}
	rec := store.DCOCheckResultRecord{
		CommitSHA:           params.CommitSHA,
		ID:                  f.nextUUID(),
		TeamID:              params.TeamID,
		RepoID:              params.RepoID,
		RunID:               params.RunID,
		BranchName:          params.BranchName,
		BaseBranch:          defaultNonEmptyFake(params.BaseBranch, "main"),
		Passed:              params.Passed,
		TotalCommits:        params.TotalCommits,
		UnsignedCommitsJSON: defaultNonEmptyFake(params.UnsignedCommitsJSON, "[]"),
		CheckedAt:           time.Now().UTC(),
	}
	f.dcoChecks[rec.ID] = rec
	return rec, nil
}

func (f *fakeRepo) ListDCOCheckResults(_ context.Context, teamID string) ([]store.DCOCheckResultRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.DCOCheckResultRecord
	for _, r := range f.dcoChecks {
		if r.TeamID == teamID {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b store.DCOCheckResultRecord) int {
		if cmp := b.CheckedAt.Compare(a.CheckedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}
