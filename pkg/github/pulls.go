package github

import (
	"context"
	"fmt"
	"time"

	"github.com/AkashRajpurohit/git-sync/pkg/issues"
	"github.com/AkashRajpurohit/git-sync/pkg/logger"
	gh "github.com/google/go-github/v94/github"
)

func (c *GitHubClient) fetchPullRequests(owner, repo string, since time.Time, incremental bool) ([]issues.PullRequest, error) {
	ctx := context.Background()
	client, err := c.createClient()
	if err != nil {
		return nil, err
	}

	ghPulls, err := listPullRequests(ctx, client, owner, repo, since, incremental)
	if err != nil {
		return nil, err
	}
	logger.Debugf("Found %d pull requests for %s/%s", len(ghPulls), owner, repo)

	var comments map[int][]issues.Comment
	var reviewComments map[int][]issues.ReviewComment
	if !incremental && len(ghPulls) > 0 {
		if comments, err = c.fetchAllComments(ctx, owner, repo); err != nil {
			return nil, fmt.Errorf("comments: %w", err)
		}
		if reviewComments, err = fetchReviewComments(ctx, client, owner, repo, 0); err != nil {
			return nil, fmt.Errorf("review comments: %w", err)
		}
	}

	pulls := make([]issues.PullRequest, 0, len(ghPulls))
	for _, ghPull := range ghPulls {
		pull := convertGitHubPullRequest(ghPull)

		if incremental {
			pull.Comments, err = c.fetchIssueComments(ctx, client, owner, repo, pull.Number)
			if err != nil {
				return nil, fmt.Errorf("comments of pull request #%d: %w", pull.Number, err)
			}
			reviewComments, err = fetchReviewComments(ctx, client, owner, repo, pull.Number)
			if err != nil {
				return nil, fmt.Errorf("review comments of pull request #%d: %w", pull.Number, err)
			}
		} else {
			pull.Comments = comments[pull.Number]
		}
		pull.ReviewComments = reviewComments[pull.Number]

		pulls = append(pulls, pull)
	}

	return pulls, nil
}

func listPullRequests(ctx context.Context, client *gh.Client, owner, repo string, since time.Time, incremental bool) ([]*gh.PullRequest, error) {
	opt := &gh.PullRequestListOptions{
		State:       "all",
		Sort:        "updated",
		Direction:   "desc",
		ListOptions: gh.ListOptions{PerPage: 100},
	}

	var all []*gh.PullRequest
	for {
		page, resp, err := client.PullRequests.List(ctx, owner, repo, opt)
		if err != nil {
			return nil, err
		}

		for _, pull := range page {
			if incremental && pull.GetUpdatedAt().Before(since) {
				return all, nil
			}
			all = append(all, pull)
		}

		if resp.NextPage == 0 {
			return all, nil
		}
		opt.Page = resp.NextPage
	}
}

func fetchReviewComments(ctx context.Context, client *gh.Client, owner, repo string, number int) (map[int][]issues.ReviewComment, error) {
	opt := &gh.PullRequestListCommentsOptions{
		Sort:        "created",
		Direction:   "asc",
		ListOptions: gh.ListOptions{PerPage: 100},
	}

	byPull := map[int][]issues.ReviewComment{}
	for {
		page, resp, err := client.PullRequests.ListComments(ctx, owner, repo, number, opt)
		if err != nil {
			return nil, err
		}

		for _, comment := range page {
			pullNumber := number
			if pullNumber == 0 {
				pullNumber = extractIssueNumber(comment.GetPullRequestURL())
			}

			line := comment.GetLine()
			if line == 0 {
				line = comment.GetOriginalLine()
			}

			byPull[pullNumber] = append(byPull[pullNumber], issues.ReviewComment{
				Comment: issues.Comment{
					ID:        comment.GetID(),
					Body:      comment.GetBody(),
					Author:    issues.User{Login: comment.GetUser().GetLogin(), URL: comment.GetUser().GetHTMLURL()},
					URL:       comment.GetHTMLURL(),
					CreatedAt: comment.GetCreatedAt().Time,
					UpdatedAt: comment.GetUpdatedAt().Time,
				},
				Path:      comment.GetPath(),
				Line:      line,
				DiffHunk:  comment.GetDiffHunk(),
				InReplyTo: comment.GetInReplyTo(),
			})
		}

		if resp.NextPage == 0 {
			return byPull, nil
		}
		opt.Page = resp.NextPage
	}
}

func convertGitHubPullRequest(ghPull *gh.PullRequest) issues.PullRequest {
	pull := issues.PullRequest{
		Issue: issues.Issue{
			Number:    ghPull.GetNumber(),
			Title:     ghPull.GetTitle(),
			Body:      ghPull.GetBody(),
			State:     ghPull.GetState(),
			Author:    issues.User{Login: ghPull.GetUser().GetLogin(), URL: ghPull.GetUser().GetHTMLURL()},
			Labels:    make([]string, 0, len(ghPull.Labels)),
			Assignees: make([]issues.User, 0, len(ghPull.Assignees)),
			Milestone: ghPull.GetMilestone().GetTitle(),
			URL:       ghPull.GetHTMLURL(),
			CreatedAt: ghPull.GetCreatedAt().Time,
			UpdatedAt: ghPull.GetUpdatedAt().Time,
		},
		Draft:  ghPull.GetDraft(),
		Merged: ghPull.MergedAt != nil,
		Head:   convertGitHubBranch(ghPull.GetHead()),
		Base:   convertGitHubBranch(ghPull.GetBase()),
	}

	for _, label := range ghPull.Labels {
		pull.Labels = append(pull.Labels, label.GetName())
	}
	for _, assignee := range ghPull.Assignees {
		pull.Assignees = append(pull.Assignees, issues.User{Login: assignee.GetLogin(), URL: assignee.GetHTMLURL()})
	}
	if ghPull.ClosedAt != nil {
		pull.ClosedAt = &ghPull.ClosedAt.Time
	}
	if ghPull.MergedAt != nil {
		pull.MergedAt = &ghPull.MergedAt.Time
		pull.MergeCommit = ghPull.GetMergeCommitSHA()
	}

	return pull
}

func convertGitHubBranch(branch *gh.PullRequestBranch) issues.Branch {
	return issues.Branch{Ref: branch.GetRef(), SHA: branch.GetSHA(), Repo: branch.GetRepo().GetFullName()}
}
