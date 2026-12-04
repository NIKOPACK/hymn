package preview_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/preview"
	"github.com/hymn-dev/hymn/apps/server/internal/workspace"
)

type stubWSAdapter struct {
	stopped []string
	stopErr error
}

func (s *stubWSAdapter) Provision(_ context.Context, _ workspace.ProvisionRequest) (workspace.InstanceStatus, error) {
	return workspace.InstanceStatus{}, nil
}

func (s *stubWSAdapter) Start(_ context.Context, _ workspace.StartRequest) (workspace.InstanceStatus, error) {
	return workspace.InstanceStatus{}, nil
}

func (s *stubWSAdapter) Sleep(_ context.Context, _ string) error {
	return nil
}

func (s *stubWSAdapter) Stop(_ context.Context, extID string) error {
	if s.stopErr != nil {
		return s.stopErr
	}
	s.stopped = append(s.stopped, extID)
	return nil
}

func (s *stubWSAdapter) UpdateLimits(_ context.Context, _ string, _ workspace.LimitsUpdate) error {
	return nil
}

func TestValidateArtifactURLAndJSON(t *testing.T) {
	t.Parallel()

	if got, err := preview.ValidateArtifactURL(" https://arena-abc.preview.localhost/app?tab=1 "); err != nil || got != "https://arena-abc.preview.localhost/app?tab=1" {
		t.Fatalf("ValidateArtifactURL(valid) = %q, err = %v", got, err)
	}
	if _, err := preview.ValidateArtifactURL("http://169.254.169.254/latest/meta-data"); !errors.Is(err, preview.ErrInvalidPreviewURL) {
		t.Fatalf("ValidateArtifactURL(metadata) err = %v, want ErrInvalidPreviewURL", err)
	}
	if _, err := preview.ValidateArtifactURL("http://127.0.0.1:8080/secret"); !errors.Is(err, preview.ErrInvalidPreviewURL) {
		t.Fatalf("ValidateArtifactURL(loopback) err = %v, want ErrInvalidPreviewURL", err)
	}
	if _, err := preview.ValidateArtifactURL("http://10.0.0.5/internal"); !errors.Is(err, preview.ErrInvalidPreviewURL) {
		t.Fatalf("ValidateArtifactURL(private) err = %v, want ErrInvalidPreviewURL", err)
	}
	if _, err := preview.ValidateArtifactURL("http://localhost/admin"); !errors.Is(err, preview.ErrInvalidPreviewURL) {
		t.Fatalf("ValidateArtifactURL(localhost) err = %v, want ErrInvalidPreviewURL", err)
	}
	if _, err := preview.ValidateArtifactURL("javascript:alert(1)"); !errors.Is(err, preview.ErrInvalidPreviewURL) {
		t.Fatalf("ValidateArtifactURL(js) err = %v, want ErrInvalidPreviewURL", err)
	}
	if _, err := preview.ValidateArtifactURL("data:text/html,<script>alert(1)</script>"); !errors.Is(err, preview.ErrInvalidPreviewURL) {
		t.Fatalf("ValidateArtifactURL(data) err = %v, want ErrInvalidPreviewURL", err)
	}

	if got, err := preview.ValidateScreenshotDataURL("data:image/png;base64,iVBORw0KGgo="); err != nil || got == "" {
		t.Fatalf("ValidateScreenshotDataURL(png) = %q, err = %v", got, err)
	}
	if _, err := preview.ValidateScreenshotDataURL("data:image/svg+xml;base64,PHN2Zz4="); !errors.Is(err, preview.ErrInvalidScreenshotData) {
		t.Fatalf("ValidateScreenshotDataURL(svg) err = %v, want ErrInvalidScreenshotData", err)
	}
	if got, err := preview.ValidateJSONArrayPayload("", preview.MaxBugJSONArrayBytes); err != nil || got != "[]" {
		t.Fatalf("ValidateJSONArrayPayload(empty) = %q, err = %v", got, err)
	}
	if _, err := preview.ValidateJSONArrayPayload("{}", preview.MaxBugJSONArrayBytes); !errors.Is(err, preview.ErrInvalidArtifactJSON) {
		t.Fatalf("ValidateJSONArrayPayload(object) err = %v, want ErrInvalidArtifactJSON", err)
	}

	if got, err := preview.ValidateJSONPayload(`{"qps":1420,"p99_ms":18}`, preview.MaxArtifactJSONBytes); err != nil || got == "" {
		t.Fatalf("ValidateJSONPayload(valid) = %q, err = %v", got, err)
	}
	if _, err := preview.ValidateJSONPayload(`{bad json`, preview.MaxArtifactJSONBytes); !errors.Is(err, preview.ErrInvalidArtifactJSON) {
		t.Fatalf("ValidateJSONPayload(malformed) err = %v, want ErrInvalidArtifactJSON", err)
	}
	if _, err := preview.ValidateJSONPayload(`{"a":"`+strings.Repeat("x", 40)+`"}`, 20); !errors.Is(err, preview.ErrInvalidArtifactJSON) {
		t.Fatalf("ValidateJSONPayload(oversized) err = %v, want ErrInvalidArtifactJSON", err)
	}
}

func TestSlugHostAndDestroyPreview(t *testing.T) {
	t.Parallel()

	slug, err := preview.GeneratePreviewSlug()
	if err != nil || !strings.HasPrefix(slug, "arena-") || len(slug) != 14 {
		t.Fatalf("GeneratePreviewSlug() = %q, err = %v", slug, err)
	}
	if host := preview.BuildPreviewCanonicalHost("Hymn.Dev", slug); host != slug+".preview.hymn.dev" {
		t.Fatalf("BuildPreviewCanonicalHost() = %q", host)
	}

	ws := &stubWSAdapter{}
	rt := preview.NewCoderRuntimeAdapter(ws)
	if err := rt.DestroyPreview(context.Background(), ""); err != nil {
		t.Fatalf("DestroyPreview(empty) error = %v", err)
	}
	if err := rt.DestroyPreview(context.Background(), "preview-ctr-1"); err != nil {
		t.Fatalf("DestroyPreview(ctr-1) error = %v", err)
	}
	if len(ws.stopped) != 1 || ws.stopped[0] != "preview-ctr-1" {
		t.Fatalf("stopped = %v, want [preview-ctr-1]", ws.stopped)
	}

	ws.stopErr = errors.New("coder down")
	if err := rt.DestroyPreview(context.Background(), "preview-ctr-2"); !errors.Is(err, preview.ErrPreviewRuntimeUnavailable) {
		t.Fatalf("DestroyPreview(err) = %v, want ErrPreviewRuntimeUnavailable", err)
	}
}
