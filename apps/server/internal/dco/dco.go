// Package dco implements pure-Go Developer Certificate of Origin (DCO) commit sign-off verification.
package dco

import (
	"errors"
	"fmt"
	"net/mail"
	"strings"
)

// ErrInvalidBranchRef indicates a branch reference failed safe git/shell validation.
var ErrInvalidBranchRef = errors.New("dco: invalid branch reference")

// CommitInfo describes the minimal git commit fields required for DCO verification.
type CommitInfo struct {
	SHA         string
	AuthorName  string
	AuthorEmail string
	Message     string
	ParentCount int
}

// UnsignedCommit describes a commit missing a valid Signed-off-by trailer.
type UnsignedCommit struct {
	SHA         string `json:"sha"`
	AuthorName  string `json:"authorName"`
	AuthorEmail string `json:"authorEmail"`
	Subject     string `json:"subject"`
}

// Result summarizes a DCO verification pass across a set of commits.
type Result struct {
	Passed          bool
	TotalCommits    int
	SignedCount     int
	UnsignedCommits []UnsignedCommit
}

// CheckCommits verifies that every non-merge commit carries a valid Signed-off-by trailer.
func CheckCommits(commits []CommitInfo) Result {
	res := Result{
		Passed:          true,
		TotalCommits:    len(commits),
		UnsignedCommits: []UnsignedCommit{},
	}

	for _, c := range commits {
		if c.ParentCount > 1 || HasValidSignOff(c.Message) {
			res.SignedCount++
			continue
		}
		res.Passed = false
		res.UnsignedCommits = append(res.UnsignedCommits, UnsignedCommit{
			SHA:         strings.TrimSpace(c.SHA),
			AuthorName:  strings.TrimSpace(c.AuthorName),
			AuthorEmail: strings.TrimSpace(c.AuthorEmail),
			Subject:     extractSubject(c.Message),
		})
	}

	return res
}

// HasValidSignOff reports whether message ends with a trailer block containing a valid Signed-off-by trailer.
func HasValidSignOff(message string) bool {
	normalized := strings.ReplaceAll(message, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	lines := strings.Split(normalized, "\n")

	end := len(lines)
	for end > 0 && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	if end == 0 {
		return false
	}

	// Find the start of the last non-empty paragraph.
	paraStart := end
	for paraStart > 0 && strings.TrimSpace(lines[paraStart-1]) != "" {
		paraStart--
	}

	// Walk backwards through contiguous trailer lines at the tail of the last paragraph.
	for i := end - 1; i >= paraStart; i-- {
		trimmed := strings.TrimSpace(lines[i])
		key, val, ok := splitTrailerLine(trimmed)
		if !ok {
			break
		}
		if strings.EqualFold(key, "Signed-off-by") && isValidSignOffValue(val) {
			return true
		}
	}

	return false
}

// ValidateBranchRef ensures a git branch name contains no shell metacharacters or unsafe ref sequences.
func ValidateBranchRef(branch string) error {
	trimmed := strings.TrimSpace(branch)
	if trimmed == "" || trimmed != branch || len(trimmed) > 120 {
		return ErrInvalidBranchRef
	}
	if strings.HasPrefix(trimmed, "-") || strings.HasPrefix(trimmed, "/") || strings.HasSuffix(trimmed, "/") {
		return ErrInvalidBranchRef
	}
	if strings.HasPrefix(trimmed, ".") || strings.HasSuffix(trimmed, ".") || strings.HasSuffix(trimmed, ".lock") {
		return ErrInvalidBranchRef
	}
	if strings.Contains(trimmed, "..") || strings.Contains(trimmed, "//") || strings.Contains(trimmed, "@{") {
		return ErrInvalidBranchRef
	}
	for i := range len(trimmed) {
		ch := trimmed[i]
		isValid := (ch >= 'a' && ch <= 'z') ||
			(ch >= 'A' && ch <= 'Z') ||
			(ch >= '0' && ch <= '9') ||
			ch == '.' || ch == '_' || ch == '-' || ch == '/'
		if !isValid {
			return ErrInvalidBranchRef
		}
	}
	return nil
}

// RemediationCommand returns a shell-safe git rebase signoff command for baseBranch.
func RemediationCommand(baseBranch string) (string, error) {
	target := strings.TrimSpace(baseBranch)
	if target == "" {
		target = "main"
	} else if baseBranch != target {
		return "", ErrInvalidBranchRef
	}
	if err := ValidateBranchRef(target); err != nil {
		return "", err
	}
	return fmt.Sprintf("git rebase --signoff %s && git push --force-with-lease", target), nil
}

func extractSubject(message string) string {
	normalized := strings.ReplaceAll(message, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	for _, line := range strings.Split(normalized, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func splitTrailerLine(line string) (key, val string, ok bool) {
	colon := strings.IndexByte(line, ':')
	if colon <= 0 {
		return "", "", false
	}
	key = line[:colon]
	for i := range len(key) {
		ch := key[i]
		isLetter := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
		isDigit := ch >= '0' && ch <= '9'
		if i == 0 && !isLetter {
			return "", "", false
		}
		if !isLetter && !isDigit && ch != '-' {
			return "", "", false
		}
	}
	val = strings.TrimSpace(line[colon+1:])
	return key, val, true
}

func isValidSignOffValue(val string) bool {
	if val == "" {
		return false
	}
	openIdx := strings.IndexByte(val, '<')
	closeIdx := strings.LastIndexByte(val, '>')
	if openIdx < 0 || closeIdx <= openIdx {
		return false
	}
	addr, err := mail.ParseAddress(val)
	if err != nil {
		return false
	}
	if strings.TrimSpace(addr.Name) == "" {
		return false
	}
	local, domain, hasAt := strings.Cut(strings.TrimSpace(addr.Address), "@")
	if !hasAt || local == "" || domain == "" || strings.ContainsAny(addr.Address, " \t\r\n") {
		return false
	}
	return true
}
