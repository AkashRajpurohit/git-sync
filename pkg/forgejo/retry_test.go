package forgejo

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/AkashRajpurohit/git-sync/pkg/config"
)

func newRejectingForgejo(t *testing.T, goodToken string) (*atomic.Int32, func(tokens ...string) *ForgejoClient) {
	t.Helper()

	requests := &atomic.Int32{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/version", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"version": "9.0.3+gitea-1.22.0"}`)
	})
	mux.HandleFunc("GET /api/v1/user/repos", func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "application/json")

		if r.Header.Get("Authorization") != "token "+goodToken {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"message": "invalid username, password or token"}`)
			return
		}

		fmt.Fprint(w, `[{"id": 1, "name": "alpha", "full_name": "akash/alpha", "owner": {"login": "akash"}}]`)
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	withTokens := func(tokens ...string) *ForgejoClient {
		return NewForgejoClient(config.Server{
			Protocol: "http",
			Domain:   strings.TrimPrefix(server.URL, "http://"),
		}, tokens)
	}

	return requests, withTokens
}

func TestGetUserReposGivesUpAfterTheConfiguredAttempts(t *testing.T) {
	requests, withTokens := newRejectingForgejo(t, "good")

	_, err := withTokens("bad").getUserRepos(config.Config{Retry: config.RetryConfig{Count: 2}})
	if err == nil {
		t.Fatal("getUserRepos returned no error for a token the API rejects")
	}
	if got := requests.Load(); got != 2 {
		t.Errorf("list requests: got %d, want 2", got)
	}
}

func TestGetUserReposMovesOnToTheNextToken(t *testing.T) {
	requests, withTokens := newRejectingForgejo(t, "good")

	repos, err := withTokens("bad", "good").getUserRepos(config.Config{})
	if err != nil {
		t.Fatalf("getUserRepos returned an error: %v", err)
	}
	if len(repos) != 1 || repos[0].Name != "alpha" {
		t.Errorf("repos: got %v, want [alpha]", repos)
	}
	if got := requests.Load(); got != 2 {
		t.Errorf("list requests: got %d, want 2", got)
	}
}
