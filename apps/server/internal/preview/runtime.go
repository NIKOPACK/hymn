// Package preview validates hybrid Web/API PreviewArtifacts and manages preview container teardown.
package preview

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/hymn-dev/hymn/apps/server/internal/modelauth"
	"github.com/hymn-dev/hymn/apps/server/internal/workspace"
)

var (
	// ErrPreviewRuntimeUnavailable indicates the backing preview orchestrator cannot destroy the preview container.
	ErrPreviewRuntimeUnavailable = errors.New("preview: runtime unavailable")
	// ErrInvalidPreviewURL indicates a preview or screenshot URL failed SSRF or length validation.
	ErrInvalidPreviewURL = errors.New("preview: invalid URL")
	// ErrInvalidArtifactJSON indicates an OpenAPI diff, metrics, or sample response JSON field is invalid or oversized.
	ErrInvalidArtifactJSON = errors.New("preview: invalid JSON payload")
)

const (
	// MaxArtifactURLBytes limits preview and screenshot URL string length.
	MaxArtifactURLBytes = 1024
	// MaxArtifactJSONBytes limits OpenAPI diff, metrics, and sample response JSON payload sizes.
	MaxArtifactJSONBytes = 32 * 1024
)

// RuntimeAdapter abstracts destruction of ephemeral preview environments when branches are eliminated.
type RuntimeAdapter interface {
	DestroyPreview(ctx context.Context, containerID string) error
}

// CoderRuntimeAdapter delegates ephemeral preview teardown to a configured Coder workspace.Adapter.
type CoderRuntimeAdapter struct {
	ws workspace.Adapter
}

// NewCoderRuntimeAdapter constructs a RuntimeAdapter backed by the given workspace.Adapter.
func NewCoderRuntimeAdapter(ws workspace.Adapter) *CoderRuntimeAdapter {
	return &CoderRuntimeAdapter{ws: ws}
}

// DestroyPreview tears down an ephemeral preview container ID idempotently.
func (a *CoderRuntimeAdapter) DestroyPreview(ctx context.Context, containerID string) error {
	trimmed := strings.TrimSpace(containerID)
	if trimmed == "" {
		return nil
	}
	if a.ws == nil {
		return ErrPreviewRuntimeUnavailable
	}
	if err := a.ws.Stop(ctx, trimmed); err != nil {
		return fmt.Errorf("%w: %w", ErrPreviewRuntimeUnavailable, err)
	}
	return nil
}

// ValidateArtifactURL validates an optional preview or screenshot URL against SSRF targets.
func ValidateArtifactURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if len(trimmed) > MaxArtifactURLBytes {
		return "", fmt.Errorf("%w: exceeds %d bytes", ErrInvalidPreviewURL, MaxArtifactURLBytes)
	}
	clean, err := modelauth.ValidateSafeHTTPURL(trimmed, false)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidPreviewURL, err)
	}
	return clean, nil
}

// ValidateJSONPayload validates an optional JSON document field up to maxBytes.
func ValidateJSONPayload(raw string, maxBytes int) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if maxBytes <= 0 {
		maxBytes = MaxArtifactJSONBytes
	}
	if len(trimmed) > maxBytes {
		return "", fmt.Errorf("%w: exceeds %d bytes", ErrInvalidArtifactJSON, maxBytes)
	}
	if !json.Valid([]byte(trimmed)) {
		return "", fmt.Errorf("%w: malformed JSON", ErrInvalidArtifactJSON)
	}
	return trimmed, nil
}

// BuildPreviewCanonicalHost builds the Traefik wildcard host assigned to an exploration branch preview.
func BuildPreviewCanonicalHost(domain, slug string) string {
	cleanSlug := strings.TrimSpace(slug)
	if cleanSlug == "" {
		return ""
	}
	cleanDomain := strings.ToLower(strings.TrimSpace(domain))
	if cleanDomain == "" {
		cleanDomain = "localhost"
	}
	return fmt.Sprintf("%s.preview.%s", cleanSlug, cleanDomain)
}

// GeneratePreviewSlug generates a URL-safe random route slug for a candidate preview.
func GeneratePreviewSlug() (string, error) {
	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "arena-" + hex.EncodeToString(buf), nil
}
