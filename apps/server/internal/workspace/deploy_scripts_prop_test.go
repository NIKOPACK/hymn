package workspace_test

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runGitInDir(t *testing.T, dir string, args ...string) string {
	t.Helper()
	full := append([]string{"-c", "user.name=Test", "-c", "user.email=test@hymn.test", "-c", "commit.gpgsign=false"}, args...)
	cmd := exec.Command("git", full...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func TestPropertySnapshotCaptureScriptScrubsSecretsAndNpmrc(t *testing.T) {
	t.Parallel()

	scriptPath, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "deploy", "coder", "hymn-my-desk", "hymn-snapshot-capture"))
	if err != nil {
		t.Fatalf("filepath.Abs err = %v", err)
	}

	const seed uint64 = 0x5c219701
	rng := rand.New(rand.NewPCG(seed, seed^0x4444))
	forbiddenNames := []string{".npmrc", ".pypirc", ".env", ".env.local", ".netrc"}

	for trial := range 12 {
		tmp := t.TempDir()
		wsDir := filepath.Join(tmp, "ws")
		logDir := filepath.Join(tmp, "log")
		if err := os.MkdirAll(wsDir, 0o755); err != nil {
			t.Fatalf("MkdirAll ws err = %v", err)
		}
		if err := os.MkdirAll(logDir, 0o755); err != nil {
			t.Fatalf("MkdirAll log err = %v", err)
		}

		runGitInDir(t, wsDir, "init")
		if err := os.WriteFile(filepath.Join(wsDir, "app.ts"), []byte("export const v = 1;\n"), 0o644); err != nil {
			t.Fatalf("write app.ts err = %v", err)
		}
		runGitInDir(t, wsDir, "add", "app.ts")
		runGitInDir(t, wsDir, "commit", "-m", "init")

		secretToken := "sk-" + propSnapToken(rng, 24)
		forbName := forbiddenNames[rng.IntN(len(forbiddenNames))]
		forbSecret := "forb_" + propSnapToken(rng, 20)
		if err := os.WriteFile(filepath.Join(wsDir, forbName), []byte("_auth="+forbSecret+"\n"), 0o600); err != nil {
			t.Fatalf("write forbidden file err = %v", err)
		}

		cleanUntracked := fmt.Sprintf("notes_%d.txt", trial)
		cleanMarker := fmt.Sprintf("safe_note_%d_%s", trial, propSnapToken(rng, 6))
		if err := os.WriteFile(filepath.Join(wsDir, cleanUntracked), []byte(cleanMarker+"\n"), 0o644); err != nil {
			t.Fatalf("write clean untracked err = %v", err)
		}

		dirtyBody := strings.Join([]string{
			fmt.Sprintf("export const v = %d;", trial+2),
			"const auth = 'Bearer " + secretToken + "';",
			"const k = `OPENAI_API_KEY=" + secretToken + "`;",
			"-----BEGIN PRIVATE KEY-----",
			"MIIEvQIBADANBgkqhkiG9w0BAQEFAASCBKcwggSjSecretPEMBody" + secretToken,
			"-----END PRIVATE KEY-----",
		}, "\n") + "\n"
		if err := os.WriteFile(filepath.Join(wsDir, "app.ts"), []byte(dirtyBody), 0o644); err != nil {
			t.Fatalf("write dirty app.ts err = %v", err)
		}

		t3State := map[string]any{
			"threadId": fmt.Sprintf("t3-%d", trial),
			"apiKey":   secretToken,
			"notes":    "Bearer " + secretToken,
		}
		t3Raw, _ := json.Marshal(t3State)
		t3File := filepath.Join(logDir, "t3-state.json")
		if err := os.WriteFile(t3File, t3Raw, 0o600); err != nil {
			t.Fatalf("write t3-state err = %v", err)
		}

		cmd := exec.Command("bash", scriptPath)
		cmd.Env = append(os.Environ(),
			"HYMN_WORKSPACE_DIR="+wsDir,
			"T3_RESTORE_STATE_FILE="+t3File,
		)
		outBytes, runErr := cmd.CombinedOutput()
		if runErr != nil {
			t.Fatalf("trial=%d: script failed: %v\n%s", trial, runErr, string(outBytes))
		}
		outStr := string(outBytes)

		var parsed struct {
			BranchName            string            `json:"branchName"`
			CommitSHA             string            `json:"commitSha"`
			DirtyDiffSummary      string            `json:"dirtyDiffSummary"`
			UntrackedFiles        []string          `json:"untrackedFiles"`
			UntrackedFileContents map[string]string `json:"untrackedFileContents"`
			T3State               map[string]any    `json:"t3State"`
		}
		if err := json.Unmarshal(outBytes, &parsed); err != nil {
			t.Fatalf("trial=%d: invalid JSON output: %v\n%s", trial, err, outStr)
		}

		for _, secret := range []string{secretToken, forbSecret, "SecretPEMBody"} {
			if strings.Contains(outStr, secret) {
				t.Fatalf("trial=%d: output leaked secret %q:\n%s", trial, secret, outStr)
			}
		}
		for _, uf := range parsed.UntrackedFiles {
			if uf == forbName {
				t.Fatalf("trial=%d: forbidden file %q listed in untrackedFiles", trial, forbName)
			}
		}
		if _, leaked := parsed.UntrackedFileContents[forbName]; leaked {
			t.Fatalf("trial=%d: forbidden file %q present in untrackedFileContents", trial, forbName)
		}
		if !strings.Contains(parsed.UntrackedFileContents[cleanUntracked], cleanMarker) {
			t.Fatalf("trial=%d: clean untracked file content missing %q", trial, cleanMarker)
		}
	}
}

func TestPropertyDeskInitRestoreMarkerAndCustomDirs(t *testing.T) {
	t.Parallel()

	initPath, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "deploy", "coder", "hymn-my-desk", "hymn-desk-init.sh"))
	if err != nil {
		t.Fatalf("filepath.Abs err = %v", err)
	}
	initBytes, err := os.ReadFile(initPath)
	if err != nil {
		t.Fatalf("ReadFile hymn-desk-init.sh err = %v", err)
	}
	src := string(initBytes)
	const startMarker = "  node - <<'EOF'\n"
	const endMarker = "\nEOF\nfi\n\n# Start T3 Code"
	startIdx := strings.Index(src, startMarker)
	if startIdx < 0 {
		t.Fatalf("could not locate restore node block start in hymn-desk-init.sh")
	}
	rest := src[startIdx+len(startMarker):]
	endIdx := strings.Index(rest, "\nEOF")
	if endIdx < 0 {
		t.Fatalf("could not locate restore node block end in hymn-desk-init.sh")
	}
	_ = endMarker
	nodeScript := rest[:endIdx]

	forbiddenFiles := []string{".npmrc", ".pypirc", ".env", ".env.prod"}

	for idx := range 4 {
		validCommit := (idx & 1) == 0
		cleanPatch := (idx & 2) == 0

		tmp := t.TempDir()
		customLogDir := filepath.Join(tmp, fmt.Sprintf("custom-log-%d", idx))
		customWsDir := filepath.Join(tmp, fmt.Sprintf("custom-ws-%d", idx))
		if err := os.MkdirAll(customLogDir, 0o755); err != nil {
			t.Fatalf("MkdirAll log err = %v", err)
		}
		if err := os.MkdirAll(customWsDir, 0o755); err != nil {
			t.Fatalf("MkdirAll ws err = %v", err)
		}

		runGitInDir(t, customWsDir, "init")
		if err := os.WriteFile(filepath.Join(customWsDir, "tracked.txt"), []byte("line-one\n"), 0o644); err != nil {
			t.Fatalf("write tracked.txt err = %v", err)
		}
		runGitInDir(t, customWsDir, "add", "tracked.txt")
		runGitInDir(t, customWsDir, "commit", "-m", "base")
		headSHA := runGitInDir(t, customWsDir, "rev-parse", "HEAD")

		// Modify tracked.txt cleanly or conflictingly depending on cleanPatch.
		var diffText string
		if cleanPatch {
			diffText = strings.Join([]string{
				"diff --git a/tracked.txt b/tracked.txt",
				"--- a/tracked.txt",
				"+++ b/tracked.txt",
				"@@ -1 +1,2 @@",
				" line-one",
				"+line-two",
			}, "\n") + "\n"
		} else {
			diffText = strings.Join([]string{
				"diff --git a/tracked.txt b/tracked.txt",
				"--- a/tracked.txt",
				"+++ b/tracked.txt",
				"@@ -1 +1 @@",
				"-nonexistent-context-line",
				"+broken-patch-line",
			}, "\n") + "\n"
		}

		targetSHA := headSHA
		if !validCommit {
			targetSHA = "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"
		}

		forb := forbiddenFiles[idx%len(forbiddenFiles)]
		bundle := map[string]any{
			"snapshotId":       fmt.Sprintf("snap-%d", idx),
			"commitSha":        targetSHA,
			"dirtyDiffSummary": diffText,
			"untrackedFileContents": map[string]string{
				"safe/repro.txt": "restored-content\n",
				forb:             "SECRET=123\n",
			},
			"handoffNote": "Check restore status",
		}
		rawBundle, _ := json.Marshal(bundle)
		var gzBuf bytes.Buffer
		gw := gzip.NewWriter(&gzBuf)
		_, _ = gw.Write(rawBundle)
		_ = gw.Close()
		b64 := base64.StdEncoding.EncodeToString(gzBuf.Bytes())

		cmd := exec.Command("node", "-e", nodeScript)
		cmd.Env = append(os.Environ(),
			"HYMN_LOG_DIR="+customLogDir,
			"HYMN_WORKSPACE_DIR="+customWsDir,
			fmt.Sprintf("HYMN_CLONED_FROM_SNAPSHOT_ID=snap-%d", idx),
			"HYMN_SNAPSHOT_BUNDLE_B64="+b64,
		)
		out, runErr := cmd.CombinedOutput()
		if runErr != nil {
			t.Fatalf("case=%d (validCommit=%v cleanPatch=%v): node failed: %v\n%s", idx, validCommit, cleanPatch, runErr, string(out))
		}

		restoredMarker := filepath.Join(customLogDir, fmt.Sprintf("snapshot-snap-%d.restored", idx))
		failedMarker := filepath.Join(customLogDir, fmt.Sprintf("snapshot-snap-%d.failed.json", idx))
		_, errRestored := os.Stat(restoredMarker)
		_, errFailed := os.Stat(failedMarker)

		wantSuccess := validCommit && cleanPatch
		if wantSuccess {
			if errRestored != nil || errFailed == nil {
				t.Fatalf("case=%d: want .restored present and .failed.json absent (errRestored=%v errFailed=%v)", idx, errRestored, errFailed)
			}
		} else {
			if errRestored == nil || errFailed != nil {
				t.Fatalf("case=%d: want .restored absent and .failed.json present (errRestored=%v errFailed=%v)", idx, errRestored, errFailed)
			}
		}

		if _, err := os.Stat(filepath.Join(customWsDir, forb)); err == nil {
			t.Fatalf("case=%d: forbidden file %q should never be restored", idx, forb)
		}
		if body, err := os.ReadFile(filepath.Join(customWsDir, "safe", "repro.txt")); err != nil || string(body) != "restored-content\n" {
			t.Fatalf("case=%d: safe/repro.txt missing or mismatched in customWsDir: %v", idx, err)
		}
	}
}
