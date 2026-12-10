package gitadapter

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/hymn-dev/hymn/apps/server/internal/filelane"
)

// ErrInvalidReceipt indicates that the upstream pull request cannot be attributed to the job.
var ErrInvalidReceipt = errors.New("gitadapter: pull request does not match job")

// PullRequestReceipt describes the upstream PR snapshot whose changed paths were inspected.
type PullRequestReceipt struct {
	URL, HeadSHA, HeadBranch, BaseBranch string
	Paths                                []string
}

type pullRef struct {
	Ref  string
	SHA  string
	Repo struct {
		FullName string `json:"full_name"`
	}
}

type providerPull struct {
	Number       int32
	State        string
	HTMLURL      string `json:"html_url"`
	Head, Base   pullRef
	ChangedFiles *int `json:"changed_files"`
}

// GetPullRequestReceipt reads the open pull request and its changed paths from the linked repository.
func (a *HTTPAdapter) GetPullRequestReceipt(ctx context.Context, repo Repository, token string, number int32) (PullRequestReceipt, error) {
	origin, err := originFromRemote(repo.RemoteURL)
	if err != nil {
		return PullRequestReceipt{}, err
	}
	if repo.Provider == "gitlab" {
		return a.gitlabReceipt(ctx, repo, token, origin, number)
	}
	base, auth := origin+"/api/v1", "token"
	if repo.Provider == "github" {
		base, err = githubAPIBase(repo.RemoteURL)
		if err != nil {
			return PullRequestReceipt{}, err
		}
		auth = "Bearer"
	} else if repo.Provider != "forgejo" {
		return PullRequestReceipt{}, ErrSourceUnavailable
	}
	target := fmt.Sprintf("%s/repos/%s/%s/pulls/%d", base, url.PathEscape(repo.Owner), url.PathEscape(repo.RepoName), number)
	var first providerPull
	if err := a.doJSON(ctx, http.MethodGet, target, token, auth, nil, &first); err != nil {
		return PullRequestReceipt{}, err
	}
	fullName := repo.Owner + "/" + repo.RepoName
	if first.Number != number || first.State != "open" || first.Head.SHA == "" || first.HTMLURL == "" ||
		!strings.EqualFold(first.Head.Repo.FullName, fullName) || !strings.EqualFold(first.Base.Repo.FullName, fullName) {
		return PullRequestReceipt{}, ErrInvalidReceipt
	}
	var paths []string
	fileCount := 0
	for page := 1; ; page++ {
		var files []struct {
			Filename string
			Previous string `json:"previous_filename"`
		}
		pageURL := fmt.Sprintf("%s/files?page=%d&per_page=50&limit=50", target, page)
		if err := a.doJSON(ctx, http.MethodGet, pageURL, token, auth, nil, &files); err != nil {
			return PullRequestReceipt{}, err
		}
		if len(files) == 0 {
			break
		}
		fileCount += len(files)
		if fileCount > filelane.MaxPathsPerClaim {
			return PullRequestReceipt{}, ErrInvalidReceipt
		}
		for _, f := range files {
			if f.Filename == "" {
				return PullRequestReceipt{}, ErrSourceUnavailable
			}
			paths = append(paths, f.Filename)
			if f.Previous != "" && f.Previous != f.Filename {
				paths = append(paths, f.Previous)
			}
		}
	}
	if len(paths) == 0 || (first.ChangedFiles != nil && *first.ChangedFiles != fileCount) {
		return PullRequestReceipt{}, ErrSourceUnavailable
	}
	var last providerPull
	if err := a.doJSON(ctx, http.MethodGet, target, token, auth, nil, &last); err != nil {
		return PullRequestReceipt{}, err
	}
	if last.State != first.State || last.Base != first.Base || last.Head != first.Head || last.HTMLURL != first.HTMLURL {
		return PullRequestReceipt{}, ErrInvalidReceipt
	}
	return PullRequestReceipt{URL: first.HTMLURL, HeadSHA: first.Head.SHA, HeadBranch: first.Head.Ref, BaseBranch: first.Base.Ref, Paths: paths}, nil
}

func (a *HTTPAdapter) gitlabReceipt(ctx context.Context, repo Repository, token, origin string, number int32) (PullRequestReceipt, error) {
	target := fmt.Sprintf("%s/api/v4/projects/%s/merge_requests/%d/changes", origin, url.PathEscape(repo.Owner+"/"+repo.RepoName), number)
	var mr struct {
		IID           int32
		State, SHA    string
		URL           string `json:"web_url"`
		Head          string `json:"source_branch"`
		Base          string `json:"target_branch"`
		SourceProject int64  `json:"source_project_id"`
		TargetProject int64  `json:"target_project_id"`
		DiffRefs      struct {
			Head string `json:"head_sha"`
		} `json:"diff_refs"`
		Overflow bool
		Count    string `json:"changes_count"`
		Changes  []struct {
			Old string `json:"old_path"`
			New string `json:"new_path"`
		}
	}
	if err := a.doJSON(ctx, http.MethodGet, target, token, "Bearer", nil, &mr); err != nil {
		return PullRequestReceipt{}, err
	}
	if mr.IID != number || mr.State != "opened" || mr.SourceProject == 0 || mr.SourceProject != mr.TargetProject {
		return PullRequestReceipt{}, ErrInvalidReceipt
	}
	count, err := strconv.Atoi(mr.Count)
	if err != nil || count != len(mr.Changes) || count == 0 || count > filelane.MaxPathsPerClaim || mr.Overflow || mr.SHA == "" || mr.DiffRefs.Head != mr.SHA {
		return PullRequestReceipt{}, ErrSourceUnavailable
	}
	var paths []string
	for _, f := range mr.Changes {
		if f.Old == "" || f.New == "" {
			return PullRequestReceipt{}, ErrSourceUnavailable
		}
		paths = append(paths, f.New)
		if f.Old != f.New {
			paths = append(paths, f.Old)
		}
	}
	slices.Sort(paths)
	return PullRequestReceipt{URL: mr.URL, HeadSHA: mr.SHA, HeadBranch: mr.Head, BaseBranch: mr.Base, Paths: slices.Compact(paths)}, nil
}
