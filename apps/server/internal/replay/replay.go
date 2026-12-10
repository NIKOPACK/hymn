// Package replay validates, clamps, redacts, and summarizes 60-second rrweb/interaction replays
// and constructs zero-secret AI fix context bundles.
package replay

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const (
	// MaxReplayPayloadBytes caps raw and sanitized replay JSON payloads at 512 KiB.
	MaxReplayPayloadBytes = 512 * 1024
	// MaxReplayEvents caps stored replay events to the most recent 500 entries.
	MaxReplayEvents = 500
	// MaxReplayWindowMs caps the trailing replay window at 60 seconds.
	MaxReplayWindowMs = 60000
	// MaxTimelineSummaryBytes caps generated timeline narrative summaries.
	MaxTimelineSummaryBytes = 4000
	// MaxAIFixPromptBytes caps generated zero-secret AI fix prompts.
	MaxAIFixPromptBytes = 8000
	// RedactedMarker replaces redacted secrets and PII fields.
	RedactedMarker = "[REDACTED]"
)

var (
	// ErrInvalidReplay indicates malformed JSON, non-array payload, or missing event timestamp/type.
	ErrInvalidReplay = errors.New("replay: invalid replay payload")
	// ErrReplayTooLarge indicates the replay payload exceeds MaxReplayPayloadBytes.
	ErrReplayTooLarge = errors.New("replay: payload exceeds 512 KiB limit")
)

// Result contains the validated, clamped, and secret-redacted replay payload and metadata.
type Result struct {
	EventsJSON    string
	DurationMs    int32
	EventCount    int32
	RedactedCount int
}

// AIFixPromptInput captures bug, replay, and runtime context used to build a zero-secret AI fix prompt.
type AIFixPromptInput struct {
	BugSeqNumber      int32
	Title             string
	Description       string
	ReproSteps        string
	BranchName        string
	CommitSHA         string
	PreviewURL        string
	Viewport          string
	HarnessType       string
	HasScreenshot     bool
	ReplayDurationMs  int32
	ReplayEventCount  int32
	ReplaySummary     string
	ConsoleErrorsJSON string
	NetworkErrorsJSON string
	Instructions      string
}

var allowedStringEventTypes = map[string]struct{}{
	"snapshot":   {},
	"mutation":   {},
	"click":      {},
	"input":      {},
	"scroll":     {},
	"navigation": {},
	"console":    {},
	"network":    {},
	"viewport":   {},
}

var sensitiveExactKeys = map[string]struct{}{
	"password":             {},
	"passwd":               {},
	"passphrase":           {},
	"secret":               {},
	"token":                {},
	"api_key":              {},
	"apikey":               {},
	"authorization":        {},
	"cookie":               {},
	"set-cookie":           {},
	"set_cookie":           {},
	"x-api-key":            {},
	"x_api_key":            {},
	"x-auth-token":         {},
	"x_auth_token":         {},
	"credential":           {},
	"credentials":          {},
	"private_key":          {},
	"privatekey":           {},
	"ssn":                  {},
	"id_card":              {},
	"idcard":               {},
	"credit_card":          {},
	"creditcard":           {},
	"card_number":          {},
	"cardnumber":           {},
	"cvv":                  {},
	"access_token":         {},
	"accesstoken":          {},
	"refresh_token":        {},
	"refreshtoken":         {},
	"session_id":           {},
	"sessionid":            {},
	"session":              {},
	"auth_token":           {},
	"database_url":         {},
	"x-amz-signature":      {},
	"x-amz-credential":     {},
	"x-amz-security-token": {},
	"otp":                  {},
	"totp":                 {},
	"2fa":                  {},
	"passcode":             {},
	"one_time_code":        {},
	"one-time-code":        {},
	"two_factor_code":      {},
	"verification_code":    {},
	"mfa_code":             {},
}

var sensitiveKeySuffixes = []string{
	"_password",
	"_passwd",
	"_secret",
	"_token",
	"_api_key",
	"_apikey",
	"_credential",
	"_credentials",
	"_private_key",
	"_cookie",
	"_ssn",
	"_cvv",
	"_session_id",
	"_otp",
	"_totp",
	"_2fa",
	"_passcode",
	"-password",
	"-secret",
	"-token",
	"-api-key",
	"-cookie",
	"-otp",
	"-totp",
	"-2fa",
}

var (
	pemBlockPattern     = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`)
	pemTruncatedPattern = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----[^\r\n]*(?:\r?\n[^\r\n]*)*`)
	vendorTokenPatterns = []*regexp.Regexp{
		regexp.MustCompile(`\bhymn_rev_[A-Za-z0-9_-]+`),
		regexp.MustCompile(`\beyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+`),
		regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{8,}`),
		regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{12,}`),
		regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{12,}`),
		regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{12,}`),
		regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{12,}`),
		regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
		regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{16,}`),
		regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{8,}`),
	}
	bearerPattern        = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{6,}`)
	authHeaderPattern    = regexp.MustCompile(`(?i)\b((?:proxy-)?authorization\s*:\s*(?:basic|token|digest|apikey)\s+)[^\s"',;]+`)
	secretHeaderPattern  = regexp.MustCompile(`(?i)\b((?:x-api-key|api-key|x-auth-token|x-access-token|x-secret(?:-key)?|set-cookie|cookie)\s*:\s*)([^\r\n"']+)`)
	dbCredentialURLRegex = regexp.MustCompile(`(?i)\b(postgres|postgresql|mysql|mongodb\+srv|mongodb|redis|rediss)://([^\s"'<>/?#]+)@`)
	urlUserinfoRegex     = regexp.MustCompile(`(?i)\b(https?|wss?|ftp)://([^\s/"'<>?#]+)@`)
	queryPairPattern     = regexp.MustCompile(`([?&#])([\w.+%~-]+)=([^&#\s"']+)`)
	jsonFieldPattern     = regexp.MustCompile(`("(?:[^"\\]|\\.)*"\s*:\s*)("(?:[^"\\]|\\.)*"|-?[0-9]+(?:\.[0-9]+)?)`)
	secretEnvAssignRegex = regexp.MustCompile(`(?i)\b([A-Z0-9_]*(?:SECRET|TOKEN|PASSWORD|PASSWD|API_KEY|APIKEY|PRIVATE_KEY|ACCESS_KEY|AUTH_KEY|SESSION_ID|SESSION|COOKIE|DATABASE_URL|CONNECTION_STRING)[A-Z0-9_]*)\s*=\s*("[^"]*"|'[^']*'|[^\s"';,&]+)`)
)

type parsedEvent struct {
	ts  float64
	obj map[string]any
}

// IsEmptyReplayPayload reports whether raw is empty/whitespace or represents an empty JSON array (e.g. "[]", "[ ]", "[\n]").
func IsEmptyReplayPayload(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "[]" {
		return true
	}
	if len(trimmed) < 2 || trimmed[0] != '[' || trimmed[len(trimmed)-1] != ']' {
		return false
	}
	for i := 1; i < len(trimmed)-1; i++ {
		switch trimmed[i] {
		case ' ', '\t', '\n', '\r':
		default:
			return false
		}
	}
	return true
}

// SanitizeAndValidate strictly validates an input replay JSON array, clamps it to the trailing
// 60-second / 500-event / 512 KiB budget, and recursively redacts PII and secrets.
func SanitizeAndValidate(rawJSON string) (Result, error) {
	trimmed := strings.TrimSpace(rawJSON)
	if trimmed == "" || trimmed == "[]" {
		return Result{
			EventsJSON:    "[]",
			DurationMs:    0,
			EventCount:    0,
			RedactedCount: 0,
		}, nil
	}
	if len(trimmed) > MaxReplayPayloadBytes {
		return Result{}, fmt.Errorf("%w: input is %d bytes", ErrReplayTooLarge, len(trimmed))
	}
	if IsEmptyReplayPayload(trimmed) {
		return Result{
			EventsJSON:    "[]",
			DurationMs:    0,
			EventCount:    0,
			RedactedCount: 0,
		}, nil
	}

	rawArr, err := decodeStrictJSONArray(trimmed)
	if err != nil {
		return Result{}, err
	}
	if len(rawArr) == 0 {
		return Result{
			EventsJSON:    "[]",
			DurationMs:    0,
			EventCount:    0,
			RedactedCount: 0,
		}, nil
	}

	events := make([]parsedEvent, 0, len(rawArr))
	for i, item := range rawArr {
		obj, ok := item.(map[string]any)
		if !ok || obj == nil {
			return Result{}, fmt.Errorf("%w: event[%d] must be a JSON object", ErrInvalidReplay, i)
		}
		ts, tsErr := extractValidTimestamp(obj["timestamp"])
		if tsErr != nil {
			return Result{}, fmt.Errorf("%w: event[%d] %w", ErrInvalidReplay, i, tsErr)
		}
		if typeErr := validateEventType(obj["type"]); typeErr != nil {
			return Result{}, fmt.Errorf("%w: event[%d] %w", ErrInvalidReplay, i, typeErr)
		}
		events = append(events, parsedEvent{ts: ts, obj: obj})
	}

	slices.SortStableFunc(events, func(a, b parsedEvent) int {
		if a.ts < b.ts {
			return -1
		}
		if a.ts > b.ts {
			return 1
		}
		return 0
	})

	maxTs := events[len(events)-1].ts
	windowStart := maxTs - float64(MaxReplayWindowMs)
	kept := make([]parsedEvent, 0, min(len(events), MaxReplayEvents))
	for _, ev := range events {
		if ev.ts >= windowStart {
			kept = append(kept, ev)
		}
	}
	if len(kept) > MaxReplayEvents {
		kept = kept[len(kept)-MaxReplayEvents:]
	}

	redactedCount := 0
	sanitizedObjs := make([]map[string]any, 0, len(kept))
	for _, ev := range kept {
		cleanVal, count := redactValue(ev.obj, false)
		redactedCount += count
		cleanMap, ok := cleanVal.(map[string]any)
		if !ok {
			return Result{}, fmt.Errorf("%w: sanitized event is not an object", ErrInvalidReplay)
		}
		sanitizedObjs = append(sanitizedObjs, cleanMap)
	}

	encoded, err := json.Marshal(sanitizedObjs)
	if err != nil {
		return Result{}, fmt.Errorf("%w: marshal sanitized replay: %w", ErrInvalidReplay, err)
	}

	// If redaction markers expanded the payload slightly over budget, trim oldest events until it fits.
	for len(encoded) > MaxReplayPayloadBytes && len(sanitizedObjs) > 1 {
		sanitizedObjs = sanitizedObjs[1:]
		kept = kept[1:]
		encoded, err = json.Marshal(sanitizedObjs)
		if err != nil {
			return Result{}, fmt.Errorf("%w: marshal trimmed replay: %w", ErrInvalidReplay, err)
		}
	}
	if len(encoded) > MaxReplayPayloadBytes {
		return Result{}, fmt.Errorf("%w: single sanitized event exceeds %d bytes", ErrReplayTooLarge, MaxReplayPayloadBytes)
	}

	var durationMs int32
	if len(kept) >= 2 {
		diff := kept[len(kept)-1].ts - kept[0].ts
		if diff < 0 {
			diff = 0
		}
		if diff > float64(MaxReplayWindowMs) {
			diff = float64(MaxReplayWindowMs)
		}
		durationMs = int32(math.Round(diff))
	}

	return Result{
		EventsJSON:    string(encoded),
		DurationMs:    durationMs,
		EventCount:    int32(len(sanitizedObjs)),
		RedactedCount: redactedCount,
	}, nil
}

// ScrubLogText scrubs PEM keys, vendor API tokens, Bearer headers, DB credential URLs,
// URL userinfo, sensitive query parameters, and KEY=VALUE secrets from plain text.
func ScrubLogText(s string) string {
	scrubbed, _ := scrubTextWithCount(s)
	return scrubbed
}

func isSensitiveQueryKey(name string) bool {
	switch strings.ToLower(name) {
	case "key", "auth", "code":
		return true
	}
	return isSensitiveKey(name)
}

// ScrubURL removes credential parameters while preserving the rest of a captured preview link.
func ScrubURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	u.User = nil
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		u.RawQuery = ""
	} else {
		for key, values := range query {
			if isSensitiveQueryKey(key) {
				query.Del(key)
				continue
			}
			for i, value := range values {
				values[i] = ScrubLogText(value)
			}
		}
		u.RawQuery = query.Encode()
	}
	// A fragment may contain either a client route or an OAuth response.
	u.Fragment = strings.TrimPrefix(ScrubLogText("#"+u.Fragment), "#")
	return ScrubLogText(u.String())
}

// ScrubJSONAnySecrets scrubs secrets inside any valid JSON string (object, array, or scalar)
// while preserving JSON structure. If input is empty or invalid JSON, it returns scrubbed text or "{}".
func ScrubJSONAnySecrets(rawJSON string) string {
	trimmed := strings.TrimSpace(rawJSON)
	if trimmed == "" || trimmed == "{}" || trimmed == "[]" {
		return trimmed
	}
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.UseNumber()
	var val any
	if err := dec.Decode(&val); err != nil {
		return "{}"
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return "{}"
	}
	cleaned, _ := redactValue(val, false)
	encoded, err := json.Marshal(cleaned)
	if err != nil {
		return "{}"
	}
	return string(encoded)
}

// ScrubJSONArraySecrets scrubs secrets inside an already-valid or candidate JSON array string
// while guaranteeing valid JSON array output.
func ScrubJSONArraySecrets(rawJSON string) (string, error) {
	trimmed := strings.TrimSpace(rawJSON)
	if trimmed == "" || trimmed == "[]" {
		return "[]", nil
	}
	arr, err := decodeStrictJSONArray(trimmed)
	if err != nil {
		return "", err
	}
	cleaned := make([]any, 0, len(arr))
	for _, item := range arr {
		v, _ := redactValue(item, false)
		cleaned = append(cleaned, v)
	}
	encoded, err := json.Marshal(cleaned)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidReplay, err)
	}
	return string(encoded), nil
}

// BuildTimelineSummary builds a concise, deterministic chronological narrative from sanitized replay events.
func BuildTimelineSummary(sanitizedJSON string, maxSteps int) string {
	trimmed := strings.TrimSpace(sanitizedJSON)
	if trimmed == "" || trimmed == "[]" {
		return ""
	}
	if maxSteps <= 0 {
		maxSteps = 25
	}
	arr, err := decodeStrictJSONArray(trimmed)
	if err != nil || len(arr) == 0 {
		return ""
	}

	type stepItem struct {
		ts        float64
		kind      string
		detail    string
		important bool
	}

	steps := make([]stepItem, 0, len(arr))
	for _, raw := range arr {
		obj, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		ts, tsErr := extractValidTimestamp(obj["timestamp"])
		if tsErr != nil {
			continue
		}
		kind, detail, important := describeEvent(obj)
		steps = append(steps, stepItem{
			ts:        ts,
			kind:      kind,
			detail:    detail,
			important: important,
		})
	}
	if len(steps) == 0 {
		return ""
	}

	selected := make([]stepItem, 0, min(len(steps), maxSteps))
	if len(steps) <= maxSteps {
		selected = steps
	} else {
		picked := make([]bool, len(steps))
		count := 0
		// Always keep first and last events plus high-signal events (console/network/click/navigation).
		picked[0] = true
		count++
		if len(steps) > 1 {
			picked[len(steps)-1] = true
			count++
		}
		for i := 1; i < len(steps)-1 && count < maxSteps; i++ {
			if steps[i].important {
				picked[i] = true
				count++
			}
		}
		// Fill remaining budget evenly across chronological indices.
		if count < maxSteps {
			stride := max(1, len(steps)/maxSteps)
			for i := 0; i < len(steps) && count < maxSteps; i += stride {
				if !picked[i] {
					picked[i] = true
					count++
				}
			}
		}
		for i, take := range picked {
			if take {
				selected = append(selected, steps[i])
			}
		}
	}

	baseTs := steps[0].ts
	var b strings.Builder
	for _, st := range selected {
		offsetSec := (st.ts - baseTs) / 1000.0
		if offsetSec < 0 {
			offsetSec = 0
		}
		line := fmt.Sprintf("[+%.1fs] %s", offsetSec, st.kind)
		if st.detail != "" {
			line += " " + st.detail
		}
		line = ScrubLogText(line)
		if b.Len() > 0 {
			if b.Len()+1+len(line) > MaxTimelineSummaryBytes {
				break
			}
			b.WriteByte('\n')
		} else if len(line) > MaxTimelineSummaryBytes {
			return truncateUTF8(line, MaxTimelineSummaryBytes)
		}
		b.WriteString(line)
	}
	return b.String()
}

// BuildAIFixPrompt builds a structured, secret-scrubbed context bundle for Claude Code, Codex, or T3 Code.
func BuildAIFixPrompt(in AIFixPromptInput) string {
	var b strings.Builder
	harnessLabel := strings.TrimSpace(in.HarnessType)
	if harnessLabel == "" {
		harnessLabel = "claude_code"
	}

	fmt.Fprintf(&b, "# Bug Fix Context (#%d)\n", in.BugSeqNumber)
	fmt.Fprintf(&b, "Title: %s\n", ScrubLogText(strings.TrimSpace(in.Title)))
	fmt.Fprintf(&b, "Target Harness: %s\n", harnessLabel)
	if branch := strings.TrimSpace(in.BranchName); branch != "" {
		fmt.Fprintf(&b, "Branch: %s\n", branch)
	}
	if sha := strings.TrimSpace(in.CommitSHA); sha != "" {
		fmt.Fprintf(&b, "Commit: %s\n", sha)
	}
	if previewURL := strings.TrimSpace(in.PreviewURL); previewURL != "" {
		fmt.Fprintf(&b, "Preview URL: %s\n", ScrubURL(previewURL))
	}
	if vp := strings.TrimSpace(in.Viewport); vp != "" {
		fmt.Fprintf(&b, "Viewport: %s\n", vp)
	}
	fmt.Fprintf(&b, "Screenshot Attached: %t\n", in.HasScreenshot)

	if desc := strings.TrimSpace(in.Description); desc != "" {
		fmt.Fprintf(&b, "\n## Description\n%s\n", truncateUTF8(ScrubLogText(desc), 1200))
	}
	if repro := strings.TrimSpace(in.ReproSteps); repro != "" {
		fmt.Fprintf(&b, "\n## Repro Steps\n%s\n", truncateUTF8(ScrubLogText(repro), 1200))
	}

	if in.ReplayEventCount > 0 || strings.TrimSpace(in.ReplaySummary) != "" {
		fmt.Fprintf(&b, "\n## 60s Replay (%d events over %.1fs)\n", in.ReplayEventCount, float64(in.ReplayDurationMs)/1000.0)
		if summary := strings.TrimSpace(in.ReplaySummary); summary != "" {
			b.WriteString(truncateUTF8(ScrubLogText(summary), 2200))
			b.WriteByte('\n')
		}
	}

	if ce := summarizeErrorArray(in.ConsoleErrorsJSON, "console", 8); ce != "" {
		fmt.Fprintf(&b, "\n## Console Errors\n%s\n", ce)
	}
	if ne := summarizeErrorArray(in.NetworkErrorsJSON, "network", 8); ne != "" {
		fmt.Fprintf(&b, "\n## Network Errors\n%s\n", ne)
	}
	if inst := strings.TrimSpace(in.Instructions); inst != "" {
		fmt.Fprintf(&b, "\n## Developer Instructions\n%s\n", truncateUTF8(ScrubLogText(inst), 1000))
	}

	return truncateUTF8(strings.TrimSpace(b.String()), MaxAIFixPromptBytes)
}

func decodeStrictJSONArray(raw string) ([]any, error) {
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()

	var arr []any
	if err := dec.Decode(&arr); err != nil {
		return nil, fmt.Errorf("%w: malformed JSON array", ErrInvalidReplay)
	}
	if arr == nil {
		return nil, fmt.Errorf("%w: must be a JSON array", ErrInvalidReplay)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("%w: trailing tokens after JSON array", ErrInvalidReplay)
	}
	return arr, nil
}

func extractValidTimestamp(v any) (float64, error) {
	if v == nil {
		return 0, errors.New("missing timestamp")
	}
	switch n := v.(type) {
	case json.Number:
		f, err := strconv.ParseFloat(n.String(), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
			return 0, errors.New("timestamp must be a finite non-negative number")
		}
		return f, nil
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
			return 0, errors.New("timestamp must be a finite non-negative number")
		}
		return n, nil
	default:
		return 0, errors.New("timestamp must be a number")
	}
}

func validateEventType(v any) error {
	if v == nil {
		return errors.New("missing type")
	}
	switch t := v.(type) {
	case json.Number:
		s := t.String()
		i, err := strconv.ParseInt(s, 10, 64)
		if err != nil || i < 0 || i > 6 {
			return errors.New("numeric event type must be an integer between 0 and 6")
		}
		return nil
	case float64:
		if math.IsNaN(t) || math.IsInf(t, 0) || t != math.Trunc(t) || t < 0 || t > 6 {
			return errors.New("numeric event type must be an integer between 0 and 6")
		}
		return nil
	case string:
		if _, ok := allowedStringEventTypes[t]; !ok {
			return fmt.Errorf("unsupported event type %q", t)
		}
		return nil
	default:
		return errors.New("event type must be an integer (0..6) or allowed string kind")
	}
}

var sensitiveTokenRoots = map[string]struct{}{
	"password":    {},
	"passwd":      {},
	"passphrase":  {},
	"passcode":    {},
	"secret":      {},
	"token":       {},
	"apikey":      {},
	"credential":  {},
	"credentials": {},
	"ssn":         {},
	"cvv":         {},
	"otp":         {},
	"totp":        {},
	"2fa":         {},
}

var sensitiveTokenSuffixRoots = map[string]struct{}{
	"cookie":        {},
	"authorization": {},
}

var sensitiveTokenPairs = map[string]struct{}{
	"api_key":           {},
	"private_key":       {},
	"secret_key":        {},
	"access_key":        {},
	"auth_key":          {},
	"encryption_key":    {},
	"signing_key":       {},
	"session_id":        {},
	"credit_card":       {},
	"card_number":       {},
	"id_card":           {},
	"database_url":      {},
	"connection_string": {},
	"verification_code": {},
	"mfa_code":          {},
	"factor_code":       {},
	"time_code":         {},
}

func splitKeyTokens(k string) []string {
	runes := []rune(strings.TrimSpace(k))
	if len(runes) == 0 {
		return nil
	}
	tokens := make([]string, 0, 4)
	var curr []rune
	flush := func() {
		if len(curr) > 0 {
			tokens = append(tokens, strings.ToLower(string(curr)))
			curr = curr[:0]
		}
	}
	for i, r := range runes {
		switch r {
		case '_', '-', '.', '/', ' ', '\t', ':':
			flush()
			continue
		}
		if len(curr) > 0 && unicode.IsUpper(r) {
			prev := curr[len(curr)-1]
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
				flush()
			}
		}
		curr = append(curr, r)
	}
	flush()
	return tokens
}

func isSensitiveKey(k string) bool {
	lower := strings.ToLower(strings.TrimSpace(k))
	if lower == "" {
		return false
	}
	if _, ok := sensitiveExactKeys[lower]; ok {
		return true
	}
	for _, suf := range sensitiveKeySuffixes {
		if strings.HasSuffix(lower, suf) {
			return true
		}
	}
	tokens := splitKeyTokens(k)
	if len(tokens) == 0 {
		return false
	}
	if _, ok := sensitiveExactKeys[strings.Join(tokens, "_")]; ok {
		return true
	}
	for _, tok := range tokens {
		if _, ok := sensitiveTokenRoots[tok]; ok {
			return true
		}
	}
	last := tokens[len(tokens)-1]
	if _, ok := sensitiveTokenSuffixRoots[last]; ok {
		return true
	}
	for i := 0; i+1 < len(tokens); i++ {
		if _, ok := sensitiveTokenPairs[tokens[i]+"_"+tokens[i+1]]; ok {
			return true
		}
	}
	return false
}

func isPrivateAutocomplete(ac string) bool {
	return strings.Contains(ac, "cc-") ||
		strings.Contains(ac, "current-password") ||
		strings.Contains(ac, "new-password") ||
		strings.Contains(ac, "one-time-code")
}

func isPrivateAttrPresent(v any) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return true
}

func isPrivateInputObject(m map[string]any) bool {
	for rawKey, v := range m {
		switch strings.ToLower(strings.TrimSpace(rawKey)) {
		case "inputtype", "type":
			if strLower(v) == "password" {
				return true
			}
		case "isprivate", "private":
			if b, ok := v.(bool); ok && b {
				return true
			}
		case "data-hymn-private":
			if isPrivateAttrPresent(v) {
				return true
			}
		case "autocomplete":
			if isPrivateAutocomplete(strLower(v)) {
				return true
			}
		case "attributes":
			if attrs, ok := v.(map[string]any); ok && attrs != nil {
				for attrKey, attrVal := range attrs {
					switch strings.ToLower(strings.TrimSpace(attrKey)) {
					case "type", "inputtype":
						if strLower(attrVal) == "password" {
							return true
						}
					case "data-hymn-private":
						if isPrivateAttrPresent(attrVal) {
							return true
						}
					case "autocomplete":
						if isPrivateAutocomplete(strLower(attrVal)) {
							return true
						}
					}
				}
			}
		}
	}
	return false
}

func strLower(v any) string {
	s, ok := v.(string)
	if !ok {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(s))
}

func shouldPropagateMask(k string) bool {
	switch strings.ToLower(strings.TrimSpace(k)) {
	case "data", "payload", "attributes", "node", "childnodes", "children", "adds", "texts":
		return true
	default:
		return false
	}
}

func hasSensitiveKVHeader(m map[string]any) bool {
	hasValue := false
	hasSensitiveName := false
	for k, v := range m {
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "value":
			hasValue = true
		case "name", "key", "header":
			if s, ok := v.(string); ok && isSensitiveKey(s) {
				hasSensitiveName = true
			}
		}
	}
	return hasValue && hasSensitiveName
}

func redactValue(v any, forceMaskTextFields bool) (any, int) {
	switch val := v.(type) {
	case map[string]any:
		privateHere := forceMaskTextFields || isPrivateInputObject(val)
		sensitiveKV := hasSensitiveKVHeader(val)
		out := make(map[string]any, len(val))
		redacted := 0
		for k, child := range val {
			if isSensitiveKey(k) {
				if child != RedactedMarker {
					redacted++
				}
				out[k] = RedactedMarker
				continue
			}
			if (privateHere && isInputValueField(k)) || (sensitiveKV && strings.ToLower(strings.TrimSpace(k)) == "value") {
				if child != RedactedMarker {
					redacted++
				}
				out[k] = RedactedMarker
				continue
			}
			cleanChild, childRedacted := redactValue(child, privateHere && shouldPropagateMask(k))
			redacted += childRedacted
			out[k] = cleanChild
		}
		return out, redacted
	case []any:
		if len(val) == 2 {
			if k, ok0 := val[0].(string); ok0 && isSensitiveKey(k) {
				cleanK, kRedacted := scrubTextWithCount(k)
				redacted := kRedacted
				if vStr, ok1 := val[1].(string); !ok1 || vStr != RedactedMarker {
					redacted++
				}
				return []any{cleanK, RedactedMarker}, redacted
			}
		}
		out := make([]any, 0, len(val))
		redacted := 0
		for _, item := range val {
			cleanItem, itemRedacted := redactValue(item, forceMaskTextFields)
			redacted += itemRedacted
			out = append(out, cleanItem)
		}
		return out, redacted
	case string:
		scrubbed, count := scrubTextWithCount(val)
		return scrubbed, count
	default:
		return val, 0
	}
}

func isInputValueField(k string) bool {
	switch strings.ToLower(strings.TrimSpace(k)) {
	case "value", "text", "textcontent":
		return true
	default:
		return false
	}
}

func scrubTextWithCount(s string) (string, int) {
	if s == "" {
		return "", 0
	}
	out := s
	count := 0
	// A console message can itself be a serialized JSON object. Keep numbers lossless.
	trimmed := strings.TrimSpace(s)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		if json.Valid([]byte(trimmed)) {
			decoder := json.NewDecoder(strings.NewReader(trimmed))
			decoder.UseNumber()
			var value any
			if decoder.Decode(&value) == nil {
				clean, n := redactValue(value, false)
				if n > 0 {
					encoded, _ := json.Marshal(clean)
					return string(encoded), n
				}
			}
		}
	}

	apply := func(re *regexp.Regexp, repl string) {
		next := re.ReplaceAllString(out, repl)
		if next != out {
			count++
			out = next
		}
	}

	apply(pemBlockPattern, RedactedMarker)
	apply(pemTruncatedPattern, RedactedMarker)
	for _, pat := range vendorTokenPatterns {
		apply(pat, RedactedMarker)
	}
	apply(bearerPattern, "Bearer "+RedactedMarker)
	apply(authHeaderPattern, "${1}"+RedactedMarker)
	apply(secretHeaderPattern, "${1}"+RedactedMarker)
	apply(dbCredentialURLRegex, "$1://"+RedactedMarker+"@")
	apply(urlUserinfoRegex, "$1://"+RedactedMarker+"@")
	out = queryPairPattern.ReplaceAllStringFunc(out, func(pair string) string {
		name, _, _ := strings.Cut(pair[1:], "=")
		decoded, err := url.QueryUnescape(name)
		if err == nil && isSensitiveQueryKey(decoded) && !strings.HasSuffix(pair, "="+RedactedMarker) {
			count++
			return pair[:1] + name + "=" + RedactedMarker
		}
		return pair
	})
	out = jsonFieldPattern.ReplaceAllStringFunc(out, func(field string) string {
		m := jsonFieldPattern.FindStringSubmatch(field)
		var key string
		if json.Unmarshal([]byte(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(m[1]), ":"))), &key) == nil && isSensitiveKey(key) && m[2] != "\""+RedactedMarker+"\"" {
			count++
			return m[1] + "\"" + RedactedMarker + "\""
		}
		return field
	})
	apply(secretEnvAssignRegex, "${1}="+RedactedMarker)

	return out, count
}

func describeEvent(obj map[string]any) (string, string, bool) {
	kind := fmt.Sprintf("%v", obj["type"])
	switch kind {
	case "3":
		kind = "incremental"
	case "2":
		kind = "snapshot"
	case "4":
		kind = "meta"
	}

	dataMap, _ := obj["data"].(map[string]any)
	pickStr := func(keys ...string) string {
		for _, k := range keys {
			if s, ok := obj[k].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
			if dataMap != nil {
				if s, ok := dataMap[k].(string); ok && strings.TrimSpace(s) != "" {
					return strings.TrimSpace(s)
				}
			}
		}
		return ""
	}
	pickNum := func(keys ...string) string {
		for _, k := range keys {
			if obj[k] != nil {
				return fmt.Sprintf("%v", obj[k])
			}
			if dataMap != nil && dataMap[k] != nil {
				return fmt.Sprintf("%v", dataMap[k])
			}
		}
		return ""
	}

	switch kind {
	case "snapshot", "meta":
		u := pickStr("url", "href", "path")
		vp := pickStr("viewport")
		if u != "" && vp != "" {
			return kind, u + " (" + vp + ")", true
		}
		return kind, u, true
	case "click":
		target := pickStr("target", "selector", "label", "tag")
		x := pickNum("x")
		y := pickNum("y")
		if x != "" && y != "" {
			if target != "" {
				return "click", fmt.Sprintf("%s @(%s,%s)", target, x, y), true
			}
			return "click", fmt.Sprintf("@(%s,%s)", x, y), true
		}
		return "click", target, true
	case "input":
		target := pickStr("target", "selector", "name")
		val := pickStr("value", "text")
		if target != "" && val != "" {
			return "input", target + "=" + truncateUTF8(val, 60), false
		}
		return "input", target, false
	case "navigation":
		u := pickStr("url", "to", "path", "href")
		return "navigation", u, true
	case "console":
		level := pickStr("level")
		msg := pickStr("message", "text")
		detail := strings.TrimSpace(level + ": " + truncateUTF8(msg, 140))
		detail = strings.TrimPrefix(detail, ": ")
		return "console", detail, true
	case "network":
		method := strings.ToUpper(pickStr("method"))
		u := pickStr("url", "path")
		status := pickNum("status")
		var parts []string
		if method != "" {
			parts = append(parts, method)
		}
		if u != "" {
			parts = append(parts, u)
		}
		detail := strings.Join(parts, " ")
		if status != "" {
			if detail != "" {
				detail += " -> " + status
			} else {
				detail = "status " + status
			}
		}
		return "network", detail, true
	case "scroll":
		return "scroll", pickStr("target", "path"), false
	default:
		msg := pickStr("target", "url", "message", "path")
		return kind, truncateUTF8(msg, 120), false
	}
}

func summarizeErrorArray(rawJSON, kind string, limit int) string {
	trimmed := strings.TrimSpace(rawJSON)
	if trimmed == "" || trimmed == "[]" {
		return ""
	}
	arr, err := decodeStrictJSONArray(trimmed)
	if err != nil || len(arr) == 0 {
		return ""
	}
	if limit <= 0 || limit > len(arr) {
		limit = len(arr)
	}
	var b strings.Builder
	for i := range limit {
		item, ok := arr[i].(map[string]any)
		if !ok {
			fmt.Fprintf(&b, "- %s\n", ScrubLogText(fmt.Sprintf("%v", arr[i])))
			continue
		}
		if kind == "network" {
			status := fmt.Sprintf("%v", item["status"])
			urlStr, _ := item["url"].(string)
			errStr, _ := item["error"].(string)
			line := fmt.Sprintf("- HTTP %s %s", status, ScrubLogText(urlStr))
			if errStr != "" {
				line += " (" + ScrubLogText(errStr) + ")"
			}
			b.WriteString(strings.TrimSpace(line))
			b.WriteByte('\n')
		} else {
			msg, _ := item["message"].(string)
			if msg == "" {
				raw, _ := json.Marshal(item)
				msg = string(raw)
			}
			fmt.Fprintf(&b, "- %s\n", truncateUTF8(ScrubLogText(msg), 240))
		}
	}
	return strings.TrimSpace(b.String())
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	if maxBytes <= 3 {
		return s[:maxBytes]
	}
	cut := maxBytes - 3
	for cut > 0 && (s[cut]&0xC0) == 0x80 {
		cut--
	}
	return s[:cut] + "..."
}
