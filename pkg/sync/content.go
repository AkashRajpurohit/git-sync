package sync

import (
	"fmt"
	"time"

	"github.com/AkashRajpurohit/git-sync/pkg/config"
	"github.com/AkashRajpurohit/git-sync/pkg/issues"
	"github.com/AkashRajpurohit/git-sync/pkg/logger"
	"github.com/AkashRajpurohit/git-sync/pkg/releases"
)

func SyncIssues(owner, repo string, cfg config.Config, fetch func(since time.Time, incremental bool) ([]issues.Issue, error)) {
	since, incremental := issues.ReadLastSyncTime(cfg.BackupDir, owner, repo)

	syncContent(Issues, "issues", owner, repo, cfg, func() (int, error) {
		all, err := fetch(since, incremental)
		if err != nil {
			return 0, err
		}
		return len(all), issues.WriteIssues(cfg.BackupDir, owner, repo, all)
	})
}

func SyncPullRequests(owner, repo string, cfg config.Config, fetch func(since time.Time, incremental bool) ([]issues.PullRequest, error)) {
	since, incremental := issues.ReadLastPullRequestSyncTime(cfg.BackupDir, owner, repo)

	syncContent(PullRequests, "pull requests", owner, repo, cfg, func() (int, error) {
		all, err := fetch(since, incremental)
		if err != nil {
			return 0, err
		}
		return len(all), issues.WritePullRequests(cfg.BackupDir, owner, repo, all)
	})
}

func SyncReleases(owner, repo string, cfg config.Config, fetch func() ([]releases.Release, error), download releases.Downloader) {
	if !cfg.IncludeReleaseAssets {
		download = nil
	}

	syncContent(Releases, "releases", owner, repo, cfg, func() (int, error) {
		all, err := fetch()
		if err != nil {
			return 0, err
		}
		return len(all), releases.Write(cfg.BackupDir, owner, repo, all, download)
	})
}

func syncContent(content Content, noun, owner, repo string, cfg config.Config, operation func() (int, error)) {
	label := fmt.Sprintf("%s/%s", owner, repo)
	logger.Infof("Syncing %s for: %s", noun, label)

	count := 0
	err := Retry(cfg, func() error {
		var err error
		count, err = operation()
		return err
	}, fmt.Sprintf("sync %s %s", noun, label))

	if err != nil {
		logger.Errorf("Failed to sync %s for %s: %v", noun, label, err)
		RecordFailure(content, label, err)
		return
	}

	logger.Infof("Synced %d %s for %s", count, noun, label)
	recordSuccess(content)
}
