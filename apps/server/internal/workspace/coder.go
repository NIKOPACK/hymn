// Package workspace manages My Desk workspace lifecycle and memory sleep/limits via Coder.
package workspace

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/harness"
	"github.com/hymn-dev/hymn/apps/server/internal/modelauth"
)

// DefaultCoderTemplateName is the fallback Coder template name used when CODER_TEMPLATE_ID is unset.
const DefaultCoderTemplateName = "hymn-my-desk"

// ErrWorkspaceBackendUnavailable indicates the Coder orchestrator is unconfigured or unreachable.
var ErrWorkspaceBackendUnavailable = errors.New("workspace: coder backend unavailable")

// ProvisionRequest describes inputs required to provision a Coder My Desk workspace.
type ProvisionRequest struct {
	TeamID                    string
	MemberID                  string
	WorkspaceID               string
	Name                      string
	RepoRemoteURL             string
	BranchName                string
	BlueprintPreset           string
	BlueprintLanguageStacks   []string
	BlueprintExposedPorts     []int32
	BlueprintAIToolsJSON      string
	BlueprintSharedCachePaths []string
	ClonedFromSnapshotID      string
	SnapshotCommitSHA         string
	SnapshotBundleB64         string
	CPUMillicores             int32
	MemoryMB                  int32
	IdleTimeoutMinutes        int32
	HarnessSpec               harness.LaunchEnvSpec
}

// InstanceStatus represents the provisioned or transitioned workspace state returned by Coder.
type InstanceStatus struct {
	ExternalWorkspaceID string
	Status              string
	HarnessURL          string
}

// StartRequest describes inputs required to wake/start a Coder workspace with fresh harness config.
type StartRequest struct {
	ExternalWorkspaceID string
	CPUMillicores       int32
	MemoryMB            int32
	IdleTimeoutMinutes  int32
	HarnessSpec         harness.LaunchEnvSpec
}

// LimitsUpdate captures CPU, RAM, and idle-timeout quota updates for Coder.
type LimitsUpdate struct {
	CPUMillicores      int32
	MemoryMB           int32
	IdleTimeoutMinutes int32
	Running            bool
}

// Adapter abstracts container workspace orchestration (Coder Docker/K8s).
type Adapter interface {
	Provision(ctx context.Context, req ProvisionRequest) (InstanceStatus, error)
	Start(ctx context.Context, req StartRequest) (InstanceStatus, error)
	Sleep(ctx context.Context, externalWorkspaceID string) error
	Stop(ctx context.Context, externalWorkspaceID string) error
	UpdateLimits(ctx context.Context, externalWorkspaceID string, limits LimitsUpdate) error
}

// IsValidUUID reports whether raw is a canonical 36-character hex UUID.
func IsValidUUID(raw string) bool {
	s := strings.TrimSpace(raw)
	if len(s) != 36 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
			continue
		}
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !isHex {
			return false
		}
	}
	return true
}

// ValidateTemplateName validates a Coder template name before path escaping and lookup.
func ValidateTemplateName(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 128 {
		return fmt.Errorf("invalid coder template name length")
	}
	if strings.ContainsAny(trimmed, " \t\r\n/\\?#") || strings.Contains(trimmed, "..") {
		return fmt.Errorf("invalid coder template name characters")
	}
	return nil
}

// CoderAdapter implements Adapter against Coder v2 REST API without mounting docker.sock in workspaces.
type CoderAdapter struct {
	baseURL            string
	sessionToken       string
	templateID         string
	templateName       string
	client             *http.Client
	mu                 sync.Mutex
	resolvedTemplateID string
}

// NewCoderAdapter constructs a CoderAdapter; empty baseURL or token fails closed on every call.
func NewCoderAdapter(baseURL, sessionToken, templateID, templateName string, client *http.Client) *CoderAdapter {
	cleanURL, err := modelauth.ValidateGatewayURL(baseURL)
	if err != nil {
		cleanURL = ""
	}
	trimmedID := strings.TrimSpace(templateID)
	if IsValidUUID(trimmedID) {
		trimmedID = strings.ToLower(trimmedID)
	}
	trimmedName := strings.TrimSpace(templateName)
	if trimmedName == "" {
		trimmedName = DefaultCoderTemplateName
	}
	return &CoderAdapter{
		baseURL:      cleanURL,
		sessionToken: strings.TrimSpace(sessionToken),
		templateID:   trimmedID,
		templateName: trimmedName,
		client:       modelauth.WrapHTTPClient(client, 5*time.Second, true),
	}
}

// Provision creates a new Coder workspace running T3 Code with hard CPU/memory limits.
func (a *CoderAdapter) Provision(ctx context.Context, req ProvisionRequest) (InstanceStatus, error) {
	if err := a.ensureConfigured(); err != nil {
		return InstanceStatus{}, err
	}

	templateID, err := a.resolveTemplateID(ctx)
	if err != nil {
		return InstanceStatus{}, err
	}

	baseMap := map[string]string{
		"repo_url":             req.RepoRemoteURL,
		"branch":               req.BranchName,
		"cpu_millicores":       strconv.FormatInt(int64(req.CPUMillicores), 10),
		"memory_mb":            strconv.FormatInt(int64(req.MemoryMB), 10),
		"idle_timeout_minutes": strconv.FormatInt(int64(req.IdleTimeoutMinutes), 10),
	}
	if strings.TrimSpace(req.BlueprintPreset) != "" {
		baseMap["hymn_blueprint_preset"] = strings.TrimSpace(req.BlueprintPreset)
	}
	if len(req.BlueprintLanguageStacks) > 0 {
		baseMap["hymn_blueprint_language_stacks"] = strings.Join(req.BlueprintLanguageStacks, ",")
	}
	if len(req.BlueprintExposedPorts) > 0 {
		portStrs := make([]string, 0, len(req.BlueprintExposedPorts))
		for _, p := range req.BlueprintExposedPorts {
			if p > 0 {
				portStrs = append(portStrs, strconv.FormatInt(int64(p), 10))
			}
		}
		if len(portStrs) > 0 {
			baseMap["hymn_blueprint_exposed_ports"] = strings.Join(portStrs, ",")
		}
	}
	if strings.TrimSpace(req.BlueprintAIToolsJSON) != "" {
		baseMap["hymn_blueprint_ai_tools"] = strings.TrimSpace(req.BlueprintAIToolsJSON)
	}
	if len(req.BlueprintSharedCachePaths) > 0 {
		baseMap["hymn_blueprint_shared_cache_paths"] = strings.Join(req.BlueprintSharedCachePaths, ",")
	}
	if strings.TrimSpace(req.ClonedFromSnapshotID) != "" {
		baseMap["hymn_cloned_from_snapshot_id"] = strings.TrimSpace(req.ClonedFromSnapshotID)
	}
	if strings.TrimSpace(req.SnapshotCommitSHA) != "" {
		baseMap["hymn_snapshot_commit_sha"] = strings.TrimSpace(req.SnapshotCommitSHA)
	}
	if strings.TrimSpace(req.SnapshotBundleB64) != "" {
		baseMap["hymn_snapshot_bundle_b64"] = strings.TrimSpace(req.SnapshotBundleB64)
	}
	richParams := buildHarnessRichParams(req.HarnessSpec, baseMap)

	payload := map[string]any{
		"name":                  sanitizeCoderName(req.Name, req.WorkspaceID),
		"template_id":           templateID,
		"ttl_ms":                int64(req.IdleTimeoutMinutes) * 60 * 1000,
		"automatic_updates":     "never",
		"rich_parameter_values": richParams,
	}

	var resp struct {
		ID string `json:"id"`
	}
	endpoint := a.baseURL + "/api/v2/organizations/default/members/me/workspaces"
	if err := a.doJSON(ctx, http.MethodPost, endpoint, payload, &resp); err != nil {
		if a.templateID == "" {
			a.mu.Lock()
			a.resolvedTemplateID = ""
			a.mu.Unlock()
		}
		return InstanceStatus{}, err
	}
	if resp.ID == "" {
		return InstanceStatus{}, fmt.Errorf("%w: coder returned empty workspace id", ErrWorkspaceBackendUnavailable)
	}

	return InstanceStatus{
		ExternalWorkspaceID: resp.ID,
		Status:              "running",
		HarnessURL:          fmt.Sprintf("%s/@me/%s/apps/t3-code", a.baseURL, resp.ID),
	}, nil
}

func (a *CoderAdapter) resolveTemplateID(ctx context.Context) (string, error) {
	if a.templateID != "" {
		if !IsValidUUID(a.templateID) {
			return "", fmt.Errorf("%w: configured coder template_id must be a valid UUID", ErrWorkspaceBackendUnavailable)
		}
		return a.templateID, nil
	}

	a.mu.Lock()
	cached := a.resolvedTemplateID
	a.mu.Unlock()
	if cached != "" {
		return cached, nil
	}

	if err := ValidateTemplateName(a.templateName); err != nil {
		return "", fmt.Errorf("%w: %w", ErrWorkspaceBackendUnavailable, err)
	}

	var tpl struct {
		ID string `json:"id"`
	}
	endpoint := fmt.Sprintf("%s/api/v2/organizations/default/templates/%s", a.baseURL, url.PathEscape(a.templateName))
	if err := a.doJSON(ctx, http.MethodGet, endpoint, nil, &tpl); err != nil {
		return "", err
	}
	id := strings.TrimSpace(tpl.ID)
	if !IsValidUUID(id) {
		return "", fmt.Errorf("%w: coder template lookup returned invalid UUID", ErrWorkspaceBackendUnavailable)
	}
	normalized := strings.ToLower(id)

	a.mu.Lock()
	a.resolvedTemplateID = normalized
	a.mu.Unlock()
	return normalized, nil
}

// Start wakes or starts an existing Coder workspace with refreshed harness policy and virtual key.
func (a *CoderAdapter) Start(ctx context.Context, req StartRequest) (InstanceStatus, error) {
	if err := a.ensureConfigured(); err != nil {
		return InstanceStatus{}, err
	}
	extID := strings.TrimSpace(req.ExternalWorkspaceID)
	if extID == "" {
		return InstanceStatus{}, fmt.Errorf("%w: missing external workspace id", ErrWorkspaceBackendUnavailable)
	}
	baseParams := map[string]string{}
	if req.CPUMillicores > 0 {
		baseParams["cpu_millicores"] = strconv.FormatInt(int64(req.CPUMillicores), 10)
	}
	if req.MemoryMB > 0 {
		baseParams["memory_mb"] = strconv.FormatInt(int64(req.MemoryMB), 10)
	}
	if req.IdleTimeoutMinutes > 0 {
		baseParams["idle_timeout_minutes"] = strconv.FormatInt(int64(req.IdleTimeoutMinutes), 10)
	}
	richParams := buildHarnessRichParams(req.HarnessSpec, baseParams)
	if err := a.triggerBuild(ctx, extID, "start", richParams); err != nil {
		return InstanceStatus{}, err
	}
	if req.IdleTimeoutMinutes > 0 {
		if err := a.updateTTL(ctx, extID, req.IdleTimeoutMinutes); err != nil {
			return InstanceStatus{}, err
		}
	}
	return InstanceStatus{
		ExternalWorkspaceID: extID,
		Status:              "running",
		HarnessURL:          fmt.Sprintf("%s/@me/%s/apps/t3-code", a.baseURL, extID),
	}, nil
}

// Sleep stops the Coder workspace container (0 MB RAM) while preserving persistent volumes.
func (a *CoderAdapter) Sleep(ctx context.Context, externalWorkspaceID string) error {
	if err := a.ensureConfigured(); err != nil {
		return err
	}
	if strings.TrimSpace(externalWorkspaceID) == "" {
		return fmt.Errorf("%w: missing external workspace id", ErrWorkspaceBackendUnavailable)
	}
	return a.triggerBuild(ctx, externalWorkspaceID, "stop", nil)
}

// Stop halts a Coder workspace.
func (a *CoderAdapter) Stop(ctx context.Context, externalWorkspaceID string) error {
	return a.Sleep(ctx, externalWorkspaceID)
}

// CheckAvailable verifies Coder is configured and reachable.
func (a *CoderAdapter) CheckAvailable(ctx context.Context) error {
	if err := a.ensureConfigured(); err != nil {
		return err
	}
	endpoint := fmt.Sprintf("%s/api/v2/users/me", a.baseURL)
	return a.doJSON(ctx, http.MethodGet, endpoint, nil, nil)
}

// UpdateLimits synchronizes idle TTL and (when running) CPU/memory limits to Coder.
func (a *CoderAdapter) UpdateLimits(ctx context.Context, externalWorkspaceID string, limits LimitsUpdate) error {
	if err := a.ensureConfigured(); err != nil {
		return err
	}
	extID := strings.TrimSpace(externalWorkspaceID)
	if extID == "" {
		return fmt.Errorf("%w: missing external workspace id", ErrWorkspaceBackendUnavailable)
	}
	if err := a.updateTTL(ctx, extID, limits.IdleTimeoutMinutes); err != nil {
		return err
	}
	if limits.Running {
		richParams := mapToSortedRichParams(map[string]string{
			"cpu_millicores":       strconv.FormatInt(int64(limits.CPUMillicores), 10),
			"memory_mb":            strconv.FormatInt(int64(limits.MemoryMB), 10),
			"idle_timeout_minutes": strconv.FormatInt(int64(limits.IdleTimeoutMinutes), 10),
		})
		if err := a.triggerBuild(ctx, extID, "start", richParams); err != nil {
			return err
		}
	}
	return nil
}

func (a *CoderAdapter) updateTTL(ctx context.Context, externalWorkspaceID string, idleTimeoutMinutes int32) error {
	endpoint := fmt.Sprintf("%s/api/v2/workspaces/%s/ttl", a.baseURL, externalWorkspaceID)
	payload := map[string]int64{"ttl_ms": int64(idleTimeoutMinutes) * 60 * 1000}
	return a.doJSON(ctx, http.MethodPut, endpoint, payload, nil)
}

func (a *CoderAdapter) triggerBuild(ctx context.Context, externalWorkspaceID, transition string, richParams []map[string]string) error {
	endpoint := fmt.Sprintf("%s/api/v2/workspaces/%s/builds", a.baseURL, externalWorkspaceID)
	payload := map[string]any{"transition": transition}
	if len(richParams) > 0 {
		payload["rich_parameter_values"] = richParams
	}
	return a.doJSON(ctx, http.MethodPost, endpoint, payload, nil)
}

func buildHarnessRichParams(spec harness.LaunchEnvSpec, base map[string]string) []map[string]string {
	merged := make(map[string]string, len(base)+len(spec.Env)+len(spec.SecretEnv)+6)
	for k, v := range base {
		merged[strings.ToLower(k)] = v
	}
	if spec.HarnessType != "" {
		merged["harness_type"] = spec.HarnessType
	}
	if spec.CredentialMountPolicy != "" {
		merged["credential_mount_policy"] = string(spec.CredentialMountPolicy)
	}
	if spec.VolumeName != "" {
		merged["credential_volume"] = spec.VolumeName
	}
	if spec.LockFile != "" {
		merged["credential_lock_file"] = spec.LockFile
	}
	merged["t3_allow_direct_login"] = strconv.FormatBool(spec.DirectLoginAllowed)
	// Coder reuses omitted parameters on a wake. Reset model routing and keys
	// before applying the current launch spec, including when a feature was disabled.
	for _, key := range []string{
		"hymn_local_llm_enabled", "hymn_local_llm_provider", "hymn_local_llm_base_url",
		"hymn_local_llm_model", "hymn_local_llm_air_gapped_fallback", "ollama_host",
		"hymn_air_gapped_fallback_active", "openai_base_url", "anthropic_base_url",
		"hymn_default_model", "openai_api_key", "anthropic_api_key", "litellm_virtual_key",
	} {
		merged[key] = ""
	}

	for k, v := range spec.Env {
		merged[strings.ToLower(k)] = v
	}
	for k, v := range spec.SecretEnv {
		merged[strings.ToLower(k)] = v
	}
	return mapToSortedRichParams(merged)
}

func mapToSortedRichParams(values map[string]string) []map[string]string {
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([]map[string]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, map[string]string{"name": k, "value": values[k]})
	}
	return out
}

func (a *CoderAdapter) ensureConfigured() error {
	if a.baseURL == "" || a.sessionToken == "" {
		return fmt.Errorf("%w: coder access URL or session token not configured", ErrWorkspaceBackendUnavailable)
	}
	return nil
}

func (a *CoderAdapter) doJSON(ctx context.Context, method, targetURL string, payload any, out any) error {
	var bodyReader io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("encode coder request: %w", err)
		}
		bodyReader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, targetURL, bodyReader)
	if err != nil {
		return fmt.Errorf("%w: build coder request", ErrWorkspaceBackendUnavailable)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Coder-Session-Token", a.sessionToken)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := a.client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: coder request failed", ErrWorkspaceBackendUnavailable)
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("%w: coder returned status %d", ErrWorkspaceBackendUnavailable, resp.StatusCode)
	}

	if out != nil {
		if err := json.NewDecoder(io.LimitReader(resp.Body, 128*1024)).Decode(out); err != nil {
			return fmt.Errorf("%w: decode coder response", ErrWorkspaceBackendUnavailable)
		}
	}
	return nil
}

func sanitizeCoderName(name, fallbackID string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if b.Len() > 0 {
			b.WriteByte('-')
		}
		if b.Len() >= 24 {
			break
		}
	}
	prefix := strings.Trim(b.String(), "-")
	if prefix == "" {
		prefix = "desk"
	}
	suffix := fallbackID
	if len(suffix) > 6 {
		suffix = suffix[:6]
	}
	return prefix + "-" + suffix
}
