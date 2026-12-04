package workspace

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// MaxSnapshotSizeBytes enforces the 2 GB maximum workspace snapshot budget.
const MaxSnapshotSizeBytes int64 = 2 * 1024 * 1024 * 1024

var (
	// ErrSnapshotTooLarge indicates the workspace snapshot exceeds MaxSnapshotSizeBytes.
	ErrSnapshotTooLarge = errors.New("workspace: snapshot exceeds 2 GB size limit")
	// ErrInvalidSnapshotPayload indicates malformed snapshot metadata or T3 state JSON.
	ErrInvalidSnapshotPayload = errors.New("workspace: invalid snapshot payload")
)

// SanitizeSnapshotInput captures raw workspace snapshot artifacts before zero-secret sanitization.
type SanitizeSnapshotInput struct {
	DirtyDiffSummary string
	UntrackedFiles   []string
	CachePaths       []string
	T3StateJSON      []byte
	SizeBytes        int64
}

// SanitizedSnapshotPayload holds the scrubbed, zero-secret snapshot payload and stripped audit paths.
type SanitizedSnapshotPayload struct {
	DirtyDiffSummary     string
	UntrackedFiles       []string
	CachePaths           []string
	SanitizedT3StateJSON []byte
	StrippedSecretPaths  []string
	SizeBytes            int64
}

var (
	secretEnvExactNames = map[string]struct{}{
		"DATABASE_URL":        {},
		"HYMN_DATABASE_URL":   {},
		"HYMN_MASTER_KEY":     {},
		"LITELLM_MASTER_KEY":  {},
		"LITELLM_VIRTUAL_KEY": {},
		"ANTHROPIC_API_KEY":   {},
		"OPENAI_API_KEY":      {},
		"CODER_SESSION_TOKEN": {},
		"PRIVATE_KEY":         {},
		"SSH_PRIVATE_KEY":     {},
		"AUTHORIZATION":       {},
		"POSTGRES_PASSWORD":   {},
		"COOKIE":              {},
		"SET_COOKIE":          {},
	}

	secretEnvSuffixes = []string{
		"_KEY",
		"_SECRET",
		"_TOKEN",
		"_PASSWORD",
		"_CREDENTIAL",
		"_CREDENTIALS",
		"_PRIVATE_KEY",
	}

	secretJSONKeyExact = map[string]struct{}{
		"apikey":               {},
		"api_key":              {},
		"accesstoken":          {},
		"access_token":         {},
		"refreshtoken":         {},
		"refresh_token":        {},
		"sessiontoken":         {},
		"session_token":        {},
		"oauthtoken":           {},
		"oauth_token":          {},
		"password":             {},
		"secret":               {},
		"secretenv":            {},
		"secret_env":           {},
		"privatekey":           {},
		"private_key":          {},
		"sshprivatekey":        {},
		"ssh_private_key":      {},
		"authorization":        {},
		"credentials":          {},
		"credential":           {},
		"cookie":               {},
		"cookies":              {},
		"isowner":              {},
		"is_owner":             {},
		"role":                 {},
		"roles":                {},
		"acl":                  {},
		"aclentries":           {},
		"acl_entries":          {},
		"authorizedresources":  {},
		"authorized_resources": {},
		"permissions":          {},
		"effectivepermissions": {},
	}

	forbiddenPathPrefixes = []string{
		"~/.claude",
		"~/.codex",
		"~/.ssh",
	}

	forbiddenPathSegments = []string{
		".claude",
		".codex",
		".ssh",
	}

	forbiddenFileNames = map[string]struct{}{
		".env":       {},
		".env.local": {},
		".netrc":     {},
		"id_rsa":     {},
		"id_ed25519": {},
		"id_ecdsa":   {},
		"id_dsa":     {},
		".npmrc":     {},
		".pypirc":    {},
		"auth.json":  {},
	}

	diffKVPattern = regexp.MustCompile(`(?i)\b([A-Z0-9_]{2,64})(["']?\s*[:=]\s*)(?:(?:Bearer|Basic|Token|Digest)\s+(?:'[^']*'|"[^"]*"|[^\s'",;]+)|'[^']*'|"[^"]*"|[^\s'",;]+)`)
	bearerPattern = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{6,}`)
)

// SanitizeSnapshotPayload strips all secret env keys, credential files, and privilege metadata from snapshot inputs.
func SanitizeSnapshotPayload(in SanitizeSnapshotInput) (SanitizedSnapshotPayload, error) {
	if in.SizeBytes < 0 {
		return SanitizedSnapshotPayload{}, fmt.Errorf("%w: sizeBytes cannot be negative", ErrInvalidSnapshotPayload)
	}
	if in.SizeBytes > MaxSnapshotSizeBytes {
		return SanitizedSnapshotPayload{}, fmt.Errorf("%w: %d > %d", ErrSnapshotTooLarge, in.SizeBytes, MaxSnapshotSizeBytes)
	}

	strippedSet := make(map[string]struct{})
	recordStripped := func(item string) {
		trimmed := strings.TrimSpace(item)
		if trimmed != "" {
			strippedSet[trimmed] = struct{}{}
		}
	}

	cleanUntracked := sanitizePathList(in.UntrackedFiles, recordStripped)
	cleanCachePaths := sanitizePathList(in.CachePaths, recordStripped)
	cleanDiff := sanitizeDiffSummary(in.DirtyDiffSummary, recordStripped)

	rawState := bytes.TrimSpace(in.T3StateJSON)
	if len(rawState) == 0 {
		rawState = []byte("{}")
	}
	var parsedState any
	if err := json.Unmarshal(rawState, &parsedState); err != nil {
		return SanitizedSnapshotPayload{}, fmt.Errorf("%w: invalid t3State JSON", ErrInvalidSnapshotPayload)
	}
	cleanedState := sanitizeJSONValue(parsedState, "", recordStripped)
	if cleanedState == nil {
		cleanedState = map[string]any{}
	}
	encodedState, err := json.Marshal(cleanedState)
	if err != nil {
		return SanitizedSnapshotPayload{}, fmt.Errorf("%w: marshal sanitized t3State", ErrInvalidSnapshotPayload)
	}

	strippedPaths := make([]string, 0, len(strippedSet))
	for k := range strippedSet {
		strippedPaths = append(strippedPaths, k)
	}
	slices.Sort(strippedPaths)

	return SanitizedSnapshotPayload{
		DirtyDiffSummary:     cleanDiff,
		UntrackedFiles:       cleanUntracked,
		CachePaths:           cleanCachePaths,
		SanitizedT3StateJSON: encodedState,
		StrippedSecretPaths:  strippedPaths,
		SizeBytes:            in.SizeBytes,
	}, nil
}

func sanitizePathList(paths []string, record func(string)) []string {
	out := make([]string, 0, len(paths))
	for _, raw := range paths {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if isForbiddenCredentialPath(trimmed) {
			record(trimmed)
			continue
		}
		out = append(out, trimmed)
	}
	return out
}

func isForbiddenCredentialPath(raw string) bool {
	normalized := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	if normalized == "" {
		return false
	}
	lower := strings.ToLower(normalized)
	for _, prefix := range forbiddenPathPrefixes {
		if lower == prefix || strings.HasPrefix(lower, prefix+"/") {
			return true
		}
	}

	clean := strings.TrimPrefix(lower, "./")
	parts := strings.Split(clean, "/")
	for _, part := range parts {
		for _, seg := range forbiddenPathSegments {
			if part == seg {
				return true
			}
		}
	}

	base := strings.ToLower(path.Base(clean))
	if _, ok := forbiddenFileNames[base]; ok {
		return true
	}
	if strings.HasPrefix(base, ".env.") {
		return true
	}
	if strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".p12") || strings.HasSuffix(base, ".pfx") {
		return true
	}
	return false
}

func isSecretEnvKey(key string) bool {
	upper := strings.ToUpper(strings.TrimSpace(key))
	if upper == "" {
		return false
	}
	if _, ok := secretEnvExactNames[upper]; ok {
		return true
	}
	for _, suffix := range secretEnvSuffixes {
		if strings.HasSuffix(upper, suffix) {
			return true
		}
	}
	compact := strings.ToLower(strings.TrimSpace(key))
	if _, ok := secretJSONKeyExact[compact]; ok {
		return true
	}
	return false
}

func sanitizeJSONValue(val any, jsonPath string, record func(string)) any {
	switch typed := val.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for k, v := range typed {
			nextPath := k
			if jsonPath != "" {
				nextPath = jsonPath + "." + k
			}
			if isSecretEnvKey(k) {
				record("t3State." + nextPath)
				continue
			}
			cleaned := sanitizeJSONValue(v, nextPath, record)
			if cleaned != nil {
				out[k] = cleaned
			}
		}
		return out
	case []any:
		out := make([]any, 0, len(typed))
		for idx, item := range typed {
			nextPath := fmt.Sprintf("%s[%d]", jsonPath, idx)
			if s, ok := item.(string); ok {
				if containsForbiddenPathToken(s, record) {
					continue
				}
				if containsSecretAssignment(s) {
					record("t3State." + nextPath)
					continue
				}
			}
			cleaned := sanitizeJSONValue(item, nextPath, record)
			if cleaned != nil {
				out = append(out, cleaned)
			}
		}
		return out
	case string:
		if isForbiddenCredentialPath(typed) {
			record(typed)
			return nil
		}
		if containsForbiddenPathToken(typed, record) {
			return "[REDACTED CREDENTIAL PATH]"
		}
		if containsPEMKey(typed) {
			record("t3State." + jsonPath)
			return "[REDACTED_PRIVATE_KEY]"
		}
		return redactSecretAssignments(typed, "t3State", jsonPath, record)
	default:
		return val
	}
}

func sanitizeDiffSummary(summary string, record func(string)) string {
	if strings.TrimSpace(summary) == "" {
		return ""
	}
	lines := strings.Split(summary, "\n")
	out := make([]string, 0, len(lines))
	inPrivateKey := false
	for _, line := range lines {
		upperLine := strings.ToUpper(line)
		if strings.Contains(upperLine, "-----BEGIN") && strings.Contains(upperLine, "PRIVATE KEY-----") {
			inPrivateKey = true
			record("diff:PRIVATE_KEY_BLOCK")
			out = append(out, "[REDACTED PRIVATE KEY BLOCK]")
			continue
		}
		if inPrivateKey {
			if strings.Contains(upperLine, "-----END") && strings.Contains(upperLine, "PRIVATE KEY-----") {
				inPrivateKey = false
			}
			continue
		}
		if containsForbiddenPathToken(line, record) {
			out = append(out, "[REDACTED CREDENTIAL PATH]")
			continue
		}
		out = append(out, redactSecretAssignments(line, "diff", "", record))
	}
	return strings.Join(out, "\n")
}

func containsForbiddenPathToken(text string, record func(string)) bool {
	if isForbiddenCredentialPath(text) {
		record(strings.TrimSpace(text))
		return true
	}
	tokens := strings.FieldsFunc(text, func(r rune) bool {
		return unicode.IsSpace(r) ||
			r == '"' || r == '\'' || r == '`' ||
			r == '(' || r == ')' || r == '[' || r == ']' ||
			r == '{' || r == '}' || r == '<' || r == '>' ||
			r == ',' || r == ';'
	})
	for _, tok := range tokens {
		cleaned := strings.TrimRight(tok, ":")
		if isForbiddenCredentialPath(cleaned) {
			record(cleaned)
			return true
		}
	}
	return false
}

func containsPEMKey(s string) bool {
	upper := strings.ToUpper(s)
	return strings.Contains(upper, "-----BEGIN") && strings.Contains(upper, "PRIVATE KEY-----")
}

func containsSecretAssignment(s string) bool {
	matches := diffKVPattern.FindAllStringSubmatch(s, -1)
	for _, m := range matches {
		if len(m) >= 2 && isSecretEnvKey(m[1]) {
			return true
		}
	}
	return bearerPattern.MatchString(s) || containsPEMKey(s)
}

func redactSecretAssignments(text, scope, jsonPath string, record func(string)) string {
	redacted := diffKVPattern.ReplaceAllStringFunc(text, func(match string) string {
		sub := diffKVPattern.FindStringSubmatch(match)
		if len(sub) < 3 {
			return match
		}
		key := sub[1]
		if !isSecretEnvKey(key) {
			return match
		}
		upperKey := strings.ToUpper(key)
		if jsonPath != "" {
			record(scope + "." + jsonPath + "." + upperKey)
		} else {
			record(scope + ":" + upperKey)
		}
		return key + sub[2] + "[REDACTED]"
	})
	return bearerPattern.ReplaceAllStringFunc(redacted, func(_ string) string {
		if jsonPath != "" {
			record(scope + "." + jsonPath + ".BEARER_TOKEN")
		} else {
			record(scope + ":BEARER_TOKEN")
		}
		return "Bearer [REDACTED]"
	})
}
