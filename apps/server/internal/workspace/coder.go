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
	"strings"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/harness"
	"github.com/hymn-dev/hymn/apps/server/internal/modelauth"
)

// ErrWorkspaceBackendUnavailable indicates the Coder orchestrator is unconfigured or unreachable.
var ErrWorkspaceBackendUnavailable = errors.New("workspace: coder backend unavailable")

// ProvisionRequest describes inputs required to provision a Coder My Desk workspace.
type ProvisionRequest struct {
	TeamID             string
	MemberID           string
	WorkspaceID        string
	Name               string
	RepoRemoteURL      string
	BranchName         string
	CPUMillicores      int32
	MemoryMB           int32
	IdleTimeoutMinutes int32
	HarnessSpec        harness.LaunchEnvSpec
}

// InstanceStatus represents the provisioned or transitioned workspace state returned by Coder.
type InstanceStatus struct {
	ExternalWorkspaceID string
	Status              string
	HarnessURL          string
}

// Adapter abstracts container workspace orchestration (Coder Docker/K8s).
type Adapter interface {
	Provision(ctx context.Context, req ProvisionRequest) (InstanceStatus, error)
	Start(ctx context.Context, externalWorkspaceID string, harnessSpec harness.LaunchEnvSpec) (InstanceStatus, error)
	Sleep(ctx context.Context, externalWorkspaceID string) error
	Stop(ctx context.Context, externalWorkspaceID string) error
}

// CoderAdapter implements Adapter against Coder v2 REST API without mounting docker.sock in workspaces.
type CoderAdapter struct {
	baseURL      string
	sessionToken string
	client       *http.Client
}

// NewCoderAdapter constructs a CoderAdapter; empty baseURL or token fails closed on every call.
func NewCoderAdapter(baseURL, sessionToken string, client *http.Client) *CoderAdapter {
	cleanURL, err := modelauth.ValidateGatewayURL(baseURL)
	if err != nil {
		cleanURL = ""
	}
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	return &CoderAdapter{
		baseURL:      cleanURL,
		sessionToken: strings.TrimSpace(sessionToken),
		client:       client,
	}
}

// Provision creates a new Coder workspace running T3 Code with hard CPU/memory limits.
func (a *CoderAdapter) Provision(ctx context.Context, req ProvisionRequest) (InstanceStatus, error) {
	if err := a.ensureConfigured(); err != nil {
		return InstanceStatus{}, err
	}

	payload := map[string]any{
		"name":              sanitizeCoderName(req.Name, req.WorkspaceID),
		"template_id":       "hymn-my-desk",
		"ttl_ms":            int64(req.IdleTimeoutMinutes) * 60 * 1000,
		"automatic_updates": "never",
		"rich_parameter_values": []map[string]string{
			{"name": "repo_url", "value": req.RepoRemoteURL},
			{"name": "branch", "value": req.BranchName},
			{"name": "cpu_millicores", "value": fmt.Sprintf("%d", req.CPUMillicores)},
			{"name": "memory_mb", "value": fmt.Sprintf("%d", req.MemoryMB)},
			{"name": "harness_type", "value": req.HarnessSpec.HarnessType},
			{"name": "credential_mount_policy", "value": string(req.HarnessSpec.CredentialMountPolicy)},
			{"name": "credential_volume", "value": req.HarnessSpec.VolumeName},
		},
	}

	var resp struct {
		ID string `json:"id"`
	}
	endpoint := a.baseURL + "/api/v2/organizations/default/members/me/workspaces"
	if err := a.doJSON(ctx, http.MethodPost, endpoint, payload, &resp); err != nil {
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

// Start wakes or starts an existing Coder workspace.
func (a *CoderAdapter) Start(ctx context.Context, externalWorkspaceID string, _ harness.LaunchEnvSpec) (InstanceStatus, error) {
	if err := a.ensureConfigured(); err != nil {
		return InstanceStatus{}, err
	}
	if strings.TrimSpace(externalWorkspaceID) == "" {
		return InstanceStatus{}, fmt.Errorf("%w: missing external workspace id", ErrWorkspaceBackendUnavailable)
	}
	if err := a.triggerBuild(ctx, externalWorkspaceID, "start"); err != nil {
		return InstanceStatus{}, err
	}
	return InstanceStatus{
		ExternalWorkspaceID: externalWorkspaceID,
		Status:              "running",
		HarnessURL:          fmt.Sprintf("%s/@me/%s/apps/t3-code", a.baseURL, externalWorkspaceID),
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
	return a.triggerBuild(ctx, externalWorkspaceID, "stop")
}

// Stop halts a Coder workspace.
func (a *CoderAdapter) Stop(ctx context.Context, externalWorkspaceID string) error {
	return a.Sleep(ctx, externalWorkspaceID)
}

func (a *CoderAdapter) triggerBuild(ctx context.Context, externalWorkspaceID, transition string) error {
	endpoint := fmt.Sprintf("%s/api/v2/workspaces/%s/builds", a.baseURL, externalWorkspaceID)
	payload := map[string]string{"transition": transition}
	return a.doJSON(ctx, http.MethodPost, endpoint, payload, nil)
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
