package httpproxy_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/crypto"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/httpproxy"
)

type roundTripFunc func(req *http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestValidateTargetAndMethodSSRFAndClassification(t *testing.T) {
	t.Parallel()

	target, class, method, err := httpproxy.ValidateTargetAndMethod("https://api.example.com", "get", "/v1/orders?limit=10")
	if err != nil {
		t.Fatalf("ValidateTargetAndMethod err = %v", err)
	}
	if target != "https://api.example.com/v1/orders?limit=10" || class != "read" || method != "GET" {
		t.Fatalf("got (%q, %q, %q)", target, class, method)
	}

	_, classPost, _, err := httpproxy.ValidateTargetAndMethod("https://api.example.com", "POST", "/v1/orders")
	if err != nil || classPost != "write" {
		t.Fatalf("POST class = %q, err = %v", classPost, err)
	}

	blocked := []struct {
		base string
		path string
	}{
		{"http://169.254.169.254", "/latest/meta-data"},
		{"http://metadata.google.internal", "/computeMetadata/v1/"},
		{"https://api.example.com", "//evil.com/steal"},
		{"https://api.example.com", "http://169.254.169.254/"},
		{"https://api.example.com", "/@evil.com/foo"},
		{"ftp://files.example.com", "/a"},
	}
	for _, tc := range blocked {
		if _, _, _, err := httpproxy.ValidateTargetAndMethod(tc.base, "GET", tc.path); !errors.Is(err, httpproxy.ErrPolicyBlocked) {
			t.Fatalf("ValidateTargetAndMethod(%q, %q) err = %v, want ErrPolicyBlocked", tc.base, tc.path, err)
		}
	}
}

func TestClientExecutorInjectsSealedAuthAndStripsSensitiveHeaders(t *testing.T) {
	t.Parallel()

	sealer, err := crypto.NewAESGCMSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	if err != nil {
		t.Fatalf("NewAESGCMSealer err = %v", err)
	}
	sealed, err := sealer.Seal("upstream-top-secret-token")
	if err != nil {
		t.Fatalf("Seal err = %v", err)
	}

	var gotAuth string
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			gotAuth = r.Header.Get("Authorization")
			hdr := make(http.Header)
			hdr.Set("Set-Cookie", "session=secret-cookie")
			hdr.Set("Authorization", "Bearer leak")
			hdr.Set("X-Request-Id", "req-123")
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     hdr,
				Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
			}, nil
		}),
	}

	exec := httpproxy.NewClientExecutor(client, sealer)
	resp, err := exec.Do(context.Background(), httpproxy.Request{
		BaseURL:         "https://api.example.com",
		Method:          "GET",
		Path:            "/status",
		EncryptedSecret: sealed,
	})
	if err != nil {
		t.Fatalf("Do err = %v", err)
	}
	if gotAuth != "Bearer upstream-top-secret-token" {
		t.Fatalf("upstream got Authorization = %q, want Bearer upstream-top-secret-token", gotAuth)
	}
	if resp.StatusCode != 200 || !strings.Contains(resp.Body, `"ok":true`) {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if _, hasCookie := resp.Headers["Set-Cookie"]; hasCookie {
		t.Fatalf("Set-Cookie header was not stripped")
	}
	if _, hasAuth := resp.Headers["Authorization"]; hasAuth {
		t.Fatalf("Authorization header was not stripped")
	}
	if resp.Headers["X-Request-Id"] != "req-123" {
		t.Fatalf("X-Request-Id = %q, want req-123", resp.Headers["X-Request-Id"])
	}
}
