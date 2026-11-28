package modelauth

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
)

// ErrGatewayUnavailable indicates the LiteLLM gateway is unconfigured, unreachable, or unhealthy.
var ErrGatewayUnavailable = errors.New("modelauth: gateway unavailable")

// VirtualKeyRequest holds parameters for provisioning a scoped LiteLLM virtual key.
type VirtualKeyRequest struct {
	TeamID             string
	MemberID           string
	DefaultModel       string
	RPMLimit           int32
	MonthlyBudgetCents int32
}

// VirtualKeyGrant holds a provisioned virtual key issued by the gateway.
type VirtualKeyGrant struct {
	VirtualKey string
}

// GatewayAdapter abstracts LiteLLM gateway health checks and virtual key issuance.
type GatewayAdapter interface {
	CheckHealth(ctx context.Context, baseURL string) error
	IssueVirtualKey(ctx context.Context, baseURL string, req VirtualKeyRequest) (VirtualKeyGrant, error)
}

// LiteLLMAdapter implements GatewayAdapter over HTTP without exposing upstream master keys.
type LiteLLMAdapter struct {
	client    *http.Client
	masterKey string
}

// NewLiteLLMAdapter constructs a LiteLLMAdapter with a bounded HTTP client timeout.
func NewLiteLLMAdapter(client *http.Client, masterKey string) *LiteLLMAdapter {
	if client == nil {
		client = &http.Client{Timeout: 3 * time.Second}
	}
	return &LiteLLMAdapter{
		client:    client,
		masterKey: strings.TrimSpace(masterKey),
	}
}

// CheckHealth verifies the configured LiteLLM gateway responds cleanly on /health/liveliness.
func (a *LiteLLMAdapter) CheckHealth(ctx context.Context, baseURL string) error {
	cleanURL, err := ValidateGatewayURL(baseURL)
	if err != nil || cleanURL == "" {
		return fmt.Errorf("%w: gateway base URL is not configured", ErrGatewayUnavailable)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cleanURL+"/health/liveliness", nil)
	if err != nil {
		return fmt.Errorf("%w: build health request: %w", ErrGatewayUnavailable, err)
	}

	resp, err := a.client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: gateway request failed: %w", ErrGatewayUnavailable, err)
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("%w: gateway returned status %d", ErrGatewayUnavailable, resp.StatusCode)
	}

	return nil
}

// IssueVirtualKey requests a scoped virtual key from LiteLLM using the server master key.
func (a *LiteLLMAdapter) IssueVirtualKey(ctx context.Context, baseURL string, req VirtualKeyRequest) (VirtualKeyGrant, error) {
	cleanURL, err := ValidateGatewayURL(baseURL)
	if err != nil || cleanURL == "" {
		return VirtualKeyGrant{}, fmt.Errorf("%w: gateway base URL is not configured", ErrGatewayUnavailable)
	}
	if a.masterKey == "" {
		return VirtualKeyGrant{}, fmt.Errorf("%w: gateway master key is not configured", ErrGatewayUnavailable)
	}

	payload := map[string]any{
		"team_id": req.TeamID,
		"user_id": req.MemberID,
	}
	if req.DefaultModel != "" {
		payload["models"] = []string{req.DefaultModel}
	}
	if req.RPMLimit > 0 {
		payload["rpm_limit"] = req.RPMLimit
	}
	if req.MonthlyBudgetCents > 0 {
		payload["max_budget"] = float64(req.MonthlyBudgetCents) / 100.0
	}

	rawBody, err := json.Marshal(payload)
	if err != nil {
		return VirtualKeyGrant{}, fmt.Errorf("encode key request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, cleanURL+"/key/generate", bytes.NewReader(rawBody))
	if err != nil {
		return VirtualKeyGrant{}, fmt.Errorf("%w: build key request: %w", ErrGatewayUnavailable, err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+a.masterKey)

	resp, err := a.client.Do(httpReq)
	if err != nil {
		return VirtualKeyGrant{}, fmt.Errorf("%w: gateway key request failed: %w", ErrGatewayUnavailable, err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return VirtualKeyGrant{}, fmt.Errorf("%w: gateway key endpoint returned status %d", ErrGatewayUnavailable, resp.StatusCode)
	}

	var parsed struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&parsed); err != nil {
		return VirtualKeyGrant{}, fmt.Errorf("%w: decode key response", ErrGatewayUnavailable)
	}
	if strings.TrimSpace(parsed.Key) == "" {
		return VirtualKeyGrant{}, fmt.Errorf("%w: gateway returned empty key", ErrGatewayUnavailable)
	}

	return VirtualKeyGrant{VirtualKey: parsed.Key}, nil
}
