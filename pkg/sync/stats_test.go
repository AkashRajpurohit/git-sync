package sync

import (
	"os"
	"testing"

	"github.com/AkashRajpurohit/git-sync/pkg/config"
	"github.com/AkashRajpurohit/git-sync/pkg/logger"
)

func TestMain(m *testing.M) {
	logger.InitLogger("fatal")
	os.Exit(m.Run())
}

func TestLogSyncSummaryReportsFailuresOnce(t *testing.T) {
	cfg := &config.Config{}

	recordSuccess(Repos)
	if failed := LogSyncSummary(cfg); failed {
		t.Error("a run without failures was reported as failed")
	}

	RecordFailure(Issues, "acme/alpha", os.ErrDeadlineExceeded)
	if failed := LogSyncSummary(cfg); !failed {
		t.Error("a failed issue fetch did not fail the run")
	}

	if failed := LogSyncSummary(cfg); failed {
		t.Error("failures from the previous run carried over")
	}
}
