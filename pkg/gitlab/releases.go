package gitlab

import (
	"github.com/AkashRajpurohit/git-sync/pkg/releases"
	gl "gitlab.com/gitlab-org/api/client-go/v3"
)

func (c *GitlabClient) fetchReleases(projectID int64) ([]releases.Release, error) {
	client, err := c.createClient()
	if err != nil {
		return nil, err
	}

	opt := &gl.ListReleasesOptions{ListOptions: gl.ListOptions{PerPage: 100}}
	var all []releases.Release
	for {
		page, resp, err := client.Releases.ListReleases(projectID, opt)
		if err != nil {
			return nil, err
		}

		for _, release := range page {
			all = append(all, convertGitLabRelease(release))
		}

		if resp.NextPage == 0 {
			return all, nil
		}
		opt.Page = resp.NextPage
	}
}

func convertGitLabRelease(glRelease *gl.Release) releases.Release {
	release := releases.Release{
		TagName:     glRelease.TagName,
		Target:      glRelease.Commit.ID,
		Name:        glRelease.Name,
		Body:        glRelease.Description,
		Author:      glRelease.Author.Username,
		URL:         glRelease.Links.Self,
		CreatedAt:   timeOrZero(glRelease.CreatedAt),
		PublishedAt: glRelease.ReleasedAt,
		Assets:      []releases.Asset{},
	}

	for _, link := range glRelease.Assets.Links {
		release.Assets = append(release.Assets, releases.Asset{ID: link.ID, Name: link.Name, URL: link.URL, External: true})
	}

	return release
}
