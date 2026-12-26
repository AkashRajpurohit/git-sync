package forgejo

import (
	"fmt"
	"time"

	fg "codeberg.org/mvdkleijn/forgejo-sdk/forgejo/v4"
	"github.com/AkashRajpurohit/git-sync/pkg/issues"
)

func (c *ForgejoClient) fetchIssues(owner, repo string, since time.Time, incremental bool) ([]issues.Issue, error) {
	client, err := c.createClient()
	if err != nil {
		return nil, err
	}

	opt := fg.ListIssueOption{
		State:       fg.StateAll,
		Type:        fg.IssueTypeIssue,
		ListOptions: fg.ListOptions{Page: 1, PageSize: 50},
	}
	if incremental {
		opt.Since = since
	}

	var all []issues.Issue
	for {
		page, resp, err := client.ListRepoIssues(owner, repo, opt)
		if err != nil {
			return nil, err
		}

		for _, fgIssue := range page {
			if fgIssue.PullRequest != nil {
				continue
			}

			issue := convertForgejoIssue(fgIssue)
			issue.Comments, err = fetchComments(client, owner, repo, fgIssue.Index, fgIssue.Comments)
			if err != nil {
				return nil, fmt.Errorf("comments of issue #%d: %w", fgIssue.Index, err)
			}
			all = append(all, issue)
		}

		if resp.NextPage == 0 {
			return all, nil
		}
		opt.Page = resp.NextPage
	}
}

func (c *ForgejoClient) fetchPullRequests(owner, repo string, since time.Time, incremental bool) ([]issues.PullRequest, error) {
	client, err := c.createClient()
	if err != nil {
		return nil, err
	}

	opt := fg.ListPullRequestsOptions{
		State:       fg.StateAll,
		Sort:        "recentupdate",
		ListOptions: fg.ListOptions{Page: 1, PageSize: 50},
	}

	var all []issues.PullRequest
	for {
		page, resp, err := client.ListRepoPullRequests(owner, repo, opt)
		if err != nil {
			return nil, err
		}

		for _, fgPull := range page {
			pull := convertForgejoPullRequest(fgPull)
			if incremental && pull.UpdatedAt.Before(since) {
				return all, nil
			}

			pull.Comments, err = fetchComments(client, owner, repo, fgPull.Index, fgPull.Comments)
			if err != nil {
				return nil, fmt.Errorf("comments of pull request #%d: %w", fgPull.Index, err)
			}
			all = append(all, pull)
		}

		if resp.NextPage == 0 {
			return all, nil
		}
		opt.Page = resp.NextPage
	}
}

func fetchComments(client *fg.Client, owner, repo string, index int64, count int) ([]issues.Comment, error) {
	if count == 0 {
		return []issues.Comment{}, nil
	}

	fgComments, _, err := client.ListIssueComments(owner, repo, index, fg.ListIssueCommentOptions{})
	if err != nil {
		return nil, err
	}

	comments := make([]issues.Comment, 0, len(fgComments))
	for _, comment := range fgComments {
		comments = append(comments, issues.Comment{
			ID:        comment.ID,
			Body:      comment.Body,
			Author:    convertForgejoUser(comment.Poster, comment.OriginalAuthor),
			URL:       comment.HTMLURL,
			CreatedAt: comment.Created,
			UpdatedAt: comment.Updated,
		})
	}

	return comments, nil
}

func convertForgejoUser(user *fg.User, originalAuthor string) issues.User {
	if originalAuthor != "" {
		return issues.User{Login: originalAuthor}
	}
	if user == nil {
		return issues.User{}
	}
	return issues.User{Login: user.UserName, URL: user.HTMLURL}
}

func convertForgejoLabels(labels []*fg.Label) []string {
	names := make([]string, 0, len(labels))
	for _, label := range labels {
		names = append(names, label.Name)
	}
	return names
}

func convertForgejoAssignees(assignees []*fg.User) []issues.User {
	users := make([]issues.User, 0, len(assignees))
	for _, assignee := range assignees {
		users = append(users, convertForgejoUser(assignee, ""))
	}
	return users
}

func convertForgejoIssue(fgIssue *fg.Issue) issues.Issue {
	issue := issues.Issue{
		Number:    int(fgIssue.Index),
		Title:     fgIssue.Title,
		Body:      fgIssue.Body,
		State:     string(fgIssue.State),
		Author:    convertForgejoUser(fgIssue.Poster, fgIssue.OriginalAuthor),
		Labels:    convertForgejoLabels(fgIssue.Labels),
		Assignees: convertForgejoAssignees(fgIssue.Assignees),
		URL:       fgIssue.HTMLURL,
		CreatedAt: fgIssue.Created,
		UpdatedAt: fgIssue.Updated,
		ClosedAt:  fgIssue.Closed,
	}
	if fgIssue.Milestone != nil {
		issue.Milestone = fgIssue.Milestone.Title
	}

	return issue
}

func convertForgejoPullRequest(fgPull *fg.PullRequest) issues.PullRequest {
	pull := issues.PullRequest{
		Issue: issues.Issue{
			Number:    int(fgPull.Index),
			Title:     fgPull.Title,
			Body:      fgPull.Body,
			State:     string(fgPull.State),
			Author:    convertForgejoUser(fgPull.Poster, ""),
			Labels:    convertForgejoLabels(fgPull.Labels),
			Assignees: convertForgejoAssignees(fgPull.Assignees),
			URL:       fgPull.HTMLURL,
			ClosedAt:  fgPull.Closed,
		},
		Draft:    fgPull.Draft,
		Merged:   fgPull.HasMerged,
		MergedAt: fgPull.Merged,
		Head:     convertForgejoBranch(fgPull.Head),
		Base:     convertForgejoBranch(fgPull.Base),
	}

	if fgPull.Milestone != nil {
		pull.Milestone = fgPull.Milestone.Title
	}
	if fgPull.Created != nil {
		pull.CreatedAt = *fgPull.Created
	}
	if fgPull.Updated != nil {
		pull.UpdatedAt = *fgPull.Updated
	}
	if fgPull.HasMerged && fgPull.MergedCommitID != nil {
		pull.MergeCommit = *fgPull.MergedCommitID
	}

	return pull
}

func convertForgejoBranch(branch *fg.PRBranchInfo) issues.Branch {
	if branch == nil {
		return issues.Branch{}
	}

	converted := issues.Branch{Ref: branch.Ref, SHA: branch.Sha}
	if branch.Repository != nil {
		converted.Repo = branch.Repository.FullName
	}
	return converted
}
