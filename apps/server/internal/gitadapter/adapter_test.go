package gitadapter_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

		br, err := adapter.CreateBranch(context.Background(), repo, "tok-gh", "main", "", "fix/task-12-fix-button")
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
		res, err := adapter.MergeBranch(context.Background(), repo, "tok", "main", "arena/11111111-clean", "", "Adopt clean")
		if err != nil || res.MergeCommitSHA != "merged5678" {
			t.Fatalf("MergeBranch() = %+v, err = %v", res, err)
		}
		if _, err := adapter.MergeBranch(context.Background(), repo, "tok", "main", "conflict", "", "Adopt conflict"); !errors.Is(err, gitadapter.ErrMergeConflict) {
			t.Fatalf("MergeBranch(conflict) err = %v, want ErrMergeConflict", err)
		}
	})

	t.Run("create branch pins baseCommitSHA across providers", func(t *testing.T) {
		t.Parallel()
		const pinnedSHA = "0123456789abcdef0123456789abcdef01234567"

		ghClient := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.Method == http.MethodGet && strings.Contains(req.URL.Path, "/git/ref/heads/") {
					t.Fatalf("unexpected baseBranch lookup when baseCommitSHA is pinned: %s", req.URL.Path)
				}
				if req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/git/refs") {
					raw, _ := io.ReadAll(req.Body)
					if !strings.Contains(string(raw), pinnedSHA) {
						t.Fatalf("github POST /git/refs missing pinned sha: %s", string(raw))
					}
					return &http.Response{StatusCode: http.StatusCreated, Body: io.NopCloser(strings.NewReader(`{}`)), Header: make(http.Header)}, nil
				}
				return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
			}),
		}
		ghRes, err := gitadapter.NewHTTPAdapter(ghClient).CreateBranch(context.Background(), gitadapter.Repository{
			Provider: "github", RemoteURL: "https://github.com/acme/web", Owner: "acme", RepoName: "web", DefaultBranch: "main",
		}, "tok", "main", pinnedSHA, "arena/11111111-pinned")
		if err != nil || ghRes.CommitSHA != pinnedSHA {
			t.Fatalf("github pinned CreateBranch = %+v, err = %v", ghRes, err)
		}

		glClient := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				raw, _ := io.ReadAll(req.Body)
				if !strings.Contains(string(raw), `"ref":"`+pinnedSHA+`"`) {
					t.Fatalf("gitlab branch body = %s, want pinned ref", string(raw))
				}
				return &http.Response{StatusCode: http.StatusCreated, Body: io.NopCloser(strings.NewReader(`{"commit":{"id":"` + pinnedSHA + `"}}`)), Header: make(http.Header)}, nil
			}),
		}
		glRes, err := gitadapter.NewHTTPAdapter(glClient).CreateBranch(context.Background(), gitadapter.Repository{
			Provider: "gitlab", RemoteURL: "https://gitlab.example.com/acme/web", Owner: "acme", RepoName: "web", DefaultBranch: "main",
		}, "tok", "main", pinnedSHA, "arena/11111111-pinned")
		if err != nil || glRes.CommitSHA != pinnedSHA {
			t.Fatalf("gitlab pinned CreateBranch = %+v, err = %v", glRes, err)
		}

		fjClient := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				raw, _ := io.ReadAll(req.Body)
				if !strings.Contains(string(raw), `"old_ref_name":"`+pinnedSHA+`"`) {
					t.Fatalf("forgejo branch body = %s, want old_ref_name", string(raw))
				}
				return &http.Response{StatusCode: http.StatusCreated, Body: io.NopCloser(strings.NewReader(`{"commit":{"id":"` + pinnedSHA + `"}}`)), Header: make(http.Header)}, nil
			}),
		}
		fjRes, err := gitadapter.NewHTTPAdapter(fjClient).CreateBranch(context.Background(), gitadapter.Repository{
			Provider: "forgejo", RemoteURL: "http://forgejo:3000/acme/web", Owner: "acme", RepoName: "web", DefaultBranch: "main",
		}, "tok", "main", pinnedSHA, "arena/11111111-pinned")
		if err != nil || fjRes.CommitSHA != pinnedSHA {
			t.Fatalf("forgejo pinned CreateBranch = %+v, err = %v", fjRes, err)
		}
	})

	t.Run("merge retries reuse existing MR/PR on 409 and GitHub 204 falls back to HEAD SHA", func(t *testing.T) {
		t.Parallel()

		// GitHub 204 No Content falls back to GetHeadCommitSHA.
		gh204 := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/merges") {
					return &http.Response{StatusCode: http.StatusNoContent, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
				}
				if req.Method == http.MethodGet && strings.HasSuffix(req.URL.Path, "/git/ref/heads/main") {
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"object":{"sha":"head204sha"}}`)), Header: make(http.Header)}, nil
				}
				return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
			}),
		}
		ghRes, err := gitadapter.NewHTTPAdapter(gh204).MergeBranch(context.Background(), gitadapter.Repository{
			Provider: "github", RemoteURL: "https://github.com/acme/web", Owner: "acme", RepoName: "web", DefaultBranch: "main",
		}, "tok", "main", "arena/branch", "", "No-op merge")
		if err != nil || ghRes.MergeCommitSHA != "head204sha" {
			t.Fatalf("github 204 MergeBranch = %+v, err = %v", ghRes, err)
		}

		// GitLab: POST MR returns 409 -> skips fork MR (!13) and reuses same-project open MR (!42) -> PUT merge succeeds.
		glClient := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				switch {
				case req.Method == http.MethodGet && strings.Contains(req.URL.Path, "/repository/branches/"):
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"commit":{"id":"glhead999"}}`)), Header: make(http.Header)}, nil
				case req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/merge_requests"):
					return &http.Response{StatusCode: http.StatusConflict, Body: io.NopCloser(strings.NewReader(`{"message":"Another open merge request already exists"}`)), Header: make(http.Header)}, nil
				case req.Method == http.MethodGet && strings.HasSuffix(req.URL.Path, "/merge_requests"):
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`[
						{"iid":13,"web_url":"https://gitlab.example.com/attacker/web/-/merge_requests/13","source_branch":"arena/branch","target_branch":"main","source_project_id":999,"target_project_id":10},
						{"iid":42,"web_url":"https://gitlab.example.com/acme/web/-/merge_requests/42","source_branch":"arena/branch","target_branch":"main","source_project_id":10,"target_project_id":10}
					]`)), Header: make(http.Header)}, nil
				case req.Method == http.MethodPut && strings.HasSuffix(req.URL.Path, "/merge_requests/42/merge"):
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"merge_commit_sha":"glmerged42"}`)), Header: make(http.Header)}, nil
				case req.Method == http.MethodPut && strings.HasSuffix(req.URL.Path, "/merge_requests/13/merge"):
					t.Fatalf("merged fork MR !13 instead of same-project MR !42")
					return nil, nil
				default:
					return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
				}
			}),
		}
		glAdapter := gitadapter.NewHTTPAdapter(glClient)
		glRepo := gitadapter.Repository{Provider: "gitlab", RemoteURL: "https://gitlab.example.com/acme/web", Owner: "acme", RepoName: "web", DefaultBranch: "main"}
		if glHead, err := glAdapter.GetHeadCommitSHA(context.Background(), glRepo, "tok", "main"); err != nil || glHead != "glhead999" {
			t.Fatalf("gitlab GetHeadCommitSHA = %q, err = %v", glHead, err)
		}
		glMerged, err := glAdapter.MergeBranch(context.Background(), glRepo, "tok", "main", "arena/branch", "", "Retry GL merge")
		if err != nil || glMerged.MergeCommitSHA != "glmerged42" || glMerged.PRURL == "" {
			t.Fatalf("gitlab MergeBranch retry = %+v, err = %v", glMerged, err)
		}

		// Forgejo: POST pull returns 409 -> skips fork PR (#66) and reuses same-repo open PR (#77) -> merge succeeds.
		fjClient := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				switch {
				case req.Method == http.MethodGet && strings.Contains(req.URL.Path, "/branches/"):
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"commit":{"id":"fjmerged77"}}`)), Header: make(http.Header)}, nil
				case req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/pulls"):
					return &http.Response{StatusCode: http.StatusConflict, Body: io.NopCloser(strings.NewReader(`{"message":"pull request already exists"}`)), Header: make(http.Header)}, nil
				case req.Method == http.MethodGet && strings.HasSuffix(req.URL.Path, "/pulls"):
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`[
						{"number":66,"html_url":"http://forgejo:3000/acme/web/pulls/66","base":{"ref":"main","repo_id":10,"repo":{"id":10,"full_name":"acme/web"}},"head":{"ref":"arena/branch","label":"attacker:arena/branch","repo_id":99,"repo":{"id":99,"full_name":"attacker/web"}}},
						{"number":77,"html_url":"http://forgejo:3000/acme/web/pulls/77","base":{"ref":"main","repo_id":10,"repo":{"id":10,"full_name":"acme/web"}},"head":{"ref":"arena/branch","label":"acme:arena/branch","repo_id":10,"repo":{"id":10,"full_name":"acme/web"}}}
					]`)), Header: make(http.Header)}, nil
				case req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/pulls/77/merge"):
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{}`)), Header: make(http.Header)}, nil
				case req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/pulls/66/merge"):
					t.Fatalf("merged fork PR #66 instead of same-repo PR #77")
					return nil, nil
				default:
					return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
				}
			}),
		}
		fjAdapter := gitadapter.NewHTTPAdapter(fjClient)
		fjRepo := gitadapter.Repository{Provider: "forgejo", RemoteURL: "http://forgejo:3000/acme/web", Owner: "acme", RepoName: "web", DefaultBranch: "main"}
		if fjHead, err := fjAdapter.GetHeadCommitSHA(context.Background(), fjRepo, "tok", "main"); err != nil || fjHead != "fjmerged77" {
			t.Fatalf("forgejo GetHeadCommitSHA = %q, err = %v", fjHead, err)
		}
		fjMerged, err := fjAdapter.MergeBranch(context.Background(), fjRepo, "tok", "main", "arena/branch", "", "Retry FJ merge")
		if err != nil || fjMerged.MergeCommitSHA != "fjmerged77" || fjMerged.PRURL == "" {
			t.Fatalf("forgejo MergeBranch retry = %+v, err = %v", fjMerged, err)
		}

		// Forgejo negative cases: foreign fork, same-owner different-repo fork, or missing repo metadata must fail closed with ErrMergeConflict and NEVER call /merge.
		for _, tc := range []struct {
			name    string
			pullsJS string
		}{
			{
				name:    "foreign fork same head ref",
				pullsJS: `[{"number":81,"html_url":"http://forgejo:3000/acme/web/pulls/81","base":{"ref":"main","repo_id":10,"repo":{"id":10,"full_name":"acme/web"}},"head":{"ref":"arena/branch","label":"mallory:arena/branch","repo_id":999,"repo":{"id":999,"full_name":"mallory/web"}}}]`,
			},
			{
				name:    "same owner fork with mismatched repo_id and label without owner prefix",
				pullsJS: `[{"number":82,"html_url":"http://forgejo:3000/acme/web/pulls/82","base":{"ref":"main","repo_id":10,"repo":{"id":10,"full_name":"acme/web"}},"head":{"ref":"arena/branch","label":"acme:arena/branch","repo_id":88,"repo":{"id":88,"full_name":"acme/web-fork"}}}]`,
			},
			{
				name:    "missing same-repo metadata fails closed",
				pullsJS: `[{"number":83,"html_url":"http://forgejo:3000/acme/web/pulls/83","base":{"ref":"main"},"head":{"ref":"arena/branch","label":"arena/branch"}}]`,
			},
		} {
			forkOnlyClient := &http.Client{
				Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
					if req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/pulls") {
						return &http.Response{StatusCode: http.StatusConflict, Body: io.NopCloser(strings.NewReader(`{}`)), Header: make(http.Header)}, nil
					}
					if req.Method == http.MethodGet && strings.HasSuffix(req.URL.Path, "/pulls") {
						return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.pullsJS)), Header: make(http.Header)}, nil
					}
					if strings.HasSuffix(req.URL.Path, "/merge") {
						t.Fatalf("%s: attempted to merge unverified PR %s", tc.name, req.URL.Path)
					}
					return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
				}),
			}
			if _, err := gitadapter.NewHTTPAdapter(forkOnlyClient).MergeBranch(context.Background(), fjRepo, "tok", "main", "arena/branch", "", "Reject fork"); !errors.Is(err, gitadapter.ErrMergeConflict) {
				t.Fatalf("%s: err = %v, want ErrMergeConflict", tc.name, err)
			}
		}

		// GitLab negative case: only fork MR (source_project_id != target_project_id) fails closed with ErrMergeConflict and NEVER calls /merge.
		glForkClient := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/merge_requests") {
					return &http.Response{StatusCode: http.StatusConflict, Body: io.NopCloser(strings.NewReader(`{}`)), Header: make(http.Header)}, nil
				}
				if req.Method == http.MethodGet && strings.HasSuffix(req.URL.Path, "/merge_requests") {
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`[{"iid":91,"web_url":"https://gitlab.example.com/fork/web/-/merge_requests/91","source_branch":"arena/branch","target_branch":"main","source_project_id":555,"target_project_id":10}]`)), Header: make(http.Header)}, nil
				}
				if strings.HasSuffix(req.URL.Path, "/merge") {
					t.Fatalf("attempted to merge fork GitLab MR %s", req.URL.Path)
				}
				return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
			}),
		}
		if _, err := gitadapter.NewHTTPAdapter(glForkClient).MergeBranch(context.Background(), glRepo, "tok", "main", "arena/branch", "", "Reject fork MR"); !errors.Is(err, gitadapter.ErrMergeConflict) {
			t.Fatalf("gitlab fork MR err = %v, want ErrMergeConflict", err)
		}
	})

	t.Run("list branch commits for github, gitlab, forgejo, and source unavailable", func(t *testing.T) {
		t.Parallel()

		// GitHub compare
		ghClient := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.Header.Get("Authorization") != "Bearer tok-gh" {
					t.Fatalf("unexpected auth header: %q", req.Header.Get("Authorization"))
				}
				if !strings.Contains(req.URL.EscapedPath(), "/repos/acme/web/compare/main...feat%2Fdco-gate") {
					t.Fatalf("unexpected github compare path: %s", req.URL.EscapedPath())
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body: io.NopCloser(strings.NewReader(`{
						"commits":[
							{"sha":"c1","commit":{"message":"feat: one\n\nSigned-off-by: Alice <alice@example.com>","author":{"name":"Alice","email":"alice@example.com"}},"parents":[{"sha":"p0"}]},
							{"sha":"c2","commit":{"message":"Merge main","author":{"name":"Alice","email":"alice@example.com"}},"parents":[{"sha":"p1"},{"sha":"p2"}]}
						]
					}`)),
					Header: make(http.Header),
				}, nil
			}),
		}
		ghCommits, err := gitadapter.NewHTTPAdapter(ghClient).ListBranchCommits(context.Background(), gitadapter.Repository{
			Provider: "github", RemoteURL: "https://github.com/acme/web", Owner: "acme", RepoName: "web", DefaultBranch: "main",
		}, "tok-gh", "main", "feat/dco-gate")
		if err != nil || len(ghCommits) != 2 || ghCommits[0].SHA != "c1" || ghCommits[1].ParentCount != 2 {
			t.Fatalf("github ListBranchCommits = %+v, err = %v", ghCommits, err)
		}

		// GitLab compare
		glClient := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.URL.Query().Get("from") != "main" || req.URL.Query().Get("to") != "feat/dco-gate" {
					t.Fatalf("unexpected gitlab compare query: %s", req.URL.RawQuery)
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body: io.NopCloser(strings.NewReader(`{
						"commits":[
							{"id":"gl1","title":"fix: bug","message":"fix: bug\n\nSigned-off-by: Bob <bob@example.com>","author_name":"Bob","author_email":"bob@example.com","parent_ids":["p0"]}
						]
					}`)),
					Header: make(http.Header),
				}, nil
			}),
		}
		glCommits, err := gitadapter.NewHTTPAdapter(glClient).ListBranchCommits(context.Background(), gitadapter.Repository{
			Provider: "gitlab", RemoteURL: "https://gitlab.example.com/acme/web", Owner: "acme", RepoName: "web", DefaultBranch: "main",
		}, "tok-gl", "main", "feat/dco-gate")
		if err != nil || len(glCommits) != 1 || glCommits[0].SHA != "gl1" || glCommits[0].AuthorEmail != "bob@example.com" {
			t.Fatalf("gitlab ListBranchCommits = %+v, err = %v", glCommits, err)
		}

		// Forgejo compare
		fjClient := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.Header.Get("Authorization") != "token tok-fj" {
					t.Fatalf("unexpected forgejo auth header: %q", req.Header.Get("Authorization"))
				}
				if !strings.Contains(req.URL.EscapedPath(), "/api/v1/repos/acme/web/compare/main...feat%2Fdco-gate") {
					t.Fatalf("unexpected forgejo compare path: %s", req.URL.EscapedPath())
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body: io.NopCloser(strings.NewReader(`{
						"commits":[
							{"sha":"fj1","commit":{"message":"docs: readme","author":{"name":"Carol","email":"carol@example.com"}},"parents":[{"sha":"p0"}]}
						]
					}`)),
					Header: make(http.Header),
				}, nil
			}),
		}
		fjCommits, err := gitadapter.NewHTTPAdapter(fjClient).ListBranchCommits(context.Background(), gitadapter.Repository{
			Provider: "forgejo", RemoteURL: "http://forgejo:3000/acme/web", Owner: "acme", RepoName: "web", DefaultBranch: "main",
		}, "tok-fj", "main", "feat/dco-gate")
		if err != nil || len(fjCommits) != 1 || fjCommits[0].SHA != "fj1" || fjCommits[0].ParentCount != 1 {
			t.Fatalf("forgejo ListBranchCommits = %+v, err = %v", fjCommits, err)
		}

		// Error path -> ErrSourceUnavailable
		errClient := &http.Client{
			Transport: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusBadGateway, Body: io.NopCloser(strings.NewReader("down")), Header: make(http.Header)}, nil
			}),
		}
		if _, err := gitadapter.NewHTTPAdapter(errClient).ListBranchCommits(context.Background(), gitadapter.Repository{
			Provider: "github", RemoteURL: "https://github.com/acme/web", Owner: "acme", RepoName: "web", DefaultBranch: "main",
		}, "tok", "main", "feat/dco-gate"); !errors.Is(err, gitadapter.ErrSourceUnavailable) {
			t.Fatalf("errClient ListBranchCommits err = %v, want ErrSourceUnavailable", err)
		}
	})

	t.Run("pagination, truncation fail-closed, and MergeBranch SHA pinning", func(t *testing.T) {
		t.Parallel()

		// GitHub compare >250 commits falls back to /commits pagination down to merge_base_commit.sha
		ghPaged := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				switch {
				case strings.Contains(req.URL.Path, "/compare/"):
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     make(http.Header),
						Body: io.NopCloser(strings.NewReader(`{
							"total_commits": 251,
							"merge_base_commit": {"sha": "base000"},
							"commits": []
						}`)),
					}, nil
				case strings.HasSuffix(req.URL.Path, "/commits"):
					page := req.URL.Query().Get("page")
					switch page {
					case "", "1":
						var items []map[string]any
						for i := range 100 {
							items = append(items, map[string]any{
								"sha":     fmt.Sprintf("c-%03d", i),
								"commit":  map[string]any{"message": "msg", "author": map[string]string{"name": "A", "email": "a@x.com"}},
								"parents": []map[string]string{{"sha": "prev"}},
							})
						}
						raw, _ := json.Marshal(items)
						return &http.Response{
							StatusCode: http.StatusOK,
							Header:     make(http.Header),
							Body:       io.NopCloser(strings.NewReader(string(raw))),
						}, nil
					case "2":
						var items []map[string]any
						for i := 100; i < 200; i++ {
							items = append(items, map[string]any{
								"sha":     fmt.Sprintf("c-%03d", i),
								"commit":  map[string]any{"message": "msg", "author": map[string]string{"name": "A", "email": "a@x.com"}},
								"parents": []map[string]string{{"sha": "prev"}},
							})
						}
						raw, _ := json.Marshal(items)
						return &http.Response{
							StatusCode: http.StatusOK,
							Header:     make(http.Header),
							Body:       io.NopCloser(strings.NewReader(string(raw))),
						}, nil
					default:
						var items []map[string]any
						for i := 200; i < 251; i++ {
							items = append(items, map[string]any{
								"sha":     fmt.Sprintf("c-%03d", i),
								"commit":  map[string]any{"message": "msg", "author": map[string]string{"name": "A", "email": "a@x.com"}},
								"parents": []map[string]string{{"sha": "prev"}},
							})
						}
						items = append(items, map[string]any{
							"sha":     "base000",
							"commit":  map[string]any{"message": "base", "author": map[string]string{"name": "A", "email": "a@x.com"}},
							"parents": []map[string]string{},
						})
						raw, _ := json.Marshal(items)
						return &http.Response{
							StatusCode: http.StatusOK,
							Header:     make(http.Header),
							Body:       io.NopCloser(strings.NewReader(string(raw))),
						}, nil
					}
				default:
					return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(""))}, nil
				}
			}),
		}
		commits, err := gitadapter.NewHTTPAdapter(ghPaged).ListBranchCommits(context.Background(), gitadapter.Repository{
			Provider: "github", RemoteURL: "https://github.com/acme/web", Owner: "acme", RepoName: "web", DefaultBranch: "main",
		}, "tok", "main", "feat/large")
		if err != nil || len(commits) != 251 {
			t.Fatalf("github fallback pagination commits len=%d err=%v, want 251 commits before merge_base", len(commits), err)
		}

		// Incomplete GitHub fallback walk (fewer commits than compare.total_commits) fails closed.
		ghIncomplete := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if strings.Contains(req.URL.Path, "/compare/") {
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     make(http.Header),
						Body: io.NopCloser(strings.NewReader(`{
							"total_commits": 300,
							"merge_base_commit": {"sha": "base000"},
							"commits": []
						}`)),
					}, nil
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body: io.NopCloser(strings.NewReader(`[
						{"sha":"head1","commit":{"message":"c1","author":{"name":"A","email":"a@x.com"}},"parents":[{"sha":"base000"}]},
						{"sha":"base000","commit":{"message":"base","author":{"name":"A","email":"a@x.com"}},"parents":[]}
					]`)),
				}, nil
			}),
		}
		if _, err := gitadapter.NewHTTPAdapter(ghIncomplete).ListBranchCommits(context.Background(), gitadapter.Repository{
			Provider: "github", RemoteURL: "https://github.com/acme/web", Owner: "acme", RepoName: "web", DefaultBranch: "main",
		}, "tok", "main", "feat/large"); !errors.Is(err, gitadapter.ErrSourceUnavailable) {
			t.Fatalf("incomplete github fallback walk err = %v, want ErrSourceUnavailable", err)
		}

		// GitLab compare_timeout fails closed
		glTimeout := &http.Client{
			Transport: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(`{"compare_timeout":true,"commits":[]}`)),
				}, nil
			}),
		}
		if _, err := gitadapter.NewHTTPAdapter(glTimeout).ListBranchCommits(context.Background(), gitadapter.Repository{
			Provider: "gitlab", RemoteURL: "https://gitlab.example.com/acme/web", Owner: "acme", RepoName: "web", DefaultBranch: "main",
		}, "tok", "main", "feat/large"); !errors.Is(err, gitadapter.ErrSourceUnavailable) {
			t.Fatalf("gitlab compare_timeout err = %v, want ErrSourceUnavailable", err)
		}

		// GitHub MergeBranch pins expectedHeadSHA in body
		var ghMergeBody string
		ghPin := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				raw, _ := io.ReadAll(req.Body)
				ghMergeBody = string(raw)
				return &http.Response{
					StatusCode: http.StatusCreated,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(`{"sha":"merge999"}`)),
				}, nil
			}),
		}
		if _, err := gitadapter.NewHTTPAdapter(ghPin).MergeBranch(context.Background(), gitadapter.Repository{
			Provider: "github", RemoteURL: "https://github.com/acme/web", Owner: "acme", RepoName: "web", DefaultBranch: "main",
		}, "tok", "main", "arena/cand-a", "pinned-sha-123", "Adopt cand A"); err != nil {
			t.Fatalf("pinned MergeBranch err = %v", err)
		}
		if !strings.Contains(ghMergeBody, `"head":"pinned-sha-123"`) {
			t.Fatalf("github MergeBranch body = %s, want pinned head SHA", ghMergeBody)
		}
	})
}
