package forgejo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"

	fg "codeberg.org/mvdkleijn/forgejo-sdk/forgejo/v4"
	"github.com/AkashRajpurohit/git-sync/pkg/releases"
)

func (c *ForgejoClient) fetchReleases(owner, repo string) ([]releases.Release, error) {
	client, err := c.createClient()
	if err != nil {
		return nil, err
	}

	opt := fg.ListReleasesOptions{ListOptions: fg.ListOptions{Page: 1, PageSize: 50}}
	var all []releases.Release
	for {
		page, resp, err := client.ListReleases(owner, repo, opt)
		if err != nil {
			return nil, err
		}

		for _, release := range page {
			all = append(all, c.convertRelease(release))
		}

		if resp.NextPage == 0 {
			return all, nil
		}
		opt.Page = resp.NextPage
	}
}

func (c *ForgejoClient) downloadAsset(ctx context.Context, asset releases.Asset) (io.ReadCloser, error) {
	location, err := url.Parse(asset.URL)
	if err != nil {
		return nil, err
	}
	location.Scheme, location.Host = c.serverConfig.Protocol, c.serverConfig.Domain

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, location.String(), nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "token "+c.tokenManager.GetNextToken())

	client := &http.Client{CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if next.URL.Scheme != request.URL.Scheme || next.URL.Host != request.URL.Host {
			next.Header.Del("Authorization")
		}
		return nil
	}}

	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, fmt.Errorf("the server answered %s", response.Status)
	}

	return response.Body, nil
}

func (c *ForgejoClient) convertRelease(fgRelease *fg.Release) releases.Release {
	release := releases.Release{
		ID:         fgRelease.ID,
		TagName:    fgRelease.TagName,
		Target:     fgRelease.Target,
		Name:       fgRelease.Title,
		Body:       fgRelease.Note,
		Draft:      fgRelease.IsDraft,
		Prerelease: fgRelease.IsPrerelease,
		Author:     convertForgejoUser(fgRelease.Publisher, "").Login,
		URL:        fgRelease.HTMLURL,
		CreatedAt:  fgRelease.CreatedAt,
		Assets:     []releases.Asset{},
	}

	if !fgRelease.PublishedAt.IsZero() {
		release.PublishedAt = &fgRelease.PublishedAt
	}

	for _, attachment := range fgRelease.Attachments {
		release.Assets = append(release.Assets, releases.Asset{
			ID:       attachment.ID,
			Name:     attachment.Name,
			Size:     attachment.Size,
			URL:      attachment.DownloadURL,
			External: !c.isHosted(attachment.DownloadURL, fgRelease.HTMLURL),
		})
	}

	return release
}

func (c *ForgejoClient) isHosted(assetURL, releaseURL string) bool {
	asset, err := url.Parse(assetURL)
	if err != nil {
		return false
	}
	if asset.Host == c.serverConfig.Domain {
		return true
	}

	release, err := url.Parse(releaseURL)
	return err == nil && release.Host != "" && asset.Host == release.Host
}
