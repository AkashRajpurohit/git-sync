package sync

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/AkashRajpurohit/git-sync/pkg/config"
	"github.com/AkashRajpurohit/git-sync/pkg/logger"
)

const credentialHelper = `!f() { test "$1" = get && printf 'username=%s\npassword=%s\n' "$GIT_SYNC_USERNAME" "$GIT_SYNC_PASSWORD"; }; f`

type gitAuth struct {
	server   string
	username string
	token    string
}

const bitbucketAPITokenUsername = "x-bitbucket-api-token-auth"

func platformAuth(cfg config.Config) *gitAuth {
	username := cfg.Username
	if cfg.Platform == "bitbucket" && cfg.Email != "" {
		username = bitbucketAPITokenUsername
	}

	return &gitAuth{
		server:   fmt.Sprintf("%s://%s", cfg.Server.Protocol, cfg.Server.Domain),
		username: username,
		token:    tokenManager.GetNextToken(),
	}
}

func platformRepoURL(cfg config.Config, repoFullName, suffix string) string {
	return fmt.Sprintf("%s://%s/%s%s", cfg.Server.Protocol, cfg.Server.Domain, repoFullName, suffix)
}

func gitCommand(auth *gitAuth, args ...string) *exec.Cmd {
	if auth == nil {
		return exec.Command("git", args...)
	}

	withHelper := append([]string{
		"-c", "credential.helper=",
		"-c", fmt.Sprintf("credential.%s.helper=%s", auth.server, credentialHelper),
	}, args...)
	command := exec.Command("git", withHelper...)
	command.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_SYNC_USERNAME="+auth.username,
		"GIT_SYNC_PASSWORD="+auth.token,
	)

	return command
}

func runGit(command *exec.Cmd) (string, error) {
	output, err := command.CombinedOutput()
	text := redact(string(output))
	logger.Debugf("Output: %s\n", text)

	if err != nil {
		if reason := lastLine(text); reason != "" {
			return text, fmt.Errorf("%w: %s", err, reason)
		}
		return text, err
	}

	return text, nil
}

func redact(text string) string {
	if tokenManager == nil {
		return text
	}

	for _, token := range tokenManager.GetAllTokens() {
		if token != "" {
			text = strings.ReplaceAll(text, token, "***")
		}
	}

	return text
}

func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

func gitDir(repoPath string) string {
	if info, err := os.Stat(filepath.Join(repoPath, ".git")); err == nil && info.IsDir() {
		return filepath.Join(repoPath, ".git")
	}

	return repoPath
}

func scrubStoredCredentials(repoPath, cleanURL string) bool {
	dir := gitDir(repoPath)

	output, err := exec.Command("git", "--git-dir", dir, "config", "--get", "remote.origin.url").Output()
	if err != nil {
		return false
	}

	storedURL := strings.TrimSpace(string(output))
	if storedURL == cleanURL {
		return true
	}

	stored, err := url.Parse(storedURL)
	if err != nil || stored.User == nil || (stored.Scheme != "http" && stored.Scheme != "https") {
		return false
	}

	if _, hasPassword := stored.User.Password(); !hasPassword {
		return false
	}

	if err := exec.Command("git", "--git-dir", dir, "remote", "set-url", "origin", cleanURL).Run(); err != nil {
		logger.Warnf("Could not remove the stored credentials from %s: %v", repoPath, err)
		return false
	}

	logger.Infof("Removed the access token that an older version stored in %s", repoPath)
	return true
}
