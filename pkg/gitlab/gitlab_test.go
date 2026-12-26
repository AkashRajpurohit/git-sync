package gitlab

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AkashRajpurohit/git-sync/pkg/config"
	"github.com/AkashRajpurohit/git-sync/pkg/logger"
)

const testToken = "test-token"

func TestMain(m *testing.M) {
	logger.InitLogger("fatal")
	os.Exit(m.Run())
}

type recordedRequest struct {
	path  string
	token string
	query url.Values
}

type fakeGitLab struct {
	mu       sync.Mutex
	requests []recordedRequest
	server   *httptest.Server
}

func newFakeGitLab(t *testing.T) *fakeGitLab {
	t.Helper()

	fake := &fakeGitLab{}
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/v4/projects", func(w http.ResponseWriter, r *http.Request) {
		fake.record(r)
		w.Header().Set("Content-Type", "application/json")

		if r.URL.Query().Get("id_after") == "" {
			next := fmt.Sprintf("%s/api/v4/projects?id_after=5000000002&order_by=id&owned=true&pagination=keyset&per_page=100&sort=asc", fake.server.URL)
			w.Header().Set("Link", fmt.Sprintf(`<%s>; rel="next"`, next))
			fmt.Fprint(w, `[
				{"id": 5000000001, "path": "alpha", "namespace": {"kind": "user", "full_path": "akash"}, "wiki_enabled": true, "issues_enabled": true},
				{"id": 5000000002, "path": "alpha-fork", "namespace": {"kind": "user", "full_path": "akash"}, "forked_from_project": {"id": 42}}
			]`)
			return
		}

		fmt.Fprint(w, `[
			{"id": 5000000003, "path": "tools", "namespace": {"kind": "group", "full_path": "acme/platform"}},
			{"id": 5000000004, "path": "beta", "namespace": {"kind": "user", "full_path": "akash"}}
		]`)
	})

	mux.HandleFunc("GET /api/v4/projects/{project}/issues", func(w http.ResponseWriter, r *http.Request) {
		fake.record(r)
		w.Header().Set("Content-Type", "application/json")

		if r.URL.Query().Get("page") == "2" {
			fmt.Fprint(w, `[
				{"id": 6000000002, "iid": 2, "title": "Second", "description": "Still open", "state": "opened",
				 "author": {"username": "dev", "web_url": "https://gitlab.test/dev"},
				 "web_url": "https://gitlab.test/akash/alpha/-/issues/2",
				 "created_at": "2026-02-01T10:00:00Z", "updated_at": "2026-02-02T10:00:00Z",
				 "labels": [], "assignees": []}
			]`)
			return
		}

		w.Header().Set("X-Next-Page", "2")
		fmt.Fprint(w, `[
			{"id": 6000000001, "iid": 1, "title": "First", "description": "It is broken", "state": "closed",
			 "author": {"username": "akash", "web_url": "https://gitlab.test/akash"},
			 "web_url": "https://gitlab.test/akash/alpha/-/issues/1",
			 "created_at": "2026-01-02T03:04:05Z", "updated_at": "2026-01-03T03:04:05Z", "closed_at": "2026-01-04T03:04:05Z",
			 "milestone": {"title": "v1.0"},
			 "labels": ["bug", "p1"],
			 "assignees": [{"username": "dev", "web_url": "https://gitlab.test/dev"}]}
		]`)
	})

	mux.HandleFunc("GET /api/v4/projects/{project}/issues/{issue}/notes", func(w http.ResponseWriter, r *http.Request) {
		fake.record(r)
		w.Header().Set("Content-Type", "application/json")

		if r.PathValue("issue") != "1" {
			fmt.Fprint(w, `[]`)
			return
		}

		fmt.Fprint(w, `[
			{"id": 3000000001, "body": "Looking into it", "system": false,
			 "author": {"username": "dev", "web_url": "https://gitlab.test/dev"},
			 "created_at": "2026-01-02T05:00:00Z", "updated_at": "2026-01-02T05:00:00Z"},
			{"id": 3000000002, "body": "closed", "system": true,
			 "author": {"username": "akash", "web_url": "https://gitlab.test/akash"},
			 "created_at": "2026-01-04T03:04:05Z", "updated_at": "2026-01-04T03:04:05Z"}
		]`)
	})

	fake.server = httptest.NewServer(mux)
	t.Cleanup(fake.server.Close)

	return fake
}

func (f *fakeGitLab) record(r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, recordedRequest{
		path:  r.URL.Path,
		token: r.Header.Get("Private-Token"),
		query: r.URL.Query(),
	})
}

func (f *fakeGitLab) recorded() []recordedRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]recordedRequest(nil), f.requests...)
}

func (f *fakeGitLab) client() *GitlabClient {
	return NewGitlabClient(config.Server{
		Protocol: "http",
		Domain:   strings.TrimPrefix(f.server.URL, "http://"),
	}, []string{testToken})
}

func projectPaths(t *testing.T, fake *fakeGitLab, cfg config.Config) []string {
	t.Helper()

	projects, err := fake.client().getProjects(cfg)
	if err != nil {
		t.Fatalf("getProjects returned an error: %v", err)
	}

	paths := make([]string, 0, len(projects))
	for _, project := range projects {
		paths = append(paths, project.Namespace.FullPath+"/"+project.Path)
	}
	return paths
}

func assertEqual(t *testing.T, what string, got, want []string) {
	t.Helper()

	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

func TestGetProjectsFollowsKeysetPagination(t *testing.T) {
	fake := newFakeGitLab(t)

	paths := projectPaths(t, fake, config.Config{})
	assertEqual(t, "projects", paths, []string{"akash/alpha", "acme/platform/tools", "akash/beta"})

	requests := fake.recorded()
	if len(requests) != 2 {
		t.Fatalf("expected 2 list requests, got %d", len(requests))
	}

	for i, request := range requests {
		if request.token != testToken {
			t.Errorf("request %d: expected the configured token, got %q", i, request.token)
		}
		for key, want := range map[string]string{
			"owned":      "true",
			"pagination": "keyset",
			"per_page":   "100",
			"order_by":   "id",
			"sort":       "asc",
		} {
			if got := request.query.Get(key); got != want {
				t.Errorf("request %d: expected %s=%s, got %q", i, key, want, got)
			}
		}
	}

	if got := requests[0].query.Get("id_after"); got != "" {
		t.Errorf("first request should not have a cursor, got id_after=%q", got)
	}
	if got := requests[1].query.Get("id_after"); got != "5000000002" {
		t.Errorf("second request should continue after the last project, got id_after=%q", got)
	}
}

func TestGetProjectsAppliesFilters(t *testing.T) {
	cases := []struct {
		name string
		cfg  config.Config
		want []string
	}{
		{"forks included", config.Config{IncludeForks: true}, []string{"akash/alpha", "akash/alpha-fork", "acme/platform/tools", "akash/beta"}},
		{"include groups", config.Config{IncludeOrgs: []string{"acme/*"}}, []string{"acme/platform/tools"}},
		{"exclude groups", config.Config{ExcludeOrgs: []string{"acme/*"}}, []string{"akash/alpha", "akash/beta"}},
		{"include projects", config.Config{IncludeRepos: []string{"alpha*"}}, []string{"akash/alpha", "akash/alpha-fork"}},
		{"exclude projects", config.Config{ExcludeRepos: []string{"beta"}}, []string{"akash/alpha", "acme/platform/tools"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeGitLab(t)
			assertEqual(t, "projects", projectPaths(t, fake, tc.cfg), tc.want)
		})
	}
}

func TestFetchIssuesReadsEveryPageWithNotes(t *testing.T) {
	fake := newFakeGitLab(t)
	since := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	fetched, err := fake.client().fetchIssues(5000000001, since, true)
	if err != nil {
		t.Fatalf("fetchIssues returned an error: %v", err)
	}
	if len(fetched) != 2 {
		t.Fatalf("expected 2 issues, got %d", len(fetched))
	}

	first := fetched[0]
	if first.Number != 1 || first.Title != "First" || first.Body != "It is broken" || first.State != "closed" {
		t.Errorf("unexpected first issue: %+v", first)
	}
	if first.Author.Login != "akash" || first.Author.URL != "https://gitlab.test/akash" {
		t.Errorf("unexpected author: %+v", first.Author)
	}
	if first.URL != "https://gitlab.test/akash/alpha/-/issues/1" {
		t.Errorf("unexpected url: %q", first.URL)
	}
	if first.Milestone != "v1.0" {
		t.Errorf("unexpected milestone: %q", first.Milestone)
	}
	assertEqual(t, "labels", first.Labels, []string{"bug", "p1"})
	if len(first.Assignees) != 1 || first.Assignees[0].Login != "dev" {
		t.Errorf("unexpected assignees: %+v", first.Assignees)
	}
	if !first.CreatedAt.Equal(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Errorf("unexpected created time: %s", first.CreatedAt)
	}
	if first.ClosedAt == nil || !first.ClosedAt.Equal(time.Date(2026, 1, 4, 3, 4, 5, 0, time.UTC)) {
		t.Errorf("unexpected closed time: %v", first.ClosedAt)
	}

	if len(first.Comments) != 1 {
		t.Fatalf("expected the one human note and no system note, got %d", len(first.Comments))
	}
	if comment := first.Comments[0]; comment.ID != 3000000001 || comment.Body != "Looking into it" || comment.Author.Login != "dev" {
		t.Errorf("unexpected comment: %+v", comment)
	}

	second := fetched[1]
	if second.Number != 2 || second.State != "opened" || second.ClosedAt != nil || len(second.Comments) != 0 {
		t.Errorf("unexpected second issue: %+v", second)
	}

	var issuePages []recordedRequest
	for _, request := range fake.recorded() {
		if request.path == "/api/v4/projects/5000000001/issues" {
			issuePages = append(issuePages, request)
		}
	}
	if len(issuePages) != 2 {
		t.Fatalf("expected 2 issue list requests, got %d", len(issuePages))
	}
	if got := issuePages[0].query.Get("state"); got != "all" {
		t.Errorf("expected state=all, got %q", got)
	}
	updatedAfter, err := time.Parse(time.RFC3339, issuePages[0].query.Get("updated_after"))
	if err != nil || !updatedAfter.Equal(since) {
		t.Errorf("expected updated_after=%s, got %q", since.Format(time.RFC3339), issuePages[0].query.Get("updated_after"))
	}
	if got := issuePages[1].query.Get("page"); got != "2" {
		t.Errorf("expected the second request to ask for page 2, got %q", got)
	}
}
