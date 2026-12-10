// Package teambot implements pure-Go domain validation, protected-rule enforcement,
// egress allowlist sanitization, deterministic queue scheduling, and PR receipt checks
// for F8.1 Team Bots as Members & Autonomous Scheduling.
package teambot

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/filelane"
	"github.com/hymn-dev/hymn/apps/server/internal/netpolicy"
)

const (
	// MaxEgressHosts caps the total number of hosts in a bot's egress allowlist.
	MaxEgressHosts = 32
	// MaxPRURLBytes caps remote PR URLs.
	MaxPRURLBytes = 1024
)

var (
	// ErrInvalidSlug indicates a bot slug does not match ^[a-z0-9][a-z0-9-]{1,39}$.
	ErrInvalidSlug = errors.New("teambot: invalid bot slug")
	// ErrInvalidPath indicates a target, touched, or rule proposal path failed validation.
	ErrInvalidPath = errors.New("teambot: invalid path")
	// ErrInvalidEgressHost indicates a host entry failed egress allowlist validation.
	ErrInvalidEgressHost = errors.New("teambot: invalid egress allowlist host")
	// ErrInvalidProposalTarget indicates a rule proposal targets a non-rule file.
	ErrInvalidProposalTarget = errors.New("teambot: invalid rule proposal target file")
	// ErrInvalidPRReceipt indicates a missing or invalid remote PR receipt.
	ErrInvalidPRReceipt = errors.New("teambot: invalid PR receipt")
)

var (
	slugPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,39}$`)
	commitSHAPattern = regexp.MustCompile(`^[0-9a-fA-F]{7,40}$`)
	hostnamePattern  = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)*$`)

	defaultEgressBaseHosts = []string{
		"hymn-control-plane",
		"proxy.golang.org",
		"registry.npmjs.org",
	}

	vendorSecretPatterns = []*regexp.Regexp{
		regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{4,}`),
		regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{6,}`),
		regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{6,}`),
		regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{6,}`),
		regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{6,}`),
		regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
		regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{10,}`),
		regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{6,}`),
	}
	pemKeyPattern        = regexp.MustCompile(`(?is)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`)
	dbCredentialURLRegex = regexp.MustCompile(`(?i)\b(postgres|postgresql|mysql|mongodb\+srv|mongodb|redis|rediss)://([^\s"'<>/?#]+)@`)
	bearerLiteralRegex   = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{6,}`)
	urlUserinfoRegex     = regexp.MustCompile(`(?i)\b(https?|wss?|ftp)://([^\s/"'<>?#]+)@`)

	cliSecretFlagRegex = regexp.MustCompile(
		`(?im)(?:^|^[+-]+|[\s"'` + "`" + `(,;])--(token|api-key|apikey|access-token|auth-token|secret|client-secret|password|passwd|auth|bearer|dsn|private-key|signing-key|refresh-token|session-token|webhook-secret|master-key|encryption-key)(?:(=)|(?:\s+))("(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|\$\{[A-Za-z0-9_.:-]+\}|[^\s"'` + "`" + `<>(){};|&]+)`,
	)
	cliHeaderFlagRegex = regexp.MustCompile(
		`(?im)(?:^|^[+-]+|[\s"'` + "`" + `(,;])(?:--header|-H)(?:=|\s+)("(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|\$\{[A-Za-z0-9_.:-]+\}|[^\s"'` + "`" + `<>(){};|&]+)`,
	)
	credentialHeaderValueRegex = regexp.MustCompile(
		`(?i)^(authorization|proxy-authorization|x-api-key|api-key|apikey|x-auth-token|x-access-token|x-secret|x-secret-key|cookie|x-token)\s*:\s*(.+)$`,
	)
	headerSchemePrefixRegex  = regexp.MustCompile(`(?i)^(?:bearer|basic|token|digest|apikey)\s+(.+)$`)
	genericSecretAssignRegex = regexp.MustCompile(
		`(?im)(?:^|^[+-]+|[\s"'` + "`" + `(,;])(?:[A-Z0-9_]*?(?:API_?KEY|SECRET_?KEY|ACCESS_?KEY|PRIVATE_?KEY|SIGNING_?KEY|MASTER_?KEY|ENCRYPTION_?KEY|AUTH_?KEY|VIRTUAL_?KEY|WEBHOOK_?KEY|SESSION_?KEY)|(?:[A-Z0-9_]*_)?(?:SECRET|PASSWORD|PASSWD|TOKEN|CREDENTIAL|CREDENTIALS|DSN|DATABASE_URL|AUTHORIZATION))\s*=\s*("(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|\$\{[A-Za-z0-9_.:-]+\}|[^\s"'` + "`" + `<>(){};|&,]+)`,
	)
	genericSecretYAMLRegex = regexp.MustCompile(
		`(?im)^[+-]*[ \t]*(?:-\s+)?["']?(?:[A-Z0-9_-]*?(?:API[_-]?KEY|SECRET[_-]?KEY|ACCESS[_-]?KEY|PRIVATE[_-]?KEY|SIGNING[_-]?KEY|MASTER[_-]?KEY|ENCRYPTION[_-]?KEY|AUTH[_-]?KEY|VIRTUAL[_-]?KEY|WEBHOOK[_-]?KEY|SESSION[_-]?KEY)|(?:[A-Z0-9_-]*[_-])?(?:SECRET|PASSWORD|PASSWD|TOKEN|CREDENTIAL|CREDENTIALS|DSN|DATABASE_URL|AUTHORIZATION))["']?\s*:\s*("(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|\$\{[A-Za-z0-9_.:-]+\}|[^\r\n#]+)`,
	)
	envPlaceholderRegex     = regexp.MustCompile(`^\$\{[A-Za-z0-9_.:-]+\}$|^\$[A-Za-z_][A-Za-z0-9_]*$|^<[^<>\s]+>$`)
	protectedRootDirPattern = []string{
		".github",
		".github/workflows",
		".github/workflows/**",
		".skillshare",
		".skillshare/**",
		"claude.md",
		"agents.md",
		".golangci.yml",
		".golangci.yaml",
		"eslint.config.js",
		"eslint.config.mjs",
		"eslint.config.cjs",
		"eslint.config.ts",
		"eslint.config.mts",
		"eslint.config.cts",
		"tsconfig.json",
		"tsconfig.*.json",
	}
	protectedRuleFilePatterns = []string{
		"claude.md",
		"agents.md",
		".golangci.yml",
		".golangci.yaml",
		"eslint.config.js",
		"eslint.config.mjs",
		"eslint.config.cjs",
		"eslint.config.ts",
		"eslint.config.mts",
		"eslint.config.cts",
		"tsconfig.json",
		"tsconfig.*.json",
	}
)

// SchedulableJob captures the scheduling metadata for a team's async bot job.
type SchedulableJob struct {
	ID             string
	Status         string
	Priority       string
	DependsOnJobID string
	TargetPaths    []string
	CreatedAt      time.Time
}

// ScheduledSlot holds the deterministic queue slot and readiness outcome for one queued job.
type ScheduledSlot struct {
	JobID         string
	QueuePosition int32
	Ready         bool
	BlockedReason string
}

// ValidateSlug validates and normalizes a bot slug against ^[a-z0-9][a-z0-9-]{1,39}$.
func ValidateSlug(raw string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if !slugPattern.MatchString(trimmed) {
		return "", ErrInvalidSlug
	}
	return trimmed, nil
}

// CheckProtectedRulePaths validates relative paths and returns any protected rule paths
// that must stay read-only to bots during normal jobs.
func CheckProtectedRulePaths(paths []string) ([]string, error) {
	var blocked []string
	seenBlocked := make(map[string]struct{})
	for _, raw := range paths {
		cleaned, err := cleanRelativePath(raw, true)
		if err != nil {
			return nil, err
		}
		if isProtectedRulePath(cleaned) {
			if _, ok := seenBlocked[cleaned]; !ok {
				seenBlocked[cleaned] = struct{}{}
				blocked = append(blocked, cleaned)
			}
		}
	}
	slices.Sort(blocked)
	return blocked, nil
}

func cleanRelativePath(raw string, allowGlob bool) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > filelane.MaxPathLen {
		return "", ErrInvalidPath
	}
	if strings.HasPrefix(trimmed, "/") || strings.Contains(trimmed, "\\") {
		return "", ErrInvalidPath
	}
	for i := range len(trimmed) {
		b := trimmed[i]
		if b == 0 || b < 0x20 || b == 0x7f {
			return "", ErrInvalidPath
		}
	}
	if !allowGlob && strings.ContainsAny(trimmed, "*?[]") {
		return "", ErrInvalidPath
	}
	if strings.ContainsAny(trimmed, ";|&$`<>(){}'\"\n\r\t") {
		return "", ErrInvalidPath
	}
	body := strings.TrimSuffix(trimmed, "/")
	if body == "" {
		return "", ErrInvalidPath
	}
	segments := strings.Split(body, "/")
	for _, seg := range segments {
		if seg == "" || seg == "." || seg == ".." {
			return "", ErrInvalidPath
		}
	}
	return strings.Join(segments, "/"), nil
}

// ValidateConcretePaths validates concrete modified paths and rejects any glob metacharacters.
func ValidateConcretePaths(paths []string) ([]string, error) {
	norm, err := filelane.NormalizePaths(paths)
	if err != nil {
		return nil, err
	}
	for _, p := range norm {
		if strings.ContainsAny(p, "*?[]") {
			return nil, fmt.Errorf("%w: glob metacharacters are not allowed in concrete touchedPaths", ErrInvalidPath)
		}
	}
	return norm, nil
}

func isProtectedRulePath(cleaned string) bool {
	lower := strings.ToLower(cleaned)
	for _, pat := range protectedRootDirPattern {
		if filelane.PathsOverlap(lower, pat) {
			return true
		}
	}
	if filelane.PathsOverlap(cleaned, "CLAUDE.md") || filelane.PathsOverlap(cleaned, "AGENTS.md") {
		return true
	}

	segments := strings.Split(lower, "/")
	for _, seg := range segments {
		if filelane.PathsOverlap(seg, ".skillshare") {
			return true
		}
	}
	if len(segments) >= 2 && filelane.PathsOverlap(segments[0], ".github") && filelane.PathsOverlap(segments[1], "workflows") {
		return true
	}

	base := segments[len(segments)-1]
	if strings.HasPrefix(base, "eslint.config.") {
		return true
	}
	for _, pat := range protectedRuleFilePatterns {
		if filelane.PathsOverlap(base, pat) {
			return true
		}
	}

	origSegs := strings.Split(cleaned, "/")
	origBase := origSegs[len(origSegs)-1]
	return filelane.PathsOverlap(origBase, "CLAUDE.md") || filelane.PathsOverlap(origBase, "AGENTS.md")
}

// BuildAndValidateEgressAllowlist builds a deduplicated zero-UI Docker egress allowlist
// combining default control-plane/package hosts, optional gitHost/gatewayHost, and customHosts.
func BuildAndValidateEgressAllowlist(customHosts []string, gitHost, gatewayHost string) ([]string, error) {
	seen := make(map[string]struct{})
	out := make([]string, 0, len(defaultEgressBaseHosts)+2+len(customHosts))

	appendHost := func(raw string, required bool, allowInternalHost bool) error {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			if required {
				return fmt.Errorf("%w: empty host", ErrInvalidEgressHost)
			}
			return nil
		}
		norm, err := validateRemoteHost(trimmed, ErrInvalidEgressHost, allowInternalHost)
		if err != nil {
			return err
		}
		if _, ok := seen[norm]; ok {
			return nil
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
		if len(out) > MaxEgressHosts {
			return fmt.Errorf("%w: at most %d hosts allowed", ErrInvalidEgressHost, MaxEgressHosts)
		}
		return nil
	}

	for _, baseHost := range defaultEgressBaseHosts {
		if err := appendHost(baseHost, true, true); err != nil {
			return nil, err
		}
	}
	if err := appendHost(gitHost, false, true); err != nil {
		return nil, err
	}
	if err := appendHost(gatewayHost, false, true); err != nil {
		return nil, err
	}
	for _, custom := range customHosts {
		if err := appendHost(custom, true, false); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func validateRemoteHost(raw string, errSentinel error, allowInternalHost bool) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if strings.ContainsAny(raw, " \t\n\r*?[]/\\@#") || strings.Contains(raw, "://") {
		return "", fmt.Errorf("%w: %q contains forbidden characters", errSentinel, raw)
	}
	if strings.Contains(trimmed, "..") {
		return "", fmt.Errorf("%w: %q contains empty or repeated dots", errSentinel, raw)
	}
	norm := strings.ToLower(strings.TrimRight(trimmed, "."))
	if norm == "" {
		return "", fmt.Errorf("%w: empty host", errSentinel)
	}
	if isForbiddenEgressHostName(norm) {
		return "", fmt.Errorf("%w: forbidden host %q", errSentinel, norm)
	}
	if addr, err := netip.ParseAddr(norm); err == nil {
		if addr.Zone() != "" {
			return "", fmt.Errorf("%w: IPv6 zone IDs are forbidden in %q", errSentinel, raw)
		}
		unmapped := addr.Unmap()
		if netpolicy.IsRestrictedIP(unmapped) {
			return "", fmt.Errorf("%w: private, loopback, reserved, unspecified, or metadata IP %q is forbidden", errSentinel, norm)
		}
		return unmapped.String(), nil
	}
	if strings.Contains(norm, ":") {
		return "", fmt.Errorf("%w: ports or invalid IPv6 host %q are forbidden", errSentinel, norm)
	}
	if netpolicy.IsAmbiguousIPv4(norm) {
		return "", fmt.Errorf("%w: non-canonical IPv4 host %q is forbidden", errSentinel, norm)
	}
	if !hostnamePattern.MatchString(norm) {
		return "", fmt.Errorf("%w: invalid hostname %q", errSentinel, norm)
	}
	if !allowInternalHost {
		if !strings.Contains(norm, ".") ||
			strings.HasSuffix(norm, ".local") ||
			strings.HasSuffix(norm, ".internal") ||
			strings.HasSuffix(norm, ".cluster.local") ||
			strings.HasSuffix(norm, ".svc") {
			return "", fmt.Errorf("%w: single-label or internal hostname %q is forbidden", errSentinel, norm)
		}
	}
	return norm, nil
}

func isForbiddenEgressHostName(host string) bool {
	if host == "localhost" ||
		host == "localhost.localdomain" ||
		strings.HasSuffix(host, ".localhost") ||
		host == "0.0.0.0" ||
		host == "::" ||
		host == "metadata.google.internal" ||
		host == "metadata.goog" ||
		host == "metadata" ||
		host == "instance-data" ||
		host == "instance-data.ec2.internal" {
		return true
	}
	return false
}

// ComputeQueueSchedule computes deterministic 1-based queuePosition slots for all queued jobs.
func ComputeQueueSchedule(jobs []SchedulableJob, activeExternalLanePaths []string) []ScheduledSlot {
	jobsByID := make(map[string]SchedulableJob, len(jobs))
	activeLanePaths := make([]string, 0, len(activeExternalLanePaths))
	activeLanePaths = append(activeLanePaths, activeExternalLanePaths...)

	for _, j := range jobs {
		jobsByID[j.ID] = j
		if j.Status == "running" || j.Status == "validating_pr" {
			activeLanePaths = append(activeLanePaths, j.TargetPaths...)
		}
	}

	type evaluated struct {
		job           SchedulableJob
		ready         bool
		blockedReason string
		prioRank      int
	}

	var queued []evaluated
	for _, j := range jobs {
		if j.Status != "queued" {
			continue
		}
		blockedReason := ""
		if j.DependsOnJobID != "" {
			dep, ok := jobsByID[j.DependsOnJobID]
			switch {
			case !ok:
				blockedReason = "waiting_dependency"
			case dep.Status == "pr_opened":
				// dependency satisfied
			case dep.Status == "cancelled" || dep.Status == "failed" || dep.Status == "conflict_handoff":
				blockedReason = "dependency_failed"
			default:
				blockedReason = "waiting_dependency"
			}
		}

		if blockedReason == "" && len(j.TargetPaths) > 0 && len(activeLanePaths) > 0 {
			for _, tp := range j.TargetPaths {
				for _, ap := range activeLanePaths {
					if filelane.PathsOverlap(tp, ap) {
						blockedReason = "waiting_file_lane"
						break
					}
				}
				if blockedReason != "" {
					break
				}
			}
		}

		queued = append(queued, evaluated{
			job:           j,
			ready:         blockedReason == "",
			blockedReason: blockedReason,
			prioRank:      priorityRank(j.Priority),
		})
	}

	slices.SortStableFunc(queued, func(a, b evaluated) int {
		if a.ready != b.ready {
			if a.ready {
				return -1
			}
			return 1
		}
		if a.prioRank != b.prioRank {
			if a.prioRank < b.prioRank {
				return -1
			}
			return 1
		}
		if cmp := a.job.CreatedAt.Compare(b.job.CreatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.job.ID, b.job.ID)
	})

	slots := make([]ScheduledSlot, 0, len(queued))
	for idx, item := range queued {
		slots = append(slots, ScheduledSlot{
			JobID:         item.job.ID,
			QueuePosition: int32(idx + 1),
			Ready:         item.ready,
			BlockedReason: item.blockedReason,
		})
	}
	return slots
}

func priorityRank(priority string) int {
	switch priority {
	case "urgent":
		return 0
	case "high":
		return 1
	case "normal":
		return 2
	case "low":
		return 3
	default:
		return 2
	}
}

// ValidateProposalTargetFile validates a relative path targeting only allowed rule files.
func ValidateProposalTargetFile(raw string) (string, error) {
	cleaned, err := cleanRelativePath(raw, false)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidProposalTarget, err)
	}
	norm := path.Clean(cleaned)
	if norm == "." || norm == ".." || strings.HasPrefix(norm, "../") || strings.Contains(norm, "/../") {
		return "", ErrInvalidProposalTarget
	}
	lower := strings.ToLower(norm)
	segments := strings.Split(lower, "/")
	base := segments[len(segments)-1]

	if base == "claude.md" || base == "agents.md" || base == ".golangci.yml" || base == ".golangci.yaml" {
		return norm, nil
	}
	if strings.HasPrefix(base, "eslint.config.") && len(base) > len("eslint.config.") {
		return norm, nil
	}
	for i, seg := range segments {
		if seg == ".skillshare" && i < len(segments)-1 {
			return norm, nil
		}
	}
	return "", ErrInvalidProposalTarget
}

// DetectPlaintextSecret checks whether text contains vendor API tokens, PEM keys,
// DB credential URLs, Bearer tokens, URL userinfo credentials, CLI secret flags, or secret KEY=VAL assignments.
func DetectPlaintextSecret(text string) bool {
	if strings.TrimSpace(text) == "" {
		return false
	}
	if pemKeyPattern.MatchString(text) {
		return true
	}
	for _, pat := range vendorSecretPatterns {
		if pat.MatchString(text) {
			return true
		}
	}
	if dbCredentialURLRegex.MatchString(text) {
		return true
	}
	if bearerLiteralRegex.MatchString(text) {
		return true
	}
	if urlUserinfoRegex.MatchString(text) {
		return true
	}
	for _, m := range cliHeaderFlagRegex.FindAllStringSubmatch(text, -1) {
		val := unquoteSecretToken(m[1])
		if hm := credentialHeaderValueRegex.FindStringSubmatch(val); hm != nil {
			cred := strings.TrimSpace(hm[2])
			if sm := headerSchemePrefixRegex.FindStringSubmatch(cred); sm != nil {
				cred = strings.TrimSpace(sm[1])
			}
			if !isPlaceholderSecretValue(cred) {
				return true
			}
			continue
		}
		if sm := headerSchemePrefixRegex.FindStringSubmatch(val); sm != nil {
			cred := strings.TrimSpace(sm[1])
			if !isPlaceholderSecretValue(cred) {
				return true
			}
		}
	}
	for _, m := range cliSecretFlagRegex.FindAllStringSubmatch(text, -1) {
		hasEq := m[2] == "="
		rawVal := m[3]
		quoted := isQuotedToken(rawVal)
		val := unquoteSecretToken(rawVal)
		if !hasEq && !quoted {
			if strings.HasPrefix(val, "-") || len(val) < 4 {
				continue
			}
		}
		if hasEq && !quoted && (strings.EqualFold(val, "true") || strings.EqualFold(val, "false")) {
			continue
		}
		if !isPlaceholderSecretValue(val) {
			return true
		}
	}
	for _, m := range genericSecretAssignRegex.FindAllStringSubmatch(text, -1) {
		rawVal := m[1]
		quoted := isQuotedToken(rawVal)
		val := unquoteSecretToken(rawVal)
		if !quoted && (strings.EqualFold(val, "true") || strings.EqualFold(val, "false")) {
			continue
		}
		if !isPlaceholderSecretValue(val) {
			return true
		}
	}
	for _, m := range genericSecretYAMLRegex.FindAllStringSubmatch(text, -1) {
		rawVal := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(m[1]), ","))
		quoted := isQuotedToken(rawVal)
		val := strings.TrimSpace(unquoteSecretToken(rawVal))
		if val == "" {
			continue
		}
		if sm := headerSchemePrefixRegex.FindStringSubmatch(val); sm != nil {
			val = strings.TrimSpace(sm[1])
		}
		if !quoted && (strings.EqualFold(val, "true") || strings.EqualFold(val, "false") || strings.EqualFold(val, "null") || strings.EqualFold(val, "~")) {
			continue
		}
		if !isPlaceholderSecretValue(val) {
			return true
		}
	}
	return false
}

func isQuotedToken(raw string) bool {
	return len(raw) >= 2 && ((raw[0] == '"' && raw[len(raw)-1] == '"') || (raw[0] == '\'' && raw[len(raw)-1] == '\''))
}

func unquoteSecretToken(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if isQuotedToken(trimmed) {
		return strings.TrimSpace(trimmed[1 : len(trimmed)-1])
	}
	return trimmed
}

func isPlaceholderSecretValue(raw string) bool {
	val := unquoteSecretToken(raw)
	if val == "" {
		return true
	}
	return envPlaceholderRegex.MatchString(val)
}

// ValidatePRReceipt validates a remote PR receipt (number > 0, valid commit SHA, SSRF-safe http(s) PR URL).
func ValidatePRReceipt(prNumber int32, prURL, commitSHA string) error {
	return ValidateRepositoryPRReceipt(prNumber, prURL, commitSHA, "")
}

// ValidateRepositoryPRReceipt permits an internal hostname only for the configured repository origin.
func ValidateRepositoryPRReceipt(prNumber int32, prURL, commitSHA, remoteURL string) error {
	if prNumber <= 0 {
		return fmt.Errorf("%w: prNumber must be > 0", ErrInvalidPRReceipt)
	}
	cleanSHA := strings.TrimSpace(commitSHA)
	if !commitSHAPattern.MatchString(cleanSHA) {
		return fmt.Errorf("%w: prCommitSha must be 7..40 hex characters", ErrInvalidPRReceipt)
	}
	cleanURL := strings.TrimSpace(prURL)
	if cleanURL == "" || len(cleanURL) > MaxPRURLBytes {
		return fmt.Errorf("%w: prUrl is required and must be <= %d bytes", ErrInvalidPRReceipt, MaxPRURLBytes)
	}
	parsed, err := url.Parse(cleanURL)
	if err != nil {
		return fmt.Errorf("%w: invalid prUrl: %w", ErrInvalidPRReceipt, err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("%w: prUrl scheme must be http or https", ErrInvalidPRReceipt)
	}
	if parsed.Host == "" || parsed.User != nil {
		return fmt.Errorf("%w: prUrl must have a valid host without userinfo", ErrInvalidPRReceipt)
	}
	if strings.Contains(parsed.Host, "..") {
		return fmt.Errorf("%w: prUrl host %q is invalid", ErrInvalidPRReceipt, parsed.Host)
	}
	repo, repoErr := url.Parse(remoteURL)
	sameOrigin := repoErr == nil && strings.EqualFold(parsed.Host, repo.Host) && strings.EqualFold(parsed.Scheme, repo.Scheme)
	if remoteURL != "" && !sameOrigin {
		return fmt.Errorf("%w: prUrl origin must match the linked repository", ErrInvalidPRReceipt)
	}
	if _, hostErr := validateRemoteHost(parsed.Hostname(), ErrInvalidPRReceipt, sameOrigin); hostErr != nil {
		return hostErr
	}
	return nil
}
