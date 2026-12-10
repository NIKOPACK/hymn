// Package harness builds zero-secret launch specifications for My Desk AI harnesses.
package harness

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/hymn-dev/hymn/apps/server/internal/modelauth"
)

// LaunchSpecRequest captures team model-auth and workspace inputs for T3 Code launch.
type LaunchSpecRequest struct {
	TeamID                    string
	MemberID                  string
	WorkspaceID               string
	BranchName                string
	ModelAuthMode             string
	ByosAccountSharing        string
	GatewayBaseURL            string
	DefaultModel              string
	RPMLimit                  int32
	MonthlyBudgetCents        int32
	LocalLLMEnabled           bool
	LocalLLMProviderType      string
	LocalLLMBaseURL           string
	LocalLLMDefaultModel      string
	LocalLLMAirGappedFallback bool
	SkillshareSyncEnabled     bool
	SkillshareSourceDir       string
	SkillshareTargets         []string
	SkillshareRulesLocked     bool
}

// LaunchEnvSpec describes volume mounts and environment variables injected into a workspace container.
type LaunchEnvSpec struct {
	HarnessType                string
	CredentialMountPolicy      modelauth.CredentialMountPolicy
	VolumeName                 string
	LockFile                   string
	DirectLoginAllowed         bool
	StaticCredentialCopyForbid bool
	UpstreamSecretsInWorkspace bool
	Env                        map[string]string
	SecretEnv                  map[string]string
}

// Adapter resolves workspace AI harness launch specifications.
type Adapter interface {
	BuildLaunchSpec(ctx context.Context, req LaunchSpecRequest) (LaunchEnvSpec, error)
}

// T3CodeAdapter implements Adapter for the built-in T3 Code harness (Claude Code + Codex).
type T3CodeAdapter struct {
	gateway         modelauth.GatewayAdapter
	fallbackLiteLLM string
	allowedLiteLLMs []string
}

// NewT3CodeAdapter constructs a T3CodeAdapter using the provided LiteLLM gateway adapter and deployment allowlist.
func NewT3CodeAdapter(gateway modelauth.GatewayAdapter, fallbackLiteLLMBaseURL string, allowedLiteLLMBaseURLs ...string) *T3CodeAdapter {
	cleanFallback, err := modelauth.ValidateGatewayURL(fallbackLiteLLMBaseURL)
	if err != nil {
		cleanFallback = ""
	}
	allowed, buildErr := modelauth.BuildAllowedGatewayURLs(cleanFallback, allowedLiteLLMBaseURLs)
	if buildErr != nil {
		allowed = nil
	}
	return &T3CodeAdapter{
		gateway:         gateway,
		fallbackLiteLLM: cleanFallback,
		allowedLiteLLMs: allowed,
	}
}

// BuildLaunchSpec builds a zero-secret T3 Code container specification matching the team's dual-track policy.
func (a *T3CodeAdapter) BuildLaunchSpec(ctx context.Context, req LaunchSpecRequest) (LaunchEnvSpec, error) {
	policy, err := modelauth.ResolveWorkspacePolicy(req.ModelAuthMode, req.ByosAccountSharing)
	if err != nil {
		return LaunchEnvSpec{}, err
	}

	skillshareSourceDir := ""
	skillshareTargets := ""
	if req.SkillshareSyncEnabled {
		skillshareSourceDir = strings.TrimSpace(req.SkillshareSourceDir)
		if skillshareSourceDir == "" {
			skillshareSourceDir = ".skillshare"
		}
		skillshareTargets = strings.Join(req.SkillshareTargets, ",")
	}

	env := map[string]string{
		"HYMN_HARNESS":                 "t3_code",
		"HYMN_TEAM_ID":                 req.TeamID,
		"HYMN_MEMBER_ID":               req.MemberID,
		"HYMN_WORKSPACE_ID":            req.WorkspaceID,
		"HYMN_BRANCH":                  req.BranchName,
		"T3_CLAUDE_BIN":                "claude",
		"T3_CODEX_BIN":                 "codex",
		"T3_DEVTOOLS_MCP":              "enabled",
		"T3_ALLOW_DIRECT_LOGIN":        "true",
		"HYMN_ENABLE_SKILLSHARE":       strconv.FormatBool(req.SkillshareSyncEnabled),
		"HYMN_SKILLSHARE_SOURCE_DIR":   skillshareSourceDir,
		"HYMN_SKILLSHARE_TARGETS":      skillshareTargets,
		"HYMN_SKILLSHARE_RULES_LOCKED": strconv.FormatBool(req.SkillshareSyncEnabled && req.SkillshareRulesLocked),
	}
	secretEnv := map[string]string{}

	spec := LaunchEnvSpec{
		HarnessType:                "t3_code",
		CredentialMountPolicy:      policy.CredentialMountPolicy,
		DirectLoginAllowed:         policy.DirectLoginAllowed,
		StaticCredentialCopyForbid: policy.StaticCredentialCopyForbid,
		UpstreamSecretsInWorkspace: policy.UpstreamSecretsInWorkspace,
		Env:                        env,
		SecretEnv:                  secretEnv,
	}

	switch policy.CredentialMountPolicy {
	case modelauth.PolicyPerMemberVolume:
		spec.VolumeName = "hymn_byos_member_" + req.MemberID
		env["HYMN_CREDENTIAL_VOLUME"] = spec.VolumeName
		applyLocalLLMEnv(env, req, false)
		return spec, nil

	case modelauth.PolicyTeamSharedLockedVol:
		spec.VolumeName = "hymn_byos_team_" + req.TeamID
		spec.LockFile = "/var/run/hymn/byos-oauth.lock"
		env["HYMN_CREDENTIAL_VOLUME"] = spec.VolumeName
		env["HYMN_CREDENTIAL_LOCK_FILE"] = spec.LockFile
		applyLocalLLMEnv(env, req, false)
		return spec, nil

	case modelauth.PolicyGatewayVirtualKeyOnly:
		env["T3_ALLOW_DIRECT_LOGIN"] = "false"
		gatewayURL := strings.TrimSpace(req.GatewayBaseURL)
		if gatewayURL == "" {
			gatewayURL = a.fallbackLiteLLM
		}

		canFallbackLocal := req.LocalLLMEnabled && req.LocalLLMAirGappedFallback && strings.TrimSpace(req.LocalLLMBaseURL) != ""

		if gatewayURL == "" {
			if canFallbackLocal {
				applyLocalLLMEnv(env, req, true)
				return spec, nil
			}
			return LaunchEnvSpec{}, fmt.Errorf("%w: gateway URL not configured", modelauth.ErrGatewayUnavailable)
		}
		cleanURL, ok := modelauth.IsAllowedGatewayURL(gatewayURL, a.allowedLiteLLMs)
		if !ok {
			return LaunchEnvSpec{}, fmt.Errorf("%w: gateway URL is not permitted by deployment allowlist", modelauth.ErrGatewayUnavailable)
		}
		if a.gateway == nil {
			if canFallbackLocal {
				applyLocalLLMEnv(env, req, true)
				return spec, nil
			}
			return LaunchEnvSpec{}, fmt.Errorf("%w: gateway adapter unavailable", modelauth.ErrGatewayUnavailable)
		}
		grant, grantErr := a.gateway.IssueVirtualKey(ctx, cleanURL, modelauth.VirtualKeyRequest{
			TeamID:             req.TeamID,
			MemberID:           req.MemberID,
			DefaultModel:       req.DefaultModel,
			RPMLimit:           req.RPMLimit,
			MonthlyBudgetCents: req.MonthlyBudgetCents,
		})
		if grantErr != nil {
			if canFallbackLocal {
				applyLocalLLMEnv(env, req, true)
				return spec, nil
			}
			return LaunchEnvSpec{}, grantErr
		}

		env["ANTHROPIC_BASE_URL"] = cleanURL
		env["OPENAI_BASE_URL"] = cleanURL
		if req.DefaultModel != "" {
			env["HYMN_DEFAULT_MODEL"] = req.DefaultModel
		}
		secretEnv["ANTHROPIC_API_KEY"] = grant.VirtualKey
		secretEnv["OPENAI_API_KEY"] = grant.VirtualKey
		secretEnv["LITELLM_VIRTUAL_KEY"] = grant.VirtualKey
		applyLocalLLMEnv(env, req, false)
		return spec, nil

	default:
		return LaunchEnvSpec{}, fmt.Errorf("unsupported credential mount policy %q", policy.CredentialMountPolicy)
	}
}

func applyLocalLLMEnv(env map[string]string, req LaunchSpecRequest, fallbackActive bool) {
	if !req.LocalLLMEnabled {
		return
	}
	baseURL := strings.TrimSpace(req.LocalLLMBaseURL)
	if baseURL == "" {
		return
	}
	env["HYMN_LOCAL_LLM_ENABLED"] = "true"
	env["HYMN_LOCAL_LLM_PROVIDER"] = strings.TrimSpace(req.LocalLLMProviderType)
	env["HYMN_LOCAL_LLM_BASE_URL"] = baseURL
	if strings.TrimSpace(req.LocalLLMDefaultModel) != "" {
		env["HYMN_LOCAL_LLM_MODEL"] = strings.TrimSpace(req.LocalLLMDefaultModel)
	}
	if req.LocalLLMAirGappedFallback {
		env["HYMN_LOCAL_LLM_AIR_GAPPED_FALLBACK"] = "true"
	}
	if req.LocalLLMProviderType == "ollama" {
		env["OLLAMA_HOST"] = baseURL
	}
	if fallbackActive {
		env["HYMN_AIR_GAPPED_FALLBACK_ACTIVE"] = "true"
		env["OPENAI_BASE_URL"] = baseURL
		env["ANTHROPIC_BASE_URL"] = baseURL
		if strings.TrimSpace(req.LocalLLMDefaultModel) != "" {
			env["HYMN_DEFAULT_MODEL"] = strings.TrimSpace(req.LocalLLMDefaultModel)
		}
	}
}
