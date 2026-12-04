package harness_test

import (
	"context"
	"errors"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/harness"
	"github.com/hymn-dev/hymn/apps/server/internal/modelauth"
)

type fakeGateway struct {
	virtualKey string
	err        error
	calledURLs []string
}

func (f *fakeGateway) CheckHealth(_ context.Context, _ string) error {
	return f.err
}

func (f *fakeGateway) IssueVirtualKey(_ context.Context, baseURL string, _ modelauth.VirtualKeyRequest) (modelauth.VirtualKeyGrant, error) {
	f.calledURLs = append(f.calledURLs, baseURL)
	if f.err != nil {
		return modelauth.VirtualKeyGrant{}, f.err
	}
	return modelauth.VirtualKeyGrant{VirtualKey: f.virtualKey}, nil
}

func TestT3CodeAdapterBuildLaunchSpec(t *testing.T) {
	t.Parallel()

	t.Run("byos strict_personal uses per-member volume with zero gateway secrets", func(t *testing.T) {
		t.Parallel()
		adapter := harness.NewT3CodeAdapter(&fakeGateway{}, "")
		spec, err := adapter.BuildLaunchSpec(context.Background(), harness.LaunchSpecRequest{
			TeamID:             "team-1",
			MemberID:           "member-1",
			WorkspaceID:        "ws-1",
			BranchName:         "feat/task-1",
			ModelAuthMode:      "byos",
			ByosAccountSharing: "strict_personal",
		})
		if err != nil {
			t.Fatalf("BuildLaunchSpec() error = %v", err)
		}
		if spec.CredentialMountPolicy != modelauth.PolicyPerMemberVolume ||
			spec.VolumeName != "hymn_byos_member_member-1" ||
			!spec.DirectLoginAllowed ||
			!spec.StaticCredentialCopyForbid ||
			spec.UpstreamSecretsInWorkspace ||
			len(spec.SecretEnv) != 0 {
			t.Fatalf("unexpected strict_personal spec: %+v", spec)
		}
	})

	t.Run("byos team_shared mounts locked shared volume", func(t *testing.T) {
		t.Parallel()
		adapter := harness.NewT3CodeAdapter(&fakeGateway{}, "")
		spec, err := adapter.BuildLaunchSpec(context.Background(), harness.LaunchSpecRequest{
			TeamID:             "team-1",
			MemberID:           "member-2",
			WorkspaceID:        "ws-2",
			BranchName:         "feat/task-2",
			ModelAuthMode:      "byos",
			ByosAccountSharing: "team_shared",
		})
		if err != nil {
			t.Fatalf("BuildLaunchSpec() error = %v", err)
		}
		if spec.CredentialMountPolicy != modelauth.PolicyTeamSharedLockedVol ||
			spec.VolumeName != "hymn_byos_team_team-1" ||
			spec.LockFile == "" ||
			!spec.StaticCredentialCopyForbid {
			t.Fatalf("unexpected team_shared spec: %+v", spec)
		}
	})

	t.Run("litellm_gateway issues virtual key and blocks direct login without upstream master key", func(t *testing.T) {
		t.Parallel()
		adapter := harness.NewT3CodeAdapter(&fakeGateway{virtualKey: "sk-virt-999"}, "http://litellm:4000")
		spec, err := adapter.BuildLaunchSpec(context.Background(), harness.LaunchSpecRequest{
			TeamID:             "team-1",
			MemberID:           "member-1",
			WorkspaceID:        "ws-3",
			BranchName:         "feat/task-3",
			ModelAuthMode:      "litellm_gateway",
			ByosAccountSharing: "strict_personal",
			DefaultModel:       "claude-sonnet-4",
		})
		if err != nil {
			t.Fatalf("BuildLaunchSpec() error = %v", err)
		}
		if spec.CredentialMountPolicy != modelauth.PolicyGatewayVirtualKeyOnly ||
			spec.DirectLoginAllowed ||
			spec.UpstreamSecretsInWorkspace ||
			spec.Env["T3_ALLOW_DIRECT_LOGIN"] != "false" ||
			spec.Env["ANTHROPIC_BASE_URL"] != "http://litellm:4000" ||
			spec.SecretEnv["LITELLM_VIRTUAL_KEY"] != "sk-virt-999" {
			t.Fatalf("unexpected gateway spec: %+v", spec)
		}
		for _, forbidden := range []string{"LITELLM_MASTER_KEY", "HYMN_MASTER_KEY", "DOCKER_HOST"} {
			if _, ok := spec.Env[forbidden]; ok {
				t.Fatalf("forbidden env %q present", forbidden)
			}
			if _, ok := spec.SecretEnv[forbidden]; ok {
				t.Fatalf("forbidden secretEnv %q present", forbidden)
			}
		}
	})

	t.Run("litellm_gateway fails closed when virtual key issuance fails", func(t *testing.T) {
		t.Parallel()
		adapter := harness.NewT3CodeAdapter(&fakeGateway{err: modelauth.ErrGatewayUnavailable}, "http://litellm:4000")
		_, err := adapter.BuildLaunchSpec(context.Background(), harness.LaunchSpecRequest{
			TeamID:             "team-1",
			MemberID:           "member-1",
			WorkspaceID:        "ws-4",
			BranchName:         "feat/task-4",
			ModelAuthMode:      "litellm_gateway",
			ByosAccountSharing: "strict_personal",
		})
		if !errors.Is(err, modelauth.ErrGatewayUnavailable) {
			t.Fatalf("BuildLaunchSpec() err = %v, want ErrGatewayUnavailable", err)
		}
	})

	t.Run("litellm_gateway rejects non-allowlisted gatewayBaseUrl without calling gateway and accepts explicit allowlist", func(t *testing.T) {
		t.Parallel()
		gw := &fakeGateway{virtualKey: "sk-virt-allowlisted"}
		adapter := harness.NewT3CodeAdapter(gw, "http://litellm:4000", "https://litellm-eu.internal:4000")

		_, err := adapter.BuildLaunchSpec(context.Background(), harness.LaunchSpecRequest{
			TeamID:             "team-1",
			MemberID:           "member-1",
			WorkspaceID:        "ws-5",
			BranchName:         "feat/task-5",
			ModelAuthMode:      "litellm_gateway",
			ByosAccountSharing: "strict_personal",
			GatewayBaseURL:     "https://attacker.example.com",
		})
		if !errors.Is(err, modelauth.ErrGatewayUnavailable) {
			t.Fatalf("BuildLaunchSpec(attacker) err = %v, want ErrGatewayUnavailable", err)
		}
		if len(gw.calledURLs) != 0 {
			t.Fatalf("IssueVirtualKey called on disallowed gateway: %+v", gw.calledURLs)
		}

		spec, err := adapter.BuildLaunchSpec(context.Background(), harness.LaunchSpecRequest{
			TeamID:             "team-1",
			MemberID:           "member-1",
			WorkspaceID:        "ws-6",
			BranchName:         "feat/task-6",
			ModelAuthMode:      "litellm_gateway",
			ByosAccountSharing: "strict_personal",
			GatewayBaseURL:     "HTTPS://LiteLLM-EU.internal:4000/",
		})
		if err != nil {
			t.Fatalf("BuildLaunchSpec(allowlisted) error = %v", err)
		}
		if spec.Env["ANTHROPIC_BASE_URL"] != "https://litellm-eu.internal:4000" {
			t.Fatalf("ANTHROPIC_BASE_URL = %q, want normalized allowlisted URL", spec.Env["ANTHROPIC_BASE_URL"])
		}
		if len(gw.calledURLs) != 1 || gw.calledURLs[0] != "https://litellm-eu.internal:4000" {
			t.Fatalf("calledURLs = %+v, want [https://litellm-eu.internal:4000]", gw.calledURLs)
		}
	})

	t.Run("local_llm air-gapped fallback activates when gateway is unreachable without leaking API keys", func(t *testing.T) {
		t.Parallel()
		adapter := harness.NewT3CodeAdapter(&fakeGateway{err: modelauth.ErrGatewayUnavailable}, "http://litellm:4000")
		spec, err := adapter.BuildLaunchSpec(context.Background(), harness.LaunchSpecRequest{
			TeamID:                    "team-1",
			MemberID:                  "member-1",
			WorkspaceID:               "ws-7",
			BranchName:                "feat/task-7",
			ModelAuthMode:             "litellm_gateway",
			ByosAccountSharing:        "strict_personal",
			LocalLLMEnabled:           true,
			LocalLLMProviderType:      "ollama",
			LocalLLMBaseURL:           "http://host.docker.internal:11434",
			LocalLLMDefaultModel:      "qwen2.5-coder:14b",
			LocalLLMAirGappedFallback: true,
		})
		if err != nil {
			t.Fatalf("BuildLaunchSpec(air-gapped fallback) error = %v", err)
		}
		if spec.Env["HYMN_AIR_GAPPED_FALLBACK_ACTIVE"] != "true" ||
			spec.Env["OPENAI_BASE_URL"] != "http://host.docker.internal:11434" ||
			spec.Env["OLLAMA_HOST"] != "http://host.docker.internal:11434" ||
			spec.Env["HYMN_LOCAL_LLM_MODEL"] != "qwen2.5-coder:14b" ||
			len(spec.SecretEnv) != 0 {
			t.Fatalf("unexpected fallback spec: %+v", spec)
		}
	})
}
