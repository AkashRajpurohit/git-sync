package sync

import (
	"errors"
	"fmt"
	"os"
	"os/exec"

	"github.com/AkashRajpurohit/git-sync/pkg/config"
	"github.com/AkashRajpurohit/git-sync/pkg/logger"
)

func EnableLFS() error {
	if err := exec.Command("git", "lfs", "version").Run(); err != nil {
		return errors.New("include_lfs needs git-lfs, which is not installed. See https://git-lfs.com")
	}

	return os.Setenv("GIT_LFS_SKIP_SMUDGE", "1")
}

func syncLFS(label, repoPath, repoURL string, auth *gitAuth, cfg config.Config) {
	logger.Info("Syncing LFS objects for: ", label)

	err := Retry(cfg, func() error {
		return fetchLFS(repoPath, repoURL, auth, cfg.CloneType)
	}, fmt.Sprintf("sync LFS objects %s", label))

	if err != nil {
		logger.Errorf("Failed to sync LFS objects for %s: %v", label, err)
		RecordFailure(LFS, label, err)
		return
	}

	logger.Info("Synced LFS objects for: ", label)
	recordSuccess(LFS)
}

func fetchLFS(repoPath, repoURL string, auth *gitAuth, cloneType string) error {
	location := []string{"--git-dir", repoPath}
	if hasWorktree(cloneType) {
		location = []string{"-C", repoPath}
	}

	run := func(args ...string) error {
		_, err := runGit(gitCommand(auth, append(location, args...)...))
		return err
	}

	if !hasWorktree(cloneType) {
		return run("lfs", "fetch", "--all", repoURL)
	}

	if err := run("lfs", "install", "--local", "--skip-repo", "--skip-smudge"); err != nil {
		return err
	}

	fetch := []string{"lfs", "fetch", "--all", repoURL}
	if cloneType == "shallow" {
		fetch = []string{"lfs", "fetch", "--include=", "--exclude=", repoURL, "HEAD"}
	}
	if err := run(fetch...); err != nil {
		return err
	}

	return run("lfs", "checkout")
}
