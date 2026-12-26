package bitbucket

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/AkashRajpurohit/git-sync/pkg/config"
)

func newRejectingBitbucket(t *testing.T, goodToken string) *atomic.Int32 {
	t.Helper()

	requests := &atomic.Int32{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /2.0/repositories/{workspace}", func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "application/json")

		if _, password, _ := r.BasicAuth(); password != goodToken {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"type": "error", "error": {"message": "Invalid credentials"}}`)
			return
		}

		fmt.Fprint(w, `{"pagelen": 10, "size": 1, "page": 1, "values": [{"type": "repository", "name": "alpha", "slug": "alpha", "full_name": "acme/alpha"}]}`)
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	t.Setenv("BITBUCKET_API_BASE_URL", server.URL+"/2.0")

	return requests
}

func TestGetReposGivesUpAfterTheConfiguredAttempts(t *testing.T) {
	requests := newRejectingBitbucket(t, "good")

	cfg := config.Config{Workspace: "acme", Retry: config.RetryConfig{Count: 2}}
	_, err := NewBitbucketClient(testUsername, "", []string{"bad"}).getRepos(cfg)
	if err == nil {
		t.Fatal("getRepos returned no error for a token the API rejects")
	}
	if got := requests.Load(); got != 2 {
		t.Errorf("list requests: got %d, want 2", got)
	}
}

func TestGetReposMovesOnToTheNextToken(t *testing.T) {
	requests := newRejectingBitbucket(t, "good")

	repos, err := NewBitbucketClient(testUsername, "", []string{"bad", "good"}).getRepos(config.Config{Workspace: "acme"})
	if err != nil {
		t.Fatalf("getRepos returned an error: %v", err)
	}
	if len(repos) != 1 || repos[0].Name != "alpha" {
		t.Errorf("repos: got %v, want [alpha]", repos)
	}
	if got := requests.Load(); got != 2 {
		t.Errorf("list requests: got %d, want 2", got)
	}
}
