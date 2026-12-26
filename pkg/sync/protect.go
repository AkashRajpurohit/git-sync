package sync

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AkashRajpurohit/git-sync/pkg/logger"
)

const (
	rescueNamespace   = "refs/git-sync/rescued"
	rescueExclusion   = "^refs/git-sync/*"
	rescueStampLayout = "20060102T150405Z"
	pendingRefsFile   = "git-sync-pending-refs"
)

var (
	bareNamespaces     = []string{"refs/heads", "refs/tags"}
	worktreeNamespaces = []string{"refs/heads", "refs/tags", "refs/remotes/origin"}

	gitVersionPattern = regexp.MustCompile(`(\d+)\.(\d+)`)
	negativeRefspecs  struct {
		once      sync.Once
		supported bool
		version   string
	}
	oldGitWarning sync.Once
)

type refSnapshot map[string]string

func inspectCommand(dir string, args ...string) *exec.Cmd {
	command := exec.Command("git", append([]string{"--git-dir", dir}, args...)...)
	command.Env = append(os.Environ(), "GIT_NO_REPLACE_OBJECTS=1")
	return command
}

func gitOutput(dir string, args ...string) (string, error) {
	output, err := inspectCommand(dir, args...).Output()
	return strings.TrimSpace(string(output)), err
}

func objectExists(dir, object string) (bool, error) {
	err := inspectCommand(dir, "cat-file", "-e", object).Run()
	if err == nil {
		return true, nil
	}

	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, nil
	}

	return false, fmt.Errorf("could not check whether %s still exists in %s: %w", object, dir, err)
}

func supportsNegativeRefspecs() bool {
	negativeRefspecs.once.Do(func() {
		output, err := exec.Command("git", "version").Output()
		if err != nil {
			return
		}

		negativeRefspecs.version = strings.TrimSpace(string(output))
		negativeRefspecs.supported = versionAtLeast(negativeRefspecs.version, 2, 29)
	})

	return negativeRefspecs.supported
}

func warnAboutOldGit() {
	oldGitWarning.Do(func() {
		logger.Warnf("rewrite_protection needs git 2.29 or newer for bare and mirror backups, found %q. Upstream force-pushes and deletions will be mirrored as before.", negativeRefspecs.version)
	})
}

func isRepository(dir string) bool {
	return inspectCommand(dir, "rev-parse", "--git-dir").Run() == nil
}

func versionAtLeast(versionOutput string, major, minor int) bool {
	match := gitVersionPattern.FindStringSubmatch(versionOutput)
	if match == nil {
		return false
	}

	gotMajor, _ := strconv.Atoi(match[1])
	gotMinor, _ := strconv.Atoi(match[2])

	return gotMajor > major || (gotMajor == major && gotMinor >= minor)
}

func snapshotRefs(dir string, namespaces []string) (refSnapshot, error) {
	args := append([]string{"for-each-ref", "--format=%(refname)%00%(objectname)%00%(symref)"}, namespaces...)
	output, err := gitOutput(dir, args...)
	if err != nil {
		return nil, fmt.Errorf("could not list the refs of %s: %w", dir, err)
	}

	snapshot := refSnapshot{}
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Split(line, "\x00")
		if len(fields) != 3 || fields[2] != "" {
			continue
		}
		snapshot[fields[0]] = fields[1]
	}

	return snapshot, nil
}

func pendingSnapshotPath(dir string) string {
	return filepath.Join(dir, pendingRefsFile)
}

func readPendingSnapshot(dir string) (refSnapshot, error) {
	stored, err := os.ReadFile(pendingSnapshotPath(dir))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the refs recorded before the last update of %s: %w", dir, err)
	}

	snapshot := refSnapshot{}
	for _, line := range strings.Split(string(stored), "\n") {
		if fields := strings.Split(line, "\x00"); len(fields) == 2 {
			snapshot[fields[0]] = fields[1]
		}
	}

	return snapshot, nil
}

func writePendingSnapshot(dir string, namespaces []string) (refSnapshot, error) {
	snapshot, err := snapshotRefs(dir, namespaces)
	if err != nil {
		return nil, err
	}

	var lines strings.Builder
	for ref, object := range snapshot {
		lines.WriteString(ref + "\x00" + object + "\n")
	}

	path := pendingSnapshotPath(dir)
	temporary := path + ".tmp"
	if err := os.WriteFile(temporary, []byte(lines.String()), 0o600); err != nil {
		return nil, fmt.Errorf("could not record the refs of %s before updating it: %w", dir, err)
	}
	if err := os.Rename(temporary, path); err != nil {
		return nil, fmt.Errorf("could not record the refs of %s before updating it: %w", dir, err)
	}

	return snapshot, nil
}

func forgetPendingSnapshot(dir string) error {
	if err := os.Remove(pendingSnapshotPath(dir)); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("could not clear the refs recorded before the update of %s: %w", dir, err)
	}

	return nil
}

func freeRescueRef(dir, stamp, name, object string) string {
	for attempt := 1; ; attempt++ {
		ref := fmt.Sprintf("%s/%s/%s", rescueNamespace, stamp, name)
		if attempt > 1 {
			ref = fmt.Sprintf("%s/%s-%d/%s", rescueNamespace, stamp, attempt, name)
		}

		existing, err := gitOutput(dir, "rev-parse", "--verify", "-q", ref)
		if err != nil || existing == object {
			return ref
		}
	}
}

func rescueLostRefs(dir, label string, before refSnapshot, namespaces []string, stamp string) (int, error) {
	after, err := snapshotRefs(dir, namespaces)
	if err != nil {
		return 0, err
	}

	current := map[string]bool{}
	for _, object := range after {
		current[object] = true
	}

	var failures []error
	rescued := 0
	for ref, old := range before {
		if after[ref] == old || current[old] {
			continue
		}

		present, err := objectExists(dir, old)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if !present {
			continue
		}

		if stillReachable(dir, old, after[ref], namespaces) {
			continue
		}

		rescueRef := freeRescueRef(dir, stamp, strings.TrimPrefix(ref, "refs/"), old)
		if _, err := gitOutput(dir, "update-ref", rescueRef, old); err != nil {
			failures = append(failures, fmt.Errorf("could not preserve %s at %s: %w", ref, old, err))
			continue
		}

		what := "rewrote"
		if _, exists := after[ref]; !exists {
			what = "deleted"
		}
		logger.Warnf("Upstream %s %s in %s. Its previous state %s is kept at %s", what, ref, label, old, rescueRef)
		rescued++
	}

	return rescued, errors.Join(failures...)
}

func stillReachable(dir, old, replacement string, namespaces []string) bool {
	objectType, err := gitOutput(dir, "cat-file", "-t", old)
	if err != nil || objectType != "commit" {
		return false
	}

	if replacement != "" && inspectCommand(dir, "merge-base", "--is-ancestor", old, replacement).Run() == nil {
		return true
	}

	args := append([]string{"for-each-ref", "--count=1", "--format=%(refname)", "--contains", old}, namespaces...)
	containing, err := gitOutput(dir, args...)

	return err == nil && containing != ""
}

func expireRescuedRefs(dir string, retentionDays int, now time.Time) {
	if retentionDays <= 0 {
		return
	}

	output, err := gitOutput(dir, "for-each-ref", "--format=%(refname)", rescueNamespace)
	if err != nil {
		return
	}

	cutoff := now.AddDate(0, 0, -retentionDays)
	for _, ref := range strings.Split(output, "\n") {
		parts := strings.SplitN(strings.TrimPrefix(ref, rescueNamespace+"/"), "/", 2)
		rescuedAt, err := time.Parse(rescueStampLayout, strings.SplitN(parts[0], "-", 2)[0])
		if err != nil || !rescuedAt.Before(cutoff) {
			continue
		}

		if _, err := gitOutput(dir, "update-ref", "-d", ref); err != nil {
			logger.Warnf("Could not expire %s in %s: %v", ref, dir, err)
		}
	}
}
