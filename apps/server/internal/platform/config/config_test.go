package config_test

import (
	"slices"
	"testing"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/platform/config"
)

func TestLoad(t *testing.T) {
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
				if cfg.HTTPAddr != ":8080" {
					t.Fatalf("HTTPAddr = %q, want :8080", cfg.HTTPAddr)
				}
				if cfg.RegistrationMode != config.RegistrationInviteOnly {
					t.Fatalf("RegistrationMode = %q, want invite_only", cfg.RegistrationMode)
				}
				if cfg.SessionTTL != 7*24*time.Hour {
					t.Fatalf("SessionTTL = %v, want 168h", cfg.SessionTTL)
				}
				if len(cfg.TrustedOrigins) != 0 {
					t.Fatalf("TrustedOrigins = %v, want empty", cfg.TrustedOrigins)
				}
			},
		},
		{
			name: "open mode, valid litellm url, and trusted origins",
			env: map[string]string{
				"HYMN_REGISTRATION_MODE": "open",
				"HYMN_LITELLM_BASE_URL":  "https://litellm.internal:4000/",
				"HYMN_SESSION_TTL_HOURS": "24",
				"HYMN_TRUSTED_ORIGINS":   "http://localhost:5173/, HTTPS://App.Hymn.Dev",
			},
			check: func(t *testing.T, cfg config.Config) {
				t.Helper()
				if cfg.RegistrationMode != config.RegistrationOpen {
					t.Fatalf("RegistrationMode = %q, want open", cfg.RegistrationMode)
				}
				if cfg.LiteLLMBaseURL != "https://litellm.internal:4000" {
					t.Fatalf("LiteLLMBaseURL = %q, want trimmed url", cfg.LiteLLMBaseURL)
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
			name: "invalid registration mode",
			env: map[string]string{
				"HYMN_REGISTRATION_MODE": "public",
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
			name: "reject trusted origin with credentials",
			env: map[string]string{
				"HYMN_TRUSTED_ORIGINS": "https://user@app.hymn.dev",
			},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HYMN_HTTP_ADDR", tc.env["HYMN_HTTP_ADDR"])
			t.Setenv("HYMN_DATABASE_URL", tc.env["HYMN_DATABASE_URL"])
			t.Setenv("HYMN_REGISTRATION_MODE", tc.env["HYMN_REGISTRATION_MODE"])
			t.Setenv("HYMN_VERSION", tc.env["HYMN_VERSION"])
			t.Setenv("HYMN_LITELLM_BASE_URL", tc.env["HYMN_LITELLM_BASE_URL"])
			t.Setenv("LITELLM_MASTER_KEY", tc.env["LITELLM_MASTER_KEY"])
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
