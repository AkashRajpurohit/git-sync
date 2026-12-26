package sync

import (
	"fmt"
	"runtime"
	"sync"

	"github.com/AkashRajpurohit/git-sync/pkg/config"
	"github.com/AkashRajpurohit/git-sync/pkg/logger"
	"github.com/AkashRajpurohit/git-sync/pkg/notification"
	"github.com/AkashRajpurohit/git-sync/pkg/telemetry"
	"github.com/AkashRajpurohit/git-sync/pkg/version"
)

type Content int

const (
	Repos Content = iota
	Wikis
	Issues
	PullRequests
	Releases
	LFS
)

type SyncStats struct {
	mu            sync.Mutex
	sections      []notification.Section
	refsPreserved int
}

func newStats() *SyncStats {
	return &SyncStats{sections: []notification.Section{
		Repos:        {Title: "Repositories", Synced: "successfully synced", Noun: "repositories"},
		Wikis:        {Title: "Wikis", Synced: "successfully synced", Noun: "wikis"},
		Issues:       {Title: "Issues", Synced: "repositories' issues synced", Noun: "issues"},
		PullRequests: {Title: "Pull requests", Synced: "repositories' pull requests synced", Noun: "pull requests", Optional: true},
		Releases:     {Title: "Releases", Synced: "repositories' releases synced", Noun: "releases", Optional: true},
		LFS:          {Title: "LFS", Synced: "repositories' LFS objects synced", Noun: "LFS syncs", Optional: true},
	}}
}

var stats = newStats()

func recordSuccess(content Content) {
	stats.mu.Lock()
	defer stats.mu.Unlock()
	stats.sections[content].Success++
}

func RecordFailure(content Content, name string, err error) {
	stats.mu.Lock()
	defer stats.mu.Unlock()
	section := &stats.sections[content]
	section.Failed = append(section.Failed, fmt.Sprintf("%s (Error: %v)", name, err))
}

func recordPreserved(count int) {
	stats.mu.Lock()
	defer stats.mu.Unlock()
	stats.refsPreserved += count
}

func LogRepoCount(count int, repoType string) {
	logger.Info("Total ", repoType, " repositories: ", count)
}

func LogSyncSummary(cfg *config.Config) bool {
	finished := stats
	stats = newStats()

	summary := &notification.SyncSummary{Sections: finished.sections, RefsPreserved: finished.refsPreserved}

	for _, section := range summary.Shown() {
		logger.Info(section.SuccessLine())
		if len(section.Failed) > 0 {
			logger.Error(section.FailureLine())
			logger.Errorf("%s", section.Failed)
		}
	}

	if finished.refsPreserved > 0 {
		logger.Warnf("%s, under %s", summary.PreservedLine(), rescueNamespace)
	}

	if err := notification.NotifyAll(&cfg.Notification, summary); err != nil {
		logger.Errorf("Failed to send notifications: %v", err)
	}

	telemetry.CaptureEvent("sync_completed", map[string]interface{}{
		"platform":       cfg.Platform,
		"clone_type":     cfg.CloneType,
		"concurrency":    cfg.Concurrency,
		"include_wiki":   cfg.IncludeWiki,
		"include_issues": cfg.IncludeIssues,
		"include_forks":  cfg.IncludeForks,
		"repos_success":  finished.sections[Repos].Success,
		"repos_failed":   len(finished.sections[Repos].Failed),
		"wikis_success":  finished.sections[Wikis].Success,
		"wikis_failed":   len(finished.sections[Wikis].Failed),
		"issues_success": finished.sections[Issues].Success,
		"issues_failed":  len(finished.sections[Issues].Failed),
		"app_version":    version.Version,
		"os":             runtime.GOOS,
		"arch":           runtime.GOARCH,
	})

	return summary.HasFailures()
}
