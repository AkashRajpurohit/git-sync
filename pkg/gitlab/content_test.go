package gitlab

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AkashRajpurohit/git-sync/pkg/config"
)

func newGitLabAPI(t *testing.T, routes map[string]string) *GitlabClient {
	t.Helper()

	mux := http.NewServeMux()
	for path, body := range routes {
		mux.HandleFunc("GET /api/v4"+path, func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/merge_requests") && r.URL.Query().Get("updated_after") == "" {
				t.Error("an incremental sync did not send updated_after")
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, body)
		})
	}
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return NewGitlabClient(config.Server{Protocol: "http", Domain: strings.TrimPrefix(server.URL, "http://")}, []string{"secret"})
}

func TestFetchMergeRequestsSplitsReviewCommentsFromTheConversation(t *testing.T) {
	client := newGitLabAPI(t, map[string]string{
		"/projects/7/merge_requests": `[{"iid": 3, "title": "Fix", "state": "merged", "source_branch": "topic", "target_branch": "main", "sha": "h3",
			"squash_commit_sha": "s3", "labels": ["bug"], "author": {"username": "alice"}, "created_at": "2024-01-01T00:00:00Z", "updated_at": "2024-01-03T00:00:00Z", "merged_at": "2024-01-02T00:00:00Z"}]`,
		"/projects/7/merge_requests/3/notes": `[
			{"id": 1, "body": "merged", "system": true, "created_at": "2024-01-02T00:00:00Z", "updated_at": "2024-01-02T00:00:00Z"},
			{"id": 2, "body": "thanks", "author": {"username": "bob"}, "created_at": "2024-01-02T00:00:00Z", "updated_at": "2024-01-02T00:00:00Z"},
			{"id": 3, "body": "typo", "created_at": "2024-01-02T00:00:00Z", "updated_at": "2024-01-02T00:00:00Z", "position": {"new_path": "a.go", "new_line": 4}},
			{"id": 4, "body": "why remove this", "created_at": "2024-01-02T00:00:00Z", "updated_at": "2024-01-02T00:00:00Z", "position": {"new_path": "b.go", "old_path": "old.go", "old_line": 8}}]`,
	})

	pulls, err := client.fetchMergeRequests(7, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(pulls) != 1 {
		t.Fatalf("merge requests: got %d, want 1", len(pulls))
	}

	pull := pulls[0]
	if pull.Number != 3 || !pull.Merged || pull.MergeCommit != "s3" || pull.Head.Ref != "topic" || pull.Author.Login != "alice" {
		t.Errorf("merge request: got %+v", pull)
	}
	if len(pull.Comments) != 1 || pull.Comments[0].Body != "thanks" {
		t.Errorf("conversation: got %+v, want only the note by bob", pull.Comments)
	}
	if len(pull.ReviewComments) != 2 || pull.ReviewComments[0].Line != 4 || pull.ReviewComments[1].Path != "old.go" || pull.ReviewComments[1].Line != 8 {
		t.Errorf("review comments: got %+v", pull.ReviewComments)
	}
}

func TestFetchReleasesRecordsLinksAsExternal(t *testing.T) {
	client := newGitLabAPI(t, map[string]string{
		"/projects/7/releases": `[{"tag_name": "v1", "name": "One", "description": "Notes", "created_at": "2024-01-01T00:00:00Z", "released_at": "2024-01-02T00:00:00Z",
			"author": {"username": "alice"}, "assets": {"links": [{"id": 5, "name": "tool", "url": "https://elsewhere.example/tool"}]}}]`,
	})

	all, err := client.fetchReleases(7)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || all[0].Body != "Notes" || all[0].Author != "alice" || len(all[0].Assets) != 1 || !all[0].Assets[0].External {
		t.Errorf("releases: got %+v", all)
	}
}
