package gitadapter_test

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/gitadapter"
)

func TestChangedFilesFromProvider(t *testing.T) {
	for _, provider := range []string{"github", "gitlab", "forgejo"} {
		t.Run(provider, func(t *testing.T) {
			const oldTree = `[{"type":"blob","path":"old.md","id":"1","sha":"1","mode":"100644"}]`
			const newTree = `[{"type":"blob","path":"new.md","id":"1","sha":"1","mode":"100644"}]`
			client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				var body string
				q := r.URL.Query()
				switch {
				case provider == "github" && strings.Contains(r.URL.Path, "/compare/"):
					body = `{"files":[{"filename":"new.md","previous_filename":"old.md"}]}`
				case strings.HasSuffix(r.URL.Path, "/merge_base"):
					body = `{"id":"0000000"}`
				case provider == "gitlab" && q.Get("page") == "2":
					body = "[]"
				case q.Get("ref") == "0000000":
					body = oldTree
				case q.Get("ref") == "1111111":
					body = newTree
				case provider == "forgejo" && strings.Contains(r.URL.Path, "/compare/"):
					body = `{"total_commits":1,"commits":[{"sha":"1111111","parents":[{"sha":"0000000"}]}]}`
				case strings.HasSuffix(r.URL.Path, "/trees/0000000"):
					body = `{"tree":` + oldTree + `}`
				case strings.HasSuffix(r.URL.Path, "/trees/1111111"):
					body = `{"tree":` + newTree + `}`
				default:
					t.Fatalf("unexpected provider request: %v", r.URL)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
			})}
			adapter := gitadapter.NewHTTPAdapter(client)
			files, err := adapter.ListChangedFiles(t.Context(), gitadapter.Repository{Provider: provider, RemoteURL: "https://git.example/acme/test", Owner: "acme", RepoName: "test"}, "", "main", "1111111")
			slices.Sort(files)
			if err != nil || !slices.Equal(files, []string{"new.md", "old.md"}) {
				t.Fatalf("changed files: %v, err=%v", files, err)
			}
		})
	}
}

func TestIncompleteChangedFilesAreRejected(t *testing.T) {
	for _, tc := range []struct{ provider, response string }{
		{"github", "{}"},
		{"gitlab", "{}"},
		{"forgejo", `{"total_commits":2,"commits":[]}`},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.response)), Header: http.Header{}}, nil
			})}
			_, err := gitadapter.NewHTTPAdapter(client).ListChangedFiles(t.Context(),
				gitadapter.Repository{Provider: tc.provider, RemoteURL: "https://git.example/acme/test", Owner: "acme", RepoName: "test"},
				"", "main", "1111111")
			if err == nil {
				t.Fatal("incomplete comparison was accepted")
			}
		})
	}
}
