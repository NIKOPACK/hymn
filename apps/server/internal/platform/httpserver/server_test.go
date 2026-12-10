package httpserver_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/platform/httpserver"
)

func TestNewWithDomainPreviewFallbackAndControlPlaneRouting(t *testing.T) {
	t.Parallel()

	apiCalls := 0
	spaCalls := 0
	apiHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		apiCalls++
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("api-ok"))
	})
	spaHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		spaCalls++
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("spa-ok"))
	})
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	handler := httpserver.NewWithDomain("hymn.example.com", apiHandler, spaHandler, logger)

	t.Run("main host routes api and spa normally", func(t *testing.T) {
		reqAPI := httptest.NewRequest(http.MethodGet, "/api/v1/healthz", nil)
		reqAPI.Host = "hymn.example.com:8080"
		recAPI := httptest.NewRecorder()
		handler.ServeHTTP(recAPI, reqAPI)
		if recAPI.Code != http.StatusOK || recAPI.Body.String() != "api-ok" {
			t.Fatalf("main host api status=%d body=%q", recAPI.Code, recAPI.Body.String())
		}

		reqSPA := httptest.NewRequest(http.MethodGet, "/", nil)
		reqSPA.Host = "hymn.example.com"
		recSPA := httptest.NewRecorder()
		handler.ServeHTTP(recSPA, reqSPA)
		if recSPA.Code != http.StatusOK || recSPA.Body.String() != "spa-ok" {
			t.Fatalf("main host spa status=%d body=%q", recSPA.Code, recSPA.Body.String())
		}
	})

	t.Run("preview subdomain fails closed with 503 html and escapes slug", func(t *testing.T) {
		beforeAPI, beforeSPA := apiCalls, spaCalls

		req := httptest.NewRequest(http.MethodGet, "/api/v1/healthz", nil)
		req.Host = "arena-abcd1234<tag>.preview.hymn.example.com:18080"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("preview fallback status=%d, want 503", rec.Code)
		}
		if rec.Header().Get("X-Hymn-Preview-Fallback") != "true" {
			t.Fatalf("missing X-Hymn-Preview-Fallback header: %q", rec.Header().Get("X-Hymn-Preview-Fallback"))
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("Cache-Control=%q, want no-store", rec.Header().Get("Cache-Control"))
		}
		if apiCalls != beforeAPI || spaCalls != beforeSPA {
			t.Fatalf("preview host leaked through to handlers: apiCalls=%d spaCalls=%d", apiCalls-beforeAPI, spaCalls-beforeSPA)
		}
		body := rec.Body.String()
		if !strings.Contains(body, "arena-abcd1234&lt;tag&gt;") || strings.Contains(body, "<tag>") {
			t.Fatalf("expected escaped slug in html body: %s", body)
		}
	})

	t.Run("preview subdomain returns SOURCE_UNAVAILABLE JSON for json accept", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Host = "arena-9999aaaa.preview.hymn.example.com"
		req.Header.Set("Accept", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("preview fallback json status=%d, want 503", rec.Code)
		}
		var payload map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode json fallback: %v", err)
		}
		if payload["code"] != "SOURCE_UNAVAILABLE" || payload["slug"] != "arena-9999aaaa" {
			t.Fatalf("unexpected fallback json payload: %+v", payload)
		}
	})

	t.Run("bare preview domain without slug does not trigger fallback", func(t *testing.T) {
		localHandler := httpserver.New(apiHandler, spaHandler, logger)
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Host = "preview.localhost"
		rec := httptest.NewRecorder()
		localHandler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Header().Get("X-Hymn-Preview-Fallback") != "" {
			t.Fatalf("bare preview.localhost unexpectedly matched fallback: code=%d", rec.Code)
		}

		previewReq := httptest.NewRequest(http.MethodGet, "/", nil)
		previewReq.Host = "arena-1234.preview.localhost:18080"
		previewRec := httptest.NewRecorder()
		localHandler.ServeHTTP(previewRec, previewReq)
		if previewRec.Code != http.StatusServiceUnavailable {
			t.Fatalf("localhost preview host code=%d, want 503", previewRec.Code)
		}
	})
}

func TestNewWithDomainPreservesHijacker(t *testing.T) {
	t.Parallel()

	apiHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		defer func() { _ = conn.Close() }()
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: hymn-ide-tunnel\r\n\r\n")
		_ = rw.Flush()
		line, rErr := rw.ReadString('\n')
		if rErr == nil {
			_, _ = conn.Write([]byte("echo:" + line))
		}
	})
	spaHandler := http.NotFoundHandler()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ts := httptest.NewServer(httpserver.NewWithDomain("hymn.local", apiHandler, spaHandler, logger))
	defer ts.Close()

	addr := strings.TrimPrefix(ts.URL, "http://")
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatalf("dial server: %v", err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))

	req := fmt.Sprintf("GET /api/v1/teams/t/workspaces/w/ide-bridge/tunnel HTTP/1.1\r\nHost: %s\r\nConnection: Upgrade\r\nUpgrade: hymn-ide-tunnel\r\n\r\n", addr)
	if _, err := conn.Write([]byte(req)); err != nil {
		t.Fatalf("write request: %v", err)
	}
	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil || !strings.Contains(statusLine, "101") {
		t.Fatalf("statusLine=%q err=%v, want 101", statusLine, err)
	}
	for {
		line, hErr := br.ReadString('\n')
		if hErr != nil {
			t.Fatalf("read header: %v", hErr)
		}
		if line == "\r\n" {
			break
		}
	}
	if _, err := conn.Write([]byte("hello\n")); err != nil {
		t.Fatalf("write payload: %v", err)
	}
	reply, err := br.ReadString('\n')
	if err != nil || reply != "echo:hello\n" {
		t.Fatalf("reply=%q err=%v, want echo:hello\\n", reply, err)
	}
}

func TestLoggingMiddlewareRedactsPublicReviewTokens(t *testing.T) {
	t.Parallel()

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, nil))
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	handler := httpserver.NewWithDomain("hymn.example.com", okHandler, okHandler, logger)

	secretTok := "hymn_rev_SuperSecretReviewTokenXYZ"
	for _, tc := range []struct {
		method string
		path   string
		want   string
	}{
		{http.MethodGet, "/review/" + secretTok, "/review/[redacted]"},
		{http.MethodPost, "/api/v1/public/review/" + secretTok + "/verify", "/api/v1/public/review/[redacted]/verify"},
		{http.MethodGet, "/api/v1/public/review/" + secretTok, "/api/v1/public/review/[redacted]"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Host = "hymn.example.com"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s status = %d", tc.method, tc.path, rec.Code)
		}
		logged := logBuf.String()
		if strings.Contains(logged, secretTok) {
			t.Fatalf("log output leaked secret review token: %s", logged)
		}
		if !strings.Contains(logged, tc.want) {
			t.Fatalf("log output missing redacted path %q: %s", tc.want, logged)
		}
	}
}
