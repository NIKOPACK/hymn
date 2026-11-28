// Package modelauth resolves dual-track AI credential policies and talks to LiteLLM.
package modelauth

import (
	"fmt"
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

// ValidateGatewayURL validates an optional LiteLLM gateway base URL and rejects embedded credentials.
func ValidateGatewayURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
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

	return strings.TrimRight(parsed.String(), "/"), nil
}
