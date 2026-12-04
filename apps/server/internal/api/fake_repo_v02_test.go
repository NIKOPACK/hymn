package api_test

import (
	"context"
	"path"
	"slices"
	"strings"
	"time"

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
		ID:               f.nextUUID(),
		TeamID:           params.TeamID,
		ResourceID:       params.ResourceID,
		MemberID:         params.MemberID,
		Kind:             params.Kind,
		Action:           params.Action,
		RequestSummary:   params.RequestSummary,
		Decision:         params.Decision,
		RewrittenSummary: params.RewrittenSummary,
		ErrorMessage:     params.ErrorMessage,
		DurationMS:       params.DurationMS,
		CreatedAt:        time.Now().UTC(),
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
