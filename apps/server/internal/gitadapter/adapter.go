// Package gitadapter provides a thin GitAndIssueAdapter for GitHub, GitLab, and Forgejo.
package gitadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/modelauth"
)

// ErrSourceUnavailable indicates the upstream Git provider is unreachable or returned an error.
var ErrSourceUnavailable = errors.New("gitadapter: upstream source unavailable")

// ErrMergeConflict indicates an upstream merge failed due to a branch conflict or non-mergeable state.
var ErrMergeConflict = errors.New("gitadapter: merge conflict")

// Repository describes the minimal repository metadata needed by the Git adapter.
type Repository struct {
	ID            string
	Provider      string
	RemoteURL     string
	Owner         string
	RepoName      string
	DefaultBranch string
}

// SyncBookmark stores the incremental sync cursor and latest head SHA.
type SyncBookmark struct {
	LastSyncedEventCursor string
	LastCommitSHA         string
}

// SyncEvent represents one normalized issue or PR sync event from the upstream provider.
type SyncEvent struct {
	ExternalEventID string
	EventType       string
	ExternalIssueID string
	Title           string
	Description     string
	Kind            string
	Status          string
	PRURL           string
	PRStatus        string
	CursorValue     string
	CommitSHA       string
}

// SyncResult holds the new bookmark and normalized events returned by SyncSince.
type SyncResult struct {
	NewBookmark SyncBookmark
	Events      []SyncEvent
}

// BranchResult describes a created or already-existing remote branch.
type BranchResult struct {
	BranchName string
	CommitSHA  string
}

// MergeBranchResult describes a merged upstream branch or PR.
type MergeBranchResult struct {
	MergeCommitSHA string
	PRURL          string
}

// CommitInfo describes a commit retrieved when comparing two branches upstream.
type CommitInfo struct {
	SHA         string
	AuthorName  string
	AuthorEmail string
	Message     string
	ParentCount int
}

// Adapter defines thin upstream Git & issue operations across GitHub, GitLab, and Forgejo.
type Adapter interface {
	GetPullRequestReceipt(ctx context.Context, repo Repository, token string, number int32) (PullRequestReceipt, error)
	SyncSince(ctx context.Context, repo Repository, accessToken string, bookmark SyncBookmark) (SyncResult, error)
	CreateBranch(ctx context.Context, repo Repository, accessToken, baseBranch, baseCommitSHA, branchName string) (BranchResult, error)
	GetHeadCommitSHA(ctx context.Context, repo Repository, accessToken, branchName string) (string, error)
	MergeBranch(ctx context.Context, repo Repository, accessToken, baseBranch, headBranch, expectedHeadSHA, commitTitle string) (MergeBranchResult, error)
	ListBranchCommits(ctx context.Context, repo Repository, accessToken, baseBranch, headBranch string) ([]CommitInfo, error)
	ListChangedFiles(ctx context.Context, repo Repository, accessToken, baseBranch, headSHA string) ([]string, error)
}

// ValidateRepoURL validates a repository remote URL with SSRF and query/fragment protections.
func ValidateRepoURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("%w: remoteUrl is required", ErrInvalidRepoURL)
	}
	clean, err := modelauth.ValidateGatewayURL(trimmed)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidRepoURL, err)
	}
	return strings.TrimSuffix(clean, ".git"), nil
}

// HTTPAdapter implements Adapter against GitHub, GitLab, and Forgejo HTTP APIs.
type HTTPAdapter struct {
	client *http.Client
}

// NewHTTPAdapter constructs an HTTPAdapter with a bounded timeout and safe redirect checks.
func NewHTTPAdapter(client *http.Client) *HTTPAdapter {
	return &HTTPAdapter{client: modelauth.WrapHTTPClient(client, 5*time.Second, false)}
}

// SyncSince fetches issues/PRs and latest default branch commit since bookmark.
func (a *HTTPAdapter) SyncSince(
	ctx context.Context,
	repo Repository,
	accessToken string,
	bookmark SyncBookmark,
) (SyncResult, error) {
	switch repo.Provider {
	case "github":
		return a.syncGitHub(ctx, repo, accessToken, bookmark)
	case "gitlab":
		return a.syncGitLab(ctx, repo, accessToken, bookmark)
	case "forgejo":
		return a.syncForgejo(ctx, repo, accessToken, bookmark)
	default:
		return SyncResult{}, fmt.Errorf("%w: unsupported provider %q", ErrSourceUnavailable, repo.Provider)
	}
}

// CreateBranch creates branchName from baseCommitSHA (when non-empty) or baseBranch idempotently on the upstream provider.
func (a *HTTPAdapter) CreateBranch(
	ctx context.Context,
	repo Repository,
	accessToken string,
	baseBranch string,
	baseCommitSHA string,
	branchName string,
) (BranchResult, error) {
	if err := ValidateBranchName(branchName); err != nil {
		return BranchResult{}, err
	}
	baseCommitSHA = strings.TrimSpace(baseCommitSHA)
	if baseCommitSHA != "" {
		if strings.ContainsAny(baseCommitSHA, " \t\r\n/\\?#") {
			return BranchResult{}, ErrInvalidBranch
		}
	} else {
		if strings.TrimSpace(baseBranch) == "" {
			baseBranch = repo.DefaultBranch
		}
		if err := ValidateBranchName(baseBranch); err != nil {
			return BranchResult{}, err
		}
	}

	switch repo.Provider {
	case "github":
		return a.createGitHubBranch(ctx, repo, accessToken, baseBranch, baseCommitSHA, branchName)
	case "gitlab":
		return a.createGitLabBranch(ctx, repo, accessToken, baseBranch, baseCommitSHA, branchName)
	case "forgejo":
		return a.createForgejoBranch(ctx, repo, accessToken, baseBranch, baseCommitSHA, branchName)
	default:
		return BranchResult{}, fmt.Errorf("%w: unsupported provider %q", ErrSourceUnavailable, repo.Provider)
	}
}

// GetHeadCommitSHA resolves the current commit SHA of branchName on the upstream provider.
func (a *HTTPAdapter) GetHeadCommitSHA(ctx context.Context, repo Repository, accessToken, branchName string) (string, error) {
	if strings.TrimSpace(branchName) == "" {
		branchName = repo.DefaultBranch
	}
	if branchName == "" {
		branchName = "main"
	}
	if err := ValidateBranchName(branchName); err != nil {
		return "", err
	}
	switch repo.Provider {
	case "github":
		apiBase, err := githubAPIBase(repo.RemoteURL)
		if err != nil {
			return "", err
		}
		var refResp struct {
			Object struct {
				SHA string `json:"sha"`
			} `json:"object"`
		}
		refURL := fmt.Sprintf("%s/repos/%s/%s/git/ref/heads/%s", apiBase, url.PathEscape(repo.Owner), url.PathEscape(repo.RepoName), escapeRefSegments(branchName))
		if err := a.doJSON(ctx, http.MethodGet, refURL, accessToken, "Bearer", nil, &refResp); err != nil {
			return "", err
		}
		return refResp.Object.SHA, nil
	case "gitlab":
		origin, err := originFromRemote(repo.RemoteURL)
		if err != nil {
			return "", err
		}
		var branchResp struct {
			Commit struct {
				ID string `json:"id"`
			} `json:"commit"`
		}
		projectPath := url.PathEscape(repo.Owner + "/" + repo.RepoName)
		branchURL := fmt.Sprintf("%s/api/v4/projects/%s/repository/branches/%s", origin, projectPath, url.PathEscape(branchName))
		if err := a.doJSON(ctx, http.MethodGet, branchURL, accessToken, "Bearer", nil, &branchResp); err != nil {
			return "", err
		}
		return branchResp.Commit.ID, nil
	case "forgejo":
		origin, err := originFromRemote(repo.RemoteURL)
		if err != nil {
			return "", err
		}
		var branchResp struct {
			Commit struct {
				ID string `json:"id"`
			} `json:"commit"`
		}
		branchURL := fmt.Sprintf("%s/api/v1/repos/%s/%s/branches/%s", origin, url.PathEscape(repo.Owner), url.PathEscape(repo.RepoName), escapeRefSegments(branchName))
		if err := a.doJSON(ctx, http.MethodGet, branchURL, accessToken, "token", nil, &branchResp); err != nil {
			return "", err
		}
		return branchResp.Commit.ID, nil
	default:
		return "", fmt.Errorf("%w: unsupported provider %q", ErrSourceUnavailable, repo.Provider)
	}
}

// MergeBranch merges headBranch into baseBranch on the upstream provider, optionally pinning expectedHeadSHA.
func (a *HTTPAdapter) MergeBranch(ctx context.Context, repo Repository, accessToken, baseBranch, headBranch, expectedHeadSHA, commitTitle string) (MergeBranchResult, error) {
	if err := ValidateBranchName(baseBranch); err != nil {
		return MergeBranchResult{}, err
	}
	if err := ValidateBranchName(headBranch); err != nil {
		return MergeBranchResult{}, err
	}
	expectedHeadSHA = strings.TrimSpace(expectedHeadSHA)
	if expectedHeadSHA != "" {
		if err := ValidateBranchName(expectedHeadSHA); err != nil {
			return MergeBranchResult{}, err
		}
	}
	title := strings.TrimSpace(commitTitle)
	if title == "" {
		title = fmt.Sprintf("Merge %s into %s", headBranch, baseBranch)
	}
	switch repo.Provider {
	case "github":
		return a.mergeGitHubBranch(ctx, repo, accessToken, baseBranch, headBranch, expectedHeadSHA, title)
	case "gitlab":
		return a.mergeGitLabBranch(ctx, repo, accessToken, baseBranch, headBranch, expectedHeadSHA, title)
	case "forgejo":
		return a.mergeForgejoBranch(ctx, repo, accessToken, baseBranch, headBranch, expectedHeadSHA, title)
	default:
		return MergeBranchResult{}, fmt.Errorf("%w: unsupported provider %q", ErrSourceUnavailable, repo.Provider)
	}
}

// ListBranchCommits fetches commits on headBranch ahead of baseBranch from the upstream provider.
func (a *HTTPAdapter) ListBranchCommits(ctx context.Context, repo Repository, accessToken, baseBranch, headBranch string) ([]CommitInfo, error) {
	if strings.TrimSpace(baseBranch) == "" {
		baseBranch = repo.DefaultBranch
	}
	if strings.TrimSpace(baseBranch) == "" {
		baseBranch = "main"
	}
	if err := ValidateBranchName(baseBranch); err != nil {
		return nil, err
	}
	if err := ValidateBranchName(headBranch); err != nil {
		return nil, err
	}
	switch repo.Provider {
	case "github":
		return a.listGitHubBranchCommits(ctx, repo, accessToken, baseBranch, headBranch)
	case "gitlab":
		return a.listGitLabBranchCommits(ctx, repo, accessToken, baseBranch, headBranch)
	case "forgejo":
		return a.listForgejoBranchCommits(ctx, repo, accessToken, baseBranch, headBranch)
	default:
		return nil, fmt.Errorf("%w: unsupported provider %q", ErrSourceUnavailable, repo.Provider)
	}
}

type githubCommitItem struct {
	SHA    string `json:"sha"`
	Commit struct {
		Message string `json:"message"`
		Author  struct {
			Name  string `json:"name"`
			Email string `json:"email"`
		} `json:"author"`
	} `json:"commit"`
	Parents []struct {
		SHA string `json:"sha"`
	} `json:"parents"`
}

type githubCompareResponse struct {
	TotalCommits    int `json:"total_commits"`
	MergeBaseCommit struct {
		SHA string `json:"sha"`
	} `json:"merge_base_commit"`
	Commits []githubCommitItem `json:"commits"`
}

func (a *HTTPAdapter) listGitHubBranchCommits(ctx context.Context, repo Repository, token, baseBranch, headBranch string) ([]CommitInfo, error) {
	apiBase, err := githubAPIBase(repo.RemoteURL)
	if err != nil {
		return nil, err
	}
	const perPage = 100
	seen := make(map[string]struct{})
	out := make([]CommitInfo, 0)
	totalCommits := 0
	mergeBaseSHA := ""

	for page := 1; page <= 10; page++ {
		compareURL := fmt.Sprintf(
			"%s/repos/%s/%s/compare/%s...%s?per_page=%d&page=%d",
			apiBase,
			url.PathEscape(repo.Owner),
			url.PathEscape(repo.RepoName),
			url.PathEscape(baseBranch),
			url.PathEscape(headBranch),
			perPage,
			page,
		)
		var resp githubCompareResponse
		if err := a.doJSON(ctx, http.MethodGet, compareURL, token, "Bearer", nil, &resp); err != nil {
			return nil, err
		}
		if page == 1 {
			totalCommits = resp.TotalCommits
			mergeBaseSHA = strings.TrimSpace(resp.MergeBaseCommit.SHA)
		}
		for _, c := range resp.Commits {
			if _, ok := seen[c.SHA]; ok {
				continue
			}
			seen[c.SHA] = struct{}{}
			out = append(out, CommitInfo{
				SHA:         c.SHA,
				AuthorName:  c.Commit.Author.Name,
				AuthorEmail: c.Commit.Author.Email,
				Message:     c.Commit.Message,
				ParentCount: len(c.Parents),
			})
		}
		if len(resp.Commits) < perPage || (totalCommits > 0 && len(out) >= totalCommits) {
			break
		}
	}

	// GitHub compare caps commits at 250; fall back to /commits pagination down to merge_base_commit when truncated.
	if totalCommits > len(out) {
		if mergeBaseSHA == "" {
			return nil, fmt.Errorf("%w: github compare truncated (%d/%d commits) without merge base", ErrSourceUnavailable, len(out), totalCommits)
		}
		seenWalk := make(map[string]struct{})
		walked := make([]CommitInfo, 0, totalCommits)
		reachedBase := false
		for page := 1; page <= 25; page++ {
			commitsURL := fmt.Sprintf(
				"%s/repos/%s/%s/commits?sha=%s&per_page=%d&page=%d",
				apiBase,
				url.PathEscape(repo.Owner),
				url.PathEscape(repo.RepoName),
				url.QueryEscape(headBranch),
				perPage,
				page,
			)
			var pageItems []githubCommitItem
			if err := a.doJSON(ctx, http.MethodGet, commitsURL, token, "Bearer", nil, &pageItems); err != nil {
				return nil, err
			}
			if len(pageItems) == 0 {
				break
			}
			for _, c := range pageItems {
				if c.SHA == mergeBaseSHA {
					reachedBase = true
					break
				}
				if _, ok := seenWalk[c.SHA]; ok {
					continue
				}
				seenWalk[c.SHA] = struct{}{}
				walked = append(walked, CommitInfo{
					SHA:         c.SHA,
					AuthorName:  c.Commit.Author.Name,
					AuthorEmail: c.Commit.Author.Email,
					Message:     c.Commit.Message,
					ParentCount: len(c.Parents),
				})
			}
			if reachedBase || len(pageItems) < perPage {
				break
			}
		}
		if !reachedBase || len(walked) < totalCommits {
			return nil, fmt.Errorf("%w: github branch commit history exceeds checkable depth or is incomplete (%d/%d)", ErrSourceUnavailable, len(walked), totalCommits)
		}
		return walked, nil
	}

	return out, nil
}

func (a *HTTPAdapter) listGitLabBranchCommits(ctx context.Context, repo Repository, token, baseBranch, headBranch string) ([]CommitInfo, error) {
	origin, err := originFromRemote(repo.RemoteURL)
	if err != nil {
		return nil, err
	}
	projectPath := url.PathEscape(repo.Owner + "/" + repo.RepoName)
	compareURL := fmt.Sprintf(
		"%s/api/v4/projects/%s/repository/compare?from=%s&to=%s",
		origin,
		projectPath,
		url.QueryEscape(baseBranch),
		url.QueryEscape(headBranch),
	)
	var resp struct {
		CompareTimeout bool `json:"compare_timeout"`
		Commits        []struct {
			ID          string   `json:"id"`
			Title       string   `json:"title"`
			Message     string   `json:"message"`
			AuthorName  string   `json:"author_name"`
			AuthorEmail string   `json:"author_email"`
			ParentIDs   []string `json:"parent_ids"`
		} `json:"commits"`
	}
	if err := a.doJSON(ctx, http.MethodGet, compareURL, token, "Bearer", nil, &resp); err != nil {
		return nil, err
	}
	if resp.CompareTimeout {
		return nil, fmt.Errorf("%w: gitlab compare timed out before returning all commits", ErrSourceUnavailable)
	}
	out := make([]CommitInfo, 0, len(resp.Commits))
	for _, c := range resp.Commits {
		msg := c.Message
		if strings.TrimSpace(msg) == "" {
			msg = c.Title
		}
		out = append(out, CommitInfo{
			SHA:         c.ID,
			AuthorName:  c.AuthorName,
			AuthorEmail: c.AuthorEmail,
			Message:     msg,
			ParentCount: len(c.ParentIDs),
		})
	}
	return out, nil
}

func (a *HTTPAdapter) listForgejoBranchCommits(ctx context.Context, repo Repository, token, baseBranch, headBranch string) ([]CommitInfo, error) {
	origin, err := originFromRemote(repo.RemoteURL)
	if err != nil {
		return nil, err
	}
	compareURL := fmt.Sprintf(
		"%s/api/v1/repos/%s/%s/compare/%s...%s",
		origin,
		url.PathEscape(repo.Owner),
		url.PathEscape(repo.RepoName),
		url.PathEscape(baseBranch),
		url.PathEscape(headBranch),
	)
	var resp githubCompareResponse
	if err := a.doJSON(ctx, http.MethodGet, compareURL, token, "token", nil, &resp); err != nil {
		return nil, err
	}
	if resp.TotalCommits > 0 && len(resp.Commits) < resp.TotalCommits {
		return nil, fmt.Errorf("%w: forgejo compare truncated (%d/%d commits)", ErrSourceUnavailable, len(resp.Commits), resp.TotalCommits)
	}
	out := make([]CommitInfo, 0, len(resp.Commits))
	for _, c := range resp.Commits {
		out = append(out, CommitInfo{
			SHA:         c.SHA,
			AuthorName:  c.Commit.Author.Name,
			AuthorEmail: c.Commit.Author.Email,
			Message:     c.Commit.Message,
			ParentCount: len(c.Parents),
		})
	}
	return out, nil
}

func (a *HTTPAdapter) mergeGitHubBranch(ctx context.Context, repo Repository, token, baseBranch, headBranch, expectedHeadSHA, commitMsg string) (MergeBranchResult, error) {
	apiBase, err := githubAPIBase(repo.RemoteURL)
	if err != nil {
		return MergeBranchResult{}, err
	}
	headRef := headBranch
	if expectedHeadSHA != "" {
		headRef = expectedHeadSHA
	}
	mergeURL := fmt.Sprintf("%s/repos/%s/%s/merges", apiBase, url.PathEscape(repo.Owner), url.PathEscape(repo.RepoName))
	status, rawResp, reqErr := a.doRawJSON(ctx, http.MethodPost, mergeURL, token, "Bearer", map[string]string{
		"base":           baseBranch,
		"head":           headRef,
		"commit_message": commitMsg,
	})
	if reqErr != nil {
		return MergeBranchResult{}, reqErr
	}
	if status == http.StatusCreated || status == http.StatusOK || status == http.StatusNoContent {
		var resp struct {
			SHA     string `json:"sha"`
			HTMLURL string `json:"html_url"`
		}
		if len(rawResp) > 0 {
			_ = json.Unmarshal(rawResp, &resp)
		}
		if resp.SHA == "" {
			if headSHA, headErr := a.GetHeadCommitSHA(ctx, repo, token, baseBranch); headErr == nil {
				resp.SHA = headSHA
			}
		}
		return MergeBranchResult{MergeCommitSHA: resp.SHA, PRURL: resp.HTMLURL}, nil
	}
	if status == http.StatusConflict {
		return MergeBranchResult{}, fmt.Errorf("%w: github merge conflict", ErrMergeConflict)
	}
	return MergeBranchResult{}, fmt.Errorf("%w: github merge status %d", ErrSourceUnavailable, status)
}

func (a *HTTPAdapter) mergeGitLabBranch(ctx context.Context, repo Repository, token, baseBranch, headBranch, expectedHeadSHA, title string) (MergeBranchResult, error) {
	origin, err := originFromRemote(repo.RemoteURL)
	if err != nil {
		return MergeBranchResult{}, err
	}
	projectPath := url.PathEscape(repo.Owner + "/" + repo.RepoName)
	mrURL := fmt.Sprintf("%s/api/v4/projects/%s/merge_requests", origin, projectPath)
	status, rawMR, reqErr := a.doRawJSON(ctx, http.MethodPost, mrURL, token, "Bearer", map[string]string{
		"source_branch": headBranch,
		"target_branch": baseBranch,
		"title":         title,
	})
	if reqErr != nil {
		return MergeBranchResult{}, reqErr
	}
	var mrResp struct {
		IID    int    `json:"iid"`
		WebURL string `json:"web_url"`
	}
	if status == http.StatusConflict {
		listURL := fmt.Sprintf(
			"%s/api/v4/projects/%s/merge_requests?state=opened&source_branch=%s&target_branch=%s",
			origin,
			projectPath,
			url.QueryEscape(headBranch),
			url.QueryEscape(baseBranch),
		)
		var existing []struct {
			IID             int    `json:"iid"`
			WebURL          string `json:"web_url"`
			SourceBranch    string `json:"source_branch"`
			TargetBranch    string `json:"target_branch"`
			SourceProjectID int64  `json:"source_project_id"`
			TargetProjectID int64  `json:"target_project_id"`
		}
		if listErr := a.doJSON(ctx, http.MethodGet, listURL, token, "Bearer", nil, &existing); listErr == nil {
			for _, mr := range existing {
				branchMatch := (mr.SourceBranch == "" || mr.SourceBranch == headBranch) && (mr.TargetBranch == "" || mr.TargetBranch == baseBranch)
				sameProject := mr.SourceProjectID > 0 && mr.SourceProjectID == mr.TargetProjectID
				if mr.IID != 0 && branchMatch && sameProject {
					mrResp.IID = mr.IID
					mrResp.WebURL = mr.WebURL
					break
				}
			}
		}
		if mrResp.IID == 0 {
			return MergeBranchResult{}, fmt.Errorf("%w: gitlab merge request conflict", ErrMergeConflict)
		}
	} else if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return MergeBranchResult{}, fmt.Errorf("%w: gitlab create MR status %d", ErrSourceUnavailable, status)
	} else if err := json.Unmarshal(rawMR, &mrResp); err != nil || mrResp.IID == 0 {
		return MergeBranchResult{}, fmt.Errorf("%w: decode gitlab MR response", ErrSourceUnavailable)
	}
	acceptURL := fmt.Sprintf("%s/api/v4/projects/%s/merge_requests/%d/merge", origin, projectPath, mrResp.IID)
	mergeBody := map[string]string{
		"merge_commit_message": title,
	}
	if expectedHeadSHA != "" {
		mergeBody["sha"] = expectedHeadSHA
	}
	mStatus, rawMerge, mErr := a.doRawJSON(ctx, http.MethodPut, acceptURL, token, "Bearer", mergeBody)
	if mErr != nil {
		return MergeBranchResult{}, mErr
	}
	if mStatus == http.StatusOK || mStatus == http.StatusCreated {
		var merged struct {
			MergeCommitSHA string `json:"merge_commit_sha"`
		}
		_ = json.Unmarshal(rawMerge, &merged)
		if merged.MergeCommitSHA == "" {
			if headSHA, headErr := a.GetHeadCommitSHA(ctx, repo, token, baseBranch); headErr == nil {
				merged.MergeCommitSHA = headSHA
			}
		}
		return MergeBranchResult{MergeCommitSHA: merged.MergeCommitSHA, PRURL: mrResp.WebURL}, nil
	}
	if mStatus == http.StatusConflict || mStatus == http.StatusNotAcceptable || mStatus == http.StatusMethodNotAllowed {
		return MergeBranchResult{}, fmt.Errorf("%w: gitlab merge conflict", ErrMergeConflict)
	}
	return MergeBranchResult{}, fmt.Errorf("%w: gitlab merge status %d", ErrSourceUnavailable, mStatus)
}

func (a *HTTPAdapter) mergeForgejoBranch(ctx context.Context, repo Repository, token, baseBranch, headBranch, expectedHeadSHA, title string) (MergeBranchResult, error) {
	origin, err := originFromRemote(repo.RemoteURL)
	if err != nil {
		return MergeBranchResult{}, err
	}
	ownerPath := url.PathEscape(repo.Owner)
	repoPath := url.PathEscape(repo.RepoName)
	prURL := fmt.Sprintf("%s/api/v1/repos/%s/%s/pulls", origin, ownerPath, repoPath)
	status, rawPR, reqErr := a.doRawJSON(ctx, http.MethodPost, prURL, token, "token", map[string]string{
		"base":  baseBranch,
		"head":  headBranch,
		"title": title,
	})
	if reqErr != nil {
		return MergeBranchResult{}, reqErr
	}
	var prResp struct {
		Number  int    `json:"number"`
		HTMLURL string `json:"html_url"`
	}
	if status == http.StatusConflict {
		listURL := fmt.Sprintf("%s/api/v1/repos/%s/%s/pulls?state=open&limit=50", origin, ownerPath, repoPath)
		var openPRs []forgejoPullRequest
		if listErr := a.doJSON(ctx, http.MethodGet, listURL, token, "token", nil, &openPRs); listErr == nil {
			for _, pr := range openPRs {
				if isSameRepoForgejoPR(repo, baseBranch, headBranch, pr) {
					prResp.Number = pr.Number
					prResp.HTMLURL = pr.HTMLURL
					break
				}
			}
		}
		if prResp.Number == 0 {
			return MergeBranchResult{}, fmt.Errorf("%w: forgejo pull request conflict", ErrMergeConflict)
		}
	} else if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return MergeBranchResult{}, fmt.Errorf("%w: forgejo create PR status %d", ErrSourceUnavailable, status)
	} else if err := json.Unmarshal(rawPR, &prResp); err != nil || prResp.Number == 0 {
		return MergeBranchResult{}, fmt.Errorf("%w: decode forgejo PR response", ErrSourceUnavailable)
	}
	mergeURL := fmt.Sprintf("%s/api/v1/repos/%s/%s/pulls/%d/merge", origin, ownerPath, repoPath, prResp.Number)
	mergeBody := map[string]string{
		"Do":              "merge",
		"MergeTitleField": title,
		"MergeCommitID":   "",
	}
	if expectedHeadSHA != "" {
		mergeBody["head_commit_id"] = expectedHeadSHA
	}
	mStatus, _, mErr := a.doRawJSON(ctx, http.MethodPost, mergeURL, token, "token", mergeBody)
	if mErr != nil {
		return MergeBranchResult{}, mErr
	}
	if mStatus == http.StatusOK || mStatus == http.StatusCreated || mStatus == http.StatusNoContent {
		sha, _ := a.GetHeadCommitSHA(ctx, repo, token, baseBranch)
		return MergeBranchResult{MergeCommitSHA: sha, PRURL: prResp.HTMLURL}, nil
	}
	if mStatus == http.StatusConflict || mStatus == http.StatusMethodNotAllowed {
		return MergeBranchResult{}, fmt.Errorf("%w: forgejo merge conflict", ErrMergeConflict)
	}
	return MergeBranchResult{}, fmt.Errorf("%w: forgejo merge status %d", ErrSourceUnavailable, mStatus)
}

type forgejoPRBranchRef struct {
	Ref    string `json:"ref"`
	Label  string `json:"label"`
	RepoID int64  `json:"repo_id"`
	Repo   *struct {
		ID       int64  `json:"id"`
		FullName string `json:"full_name"`
	} `json:"repo"`
}

type forgejoPullRequest struct {
	Number  int                `json:"number"`
	HTMLURL string             `json:"html_url"`
	Base    forgejoPRBranchRef `json:"base"`
	Head    forgejoPRBranchRef `json:"head"`
}

func isSameRepoForgejoPR(repo Repository, baseBranch, headBranch string, pr forgejoPullRequest) bool {
	if pr.Number == 0 || pr.Base.Ref != baseBranch || pr.Head.Ref != headBranch {
		return false
	}
	if pr.Head.Label != "" {
		exactBranch := pr.Head.Label == headBranch
		ownerSuffix := ":" + headBranch
		sameOwnerLabel := strings.HasSuffix(pr.Head.Label, ownerSuffix) &&
			strings.EqualFold(strings.TrimSuffix(pr.Head.Label, ownerSuffix), repo.Owner)
		if !exactBranch && !sameOwnerLabel {
			return false
		}
	}

	headRepoID := pr.Head.RepoID
	if headRepoID == 0 && pr.Head.Repo != nil {
		headRepoID = pr.Head.Repo.ID
	}
	baseRepoID := pr.Base.RepoID
	if baseRepoID == 0 && pr.Base.Repo != nil {
		baseRepoID = pr.Base.Repo.ID
	}
	if headRepoID != 0 || baseRepoID != 0 {
		if headRepoID <= 0 || headRepoID != baseRepoID {
			return false
		}
	}

	expectedFullName := repo.Owner + "/" + repo.RepoName
	if pr.Head.Repo != nil && pr.Head.Repo.FullName != "" && !strings.EqualFold(pr.Head.Repo.FullName, expectedFullName) {
		return false
	}
	if pr.Base.Repo != nil && pr.Base.Repo.FullName != "" && !strings.EqualFold(pr.Base.Repo.FullName, expectedFullName) {
		return false
	}

	hasRepoIDProof := headRepoID > 0 && headRepoID == baseRepoID
	hasFullNameProof := pr.Head.Repo != nil && strings.EqualFold(pr.Head.Repo.FullName, expectedFullName)
	return hasRepoIDProof || hasFullNameProof
}

func (a *HTTPAdapter) syncGitHub(ctx context.Context, repo Repository, token string, bookmark SyncBookmark) (SyncResult, error) {
	apiBase, err := githubAPIBase(repo.RemoteURL)
	if err != nil {
		return SyncResult{}, err
	}
	ownerPath := url.PathEscape(repo.Owner)
	repoPath := url.PathEscape(repo.RepoName)

	issueURL := fmt.Sprintf("%s/repos/%s/%s/issues?state=all&per_page=30&sort=updated&direction=asc", apiBase, ownerPath, repoPath)
	if bookmark.LastSyncedEventCursor != "" {
		issueURL += "&since=" + url.QueryEscape(bookmark.LastSyncedEventCursor)
	}

	var issues []struct {
		Number      int    `json:"number"`
		Title       string `json:"title"`
		Body        string `json:"body"`
		State       string `json:"state"`
		UpdatedAt   string `json:"updated_at"`
		HTMLURL     string `json:"html_url"`
		PullRequest *struct {
			MergedAt *string `json:"merged_at"`
		} `json:"pull_request"`
		Labels []struct {
			Name string `json:"name"`
		} `json:"labels"`
	}
	if err := a.doJSON(ctx, http.MethodGet, issueURL, token, "Bearer", nil, &issues); err != nil {
		return SyncResult{}, err
	}

	commitSHA := bookmark.LastCommitSHA
	if repo.DefaultBranch != "" {
		var refResp struct {
			Object struct {
				SHA string `json:"sha"`
			} `json:"object"`
		}
		refURL := fmt.Sprintf("%s/repos/%s/%s/git/ref/heads/%s", apiBase, ownerPath, repoPath, escapeRefSegments(repo.DefaultBranch))
		if err := a.doJSON(ctx, http.MethodGet, refURL, token, "Bearer", nil, &refResp); err != nil {
			return SyncResult{}, err
		}
		if refResp.Object.SHA != "" {
			commitSHA = refResp.Object.SHA
		}
	}

	cursor := bookmark.LastSyncedEventCursor
	events := make([]SyncEvent, 0, len(issues))
	for _, iss := range issues {
		cursor = advanceSyncCursor(cursor, iss.UpdatedAt)
		prStatus := "none"
		prURL := ""
		eventType := "issue_sync"
		if iss.PullRequest != nil {
			eventType = "pr_sync"
			prURL = iss.HTMLURL
			prStatus = mapPRState(iss.State, iss.PullRequest.MergedAt != nil)
		}
		kind := "task"
		for _, lbl := range iss.Labels {
			kind = inferKind(lbl.Name, kind)
		}
		issueID := "gh-" + strconv.Itoa(iss.Number)
		events = append(events, SyncEvent{
			ExternalEventID: fmt.Sprintf("github:%s:%s", issueID, iss.UpdatedAt),
			EventType:       eventType,
			ExternalIssueID: issueID,
			Title:           iss.Title,
			Description:     iss.Body,
			Kind:            kind,
			Status:          mapIssueState(iss.State),
			PRURL:           prURL,
			PRStatus:        prStatus,
			CursorValue:     iss.UpdatedAt,
			CommitSHA:       commitSHA,
		})
	}

	return SyncResult{
		NewBookmark: SyncBookmark{
			LastSyncedEventCursor: cursor,
			LastCommitSHA:         commitSHA,
		},
		Events: events,
	}, nil
}

func (a *HTTPAdapter) createGitHubBranch(ctx context.Context, repo Repository, token, baseBranch, baseCommitSHA, branchName string) (BranchResult, error) {
	apiBase, err := githubAPIBase(repo.RemoteURL)
	if err != nil {
		return BranchResult{}, err
	}
	ownerPath := url.PathEscape(repo.Owner)
	repoPath := url.PathEscape(repo.RepoName)

	sha := baseCommitSHA
	if sha == "" {
		var baseRef struct {
			Object struct {
				SHA string `json:"sha"`
			} `json:"object"`
		}
		baseURL := fmt.Sprintf("%s/repos/%s/%s/git/ref/heads/%s", apiBase, ownerPath, repoPath, escapeRefSegments(baseBranch))
		if err := a.doJSON(ctx, http.MethodGet, baseURL, token, "Bearer", nil, &baseRef); err != nil {
			return BranchResult{}, err
		}
		sha = baseRef.Object.SHA
	}

	createURL := fmt.Sprintf("%s/repos/%s/%s/git/refs", apiBase, ownerPath, repoPath)
	body := map[string]string{
		"ref": "refs/heads/" + branchName,
		"sha": sha,
	}
	status, rawResp, reqErr := a.doRawJSON(ctx, http.MethodPost, createURL, token, "Bearer", body)
	if reqErr != nil {
		return BranchResult{}, reqErr
	}
	if status == http.StatusCreated || status == http.StatusOK {
		return BranchResult{BranchName: branchName, CommitSHA: sha}, nil
	}
	if status == http.StatusUnprocessableEntity && strings.Contains(strings.ToLower(string(rawResp)), "already exists") {
		var existingRef struct {
			Object struct {
				SHA string `json:"sha"`
			} `json:"object"`
		}
		existingURL := fmt.Sprintf("%s/repos/%s/%s/git/ref/heads/%s", apiBase, ownerPath, repoPath, escapeRefSegments(branchName))
		if err := a.doJSON(ctx, http.MethodGet, existingURL, token, "Bearer", nil, &existingRef); err != nil {
			return BranchResult{}, err
		}
		return BranchResult{BranchName: branchName, CommitSHA: existingRef.Object.SHA}, nil
	}
	return BranchResult{}, fmt.Errorf("%w: github create branch status %d", ErrSourceUnavailable, status)
}

func (a *HTTPAdapter) syncGitLab(ctx context.Context, repo Repository, token string, bookmark SyncBookmark) (SyncResult, error) {
	origin, err := originFromRemote(repo.RemoteURL)
	if err != nil {
		return SyncResult{}, err
	}
	projectPath := url.PathEscape(repo.Owner + "/" + repo.RepoName)
	issueURL := fmt.Sprintf("%s/api/v4/projects/%s/issues?order_by=updated_at&sort=asc&per_page=30", origin, projectPath)
	if bookmark.LastSyncedEventCursor != "" {
		issueURL += "&updated_after=" + url.QueryEscape(bookmark.LastSyncedEventCursor)
	}

	var issues []struct {
		IID         int      `json:"iid"`
		Title       string   `json:"title"`
		Description string   `json:"description"`
		State       string   `json:"state"`
		UpdatedAt   string   `json:"updated_at"`
		Labels      []string `json:"labels"`
	}
	if err := a.doJSON(ctx, http.MethodGet, issueURL, token, "Bearer", nil, &issues); err != nil {
		return SyncResult{}, err
	}

	commitSHA := bookmark.LastCommitSHA
	if repo.DefaultBranch != "" {
		var branchResp struct {
			Commit struct {
				ID string `json:"id"`
			} `json:"commit"`
		}
		branchURL := fmt.Sprintf("%s/api/v4/projects/%s/repository/branches/%s", origin, projectPath, url.PathEscape(repo.DefaultBranch))
		if err := a.doJSON(ctx, http.MethodGet, branchURL, token, "Bearer", nil, &branchResp); err != nil {
			return SyncResult{}, err
		}
		if branchResp.Commit.ID != "" {
			commitSHA = branchResp.Commit.ID
		}
	}

	cursor := bookmark.LastSyncedEventCursor
	events := make([]SyncEvent, 0, len(issues))
	for _, iss := range issues {
		cursor = advanceSyncCursor(cursor, iss.UpdatedAt)
		kind := "task"
		for _, lbl := range iss.Labels {
			kind = inferKind(lbl, kind)
		}
		issueID := "gl-" + strconv.Itoa(iss.IID)
		events = append(events, SyncEvent{
			ExternalEventID: fmt.Sprintf("gitlab:%s:%s", issueID, iss.UpdatedAt),
			EventType:       "issue_sync",
			ExternalIssueID: issueID,
			Title:           iss.Title,
			Description:     iss.Description,
			Kind:            kind,
			Status:          mapIssueState(iss.State),
			PRStatus:        "none",
			CursorValue:     iss.UpdatedAt,
			CommitSHA:       commitSHA,
		})
	}

	return SyncResult{
		NewBookmark: SyncBookmark{
			LastSyncedEventCursor: cursor,
			LastCommitSHA:         commitSHA,
		},
		Events: events,
	}, nil
}

func (a *HTTPAdapter) createGitLabBranch(ctx context.Context, repo Repository, token, baseBranch, baseCommitSHA, branchName string) (BranchResult, error) {
	origin, err := originFromRemote(repo.RemoteURL)
	if err != nil {
		return BranchResult{}, err
	}
	ref := baseBranch
	if baseCommitSHA != "" {
		ref = baseCommitSHA
	}
	projectPath := url.PathEscape(repo.Owner + "/" + repo.RepoName)
	createURL := fmt.Sprintf("%s/api/v4/projects/%s/repository/branches", origin, projectPath)
	body := map[string]string{
		"branch": branchName,
		"ref":    ref,
	}
	status, rawResp, reqErr := a.doRawJSON(ctx, http.MethodPost, createURL, token, "Bearer", body)
	if reqErr != nil {
		return BranchResult{}, reqErr
	}
	if status == http.StatusCreated || status == http.StatusOK {
		var created struct {
			Commit struct {
				ID string `json:"id"`
			} `json:"commit"`
		}
		_ = json.Unmarshal(rawResp, &created)
		return BranchResult{BranchName: branchName, CommitSHA: created.Commit.ID}, nil
	}
	if status == http.StatusBadRequest && strings.Contains(strings.ToLower(string(rawResp)), "already exists") {
		var existing struct {
			Commit struct {
				ID string `json:"id"`
			} `json:"commit"`
		}
		getURL := fmt.Sprintf("%s/api/v4/projects/%s/repository/branches/%s", origin, projectPath, url.PathEscape(branchName))
		if err := a.doJSON(ctx, http.MethodGet, getURL, token, "Bearer", nil, &existing); err != nil {
			return BranchResult{}, err
		}
		return BranchResult{BranchName: branchName, CommitSHA: existing.Commit.ID}, nil
	}
	return BranchResult{}, fmt.Errorf("%w: gitlab create branch status %d", ErrSourceUnavailable, status)
}

func (a *HTTPAdapter) syncForgejo(ctx context.Context, repo Repository, token string, bookmark SyncBookmark) (SyncResult, error) {
	origin, err := originFromRemote(repo.RemoteURL)
	if err != nil {
		return SyncResult{}, err
	}
	ownerPath := url.PathEscape(repo.Owner)
	repoPath := url.PathEscape(repo.RepoName)
	issueURL := fmt.Sprintf("%s/api/v1/repos/%s/%s/issues?state=all&sort=leastupdate&limit=30", origin, ownerPath, repoPath)
	if bookmark.LastSyncedEventCursor != "" {
		issueURL += "&since=" + url.QueryEscape(bookmark.LastSyncedEventCursor)
	}

	var issues []struct {
		Number      int    `json:"number"`
		Title       string `json:"title"`
		Body        string `json:"body"`
		State       string `json:"state"`
		UpdatedAt   string `json:"updated_at"`
		HTMLURL     string `json:"html_url"`
		PullRequest *struct {
			Merged bool `json:"merged"`
		} `json:"pull_request"`
		Labels []struct {
			Name string `json:"name"`
		} `json:"labels"`
	}
	if err := a.doJSON(ctx, http.MethodGet, issueURL, token, "token", nil, &issues); err != nil {
		return SyncResult{}, err
	}

	commitSHA := bookmark.LastCommitSHA
	if repo.DefaultBranch != "" {
		var branchResp struct {
			Commit struct {
				ID string `json:"id"`
			} `json:"commit"`
		}
		branchURL := fmt.Sprintf("%s/api/v1/repos/%s/%s/branches/%s", origin, ownerPath, repoPath, escapeRefSegments(repo.DefaultBranch))
		if err := a.doJSON(ctx, http.MethodGet, branchURL, token, "token", nil, &branchResp); err != nil {
			return SyncResult{}, err
		}
		if branchResp.Commit.ID != "" {
			commitSHA = branchResp.Commit.ID
		}
	}

	cursor := bookmark.LastSyncedEventCursor
	events := make([]SyncEvent, 0, len(issues))
	for _, iss := range issues {
		cursor = advanceSyncCursor(cursor, iss.UpdatedAt)
		prStatus := "none"
		prURL := ""
		eventType := "issue_sync"
		if iss.PullRequest != nil {
			eventType = "pr_sync"
			prURL = iss.HTMLURL
			prStatus = mapPRState(iss.State, iss.PullRequest.Merged)
		}
		kind := "task"
		for _, lbl := range iss.Labels {
			kind = inferKind(lbl.Name, kind)
		}
		issueID := "fj-" + strconv.Itoa(iss.Number)
		events = append(events, SyncEvent{
			ExternalEventID: fmt.Sprintf("forgejo:%s:%s", issueID, iss.UpdatedAt),
			EventType:       eventType,
			ExternalIssueID: issueID,
			Title:           iss.Title,
			Description:     iss.Body,
			Kind:            kind,
			Status:          mapIssueState(iss.State),
			PRURL:           prURL,
			PRStatus:        prStatus,
			CursorValue:     iss.UpdatedAt,
			CommitSHA:       commitSHA,
		})
	}

	return SyncResult{
		NewBookmark: SyncBookmark{
			LastSyncedEventCursor: cursor,
			LastCommitSHA:         commitSHA,
		},
		Events: events,
	}, nil
}

func (a *HTTPAdapter) createForgejoBranch(ctx context.Context, repo Repository, token, baseBranch, baseCommitSHA, branchName string) (BranchResult, error) {
	origin, err := originFromRemote(repo.RemoteURL)
	if err != nil {
		return BranchResult{}, err
	}
	ownerPath := url.PathEscape(repo.Owner)
	repoPath := url.PathEscape(repo.RepoName)
	createURL := fmt.Sprintf("%s/api/v1/repos/%s/%s/branches", origin, ownerPath, repoPath)
	body := map[string]string{
		"new_branch_name": branchName,
	}
	if baseCommitSHA != "" {
		body["old_ref_name"] = baseCommitSHA
	} else {
		body["old_branch_name"] = baseBranch
	}
	status, rawResp, reqErr := a.doRawJSON(ctx, http.MethodPost, createURL, token, "token", body)
	if reqErr != nil {
		return BranchResult{}, reqErr
	}
	if status == http.StatusCreated || status == http.StatusOK {
		var created struct {
			Commit struct {
				ID string `json:"id"`
			} `json:"commit"`
		}
		_ = json.Unmarshal(rawResp, &created)
		return BranchResult{BranchName: branchName, CommitSHA: created.Commit.ID}, nil
	}
	if status == http.StatusConflict {
		var existing struct {
			Commit struct {
				ID string `json:"id"`
			} `json:"commit"`
		}
		getURL := fmt.Sprintf("%s/api/v1/repos/%s/%s/branches/%s", origin, ownerPath, repoPath, escapeRefSegments(branchName))
		if err := a.doJSON(ctx, http.MethodGet, getURL, token, "token", nil, &existing); err != nil {
			return BranchResult{}, err
		}
		return BranchResult{BranchName: branchName, CommitSHA: existing.Commit.ID}, nil
	}
	return BranchResult{}, fmt.Errorf("%w: forgejo create branch status %d", ErrSourceUnavailable, status)
}

func escapeRefSegments(ref string) string {
	parts := strings.Split(ref, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

func (a *HTTPAdapter) doJSON(
	ctx context.Context,
	method string,
	targetURL string,
	token string,
	authScheme string,
	payload any,
	out any,
) error {
	status, bodyBytes, err := a.doRawJSON(ctx, method, targetURL, token, authScheme, payload)
	if err != nil {
		return err
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return fmt.Errorf("%w: upstream returned status %d", ErrSourceUnavailable, status)
	}
	if out != nil {
		if err := json.Unmarshal(bodyBytes, out); err != nil {
			return fmt.Errorf("%w: decode upstream response", ErrSourceUnavailable)
		}
	}
	return nil
}

func (a *HTTPAdapter) doRawJSON(
	ctx context.Context,
	method string,
	targetURL string,
	token string,
	authScheme string,
	payload any,
) (int, []byte, error) {
	var bodyReader io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, fmt.Errorf("encode request: %w", err)
		}
		bodyReader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, targetURL, bodyReader)
	if err != nil {
		return 0, nil, fmt.Errorf("%w: build upstream request", ErrSourceUnavailable)
	}
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", authScheme+" "+token)
	}

	resp, err := a.client.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("%w: upstream request failed", ErrSourceUnavailable)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("%w: read upstream response", ErrSourceUnavailable)
	}
	return resp.StatusCode, bodyBytes, nil
}

func githubAPIBase(remoteURL string) (string, error) {
	origin, err := originFromRemote(remoteURL)
	if err != nil {
		return "", err
	}
	parsed, _ := url.Parse(origin)
	if strings.EqualFold(parsed.Hostname(), "github.com") {
		return "https://api.github.com", nil
	}
	return origin + "/api/v3", nil
}

func advanceSyncCursor(current, candidate string) string {
	candTrim := strings.TrimSpace(candidate)
	if candTrim == "" {
		return current
	}
	candTime, candErr := parseSyncTimestamp(candTrim)
	curTrim := strings.TrimSpace(current)
	if curTrim == "" {
		if candErr == nil {
			return candTime.UTC().Format(time.RFC3339Nano)
		}
		return candTrim
	}
	curTime, curErr := parseSyncTimestamp(curTrim)
	if candErr == nil && curErr == nil {
		if candTime.After(curTime) {
			return candTime.UTC().Format(time.RFC3339Nano)
		}
		return current
	}
	if candTrim > curTrim {
		return candTrim
	}
	return current
}

func parseSyncTimestamp(raw string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t, nil
	}
	return time.Parse(time.RFC3339, raw)
}

func originFromRemote(remoteURL string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(remoteURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("%w: invalid repository remote URL", ErrSourceUnavailable)
	}
	return strings.ToLower(parsed.Scheme) + "://" + parsed.Host, nil
}

func mapIssueState(state string) string {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "closed":
		return "done"
	default:
		return "todo"
	}
}

func mapPRState(state string, merged bool) string {
	if merged {
		return "pr_merged"
	}
	if strings.EqualFold(strings.TrimSpace(state), "closed") {
		return "pr_closed"
	}
	return "pr_open"
}

func inferKind(label, fallback string) string {
	lower := strings.ToLower(label)
	switch {
	case strings.Contains(lower, "bug"):
		return "bug"
	case strings.Contains(lower, "doc"):
		return "doc"
	default:
		return fallback
	}
}
