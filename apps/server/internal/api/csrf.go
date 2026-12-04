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
			if isSafeMethod(r.Method) || isCIWebhookRequest(r) {
				next.ServeHTTP(w, r)
				return
			}

			sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")))
			_, cookieErr := r.Cookie(sessionCookieName)
			hasSessionCookie := cookieErr == nil

			if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
				normOrigin, ok := normalizeOrigin(origin)
				if !ok {
					writeAPIError(w, http.StatusForbidden, ACLDENIED, "origin mismatch on write request")
					return
				}
				if _, trusted := trustedSet[normOrigin]; trusted {
					next.ServeHTTP(w, r)
					return
				}
				if !isSafeFetchSite(sfs) {
					writeAPIError(w, http.StatusForbidden, ACLDENIED, "cross-origin write request rejected")
					return
				}
				if reqOrigin, hasReq := requestOrigin(r); !hasReq || normOrigin != reqOrigin {
					writeAPIError(w, http.StatusForbidden, ACLDENIED, "origin mismatch on write request")
					return
				}
				next.ServeHTTP(w, r)
				return
			}

			if referer := strings.TrimSpace(r.Header.Get("Referer")); referer != "" {
				normReferer, ok := extractRefererOrigin(referer)
				if !ok {
					writeAPIError(w, http.StatusForbidden, ACLDENIED, "referer mismatch on write request")
					return
				}
				if _, trusted := trustedSet[normReferer]; trusted {
					next.ServeHTTP(w, r)
					return
				}
				if !isSafeFetchSite(sfs) {
					writeAPIError(w, http.StatusForbidden, ACLDENIED, "cross-origin write request rejected")
					return
				}
				if reqOrigin, hasReq := requestOrigin(r); !hasReq || normReferer != reqOrigin {
					writeAPIError(w, http.StatusForbidden, ACLDENIED, "referer mismatch on write request")
					return
				}
				next.ServeHTTP(w, r)
				return
			}

			if !isSafeFetchSite(sfs) {
				writeAPIError(w, http.StatusForbidden, ACLDENIED, "cross-origin write request rejected")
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

func isCIWebhookRequest(r *http.Request) bool {
	return r.Method == http.MethodPost && r.URL.Path == "/api/v1/ci/artifacts"
}

func isSafeFetchSite(sfs string) bool {
	return sfs == "" || sfs == "same-origin" || sfs == "none"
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
