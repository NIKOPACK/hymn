package filelane_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/filelane"
)

func TestNormalizePath(t *testing.T) {
	t.Parallel()

	valid := []struct {
		in   string
		want string
	}{
		{"src/pay/refund.ts", "src/pay/refund.ts"},
		{"  src/pay/  ", "src/pay/"},
		{"src/pay/*", "src/pay/*"},
		{"src/pay/**", "src/pay/**"},
		{"*.ts", "*.ts"},
		{"apps/server/internal/api/*.go", "apps/server/internal/api/*.go"},
	}
	for _, tc := range valid {
		got, err := filelane.NormalizePath(tc.in)
		if err != nil {
			t.Fatalf("NormalizePath(%q) unexpected err = %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("NormalizePath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	invalid := []string{
		"",
		"   ",
		".",
		"..",
		"../secret",
		"src/../secret.ts",
		"src/./refund.ts",
		"/etc/passwd",
		"src\\pay\\refund.ts",
		"src/pay//refund.ts",
		"src/pay\x00.ts",
		"src/pay\n.ts",
		"src/pay;rm -rf /",
		"src/pay$(whoami)",
		"src/[unclosed",
		strings.Repeat("a", filelane.MaxPathLen+1),
	}
	for _, bad := range invalid {
		if got, err := filelane.NormalizePath(bad); err == nil {
			t.Fatalf("NormalizePath(%q) = %q, want error", bad, got)
		}
	}
}

func TestNormalizePaths(t *testing.T) {
	t.Parallel()

	if _, err := filelane.NormalizePaths(nil); err == nil {
		t.Fatal("expected empty NormalizePaths to fail")
	}

	tooMany := make([]string, filelane.MaxPathsPerClaim+1)
	for i := range tooMany {
		tooMany[i] = "src/file.ts"
	}
	if _, err := filelane.NormalizePaths(tooMany); err == nil {
		t.Fatal("expected >64 paths to fail")
	}

	got, err := filelane.NormalizePaths([]string{"src/z.ts", "src/a.ts", " src/a.ts "})
	if err != nil {
		t.Fatalf("NormalizePaths() err = %v", err)
	}
	want := []string{"src/a.ts", "src/z.ts"}
	if !slices.Equal(got, want) {
		t.Fatalf("NormalizePaths() = %v, want %v", got, want)
	}
}

func TestPathsOverlap(t *testing.T) {
	t.Parallel()

	cases := []struct {
		a    string
		b    string
		want bool
	}{
		{"src/pay/refund.ts", "src/pay/refund.ts", true},
		{"src/pay/", "src/pay/refund.ts", true},
		{"src/pay", "src/pay/refund.ts", true},
		{"src/pay", "src/payment.ts", false},
		{"src/pay/", "src/payment.ts", false},
		{"src/**", "src/a/b.ts", true},
		{"src/**", "src/a/**", true},
		{"src/*", "src/a/b.ts", false},
		{"src/foo.ts", "src/*/bar.ts", false},
		{"src/*/", "src/auth/login.ts", true},
		{"src/*", "src/a.ts", true},
		{"src/*.go", "src/handler.go", true},
		{"src/*.go", "src/handler.ts", false},
		{"*.ts", "*.go", false},
		{"*.ts", "refund.*", true},
		{"src/**/refund.ts", "src/pay/v2/refund.ts", true},
		{"docs/readme.md", "src/main.go", false},
		{"[甲乙].go", "[乙丙].go", true},
		{"[甲乙].go", "[丙丁].go", false},
	}
	for _, tc := range cases {
		if got := filelane.PathsOverlap(tc.a, tc.b); got != tc.want {
			t.Fatalf("PathsOverlap(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
		if gotRev := filelane.PathsOverlap(tc.b, tc.a); gotRev != tc.want {
			t.Fatalf("PathsOverlap(%q, %q) [symmetric] = %v, want %v", tc.b, tc.a, gotRev, tc.want)
		}
	}
}

func TestFindOverlapsAndAvoidanceHint(t *testing.T) {
	t.Parallel()

	overlaps := filelane.FindOverlaps(
		[]string{"src/pay/**", "docs/api.md"},
		[]string{"src/pay/refund.ts", "src/payment.ts", "src/pay/webhook.ts"},
	)
	want := []string{"src/pay/refund.ts", "src/pay/webhook.ts"}
	if !slices.Equal(overlaps, want) {
		t.Fatalf("FindOverlaps() = %v, want %v", overlaps, want)
	}

	warnHint := filelane.BuildAvoidanceHint("Alice", "claude_code", "feat/pay", "src/pay/refund.ts", "warning")
	if !strings.Contains(warnHint, "Alice") || !strings.Contains(warnHint, "src/pay/refund.ts") {
		t.Fatalf("unexpected warning hint: %q", warnHint)
	}
	hardHint := filelane.BuildAvoidanceHint("Alice", "codex", "feat/pay", "src/pay/refund.ts", "hard_block")
	if !strings.Contains(strings.ToUpper(hardHint), "HARD") || !strings.Contains(hardHint, "exclusive") {
		t.Fatalf("unexpected hard_block hint: %q", hardHint)
	}
}
