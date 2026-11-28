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

// Adapter defines thin upstream Git & issue operations across GitHub, GitLab, and Forgejo.
type Adapter interface {
	SyncSince(ctx context.Context, repo Repository, accessToken string, bookmark SyncBookmark) (SyncResult, error)
	CreateBranch(ctx context.Context, repo Repository, accessToken, baseBranch, branchName string) (BranchResult, error)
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

// CreateBranch creates branchName from baseBranch idempotently on the upstream provider.
func (a *HTTPAdapter) CreateBranch(
	ctx context.Context,
	repo Repository,
	accessToken string,
	baseBranch string,
	branchName string,
) (BranchResult, error) {
	if err := ValidateBranchName(branchName); err != nil {
		return BranchResult{}, err
	}
	if strings.TrimSpace(baseBranch) == "" {
		baseBranch = repo.DefaultBranch
	}
	if err := ValidateBranchName(baseBranch); err != nil {
		return BranchResult{}, err
	}

	switch repo.Provider {
	case "github":
		return a.createGitHubBranch(ctx, repo, accessToken, baseBranch, branchName)
	case "gitlab":
		return a.createGitLabBranch(ctx, repo, accessToken, baseBranch, branchName)
	case "forgejo":
		return a.createForgejoBranch(ctx, repo, accessToken, baseBranch, branchName)
	default:
		return BranchResult{}, fmt.Errorf("%w: unsupported provider %q", ErrSourceUnavailable, repo.Provider)
	}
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

func (a *HTTPAdapter) createGitHubBranch(ctx context.Context, repo Repository, token, baseBranch, branchName string) (BranchResult, error) {
	apiBase, err := githubAPIBase(repo.RemoteURL)
	if err != nil {
		return BranchResult{}, err
	}
	ownerPath := url.PathEscape(repo.Owner)
	repoPath := url.PathEscape(repo.RepoName)

	var baseRef struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	baseURL := fmt.Sprintf("%s/repos/%s/%s/git/ref/heads/%s", apiBase, ownerPath, repoPath, escapeRefSegments(baseBranch))
	if err := a.doJSON(ctx, http.MethodGet, baseURL, token, "Bearer", nil, &baseRef); err != nil {
		return BranchResult{}, err
	}

	createURL := fmt.Sprintf("%s/repos/%s/%s/git/refs", apiBase, ownerPath, repoPath)
	body := map[string]string{
		"ref": "refs/heads/" + branchName,
		"sha": baseRef.Object.SHA,
	}
	status, rawResp, reqErr := a.doRawJSON(ctx, http.MethodPost, createURL, token, "Bearer", body)
	if reqErr != nil {
		return BranchResult{}, reqErr
	}
	if status == http.StatusCreated || status == http.StatusOK {
		return BranchResult{BranchName: branchName, CommitSHA: baseRef.Object.SHA}, nil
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

func (a *HTTPAdapter) createGitLabBranch(ctx context.Context, repo Repository, token, baseBranch, branchName string) (BranchResult, error) {
	origin, err := originFromRemote(repo.RemoteURL)
	if err != nil {
		return BranchResult{}, err
	}
	projectPath := url.PathEscape(repo.Owner + "/" + repo.RepoName)
	createURL := fmt.Sprintf("%s/api/v4/projects/%s/repository/branches", origin, projectPath)
	body := map[string]string{
		"branch": branchName,
		"ref":    baseBranch,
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

func (a *HTTPAdapter) createForgejoBranch(ctx context.Context, repo Repository, token, baseBranch, branchName string) (BranchResult, error) {
	origin, err := originFromRemote(repo.RemoteURL)
	if err != nil {
		return BranchResult{}, err
	}
	ownerPath := url.PathEscape(repo.Owner)
	repoPath := url.PathEscape(repo.RepoName)
	createURL := fmt.Sprintf("%s/api/v1/repos/%s/%s/branches", origin, ownerPath, repoPath)
	body := map[string]string{
		"new_branch_name": branchName,
		"old_branch_name": baseBranch,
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
