// Package containerproxy enforces allowlisted container actions and container-name scoping.
package containerproxy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/hymn-dev/hymn/apps/server/internal/modelauth"
)

var (
	// ErrInvalidRequest indicates invalid container action parameters.
	ErrInvalidRequest = errors.New("containerproxy: invalid request")
	// ErrPolicyBlocked indicates the requested container or action is forbidden by policy.
	ErrPolicyBlocked = errors.New("containerproxy: container action blocked by policy")
	// ErrSourceUnavailable indicates the container runtime control plane is unavailable.
	ErrSourceUnavailable = errors.New("containerproxy: container runtime unavailable")
)

var validContainerName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

// Action represents one of the 4 controlled container actions.
type Action string

// Supported allowlisted container actions.
const (
	ActionLogs          Action = "logs"
	ActionInspectHealth Action = "inspect_health"
	ActionRestart       Action = "restart"
	ActionRollingUpdate Action = "rolling_update"
)

// Verdict captures validated action parameters and ACL action class.
type Verdict struct {
	ContainerName string
	Action        Action
	ActionClass   string // "read" | "write"
}

// ActionRequest captures inputs to execute a controlled container action.
type ActionRequest struct {
	BaseURL       string
	ContainerName string
	Action        Action
	ImageTag      string
	TailLines     int32
}

// ActionResult captures controlled container action output.
type ActionResult struct {
	Status string
	Output string
}

// Executor executes validated container actions against the runtime backend.
type Executor interface {
	Execute(ctx context.Context, req ActionRequest) (ActionResult, error)
}

// ValidateImageTag validates and trims an image tag for rolling_update actions.
func ValidateImageTag(rawImageTag string) (string, error) {
	imageTag := strings.TrimSpace(rawImageTag)
	if imageTag == "" {
		return "", fmt.Errorf("%w: imageTag is required for rolling_update", ErrInvalidRequest)
	}
	for _, r := range imageTag {
		if unicode.IsSpace(r) || r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("%w: invalid imageTag for rolling_update", ErrInvalidRequest)
		}
	}
	return imageTag, nil
}

// ValidateAction validates the action enum, container name format, and allowedContainers allowlist.
func ValidateAction(containerName string, action Action, allowedContainers []string) (Verdict, error) {
	trimmedName := strings.TrimSpace(containerName)
	if !validContainerName.MatchString(trimmedName) || strings.Contains(trimmedName, "..") {
		return Verdict{}, fmt.Errorf("%w: invalid container name", ErrInvalidRequest)
	}

	var actionClass string
	switch action {
	case ActionLogs, ActionInspectHealth:
		actionClass = "read"
	case ActionRestart, ActionRollingUpdate:
		actionClass = "write"
	default:
		return Verdict{}, fmt.Errorf("%w: unsupported container action %q", ErrInvalidRequest, action)
	}

	if len(allowedContainers) == 0 || !slices.Contains(allowedContainers, trimmedName) {
		return Verdict{}, fmt.Errorf("%w: container %q is not in resource allowedContainers policy", ErrPolicyBlocked, trimmedName)
	}

	return Verdict{
		ContainerName: trimmedName,
		Action:        action,
		ActionClass:   actionClass,
	}, nil
}

// HTTPDockerExecutor implements Executor against a Docker-compatible HTTP API endpoint.
type HTTPDockerExecutor struct {
	client *http.Client
}

// NewHTTPDockerExecutor constructs an HTTPDockerExecutor with SSRF redirect protection and bounded timeout.
func NewHTTPDockerExecutor(client *http.Client) *HTTPDockerExecutor {
	return &HTTPDockerExecutor{
		client: modelauth.WrapHTTPClient(client, 10*time.Second, true),
	}
}

// Execute invokes the Docker Engine API when BaseURL is configured, or fails closed with ErrSourceUnavailable.
func (e *HTTPDockerExecutor) Execute(ctx context.Context, req ActionRequest) (ActionResult, error) {
	baseURL, err := modelauth.ValidateGatewayURL(req.BaseURL)
	if err != nil || baseURL == "" {
		return ActionResult{}, fmt.Errorf("%w: container runtime endpoint is not configured", ErrSourceUnavailable)
	}

	switch req.Action {
	case ActionLogs:
		tail := req.TailLines
		if tail <= 0 || tail > 500 {
			tail = 100
		}
		endpoint := fmt.Sprintf("%s/containers/%s/logs?stdout=1&stderr=1&tail=%d", baseURL, req.ContainerName, tail)
		rawBody, err := e.doDockerRequest(ctx, http.MethodGet, endpoint, nil, 64*1024)
		if err != nil {
			return ActionResult{}, err
		}
		return ActionResult{Status: "ok", Output: string(rawBody)}, nil

	case ActionInspectHealth:
		endpoint := fmt.Sprintf("%s/containers/%s/json", baseURL, req.ContainerName)
		rawBody, err := e.doDockerRequest(ctx, http.MethodGet, endpoint, nil, 256*1024)
		if err != nil {
			return ActionResult{}, err
		}
		projected, projErr := projectSafeContainerHealth(rawBody)
		if projErr != nil {
			return ActionResult{}, projErr
		}
		return ActionResult{Status: "ok", Output: projected}, nil

	case ActionRestart:
		endpoint := fmt.Sprintf("%s/containers/%s/restart?t=10", baseURL, req.ContainerName)
		rawBody, err := e.doDockerRequest(ctx, http.MethodPost, endpoint, nil, 64*1024)
		if err != nil {
			return ActionResult{}, err
		}
		return ActionResult{Status: "ok", Output: string(rawBody)}, nil

	case ActionRollingUpdate:
		return e.executeSwarmRollingUpdate(ctx, baseURL, req.ContainerName, req.ImageTag)

	default:
		return ActionResult{}, fmt.Errorf("%w: unsupported action", ErrInvalidRequest)
	}
}

func (e *HTTPDockerExecutor) doDockerRequest(ctx context.Context, method, endpoint string, body []byte, maxBytes int64) ([]byte, error) {
	var bodyReader io.Reader
	if body != nil {
		bodyReader = bytes.NewReader(body)
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, endpoint, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("%w: build container request failed", ErrSourceUnavailable)
	}
	if body != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}

	resp, err := e.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("%w: container runtime unreachable", ErrSourceUnavailable)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	rawBody, _ := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("%w: container runtime returned status %d", ErrSourceUnavailable, resp.StatusCode)
	}
	return rawBody, nil
}

type dockerHealthLogEntry struct {
	Start    string `json:"Start,omitempty"`
	End      string `json:"End,omitempty"`
	ExitCode int    `json:"ExitCode"`
	Output   string `json:"Output,omitempty"`
}

type dockerHealthSummary struct {
	Status        string                 `json:"Status,omitempty"`
	FailingStreak int                    `json:"FailingStreak,omitempty"`
	Log           []dockerHealthLogEntry `json:"Log,omitempty"`
}

type dockerStateSummary struct {
	Status     string               `json:"Status,omitempty"`
	Running    bool                 `json:"Running"`
	Paused     bool                 `json:"Paused"`
	Restarting bool                 `json:"Restarting"`
	OOMKilled  bool                 `json:"OOMKilled"`
	Dead       bool                 `json:"Dead"`
	ExitCode   int                  `json:"ExitCode"`
	Error      string               `json:"Error,omitempty"`
	StartedAt  string               `json:"StartedAt,omitempty"`
	FinishedAt string               `json:"FinishedAt,omitempty"`
	Health     *dockerHealthSummary `json:"Health,omitempty"`
}

type dockerInspectHealthProjection struct {
	ID           string             `json:"Id,omitempty"`
	Name         string             `json:"Name,omitempty"`
	RestartCount int                `json:"RestartCount"`
	State        dockerStateSummary `json:"State"`
}

func projectSafeContainerHealth(rawBody []byte) (string, error) {
	var parsed dockerInspectHealthProjection
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		return "", fmt.Errorf("%w: invalid container inspect response", ErrSourceUnavailable)
	}
	if strings.TrimSpace(parsed.ID) == "" && strings.TrimSpace(parsed.State.Status) == "" {
		return "", fmt.Errorf("%w: empty container health state", ErrSourceUnavailable)
	}
	if parsed.State.Health != nil && len(parsed.State.Health.Log) > 0 {
		logs := parsed.State.Health.Log
		if len(logs) > 3 {
			logs = logs[len(logs)-3:]
		}
		trimmed := make([]dockerHealthLogEntry, 0, len(logs))
		for _, entry := range logs {
			if len(entry.Output) > 256 {
				entry.Output = entry.Output[:256]
			}
			trimmed = append(trimmed, entry)
		}
		parsed.State.Health.Log = trimmed
	}
	out, err := json.Marshal(parsed)
	if err != nil {
		return "", fmt.Errorf("%w: encode projected container health", ErrSourceUnavailable)
	}
	return string(out), nil
}

func (e *HTTPDockerExecutor) executeSwarmRollingUpdate(ctx context.Context, baseURL, serviceName, rawImageTag string) (ActionResult, error) {
	imageTag, tagErr := ValidateImageTag(rawImageTag)
	if tagErr != nil {
		return ActionResult{}, tagErr
	}

	inspectEndpoint := fmt.Sprintf("%s/services/%s", baseURL, serviceName)
	rawService, err := e.doDockerRequest(ctx, http.MethodGet, inspectEndpoint, nil, 256*1024)
	if err != nil {
		return ActionResult{}, err
	}

	var svc struct {
		Version struct {
			Index uint64 `json:"Index"`
		} `json:"Version"`
		Spec map[string]any `json:"Spec"`
	}
	if decErr := json.Unmarshal(rawService, &svc); decErr != nil || svc.Version.Index == 0 || svc.Spec == nil {
		return ActionResult{}, fmt.Errorf("%w: invalid swarm service inspect response", ErrSourceUnavailable)
	}

	taskTemplate, ok := svc.Spec["TaskTemplate"].(map[string]any)
	if !ok {
		return ActionResult{}, fmt.Errorf("%w: swarm service missing TaskTemplate", ErrSourceUnavailable)
	}
	containerSpec, ok := taskTemplate["ContainerSpec"].(map[string]any)
	if !ok {
		return ActionResult{}, fmt.Errorf("%w: swarm service missing ContainerSpec", ErrSourceUnavailable)
	}
	existingImage, _ := containerSpec["Image"].(string)
	nextImage, imgErr := resolveUpdatedImageRef(existingImage, imageTag)
	if imgErr != nil {
		return ActionResult{}, imgErr
	}
	containerSpec["Image"] = nextImage

	specBytes, encErr := json.Marshal(svc.Spec)
	if encErr != nil {
		return ActionResult{}, fmt.Errorf("%w: marshal swarm service spec", ErrSourceUnavailable)
	}

	updateEndpoint := fmt.Sprintf("%s/services/%s/update?version=%d", baseURL, serviceName, svc.Version.Index)
	rawUpdateResp, err := e.doDockerRequest(ctx, http.MethodPost, updateEndpoint, specBytes, 64*1024)
	if err != nil {
		return ActionResult{}, err
	}

	var updateResp struct {
		Warnings []string `json:"Warnings"`
	}
	if len(rawUpdateResp) > 0 {
		_ = json.Unmarshal(rawUpdateResp, &updateResp)
	}
	summaryBytes, _ := json.Marshal(map[string]any{
		"service":  serviceName,
		"version":  svc.Version.Index,
		"image":    nextImage,
		"warnings": updateResp.Warnings,
	})
	return ActionResult{
		Status: "ok",
		Output: string(summaryBytes),
	}, nil
}

func resolveUpdatedImageRef(existingImage, imageTag string) (string, error) {
	if strings.Contains(imageTag, "/") || strings.Contains(imageTag, ":") {
		return imageTag, nil
	}
	base := strings.TrimSpace(existingImage)
	if atIdx := strings.Index(base, "@"); atIdx >= 0 {
		base = base[:atIdx]
	}
	lastSlash := strings.LastIndex(base, "/")
	lastColon := strings.LastIndex(base, ":")
	if lastColon > lastSlash {
		base = base[:lastColon]
	}
	if base == "" {
		return "", fmt.Errorf("%w: existing service image is empty; provide full image reference", ErrInvalidRequest)
	}
	return base + ":" + imageTag, nil
}
