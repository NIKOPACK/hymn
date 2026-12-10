// Package localllm validates local/LAN LLM provider endpoints and probes Ollama / vLLM / OpenAI-compatible health.
package localllm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/modelauth"
)

var (
	// ErrInvalidEndpoint indicates an invalid or SSRF-blocked local LLM endpoint URL.
	ErrInvalidEndpoint = errors.New("localllm: invalid endpoint URL")
	// ErrSourceUnavailable indicates the local LLM endpoint is unreachable or returned an error.
	ErrSourceUnavailable = errors.New("localllm: endpoint unavailable")
)

// Prober checks health and discovers models from a local/LAN LLM server.
type Prober interface {
	CheckHealth(ctx context.Context, providerType, baseURL, apiKey string) ([]string, error)
}

// ValidateEndpointURL validates private/LAN/loopback/Docker-internal HTTP(S) endpoints while blocking cloud metadata IPs.
func ValidateEndpointURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("%w: baseUrl is required", ErrInvalidEndpoint)
	}
	clean, err := modelauth.ValidateGatewayURL(trimmed)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidEndpoint, err)
	}
	return clean, nil
}

// HTTPProber implements Prober over HTTP(S) using SSRF-safe redirects and optional Bearer auth.
type HTTPProber struct {
	client *http.Client
}

// NewHTTPProber constructs an HTTPProber with bounded timeout and safe redirect checks.
func NewHTTPProber(client *http.Client) *HTTPProber {
	return &HTTPProber{
		client: modelauth.WrapHTTPClient(client, 4*time.Second, true),
	}
}

// CheckHealth probes /api/tags (ollama) or /v1/models (vllm, openai_compatible) and returns discovered model IDs.
func (p *HTTPProber) CheckHealth(ctx context.Context, providerType, baseURL, apiKey string) ([]string, error) {
	cleanURL, err := ValidateEndpointURL(baseURL)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrSourceUnavailable, err)
	}

	probePath := "/v1/models"
	if providerType == "ollama" {
		probePath = "/api/tags"
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cleanURL+probePath, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: build probe request", ErrSourceUnavailable)
	}
	if strings.TrimSpace(apiKey) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: endpoint unreachable", ErrSourceUnavailable)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("%w: endpoint returned status %d", ErrSourceUnavailable, resp.StatusCode)
	}

	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return nil, fmt.Errorf("%w: failed to read model list", ErrSourceUnavailable)
	}

	if providerType == "ollama" {
		var parsed struct {
			Models []struct {
				Name string `json:"name"`
			} `json:"models"`
		}
		if jsonErr := json.Unmarshal(rawBody, &parsed); jsonErr != nil || parsed.Models == nil {
			return nil, fmt.Errorf("%w: invalid ollama model list response", ErrSourceUnavailable)
		}
		out := make([]string, 0, len(parsed.Models))
		for _, m := range parsed.Models {
			if strings.TrimSpace(m.Name) != "" {
				out = append(out, strings.TrimSpace(m.Name))
			}
		}
		return out, nil
	}

	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if jsonErr := json.Unmarshal(rawBody, &parsed); jsonErr != nil || parsed.Data == nil {
		return nil, fmt.Errorf("%w: invalid model list response", ErrSourceUnavailable)
	}
	out := make([]string, 0, len(parsed.Data))
	for _, m := range parsed.Data {
		if strings.TrimSpace(m.ID) != "" {
			out = append(out, strings.TrimSpace(m.ID))
		}
	}
	return out, nil
}
