package sync

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AkashRajpurohit/git-sync/pkg/config"
)

type upstream struct {
	t   *testing.T
	dir string
}

func newUpstream(t *testing.T) *upstream {
	t.Helper()
	requireGit(t)

	stats = newStats()
	t.Cleanup(func() { stats = newStats() })

	u := &upstream{t: t, dir: filepath.Join(t.TempDir(), "upstream")}
	git(t, filepath.Dir(u.dir), "init", "-q", "-b", "main", u.dir)
	u.commit("first")

	return u
}

func (u *upstream) commit(content string) string {
	u.t.Helper()

	if err := os.WriteFile(filepath.Join(u.dir, "file.txt"), []byte(content+"\n"), 0o644); err != nil {
		u.t.Fatal(err)
	}
	git(u.t, u.dir, "add", "file.txt")
	git(u.t, u.dir, "commit", "-q", "-m", content)

	return git(u.t, u.dir, "rev-parse", "HEAD")
}

func (u *upstream) rewrite(content string) string {
	u.t.Helper()

	if err := os.WriteFile(filepath.Join(u.dir, "file.txt"), []byte(content+"\n"), 0o644); err != nil {
		u.t.Fatal(err)
	}
	git(u.t, u.dir, "add", "file.txt")
	git(u.t, u.dir, "commit", "-q", "--amend", "-m", content)

	return git(u.t, u.dir, "rev-parse", "HEAD")
}

type backup struct {
	t      *testing.T
	remote string
	path   string
	cfg    config.Config
}

func newBackup(t *testing.T, u *upstream, cloneType string, protection config.RewriteProtectionConfig) *backup {
	t.Helper()

	return &backup{
		t:      t,
		remote: u.dir,
		path:   filepath.Join(t.TempDir(), "backup.git"),
		cfg:    config.Config{CloneType: cloneType, RewriteProtection: protection},
	}
}

func (b *backup) sync() {
	b.t.Helper()

	cloneOrUpdate("repo", "acme/alpha", b.path, b.remote, nil, b.cfg)

	if len(stats.sections[Repos].Failed) > 0 {
		b.t.Fatalf("the sync failed: %v", stats.sections[Repos].Failed)
	}
}

func (b *backup) syncExpectingFailure() string {
	b.t.Helper()

	cloneOrUpdate("repo", "acme/alpha", b.path, b.remote, nil, b.cfg)

	if len(stats.sections[Repos].Failed) != 1 {
		b.t.Fatalf("failed repositories: got %v, want exactly one", stats.sections[Repos].Failed)
	}

	failure := stats.sections[Repos].Failed[0]
	stats = newStats()

	return failure
}

func (b *backup) git(args ...string) string {
	b.t.Helper()
	return git(b.t, b.path, args...)
}

func (b *backup) rescued() map[string]string {
	b.t.Helper()

	found := map[string]string{}
	for _, line := range strings.Split(b.git("for-each-ref", "--format=%(refname) %(objectname)", rescueNamespace), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}

		name := strings.SplitN(strings.TrimPrefix(fields[0], rescueNamespace+"/"), "/", 2)[1]
		found[name] = fields[1]
	}

	return found
}

func (b *backup) rescuedObjects() []string {
	b.t.Helper()

	return strings.Fields(b.git("for-each-ref", "--format=%(objectname)", rescueNamespace))
}

func (b *backup) has(object string) bool {
	return exists(b.path, object)
}

func exists(repoPath, object string) bool {
	_, err := gitOutput(gitDir(repoPath), "cat-file", "-e", object)
	return err == nil
}

func assertRescued(t *testing.T, got map[string]string, want map[string]string) {
	t.Helper()

	if len(got) != len(want) {
		t.Errorf("rescued refs: got %v, want %v", got, want)
		return
	}
	for name, object := range want {
		if got[name] != object {
			t.Errorf("rescued %s: got %q, want %q (all: %v)", name, got[name], object, got)
		}
	}
}

var protectionOn = config.RewriteProtectionConfig{Enabled: true}

func TestBareBackupKeepsAForcePushedBranch(t *testing.T) {
	for _, cloneType := range []string{"bare", "mirror"} {
		t.Run(cloneType, func(t *testing.T) {
			u := newUpstream(t)
			old := u.commit("second")

			b := newBackup(t, u, cloneType, protectionOn)
			b.sync()

			rewritten := u.rewrite("second, rewritten")
			b.sync()

			if got := b.git("rev-parse", "refs/heads/main"); got != rewritten {
				t.Errorf("main after the sync: got %s, want the rewritten %s", got, rewritten)
			}
			assertRescued(t, b.rescued(), map[string]string{"heads/main": old})

			if stats.refsPreserved != 1 {
				t.Errorf("preserved refs counted: got %d, want 1", stats.refsPreserved)
			}
		})
	}
}

func TestBareBackupKeepsADeletedBranchUnlessItWasMerged(t *testing.T) {
	u := newUpstream(t)

	git(t, u.dir, "checkout", "-q", "-b", "merged")
	u.commit("merged work")
	git(t, u.dir, "checkout", "-q", "main")
	git(t, u.dir, "merge", "-q", "--ff-only", "merged")

	git(t, u.dir, "checkout", "-q", "-b", "abandoned")
	abandoned := u.commit("abandoned work")
	git(t, u.dir, "checkout", "-q", "main")

	b := newBackup(t, u, "bare", protectionOn)
	b.sync()

	git(t, u.dir, "branch", "-q", "-D", "merged", "abandoned")
	b.sync()

	if branches := b.git("for-each-ref", "--format=%(refname)", "refs/heads"); branches != "refs/heads/main" {
		t.Errorf("branches after the sync: got %q, want only main", branches)
	}
	assertRescued(t, b.rescued(), map[string]string{"heads/abandoned": abandoned})
}

func TestBareBackupKeepsMovedAndDeletedTags(t *testing.T) {
	u := newUpstream(t)
	first := git(t, u.dir, "rev-parse", "HEAD")

	git(t, u.dir, "checkout", "-q", "-b", "side")
	side := u.commit("side work")
	git(t, u.dir, "tag", "moved")
	git(t, u.dir, "tag", "-a", "-m", "release notes", "annotated", first)
	annotated := git(t, u.dir, "rev-parse", "refs/tags/annotated")
	git(t, u.dir, "checkout", "-q", "main")
	git(t, u.dir, "branch", "-q", "-D", "side")

	b := newBackup(t, u, "bare", protectionOn)
	b.sync()

	git(t, u.dir, "tag", "-f", "moved", first)
	git(t, u.dir, "tag", "-d", "annotated")
	b.sync()

	assertRescued(t, b.rescued(), map[string]string{"tags/moved": side, "tags/annotated": annotated})
}

func TestBareBackupLeavesOrdinaryUpdatesAlone(t *testing.T) {
	u := newUpstream(t)
	b := newBackup(t, u, "bare", protectionOn)
	b.sync()

	latest := u.commit("second")
	git(t, u.dir, "branch", "feature")
	b.sync()

	if got := b.git("rev-parse", "refs/heads/main"); got != latest {
		t.Errorf("main after the sync: got %s, want %s", got, latest)
	}
	assertRescued(t, b.rescued(), map[string]string{})
}

func TestRescuedRefsSurviveLaterSyncs(t *testing.T) {
	u := newUpstream(t)
	old := u.commit("second")

	b := newBackup(t, u, "bare", protectionOn)
	b.sync()

	u.rewrite("second, rewritten")
	b.sync()
	u.commit("third")
	b.sync()
	b.git("gc", "-q", "--prune=now")

	assertRescued(t, b.rescued(), map[string]string{"heads/main": old})
	if !b.has(old) {
		t.Error("the rescued commit is gone from the backup")
	}
}

func TestRescuedRefsExpireAfterTheRetentionPeriod(t *testing.T) {
	u := newUpstream(t)
	first := git(t, u.dir, "rev-parse", "HEAD")

	b := newBackup(t, u, "bare", config.RewriteProtectionConfig{Enabled: true, RetentionDays: 30})
	b.sync()

	stale := time.Now().UTC().AddDate(0, 0, -31).Format(rescueStampLayout)
	fresh := time.Now().UTC().AddDate(0, 0, -29).Format(rescueStampLayout)
	b.git("update-ref", rescueNamespace+"/"+stale+"/heads/stale", first)
	b.git("update-ref", rescueNamespace+"/"+fresh+"/heads/fresh", first)

	b.sync()

	assertRescued(t, b.rescued(), map[string]string{"heads/fresh": first})
}

func TestRescuedRefsAreKeptForeverByDefault(t *testing.T) {
	u := newUpstream(t)
	first := git(t, u.dir, "rev-parse", "HEAD")

	b := newBackup(t, u, "bare", protectionOn)
	b.sync()

	b.git("update-ref", rescueNamespace+"/20200101T000000Z/heads/ancient", first)
	b.sync()

	assertRescued(t, b.rescued(), map[string]string{"heads/ancient": first})
}

func TestBareBackupWithoutProtectionMirrorsTheRewrite(t *testing.T) {
	u := newUpstream(t)
	u.commit("second")

	b := newBackup(t, u, "bare", config.RewriteProtectionConfig{})
	b.sync()

	rewritten := u.rewrite("second, rewritten")
	b.sync()

	if got := b.git("rev-parse", "refs/heads/main"); got != rewritten {
		t.Errorf("main after the sync: got %s, want %s", got, rewritten)
	}
	if refs := b.git("for-each-ref", "--format=%(refname)", "refs/git-sync"); refs != "" {
		t.Errorf("refs were kept although protection is off: %q", refs)
	}
}

func TestRescuedRefsSurviveTurningProtectionOff(t *testing.T) {
	u := newUpstream(t)
	old := u.commit("second")

	b := newBackup(t, u, "bare", protectionOn)
	b.sync()
	u.rewrite("second, rewritten")
	b.sync()

	b.cfg.RewriteProtection.Enabled = false
	u.commit("third")
	b.sync()

	assertRescued(t, b.rescued(), map[string]string{"heads/main": old})
}

func TestAnInterruptedUpdateIsRescuedByTheNextSync(t *testing.T) {
	u := newUpstream(t)
	old := u.commit("second")

	b := newBackup(t, u, "bare", protectionOn)
	b.sync()

	if _, err := writePendingSnapshot(b.path, bareNamespaces); err != nil {
		t.Fatal(err)
	}
	rewritten := u.rewrite("second, rewritten")
	b.git("-c", "gc.auto=0", "fetch", "-q", "--prune", u.dir, "+*:*", rescueExclusion)

	if got := b.git("rev-parse", "refs/heads/main"); got != rewritten {
		t.Fatalf("the simulated interrupted fetch did not rewrite main: %s", got)
	}

	u.rewrite("second, rewritten again")
	b.sync()

	rescued := strings.Join(b.rescuedObjects(), " ")
	for name, object := range map[string]string{"before the interrupted update": old, "fetched by the interrupted update": rewritten} {
		if !strings.Contains(rescued, object) {
			t.Errorf("the commit %s (%s) was not kept: %s", name, object, rescued)
		}
	}
	if _, err := os.Stat(filepath.Join(b.path, pendingRefsFile)); !os.IsNotExist(err) {
		t.Errorf("the pending snapshot was not cleared after the rescue: %v", err)
	}
}

func TestAStalePendingSnapshotDoesNotFailTheSync(t *testing.T) {
	u := newUpstream(t)
	b := newBackup(t, u, "bare", protectionOn)
	b.sync()

	stale := "refs/heads/long-gone\x000123456789012345678901234567890123456789\n"
	if err := os.WriteFile(filepath.Join(b.path, pendingRefsFile), []byte(stale), 0o600); err != nil {
		t.Fatal(err)
	}

	b.sync()

	assertRescued(t, b.rescued(), map[string]string{})
}

func TestUpdateRefusesADirectoryThatIsNotARepository(t *testing.T) {
	requireGit(t)
	stats = newStats()
	t.Cleanup(func() { stats = newStats() })

	u := newUpstream(t)

	enclosing := t.TempDir()
	git(t, enclosing, "init", "-q", "-b", "main", enclosing)
	if err := os.WriteFile(filepath.Join(enclosing, "mine.txt"), []byte("my work\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, enclosing, "add", "mine.txt")
	git(t, enclosing, "commit", "-q", "-m", "my work")
	mine := git(t, enclosing, "rev-parse", "HEAD")

	for _, cloneType := range []string{"bare", "mirror", "full", "shallow"} {
		b := newBackup(t, u, cloneType, protectionOn)
		b.path = filepath.Join(enclosing, "backups", cloneType+".git")
		if err := os.MkdirAll(b.path, 0o755); err != nil {
			t.Fatal(err)
		}

		if failure := b.syncExpectingFailure(); !strings.Contains(failure, "is not a git repository") {
			t.Errorf("%s: unexpected failure %q", cloneType, failure)
		}
	}

	if got := git(t, enclosing, "rev-parse", "HEAD"); got != mine {
		t.Errorf("the enclosing repository moved to %s", got)
	}
	if refs := git(t, enclosing, "for-each-ref", "--format=%(refname)"); refs != "refs/heads/main" {
		t.Errorf("the enclosing repository gained refs: %q", refs)
	}
}

func TestFullBackupNeverOverwritesUncommittedChanges(t *testing.T) {
	for _, cloneType := range []string{"full", "shallow"} {
		t.Run(cloneType, func(t *testing.T) {
			u := newUpstream(t)
			b := newBackup(t, u, cloneType, protectionOn)
			if cloneType == "shallow" {
				b.remote = "file://" + u.dir
			}
			b.sync()

			edited := filepath.Join(b.path, "file.txt")
			if err := os.WriteFile(edited, []byte("edited in the backup\n"), 0o644); err != nil {
				t.Fatal(err)
			}

			b.sync()

			u.commit("second")
			if failure := b.syncExpectingFailure(); !strings.Contains(failure, "uncommitted changes") {
				t.Errorf("unexpected failure %q", failure)
			}

			if content, _ := os.ReadFile(edited); string(content) != "edited in the backup\n" {
				t.Errorf("the edited file was overwritten: %q", content)
			}
		})
	}
}

func TestAnUnreadablePendingSnapshotStopsTheUpdate(t *testing.T) {
	u := newUpstream(t)
	u.commit("second")

	b := newBackup(t, u, "bare", protectionOn)
	b.sync()
	before := b.git("rev-parse", "refs/heads/main")

	if err := os.Mkdir(filepath.Join(b.path, pendingRefsFile), 0o755); err != nil {
		t.Fatal(err)
	}

	u.rewrite("second, rewritten")
	if failure := b.syncExpectingFailure(); !strings.Contains(failure, "recorded before the last update") {
		t.Errorf("unexpected failure %q", failure)
	}
	if got := b.git("rev-parse", "refs/heads/main"); got != before {
		t.Errorf("main was updated although the earlier snapshot could not be read: %s", got)
	}
}

func TestFullBackupNeverOverwritesUntrackedFiles(t *testing.T) {
	u := newUpstream(t)
	b := newBackup(t, u, "full", protectionOn)
	b.sync()

	mine := filepath.Join(b.path, "notes.txt")
	if err := os.WriteFile(mine, []byte("my notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(u.dir, "notes.txt"), []byte("upstream notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, u.dir, "add", "notes.txt")
	git(t, u.dir, "commit", "-q", "-m", "add notes")

	if failure := b.syncExpectingFailure(); !strings.Contains(failure, "without overwriting files") {
		t.Errorf("unexpected failure %q", failure)
	}
	if content, _ := os.ReadFile(mine); string(content) != "my notes\n" {
		t.Errorf("the untracked file was overwritten: %q", content)
	}
}

func TestFullBackupStaysOnABranchThatSharesItsNameWithATag(t *testing.T) {
	u := newUpstream(t)
	git(t, u.dir, "checkout", "-q", "-b", "release")
	u.commit("release work")
	git(t, u.dir, "checkout", "-q", "main")

	b := newBackup(t, u, "full", protectionOn)
	b.sync()
	b.git("checkout", "-q", "-b", "release", "refs/remotes/origin/release")
	b.git("tag", "release", "refs/remotes/origin/main")

	git(t, u.dir, "checkout", "-q", "release")
	latest := u.commit("more release work")
	git(t, u.dir, "checkout", "-q", "main")
	git(t, u.dir, "tag", "release", "main")
	b.sync()

	if got := b.git("rev-parse", "HEAD"); got != latest {
		t.Errorf("checked out commit: got %s, want %s", got, latest)
	}
	if head := b.git("symbolic-ref", "HEAD"); head != "refs/heads/release" {
		t.Errorf("checked out branch: got %q, want refs/heads/release", head)
	}
}

func TestFullBackupRefreshesEveryBranchAndSurvivesAForcePush(t *testing.T) {
	u := newUpstream(t)
	git(t, u.dir, "checkout", "-q", "-b", "feature")
	u.commit("feature work")
	git(t, u.dir, "checkout", "-q", "main")
	old := u.commit("second")

	b := newBackup(t, u, "full", protectionOn)
	b.sync()

	git(t, u.dir, "checkout", "-q", "feature")
	feature := u.commit("more feature work")
	git(t, u.dir, "checkout", "-q", "main")
	rewritten := u.rewrite("second, rewritten")

	b.sync()
	b.sync()

	if got := b.git("rev-parse", "HEAD"); got != rewritten {
		t.Errorf("checked out commit: got %s, want the rewritten %s", got, rewritten)
	}
	if content, _ := os.ReadFile(filepath.Join(b.path, "file.txt")); string(content) != "second, rewritten\n" {
		t.Errorf("working tree content: got %q", content)
	}
	if got := b.git("rev-parse", "refs/remotes/origin/feature"); got != feature {
		t.Errorf("origin/feature: got %s, want %s", got, feature)
	}
	if status := b.git("status", "--porcelain"); status != "" {
		t.Errorf("the working tree is not clean: %q", status)
	}

	rescued := b.rescued()
	if rescued["heads/main"] != old && rescued["remotes/origin/main"] != old {
		t.Errorf("the force-pushed commit %s was not kept: %v", old, rescued)
	}
}

func TestFullBackupFollowsARenamedDefaultBranch(t *testing.T) {
	u := newUpstream(t)
	b := newBackup(t, u, "full", protectionOn)
	b.sync()

	git(t, u.dir, "branch", "-q", "-m", "main", "trunk")
	latest := u.commit("on trunk")
	b.sync()

	if got := b.git("rev-parse", "HEAD"); got != latest {
		t.Errorf("checked out commit: got %s, want %s", got, latest)
	}
	if branch := b.git("symbolic-ref", "--short", "HEAD"); branch != "trunk" {
		t.Errorf("checked out branch: got %q, want trunk", branch)
	}
}

func TestShallowBackupStaysShallowAndSurvivesAForcePush(t *testing.T) {
	u := newUpstream(t)
	u.commit("second")

	b := newBackup(t, u, "shallow", protectionOn)
	b.remote = "file://" + u.dir
	b.sync()

	u.commit("third")
	rewritten := u.rewrite("third, rewritten")
	b.sync()

	if got := b.git("rev-parse", "HEAD"); got != rewritten {
		t.Errorf("checked out commit: got %s, want %s", got, rewritten)
	}
	if count := b.git("rev-list", "--count", "HEAD"); count != "1" {
		t.Errorf("commits in the shallow backup: got %s, want 1", count)
	}
	assertRescued(t, b.rescued(), map[string]string{})
}

func TestObjectExistsTellsMissingFromUnreadable(t *testing.T) {
	u := newUpstream(t)
	head := git(t, u.dir, "rev-parse", "HEAD")
	dir := gitDir(u.dir)

	if present, err := objectExists(dir, head); !present || err != nil {
		t.Errorf("an existing commit: got present=%v err=%v", present, err)
	}
	if present, err := objectExists(dir, "0123456789012345678901234567890123456789"); present || err != nil {
		t.Errorf("a missing commit: got present=%v err=%v", present, err)
	}
	if _, err := objectExists(filepath.Join(t.TempDir(), "nowhere"), head); err == nil {
		t.Error("a repository that cannot be read was reported as merely missing the commit")
	}
}

func TestVersionAtLeast(t *testing.T) {
	cases := []struct {
		output string
		want   bool
	}{
		{"git version 2.43.0", true},
		{"git version 2.29.0", true},
		{"git version 2.28.1", false},
		{"git version 3.0.0", true},
		{"git version 2.45.1.windows.1", true},
		{"git version 1.8.3.1", false},
		{"not git", false},
	}

	for _, tc := range cases {
		if got := versionAtLeast(tc.output, 2, 29); got != tc.want {
			t.Errorf("versionAtLeast(%q): got %v, want %v", tc.output, got, tc.want)
		}
	}
}
