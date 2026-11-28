// Package modelauth resolves dual-track AI credential policies and talks to LiteLLM.
package modelauth

import (
	"fmt"
	"net/netip"
	"net/url"
	"strings"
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
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("invalid gateway URL: scheme must be http or https")
	}
	if parsed.Host == "" {
		return "", fmt.Errorf("invalid gateway URL: host is required")
	}
	if parsed.User != nil {
		return "", fmt.Errorf("invalid gateway URL: embedded credentials are forbidden")
	}
	if parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" || parsed.RawFragment != "" {
		return "", fmt.Errorf("invalid gateway URL: query parameters and fragments are forbidden")
	}

	hostname := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if hostname == "" {
		return "", fmt.Errorf("invalid gateway URL: host is required")
	}
	if isForbiddenMetadataHost(hostname) {
		return "", fmt.Errorf("invalid gateway URL: cloud metadata host is forbidden")
	}
	if ip, ipErr := netip.ParseAddr(hostname); ipErr == nil {
		unmapped := ip.Unmap()
		if unmapped.IsLinkLocalUnicast() ||
			unmapped.IsLinkLocalMulticast() ||
			unmapped.IsUnspecified() ||
			unmapped == alibabaMetadataIP ||
			unmapped == awsIPv6MetadataIP {
			return "", fmt.Errorf("invalid gateway URL: link-local, unspecified, or metadata IP is forbidden")
		}
	}

	return strings.TrimRight(parsed.String(), "/"), nil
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
