package teambot_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/teambot"
)

func TestValidateSlug(t *testing.T) {
	t.Parallel()

	valid := []string{"a1", "bot-alpha", "qa-runner-01", "  Review-Bot "}
	for _, raw := range valid {
		got, err := teambot.ValidateSlug(raw)
		if err != nil {
			t.Fatalf("ValidateSlug(%q) unexpected err = %v", raw, err)
		}
		if got != strings.ToLower(strings.TrimSpace(raw)) {
			t.Fatalf("ValidateSlug(%q) = %q", raw, got)
		}
	}

	invalid := []string{"", "a", "-bot", "bot_1", "bot.1", strings.Repeat("a", 41), "bot space"}
	for _, raw := range invalid {
		if _, err := teambot.ValidateSlug(raw); err == nil {
			t.Fatalf("ValidateSlug(%q) expected error, got nil", raw)
		}
	}
}

func TestCheckProtectedRulePaths(t *testing.T) {
	t.Parallel()

	blocked, err := teambot.CheckProtectedRulePaths([]string{
		"apps/server/internal/api/teams.go",
		"CLAUDE.md",
		"apps/server/AGENTS.md",
		".skillshare/skills/review.md",
		"packages/ui/.skillshare",
		"apps/server/.golangci.yml",
		".golangci.yaml",
		"apps/web/eslint.config.js",
		"tsconfig.json",
		"apps/web/tsconfig.app.json",
		".github/workflows/ci.yml",
		"docs/guide.md",
	})
	if err != nil {
		t.Fatalf("CheckProtectedRulePaths err = %v", err)
	}
	wantBlocked := []string{
		".github/workflows/ci.yml",
		".golangci.yaml",
		".skillshare/skills/review.md",
		"CLAUDE.md",
		"apps/server/.golangci.yml",
		"apps/server/AGENTS.md",
		"apps/web/eslint.config.js",
		"apps/web/tsconfig.app.json",
		"packages/ui/.skillshare",
		"tsconfig.json",
	}
	if !slices.Equal(blocked, wantBlocked) {
		t.Fatalf("blocked = %v, want %v", blocked, wantBlocked)
	}

	for _, badPath := range []string{"../CLAUDE.md", "/etc/passwd", `src\main.go`, "bad\x00path"} {
		if _, err := teambot.CheckProtectedRulePaths([]string{badPath}); err == nil {
			t.Fatalf("CheckProtectedRulePaths(%q) expected error", badPath)
		}
	}

	globBypasses := []string{
		"CLAUDE.*",
		"[C]LAUDE.md",
		"[^a-z]LAUDE.md",
		"*.md",
		".github/**",
		".github",
		".[g]ithub",
		".[s]killshare/a",
		"packages/ui/.[s]killshare/a",
		"apps/server/*.md",
		"apps/web/tsconfig.*.json",
		"apps/web/eslint.config.*",
		"*",
		"**",
	}
	for _, bypass := range globBypasses {
		got, err := teambot.CheckProtectedRulePaths([]string{bypass})
		if err != nil {
			t.Fatalf("CheckProtectedRulePaths(%q) unexpected err = %v", bypass, err)
		}
		if len(got) == 0 {
			t.Fatalf("CheckProtectedRulePaths(%q) = empty, want blocked", bypass)
		}
	}

	allowedPaths := []string{
		"docs/guide.md",
		"src/pay/",
		"apps/server/internal/api",
		"apps/server/internal/api/*.go",
		"apps/web/src/*.tsx",
	}
	for _, okPath := range allowedPaths {
		got, err := teambot.CheckProtectedRulePaths([]string{okPath})
		if err != nil {
			t.Fatalf("CheckProtectedRulePaths(%q) unexpected err = %v", okPath, err)
		}
		if len(got) != 0 {
			t.Fatalf("CheckProtectedRulePaths(%q) = %v, want empty", okPath, got)
		}
	}

	if got, err := teambot.ValidateConcretePaths([]string{"src/pay/refund.ts"}); err != nil || !slices.Equal(got, []string{"src/pay/refund.ts"}) {
		t.Fatalf("ValidateConcretePaths valid = %v, err=%v", got, err)
	}
	for _, globTouched := range []string{"src/*.ts", "[C]LAUDE.md", "docs/a?.md"} {
		if _, err := teambot.ValidateConcretePaths([]string{globTouched}); err == nil {
			t.Fatalf("ValidateConcretePaths(%q) expected error for glob metacharacters", globTouched)
		}
	}
}

func TestBuildAndValidateEgressAllowlist(t *testing.T) {
	t.Parallel()

	got, err := teambot.BuildAndValidateEgressAllowlist(
		[]string{"API.OpenAI.com.", "pypi.org", "proxy.golang.org"},
		"github.com",
		"litellm.internal",
	)
	if err != nil {
		t.Fatalf("BuildAndValidateEgressAllowlist err = %v", err)
	}
	want := []string{
		"hymn-control-plane",
		"proxy.golang.org",
		"registry.npmjs.org",
		"github.com",
		"litellm.internal",
		"api.openai.com",
		"pypi.org",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("allowlist = %v, want %v", got, want)
	}

	rejected := []string{
		"*.github.com",
		"api.github.com/repos",
		"https://api.github.com",
		"user:pass@github.com",
		"bad host",
		"localhost",
		"sub.localhost",
		"127.0.0.1",
		"::1",
		"0.0.0.0",
		"::",
		"10.0.0.5",
		"172.16.1.2",
		"192.168.1.10",
		"169.254.169.254",
		"fd00:ec2::254",
		"metadata.google.internal",
		"metadata.goog",
		"api.github.com:443",
		"2130706433",
		"2852039166",
		"0x7f000001",
		"0x7f.0.0.1",
		"0177.0.0.1",
		"127.1",
		"127.0.1",
		"localhost..",
		"127.0.0.1..",
		"foo.127",
	}
	for _, host := range rejected {
		if _, err := teambot.BuildAndValidateEgressAllowlist([]string{host}, "", ""); err == nil {
			t.Fatalf("expected host %q to be rejected", host)
		}
	}
	if _, err := teambot.BuildAndValidateEgressAllowlist([]string{"0.pool.ntp.org"}, "", ""); err != nil {
		t.Fatalf("0.pool.ntp.org should be allowed, err = %v", err)
	}

	var tooMany []string
	for i := range 30 {
		tooMany = append(tooMany, "host-"+string(rune('a'+(i%26)))+string(rune('0'+(i/26)))+".example.com")
	}
	if _, err := teambot.BuildAndValidateEgressAllowlist(tooMany, "", ""); err == nil {
		t.Fatalf("expected > 32 hosts to fail")
	}
}

func TestComputeQueueSchedule(t *testing.T) {
	t.Parallel()

	base := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	jobs := []teambot.SchedulableJob{
		{ID: "job-done", Status: "pr_opened", Priority: "normal", CreatedAt: base},
		{ID: "job-fail", Status: "failed", Priority: "normal", CreatedAt: base.Add(time.Second)},
		{ID: "job-run", Status: "running", Priority: "normal", TargetPaths: []string{"apps/server/internal/api"}, CreatedAt: base.Add(2 * time.Second)},
		{ID: "q-low", Status: "queued", Priority: "low", TargetPaths: []string{"docs/readme.md"}, CreatedAt: base.Add(3 * time.Second)},
		{ID: "q-urgent-dep-wait", Status: "queued", Priority: "urgent", DependsOnJobID: "job-run", CreatedAt: base.Add(4 * time.Second)},
		{ID: "q-urgent-lane", Status: "queued", Priority: "urgent", TargetPaths: []string{"apps/server/internal/api/teams.go"}, CreatedAt: base.Add(5 * time.Second)},
		{ID: "q-high-ready", Status: "queued", Priority: "high", DependsOnJobID: "job-done", TargetPaths: []string{"apps/web/src/App.tsx"}, CreatedAt: base.Add(6 * time.Second)},
		{ID: "q-urgent-dep-fail", Status: "queued", Priority: "urgent", DependsOnJobID: "job-fail", CreatedAt: base.Add(7 * time.Second)},
		{ID: "q-ext-lane", Status: "queued", Priority: "urgent", TargetPaths: []string{"apps/web/src/shared/Icons.tsx"}, CreatedAt: base.Add(8 * time.Second)},
	}

	slots := teambot.ComputeQueueSchedule(jobs, []string{"apps/web/src/shared/"})
	if len(slots) != 6 {
		t.Fatalf("len(slots) = %d, want 6", len(slots))
	}

	// Ready jobs come first sorted by priority (high before low), then blocked jobs sorted by priority + FIFO.
	if slots[0].JobID != "q-high-ready" || slots[0].QueuePosition != 1 || !slots[0].Ready || slots[0].BlockedReason != "" {
		t.Fatalf("slot[0] = %+v", slots[0])
	}
	if slots[1].JobID != "q-low" || slots[1].QueuePosition != 2 || !slots[1].Ready {
		t.Fatalf("slot[1] = %+v", slots[1])
	}

	byID := make(map[string]teambot.ScheduledSlot, len(slots))
	for _, s := range slots {
		byID[s.JobID] = s
	}
	if byID["q-urgent-dep-wait"].BlockedReason != "waiting_dependency" || byID["q-urgent-dep-wait"].Ready {
		t.Fatalf("q-urgent-dep-wait = %+v", byID["q-urgent-dep-wait"])
	}
	if byID["q-urgent-lane"].BlockedReason != "waiting_file_lane" || byID["q-urgent-lane"].Ready {
		t.Fatalf("q-urgent-lane = %+v", byID["q-urgent-lane"])
	}
	if byID["q-urgent-dep-fail"].BlockedReason != "dependency_failed" || byID["q-urgent-dep-fail"].Ready {
		t.Fatalf("q-urgent-dep-fail = %+v", byID["q-urgent-dep-fail"])
	}
	if byID["q-ext-lane"].BlockedReason != "waiting_file_lane" || byID["q-ext-lane"].Ready {
		t.Fatalf("q-ext-lane = %+v", byID["q-ext-lane"])
	}
}

func TestValidateProposalTargetFileAndDetectPlaintextSecret(t *testing.T) {
	t.Parallel()

	validTargets := []string{
		"CLAUDE.md",
		"AGENTS.md",
		".skillshare/skills/db-safety.md",
		"apps/server/.golangci.yml",
		".golangci.yaml",
		"apps/web/eslint.config.js",
	}
	for _, target := range validTargets {
		if _, err := teambot.ValidateProposalTargetFile(target); err != nil {
			t.Fatalf("ValidateProposalTargetFile(%q) err = %v", target, err)
		}
	}

	invalidTargets := []string{
		"",
		"src/main.go",
		".env",
		"../CLAUDE.md",
		"/CLAUDE.md",
		`a\CLAUDE.md`,
		".skillshare",
		".skillshare/*",
	}
	for _, target := range invalidTargets {
		if _, err := teambot.ValidateProposalTargetFile(target); err == nil {
			t.Fatalf("ValidateProposalTargetFile(%q) expected error", target)
		}
	}

	if teambot.DetectPlaintextSecret("Always add idempotency checks to payment webhooks.") {
		t.Fatalf("false positive on clean rule summary")
	}
	safeTexts := []string{
		"Use --api-key=${API_KEY} and --password ${DB_PASS}",
		"curl -H 'Authorization: Bearer ${TOKEN}' https://api.example.com",
		"curl -H 'Content-Type: application/json' https://api.example.com",
		"Never pass --password on the CLI",
		"API_KEY=${API_KEY} IDEMPOTENCY_KEY=x-request-id PORT=8080",
		"+API_KEY=${API_KEY}\n+--api-key=${API_KEY}\n+-H \"Authorization: Bearer ${TOKEN}\"\n+-H \"Content-Type: application/json\"",
		"+- Require idempotency key check on refund handlers",
	}
	for _, s := range safeTexts {
		if teambot.DetectPlaintextSecret(s) {
			t.Fatalf("DetectPlaintextSecret(%q) = true, want false", s)
		}
	}
	secrets := []string{
		"use sk-ant-1234567890",
		"token sk-proj123456",
		"ghp_abcdef123456",
		"github_pat_123456_abc",
		"glpat-abcdef1234",
		"AKIAIOSFODNN7EXAMPLE",
		"AIzaSyDummyKeyValue123",
		"xoxb-123456-abcdef",
		"-----BEGIN RSA PRIVATE KEY-----\nMIIE",
		"postgres://admin:secret@db.internal/prod",
		"Authorization: Bearer abcdef123456",
		"https://user:pass@github.com/org/repo",
		"run tool --api-key=rawsecret1234",
		"run tool --password supersecret",
		`run tool --token "rawtoken999"`,
		"run tool --apikey=rawkey123 --access-token acc12345",
		"run tool --auth-token=authtok12 --client-secret csec1234",
		"run tool --secret=rawsec12 --passwd=hunter2 --auth=user:pass",
		"run tool --bearer=tok9999 --dsn=sqlite:///tmp/prod.db",
		"run tool --private-key rawpriv12 --signing-key rawsig12",
		`curl -H "Authorization: Basic dXNlcjpwYXNz" https://api.example.com`,
		`curl --header="X-API-Key: rawheaderkey123" https://api.example.com`,
		"OPENAI_API_KEY=rawsecret1234",
		"DB_PASSWORD=supersecret",
		`CLIENT_SECRET="rawclientsecret"`,
		"+OPENAI_API_KEY=rawsecret1234",
		"-OPENAI_API_KEY=rawsecret1234",
		"+--api-key=rawsecret1234",
		"---api-key=rawsecret1234",
		"+-DB_PASSWORD=supersecret",
		`+-H "Authorization: Basic dXNlcjpwYXNz"`,
		`--H "Authorization: Basic dXNlcjpwYXNz"`,
		`-H "Authorization: Basic dXNlcjpwYXNz"`,
		"--- a/CLAUDE.md\n+++ b/CLAUDE.md\n@@ -1,1 +1,3 @@\n+API_KEY=rawsecret1234",
		"--- a/CLAUDE.md\n+++ b/CLAUDE.md\n@@ -1,1 +1,3 @@\n+--api-key=rawsecret1234",
		"--- a/CLAUDE.md\n+++ b/CLAUDE.md\n@@ -1,1 +1,3 @@\n" + `+-H "X-API-Key: rawheaderkey123"`,
	}
	for _, s := range secrets {
		if !teambot.DetectPlaintextSecret(s) {
			t.Fatalf("DetectPlaintextSecret(%q) = false, want true", s)
		}
	}
}

func TestValidatePRReceipt(t *testing.T) {
	t.Parallel()

	if err := teambot.ValidatePRReceipt(42, "https://github.com/acme/web/pull/42", "abcdef1"); err != nil {
		t.Fatalf("valid PR receipt failed: %v", err)
	}
	bad := []struct {
		num int32
		url string
		sha string
	}{
		{0, "https://github.com/acme/web/pull/42", "abcdef1"},
		{42, "https://github.com/acme/web/pull/42", "xyz"},
		{42, "https://user:pass@github.com/acme/web/pull/42", "abcdef1"},
		{42, "http://127.0.0.1:8080/pull/42", "abcdef1"},
		{42, "http://169.254.169.254/latest/meta-data", "abcdef1"},
		{42, "http://10.0.0.1/pull/42", "abcdef1"},
		{42, "ftp://github.com/pull/42", "abcdef1"},
		{42, "https://localhost../pull/1", "abcdef1"},
		{42, "https://127.0.0.1../pull/1", "abcdef1"},
		{42, "https://github.com../pull/1", "abcdef1"},
		{42, "https://2130706433/pull/1", "abcdef1"},
		{42, "https://2852039166/pull/1", "abcdef1"},
		{42, "https://0x7f000001/pull/1", "abcdef1"},
		{42, "https://0177.0.0.1/pull/1", "abcdef1"},
		{42, "https://127.1/pull/1", "abcdef1"},
		{42, "https://[::1]/pull/1", "abcdef1"},
	}
	for _, tc := range bad {
		if err := teambot.ValidatePRReceipt(tc.num, tc.url, tc.sha); err == nil {
			t.Fatalf("expected error for PR receipt %+v", tc)
		}
	}

	// V0.3 hardening regressions: CGNAT / internal / single-label hosts, YAML secrets, and conflict_handoff dependency failure.
	for _, host := range []string{"100.64.0.1", "198.18.0.1", "postgres", "redis", "api.svc.cluster.local", "db.internal"} {
		if _, err := teambot.BuildAndValidateEgressAllowlist([]string{host}, "", ""); err == nil {
			t.Fatalf("expected custom egress host %q to be rejected", host)
		}
	}
	if !teambot.DetectPlaintextSecret("password: \"mysecret123\"\n") || !teambot.DetectPlaintextSecret("api_key: custom-secret-val\n") {
		t.Fatalf("expected YAML plaintext secrets to be detected")
	}
	sched := teambot.ComputeQueueSchedule([]teambot.SchedulableJob{
		{ID: "parent-conflict", Status: "conflict_handoff", Priority: "normal"},
		{ID: "child-queued", Status: "queued", Priority: "normal", DependsOnJobID: "parent-conflict"},
	}, nil)
	if len(sched) != 1 || sched[0].BlockedReason != "dependency_failed" {
		t.Fatalf("conflict_handoff dependent schedule = %+v, want dependency_failed", sched)
	}
}
