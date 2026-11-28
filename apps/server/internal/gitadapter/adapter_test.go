package gitadapter_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/gitadapter"
)

type roundTripFunc func(req *http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestBranchHelpersAndRepoURLValidation(t *testing.T) {
	t.Parallel()

	if got := gitadapter.BuildTaskBranchName("task", 12, "Implement OAuth Login Flow!"); got != "feat/task-12-implement-oauth-login-flow" {
		t.Fatalf("BuildTaskBranchName(task) = %q", got)
	}
	if got := gitadapter.BuildTaskBranchName("bug", 42, "Fix Panic On Nil Body"); got != "fix/task-42-fix-panic-on-nil-body" {
		t.Fatalf("BuildTaskBranchName(bug) = %q", got)
	}
	if got := gitadapter.BuildTaskBranchName("doc", 7, "Update API Docs"); got != "docs/task-7-update-api-docs" {
		t.Fatalf("BuildTaskBranchName(doc) = %q", got)
	}
	if got := gitadapter.BuildArenaBranchName("11111111-2222-3333-4444-555555555555", "Neon Hero Layout"); got != "arena/11111111-neon-hero-layout" {
		t.Fatalf("BuildArenaBranchName() = %q", got)
	}

	branchTests := []struct {
		branch  string
		wantErr bool
	}{
		{"feat/task-12-oauth", false},
		{"fix/issue_99.v1", false},
		{"", true},
		{"feat/bad..ref", true},
		{"-leading-dash", true},
		{"feat with space", true},
		{"feat/bad.lock", true},
	}
	for _, tc := range branchTests {
		err := gitadapter.ValidateBranchName(tc.branch)
		if (err != nil) != tc.wantErr {
			t.Fatalf("ValidateBranchName(%q) err = %v, wantErr = %v", tc.branch, err, tc.wantErr)
		}
	}

	if got, err := gitadapter.ValidateRepoURL("https://github.com/hymn-dev/hymn.git"); err != nil || got != "https://github.com/hymn-dev/hymn" {
		t.Fatalf("ValidateRepoURL() = %q, err = %v", got, err)
	}
	if _, err := gitadapter.ValidateRepoURL("http://169.254.169.254/org/repo"); !errors.Is(err, gitadapter.ErrInvalidRepoURL) {
		t.Fatalf("ValidateRepoURL(metadata) err = %v, want ErrInvalidRepoURL", err)
	}
}

func TestHTTPAdapterProviders(t *testing.T) {
	t.Parallel()

	t.Run("github sync and idempotent branch creation", func(t *testing.T) {
		t.Parallel()
		client := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.Header.Get("Authorization") != "Bearer tok-gh" {
					t.Fatalf("unexpected auth header: %q", req.Header.Get("Authorization"))
				}
				switch {
				case req.Method == http.MethodGet && strings.Contains(req.URL.String(), "/issues"):
					return &http.Response{
						StatusCode: http.StatusOK,
						Body: io.NopCloser(strings.NewReader(`[
							{"number":12,"title":"Fix button","body":"details","state":"open","updated_at":"2026-11-28T10:00:00Z","html_url":"https://github.com/acme/web/issues/12","labels":[{"name":"bug"}]}
						]`)),
						Header: make(http.Header),
					}, nil
				case req.Method == http.MethodGet && strings.HasSuffix(req.URL.String(), "/git/ref/heads/main"):
					return &http.Response{
						StatusCode: http.StatusOK,
						Body:       io.NopCloser(strings.NewReader(`{"object":{"sha":"deadbeef1234"}}`)),
						Header:     make(http.Header),
					}, nil
				case req.Method == http.MethodPost && strings.HasSuffix(req.URL.String(), "/git/refs"):
					return &http.Response{
						StatusCode: http.StatusUnprocessableEntity,
						Body:       io.NopCloser(strings.NewReader(`{"message":"Reference already exists"}`)),
						Header:     make(http.Header),
					}, nil
				case req.Method == http.MethodGet && strings.HasSuffix(req.URL.String(), "/git/ref/heads/fix/task-12-fix-button"):
					return &http.Response{
						StatusCode: http.StatusOK,
						Body:       io.NopCloser(strings.NewReader(`{"object":{"sha":"cafebabe5678"}}`)),
						Header:     make(http.Header),
					}, nil
				default:
					return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
				}
			}),
		}

		adapter := gitadapter.NewHTTPAdapter(client)
		repo := gitadapter.Repository{
			ID:            "repo-1",
			Provider:      "github",
			RemoteURL:     "https://github.com/acme/web",
			Owner:         "acme",
			RepoName:      "web",
			DefaultBranch: "main",
		}

		res, err := adapter.SyncSince(context.Background(), repo, "tok-gh", gitadapter.SyncBookmark{})
		if err != nil {
			t.Fatalf("SyncSince() error = %v", err)
		}
		if res.NewBookmark.LastCommitSHA != "deadbeef1234" || res.NewBookmark.LastSyncedEventCursor != "2026-11-28T10:00:00Z" {
			t.Fatalf("unexpected bookmark: %+v", res.NewBookmark)
		}
		if len(res.Events) != 1 || res.Events[0].Kind != "bug" || res.Events[0].ExternalIssueID != "gh-12" {
			t.Fatalf("unexpected events: %+v", res.Events)
		}

		br, err := adapter.CreateBranch(context.Background(), repo, "tok-gh", "main", "fix/task-12-fix-button")
		if err != nil {
			t.Fatalf("CreateBranch() error = %v", err)
		}
		if br.CommitSHA != "cafebabe5678" {
			t.Fatalf("CreateBranch() sha = %q, want cafebabe5678", br.CommitSHA)
		}
	})

	t.Run("gitlab and forgejo sync & upstream failure fail-closed", func(t *testing.T) {
		t.Parallel()
		glClient := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if strings.Contains(req.URL.String(), "/issues") {
					return &http.Response{
						StatusCode: http.StatusOK,
						Body:       io.NopCloser(strings.NewReader(`[{"iid":5,"title":"API docs","description":"","state":"closed","updated_at":"2026-11-28T11:00:00Z","labels":["doc"]}]`)),
						Header:     make(http.Header),
					}, nil
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(`{"commit":{"id":"glsha111"}}`)),
					Header:     make(http.Header),
				}, nil
			}),
		}
		glRes, err := gitadapter.NewHTTPAdapter(glClient).SyncSince(context.Background(), gitadapter.Repository{
			Provider:      "gitlab",
			RemoteURL:     "https://gitlab.example.com/team/api",
			Owner:         "team",
			RepoName:      "api",
			DefaultBranch: "main",
		}, "tok-gl", gitadapter.SyncBookmark{})
		if err != nil || len(glRes.Events) != 1 || glRes.Events[0].Kind != "doc" || glRes.Events[0].Status != "done" {
			t.Fatalf("gitlab sync = %+v, err = %v", glRes, err)
		}

		fjClient := &http.Client{
			Transport: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusBadGateway,
					Body:       io.NopCloser(strings.NewReader("bad gateway")),
					Header:     make(http.Header),
				}, nil
			}),
		}
		_, err = gitadapter.NewHTTPAdapter(fjClient).SyncSince(context.Background(), gitadapter.Repository{
			Provider:      "forgejo",
			RemoteURL:     "http://forgejo:3000/org/app",
			Owner:         "org",
			RepoName:      "app",
			DefaultBranch: "main",
		}, "tok-fj", gitadapter.SyncBookmark{})
		if !errors.Is(err, gitadapter.ErrSourceUnavailable) {
			t.Fatalf("forgejo error = %v, want ErrSourceUnavailable", err)
		}
	})

	t.Run("forgejo sort=leastupdate, mixed timezone RFC3339 cursor comparison, and redirect SSRF block", func(t *testing.T) {
		t.Parallel()
		var gotIssueURL string
		fjClient := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if strings.Contains(req.URL.Path, "/issues") {
					gotIssueURL = req.URL.String()
					return &http.Response{
						StatusCode: http.StatusOK,
						Body: io.NopCloser(strings.NewReader(`[
							{"number":1,"title":"Later UTC","body":"","state":"open","updated_at":"2026-11-28T11:00:00Z","html_url":"http://forgejo:3000/org/app/issues/1"},
							{"number":2,"title":"Earlier UTC despite +08","body":"","state":"open","updated_at":"2026-11-28T18:30:00+08:00","html_url":"http://forgejo:3000/org/app/issues/2"}
						]`)),
						Header: make(http.Header),
					}, nil
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(`{"commit":{"id":"fjsha222"}}`)),
					Header:     make(http.Header),
				}, nil
			}),
		}

		res, err := gitadapter.NewHTTPAdapter(fjClient).SyncSince(context.Background(), gitadapter.Repository{
			Provider:      "forgejo",
			RemoteURL:     "http://forgejo:3000/org/app",
			Owner:         "org",
			RepoName:      "app",
			DefaultBranch: "main",
		}, "tok-fj", gitadapter.SyncBookmark{})
		if err != nil {
			t.Fatalf("forgejo SyncSince() error = %v", err)
		}
		if !strings.Contains(gotIssueURL, "sort=leastupdate") {
			t.Fatalf("expected sort=leastupdate in URL, got %s", gotIssueURL)
		}
		if res.NewBookmark.LastSyncedEventCursor != "2026-11-28T11:00:00Z" {
			t.Fatalf("cursor = %q, want 2026-11-28T11:00:00Z (not string-max +08:00)", res.NewBookmark.LastSyncedEventCursor)
		}

		redirClient := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.URL.Host == "api.github.com" {
					hdr := make(http.Header)
					hdr.Set("Location", "http://169.254.169.254/latest/meta-data")
					return &http.Response{StatusCode: http.StatusFound, Body: io.NopCloser(strings.NewReader("")), Header: hdr, Request: req}, nil
				}
				t.Fatalf("followed forbidden metadata redirect to %s", req.URL.String())
				return nil, nil
			}),
		}
		if _, err := gitadapter.NewHTTPAdapter(redirClient).SyncSince(context.Background(), gitadapter.Repository{
			Provider:      "github",
			RemoteURL:     "https://github.com/acme/web",
			Owner:         "acme",
			RepoName:      "web",
			DefaultBranch: "main",
		}, "tok", gitadapter.SyncBookmark{}); !errors.Is(err, gitadapter.ErrSourceUnavailable) {
			t.Fatalf("metadata redirect err = %v, want ErrSourceUnavailable", err)
		}
	})

	t.Run("head sha and merge branch success, conflict, and unavailable", func(t *testing.T) {
		t.Parallel()
		client := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				switch {
				case req.Method == http.MethodGet && strings.HasSuffix(req.URL.Path, "/git/ref/heads/main"):
					return &http.Response{
						StatusCode: http.StatusOK,
						Body:       io.NopCloser(strings.NewReader(`{"object":{"sha":"base1234"}}`)),
						Header:     make(http.Header),
					}, nil
				case req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/merges"):
					raw, _ := io.ReadAll(req.Body)
					if strings.Contains(string(raw), `"conflict"`) {
						return &http.Response{
							StatusCode: http.StatusConflict,
							Body:       io.NopCloser(strings.NewReader(`{"message":"Merge conflict"}`)),
							Header:     make(http.Header),
						}, nil
					}
					return &http.Response{
						StatusCode: http.StatusCreated,
						Body:       io.NopCloser(strings.NewReader(`{"sha":"merged5678","html_url":"https://github.com/acme/web/commit/merged5678"}`)),
						Header:     make(http.Header),
					}, nil
				default:
					return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
				}
			}),
		}

		adapter := gitadapter.NewHTTPAdapter(client)
		repo := gitadapter.Repository{
			Provider:      "github",
			RemoteURL:     "https://github.com/acme/web",
			Owner:         "acme",
			RepoName:      "web",
			DefaultBranch: "main",
		}
		sha, err := adapter.GetHeadCommitSHA(context.Background(), repo, "tok", "main")
		if err != nil || sha != "base1234" {
			t.Fatalf("GetHeadCommitSHA() = %q, err = %v", sha, err)
		}
		res, err := adapter.MergeBranch(context.Background(), repo, "tok", "main", "arena/11111111-clean", "Adopt clean")
		if err != nil || res.MergeCommitSHA != "merged5678" {
			t.Fatalf("MergeBranch() = %+v, err = %v", res, err)
		}
		if _, err := adapter.MergeBranch(context.Background(), repo, "tok", "main", "conflict", "Adopt conflict"); !errors.Is(err, gitadapter.ErrMergeConflict) {
			t.Fatalf("MergeBranch(conflict) err = %v, want ErrMergeConflict", err)
		}
	})
}
