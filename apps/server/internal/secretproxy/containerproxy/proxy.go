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

	var method, endpoint string
	var body io.Reader

	switch req.Action {
	case ActionLogs:
		tail := req.TailLines
		if tail <= 0 || tail > 500 {
			tail = 100
		}
		method = http.MethodGet
		endpoint = fmt.Sprintf("%s/containers/%s/logs?stdout=1&stderr=1&tail=%d", baseURL, req.ContainerName, tail)
	case ActionInspectHealth:
		method = http.MethodGet
		endpoint = fmt.Sprintf("%s/containers/%s/json", baseURL, req.ContainerName)
	case ActionRestart:
		method = http.MethodPost
		endpoint = fmt.Sprintf("%s/containers/%s/restart?t=10", baseURL, req.ContainerName)
	case ActionRollingUpdate:
		method = http.MethodPost
		endpoint = fmt.Sprintf("%s/services/%s/update", baseURL, req.ContainerName)
		payload, _ := json.Marshal(map[string]string{"imageTag": strings.TrimSpace(req.ImageTag)})
		body = bytes.NewReader(payload)
	default:
		return ActionResult{}, fmt.Errorf("%w: unsupported action", ErrInvalidRequest)
	}

	httpReq, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return ActionResult{}, fmt.Errorf("%w: build container request failed", ErrSourceUnavailable)
	}
	if body != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}

	resp, err := e.client.Do(httpReq)
	if err != nil {
		return ActionResult{}, fmt.Errorf("%w: container runtime unreachable", ErrSourceUnavailable)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	rawBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return ActionResult{}, fmt.Errorf("%w: container runtime returned status %d", ErrSourceUnavailable, resp.StatusCode)
	}

	return ActionResult{
		Status: "ok",
		Output: string(rawBody),
	}, nil
}
