package modelauth_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/modelauth"
)

type roundTripFunc func(req *http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestResolveWorkspacePolicy(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		mode       string
		sharing    string
		wantPolicy modelauth.WorkspacePolicy
		wantErr    bool
	}{
		{
			name:    "byos strict personal",
			mode:    "byos",
			sharing: "strict_personal",
			wantPolicy: modelauth.WorkspacePolicy{
				CredentialMountPolicy:      modelauth.PolicyPerMemberVolume,
				DirectLoginAllowed:         true,
				StaticCredentialCopyForbid: true,
				InjectGatewayEnv:           false,
				UpstreamSecretsInWorkspace: false,
			},
		},
		{
			name:    "byos team shared",
			mode:    "byos",
			sharing: "team_shared",
			wantPolicy: modelauth.WorkspacePolicy{
				CredentialMountPolicy:      modelauth.PolicyTeamSharedLockedVol,
				DirectLoginAllowed:         true,
				StaticCredentialCopyForbid: true,
				InjectGatewayEnv:           false,
				UpstreamSecretsInWorkspace: false,
			},
		},
		{
			name:    "litellm gateway",
			mode:    "litellm_gateway",
			sharing: "strict_personal",
			wantPolicy: modelauth.WorkspacePolicy{
				CredentialMountPolicy:      modelauth.PolicyGatewayVirtualKeyOnly,
				DirectLoginAllowed:         false,
				StaticCredentialCopyForbid: true,
				InjectGatewayEnv:           true,
				UpstreamSecretsInWorkspace: false,
			},
		},
		{
			name:    "unknown mode fails closed",
			mode:    "custom",
			sharing: "strict_personal",
			wantErr: true,
		},
		{
			name:    "unknown sharing fails closed",
			mode:    "byos",
			sharing: "copy_files",
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := modelauth.ResolveWorkspacePolicy(tc.mode, tc.sharing)
			if tc.wantErr {
				if err == nil {
					t.Fatal("ResolveWorkspacePolicy() expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("ResolveWorkspacePolicy() unexpected error: %v", err)
			}
			if got != tc.wantPolicy {
				t.Fatalf("ResolveWorkspacePolicy() = %+v, want %+v", got, tc.wantPolicy)
			}
		})
	}
}

func TestValidateGatewayURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		raw     string
		want    string
		wantErr bool
	}{
		{name: "empty allowed", raw: "  ", want: ""},
		{name: "valid https trimmed", raw: " https://litellm.example.com/ ", want: "https://litellm.example.com"},
		{name: "valid docker service hostname", raw: "http://litellm:4000", want: "http://litellm:4000"},
		{name: "valid rfc1918 lan ip", raw: "http://10.0.0.10:4000", want: "http://10.0.0.10:4000"},
		{name: "bad scheme", raw: "ws://litellm.example.com", wantErr: true},
		{name: "missing host", raw: "https://", wantErr: true},
		{name: "embedded credentials rejected", raw: "https://user:secret@litellm.example.com", wantErr: true},
		{name: "query string rejected", raw: "https://litellm.example.com?token=abc", wantErr: true},
		{name: "fragment rejected", raw: "https://litellm.example.com#section", wantErr: true},
		{name: "aws link-local metadata ip rejected", raw: "http://169.254.169.254/latest", wantErr: true},
		{name: "ipv4-mapped ipv6 metadata ip rejected", raw: "http://[::ffff:169.254.169.254]", wantErr: true},
		{name: "gcp metadata host rejected", raw: "http://metadata.google.internal/computeMetadata/v1/", wantErr: true},
		{name: "gcp metadata host trailing dot rejected", raw: "http://metadata.google.internal.", wantErr: true},
		{name: "alibaba metadata ip rejected", raw: "http://100.100.100.200", wantErr: true},
		{name: "unspecified ip rejected", raw: "http://0.0.0.0:4000", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := modelauth.ValidateGatewayURL(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatal("ValidateGatewayURL() expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("ValidateGatewayURL() unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("ValidateGatewayURL() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestLiteLLMAdapterCheckHealthAndIssueKey(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		baseURL   string
		masterKey string
		rt        roundTripFunc
		wantErr   error
	}{
		{
			name:    "health check 200 ok",
			baseURL: "http://litellm:4000",
			rt: func(req *http.Request) (*http.Response, error) {
				if req.URL.String() != "http://litellm:4000/health/liveliness" {
					t.Fatalf("unexpected URL: %s", req.URL.String())
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader("ok")),
					Header:     make(http.Header),
				}, nil
			},
		},
		{
			name:    "empty url fails closed",
			baseURL: "",
			rt:      nil,
			wantErr: modelauth.ErrGatewayUnavailable,
		},
		{
			name:    "non-2xx returns unavailable",
			baseURL: "http://litellm:4000",
			rt: func(_ *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusServiceUnavailable,
					Body:       io.NopCloser(strings.NewReader("down")),
					Header:     make(http.Header),
				}, nil
			},
			wantErr: modelauth.ErrGatewayUnavailable,
		},
		{
			name:    "transport error returns unavailable",
			baseURL: "http://litellm:4000",
			rt: func(_ *http.Request) (*http.Response, error) {
				return nil, errors.New("dial tcp timeout")
			},
			wantErr: modelauth.ErrGatewayUnavailable,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			client := &http.Client{Transport: tc.rt}
			adapter := modelauth.NewLiteLLMAdapter(client, tc.masterKey)
			err := adapter.CheckHealth(context.Background(), tc.baseURL)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("CheckHealth() error = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("CheckHealth() unexpected error: %v", err)
			}
		})
	}

	t.Run("issue virtual key sends master key header and hides it on failure", func(t *testing.T) {
		t.Parallel()
		client := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.Header.Get("Authorization") != "Bearer sk-master-secret" {
					t.Fatalf("missing bearer header: %q", req.Header.Get("Authorization"))
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(`{"key":"sk-virtual-123"}`)),
					Header:     make(http.Header),
				}, nil
			}),
		}
		adapter := modelauth.NewLiteLLMAdapter(client, "sk-master-secret")
		grant, err := adapter.IssueVirtualKey(context.Background(), "http://litellm:4000", modelauth.VirtualKeyRequest{
			TeamID:             "team-1",
			MemberID:           "member-1",
			DefaultModel:       "claude-sonnet-4",
			RPMLimit:           60,
			MonthlyBudgetCents: 5000,
		})
		if err != nil {
			t.Fatalf("IssueVirtualKey() unexpected error: %v", err)
		}
		if grant.VirtualKey != "sk-virtual-123" {
			t.Fatalf("VirtualKey = %q, want sk-virtual-123", grant.VirtualKey)
		}

		noKeyAdapter := modelauth.NewLiteLLMAdapter(client, "")
		if _, err := noKeyAdapter.IssueVirtualKey(context.Background(), "http://litellm:4000", modelauth.VirtualKeyRequest{}); !errors.Is(err, modelauth.ErrGatewayUnavailable) {
			t.Fatalf("expected ErrGatewayUnavailable when master key missing, got %v", err)
		}
	})

	t.Run("redirect to metadata host or cross-origin fails closed", func(t *testing.T) {
		t.Parallel()
		for _, target := range []string{"http://169.254.169.254/latest/meta-data", "https://evil.example.com/key"} {
			client := &http.Client{
				Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
					if req.URL.Host == "litellm:4000" {
						hdr := make(http.Header)
						hdr.Set("Location", target)
						return &http.Response{
							StatusCode: http.StatusFound,
							Body:       io.NopCloser(strings.NewReader("")),
							Header:     hdr,
							Request:    req,
						}, nil
					}
					t.Fatalf("client followed forbidden redirect to %s", req.URL.String())
					return nil, nil
				}),
			}
			adapter := modelauth.NewLiteLLMAdapter(client, "sk-master-secret")
			if err := adapter.CheckHealth(context.Background(), "http://litellm:4000"); !errors.Is(err, modelauth.ErrGatewayUnavailable) {
				t.Fatalf("CheckHealth(redirect %s) err = %v, want ErrGatewayUnavailable", target, err)
			}
		}
	})
}
