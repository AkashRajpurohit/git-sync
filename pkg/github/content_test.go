package github

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newGitHubAPI(t *testing.T, routes map[string]http.HandlerFunc) *GitHubClient {
	t.Helper()

	mux := http.NewServeMux()
	for pattern, handler := range routes {
		mux.HandleFunc(pattern, handler)
	}
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	client := NewGitHubClient([]string{"secret"})
	client.apiURL = server.URL + "/"
	return client
}

func respond(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, body)
	}
}

const pullsPage = `[
	{"number": 9, "title": "New", "state": "closed", "updated_at": "2024-03-03T00:00:00Z", "merged_at": "2024-03-02T00:00:00Z", "merge_commit_sha": "m9",
	 "head": {"ref": "topic", "sha": "h9", "repo": {"full_name": "fork/alpha"}}, "base": {"ref": "main", "sha": "b9"}},
	{"number": 4, "title": "Old", "state": "open", "draft": true, "updated_at": "2024-01-01T00:00:00Z", "merge_commit_sha": "test-merge", "head": {"ref": "x"}, "base": {"ref": "main"}}]`

func TestFetchPullRequestsUsesTheBulkEndpointsOnAFullSync(t *testing.T) {
	client := newGitHubAPI(t, map[string]http.HandlerFunc{
		"GET /repos/acme/alpha/pulls": respond(pullsPage),
		"GET /repos/acme/alpha/issues/comments": func(w http.ResponseWriter, r *http.Request) {
			if query := r.URL.Query(); query.Get("sort") != "created" || query.Get("direction") != "asc" {
				t.Errorf("comments are not requested in the order of the conversation: %s", r.URL.RawQuery)
			}
			respond(`[
				{"id": 1, "body": "nice", "issue_url": "https://api.github.com/repos/acme/alpha/issues/9"},
				{"id": 2, "body": "on an issue", "issue_url": "https://api.github.com/repos/acme/alpha/issues/3"}]`)(w, r)
		},
		"GET /repos/acme/alpha/pulls/comments": respond(`[
			{"id": 5, "body": "typo", "path": "a.go", "original_line": 7, "pull_request_url": "https://api.github.com/repos/acme/alpha/pulls/4"}]`),
	})

	pulls, err := client.fetchPullRequests("acme", "alpha", time.Time{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(pulls) != 2 {
		t.Fatalf("pull requests: got %d, want 2", len(pulls))
	}

	merged, open := pulls[0], pulls[1]
	if !merged.Merged || merged.MergeCommit != "m9" || merged.Head.Repo != "fork/alpha" || len(merged.Comments) != 1 {
		t.Errorf("merged pull request: got %+v", merged)
	}
	if open.Merged || open.MergeCommit != "" || !open.Draft || len(open.Comments) != 0 {
		t.Errorf("open pull request: got %+v", open)
	}
	if len(open.ReviewComments) != 1 || open.ReviewComments[0].Line != 7 || open.ReviewComments[0].Path != "a.go" {
		t.Errorf("review comments: got %+v", open.ReviewComments)
	}
}

func TestFetchPullRequestsStopsAtTheLastSync(t *testing.T) {
	client := newGitHubAPI(t, map[string]http.HandlerFunc{
		"GET /repos/acme/alpha/pulls": func(w http.ResponseWriter, r *http.Request) {
			if query := r.URL.Query(); query.Get("sort") != "updated" || query.Get("direction") != "desc" || query.Get("state") != "all" {
				t.Errorf("unexpected query %s", r.URL.RawQuery)
			}
			if r.URL.Query().Get("page") != "" {
				t.Error("asked for a page that is older than the last sync")
			}
			w.Header().Set("Link", fmt.Sprintf(`<http://%s/repos/acme/alpha/pulls?page=2>; rel="next"`, r.Host))
			respond(pullsPage)(w, r)
		},
		"GET /repos/acme/alpha/issues/9/comments": respond(`[{"id": 1, "body": "nice"}]`),
		"GET /repos/acme/alpha/pulls/9/comments":  respond(`[{"id": 5, "body": "typo", "line": 3}]`),
	})

	pulls, err := client.fetchPullRequests("acme", "alpha", time.Date(2024, 2, 1, 0, 0, 0, 0, time.UTC), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(pulls) != 1 || pulls[0].Number != 9 || len(pulls[0].Comments) != 1 || len(pulls[0].ReviewComments) != 1 {
		t.Errorf("pull requests: got %+v, want #9 with both comments", pulls)
	}
}

func TestReleaseAssetsAreDownloadedWithoutHandingTheTokenToTheStorage(t *testing.T) {
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("the storage server received %q", got)
		}
		fmt.Fprint(w, "hello")
	}))
	t.Cleanup(storage.Close)

	client := newGitHubAPI(t, map[string]http.HandlerFunc{
		"GET /repos/acme/alpha/releases": respond(`[{"id": 1, "tag_name": "v1", "name": "One", "draft": false, "created_at": "2024-01-01T00:00:00Z", "published_at": "2024-01-02T00:00:00Z",
			"assets": [{"id": 11, "name": "tool", "state": "uploaded", "size": 5, "digest": "sha256:abc"}, {"id": 12, "name": "broken", "state": "starter"}]}]`),
		"GET /repos/acme/alpha/releases/assets/11": func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer secret" {
				t.Error("the API request was not authenticated")
			}
			http.Redirect(w, r, storage.URL, http.StatusFound)
		},
	})

	all, err := client.fetchReleases("acme", "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || all[0].PublishedAt == nil || len(all[0].Assets) != 1 || all[0].Assets[0].Digest != "sha256:abc" {
		t.Fatalf("releases: got %+v", all)
	}

	body, err := client.assetDownloader("acme", "alpha")(context.Background(), all[0].Assets[0])
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	if content, _ := io.ReadAll(body); strings.TrimSpace(string(content)) != "hello" {
		t.Errorf("downloaded %q, want hello", content)
	}
}
