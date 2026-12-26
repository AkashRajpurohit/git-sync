package sync

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/AkashRajpurohit/git-sync/pkg/config"
	"github.com/AkashRajpurohit/git-sync/pkg/issues"
	"github.com/AkashRajpurohit/git-sync/pkg/logger"
	"github.com/AkashRajpurohit/git-sync/pkg/token"
)

var tokenManager *token.Manager

func InitTokenManager(tokens []string) {
	tokenManager = token.NewManager(tokens)
}

func getBaseDirectoryPath(repoOwner, repoName string, config config.Config) string {
	return filepath.Join(config.BackupDir, repoOwner, repoName)
}

func cloneArgs(cloneType, repoPath, repoURL string) []string {
	switch cloneType {
	case "full":
		return []string{"clone", repoURL, repoPath}
	case "mirror":
		return []string{"clone", "--mirror", repoURL, repoPath}
	case "shallow":
		return []string{"clone", "--depth", "1", repoURL, repoPath}
	default:
		return []string{"clone", "--bare", repoURL, repoPath}
	}
}

func fetchArgs(cloneType, repoPath, repoURL string) []string {
	switch cloneType {
	case "full", "shallow":
		return []string{"-C", repoPath, "pull", "--prune", repoURL}
	case "mirror":
		return []string{"-C", repoPath, "fetch", "--prune", repoURL, "+*:*"}
	default:
		return []string{"--git-dir", repoPath, "fetch", "--prune", repoURL, "+*:*"}
	}
}

func CloneOrUpdateRepo(repoOwner, repoName string, config config.Config) {
	if tokenManager == nil {
		InitTokenManager(config.Tokens)
	}

	repoFullName := fmt.Sprintf("%s/%s", repoOwner, repoName)
	repoURL := platformRepoURL(config, repoFullName, ".git")
	repoPath := filepath.Join(getBaseDirectoryPath(repoOwner, repoName, config), repoName+".git")

	cloneOrUpdate("repo", repoFullName, repoPath, repoURL, platformAuth(config), config)
}

func CloneOrUpdateRawRepo(repoOwner, repoName, repoURL string, config config.Config) {
	repoPath := filepath.Join(getBaseDirectoryPath(repoOwner, repoName, config), repoName+".git")

	cloneOrUpdate("raw repo", repoURL, repoPath, repoURL, nil, config)
}

func cloneOrUpdate(kind, label, repoPath, repoURL string, auth *gitAuth, config config.Config) {
	if _, err := os.Stat(repoPath); os.IsNotExist(err) {
		logger.Infof("Cloning %s: %s", kind, label)
		logger.Debugf("Cloning with clone type %s: %s", config.CloneType, repoURL)

		err := Retry(config, func() error {
			_, err := runGit(gitCommand(auth, cloneArgs(config.CloneType, repoPath, repoURL)...))
			return err
		}, fmt.Sprintf("clone %s", label))

		if err != nil {
			logger.Errorf("Failed to clone %s %s: %v", kind, label, err)
			RecordRepoFailure(label, err)
			return
		}

		logger.Infof("Cloned %s: %s", kind, label)
		recordRepoSuccess()
		return
	}

	logger.Infof("Updating %s: %s", kind, label)
	logger.Debugf("Updating with clone type %s: %s", config.CloneType, repoPath)

	if auth != nil {
		scrubStoredCredentials(repoPath, repoURL)
	}

	err := Retry(config, func() error {
		_, err := runGit(gitCommand(auth, fetchArgs(config.CloneType, repoPath, repoURL)...))
		return err
	}, fmt.Sprintf("update %s", label))

	if err != nil {
		logger.Errorf("Failed to update %s %s: %v", kind, label, err)
		RecordRepoFailure(label, err)
		return
	}

	logger.Infof("Updated %s: %s", kind, label)
	recordRepoSuccess()
}

func SyncWiki(repoOwner, repoName string, config config.Config) {
	if tokenManager == nil {
		InitTokenManager(config.Tokens)
	}

	repoFullName := fmt.Sprintf("%s/%s", repoOwner, repoName)
	repoWikiURL := platformRepoURL(config, repoFullName, ".wiki.git")
	repoWikiPath := filepath.Join(getBaseDirectoryPath(repoOwner, repoName, config), repoName+".wiki.git")

	// Special handling for bitbucket since it does not follow the traditional pattern for wiki repos
	// @see here: https://support.atlassian.com/bitbucket-cloud/docs/clone-a-wiki/
	if config.Platform == "bitbucket" {
		repoWikiURL = platformRepoURL(config, repoFullName, ".git/wiki")
	}

	if _, err := os.Stat(repoWikiPath); os.IsNotExist(err) {
		logger.Info("Cloning wiki: ", repoFullName)
		wikiNotFound := false

		err := Retry(config, func() error {
			output, err := runGit(gitCommand(platformAuth(config), "clone", repoWikiURL, repoWikiPath))
			if err != nil && strings.Contains(output, "not found") {
				wikiNotFound = true
				// Don't retry for non-existent wikis
				return nil
			}
			return err
		}, fmt.Sprintf("clone wiki %s", repoFullName))

		if err != nil && !wikiNotFound {
			logger.Errorf("Failed to clone wiki %s: %v", repoFullName, err)
			recordWikiFailure(repoFullName, err)
			return
		}

		if wikiNotFound {
			logger.Warnf("The wiki for repository %s does not exist. Please check your repository settings and make sure that either wiki is disabled if it is not being used or create a wiki page to start with.", repoFullName)
		} else {
			logger.Info("Cloned wiki: ", repoFullName)
			recordWikiSuccess()
		}
	} else {
		logger.Info("Updating wiki: ", repoFullName)

		remote := repoWikiURL
		if scrubStoredCredentials(repoWikiPath, repoWikiURL) {
			remote = "origin"
		}

		err := Retry(config, func() error {
			_, err := runGit(gitCommand(platformAuth(config), "-C", repoWikiPath, "pull", "--prune", remote))
			return err
		}, fmt.Sprintf("update wiki %s", repoFullName))

		if err != nil {
			logger.Errorf("Failed to update wiki %s: %v", repoFullName, err)
			recordWikiFailure(repoFullName, err)
			return
		}

		logger.Info("Updated wiki: ", repoFullName)
		recordWikiSuccess()
	}
}

func SyncIssues(repoOwner, repoName string, allIssues []issues.Issue, cfg config.Config) {
	repoFullName := fmt.Sprintf("%s/%s", repoOwner, repoName)
	logger.Info("Syncing issues for: ", repoFullName)

	err := Retry(cfg, func() error {
		return issues.WriteIssues(cfg.BackupDir, repoOwner, repoName, allIssues)
	}, fmt.Sprintf("sync issues %s", repoFullName))

	if err != nil {
		logger.Errorf("Failed to sync issues for %s: %v", repoFullName, err)
		RecordIssuesFailure(repoFullName, err)
		return
	}

	logger.Infof("Synced %d issues for %s", len(allIssues), repoFullName)
	recordIssuesSuccess()
}
