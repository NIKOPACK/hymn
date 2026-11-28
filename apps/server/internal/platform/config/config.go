// Package config loads and validates Hymn server runtime configuration.
package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// RegistrationMode defines whether new users can self-register or require an invitation.
type RegistrationMode string

// Registration modes supported by the platform.
const (
	RegistrationInviteOnly RegistrationMode = "invite_only"
	RegistrationOpen       RegistrationMode = "open"
)

const defaultSessionTTL = 7 * 24 * time.Hour

// Config holds runtime settings for the Hymn server.
type Config struct {
	HTTPAddr         string
	DatabaseURL      string
	RegistrationMode RegistrationMode
	Version          string
	LiteLLMBaseURL   string
	LiteLLMMasterKey string
	SessionTTL       time.Duration
	TrustedOrigins   []string
}

// Load reads environment variables and validates runtime configuration.
func Load() (Config, error) {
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

	liteLLMBaseURL, err := validateOptionalHTTPURL("HYMN_LITELLM_BASE_URL", os.Getenv("HYMN_LITELLM_BASE_URL"))
	if err != nil {
		return Config{}, err
	}

	liteLLMMasterKey := strings.TrimSpace(os.Getenv("LITELLM_MASTER_KEY"))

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
		HTTPAddr:         addr,
		DatabaseURL:      dbURL,
		RegistrationMode: regMode,
		Version:          version,
		LiteLLMBaseURL:   liteLLMBaseURL,
		LiteLLMMasterKey: liteLLMMasterKey,
		SessionTTL:       sessionTTL,
		TrustedOrigins:   trustedOrigins,
	}, nil
}

func validateOptionalHTTPURL(name, raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}

	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid %s: %w", name, err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("invalid %s: scheme must be http or https", name)
	}
	if parsed.Host == "" {
		return "", fmt.Errorf("invalid %s: host is required", name)
	}
	if parsed.User != nil {
		return "", fmt.Errorf("invalid %s: embedded credentials are forbidden", name)
	}

	return strings.TrimRight(parsed.String(), "/"), nil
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
