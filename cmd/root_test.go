package cmd

import (
	"errors"
	"os"
	"testing"

	"github.com/AkashRajpurohit/git-sync/pkg/config"
	"github.com/AkashRajpurohit/git-sync/pkg/logger"
	"github.com/AkashRajpurohit/git-sync/pkg/token"
)

type fakeClient struct {
	err   error
	calls int
}

func (c *fakeClient) Sync(cfg config.Config) error {
	c.calls++
	return c.err
}

func (c *fakeClient) GetTokenManager() *token.Manager {
	return token.NewManager(nil)
}

func TestMain(m *testing.M) {
	logger.InitLogger("fatal")
	os.Exit(m.Run())
}

func TestRunSyncSucceedsWhenNothingFailed(t *testing.T) {
	client := &fakeClient{}

	if failed := runSync(config.Config{Platform: "github"}, client); failed {
		t.Error("a clean run was reported as failed")
	}
	if client.calls != 1 {
		t.Errorf("platform syncs: got %d, want 1", client.calls)
	}
}

func TestRunSyncFailsWhenTheRepositoryListCannotBeRead(t *testing.T) {
	client := &fakeClient{err: errors.New("401 Bad credentials")}

	if failed := runSync(config.Config{Platform: "github"}, client); !failed {
		t.Error("a run that could not list repositories was reported as successful")
	}

	if failed := runSync(config.Config{Platform: "github"}, &fakeClient{}); failed {
		t.Error("the failure carried over into the next run")
	}
}
