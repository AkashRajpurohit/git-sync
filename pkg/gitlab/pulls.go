package gitlab

import (
	"fmt"
	"time"

	"github.com/AkashRajpurohit/git-sync/pkg/issues"
	"github.com/AkashRajpurohit/git-sync/pkg/logger"
	gl "gitlab.com/gitlab-org/api/client-go/v3"
)

func (c *GitlabClient) fetchMergeRequests(projectID int64, since time.Time, incremental bool) ([]issues.PullRequest, error) {
	client, err := c.createClient()
	if err != nil {
		return nil, err
	}

	opt := &gl.ListProjectMergeRequestsOptions{
		State:       gl.Ptr("all"),
		OrderBy:     gl.Ptr("updated_at"),
		Sort:        gl.Ptr("desc"),
		ListOptions: gl.ListOptions{PerPage: 100},
	}
	if incremental {
		opt.UpdatedAfter = &since
	}

	var pulls []issues.PullRequest
	for {
		page, resp, err := client.MergeRequests.ListProjectMergeRequests(projectID, opt)
		if err != nil {
			return nil, err
		}

		for _, mergeRequest := range page {
			pull := convertGitLabMergeRequest(mergeRequest)
			pull.Comments, pull.ReviewComments, err = fetchMergeRequestNotes(client, projectID, mergeRequest.IID)
			if err != nil {
				return nil, fmt.Errorf("notes of merge request !%d: %w", mergeRequest.IID, err)
			}
			pulls = append(pulls, pull)
		}

		if resp.NextPage == 0 {
			break
		}
		opt.Page = resp.NextPage
	}

	logger.Debugf("Fetched %d merge requests for project %d", len(pulls), projectID)
	return pulls, nil
}

func fetchMergeRequestNotes(client *gl.Client, projectID, iid int64) ([]issues.Comment, []issues.ReviewComment, error) {
	opt := &gl.ListMergeRequestNotesOptions{
		OrderBy:     gl.Ptr("created_at"),
		Sort:        gl.Ptr("asc"),
		ListOptions: gl.ListOptions{PerPage: 100},
	}

	var comments []issues.Comment
	var reviewComments []issues.ReviewComment
	for {
		notes, resp, err := client.Notes.ListMergeRequestNotes(projectID, iid, opt)
		if err != nil {
			return nil, nil, err
		}

		for _, note := range notes {
			if note.System {
				continue
			}

			comment := issues.Comment{
				ID:        note.ID,
				Body:      note.Body,
				Author:    issues.User{Login: note.Author.Username, URL: note.Author.WebURL},
				CreatedAt: timeOrZero(note.CreatedAt),
				UpdatedAt: timeOrZero(note.UpdatedAt),
			}
			if note.Position == nil {
				comments = append(comments, comment)
				continue
			}

			path, line := note.Position.NewPath, note.Position.NewLine
			if line == 0 && note.Position.OldLine != 0 {
				path, line = note.Position.OldPath, note.Position.OldLine
			}
			reviewComments = append(reviewComments, issues.ReviewComment{Comment: comment, Path: path, Line: int(line)})
		}

		if resp.NextPage == 0 {
			return comments, reviewComments, nil
		}
		opt.Page = resp.NextPage
	}
}

func timeOrZero(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

func convertGitLabUser(user *gl.BasicUser) issues.User {
	if user == nil {
		return issues.User{}
	}
	return issues.User{Login: user.Username, URL: user.WebURL}
}

func convertGitLabMergeRequest(mergeRequest *gl.BasicMergeRequest) issues.PullRequest {
	pull := issues.PullRequest{
		Issue: issues.Issue{
			Number:    int(mergeRequest.IID),
			Title:     mergeRequest.Title,
			Body:      mergeRequest.Description,
			State:     mergeRequest.State,
			Author:    convertGitLabUser(mergeRequest.Author),
			Labels:    append([]string{}, mergeRequest.Labels...),
			Assignees: make([]issues.User, 0, len(mergeRequest.Assignees)),
			URL:       mergeRequest.WebURL,
			CreatedAt: timeOrZero(mergeRequest.CreatedAt),
			UpdatedAt: timeOrZero(mergeRequest.UpdatedAt),
			ClosedAt:  mergeRequest.ClosedAt,
		},
		Draft:       mergeRequest.Draft,
		Merged:      mergeRequest.State == "merged",
		MergedAt:    mergeRequest.MergedAt,
		MergeCommit: mergeRequest.MergeCommitSHA,
		Head:        issues.Branch{Ref: mergeRequest.SourceBranch, SHA: mergeRequest.SHA},
		Base:        issues.Branch{Ref: mergeRequest.TargetBranch},
	}

	if pull.MergeCommit == "" {
		pull.MergeCommit = mergeRequest.SquashCommitSHA
	}
	if mergeRequest.Milestone != nil {
		pull.Milestone = mergeRequest.Milestone.Title
	}
	for _, assignee := range mergeRequest.Assignees {
		pull.Assignees = append(pull.Assignees, convertGitLabUser(assignee))
	}

	return pull
}
