package issues

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

type Branch struct {
	Ref  string `json:"ref"`
	SHA  string `json:"sha"`
	Repo string `json:"repo,omitempty"`
}

type ReviewComment struct {
	Comment
	Path      string `json:"path"`
	Line      int    `json:"line,omitempty"`
	DiffHunk  string `json:"diff_hunk,omitempty"`
	InReplyTo int64  `json:"in_reply_to,omitempty"`
}

type PullRequest struct {
	Issue
	Draft          bool            `json:"draft"`
	Merged         bool            `json:"merged"`
	MergedAt       *time.Time      `json:"merged_at,omitempty"`
	MergeCommit    string          `json:"merge_commit,omitempty"`
	Head           Branch          `json:"head"`
	Base           Branch          `json:"base"`
	ReviewComments []ReviewComment `json:"review_comments"`
}

func pullsDir(backupDir, owner, repo string) string {
	return filepath.Join(backupDir, owner, repo, "pulls")
}

func ReadLastPullRequestSyncTime(backupDir, owner, repo string) (time.Time, bool) {
	return lastSyncTime(pullsDir(backupDir, owner, repo))
}

func WritePullRequests(backupDir, owner, repo string, pulls []PullRequest) error {
	return writeItems(pullsDir(backupDir, owner, repo), "pull request", pulls)
}

func (p PullRequest) markdown() string {
	details := []string{fmt.Sprintf("- **Branches:** %s into %s", p.Head.Ref, p.Base.Ref)}
	if p.Draft {
		details = append(details, "- **Draft:** yes")
	}
	if p.MergedAt != nil {
		details = append(details, "- **Merged:** "+p.MergedAt.Format(timeLayout))
	}

	var sb strings.Builder
	sb.WriteString(p.Issue.render(details))

	if len(p.ReviewComments) > 0 {
		sb.WriteString("\n---\n\n## Review comments\n")
		for _, comment := range p.ReviewComments {
			location := comment.Path
			if comment.Line > 0 {
				location = fmt.Sprintf("%s:%d", comment.Path, comment.Line)
			}

			sb.WriteString(fmt.Sprintf("\n### %s commented on %s on %s\n\n", comment.Author.Login, location, comment.CreatedAt.Format(timeLayout)))
			if comment.DiffHunk != "" {
				sb.WriteString(fmt.Sprintf("~~~~~diff\n%s\n~~~~~\n\n", comment.DiffHunk))
			}
			sb.WriteString(comment.Body)
			sb.WriteString("\n")
		}
	}

	return sb.String()
}
