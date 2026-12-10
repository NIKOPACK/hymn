package gitadapter

import (
	"errors"
	"fmt"
	"strings"
)

var (
	// ErrInvalidBranch indicates a git branch name violates hygiene rules.
	ErrInvalidBranch = errors.New("gitadapter: invalid branch name")
	// ErrInvalidRepoURL indicates a repository remote URL failed validation.
	ErrInvalidRepoURL = errors.New("gitadapter: invalid repository URL")
)

// BuildTaskBranchName builds a deterministic branch name from task kind, sequence number, and title.
func BuildTaskBranchName(kind string, seqNumber int32, title string) string {
	prefix := "feat"
	switch kind {
	case "bug":
		prefix = "fix"
	case "doc":
		prefix = "docs"
	}

	slug := slugify(title)
	return fmt.Sprintf("%s/task-%d-%s", prefix, seqNumber, slug)
}

// BuildBugFixBranchName builds a deterministic AI fix branch name for a bug report.
func BuildBugFixBranchName(seqNumber int32, title string) string {
	return fmt.Sprintf("fix/bug-%d-%s", seqNumber, slugify(title))
}

// BuildArenaBranchName builds a deterministic Branch Arena exploration branch name.
func BuildArenaBranchName(topicID, label string) string {
	shortTopic := strings.ReplaceAll(strings.TrimSpace(topicID), "-", "")
	if len(shortTopic) > 8 {
		shortTopic = shortTopic[:8]
	}
	if shortTopic == "" {
		shortTopic = "topic"
	}
	return fmt.Sprintf("arena/%s-%s", shortTopic, slugify(label))
}

// BuildHybridBranchName builds a deterministic Hybrid Synthesis branch name.
func BuildHybridBranchName(topicID, label string) string {
	shortTopic := strings.ReplaceAll(strings.TrimSpace(topicID), "-", "")
	if len(shortTopic) > 8 {
		shortTopic = shortTopic[:8]
	}
	if shortTopic == "" {
		shortTopic = "topic"
	}
	return fmt.Sprintf("hybrid/%s-%s", shortTopic, slugify(label))
}

// BuildBotBranchName builds a deterministic async bot job branch name.
func BuildBotBranchName(botSlug, jobID, title string) string {
	cleanBot := slugify(botSlug)
	shortJob := strings.ReplaceAll(strings.TrimSpace(jobID), "-", "")
	if len(shortJob) > 8 {
		shortJob = shortJob[:8]
	}
	if shortJob == "" {
		shortJob = "job"
	}
	branch := fmt.Sprintf("bot/%s-%s-%s", cleanBot, shortJob, slugify(title))
	if len(branch) > 120 {
		branch = strings.TrimRight(branch[:120], "-.")
	}
	return branch
}

func slugify(raw string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
		if b.Len() >= 36 {
			break
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		return "work"
	}
	return slug
}

// ValidateBranchName verifies strict Git branch ref hygiene without shell interpolation risk.
func ValidateBranchName(branch string) error {
	trimmed := strings.TrimSpace(branch)
	if trimmed == "" || trimmed != branch || len(trimmed) > 120 {
		return ErrInvalidBranch
	}
	if strings.HasPrefix(trimmed, "-") || strings.HasPrefix(trimmed, "/") || strings.HasSuffix(trimmed, "/") {
		return ErrInvalidBranch
	}
	if strings.HasPrefix(trimmed, ".") || strings.HasSuffix(trimmed, ".") || strings.HasSuffix(trimmed, ".lock") {
		return ErrInvalidBranch
	}
	if strings.Contains(trimmed, "..") || strings.Contains(trimmed, "//") || strings.Contains(trimmed, "@{") {
		return ErrInvalidBranch
	}
	for i := range len(trimmed) {
		ch := trimmed[i]
		if !isBranchChar(ch) {
			return ErrInvalidBranch
		}
	}
	return nil
}

func isBranchChar(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') ||
		(ch >= 'A' && ch <= 'Z') ||
		(ch >= '0' && ch <= '9') ||
		ch == '.' || ch == '_' || ch == '-' || ch == '/'
}
