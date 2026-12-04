package dco_test

import (
	"errors"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/dco"
)

func TestCheckCommits(t *testing.T) {
	t.Parallel()

	t.Run("passes valid signoff trailers including case-insensitivity CRLF and multiple trailers", func(t *testing.T) {
		t.Parallel()

		commits := []dco.CommitInfo{
			{
				SHA:         "1111111",
				AuthorName:  "Alice",
				AuthorEmail: "alice@example.com",
				Message:     "feat: initial commit\n\nSigned-off-by: Alice <alice@example.com>",
				ParentCount: 1,
			},
			{
				SHA:         "2222222",
				AuthorName:  "Bob",
				AuthorEmail: "bob@example.com",
				Message:     "fix: windows line endings\r\n\r\nBody paragraph explaining fix.\r\n\r\nsigned-off-by: Bob <bob@example.com>\r\nCo-authored-by: Alice <alice@example.com>\r\nSigned-off-by: Carol <carol@example.com>\r\n",
				ParentCount: 1,
			},
			{
				SHA:         "3333333",
				AuthorName:  "GitHub",
				AuthorEmail: "noreply@github.com",
				Message:     "Merge branch 'main' into feat/login",
				ParentCount: 2,
			},
		}

		res := dco.CheckCommits(commits)
		if !res.Passed {
			t.Fatalf("Passed = false, want true; unsigned = %+v", res.UnsignedCommits)
		}
		if res.TotalCommits != 3 || res.SignedCount != 3 || len(res.UnsignedCommits) != 0 {
			t.Fatalf("unexpected result: %+v", res)
		}
	})

	t.Run("rejects missing, non-tail, missing angle brackets, empty name, and invalid email", func(t *testing.T) {
		t.Parallel()

		commits := []dco.CommitInfo{
			{
				SHA:         "aaa1111",
				AuthorName:  "Alice",
				AuthorEmail: "alice@example.com",
				Message:     "feat: forgot signoff",
				ParentCount: 1,
			},
			{
				SHA:         "bbb2222",
				AuthorName:  "Bob",
				AuthorEmail: "bob@example.com",
				Message:     "feat: buried signoff\n\nSigned-off-by: Bob <bob@example.com>\n\nTrailing non-trailer paragraph.",
				ParentCount: 1,
			},
			{
				SHA:         "ccc3333",
				AuthorName:  "Carol",
				AuthorEmail: "carol@example.com",
				Message:     "feat: no angle brackets\n\nSigned-off-by: Carol carol@example.com",
				ParentCount: 1,
			},
			{
				SHA:         "ddd4444",
				AuthorName:  "Dave",
				AuthorEmail: "dave@example.com",
				Message:     "feat: empty name\n\nSigned-off-by: <dave@example.com>",
				ParentCount: 1,
			},
			{
				SHA:         "eee5555",
				AuthorName:  "Eve",
				AuthorEmail: "eve@example.com",
				Message:     "feat: bad email\n\nSigned-off-by: Eve <not-an-email>",
				ParentCount: 1,
			},
			{
				SHA:         "fff6666",
				AuthorName:  "Frank",
				AuthorEmail: "frank@example.com",
				Message:     "feat: valid one\n\nSigned-off-by: Frank <frank@example.com>",
				ParentCount: 1,
			},
		}

		res := dco.CheckCommits(commits)
		if res.Passed {
			t.Fatalf("Passed = true, want false")
		}
		if res.TotalCommits != 6 || res.SignedCount != 1 || len(res.UnsignedCommits) != 5 {
			t.Fatalf("unexpected counts: %+v", res)
		}
		if res.UnsignedCommits[0].SHA != "aaa1111" || res.UnsignedCommits[0].Subject != "feat: forgot signoff" {
			t.Fatalf("unexpected first unsigned commit: %+v", res.UnsignedCommits[0])
		}
	})

	t.Run("empty commit slice reports 0 unsigned", func(t *testing.T) {
		t.Parallel()

		res := dco.CheckCommits(nil)
		if !res.Passed || res.TotalCommits != 0 || res.SignedCount != 0 {
			t.Fatalf("unexpected result for empty commits: %+v", res)
		}
	})
}

func TestRemediationCommandSafety(t *testing.T) {
	t.Parallel()

	cmd, err := dco.RemediationCommand("main")
	if err != nil {
		t.Fatalf("RemediationCommand(main) err = %v", err)
	}
	if cmd != "git rebase --signoff main && git push --force-with-lease" {
		t.Fatalf("cmd = %q", cmd)
	}

	defCmd, err := dco.RemediationCommand("")
	if err != nil || defCmd != "git rebase --signoff main && git push --force-with-lease" {
		t.Fatalf("RemediationCommand('') = %q, err = %v", defCmd, err)
	}

	unsafe := []string{
		"main; rm -rf /",
		"main && id",
		"$(whoami)",
		"main`id`",
		"feat/../main",
		"-c core.sshCommand=evil",
		"main ",
	}
	for _, bad := range unsafe {
		if _, err := dco.RemediationCommand(bad); !errors.Is(err, dco.ErrInvalidBranchRef) {
			t.Fatalf("RemediationCommand(%q) err = %v, want ErrInvalidBranchRef", bad, err)
		}
	}
}
