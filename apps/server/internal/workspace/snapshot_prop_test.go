package workspace_test

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/workspace"
)

func propSnapToken(rng *rand.Rand, n int) string {
	const alpha = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	var b strings.Builder
	b.Grow(n)
	for range n {
		b.WriteByte(alpha[rng.IntN(len(alpha))])
	}
	return b.String()
}

func TestPropertySnapshotStrippedPathsNeverLeakSecrets(t *testing.T) {
	t.Parallel()

	const seed uint64 = 0x5aa91001
	rng := rand.New(rand.NewPCG(seed, seed^0x5555))
	credPaths := []string{".env", ".env.local", "~/.ssh/id_rsa", "~/.ssh/id_ed25519", "~/.claude/auth.json", ".npmrc"}
	envKeys := []string{"API_KEY", "SECRET_TOKEN", "OPENAI_API_KEY", "DATABASE_URL", "AWS_SECRET"}

	for trial := range 100 {
		secretVal := "sec-" + propSnapToken(rng, 20)
		cred := credPaths[rng.IntN(len(credPaths))]
		key := envKeys[rng.IntN(len(envKeys))]

		var diffLines []string
		switch trial % 3 {
		case 0:
			diffLines = append(diffLines, fmt.Sprintf(`+%s="%s:%s"`, key, cred, secretVal))
		case 1:
			diffLines = append(diffLines,
				fmt.Sprintf("+-----BEGIN PRIVATE KEY----- %s %s", cred, secretVal),
				"+MIIEvQIBADANBgkqhkiG9w0BAQEFAASCBKcwggSjAgEAAoIBAQC",
				"+-----END PRIVATE KEY-----",
			)
		default:
			diffLines = append(diffLines, fmt.Sprintf("+Authorization: Bearer %s (%s)", secretVal, cred))
		}
		diffLines = append(diffLines, fmt.Sprintf("+const marker_%d = true;", trial))

		res, err := workspace.SanitizeSnapshotPayload(workspace.SanitizeSnapshotInput{
			DirtyDiffSummary: strings.Join(diffLines, "\n"),
			SizeBytes:        128,
		})
		if err != nil {
			t.Fatalf("trial=%d: SanitizeSnapshotPayload err = %v", trial, err)
		}
		if strings.Contains(res.DirtyDiffSummary, secretVal) {
			t.Fatalf("trial=%d: DirtyDiffSummary leaked secret %q", trial, secretVal)
		}
		for _, stripped := range res.StrippedSecretPaths {
			if strings.Contains(stripped, secretVal) || strings.Contains(stripped, "=") || strings.Contains(stripped, "PRIVATE KEY") {
				t.Fatalf("trial=%d: StrippedSecretPaths leaked raw diff fragment: %q", trial, stripped)
			}
		}
	}
}

func TestPropertySnapshotDiscardsForbiddenDiffSections(t *testing.T) {
	t.Parallel()

	const seed uint64 = 0x5aa91002
	rng := rand.New(rand.NewPCG(seed, seed^0x7777))
	forbiddenFiles := []string{".npmrc", ".pypirc", ".env", ".env.local", ".netrc", "config/id_ed25519"}

	for trial := range 100 {
		secretToken := "tok_" + propSnapToken(rng, 24)
		forb := forbiddenFiles[rng.IntN(len(forbiddenFiles))]
		cleanPath := fmt.Sprintf("src/mod_%s.ts", propSnapToken(rng, 8))
		cleanLine := fmt.Sprintf("+export const tag_%d = %q;", trial, "ok_"+propSnapToken(rng, 6))

		sections := []string{
			strings.Join([]string{
				fmt.Sprintf("diff --git a/%s b/%s", forb, forb),
				"new file mode 100644",
				fmt.Sprintf("--- a/%s", forb),
				fmt.Sprintf("+++ b/%s", forb),
				"@@ -0,0 +1,2 @@",
				"+_auth=" + secretToken,
				"+password=" + secretToken,
			}, "\n"),
			strings.Join([]string{
				fmt.Sprintf("diff --git a/%s b/%s", cleanPath, cleanPath),
				fmt.Sprintf("--- a/%s", cleanPath),
				fmt.Sprintf("+++ b/%s", cleanPath),
				"@@ -1 +1 @@",
				cleanLine,
			}, "\n"),
		}
		if rng.IntN(2) == 1 {
			sections[0], sections[1] = sections[1], sections[0]
		}

		res, err := workspace.SanitizeSnapshotPayload(workspace.SanitizeSnapshotInput{
			DirtyDiffSummary: strings.Join(sections, "\n"),
			SizeBytes:        256,
		})
		if err != nil {
			t.Fatalf("trial=%d: SanitizeSnapshotPayload err = %v", trial, err)
		}
		if strings.Contains(res.DirtyDiffSummary, secretToken) || strings.Contains(res.DirtyDiffSummary, "_auth=") {
			t.Fatalf("trial=%d: forbidden diff section leaked into summary: %s", trial, res.DirtyDiffSummary)
		}
		if !strings.Contains(res.DirtyDiffSummary, cleanLine) {
			t.Fatalf("trial=%d: clean diff section lost %q from summary: %s", trial, cleanLine, res.DirtyDiffSummary)
		}
	}
}
