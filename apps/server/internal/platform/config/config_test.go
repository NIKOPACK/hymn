package config_test

import (
	"encoding/base64"
	"slices"
	"testing"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/platform/config"
)

func TestLoad(t *testing.T) {
	validKey := base64.StdEncoding.EncodeToString(make([]byte, 32))

	tests := []struct {
		name    string
		env     map[string]string
		wantErr bool
		check   func(t *testing.T, cfg config.Config)
	}{
		{
			name: "defaults",
			env:  map[string]string{},
			check: func(t *testing.T, cfg config.Config) {
				t.Helper()
				if cfg.Domain != "localhost" {
					t.Fatalf("Domain = %q, want localhost", cfg.Domain)
				}
				if cfg.HTTPAddr != ":8080" {
					t.Fatalf("HTTPAddr = %q, want :8080", cfg.HTTPAddr)
				}
				if cfg.RegistrationMode != config.RegistrationInviteOnly {
					t.Fatalf("RegistrationMode = %q, want invite_only", cfg.RegistrationMode)
				}
				if cfg.SessionTTL != 7*24*time.Hour {
					t.Fatalf("SessionTTL = %v, want 168h", cfg.SessionTTL)
				}
				if cfg.WorkspaceMaxTotalMemoryMB != 6144 {
					t.Fatalf("WorkspaceMaxTotalMemoryMB = %d, want 6144", cfg.WorkspaceMaxTotalMemoryMB)
				}
				if cfg.CoderTemplateID != "" || cfg.CoderTemplateName != "hymn-my-desk" {
					t.Fatalf("CoderTemplate = (%q, %q), want (\"\", \"hymn-my-desk\")", cfg.CoderTemplateID, cfg.CoderTemplateName)
				}
				if len(cfg.TrustedOrigins) != 0 {
					t.Fatalf("TrustedOrigins = %v, want empty", cfg.TrustedOrigins)
				}
			},
		},
		{
			name: "open mode, valid urls, master key, and memory limit",
			env: map[string]string{
				"HYMN_DOMAIN":                        "Hymn.Example.com",
				"HYMN_REGISTRATION_MODE":             "open",
				"HYMN_MASTER_KEY":                    validKey,
				"HYMN_LITELLM_BASE_URL":              "https://litellm.internal:4000/",
				"HYMN_LITELLM_ALLOWED_URLS":          "HTTPS://LiteLLM-EU.Internal:4000/, http://litellm-backup:4000",
				"CODER_ACCESS_URL":                   "http://coder:7080/",
				"CODER_TEMPLATE_ID":                  "55555555-5555-4555-8555-555555555555",
				"CODER_TEMPLATE_NAME":                "custom-hymn-desk",
				"HYMN_FORGEJO_BASE_URL":              "http://forgejo:3000/",
				"HYMN_WORKSPACE_MAX_TOTAL_MEMORY_MB": "8192",
				"HYMN_SESSION_TTL_HOURS":             "24",
				"HYMN_TRUSTED_ORIGINS":               "http://localhost:5173/, HTTPS://App.Hymn.Dev",
			},
			check: func(t *testing.T, cfg config.Config) {
				t.Helper()
				if cfg.Domain != "hymn.example.com" {
					t.Fatalf("Domain = %q, want hymn.example.com", cfg.Domain)
				}
				if cfg.RegistrationMode != config.RegistrationOpen {
					t.Fatalf("RegistrationMode = %q, want open", cfg.RegistrationMode)
				}
				if cfg.LiteLLMBaseURL != "https://litellm.internal:4000" {
					t.Fatalf("LiteLLMBaseURL = %q, want trimmed url", cfg.LiteLLMBaseURL)
				}
				wantAllowed := []string{"https://litellm-eu.internal:4000", "http://litellm-backup:4000"}
				if !slices.Equal(cfg.LiteLLMAllowedURLs, wantAllowed) {
					t.Fatalf("LiteLLMAllowedURLs = %v, want %v", cfg.LiteLLMAllowedURLs, wantAllowed)
				}
				if cfg.CoderAccessURL != "http://coder:7080" {
					t.Fatalf("CoderAccessURL = %q, want trimmed url", cfg.CoderAccessURL)
				}
				if cfg.CoderTemplateID != "55555555-5555-4555-8555-555555555555" || cfg.CoderTemplateName != "custom-hymn-desk" {
					t.Fatalf("CoderTemplate = (%q, %q)", cfg.CoderTemplateID, cfg.CoderTemplateName)
				}
				if cfg.ForgejoBaseURL != "http://forgejo:3000" {
					t.Fatalf("ForgejoBaseURL = %q, want trimmed url", cfg.ForgejoBaseURL)
				}
				if cfg.WorkspaceMaxTotalMemoryMB != 8192 {
					t.Fatalf("WorkspaceMaxTotalMemoryMB = %d, want 8192", cfg.WorkspaceMaxTotalMemoryMB)
				}
				if cfg.SessionTTL != 24*time.Hour {
					t.Fatalf("SessionTTL = %v, want 24h", cfg.SessionTTL)
				}
				wantOrigins := []string{"http://localhost:5173", "https://app.hymn.dev"}
				if !slices.Equal(cfg.TrustedOrigins, wantOrigins) {
					t.Fatalf("TrustedOrigins = %v, want %v", cfg.TrustedOrigins, wantOrigins)
				}
			},
		},
		{
			name: "invalid domain with scheme",
			env: map[string]string{
				"HYMN_DOMAIN": "https://hymn.example.com",
			},
			wantErr: true,
		},
		{
			name: "invalid registration mode",
			env: map[string]string{
				"HYMN_REGISTRATION_MODE": "public",
			},
			wantErr: true,
		},
		{
			name: "invalid master key length",
			env: map[string]string{
				"HYMN_MASTER_KEY": "c2hvcnQ=",
			},
			wantErr: true,
		},
		{
			name: "reject litellm url with embedded credentials",
			env: map[string]string{
				"HYMN_LITELLM_BASE_URL": "https://user:pass@litellm.internal:4000",
			},
			wantErr: true,
		},
		{
			name: "reject non-http litellm scheme",
			env: map[string]string{
				"HYMN_LITELLM_BASE_URL": "ftp://litellm.internal:4000",
			},
			wantErr: true,
		},
		{
			name: "reject litellm url with query or fragment",
			env: map[string]string{
				"HYMN_LITELLM_BASE_URL": "https://litellm.internal:4000?foo=bar",
			},
			wantErr: true,
		},
		{
			name: "reject litellm url pointing to cloud metadata",
			env: map[string]string{
				"HYMN_LITELLM_BASE_URL": "http://169.254.169.254",
			},
			wantErr: true,
		},
		{
			name: "reject invalid coder url",
			env: map[string]string{
				"CODER_ACCESS_URL": "http://169.254.169.254",
			},
			wantErr: true,
		},
		{
			name: "reject non-uuid coder template id",
			env: map[string]string{
				"CODER_TEMPLATE_ID": "hymn-my-desk",
			},
			wantErr: true,
		},
		{
			name: "reject invalid coder template name",
			env: map[string]string{
				"CODER_TEMPLATE_NAME": "../evil",
			},
			wantErr: true,
		},
		{
			name: "reject invalid workspace max memory",
			env: map[string]string{
				"HYMN_WORKSPACE_MAX_TOTAL_MEMORY_MB": "128",
			},
			wantErr: true,
		},
		{
			name: "reject invalid session ttl hours",
			env: map[string]string{
				"HYMN_SESSION_TTL_HOURS": "0",
			},
			wantErr: true,
		},
		{
			name: "reject trusted origin with path",
			env: map[string]string{
				"HYMN_TRUSTED_ORIGINS": "https://app.hymn.dev/path",
			},
			wantErr: true,
		},
		{
			name: "reject litellm allowed url with query",
			env: map[string]string{
				"HYMN_LITELLM_ALLOWED_URLS": "https://litellm.internal:4000?bad=1",
			},
			wantErr: true,
		},
		{
			name: "reject trusted origin with credentials",
			env: map[string]string{
				"HYMN_TRUSTED_ORIGINS": "https://user@app.hymn.dev",
			},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HYMN_DOMAIN", tc.env["HYMN_DOMAIN"])
			t.Setenv("HYMN_HTTP_ADDR", tc.env["HYMN_HTTP_ADDR"])
			t.Setenv("HYMN_DATABASE_URL", tc.env["HYMN_DATABASE_URL"])
			t.Setenv("HYMN_REGISTRATION_MODE", tc.env["HYMN_REGISTRATION_MODE"])
			t.Setenv("HYMN_VERSION", tc.env["HYMN_VERSION"])
			t.Setenv("HYMN_MASTER_KEY", tc.env["HYMN_MASTER_KEY"])
			t.Setenv("HYMN_LITELLM_BASE_URL", tc.env["HYMN_LITELLM_BASE_URL"])
			t.Setenv("HYMN_LITELLM_ALLOWED_URLS", tc.env["HYMN_LITELLM_ALLOWED_URLS"])
			t.Setenv("LITELLM_MASTER_KEY", tc.env["LITELLM_MASTER_KEY"])
			t.Setenv("CODER_ACCESS_URL", tc.env["CODER_ACCESS_URL"])
			t.Setenv("CODER_SESSION_TOKEN", tc.env["CODER_SESSION_TOKEN"])
			t.Setenv("CODER_TEMPLATE_ID", tc.env["CODER_TEMPLATE_ID"])
			t.Setenv("CODER_TEMPLATE_NAME", tc.env["CODER_TEMPLATE_NAME"])
			t.Setenv("HYMN_FORGEJO_BASE_URL", tc.env["HYMN_FORGEJO_BASE_URL"])
			t.Setenv("HYMN_WORKSPACE_MAX_TOTAL_MEMORY_MB", tc.env["HYMN_WORKSPACE_MAX_TOTAL_MEMORY_MB"])
			t.Setenv("HYMN_SESSION_TTL_HOURS", tc.env["HYMN_SESSION_TTL_HOURS"])
			t.Setenv("HYMN_TRUSTED_ORIGINS", tc.env["HYMN_TRUSTED_ORIGINS"])

			cfg, err := config.Load()
			if tc.wantErr {
				if err == nil {
					t.Fatalf("Load() expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() unexpected error: %v", err)
			}
			if tc.check != nil {
				tc.check(t, cfg)
			}
		})
	}
}
