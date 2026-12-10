// Package httpserver wires Hymn's API and SPA HTTP handlers with request logging.
package httpserver

import (
	"bufio"
	"encoding/json"
	"html"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"
)

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

func (r *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(r.ResponseWriter).Hijack()
	if err == nil {
		r.status = http.StatusSwitchingProtocols
	}
	return conn, rw, err
}

// New constructs the root HTTP handler combining API routes and the embedded SPA using localhost as the base domain.
func New(apiHandler http.Handler, spaHandler http.Handler, logger *slog.Logger) http.Handler {
	return NewWithDomain("", apiHandler, spaHandler, logger)
}

// NewWithDomain constructs the root HTTP handler, failing closed with 503 on inactive *.preview.<domain> hosts.
func NewWithDomain(domain string, apiHandler http.Handler, spaHandler http.Handler, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/api/v1/", apiHandler)
	mux.Handle("/", spaHandler)

	cleanDomain := strings.ToLower(strings.TrimSpace(domain))
	if cleanDomain == "" {
		cleanDomain = "localhost"
	}

	root := previewFallbackMiddleware(cleanDomain, mux)
	return loggingMiddleware(root, logger)
}

func previewFallbackMiddleware(domain string, next http.Handler) http.Handler {
	previewSuffix := ".preview." + domain
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := stripHostPort(r.Host)
		if strings.HasSuffix(host, previewSuffix) && len(host) > len(previewSuffix) {
			slug := strings.TrimSuffix(host, previewSuffix)
			writePreviewUnavailable(w, r, slug)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func stripHostPort(hostHeader string) string {
	trimmed := strings.ToLower(strings.TrimSpace(hostHeader))
	if trimmed == "" {
		return ""
	}
	if h, _, err := net.SplitHostPort(trimmed); err == nil {
		return strings.Trim(h, "[]")
	}
	return strings.Trim(trimmed, "[]")
}

func writePreviewUnavailable(w http.ResponseWriter, r *http.Request, slug string) {
	w.Header().Set("X-Hymn-Preview-Fallback", "true")
	w.Header().Set("Cache-Control", "no-store")

	if strings.Contains(strings.ToLower(r.Header.Get("Accept")), "application/json") {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"code":    "SOURCE_UNAVAILABLE",
			"message": "preview environment is not running",
			"slug":    slug,
		})
		return
	}

	escapedSlug := html.EscapeString(slug)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = w.Write([]byte(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>Preview Unavailable - Hymn</title>
  <style>
    body { font-family: ui-sans-serif, system-ui, -apple-system, sans-serif; background: #0f1115; color: #e5e7eb; margin: 0; display: grid; place-items: center; min-height: 100vh; }
    main { max-width: 34rem; padding: 2rem; border: 1px solid #262b36; border-radius: 12px; background: #161922; }
    h1 { margin: 0 0 0.75rem; font-size: 1.125rem; font-weight: 600; color: #f9fafb; }
    p { margin: 0 0 0.75rem; line-height: 1.5; color: #9ca3af; font-size: 0.9375rem; }
    code { background: #1f2430; padding: 0.15rem 0.4rem; border-radius: 4px; color: #e5e7eb; }
  </style>
</head>
<body>
  <main>
    <h1>Preview Unavailable</h1>
    <p>This branch preview (<code>` + escapedSlug + `</code>) is not currently running (building, sleeping, or cleaned up).</p>
    <p>Check the candidate status in Branch Arena or wake its preview container before retrying.</p>
  </main>
</body>
</html>
`))
}

func redactLogPath(rawPath string) string {
	for _, prefix := range []string{"/api/v1/public/review/", "/review/"} {
		if strings.HasPrefix(rawPath, prefix) {
			rest := strings.TrimPrefix(rawPath, prefix)
			if rest == "" {
				return rawPath
			}
			if idx := strings.IndexByte(rest, '/'); idx >= 0 {
				return prefix + "[redacted]" + rest[idx:]
			}
			return prefix + "[redacted]"
		}
	}
	return rawPath
}

func loggingMiddleware(next http.Handler, logger *slog.Logger) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		logger.Info("http request",
			"method", r.Method,
			"path", redactLogPath(r.URL.Path),
			"status", rec.status,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}
