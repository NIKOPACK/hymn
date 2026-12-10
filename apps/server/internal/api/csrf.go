package api

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

var validPublicReviewPathPattern = regexp.MustCompile(`^/api/v1/public/review/[A-Za-z0-9_-]+(?:/(?:verify|pins|vote))?$`)

// PreviewSlugChecker verifies that a preview subdomain slug belongs to the target team.
type PreviewSlugChecker func(ctx context.Context, teamID, slug string) (bool, error)

// CSRFMiddleware enforces same-origin validation on state-changing HTTP requests.
func CSRFMiddleware(trustedOrigins []string) func(http.Handler) http.Handler {
	return CSRFMiddlewareWithPreviewChecker(trustedOrigins, "", nil)
}

// CSRFMiddlewareWithDomain enforces same-origin validation on write requests while allowing
// authenticated preview-subdomain Bug Floating Ball submissions scoped strictly to POST /bugs.
func CSRFMiddlewareWithDomain(trustedOrigins []string, previewDomain string) func(http.Handler) http.Handler {
	return CSRFMiddlewareWithPreviewChecker(trustedOrigins, previewDomain, nil)
}

// CSRFMiddlewareWithPreviewChecker enforces same-origin validation on write requests and verifies
// that any preview-subdomain POST /bugs origin belongs to the target team space.
func CSRFMiddlewareWithPreviewChecker(trustedOrigins []string, previewDomain string, slugChecker PreviewSlugChecker) func(http.Handler) http.Handler {
	trustedSet := normalizeOriginSet(trustedOrigins)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isSafeMethod(r.Method) || isCIWebhookRequest(r) || isPublicReviewRequest(r) {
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
				if r.Method == http.MethodPost {
					if teamID, isBugs := extractTeamIDFromBugsPath(r.URL.Path); isBugs {
						if slug, isPreview := extractPreviewSlug(normOrigin, previewDomain); isPreview {
							if slugChecker == nil {
								next.ServeHTTP(w, r)
								return
							}
							owned, err := slugChecker(r.Context(), teamID, slug)
							if err != nil {
								writeAPIError(w, http.StatusServiceUnavailable, SOURCEUNAVAILABLE, "unable to verify preview origin ownership")
								return
							}
							if !owned {
								writeAPIError(w, http.StatusForbidden, ACLDENIED, "preview origin does not belong to target team")
								return
							}
							next.ServeHTTP(w, r)
							return
						}
					}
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
				if r.Method == http.MethodPost {
					if teamID, isBugs := extractTeamIDFromBugsPath(r.URL.Path); isBugs {
						if slug, isPreview := extractPreviewSlug(normReferer, previewDomain); isPreview {
							if slugChecker == nil {
								next.ServeHTTP(w, r)
								return
							}
							owned, err := slugChecker(r.Context(), teamID, slug)
							if err != nil {
								writeAPIError(w, http.StatusServiceUnavailable, SOURCEUNAVAILABLE, "unable to verify preview origin ownership")
								return
							}
							if !owned {
								writeAPIError(w, http.StatusForbidden, ACLDENIED, "preview origin does not belong to target team")
								return
							}
							next.ServeHTTP(w, r)
							return
						}
					}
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

// PreviewBugCORSMiddleware handles CORS preflight and credentialed POST responses strictly on
// /api/v1/teams/{teamId}/bugs for trusted origins and *.preview.<domain> preview hosts.
func PreviewBugCORSMiddleware(previewDomain string, trustedOrigins []string) func(http.Handler) http.Handler {
	return PreviewBugCORSMiddlewareWithChecker(previewDomain, trustedOrigins, nil)
}

// PreviewBugCORSMiddlewareWithChecker emits credentialed CORS headers strictly for POST and OPTIONS
// on /api/v1/teams/{teamId}/bugs (never GET), verifying preview subdomain slug ownership against teamId.
func PreviewBugCORSMiddlewareWithChecker(previewDomain string, trustedOrigins []string, slugChecker PreviewSlugChecker) func(http.Handler) http.Handler {
	trustedSet := normalizeOriginSet(trustedOrigins)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			teamID, isBugs := extractTeamIDFromBugsPath(r.URL.Path)
			if !isBugs {
				next.ServeHTTP(w, r)
				return
			}

			w.Header().Add("Vary", "Origin")

			// Never grant cross-origin credentialed read access (GET) to team bug reports.
			if r.Method != http.MethodPost && r.Method != http.MethodOptions {
				next.ServeHTTP(w, r)
				return
			}

			rawOrigin := strings.TrimSpace(r.Header.Get("Origin"))
			normOrigin, ok := normalizeOrigin(rawOrigin)
			allowed := false
			if ok {
				if _, trusted := trustedSet[normOrigin]; trusted {
					allowed = true
				} else if slug, isPreview := extractPreviewSlug(normOrigin, previewDomain); isPreview {
					if slugChecker == nil {
						allowed = true
					} else {
						owned, checkErr := slugChecker(r.Context(), teamID, slug)
						if checkErr != nil {
							if r.Method == http.MethodOptions {
								writeAPIError(w, http.StatusServiceUnavailable, SOURCEUNAVAILABLE, "unable to verify preview origin ownership")
								return
							}
						} else {
							allowed = owned
						}
					}
				}
			}

			if allowed {
				w.Header().Set("Access-Control-Allow-Origin", normOrigin)
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
				w.Header().Set("Access-Control-Max-Age", "600")
			}

			if r.Method == http.MethodOptions {
				if rawOrigin != "" && !allowed {
					writeAPIError(w, http.StatusForbidden, ACLDENIED, "origin not permitted for preview bug submission")
					return
				}
				w.WriteHeader(http.StatusNoContent)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

func normalizeOriginSet(origins []string) map[string]struct{} {
	set := make(map[string]struct{}, len(origins))
	for _, raw := range origins {
		if norm, ok := normalizeOrigin(raw); ok {
			set[norm] = struct{}{}
		}
	}
	return set
}

func extractTeamIDFromBugsPath(urlPath string) (string, bool) {
	const prefix = "/api/v1/teams/"
	const suffix = "/bugs"
	if !strings.HasPrefix(urlPath, prefix) || !strings.HasSuffix(urlPath, suffix) {
		return "", false
	}
	teamSegment := strings.TrimSuffix(strings.TrimPrefix(urlPath, prefix), suffix)
	if strings.Contains(teamSegment, "/") || len(teamSegment) != 36 {
		return "", false
	}
	if _, err := uuid.Parse(teamSegment); err != nil {
		return "", false
	}
	return teamSegment, true
}

func extractDomainHostname(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "://") {
		if parsed, err := url.Parse(s); err == nil {
			s = parsed.Host
		}
	}
	if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".")
}

func extractPreviewSlug(normOrigin, previewDomain string) (string, bool) {
	baseHost := extractDomainHostname(previewDomain)
	if baseHost == "" {
		return "", false
	}
	parsed, err := url.Parse(normOrigin)
	if err != nil {
		return "", false
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	originHost := strings.TrimSuffix(strings.ToLower(parsed.Hostname()), ".")
	if originHost == "" {
		return "", false
	}
	if baseHost != "localhost" && baseHost != "127.0.0.1" && !strings.HasSuffix(baseHost, ".local") {
		if parsed.Port() != "" && parsed.Port() != "80" && parsed.Port() != "443" {
			return "", false
		}
	}
	marker := ".preview." + baseHost
	if !strings.HasSuffix(originHost, marker) {
		return "", false
	}
	slug := strings.TrimSuffix(originHost, marker)
	if !validBugBallSlugPattern.MatchString(slug) {
		return "", false
	}
	return slug, true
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

func isPublicReviewRequest(r *http.Request) bool {
	return validPublicReviewPathPattern.MatchString(r.URL.Path)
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
