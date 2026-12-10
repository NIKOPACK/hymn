package gitadapter_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/gitadapter"
)

func TestPropertyGitHubIncompleteCommitWalkFailsClosed(t *testing.T) {
	t.Parallel()

	const seed uint64 = 0x61700009
	rng := rand.New(rand.NewPCG(seed, seed^0x7171))

	for trial := range 40 {
		totalCommits := 251 + rng.IntN(110) // >250 compare cap triggers /commits walk
		var walkedCount int
		if trial%2 == 0 {
			walkedCount = totalCommits
		} else {
			walkedCount = 1 + rng.IntN(totalCommits-1)
		}

		// Synthesize walkedCount unique commit items + merge base sentinel.
		allItems := make([]map[string]any, 0, walkedCount+1)
		for i := range walkedCount {
			allItems = append(allItems, map[string]any{
				"sha":     fmt.Sprintf("c-%d-%04d", trial, i),
				"commit":  map[string]any{"message": "commit msg", "author": map[string]string{"name": "Dev", "email": "dev@hymn.test"}},
				"parents": []map[string]string{{"sha": "prev"}},
			})
		}
		allItems = append(allItems, map[string]any{
			"sha":     "merge-base-sha",
			"commit":  map[string]any{"message": "base", "author": map[string]string{"name": "Dev", "email": "dev@hymn.test"}},
			"parents": []map[string]string{},
		})

		client := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				switch {
				case strings.Contains(req.URL.Path, "/compare/"):
					body := fmt.Sprintf(`{"total_commits": %d, "merge_base_commit": {"sha": "merge-base-sha"}, "commits": []}`, totalCommits)
					return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
				case strings.HasSuffix(req.URL.Path, "/commits"):
					page := 1
					if rawPage := req.URL.Query().Get("page"); rawPage != "" {
						if parsed, err := strconv.Atoi(rawPage); err == nil && parsed > 0 {
							page = parsed
						}
					}
					const perPage = 100
					start := (page - 1) * perPage
					var slice []map[string]any
					if start < len(allItems) {
						end := start + perPage
						if end > len(allItems) {
							end = len(allItems)
						}
						slice = allItems[start:end]
					}
					raw, _ := json.Marshal(slice)
					return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(raw)))}, nil
				default:
					return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(""))}, nil
				}
			}),
		}

		commits, err := gitadapter.NewHTTPAdapter(client).ListBranchCommits(context.Background(), gitadapter.Repository{
			Provider:      "github",
			RemoteURL:     "https://github.com/acme/web",
			Owner:         "acme",
			RepoName:      "web",
			DefaultBranch: "main",
		}, "tok", "main", "feat/prop")

		if walkedCount < totalCommits {
			if !errors.Is(err, gitadapter.ErrSourceUnavailable) {
				t.Fatalf("trial=%d (walked=%d < total=%d): err=%v, want ErrSourceUnavailable", trial, walkedCount, totalCommits, err)
			}
		} else {
			if err != nil {
				t.Fatalf("trial=%d (walked=%d == total=%d): unexpected err=%v", trial, walkedCount, totalCommits, err)
			}
			if len(commits) != walkedCount {
				t.Fatalf("trial=%d: len(commits)=%d, want %d", trial, len(commits), walkedCount)
			}
		}
	}
}
