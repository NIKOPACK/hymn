// Package modelauth resolves dual-track AI credential policies and talks to LiteLLM.
package modelauth

import (
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// CredentialMountPolicy describes how workspace containers obtain AI model credentials.
type CredentialMountPolicy string

// Supported workspace credential mount policies.
const (
	PolicyPerMemberVolume       CredentialMountPolicy = "per_member_volume"
	PolicyTeamSharedLockedVol   CredentialMountPolicy = "team_shared_locked_volume"
	PolicyGatewayVirtualKeyOnly CredentialMountPolicy = "gateway_virtual_key_only"
)

var (
	alibabaMetadataIP = netip.MustParseAddr("100.100.100.200")
	awsIPv6MetadataIP = netip.MustParseAddr("fd00:ec2::254")
)

// WorkspacePolicy captures zero-secret guarantees enforced when launching a workspace.
type WorkspacePolicy struct {
	CredentialMountPolicy      CredentialMountPolicy
	DirectLoginAllowed         bool
	StaticCredentialCopyForbid bool
	InjectGatewayEnv           bool
	UpstreamSecretsInWorkspace bool
}

// ResolveWorkspacePolicy derives the workspace credential policy from team model-auth settings.
func ResolveWorkspacePolicy(modelAuthMode, byosAccountSharing string) (WorkspacePolicy, error) {
	switch modelAuthMode {
	case "byos":
		switch byosAccountSharing {
		case "strict_personal":
			return WorkspacePolicy{
				CredentialMountPolicy:      PolicyPerMemberVolume,
				DirectLoginAllowed:         true,
				StaticCredentialCopyForbid: true,
				InjectGatewayEnv:           false,
				UpstreamSecretsInWorkspace: false,
			}, nil
		case "team_shared":
			return WorkspacePolicy{
				CredentialMountPolicy:      PolicyTeamSharedLockedVol,
				DirectLoginAllowed:         true,
				StaticCredentialCopyForbid: true,
				InjectGatewayEnv:           false,
				UpstreamSecretsInWorkspace: false,
			}, nil
		default:
			return WorkspacePolicy{}, fmt.Errorf("invalid byos_account_sharing %q", byosAccountSharing)
		}
	case "litellm_gateway":
		if byosAccountSharing != "strict_personal" && byosAccountSharing != "team_shared" {
			return WorkspacePolicy{}, fmt.Errorf("invalid byos_account_sharing %q", byosAccountSharing)
		}
		return WorkspacePolicy{
			CredentialMountPolicy:      PolicyGatewayVirtualKeyOnly,
			DirectLoginAllowed:         false,
			StaticCredentialCopyForbid: true,
			InjectGatewayEnv:           true,
			UpstreamSecretsInWorkspace: false,
		}, nil
	default:
		return WorkspacePolicy{}, fmt.Errorf("invalid model_auth_mode %q", modelAuthMode)
	}
}

// ValidateGatewayURL validates an optional LiteLLM gateway base URL and rejects unsafe targets.
func ValidateGatewayURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if strings.ContainsAny(trimmed, "?#") {
		return "", fmt.Errorf("invalid gateway URL: query parameters and fragments are forbidden")
	}

	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid gateway URL: %w", err)
	}
	if err := validateSafeHTTPURL(parsed, true); err != nil {
		return "", fmt.Errorf("invalid gateway URL: %w", err)
	}
	parsed.Scheme = strings.ToLower(parsed.Scheme)
	parsed.Host = strings.ToLower(parsed.Host)
	return strings.TrimRight(parsed.String(), "/"), nil
}

// BuildAllowedGatewayURLs validates and deduplicates deployment-approved LiteLLM gateway URLs.
func BuildAllowedGatewayURLs(defaultURL string, extraAllowed []string) ([]string, error) {
	seen := make(map[string]struct{})
	out := make([]string, 0, 1+len(extraAllowed))
	add := func(raw string) error {
		clean, err := ValidateGatewayURL(raw)
		if err != nil {
			return err
		}
		if clean == "" {
			return nil
		}
		if _, exists := seen[clean]; exists {
			return nil
		}
		seen[clean] = struct{}{}
		out = append(out, clean)
		return nil
	}

	if err := add(defaultURL); err != nil {
		return nil, err
	}
	for _, entry := range extraAllowed {
		if err := add(entry); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// IsAllowedGatewayURL returns the normalized target URL iff it matches an operator-approved gateway allowlist entry.
func IsAllowedGatewayURL(target string, allowed []string) (string, bool) {
	if len(allowed) == 0 {
		return "", false
	}
	clean, err := ValidateGatewayURL(target)
	if err != nil || clean == "" {
		return "", false
	}
	for _, permitted := range allowed {
		if clean == permitted {
			return clean, true
		}
	}
	return "", false
}

// ValidateSafeHTTPURL validates an HTTP/HTTPS URL against SSRF targets while optionally allowing query parameters.
func ValidateSafeHTTPURL(raw string, forbidQueryFragment bool) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid URL: %w", err)
	}
	if err := validateSafeHTTPURL(parsed, forbidQueryFragment); err != nil {
		return "", err
	}
	return parsed.String(), nil
}

// WrapHTTPClient returns a shallow-copied HTTP client enforcing safe redirect checks.
func WrapHTTPClient(client *http.Client, defaultTimeout time.Duration, sameOriginOnly bool) *http.Client {
	if client == nil {
		return &http.Client{
			Timeout:       defaultTimeout,
			CheckRedirect: CheckSafeRedirect(sameOriginOnly),
		}
	}
	copied := *client
	if copied.CheckRedirect == nil {
		copied.CheckRedirect = CheckSafeRedirect(sameOriginOnly)
	}
	return &copied
}

// CheckSafeRedirect blocks SSRF metadata redirects, deep chains, and optionally cross-origin redirects.
func CheckSafeRedirect(sameOriginOnly bool) func(req *http.Request, via []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return fmt.Errorf("stopped after %d redirects", len(via))
		}
		if req.URL == nil {
			return fmt.Errorf("redirect missing target URL")
		}
		if err := validateSafeHTTPURL(req.URL, false); err != nil {
			return fmt.Errorf("unsafe redirect target: %w", err)
		}
		if len(via) > 0 && via[0].URL != nil {
			origin := via[0].URL
			sameOrigin := strings.EqualFold(req.URL.Scheme, origin.Scheme) && strings.EqualFold(req.URL.Host, origin.Host)
			if sameOriginOnly && !sameOrigin {
				return fmt.Errorf("cross-origin redirect to %q is forbidden", req.URL.Host)
			}
			if !sameOrigin {
				req.Header.Del("Authorization")
				req.Header.Del("Coder-Session-Token")
			}
		}
		return nil
	}
}

func validateSafeHTTPURL(parsed *url.URL, forbidQueryFragment bool) error {
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("scheme must be http or https")
	}
	if parsed.Host == "" {
		return fmt.Errorf("host is required")
	}
	if parsed.User != nil {
		return fmt.Errorf("embedded credentials are forbidden")
	}
	if forbidQueryFragment && (parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" || parsed.RawFragment != "") {
		return fmt.Errorf("query parameters and fragments are forbidden")
	}

	hostname := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if hostname == "" {
		return fmt.Errorf("host is required")
	}
	if isForbiddenMetadataHost(hostname) {
		return fmt.Errorf("cloud metadata host is forbidden")
	}
	if ip, ipErr := netip.ParseAddr(hostname); ipErr == nil {
		unmapped := ip.Unmap()
		if unmapped.IsLinkLocalUnicast() ||
			unmapped.IsLinkLocalMulticast() ||
			unmapped.IsUnspecified() ||
			unmapped == alibabaMetadataIP ||
			unmapped == awsIPv6MetadataIP {
			return fmt.Errorf("link-local, unspecified, or metadata IP is forbidden")
		}
	}
	return nil
}

func isForbiddenMetadataHost(hostname string) bool {
	switch hostname {
	case "metadata.google.internal",
		"metadata.goog",
		"metadata",
		"instance-data",
		"instance-data.ec2.internal":
		return true
	default:
		return false
	}
}
