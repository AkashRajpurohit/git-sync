package sync

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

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

func fetchArgs(cloneType, repoPath, repoURL string, protect bool) []string {
	var args []string
	if protect {
		args = append(args, "-c", "gc.auto=0")
	}

	switch cloneType {
	case "full":
		return append(args, "-C", repoPath, "fetch", "--prune", "--force", repoURL,
			"+refs/heads/*:refs/remotes/origin/*", "+refs/tags/*:refs/tags/*")
	case "shallow":
		return append(args, "-C", repoPath, "fetch", "--depth", "1", repoURL, "HEAD")
	case "mirror":
		args = append(args, "-C", repoPath, "fetch", "--prune", repoURL, "+*:*")
	default:
		args = append(args, "--git-dir", repoPath, "fetch", "--prune", repoURL, "+*:*")
	}

	if supportsNegativeRefspecs() {
		args = append(args, rescueExclusion)
	}

	return args
}

func hasWorktree(cloneType string) bool {
	return cloneType == "full" || cloneType == "shallow"
}

func updateRepo(label, repoPath, repoURL, cloneType string, auth *gitAuth, cfg config.Config) error {
	dir := gitDir(repoPath)
	if !isRepository(dir) {
		return fmt.Errorf("%s exists but is not a git repository. Remove it so that it can be cloned again", repoPath)
	}

	namespaces := bareNamespaces
	if hasWorktree(cloneType) {
		namespaces = worktreeNamespaces
	}

	protect := cfg.RewriteProtection.Enabled && cloneType != "shallow"
	if protect && !hasWorktree(cloneType) && !supportsNegativeRefspecs() {
		warnAboutOldGit()
		protect = false
	}
	if !protect {
		if err := forgetPendingSnapshot(dir); err != nil {
			return err
		}
	}

	return Retry(cfg, func() error {
		var before refSnapshot
		if protect {
			interrupted, err := readPendingSnapshot(dir)
			if err != nil {
				return err
			}
			if interrupted != nil {
				if err := preserveLostRefs(dir, label, interrupted, namespaces, cfg); err != nil {
					return err
				}
			}

			before, err = writePendingSnapshot(dir, namespaces)
			if err != nil {
				return err
			}
		}

		_, err := runGit(gitCommand(auth, fetchArgs(cloneType, repoPath, repoURL, protect)...))
		if err == nil && hasWorktree(cloneType) {
			err = checkoutLatest(repoPath, repoURL, cloneType, auth)
		}

		if protect {
			if rescueErr := preserveLostRefs(dir, label, before, namespaces, cfg); rescueErr != nil {
				return errors.Join(err, rescueErr)
			}
		}

		return err
	}, fmt.Sprintf("update %s", label))
}

func preserveLostRefs(dir, label string, before refSnapshot, namespaces []string, cfg config.Config) error {
	now := time.Now().UTC()

	rescued, err := rescueLostRefs(dir, label, before, namespaces, now.Format(rescueStampLayout))
	recordPreserved(rescued)
	if err != nil {
		return err
	}

	if err := forgetPendingSnapshot(dir); err != nil {
		return err
	}
	expireRescuedRefs(dir, cfg.RewriteProtection.RetentionDays, now)
	exec.Command("git", "--git-dir", dir, "gc", "--auto", "--quiet").Run()

	return nil
}

func checkoutLatest(repoPath, repoURL, cloneType string, auth *gitAuth) error {
	dir := gitDir(repoPath)

	if cloneType == "shallow" {
		return resetTo(repoPath, "FETCH_HEAD", auth)
	}

	head, err := gitOutput(dir, "symbolic-ref", "-q", "HEAD")
	branch := strings.TrimPrefix(head, "refs/heads/")
	if err != nil || branch == head {
		logger.Debugf("%s is not on a branch, leaving its working tree as it is", repoPath)
		return nil
	}

	if _, err := gitOutput(dir, "rev-parse", "--verify", "-q", "refs/remotes/origin/"+branch); err == nil {
		return resetTo(repoPath, "refs/remotes/origin/"+branch, auth)
	}

	output, err := runGit(gitCommand(auth, "ls-remote", "--symref", repoURL, "HEAD"))
	if err != nil {
		return err
	}

	defaultBranch := remoteDefaultBranch(output)
	if defaultBranch == "" {
		return nil
	}

	_, err = runGit(gitCommand(auth, "-C", repoPath, "checkout", "-q", "--no-overwrite-ignore", "-B", defaultBranch, "refs/remotes/origin/"+defaultBranch))
	return err
}

func resetTo(repoPath, target string, auth *gitAuth) error {
	dir := gitDir(repoPath)

	wanted, err := gitOutput(dir, "rev-parse", "--verify", "-q", target+"^{commit}")
	if err != nil {
		return fmt.Errorf("could not resolve %s in %s: %w", target, repoPath, err)
	}

	if checkedOut, _ := gitOutput(dir, "rev-parse", "--verify", "-q", "HEAD^{commit}"); checkedOut == wanted {
		return nil
	}

	changes, err := exec.Command("git", "-C", repoPath, "status", "--porcelain", "--untracked-files=no").Output()
	if err != nil {
		return fmt.Errorf("could not read the state of %s: %w", repoPath, err)
	}

	if len(changes) > 0 {
		return fmt.Errorf("%s has uncommitted changes to tracked files, which an update would overwrite. Commit them or discard them with `git reset --hard`", repoPath)
	}

	if _, err := runGit(gitCommand(auth, "-C", repoPath, "reset", "--keep", wanted)); err != nil {
		return fmt.Errorf("could not update the working tree of %s without overwriting files in it: %w", repoPath, err)
	}

	return nil
}

func remoteDefaultBranch(lsRemoteOutput string) string {
	for _, line := range strings.Split(lsRemoteOutput, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 3 && fields[0] == "ref:" && fields[2] == "HEAD" {
			return strings.TrimPrefix(fields[1], "refs/heads/")
		}
	}

	return ""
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
			RecordFailure(Repos, label, err)
			return
		}

		logger.Infof("Cloned %s: %s", kind, label)
		recordSuccess(Repos)
		if config.IncludeLFS {
			syncLFS(label, repoPath, repoURL, auth, config)
		}
		return
	}

	logger.Infof("Updating %s: %s", kind, label)
	logger.Debugf("Updating with clone type %s: %s", config.CloneType, repoPath)

	if auth != nil {
		scrubStoredCredentials(repoPath, repoURL)
	}

	if err := updateRepo(label, repoPath, repoURL, config.CloneType, auth, config); err != nil {
		logger.Errorf("Failed to update %s %s: %v", kind, label, err)
		RecordFailure(Repos, label, err)
		return
	}

	logger.Infof("Updated %s: %s", kind, label)
	recordSuccess(Repos)
	if config.IncludeLFS {
		syncLFS(label, repoPath, repoURL, auth, config)
	}
}

func SyncWiki(repoOwner, repoName string, config config.Config) {
	if tokenManager == nil {
		InitTokenManager(config.Tokens)
	}

	repoFullName := fmt.Sprintf("%s/%s", repoOwner, repoName)
	repoWikiURL := platformRepoURL(config, repoFullName, ".wiki.git")
	repoWikiPath := filepath.Join(getBaseDirectoryPath(repoOwner, repoName, config), repoName+".wiki.git")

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
			RecordFailure(Wikis, repoFullName, err)
			return
		}

		if wikiNotFound {
			logger.Warnf("The wiki for repository %s does not exist. Please check your repository settings and make sure that either wiki is disabled if it is not being used or create a wiki page to start with.", repoFullName)
		} else {
			logger.Info("Cloned wiki: ", repoFullName)
			recordSuccess(Wikis)
		}
	} else {
		logger.Info("Updating wiki: ", repoFullName)

		scrubStoredCredentials(repoWikiPath, repoWikiURL)

		if err := updateRepo("wiki "+repoFullName, repoWikiPath, repoWikiURL, "full", platformAuth(config), config); err != nil {
			logger.Errorf("Failed to update wiki %s: %v", repoFullName, err)
			RecordFailure(Wikis, repoFullName, err)
			return
		}

		logger.Info("Updated wiki: ", repoFullName)
		recordSuccess(Wikis)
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
		RecordFailure(Issues, repoFullName, err)
		return
	}

	logger.Infof("Synced %d issues for %s", len(allIssues), repoFullName)
	recordSuccess(Issues)
}
