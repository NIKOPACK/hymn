// Package preview validates hybrid Web/API PreviewArtifacts and manages preview container teardown.
package preview

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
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
	// ErrInvalidScreenshotData indicates a bug report screenshot data URL is malformed or exceeds size limits.
	ErrInvalidScreenshotData = errors.New("preview: invalid screenshot data URL")
)

const (
	// MaxArtifactURLBytes limits preview and screenshot URL string length.
	MaxArtifactURLBytes = 1024
	// MaxArtifactJSONBytes limits OpenAPI diff, metrics, and sample response JSON payload sizes.
	MaxArtifactJSONBytes = 32 * 1024
	// MaxScreenshotsCount caps the number of screenshot URLs attached to a single preview artifact.
	MaxScreenshotsCount = 12
	// MaxScreenshotDataURLBytes caps inline screenshot data URLs at 2 MiB.
	MaxScreenshotDataURLBytes = 2 * 1024 * 1024
	// MaxBugJSONArrayBytes caps bug annotations, console errors, and network errors arrays.
	MaxBugJSONArrayBytes = 128 * 1024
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
	parsed, err := url.Parse(clean)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidPreviewURL, err)
	}
	hostname := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if hostname == "localhost" || hostname == "localhost.localdomain" {
		return "", fmt.Errorf("%w: localhost is forbidden", ErrInvalidPreviewURL)
	}
	if ip, ipErr := netip.ParseAddr(hostname); ipErr == nil {
		unmapped := ip.Unmap()
		if unmapped.IsLoopback() ||
			unmapped.IsPrivate() ||
			unmapped.IsLinkLocalUnicast() ||
			unmapped.IsLinkLocalMulticast() ||
			unmapped.IsUnspecified() ||
			unmapped.IsMulticast() {
			return "", fmt.Errorf("%w: private, loopback, or link-local IP is forbidden", ErrInvalidPreviewURL)
		}
	}
	return clean, nil
}

// ValidateArtifactURLList validates up to MaxScreenshotsCount artifact URLs and returns a JSON array string.
func ValidateArtifactURLList(rawURLs []string) ([]string, string, error) {
	if len(rawURLs) > MaxScreenshotsCount {
		return nil, "", fmt.Errorf("%w: at most %d screenshot URLs are allowed", ErrInvalidPreviewURL, MaxScreenshotsCount)
	}
	clean := make([]string, 0, len(rawURLs))
	for _, raw := range rawURLs {
		validated, err := ValidateArtifactURL(raw)
		if err != nil {
			return nil, "", err
		}
		if validated != "" {
			clean = append(clean, validated)
		}
	}
	encoded, err := json.Marshal(clean)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrInvalidArtifactJSON, err)
	}
	return clean, string(encoded), nil
}

// ValidateScreenshotDataURL validates either a bounded base64 PNG/JPEG/WEBP data URL or a safe HTTP(S) URL.
func ValidateScreenshotDataURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "data:") {
		if len(trimmed) > MaxScreenshotDataURLBytes {
			return "", fmt.Errorf("%w: exceeds %d bytes", ErrInvalidScreenshotData, MaxScreenshotDataURLBytes)
		}
		var prefix string
		switch {
		case strings.HasPrefix(lower, "data:image/png;base64,"):
			prefix = trimmed[:len("data:image/png;base64,")]
		case strings.HasPrefix(lower, "data:image/jpeg;base64,"):
			prefix = trimmed[:len("data:image/jpeg;base64,")]
		case strings.HasPrefix(lower, "data:image/webp;base64,"):
			prefix = trimmed[:len("data:image/webp;base64,")]
		default:
			return "", fmt.Errorf("%w: only data:image/png, jpeg, or webp base64 payloads are allowed", ErrInvalidScreenshotData)
		}
		payload := trimmed[len(prefix):]
		if payload == "" {
			return "", fmt.Errorf("%w: empty base64 payload", ErrInvalidScreenshotData)
		}
		decoded, err := base64.StdEncoding.DecodeString(payload)
		if err != nil || len(decoded) == 0 || len(decoded) > MaxScreenshotDataURLBytes {
			return "", fmt.Errorf("%w: invalid base64 image encoding", ErrInvalidScreenshotData)
		}
		return strings.ToLower(prefix) + payload, nil
	}
	return ValidateArtifactURL(trimmed)
}

// ValidateJSONArrayPayload validates an optional JSON array payload up to maxBytes, defaulting empty to "[]".
func ValidateJSONArrayPayload(raw string, maxBytes int) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "[]", nil
	}
	if maxBytes <= 0 {
		maxBytes = MaxBugJSONArrayBytes
	}
	if len(trimmed) > maxBytes {
		return "", fmt.Errorf("%w: exceeds %d bytes", ErrInvalidArtifactJSON, maxBytes)
	}
	var items []json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &items); err != nil || items == nil {
		return "", fmt.Errorf("%w: must be a valid JSON array", ErrInvalidArtifactJSON)
	}
	return trimmed, nil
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
