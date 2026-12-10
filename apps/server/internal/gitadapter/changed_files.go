package gitadapter

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// RemovedFileLister optionally exposes which changed files were deleted or renamed away at head.
type RemovedFileLister interface {
	ListChangedAndRemovedFiles(ctx context.Context, repo Repository, token, baseBranch, headSHA string) (changed []string, removed []string, err error)
}

// ListChangedFiles returns paths changed between the branch merge base and the pinned head.
// Partial or unsupported provider responses cannot be used as evidence for a passing gate.
func (a *HTTPAdapter) ListChangedFiles(ctx context.Context, repo Repository, token, baseBranch, headSHA string) ([]string, error) {
	changed, _, err := a.ListChangedAndRemovedFiles(ctx, repo, token, baseBranch, headSHA)
	return changed, err
}

// ListChangedAndRemovedFiles returns both all changed paths (including deleted/renamed-from paths)
// and the subset of paths removed or renamed away at headSHA.
func (a *HTTPAdapter) ListChangedAndRemovedFiles(ctx context.Context, repo Repository, token, baseBranch, headSHA string) ([]string, []string, error) {
	if err := ValidateBranchName(baseBranch); err != nil {
		return nil, nil, err
	}
	if err := ValidateBranchName(headSHA); err != nil {
		return nil, nil, err
	}
	origin, err := originFromRemote(repo.RemoteURL)
	if err != nil {
		return nil, nil, err
	}
	repoPath := url.PathEscape(repo.Owner) + "/" + url.PathEscape(repo.RepoName)
	switch repo.Provider {
	case "github":
		apiBase, err := githubAPIBase(repo.RemoteURL)
		if err != nil {
			return nil, nil, err
		}
		var result struct {
			Files *[]struct {
				Name     string `json:"filename"`
				Previous string `json:"previous_filename"`
				Status   string `json:"status"`
			} `json:"files"`
		}
		target := apiBase + "/repos/" + repoPath + "/compare/" + url.PathEscape(baseBranch) + "..." + url.PathEscape(headSHA) + "?per_page=1"
		if err := a.doJSON(ctx, http.MethodGet, target, token, "Bearer", nil, &result); err != nil {
			return nil, nil, err
		}
		if result.Files == nil || len(*result.Files) >= 300 {
			return nil, nil, fmt.Errorf("%w: GitHub changed-file list is missing or at the comparison limit", ErrSourceUnavailable)
		}
		var paths []string
		var removed []string
		for _, f := range *result.Files {
			paths = append(paths, f.Name)
			if strings.EqualFold(f.Status, "removed") {
				removed = append(removed, f.Name)
			}
			if f.Previous != "" {
				paths = append(paths, f.Previous)
				removed = append(removed, f.Previous)
			}
		}
		return paths, removed, nil
	case "gitlab":
		project := origin + "/api/v4/projects/" + url.PathEscape(repo.Owner+"/"+repo.RepoName) + "/repository/"
		q := url.Values{"refs[]": {baseBranch, headSHA}}
		var mergeBase struct {
			ID string `json:"id"`
		}
		if err := a.doJSON(ctx, http.MethodGet, project+"merge_base?"+q.Encode(), token, "Bearer", nil, &mergeBase); err != nil {
			return nil, nil, err
		}
		if mergeBase.ID == "" {
			return nil, nil, fmt.Errorf("%w: GitLab did not return a merge base", ErrSourceUnavailable)
		}
		return diffTreesWithRemoved(mergeBase.ID, headSHA, func(ref string) (map[string]string, error) {
			files := make(map[string]string)
			for page := 1; page <= 100; page++ {
				var rows []struct{ ID, Path, Type, Mode string }
				target := fmt.Sprintf("%stree?recursive=true&ref=%s&per_page=100&page=%d", project, url.QueryEscape(ref), page)
				if err := a.doJSON(ctx, http.MethodGet, target, token, "Bearer", nil, &rows); err != nil {
					return nil, err
				}
				if rows == nil {
					return nil, fmt.Errorf("%w: GitLab returned no tree", ErrSourceUnavailable)
				}
				for _, row := range rows {
					if row.Type != "tree" {
						files[row.Path] = row.Mode + ":" + row.ID
					}
				}
				if len(rows) == 0 {
					return files, nil
				}
			}
			return nil, fmt.Errorf("%w: GitLab repository tree exceeds scan budget", ErrSourceUnavailable)
		})
	case "forgejo":
		api := origin + "/api/v1/repos/" + repoPath
		var result struct {
			Total   int                `json:"total_commits"`
			Commits []githubCommitItem `json:"commits"`
		}
		target := api + "/compare/" + url.PathEscape(baseBranch) + "..." + url.PathEscape(headSHA) + "?files=false&verification=false"
		if err := a.doJSON(ctx, http.MethodGet, target, token, "token", nil, &result); err != nil {
			return nil, nil, err
		}
		if result.Commits == nil || len(result.Commits) != result.Total {
			return nil, nil, fmt.Errorf("%w: Forgejo returned an incomplete commit comparison", ErrSourceUnavailable)
		}
		if len(result.Commits) == 0 {
			return []string{}, nil, nil
		}
		inBranch := make(map[string]bool, len(result.Commits))
		for _, c := range result.Commits {
			inBranch[c.SHA] = true
		}
		if !inBranch[headSHA] {
			return nil, nil, fmt.Errorf("%w: Forgejo comparison omits the pinned head", ErrSourceUnavailable)
		}
		// Forgejo 10 returns the branch's commits without a merge-base field.
		// A single parent outside this set identifies the common ancestor unambiguously.
		base := ""
		for _, c := range result.Commits {
			for _, p := range c.Parents {
				if !inBranch[p.SHA] {
					if base != "" && p.SHA != base {
						return nil, nil, fmt.Errorf("%w: Forgejo comparison has multiple possible merge bases", ErrSourceUnavailable)
					}
					base = p.SHA
				}
			}
		}
		if base == "" {
			return nil, nil, fmt.Errorf("%w: Forgejo comparison has no merge base", ErrSourceUnavailable)
		}
		return diffTreesWithRemoved(base, headSHA, func(ref string) (map[string]string, error) {
			var tree struct {
				Truncated bool                                     `json:"truncated"`
				Tree      []struct{ Path, SHA, Type, Mode string } `json:"tree"`
			}
			if err := a.doJSON(ctx, http.MethodGet, api+"/git/trees/"+url.PathEscape(ref)+"?recursive=true", token, "token", nil, &tree); err != nil {
				return nil, err
			}
			if tree.Tree == nil || tree.Truncated {
				return nil, fmt.Errorf("%w: incomplete Forgejo repository tree", ErrSourceUnavailable)
			}
			files := make(map[string]string, len(tree.Tree))
			for _, row := range tree.Tree {
				if row.Type != "tree" {
					files[row.Path] = row.Mode + ":" + row.SHA
				}
			}
			return files, nil
		})
	default:
		return nil, nil, fmt.Errorf("%w: unsupported provider %q", ErrSourceUnavailable, repo.Provider)
	}
}

func diffTreesWithRemoved(base, head string, load func(string) (map[string]string, error)) ([]string, []string, error) {
	before, err := load(base)
	if err != nil {
		return nil, nil, err
	}
	after, err := load(head)
	if err != nil {
		return nil, nil, err
	}
	var paths []string
	var removed []string
	for path, id := range before {
		afterID, exists := after[path]
		if afterID != id {
			paths = append(paths, path)
			if !exists {
				removed = append(removed, path)
			}
		}
	}
	for path := range after {
		if _, ok := before[path]; !ok {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	slices.Sort(removed)
	return paths, removed, nil
}
