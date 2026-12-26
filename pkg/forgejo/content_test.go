package forgejo

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AkashRajpurohit/git-sync/pkg/config"
)

func newForgejoAPI(t *testing.T, routes map[string]http.HandlerFunc) *ForgejoClient {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/version", respond(`{"version": "9.0.3+gitea-1.22.0"}`))
	for pattern, handler := range routes {
		mux.HandleFunc(pattern, handler)
	}
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return NewForgejoClient(config.Server{Protocol: "http", Domain: strings.TrimPrefix(server.URL, "http://")}, []string{"secret"})
}

func respond(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, body)
	}
}

func TestFetchIssuesWithTheirComments(t *testing.T) {
	since := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	client := newForgejoAPI(t, map[string]http.HandlerFunc{
		"GET /api/v1/repos/acme/alpha/issues": func(w http.ResponseWriter, r *http.Request) {
			query := r.URL.Query()
			if query.Get("type") != "issues" || query.Get("state") != "all" || query.Get("since") != "2024-01-01T00:00:00Z" {
				t.Errorf("unexpected query %s", r.URL.RawQuery)
			}
			if query.Get("page") == "2" {
				respond(`[{"number": 1, "title": "First", "state": "closed", "original_author": "imported", "user": {"login": "admin"}, "created_at": "2024-01-01T00:00:00Z", "updated_at": "2024-01-02T00:00:00Z"}]`)(w, r)
				return
			}
			w.Header().Set("Link", fmt.Sprintf(`<http://%s/api/v1/repos/acme/alpha/issues?page=2>; rel="next"`, r.Host))
			respond(`[{"number": 2, "title": "Second", "state": "open", "comments": 1, "user": {"login": "alice"}, "labels": [{"name": "bug"}], "created_at": "2024-01-02T00:00:00Z", "updated_at": "2024-01-03T00:00:00Z"}]`)(w, r)
		},
		"GET /api/v1/repos/acme/alpha/issues/2/comments": respond(`[{"id": 8, "body": "same here", "user": {"login": "bob"}, "created_at": "2024-01-03T00:00:00Z", "updated_at": "2024-01-03T00:00:00Z"}]`),
	})

	all, err := client.fetchIssues("acme", "alpha", since, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 {
		t.Fatalf("issues: got %d, want 2 over two pages", len(all))
	}
	if all[0].Number != 2 || all[0].Labels[0] != "bug" || len(all[0].Comments) != 1 || all[0].Comments[0].Author.Login != "bob" {
		t.Errorf("issue #2: got %+v", all[0])
	}
	if all[1].Author.Login != "imported" {
		t.Errorf("author of an imported issue: got %q, want the original author", all[1].Author.Login)
	}
}

func TestFetchPullRequestsStopsAtTheLastSync(t *testing.T) {
	client := newForgejoAPI(t, map[string]http.HandlerFunc{
		"GET /api/v1/repos/acme/alpha/pulls": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("sort") != "recentupdate" || r.URL.Query().Get("page") != "1" {
				t.Errorf("unexpected query %s", r.URL.RawQuery)
			}
			w.Header().Set("Link", fmt.Sprintf(`<http://%s/api/v1/repos/acme/alpha/pulls?page=2>; rel="next"`, r.Host))
			respond(`[
				{"number": 5, "title": "New", "state": "closed", "merged": true, "merge_commit_sha": "m5", "updated_at": "2024-03-01T00:00:00Z", "head": {"ref": "topic", "repo": {"full_name": "fork/alpha", "owner": {"login": "fork"}}}, "base": {"ref": "main"}},
				{"number": 4, "title": "Old", "state": "open", "updated_at": "2024-01-01T00:00:00Z"}]`)(w, r)
		},
	})

	pulls, err := client.fetchPullRequests("acme", "alpha", time.Date(2024, 2, 1, 0, 0, 0, 0, time.UTC), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(pulls) != 1 || pulls[0].Number != 5 || !pulls[0].Merged || pulls[0].MergeCommit != "m5" || pulls[0].Head.Repo != "fork/alpha" {
		t.Errorf("pull requests: got %+v, want only #5", pulls)
	}
}

func TestReleaseAssetsComeFromTheConfiguredServerOnly(t *testing.T) {
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("the storage server received %q", got)
		}
	}))
	t.Cleanup(storage.Close)

	client := newForgejoAPI(t, map[string]http.HandlerFunc{
		"GET /api/v1/repos/acme/alpha/releases": respond(`[{"id": 1, "tag_name": "v1", "html_url": "https://public.example/acme/alpha/releases/tag/v1", "assets": [
			{"id": 1, "name": "hosted", "size": 5, "browser_download_url": "https://public.example/acme/alpha/releases/download/v1/hosted"},
			{"id": 2, "name": "linked", "size": 0, "browser_download_url": "https://elsewhere.example/file"}]}]`),
		"GET /redirected": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, storage.URL, http.StatusSeeOther)
		},
		"GET /acme/alpha/releases/download/v1/hosted": func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "token secret" {
				t.Error("the download was not authenticated")
			}
			fmt.Fprint(w, "hello")
		},
	})

	all, err := client.fetchReleases("acme", "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || len(all[0].Assets) != 2 || all[0].Assets[0].External || !all[0].Assets[1].External {
		t.Fatalf("releases: got %+v", all)
	}

	body, err := client.downloadAsset(context.Background(), all[0].Assets[0])
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	if content, _ := io.ReadAll(body); string(content) != "hello" {
		t.Errorf("downloaded %q, want hello", content)
	}

	redirected := all[0].Assets[0]
	redirected.URL = "https://public.example/redirected"
	stored, err := client.downloadAsset(context.Background(), redirected)
	if err != nil {
		t.Fatal(err)
	}
	stored.Close()

	missing := all[0].Assets[0]
	missing.URL = "https://public.example/gone"
	if _, err := client.downloadAsset(context.Background(), missing); err == nil {
		t.Error("a missing asset was reported as downloaded")
	}
}
