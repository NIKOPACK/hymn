package workspace_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/workspace"
)

func TestSanitizeSnapshotPayloadStripsAllSecretsAndCredentials(t *testing.T) {
	t.Parallel()

	t3State := map[string]any{
		"threadId": "thread-42",
		"summary":  "Debugged oauth flow with OPENAI_API_KEY=sk-secret-inline and CODER_SESSION_TOKEN=tok-123",
		"isOwner":  true,
		"roles":    []string{"Admin"},
		"acl":      map[string]any{"/team/resources/prod": "manage"},
		"env": map[string]any{
			"ANTHROPIC_API_KEY":   "sk-ant-real-secret",
			"OPENAI_API_KEY":      "sk-openai-real-secret",
			"LITELLM_VIRTUAL_KEY": "sk-virt-creator-secret",
			"DATABASE_URL":        "postgres://admin:superpass@db:5432/prod",
			"CODER_SESSION_TOKEN": "coder-tok-999",
			"SSH_PRIVATE_KEY":     "-----BEGIN OPENSSH PRIVATE KEY-----\nabc\n-----END OPENSSH PRIVATE KEY-----",
			"AUTHORIZATION":       "Bearer super-secret",
			"CUSTOM_SECRET":       "dont-leak-me",
			"CUSTOM_TOKEN":        "tok-secret",
			"DB_PASSWORD":         "pg-secret",
			"API_CREDENTIAL":      "cred-secret",
			"GOENV":               "development",
		},
		"referencedFiles": []string{
			"src/main.go",
			"~/.claude/auth.json",
			"~/.codex/config.json",
			"~/.ssh/id_ed25519",
			"/home/coder/.claude/credentials.json",
			"/home/coder/.codex/auth.json",
			".env.local",
			".netrc",
			"README.md",
		},
		"pemSnippet": "-----BEGIN RSA PRIVATE KEY-----\nMIIE...\n-----END RSA PRIVATE KEY-----",
	}
	rawT3, err := json.Marshal(t3State)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}

	res, err := workspace.SanitizeSnapshotPayload(workspace.SanitizeSnapshotInput{
		DirtyDiffSummary: strings.Join([]string{
			"diff --git a/main.go b/main.go",
			"+const env = \"ok\"",
			"+DATABASE_URL=postgres://user:pass@prod/app",
			"+LITELLM_VIRTUAL_KEY=sk-virt-inline",
			"+cat ~/.claude/auth.json",
			"-----BEGIN OPENSSH PRIVATE KEY-----",
			"b3BlbnNzaC1rZXktdjE=",
			"-----END OPENSSH PRIVATE KEY-----",
		}, "\n"),
		UntrackedFiles: []string{
			"notes.md",
			"~/.claude/auth.json",
			".claude/settings.json",
			"~/.codex/auth.json",
			".codex/state.json",
			"~/.ssh/id_rsa",
			".ssh/id_ed25519",
			".env",
			".env.local",
			".netrc",
			"apps/api/handler.go",
		},
		CachePaths: []string{
			"/home/coder/.cache/go-build",
			"/home/coder/.ssh",
			"/home/coder/.claude",
			"/home/coder/.codex",
			"/home/coder/.pnpm-store",
		},
		T3StateJSON: rawT3,
		SizeBytes:   42 * 1024 * 1024,
	})
	if err != nil {
		t.Fatalf("SanitizeSnapshotPayload() error = %v", err)
	}

	if !slices.Equal(res.UntrackedFiles, []string{"notes.md", "apps/api/handler.go"}) {
		t.Fatalf("UntrackedFiles = %v, want only non-secret files", res.UntrackedFiles)
	}
	if !slices.Equal(res.CachePaths, []string{"/home/coder/.cache/go-build", "/home/coder/.pnpm-store"}) {
		t.Fatalf("CachePaths = %v, want only safe cache paths", res.CachePaths)
	}

	stateStr := string(res.SanitizedT3StateJSON)
	for _, forbidden := range []string{
		"sk-ant-real-secret",
		"sk-openai-real-secret",
		"sk-virt-creator-secret",
		"superpass",
		"coder-tok-999",
		"super-secret",
		"dont-leak-me",
		"tok-secret",
		"pg-secret",
		"cred-secret",
		"sk-secret-inline",
		"tok-123",
		"~/.claude",
		"~/.codex",
		"~/.ssh",
		".env.local",
		".netrc",
		"MIIE...",
		"isOwner",
		"Admin",
	} {
		if strings.Contains(stateStr, forbidden) {
			t.Fatalf("SanitizedT3StateJSON leaked %q: %s", forbidden, stateStr)
		}
		if strings.Contains(res.DirtyDiffSummary, forbidden) {
			t.Fatalf("DirtyDiffSummary leaked %q: %s", forbidden, res.DirtyDiffSummary)
		}
	}
	if !strings.Contains(stateStr, "thread-42") || !strings.Contains(stateStr, "development") || !strings.Contains(stateStr, "src/main.go") {
		t.Fatalf("expected safe T3 state preserved, got: %s", stateStr)
	}
	if len(res.StrippedSecretPaths) == 0 {
		t.Fatalf("expected strippedSecretPaths audit entries, got empty")
	}
	for _, stripped := range res.StrippedSecretPaths {
		if strings.Contains(stripped, "superpass") || strings.Contains(stripped, "sk-ant-real-secret") {
			t.Fatalf("strippedSecretPaths must record key/path names only, never values: %q", stripped)
		}
	}
}

func TestSanitizeSnapshotPayloadSizeBudget(t *testing.T) {
	t.Parallel()

	_, err := workspace.SanitizeSnapshotPayload(workspace.SanitizeSnapshotInput{
		SizeBytes: workspace.MaxSnapshotSizeBytes + 1,
	})
	if !errors.Is(err, workspace.ErrSnapshotTooLarge) {
		t.Fatalf("oversized snapshot err = %v, want ErrSnapshotTooLarge", err)
	}

	_, err = workspace.SanitizeSnapshotPayload(workspace.SanitizeSnapshotInput{
		SizeBytes: -1,
	})
	if !errors.Is(err, workspace.ErrInvalidSnapshotPayload) {
		t.Fatalf("negative size snapshot err = %v, want ErrInvalidSnapshotPayload", err)
	}

	_, err = workspace.SanitizeSnapshotPayload(workspace.SanitizeSnapshotInput{
		T3StateJSON: []byte(`{invalid-json`),
	})
	if !errors.Is(err, workspace.ErrInvalidSnapshotPayload) {
		t.Fatalf("malformed json err = %v, want ErrInvalidSnapshotPayload", err)
	}
}

func TestSanitizeSnapshotPayloadBearerJSONAndMultiWordPaths(t *testing.T) {
	t.Parallel()

	t3Raw, err := json.Marshal(map[string]any{
		"threadId":     "thread-99",
		"headerNote":   "Authorization: Bearer sk-bearer-t3-secret-999",
		"inlineBearer": "curl -H 'Bearer sk-inline-bearer-token'",
		"command":      "cat .env.local",
		"claudeCmd":    "inspect ~/.claude/auth.json for format",
		"sshNote":      "never read `~/.ssh/id_ed25519` directly",
		"steps": []string{
			"run go test ./...",
			"open(\".env\")",
		},
	})
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}

	diff := strings.Join([]string{
		"diff --git a/config.json b/config.json",
		`+"OPENAI_API_KEY": "sk-json-diff-secret-123"`,
		`+"DATABASE_URL": "postgres://admin:pg-json-pass@db.internal:5432/app"`,
		`+Authorization: Bearer sk-diff-bearer-secret-456`,
		`+open(".env")`,
		`+cat ` + "`~/.ssh/id_rsa`",
		`+const safe = "hello"`,
	}, "\n")

	res, err := workspace.SanitizeSnapshotPayload(workspace.SanitizeSnapshotInput{
		DirtyDiffSummary: diff,
		T3StateJSON:      t3Raw,
		SizeBytes:        1024,
	})
	if err != nil {
		t.Fatalf("SanitizeSnapshotPayload() error = %v", err)
	}

	stateStr := string(res.SanitizedT3StateJSON)
	for _, secret := range []string{
		"sk-bearer-t3-secret-999",
		"sk-inline-bearer-token",
		"sk-json-diff-secret-123",
		"pg-json-pass",
		"sk-diff-bearer-secret-456",
		".env.local",
		"~/.claude/auth.json",
		"~/.ssh/id_ed25519",
		".env",
		"~/.ssh/id_rsa",
	} {
		if strings.Contains(res.DirtyDiffSummary, secret) {
			t.Fatalf("DirtyDiffSummary leaked %q: %s", secret, res.DirtyDiffSummary)
		}
		if strings.Contains(stateStr, secret) {
			t.Fatalf("SanitizedT3StateJSON leaked %q: %s", secret, stateStr)
		}
	}
	if !strings.Contains(res.DirtyDiffSummary, `const safe = "hello"`) {
		t.Fatalf("expected safe diff line preserved, got: %s", res.DirtyDiffSummary)
	}
	if !strings.Contains(stateStr, "thread-99") || !strings.Contains(stateStr, "run go test ./...") {
		t.Fatalf("expected safe T3 state preserved, got: %s", stateStr)
	}
}

func TestUntrackedFileContentsAndRestoreBundle(t *testing.T) {
	t.Parallel()

	sanitized, err := workspace.SanitizeSnapshotPayload(workspace.SanitizeSnapshotInput{
		UntrackedFiles: []string{"notes.md", ".env.local", "src/helper.ts"},
		UntrackedFileContents: map[string]string{
			"notes.md":      "Bearer sk-secret-token-value\nsafe note\n",
			".env":          "OPENAI_API_KEY=sk-secret",
			"src/helper.ts": "export const ok = 42;\n",
		},
		SizeBytes: 128,
	})
	if err != nil {
		t.Fatalf("SanitizeSnapshotPayload() err = %v", err)
	}
	if _, leaked := sanitized.UntrackedFileContents[".env"]; leaked {
		t.Fatalf(".env content should have been stripped")
	}
	if strings.Contains(sanitized.UntrackedFileContents["notes.md"], "sk-secret-token-value") {
		t.Fatalf("secret in notes.md content was not redacted: %q", sanitized.UntrackedFileContents["notes.md"])
	}
	if sanitized.UntrackedFileContents["src/helper.ts"] != "export const ok = 42;\n" {
		t.Fatalf("safe file content = %q", sanitized.UntrackedFileContents["src/helper.ts"])
	}

	b64, err := workspace.EncodeSnapshotRestoreBundle(workspace.SnapshotRestoreBundle{
		SnapshotID:            "snap-1",
		BranchName:            "feat/handoff",
		CommitSHA:             "abc1234",
		UntrackedFiles:        sanitized.UntrackedFiles,
		UntrackedFileContents: sanitized.UntrackedFileContents,
		SanitizedT3State:      map[string]any{"summary": "continue"},
	})
	if err != nil || b64 == "" {
		t.Fatalf("EncodeSnapshotRestoreBundle() b64 len=%d err=%v", len(b64), err)
	}

	// Build an incompressible payload exceeding MaxSnapshotRestoreBundleB64Bytes and verify
	// EncodeSnapshotRestoreBundle fails honestly instead of silently dropping file contents or diffs.
	var incompressible strings.Builder
	state := uint64(0x9e3779b97f4a7c15)
	for range 60 * 1024 {
		state ^= state << 13
		state ^= state >> 7
		state ^= state << 17
		incompressible.WriteByte('a' + byte(state%26))
	}
	if _, err := workspace.EncodeSnapshotRestoreBundle(workspace.SnapshotRestoreBundle{
		SnapshotID:       "snap-oversized",
		BranchName:       "feat/handoff",
		DirtyDiffSummary: "diff --git a/a.go b/a.go\n+ok\n",
		UntrackedFileContents: map[string]string{
			"big.txt": incompressible.String(),
		},
	}); !errors.Is(err, workspace.ErrInvalidSnapshotPayload) {
		t.Fatalf("oversized EncodeSnapshotRestoreBundle() err = %v, want ErrInvalidSnapshotPayload", err)
	}
}

func TestStrippedSecretPathsNeverRecordRawDiffSecretAssignments(t *testing.T) {
	t.Parallel()

	const rawKey = "super-secret-assignment-val-999"
	res, err := workspace.SanitizeSnapshotPayload(workspace.SanitizeSnapshotInput{
		DirtyDiffSummary: strings.Join([]string{
			`+api_key="~/.ssh/id_rsa:` + rawKey + `"`,
			`+-----BEGIN PRIVATE KEY----- ~/.ssh/id_ed25519 ` + rawKey,
			`+-----END PRIVATE KEY-----`,
			`+const ok = true;`,
		}, "\n"),
		SizeBytes: 64,
	})
	if err != nil {
		t.Fatalf("SanitizeSnapshotPayload() err = %v", err)
	}
	if strings.Contains(res.DirtyDiffSummary, rawKey) {
		t.Fatalf("DirtyDiffSummary leaked %q: %s", rawKey, res.DirtyDiffSummary)
	}
	for _, stripped := range res.StrippedSecretPaths {
		if strings.Contains(stripped, rawKey) || strings.Contains(stripped, "=") || strings.Contains(stripped, "PRIVATE KEY") {
			t.Fatalf("StrippedSecretPaths leaked raw diff content: %q", stripped)
		}
	}

	npmrcRes, err := workspace.SanitizeSnapshotPayload(workspace.SanitizeSnapshotInput{
		DirtyDiffSummary: strings.Join([]string{
			"diff --git a/.npmrc b/.npmrc",
			"new file mode 100644",
			"--- /dev/null",
			"+++ b/.npmrc",
			"@@ -0,0 +1 @@",
			"+_auth=c2VjcmV0LXRva2VuCg==",
			"diff --git a/src/app.ts b/src/app.ts",
			"+export const clean = 1;",
		}, "\n"),
		SizeBytes: 64,
	})
	if err != nil {
		t.Fatalf("SanitizeSnapshotPayload(.npmrc) err = %v", err)
	}
	if strings.Contains(npmrcRes.DirtyDiffSummary, "_auth=") || strings.Contains(npmrcRes.DirtyDiffSummary, "c2VjcmV0") {
		t.Fatalf(".npmrc diff section body leaked: %s", npmrcRes.DirtyDiffSummary)
	}
	if !strings.Contains(npmrcRes.DirtyDiffSummary, "export const clean = 1;") {
		t.Fatalf("following clean diff section dropped: %s", npmrcRes.DirtyDiffSummary)
	}
}
