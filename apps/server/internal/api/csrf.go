package api

import (
	"net/http"
	"net/url"
	"strings"
)

// CSRFMiddleware enforces same-origin validation on state-changing HTTP requests.
func CSRFMiddleware(trustedOrigins []string) func(http.Handler) http.Handler {
	trustedSet := make(map[string]struct{}, len(trustedOrigins))
	for _, raw := range trustedOrigins {
		if norm, ok := normalizeOrigin(raw); ok {
			trustedSet[norm] = struct{}{}
		}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isSafeMethod(r.Method) {
				next.ServeHTTP(w, r)
				return
			}

			if sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); sfs != "" {
				if sfs != "same-origin" && sfs != "none" {
					writeAPIError(w, http.StatusForbidden, ACLDENIED, "cross-origin write request rejected")
					return
				}
			}

			_, cookieErr := r.Cookie(sessionCookieName)
			hasSessionCookie := cookieErr == nil

			if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
				normOrigin, ok := normalizeOrigin(origin)
				if !ok || !isAllowedOrigin(normOrigin, r, trustedSet) {
					writeAPIError(w, http.StatusForbidden, ACLDENIED, "origin mismatch on write request")
					return
				}
				next.ServeHTTP(w, r)
				return
			}

			if referer := strings.TrimSpace(r.Header.Get("Referer")); referer != "" {
				normReferer, ok := extractRefererOrigin(referer)
				if !ok || !isAllowedOrigin(normReferer, r, trustedSet) {
					writeAPIError(w, http.StatusForbidden, ACLDENIED, "referer mismatch on write request")
					return
				}
				next.ServeHTTP(w, r)
				return
			}

			if hasSessionCookie {
				writeAPIError(w, http.StatusForbidden, ACLDENIED, "missing origin header for cookie-authenticated write request")
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

func isSafeMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	default:
		return false
	}
}

func isAllowedOrigin(origin string, r *http.Request, trustedSet map[string]struct{}) bool {
	if _, ok := trustedSet[origin]; ok {
		return true
	}
	reqOrigin, ok := requestOrigin(r)
	return ok && origin == reqOrigin
}

func requestOrigin(r *http.Request) (string, bool) {
	host := strings.ToLower(strings.TrimSpace(r.Host))
	if host == "" {
		return "", false
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + host, true
}

func normalizeOrigin(raw string) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", false
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	if parsed.Host == "" || parsed.User != nil {
		return "", false
	}
	if (parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", false
	}
	return scheme + "://" + strings.ToLower(parsed.Host), true
}

func extractRefererOrigin(raw string) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", false
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	if parsed.Host == "" || parsed.User != nil {
		return "", false
	}
	return scheme + "://" + strings.ToLower(parsed.Host), true
}
