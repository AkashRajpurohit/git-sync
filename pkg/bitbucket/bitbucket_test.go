package bitbucket

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/AkashRajpurohit/git-sync/pkg/config"
	"github.com/AkashRajpurohit/git-sync/pkg/logger"
)

const (
	testUsername    = "akash"
	testToken       = "test-token"
	fakePageLength  = 10
	fakeRunawayPage = 6
)

var workspaceRepos = []string{
	`{"type": "repository", "name": "alpha", "slug": "alpha", "full_name": "acme/alpha", "has_wiki": true}`,
	`{"type": "repository", "name": "upstream-fork", "slug": "upstream-fork", "full_name": "acme/upstream-fork", "has_wiki": false,
	  "parent": {"type": "repository", "name": "upstream", "full_name": "other/upstream"}}`,
	`{"type": "repository", "name": "gamma", "slug": "gamma", "full_name": "acme/gamma", "has_wiki": false}`,
}

func TestMain(m *testing.M) {
	logger.InitLogger("fatal")
	os.Exit(m.Run())
}

type fakeBitbucket struct {
	mu         sync.Mutex
	workspaces []string
	pages      []string
	logins     []string
}

func newFakeBitbucket(t *testing.T, repos []string) *fakeBitbucket {
	t.Helper()

	fake := &fakeBitbucket{}
	mux := http.NewServeMux()

	mux.HandleFunc("GET /2.0/repositories/{workspace}", func(w http.ResponseWriter, r *http.Request) {
		username, password, _ := r.BasicAuth()

		fake.mu.Lock()
		fake.workspaces = append(fake.workspaces, r.PathValue("workspace"))
		fake.pages = append(fake.pages, r.URL.Query().Get("page"))
		fake.logins = append(fake.logins, username+":"+password)
		fake.mu.Unlock()

		page, err := strconv.Atoi(r.URL.Query().Get("page"))
		if err != nil || page < 1 {
			page = 1
		}

		start := min((page-1)*fakePageLength, len(repos))
		end := min(start+fakePageLength, len(repos))

		size := len(repos)
		if page >= fakeRunawayPage {
			size = 0
		}

		next := ""
		if end < len(repos) {
			next = fmt.Sprintf(`"next": "http://%s%s?page=%d",`, r.Host, r.URL.Path, page+1)
		}

		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"pagelen": %d, "size": %d, "page": %d, %s "values": [%s]}`,
			fakePageLength, size, page, next, strings.Join(repos[start:end], ","))
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	t.Setenv("BITBUCKET_API_BASE_URL", server.URL+"/2.0")

	return fake
}

func numberedRepos(count int) ([]string, []string) {
	repos := make([]string, 0, count)
	names := make([]string, 0, count)
	for i := 1; i <= count; i++ {
		name := fmt.Sprintf("repo-%02d", i)
		names = append(names, name)
		repos = append(repos, fmt.Sprintf(`{"type": "repository", "name": %q, "slug": %q, "full_name": "acme/%s"}`, name, name, name))
	}
	return repos, names
}

func repoNames(t *testing.T, cfg config.Config) []string {
	t.Helper()

	cfg.Workspace = "acme"
	repos, err := NewBitbucketClient(testUsername, "", []string{testToken}).getRepos(cfg)
	if err != nil {
		t.Fatalf("getRepos returned an error: %v", err)
	}

	names := make([]string, 0, len(repos))
	for _, repo := range repos {
		names = append(names, repo.Name)
	}
	return names
}

func assertEqual(t *testing.T, what string, got, want []string) {
	t.Helper()

	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

func TestGetReposListsTheWorkspace(t *testing.T) {
	fake := newFakeBitbucket(t, workspaceRepos)

	assertEqual(t, "repos", repoNames(t, config.Config{}), []string{"alpha", "gamma"})

	fake.mu.Lock()
	defer fake.mu.Unlock()

	assertEqual(t, "workspaces requested", fake.workspaces, []string{"acme"})
	assertEqual(t, "pages requested", fake.pages, []string{"1"})
	assertEqual(t, "logins", fake.logins, []string{testUsername + ":" + testToken})
}

func TestGetReposSignsInWithTheEmailForAnAPIToken(t *testing.T) {
	fake := newFakeBitbucket(t, workspaceRepos)

	client := NewBitbucketClient(testUsername, "akash@example.com", []string{testToken})
	if _, err := client.getRepos(config.Config{Workspace: "acme"}); err != nil {
		t.Fatalf("getRepos returned an error: %v", err)
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()

	assertEqual(t, "logins", fake.logins, []string{"akash@example.com:" + testToken})
}

func TestGetReposReadsEveryPageOnce(t *testing.T) {
	cases := []struct {
		name  string
		count int
		pages []string
	}{
		{"no repos", 0, []string{"1"}},
		{"one full page", 10, []string{"1"}},
		{"a full page and a partial one", 12, []string{"1", "2"}},
		{"two full pages", 20, []string{"1", "2"}},
		{"three pages", 25, []string{"1", "2", "3"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repos, names := numberedRepos(tc.count)
			fake := newFakeBitbucket(t, repos)

			assertEqual(t, "repos", repoNames(t, config.Config{}), names)

			fake.mu.Lock()
			defer fake.mu.Unlock()
			assertEqual(t, "pages requested", fake.pages, tc.pages)
		})
	}
}

func TestGetReposAppliesFilters(t *testing.T) {
	cases := []struct {
		name string
		cfg  config.Config
		want []string
	}{
		{"forks included", config.Config{IncludeForks: true}, []string{"alpha", "upstream-fork", "gamma"}},
		{"include repos", config.Config{IncludeRepos: []string{"*a"}}, []string{"alpha", "gamma"}},
		{"exclude repos", config.Config{ExcludeRepos: []string{"gamma"}}, []string{"alpha"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			newFakeBitbucket(t, workspaceRepos)
			assertEqual(t, "repos", repoNames(t, tc.cfg), tc.want)
		})
	}
}
