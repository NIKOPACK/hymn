// Package config loads and validates Hymn server runtime configuration.
package config

import (
	"fmt"
	"os"
	"strings"
)

// RegistrationMode defines whether new users can self-register or require an invitation.
type RegistrationMode string

// Registration modes supported by the platform.
const (
	RegistrationInviteOnly RegistrationMode = "invite_only"
	RegistrationOpen       RegistrationMode = "open"
)

// Config holds runtime settings for the Hymn server.
type Config struct {
	HTTPAddr         string
	DatabaseURL      string
	RegistrationMode RegistrationMode
	Version          string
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

	return Config{
		HTTPAddr:         addr,
		DatabaseURL:      dbURL,
		RegistrationMode: regMode,
		Version:          version,
	}, nil
}
