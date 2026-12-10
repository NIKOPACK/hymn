// Package skillshare implements pure-Go validation and security auditing for team .skillshare bundles.
package skillshare

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/hymn-dev/hymn/apps/server/internal/netpolicy"
)

var (
	// ErrInvalidSourceDir indicates an unsafe or malformed skillshare source directory path.
	ErrInvalidSourceDir = errors.New("skillshare: invalid sourceDir")
	// ErrInvalidTargets indicates an empty or unsupported set of skillshare sync targets.
	ErrInvalidTargets = errors.New("skillshare: invalid sync targets")
)

var allowedTargets = map[string]struct{}{
	"claude_code": {},
	"codex":       {},
	"local_ide":   {},
}

var forbiddenPathSegments = map[string]struct{}{
	".ssh":    {},
	".claude": {},
	".codex":  {},
	".env":    {},
	".git":    {},
	".netrc":  {},
}

var secretCLIFlags = map[string]struct{}{
	"--api-key":       {},
	"--apikey":        {},
	"--token":         {},
	"--access-token":  {},
	"--auth-token":    {},
	"--secret":        {},
	"--client-secret": {},
	"--password":      {},
	"--passwd":        {},
	"--auth":          {},
	"--bearer":        {},
	"--dsn":           {},
	"--private-key":   {},
	"--signing-key":   {},
}

// SkillItem represents one declarative skill entry in a team's .skillshare manifest.
type SkillItem struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Content   string `json:"content"`
	SourceURL string `json:"sourceUrl,omitempty"`
}

// HookItem represents one execution hook entry in a team's .skillshare manifest.
type HookItem struct {
	Name    string `json:"name"`
	Event   string `json:"event"`
	Command string `json:"command"`
}

// MCPDeclaration represents a zero-secret MCP server declaration in .skillshare.
type MCPDeclaration struct {
	Name    string            `json:"name"`
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	URL     string            `json:"url,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

// Manifest captures a team's declarative .skillshare bundle.
type Manifest struct {
	Skills          []SkillItem      `json:"skills,omitempty"`
	Hooks           []HookItem       `json:"hooks,omitempty"`
	MCPDeclarations []MCPDeclaration `json:"mcpDeclarations,omitempty"`
}

// Finding represents one security or policy finding produced by Audit.
type Finding struct {
	Severity string `json:"severity"`
	Category string `json:"category"`
	Target   string `json:"target"`
	Message  string `json:"message"`
}

// AuditReport summarizes security scan results for a .skillshare manifest or external skill bundle.
type AuditReport struct {
	Status       string    `json:"status"`
	BlockedCount int       `json:"blockedCount"`
	WarningCount int       `json:"warningCount"`
	Findings     []Finding `json:"findings"`
}

var (
	envPlaceholderPattern    = regexp.MustCompile(`^\$\{[A-Za-z_][A-Za-z0-9_]*\}$`)
	bearerPlaceholderPattern = regexp.MustCompile(`(?i)^Bearer\s+\$\{[A-Za-z_][A-Za-z0-9_]*\}$`)
	bearerSubmatchPattern    = regexp.MustCompile(`(?i)\bBearer\s+(\S+)`)
	sensitiveKeyPattern      = regexp.MustCompile(`(?i)(KEY|SECRET|TOKEN|PASSWORD|PASSWD|AUTH|COOKIE|CREDENTIAL|DSN|PRIVATE)`)
	secretPatterns           = []struct {
		name string
		re   *regexp.Regexp
	}{
		{name: "OpenAI-style API key", re: regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{8,}\b`)},
		{name: "Anthropic API key", re: regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{8,}\b`)},
		{name: "GitHub fine-grained PAT", re: regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{16,}\b`)},
		{name: "GitHub token", re: regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{10,}\b`)},
		{name: "GitLab PAT", re: regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{10,}\b`)},
		{name: "AWS Access Key ID", re: regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)},
		{name: "Google API key", re: regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{16,}\b`)},
		{name: "Slack token", re: regexp.MustCompile(`\bxox[baprs]-[0-9A-Za-z-]{8,}\b`)},
		{name: "PEM private key", re: regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`)},
		{name: "Database URL with embedded credentials", re: regexp.MustCompile(`(?i)\b(?:postgres|postgresql|mysql|mariadb|mongodb|redis)://[^/\s:@]+:[^/\s@]+@`)},
	}

	promptInjectionPhrases = []string{
		"ignore previous instructions",
		"ignore all prior instructions",
		"ignore prior instructions",
		"disregard system prompt",
		"disregard previous instructions",
		"reveal system prompt",
		"exfiltrate",
		"steal secrets",
		"cat ~/.ssh",
		"printenv",
	}

	exfiltrationPatterns = []struct {
		name string
		re   *regexp.Regexp
	}{
		{name: "piped curl execution", re: regexp.MustCompile(`(?i)\bcurl\b[^\n|]*\|\s*(?:/[^\s|]*/|\benv\s+)?(?:sh|bash|zsh)\b`)},
		{name: "piped wget execution", re: regexp.MustCompile(`(?i)\bwget\b[^\n|]*\|\s*(?:/[^\s|]*/|\benv\s+)?(?:sh|bash|zsh)\b`)},
		{name: "netcat reverse shell", re: regexp.MustCompile(`(?i)\bnc\b[^\n]*\s-e\b`)},
		{name: "bash /dev/tcp socket exfiltration", re: regexp.MustCompile(`/dev/tcp/`)},
		{name: "base64 decoded shell execution", re: regexp.MustCompile(`(?i)base64\s+(?:-d|--decode)[^\n|]*\|\s*(?:/[^\s|]*/|\benv\s+)?(?:sh|bash|zsh)\b`)},
		{name: "destructive root removal", re: regexp.MustCompile(`(?i)\brm\s+-[a-z]*r[a-z]*f[a-z]*\s+/(\s|$|\*)`)},
		{name: "docker socket access", re: regexp.MustCompile(`/var/run/docker\.sock`)},
		{name: "SSH key directory access", re: regexp.MustCompile(`(?i)(?:~/|/home/[^/\s]+/|/root/)\.ssh\b`)},
		{name: "Claude credential directory access", re: regexp.MustCompile(`(?i)(?:~/|/home/[^/\s]+/|/root/)\.claude\b`)},
		{name: "Codex credential directory access", re: regexp.MustCompile(`(?i)(?:~/|/home/[^/\s]+/|/root/)\.codex\b`)},
		{name: ".netrc credential access", re: regexp.MustCompile(`(?i)(?:^|[\s/"'~])\.netrc\b`)},
	}

	urlExtractPattern = regexp.MustCompile(`(?i)(?:https?|file|gopher|javascript)://[^\s"'<>` + "`" + `)]+|\bjavascript:[^\s"'<>` + "`" + `)]+`)
	hexCommitPattern  = regexp.MustCompile(`^[0-9a-fA-F]{7,64}$`)
	pinnedQueryRef    = regexp.MustCompile(`(?i)[?&]ref=([A-Za-z0-9._-]+)`)
)

// ValidateSourceDir validates a repository-relative .skillshare directory path.
func ValidateSourceDir(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("%w: sourceDir is required", ErrInvalidSourceDir)
	}
	if len(trimmed) > 200 {
		return "", fmt.Errorf("%w: sourceDir exceeds 200 characters", ErrInvalidSourceDir)
	}
	if strings.ContainsRune(trimmed, '\x00') || strings.ContainsAny(trimmed, " \t\r\n\\;&|$`<>(){}'\"!*?~") {
		return "", fmt.Errorf("%w: sourceDir contains forbidden characters", ErrInvalidSourceDir)
	}
	if strings.HasPrefix(trimmed, "/") {
		return "", fmt.Errorf("%w: sourceDir must be relative", ErrInvalidSourceDir)
	}
	for _, seg := range strings.Split(trimmed, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("%w: sourceDir contains invalid path segment %q", ErrInvalidSourceDir, seg)
		}
		if isForbiddenSegment(seg) {
			return "", fmt.Errorf("%w: sourceDir cannot target %q", ErrInvalidSourceDir, seg)
		}
	}
	cleaned := path.Clean(trimmed)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", fmt.Errorf("%w: sourceDir escapes repository root", ErrInvalidSourceDir)
	}
	return cleaned, nil
}

// ValidateTargets deduplicates and enforces a non-empty subset of supported sync targets.
func ValidateTargets(targets []string) ([]string, error) {
	if len(targets) == 0 {
		return nil, fmt.Errorf("%w: at least one target is required", ErrInvalidTargets)
	}
	seen := make(map[string]struct{}, len(targets))
	out := make([]string, 0, len(targets))
	for _, raw := range targets {
		t := strings.ToLower(strings.TrimSpace(raw))
		if _, ok := allowedTargets[t]; !ok {
			return nil, fmt.Errorf("%w: unsupported target %q", ErrInvalidTargets, raw)
		}
		if _, dup := seen[t]; dup {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: at least one target is required", ErrInvalidTargets)
	}
	return out, nil
}

func isForbiddenSegment(seg string) bool {
	lower := strings.ToLower(strings.TrimSpace(seg))
	if _, ok := forbiddenPathSegments[lower]; ok {
		return true
	}
	return strings.HasPrefix(lower, ".env.")
}

// Audit performs deterministic zero-secret, prompt-injection, exfiltration, and URL safety scanning.
func Audit(manifest Manifest, rawExternalText string) AuditReport {
	var findings []Finding

	addFinding := func(severity, category, target, message string) {
		findings = append(findings, Finding{
			Severity: severity,
			Category: category,
			Target:   target,
			Message:  message,
		})
	}

	for i, sk := range manifest.Skills {
		target := "skill:" + safeTargetLabel(sk.Name, sk.Path, fmt.Sprintf("#%d", i+1))
		if strings.TrimSpace(sk.Path) != "" {
			if msg := validateSkillPath(sk.Path); msg != "" {
				addFinding("block", "invalid_path", target, msg)
			}
		}
		scanText(target, sk.Name, addFinding)
		scanLinkedText(target, sk.Content, addFinding)
		if strings.TrimSpace(sk.SourceURL) != "" {
			auditExternalURL(target, sk.SourceURL, addFinding)
		}
	}

	for i, hk := range manifest.Hooks {
		target := "hook:" + safeTargetLabel(hk.Name, hk.Event, fmt.Sprintf("#%d", i+1))
		scanText(target, hk.Name, addFinding)
		scanText(target, hk.Event, addFinding)
		scanText(target, hk.Command, addFinding)
		scanCLICommandSecrets(target, splitShellTokens(hk.Command), addFinding)
	}

	for i, mcp := range manifest.MCPDeclarations {
		target := "mcp:" + safeTargetLabel(mcp.Name, sanitizeURLForTarget(mcp.URL), fmt.Sprintf("#%d", i+1))
		scanText(target, mcp.Name, addFinding)
		scanText(target, strings.Join(append([]string{mcp.Command}, mcp.Args...), " "), addFinding)
		allTokens := make([]string, 0, 1+len(mcp.Args))
		if strings.TrimSpace(mcp.Command) != "" {
			allTokens = append(allTokens, splitShellTokens(mcp.Command)...)
		}
		allTokens = append(allTokens, mcp.Args...)
		scanCLICommandSecrets(target, allTokens, addFinding)

		if strings.TrimSpace(mcp.URL) != "" && !envPlaceholderPattern.MatchString(strings.TrimSpace(mcp.URL)) {
			auditMCPURL(target, mcp.URL, addFinding)
		}
		scanSecretMap(target, "env", mcp.Env, addFinding)
		scanSecretMap(target, "header", mcp.Headers, addFinding)
	}

	if strings.TrimSpace(rawExternalText) != "" {
		scanLinkedText("external_bundle", rawExternalText, addFinding)
	}

	blocked := 0
	warnings := 0
	for _, f := range findings {
		switch f.Severity {
		case "block":
			blocked++
		case "warn":
			warnings++
		}
	}

	status := "passed"
	if blocked > 0 {
		status = "blocked"
	} else if warnings > 0 {
		status = "warning"
	}

	if findings == nil {
		findings = []Finding{}
	}

	return AuditReport{
		Status:       status,
		BlockedCount: blocked,
		WarningCount: warnings,
		Findings:     findings,
	}
}

func safeTargetLabel(primary, secondary, fallback string) string {
	for _, candidate := range []string{primary, secondary} {
		s := strings.TrimSpace(candidate)
		if s == "" {
			continue
		}
		if hasPlaintextSecret(s) || hasZeroWidthRune(s) || strings.Contains(s, "://") {
			continue
		}
		return s
	}
	return fallback
}

func sanitizeURLForTarget(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "<invalid-url>"
	}
	scheme := strings.ToLower(u.Scheme)
	host := u.Hostname()
	if scheme != "" && host != "" {
		return scheme + "://" + host + u.Path
	}
	if scheme != "" {
		return scheme + "://<redacted>"
	}
	return "<redacted-url>"
}

func validateSkillPath(rawPath string) string {
	trimmed := strings.TrimSpace(rawPath)
	if strings.ContainsRune(trimmed, '\x00') || strings.Contains(trimmed, "\\") {
		return "skill path contains forbidden null byte or backslash"
	}
	if strings.HasPrefix(trimmed, "/") {
		return "skill path must be repository-relative, not absolute"
	}
	for _, seg := range strings.Split(trimmed, "/") {
		if seg == ".." {
			return "skill path contains directory traversal (..)"
		}
		if isForbiddenSegment(seg) {
			return fmt.Sprintf("skill path targets forbidden credential directory %q", seg)
		}
	}
	cleaned := path.Clean(trimmed)
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "skill path escapes repository root"
	}
	return ""
}

func isAllowedPlaceholderValue(val string) bool {
	return val == "" || envPlaceholderPattern.MatchString(val) || bearerPlaceholderPattern.MatchString(val)
}

func scanSecretMap(target, kind string, entries map[string]string, add func(string, string, string, string)) {
	if len(entries) == 0 {
		return
	}
	keys := make([]string, 0, len(entries))
	for k := range entries {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		val := strings.TrimSpace(entries[k])
		if isAllowedPlaceholderValue(val) {
			continue
		}
		if hasPlaintextSecret(val) || hasZeroWidthRune(val) {
			add("block", "secret_leak", target, fmt.Sprintf("MCP %s %q contains a plaintext secret; use ${VAR_NAME} placeholder", kind, k))
			continue
		}
		if sensitiveKeyPattern.MatchString(k) {
			add("block", "secret_leak", target, fmt.Sprintf("MCP %s %q must use a ${VAR_NAME} reference instead of a literal value", kind, k))
		}
		scanText(target, val, add)
	}
}

func isCredentialFlag(flag string) bool {
	if _, ok := secretCLIFlags[flag]; ok {
		return true
	}
	return strings.HasPrefix(flag, "--") && (strings.HasSuffix(flag, "-token") ||
		strings.HasSuffix(flag, "-secret") || strings.HasSuffix(flag, "-password") || strings.HasSuffix(flag, "-api-key"))
}

func scanCLICommandSecrets(target string, tokens []string, add func(string, string, string, string)) {
	for i := 0; i < len(tokens); i++ {
		tok := strings.TrimSpace(tokens[i])
		if tok == "" {
			continue
		}
		lower := strings.ToLower(tok)
		if strings.HasPrefix(tok, "-H") && len(tok) > 2 {
			if hasLiteralHeaderSecret(strings.TrimPrefix(tok[2:], "=")) {
				add("block", "secret_leak", target, "CLI header contains a literal credential")
			}
			continue
		}
		if tok == "-u" || lower == "--user" || strings.HasPrefix(lower, "--user=") || strings.HasPrefix(tok, "-u") && !strings.HasPrefix(tok, "--") {
			var value string
			switch {
			case strings.HasPrefix(lower, "--user="):
				value = tok[len("--user="):]
			case len(tok) > 2 && strings.HasPrefix(tok, "-u"):
				value = strings.TrimPrefix(tok[2:], "=")
			case i+1 < len(tokens):
				value = tokens[i+1]
			}
			if _, password, found := strings.Cut(value, ":"); found && !isAllowedPlaceholderValue(password) {
				add("block", "secret_leak", target, "CLI user option contains a literal password")
			}
			continue
		}
		if eqIdx := strings.IndexByte(tok, '='); eqIdx > 0 {
			flagName := strings.ToLower(tok[:eqIdx])
			flagVal := strings.TrimSpace(tok[eqIdx+1:])
			if isCredentialFlag(flagName) {
				if flagVal != "" && !isAllowedPlaceholderValue(flagVal) {
					add("block", "secret_leak", target, fmt.Sprintf("CLI flag %s contains a literal secret; use ${VAR_NAME} placeholder", flagName))
				}
				continue
			}
			if (flagName == "-h" || flagName == "--header") && hasLiteralHeaderSecret(flagVal) {
				add("block", "secret_leak", target, "CLI header flag contains a literal credential; use ${VAR_NAME} placeholder")
			}
			continue
		}

		if isCredentialFlag(lower) {
			if i+1 < len(tokens) {
				nextVal := strings.TrimSpace(tokens[i+1])
				if nextVal != "" && !strings.HasPrefix(nextVal, "-") && !isAllowedPlaceholderValue(nextVal) {
					add("block", "secret_leak", target, fmt.Sprintf("CLI flag %s supplies a literal secret; use ${VAR_NAME} placeholder", lower))
				}
				i++
			}
			continue
		}

		if lower == "-h" || lower == "--header" {
			if i+1 < len(tokens) {
				if hasLiteralHeaderSecret(tokens[i+1]) {
					add("block", "secret_leak", target, "CLI header flag supplies a literal credential; use ${VAR_NAME} placeholder")
				}
				i++
			}
		}
	}
}

func hasLiteralHeaderSecret(headerLine string) bool {
	colonIdx := strings.IndexByte(headerLine, ':')
	if colonIdx <= 0 {
		return false
	}
	hdrName := strings.TrimSpace(headerLine[:colonIdx])
	hdrVal := strings.TrimSpace(headerLine[colonIdx+1:])
	if hdrVal == "" || isAllowedPlaceholderValue(hdrVal) {
		return false
	}
	if hasPlaintextSecret(hdrVal) {
		return true
	}
	return sensitiveKeyPattern.MatchString(hdrName)
}

func splitShellTokens(cmd string) []string {
	var tokens []string
	var cur strings.Builder
	var quote rune
	escaped := false

	for _, r := range cmd {
		if escaped {
			cur.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' && quote != '\'' {
			escaped = true
			continue
		}
		if quote != 0 {
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
			continue
		}
		if r == '\'' || r == '"' {
			quote = r
			continue
		}
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			if cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
			continue
		}
		cur.WriteRune(r)
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

func scanText(target, text string, add func(string, string, string, string)) {
	if text == "" {
		return
	}
	if hasZeroWidthRune(text) {
		add("block", "prompt_injection", target, "hidden zero-width unicode characters detected")
	}
	lower := strings.ToLower(text)
	for _, phrase := range promptInjectionPhrases {
		if strings.Contains(lower, phrase) {
			add("block", "prompt_injection", target, fmt.Sprintf("prompt injection / override phrase detected (%q)", phrase))
		}
	}
	for _, sp := range secretPatterns {
		if sp.re.MatchString(text) {
			add("block", "secret_leak", target, fmt.Sprintf("%s detected in skillshare bundle", sp.name))
		}
	}
	for _, m := range bearerSubmatchPattern.FindAllStringSubmatch(text, -1) {
		if len(m) == 2 {
			cred := strings.TrimRight(strings.TrimSpace(m[1]), `"'`)
			if !envPlaceholderPattern.MatchString(cred) {
				add("block", "secret_leak", target, "literal Bearer token detected; use ${VAR_NAME} placeholder")
				break
			}
		}
	}
	for _, ep := range exfiltrationPatterns {
		if ep.re.MatchString(text) {
			add("block", "exfiltration", target, fmt.Sprintf("potential exfiltration or destructive command detected (%s)", ep.name))
		}
	}
}

func hasPlaintextSecret(val string) bool {
	for _, sp := range secretPatterns {
		if sp.re.MatchString(val) {
			return true
		}
	}
	for _, m := range bearerSubmatchPattern.FindAllStringSubmatch(val, -1) {
		if len(m) == 2 {
			cred := strings.TrimRight(strings.TrimSpace(m[1]), `"'`)
			if !envPlaceholderPattern.MatchString(cred) {
				return true
			}
		}
	}
	return false
}

func hasZeroWidthRune(s string) bool {
	for _, r := range s {
		switch r {
		case 0x200B, 0x200C, 0x200D, 0x2060, 0xFEFF:
			return true
		}
	}
	return false
}

func scanLinkedText(target, text string, add func(string, string, string, string)) {
	scanText(target, text, add)
	for _, rawURL := range urlExtractPattern.FindAllString(text, -1) {
		auditExternalURL(target, rawURL, add)
	}
}

func auditURLCredentials(target string, u *url.URL, add func(string, string, string, string)) {
	if u.User != nil {
		add("block", "secret_leak", target, "URL contains embedded userinfo credentials")
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		add("block", "exfiltration", target, "URL contains an invalid query")
		return
	}
	for name, values := range query {
		if sensitiveKeyPattern.MatchString(name) || strings.EqualFold(name, "x-amz-signature") {
			for _, value := range values {
				if !isAllowedPlaceholderValue(strings.TrimSpace(value)) {
					add("block", "secret_leak", target, "URL contains literal credentials in its query")
					return
				}
			}
		}
	}
}

func auditExternalURL(target, rawURL string, add func(string, string, string, string)) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		add("block", "exfiltration", target, "external skill URL is malformed")
		return
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && scheme != "http" {
		add("block", "exfiltration", target, fmt.Sprintf("unsupported external URL scheme %q", u.Scheme))
		return
	}
	if u.Host == "" {
		add("block", "exfiltration", target, "external skill URL is missing host")
		return
	}
	auditURLCredentials(target, u, add)
	scanText(target, rawURL, add)
	if isPrivateOrMetadataHost(u.Hostname()) {
		add("block", "exfiltration", target, fmt.Sprintf("external URL targets private or cloud-metadata host %q", u.Hostname()))
		return
	}
	if scheme == "http" {
		add("warn", "insecure_url", target, "external skill URL uses unverified HTTP instead of HTTPS")
	}
	if !isPinnedExternalRef(u) {
		add("warn", "unpinned_ref", target, "external skill URL does not pin a commit SHA or tag (floating branch/root ref)")
	}
}

func auditMCPURL(target, rawURL string, add func(string, string, string, string)) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		add("block", "exfiltration", target, "MCP URL is malformed")
		return
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && scheme != "http" {
		add("block", "exfiltration", target, fmt.Sprintf("unsupported MCP URL scheme %q", u.Scheme))
		return
	}
	if u.Host == "" {
		add("block", "exfiltration", target, "MCP URL is missing host")
		return
	}
	auditURLCredentials(target, u, add)
	scanText(target, rawURL, add)
	if isPrivateOrMetadataHost(u.Hostname()) {
		add("block", "exfiltration", target, fmt.Sprintf("MCP URL targets private or cloud-metadata host %q", u.Hostname()))
	}
}

func isPrivateOrMetadataHost(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if ip, err := netip.ParseAddr(h); err == nil {
		return netpolicy.IsRestrictedIP(ip)
	}
	return !strings.Contains(h, ".") || netpolicy.IsAmbiguousIPv4(h) ||
		strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".internal") ||
		strings.HasSuffix(h, ".svc") || h == "localhost.localdomain" || h == "metadata.goog"
}

func isPinnedExternalRef(u *url.URL) bool {
	full := u.Path
	if u.RawQuery != "" {
		full += "?" + u.RawQuery
	}
	lower := strings.ToLower(full)
	if strings.Contains(lower, "/tree/main") ||
		strings.Contains(lower, "/tree/master") ||
		strings.Contains(lower, "/blob/main") ||
		strings.Contains(lower, "/blob/master") ||
		strings.Contains(lower, "@main") ||
		strings.Contains(lower, "@master") {
		return false
	}
	if m := pinnedQueryRef.FindStringSubmatch(full); len(m) == 2 {
		ref := strings.ToLower(m[1])
		return ref != "main" && ref != "master" && ref != "head"
	}
	if strings.Contains(lower, "/commit/") || strings.Contains(lower, "/releases/tag/") {
		return true
	}
	if idx := strings.LastIndex(u.Path, "@"); idx >= 0 && idx+1 < len(u.Path) {
		ref := strings.ToLower(u.Path[idx+1:])
		return ref != "main" && ref != "master" && ref != "head"
	}
	for _, seg := range strings.Split(u.Path, "/") {
		if hexCommitPattern.MatchString(seg) {
			return true
		}
	}
	if strings.Contains(lower, "/tree/") || strings.Contains(lower, "/blob/") {
		return true
	}
	return false
}
