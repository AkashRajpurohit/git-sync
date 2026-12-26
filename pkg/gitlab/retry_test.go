package gitlab

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/AkashRajpurohit/git-sync/pkg/config"
)

func newRejectingGitLab(t *testing.T, goodToken string) (*atomic.Int32, func(tokens ...string) *GitlabClient) {
	t.Helper()

	requests := &atomic.Int32{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v4/projects", func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "application/json")

		if r.Header.Get("Private-Token") != goodToken {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"message": "401 Unauthorized"}`)
			return
		}

		fmt.Fprint(w, `[{"id": 1, "path": "alpha", "namespace": {"kind": "user", "full_path": "akash"}}]`)
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	withTokens := func(tokens ...string) *GitlabClient {
		return NewGitlabClient(config.Server{
			Protocol: "http",
			Domain:   strings.TrimPrefix(server.URL, "http://"),
		}, tokens)
	}

	return requests, withTokens
}

func TestGetProjectsGivesUpAfterTheConfiguredAttempts(t *testing.T) {
	requests, withTokens := newRejectingGitLab(t, "good")

	_, err := withTokens("bad").getProjects(config.Config{Retry: config.RetryConfig{Count: 2}})
	if err == nil {
		t.Fatal("getProjects returned no error for a token the API rejects")
	}
	if got := requests.Load(); got != 2 {
		t.Errorf("list requests: got %d, want 2", got)
	}
}

func TestGetProjectsMovesOnToTheNextToken(t *testing.T) {
	requests, withTokens := newRejectingGitLab(t, "good")

	projects, err := withTokens("bad", "good").getProjects(config.Config{})
	if err != nil {
		t.Fatalf("getProjects returned an error: %v", err)
	}
	if len(projects) != 1 || projects[0].Path != "alpha" {
		t.Errorf("projects: got %v, want [alpha]", projects)
	}
	if got := requests.Load(); got != 2 {
		t.Errorf("list requests: got %d, want 2", got)
	}
}
