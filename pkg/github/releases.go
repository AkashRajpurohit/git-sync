package github

import (
	"context"
	"io"
	"net/http"

	"github.com/AkashRajpurohit/git-sync/pkg/releases"
	gh "github.com/google/go-github/v94/github"
)

func (c *GitHubClient) fetchReleases(owner, repo string) ([]releases.Release, error) {
	client, err := c.createClient()
	if err != nil {
		return nil, err
	}

	opt := &gh.ListOptions{PerPage: 100}
	var all []releases.Release
	for {
		page, resp, err := client.Repositories.ListReleases(context.Background(), owner, repo, opt)
		if err != nil {
			return nil, err
		}

		for _, release := range page {
			all = append(all, convertGitHubRelease(release))
		}

		if resp.NextPage == 0 {
			return all, nil
		}
		opt.Page = resp.NextPage
	}
}

func (c *GitHubClient) assetDownloader(owner, repo string) releases.Downloader {
	return func(ctx context.Context, asset releases.Asset) (io.ReadCloser, error) {
		client, err := c.newClient()
		if err != nil {
			return nil, err
		}

		body, _, err := client.Repositories.DownloadReleaseAsset(ctx, owner, repo, asset.ID, http.DefaultClient)
		return body, err
	}
}

func convertGitHubRelease(ghRelease *gh.RepositoryRelease) releases.Release {
	release := releases.Release{
		ID:         ghRelease.ID,
		TagName:    ghRelease.TagName,
		Target:     ghRelease.TargetCommitish,
		Name:       ghRelease.GetName(),
		Body:       ghRelease.GetBody(),
		Draft:      ghRelease.Draft,
		Prerelease: ghRelease.Prerelease,
		Author:     ghRelease.GetAuthor().GetLogin(),
		URL:        ghRelease.HTMLURL,
		CreatedAt:  ghRelease.CreatedAt.Time,
		Assets:     []releases.Asset{},
	}

	if ghRelease.PublishedAt != nil {
		release.PublishedAt = &ghRelease.PublishedAt.Time
	}

	for _, asset := range ghRelease.Assets {
		if state := asset.GetState(); state != "" && state != "uploaded" {
			continue
		}
		release.Assets = append(release.Assets, releases.Asset{
			ID:          asset.GetID(),
			Name:        asset.GetName(),
			Size:        int64(asset.GetSize()),
			ContentType: asset.GetContentType(),
			URL:         asset.GetBrowserDownloadURL(),
			Digest:      asset.GetDigest(),
		})
	}

	return release
}
