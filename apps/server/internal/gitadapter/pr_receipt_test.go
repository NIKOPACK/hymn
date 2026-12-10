package gitadapter_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/gitadapter"
)

func TestPullRequestReceiptUsesUpstreamPaths(t *testing.T) {
	for _, provider := range []string{"github", "forgejo", "gitlab"} {
		t.Run(provider, func(t *testing.T) {
			remote := "https://github.com/acme/core"
			if provider == "forgejo" {
				remote = "http://forgejo:3000/acme/core"
			}
			if provider == "gitlab" {
				remote = "https://gitlab.com/acme/core"
			}
			sha := strings.Repeat("a", 40)
			client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				var body string
				switch {
				case provider == "gitlab" && strings.HasSuffix(req.URL.Path, "/merge_requests/3/changes"):
					body = fmt.Sprintf(`{"iid":3,"state":"opened","source_project_id":2,"target_project_id":2,"source_branch":"topic","target_branch":"main","sha":%q,"diff_refs":{"head_sha":%q},"web_url":%q,"changes_count":"1","changes":[{"old_path":"old.go","new_path":"new.go"}]}`, sha, sha, remote+"/-/merge_requests/3")
				case strings.HasSuffix(req.URL.Path, "/pulls/3"):
					body = fmt.Sprintf(`{"number":3,"state":"open","html_url":%q,"changed_files":1,"head":{"ref":"topic","sha":%q,"repo":{"full_name":"acme/core"}},"base":{"ref":"main","sha":"base","repo":{"full_name":"acme/core"}}}`, remote+"/pulls/3", sha)
				case strings.HasSuffix(req.URL.Path, "/pulls/3/files"):
					body = "[]"
					if req.URL.Query().Get("page") == "1" {
						body = `[{"filename":"new.go","previous_filename":"old.go"}]`
					}
				default:
					t.Fatalf("unexpected provider path %s", req.URL.Path)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
			})}
			result, err := gitadapter.NewHTTPAdapter(client).GetPullRequestReceipt(context.Background(), gitadapter.Repository{Provider: provider, Owner: "acme", RepoName: "core", RemoteURL: remote}, "", 3)
			if err != nil || result.HeadSHA != sha || result.HeadBranch != "topic" || result.BaseBranch != "main" || !slices.Contains(result.Paths, "new.go") || !slices.Contains(result.Paths, "old.go") {
				t.Fatalf("upstream receipt = %+v, err = %v", result, err)
			}
		})
	}
}
