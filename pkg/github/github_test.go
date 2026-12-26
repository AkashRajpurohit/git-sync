package github

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"

	"github.com/AkashRajpurohit/git-sync/pkg/config"
	"github.com/AkashRajpurohit/git-sync/pkg/logger"
)

func TestMain(m *testing.M) {
	logger.InitLogger("fatal")
	os.Exit(m.Run())
}

func newFakeGitHub(t *testing.T, goodToken string) (*httptest.Server, *atomic.Int32) {
	t.Helper()

	requests := &atomic.Int32{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /user/repos", func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "application/json")

		if r.Header.Get("Authorization") != "Bearer "+goodToken {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"message": "Bad credentials"}`)
			return
		}

		fmt.Fprint(w, `[{"id": 1, "name": "alpha", "owner": {"login": "akash", "type": "User"}}]`)
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return server, requests
}

func TestGetReposGivesUpAfterTheConfiguredAttempts(t *testing.T) {
	server, requests := newFakeGitHub(t, "good")
	client := NewGitHubClient([]string{"bad"})
	client.apiURL = server.URL + "/"

	_, err := client.getRepos(config.Config{Retry: config.RetryConfig{Count: 2}})
	if err == nil {
		t.Fatal("getRepos returned no error for a token the API rejects")
	}
	if got := requests.Load(); got != 2 {
		t.Errorf("list requests: got %d, want 2", got)
	}
}

func TestGetReposMovesOnToTheNextToken(t *testing.T) {
	server, requests := newFakeGitHub(t, "good")
	client := NewGitHubClient([]string{"bad", "good"})
	client.apiURL = server.URL + "/"

	repos, err := client.getRepos(config.Config{})
	if err != nil {
		t.Fatalf("getRepos returned an error: %v", err)
	}
	if len(repos) != 1 || repos[0].GetName() != "alpha" {
		t.Errorf("repos: got %v, want [alpha]", repos)
	}
	if got := requests.Load(); got != 2 {
		t.Errorf("list requests: got %d, want 2", got)
	}
}
