package forgejo

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/AkashRajpurohit/git-sync/pkg/config"
	"github.com/AkashRajpurohit/git-sync/pkg/logger"
)

const testToken = "test-token"

func TestMain(m *testing.M) {
	logger.InitLogger("fatal")
	os.Exit(m.Run())
}

type fakeForgejo struct {
	mu             sync.Mutex
	authorizations []string
	pages          []string
	limits         []string
	server         *httptest.Server
}

func newFakeForgejo(t *testing.T) *fakeForgejo {
	t.Helper()

	fake := &fakeForgejo{}
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/v1/version", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"version": "9.0.3+gitea-1.22.0"}`)
	})

	mux.HandleFunc("GET /api/v1/user/repos", func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")

		fake.mu.Lock()
		fake.authorizations = append(fake.authorizations, r.Header.Get("Authorization"))
		fake.pages = append(fake.pages, page)
		fake.limits = append(fake.limits, r.URL.Query().Get("limit"))
		fake.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")

		if page == "2" {
			fmt.Fprint(w, `[
				{"id": 3, "name": "secret-notes", "full_name": "akash/secret-notes", "owner": {"login": "akash"}, "has_wiki": false, "fork": false},
				{"id": 4, "name": "tools", "full_name": "acme/tools", "owner": {"login": "acme"}, "has_wiki": true, "fork": false}
			]`)
			return
		}

		next := fmt.Sprintf("%s/api/v1/user/repos?limit=100&page=2", fake.server.URL)
		w.Header().Set("Link", fmt.Sprintf(`<%s>; rel="next",<%s>; rel="last"`, next, next))
		fmt.Fprint(w, `[
			{"id": 1, "name": "alpha", "full_name": "akash/alpha", "owner": {"login": "akash"}, "has_wiki": true, "fork": false},
			{"id": 2, "name": "upstream-fork", "full_name": "akash/upstream-fork", "owner": {"login": "akash"}, "has_wiki": false, "fork": true}
		]`)
	})

	fake.server = httptest.NewServer(mux)
	t.Cleanup(fake.server.Close)

	return fake
}

func (f *fakeForgejo) client() *ForgejoClient {
	return NewForgejoClient(config.Server{
		Protocol: "http",
		Domain:   strings.TrimPrefix(f.server.URL, "http://"),
	}, []string{testToken})
}

func repoNames(t *testing.T, fake *fakeForgejo, cfg config.Config) []string {
	t.Helper()

	repos, err := fake.client().getUserRepos(cfg)
	if err != nil {
		t.Fatalf("getUserRepos returned an error: %v", err)
	}

	names := make([]string, 0, len(repos))
	for _, repo := range repos {
		names = append(names, repo.Owner.UserName+"/"+repo.Name)
	}
	return names
}

func assertEqual(t *testing.T, what string, got, want []string) {
	t.Helper()

	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

func TestGetUserReposReadsEveryPage(t *testing.T) {
	fake := newFakeForgejo(t)

	names := repoNames(t, fake, config.Config{})
	assertEqual(t, "repos", names, []string{"akash/alpha", "akash/secret-notes", "acme/tools"})

	fake.mu.Lock()
	defer fake.mu.Unlock()

	assertEqual(t, "pages requested", fake.pages, []string{"1", "2"})
	assertEqual(t, "page sizes requested", fake.limits, []string{"100", "100"})
	assertEqual(t, "authorization", fake.authorizations, []string{"token " + testToken, "token " + testToken})
}

func TestGetUserReposAppliesFilters(t *testing.T) {
	cases := []struct {
		name string
		cfg  config.Config
		want []string
	}{
		{"forks included", config.Config{IncludeForks: true}, []string{"akash/alpha", "akash/upstream-fork", "akash/secret-notes", "acme/tools"}},
		{"include by full name", config.Config{IncludeRepos: []string{"acme/*"}}, []string{"acme/tools"}},
		{"exclude by full name", config.Config{ExcludeRepos: []string{"akash/secret-*"}}, []string{"akash/alpha", "acme/tools"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeForgejo(t)
			assertEqual(t, "repos", repoNames(t, fake, tc.cfg), tc.want)
		})
	}
}
