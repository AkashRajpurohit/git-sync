package issues

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func samplePullRequest() PullRequest {
	merged := time.Date(2024, 2, 1, 9, 0, 0, 0, time.UTC)

	return PullRequest{
		Issue:    sampleIssues()[0],
		Merged:   true,
		MergedAt: &merged,
		Head:     Branch{Ref: "fix-crash", SHA: "abc", Repo: "alice/repo"},
		Base:     Branch{Ref: "main", SHA: "def", Repo: "owner/repo"},
		ReviewComments: []ReviewComment{{
			Comment:  Comment{ID: 7, Body: "Use a constant here", Author: User{Login: "bob"}, CreatedAt: merged},
			Path:     "main.go",
			Line:     12,
			DiffHunk: "@@ -1 +1 @@\n+retry(3)",
		}},
	}
}

func TestWritePullRequestsKeepsThemApartFromIssues(t *testing.T) {
	dir := t.TempDir()
	pull := samplePullRequest()

	if err := WriteIssues(dir, "owner", "repo", sampleIssues()[1:]); err != nil {
		t.Fatal(err)
	}
	if err := WritePullRequests(dir, "owner", "repo", []PullRequest{pull}); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "owner", "repo", "pulls", "json", "1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var stored map[string]any
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"number", "title", "comments", "merged", "head", "base", "review_comments"} {
		if _, ok := stored[key]; !ok {
			t.Errorf("the stored pull request has no %q field", key)
		}
	}

	since, ok := ReadLastPullRequestSyncTime(dir, "owner", "repo")
	if !ok || !since.Equal(pull.UpdatedAt) {
		t.Errorf("last pull request sync: got %v %v, want %v", since, ok, pull.UpdatedAt)
	}
	if since, _ := ReadLastSyncTime(dir, "owner", "repo"); since.Equal(pull.UpdatedAt) {
		t.Error("the pull request changed the sync time of the issues")
	}
}

func TestPullRequestMarkdown(t *testing.T) {
	content := samplePullRequest().markdown()

	for _, want := range []string{
		"# #1: Bug report",
		"- **Branches:** fix-crash into main\n",
		"- **Merged:** 2024-02-01 09:00:00 UTC\n",
		"I can reproduce this",
		"### bob commented on main.go:12 on 2024-02-01 09:00:00 UTC",
		"+retry(3)",
		"Use a constant here",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("the markdown is missing %q:\n%s", want, content)
		}
	}
}
