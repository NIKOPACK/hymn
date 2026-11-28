// Package config loads and validates Hymn server runtime configuration.
package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/crypto"
	"github.com/hymn-dev/hymn/apps/server/internal/modelauth"
	"github.com/hymn-dev/hymn/apps/server/internal/workspace"
)

// RegistrationMode defines whether new users can self-register or require an invitation.
type RegistrationMode string

// Registration modes supported by the platform.
const (
	RegistrationInviteOnly RegistrationMode = "invite_only"
	RegistrationOpen       RegistrationMode = "open"
)

const (
	defaultSessionTTL                = 7 * 24 * time.Hour
	defaultWorkspaceMaxTotalMemoryMB = int32(6144)
)

// Config holds runtime settings for the Hymn server.
type Config struct {
	Domain                    string
	HTTPAddr                  string
	DatabaseURL               string
	RegistrationMode          RegistrationMode
	Version                   string
	MasterKey                 string
	LiteLLMBaseURL            string
	LiteLLMAllowedURLs        []string
	LiteLLMMasterKey          string
	CoderAccessURL            string
	CoderSessionToken         string
	CoderTemplateID           string
	CoderTemplateName         string
	ForgejoBaseURL            string
	WorkspaceMaxTotalMemoryMB int32
	SessionTTL                time.Duration
	TrustedOrigins            []string
}

// Load reads environment variables and validates runtime configuration.
func Load() (Config, error) {
	domain := strings.ToLower(strings.TrimSpace(os.Getenv("HYMN_DOMAIN")))
	if domain == "" {
		domain = "localhost"
	}
	if err := validateDomain(domain); err != nil {
		return Config{}, err
	}

	addr := strings.TrimSpace(os.Getenv("HYMN_HTTP_ADDR"))
	if addr == "" {
		addr = ":8080"
	}

	dbURL := strings.TrimSpace(os.Getenv("HYMN_DATABASE_URL"))

	regRaw := strings.TrimSpace(os.Getenv("HYMN_REGISTRATION_MODE"))
	if regRaw == "" {
		regRaw = string(RegistrationInviteOnly)
	}

	regMode := RegistrationMode(regRaw)
	if regMode != RegistrationInviteOnly && regMode != RegistrationOpen {
		return Config{}, fmt.Errorf("invalid HYMN_REGISTRATION_MODE %q: must be invite_only or open", regRaw)
	}

	version := strings.TrimSpace(os.Getenv("HYMN_VERSION"))
	if version == "" {
		version = "0.1.0-dev"
	}

	masterKey := strings.TrimSpace(os.Getenv("HYMN_MASTER_KEY"))
	if masterKey != "" {
		if _, err := crypto.ValidateBase64MasterKey(masterKey); err != nil {
			return Config{}, err
		}
	}

	liteLLMBaseURL, err := modelauth.ValidateGatewayURL(os.Getenv("HYMN_LITELLM_BASE_URL"))
	if err != nil {
		return Config{}, fmt.Errorf("invalid HYMN_LITELLM_BASE_URL: %w", err)
	}

	liteLLMAllowedURLs, err := parseAllowedGatewayURLs(os.Getenv("HYMN_LITELLM_ALLOWED_URLS"))
	if err != nil {
		return Config{}, err
	}

	liteLLMMasterKey := strings.TrimSpace(os.Getenv("LITELLM_MASTER_KEY"))

	coderAccessURL, err := modelauth.ValidateGatewayURL(os.Getenv("CODER_ACCESS_URL"))
	if err != nil {
		return Config{}, fmt.Errorf("invalid CODER_ACCESS_URL: %w", err)
	}
	coderSessionToken := strings.TrimSpace(os.Getenv("CODER_SESSION_TOKEN"))

	coderTemplateID := strings.TrimSpace(os.Getenv("CODER_TEMPLATE_ID"))
	if coderTemplateID != "" {
		if !workspace.IsValidUUID(coderTemplateID) {
			return Config{}, fmt.Errorf("invalid CODER_TEMPLATE_ID %q: must be a valid UUID", coderTemplateID)
		}
		coderTemplateID = strings.ToLower(coderTemplateID)
	}
	coderTemplateName := strings.TrimSpace(os.Getenv("CODER_TEMPLATE_NAME"))
	if coderTemplateName == "" {
		coderTemplateName = workspace.DefaultCoderTemplateName
	}
	if err := workspace.ValidateTemplateName(coderTemplateName); err != nil {
		return Config{}, fmt.Errorf("invalid CODER_TEMPLATE_NAME %q: %w", coderTemplateName, err)
	}

	forgejoBaseURL, err := modelauth.ValidateGatewayURL(os.Getenv("HYMN_FORGEJO_BASE_URL"))
	if err != nil {
		return Config{}, fmt.Errorf("invalid HYMN_FORGEJO_BASE_URL: %w", err)
	}

	maxMemMB := defaultWorkspaceMaxTotalMemoryMB
	if memRaw := strings.TrimSpace(os.Getenv("HYMN_WORKSPACE_MAX_TOTAL_MEMORY_MB")); memRaw != "" {
		parsedMem, convErr := strconv.Atoi(memRaw)
		if convErr != nil || parsedMem < 512 || parsedMem > 262144 {
			return Config{}, fmt.Errorf("invalid HYMN_WORKSPACE_MAX_TOTAL_MEMORY_MB %q: must be between 512 and 262144", memRaw)
		}
		maxMemMB = int32(parsedMem)
	}

	sessionTTL := defaultSessionTTL
	if ttlRaw := strings.TrimSpace(os.Getenv("HYMN_SESSION_TTL_HOURS")); ttlRaw != "" {
		hours, convErr := strconv.Atoi(ttlRaw)
		if convErr != nil || hours <= 0 || hours > 24*365 {
			return Config{}, fmt.Errorf("invalid HYMN_SESSION_TTL_HOURS %q: must be between 1 and 8760", ttlRaw)
		}
		sessionTTL = time.Duration(hours) * time.Hour
	}

	trustedOrigins, err := parseTrustedOrigins(os.Getenv("HYMN_TRUSTED_ORIGINS"))
	if err != nil {
		return Config{}, err
	}

	return Config{
		Domain:                    domain,
		HTTPAddr:                  addr,
		DatabaseURL:               dbURL,
		RegistrationMode:          regMode,
		Version:                   version,
		MasterKey:                 masterKey,
		LiteLLMBaseURL:            liteLLMBaseURL,
		LiteLLMAllowedURLs:        liteLLMAllowedURLs,
		LiteLLMMasterKey:          liteLLMMasterKey,
		CoderAccessURL:            coderAccessURL,
		CoderSessionToken:         coderSessionToken,
		CoderTemplateID:           coderTemplateID,
		CoderTemplateName:         coderTemplateName,
		ForgejoBaseURL:            forgejoBaseURL,
		WorkspaceMaxTotalMemoryMB: maxMemMB,
		SessionTTL:                sessionTTL,
		TrustedOrigins:            trustedOrigins,
	}, nil
}

func parseTrustedOrigins(raw string) ([]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}

	parts := strings.Split(trimmed, ",")
	origins := make([]string, 0, len(parts))
	for _, part := range parts {
		candidate := strings.TrimSpace(part)
		if candidate == "" {
			continue
		}
		parsed, err := url.Parse(candidate)
		if err != nil {
			return nil, fmt.Errorf("invalid HYMN_TRUSTED_ORIGINS entry %q: %w", candidate, err)
		}
		scheme := strings.ToLower(parsed.Scheme)
		if scheme != "http" && scheme != "https" {
			return nil, fmt.Errorf("invalid HYMN_TRUSTED_ORIGINS entry %q: scheme must be http or https", candidate)
		}
		if parsed.Host == "" || parsed.User != nil {
			return nil, fmt.Errorf("invalid HYMN_TRUSTED_ORIGINS entry %q: invalid host or credentials", candidate)
		}
		if (parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
			return nil, fmt.Errorf("invalid HYMN_TRUSTED_ORIGINS entry %q: must be an origin without path, query, or fragment", candidate)
		}
		origins = append(origins, scheme+"://"+strings.ToLower(parsed.Host))
	}

	return origins, nil
}

func parseAllowedGatewayURLs(raw string) ([]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}

	parts := strings.Split(trimmed, ",")
	urls := make([]string, 0, len(parts))
	for _, part := range parts {
		candidate := strings.TrimSpace(part)
		if candidate == "" {
			continue
		}
		clean, err := modelauth.ValidateGatewayURL(candidate)
		if err != nil {
			return nil, fmt.Errorf("invalid HYMN_LITELLM_ALLOWED_URLS entry %q: %w", candidate, err)
		}
		urls = append(urls, clean)
	}
	return urls, nil
}

func validateDomain(domain string) error {
	if strings.ContainsAny(domain, "/:?# \t\r\n") {
		return fmt.Errorf("invalid HYMN_DOMAIN %q: must be a bare host without scheme or path", domain)
	}
	parsed, err := url.Parse("https://" + domain)
	if err != nil || parsed.Host == "" || parsed.Hostname() == "" || parsed.Host != domain {
		return fmt.Errorf("invalid HYMN_DOMAIN %q: must be a valid hostname", domain)
	}
	return nil
}
