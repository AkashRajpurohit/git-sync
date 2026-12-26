package sync

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/AkashRajpurohit/git-sync/pkg/config"
	"github.com/AkashRajpurohit/git-sync/pkg/issues"
	"github.com/AkashRajpurohit/git-sync/pkg/releases"
)

func TestSyncPullRequestsRetriesThenGoesIncremental(t *testing.T) {
	stats = newStats()
	t.Cleanup(func() { stats = newStats() })
	cfg := config.Config{BackupDir: t.TempDir(), Retry: config.RetryConfig{Count: 2}}
	updated := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)

	calls := 0
	SyncPullRequests("acme", "alpha", cfg, func(_ time.Time, incremental bool) ([]issues.PullRequest, error) {
		calls++
		if incremental {
			t.Error("the first sync was incremental")
		}
		if calls == 1 {
			return nil, errors.New("bad gateway")
		}
		return []issues.PullRequest{{Issue: issues.Issue{Number: 1, UpdatedAt: updated}}}, nil
	})
	SyncPullRequests("acme", "alpha", cfg, func(since time.Time, incremental bool) ([]issues.PullRequest, error) {
		if !incremental || !since.Equal(updated) {
			t.Errorf("second sync: got incremental=%v since=%v", incremental, since)
		}
		return nil, nil
	})

	section := stats.sections[PullRequests]
	if section.Success != 2 || len(section.Failed) != 0 {
		t.Errorf("recorded: got %+v, want 2 successes", section)
	}
}

func TestSyncReleasesDownloadsAssetsOnlyWhenAsked(t *testing.T) {
	stats = newStats()
	t.Cleanup(func() { stats = newStats() })

	for _, wanted := range []bool{false, true} {
		cfg := config.Config{BackupDir: t.TempDir(), IncludeReleaseAssets: wanted}
		downloaded := false

		SyncReleases("acme", "alpha", cfg, func() ([]releases.Release, error) {
			return []releases.Release{{TagName: "v1", Assets: []releases.Asset{{ID: 1, Name: "x"}}}}, nil
		}, func(context.Context, releases.Asset) (io.ReadCloser, error) {
			downloaded = true
			return nil, errors.New("gone")
		})

		if downloaded != wanted {
			t.Errorf("include_release_assets=%v: downloaded=%v", wanted, downloaded)
		}
	}

	section := stats.sections[Releases]
	if section.Success != 1 || len(section.Failed) != 1 {
		t.Errorf("recorded: got %+v, want one success and one failed download", section)
	}
}
