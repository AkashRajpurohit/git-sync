package sync

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func newLFSUpstream(t *testing.T) *upstream {
	t.Helper()

	u := newUpstream(t)
	if exec.Command("git", "lfs", "version").Run() != nil {
		t.Skip("git-lfs is not installed")
	}

	t.Setenv("GIT_LFS_SKIP_SMUDGE", "")
	if err := EnableLFS(); err != nil {
		t.Fatal(err)
	}

	git(t, u.dir, "lfs", "install", "--local")
	git(t, u.dir, "lfs", "track", "*.bin")
	git(t, u.dir, "add", ".gitattributes")
	u.commitBinary("one")
	u.commitBinary("two")

	return u
}

func (u *upstream) commitBinary(content string) {
	u.t.Helper()

	if err := os.WriteFile(filepath.Join(u.dir, "data.bin"), []byte(content), 0o644); err != nil {
		u.t.Fatal(err)
	}
	git(u.t, u.dir, "add", "data.bin")
	git(u.t, u.dir, "commit", "-q", "-m", content)
}

func newLFSBackup(t *testing.T, u *upstream, cloneType string) *backup {
	t.Helper()

	b := newBackup(t, u, cloneType, protectionOn)
	b.remote = "file://" + u.dir
	b.cfg.IncludeLFS = true

	return b
}

func (b *backup) lfsObjects() int {
	b.t.Helper()

	count := 0
	filepath.WalkDir(filepath.Join(gitDir(b.path), "lfs", "objects"), func(path string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			count++
		}
		return nil
	})

	return count
}

func (b *backup) assertLFSSynced(objects int) {
	b.t.Helper()

	b.sync()
	if failed := stats.sections[LFS].Failed; len(failed) > 0 {
		b.t.Fatalf("the LFS sync failed: %v", failed)
	}
	if got := b.lfsObjects(); got != objects {
		b.t.Errorf("LFS objects in the backup: got %d, want %d", got, objects)
	}
}

func TestBareBackupKeepsEveryLFSObject(t *testing.T) {
	for _, cloneType := range []string{"bare", "mirror"} {
		t.Run(cloneType, func(t *testing.T) {
			u := newLFSUpstream(t)
			b := newLFSBackup(t, u, cloneType)
			b.assertLFSSynced(2)

			u.commitBinary("three")
			b.assertLFSSynced(3)
		})
	}
}

func TestWorkingTreeBackupChecksOutLFSFiles(t *testing.T) {
	for cloneType, objects := range map[string][2]int{"full": {2, 3}, "shallow": {1, 2}} {
		t.Run(cloneType, func(t *testing.T) {
			u := newLFSUpstream(t)
			b := newLFSBackup(t, u, cloneType)
			b.assertLFSSynced(objects[0])

			u.commitBinary("three")
			b.assertLFSSynced(objects[1])

			if content, _ := os.ReadFile(filepath.Join(b.path, "data.bin")); string(content) != "three" {
				t.Errorf("checked out file: got %q, want the real content", content)
			}
			if status := b.git("status", "--porcelain"); status != "" {
				t.Errorf("the working tree is not clean: %q", status)
			}
		})
	}
}

func TestShallowBackupIgnoresTheRepositorysLFSFetchFilters(t *testing.T) {
	u := newLFSUpstream(t)
	if err := os.WriteFile(filepath.Join(u.dir, ".lfsconfig"), []byte("[lfs]\n\tfetchexclude = *.bin\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, u.dir, "add", ".lfsconfig")
	u.commitBinary("three")

	newLFSBackup(t, u, "shallow").assertLFSSynced(1)
}

func TestTurningLFSOffStopsDownloads(t *testing.T) {
	for _, cloneType := range []string{"full", "shallow"} {
		t.Run(cloneType, func(t *testing.T) {
			u := newLFSUpstream(t)
			b := newLFSBackup(t, u, cloneType)
			b.assertLFSSynced(map[string]int{"full": 2, "shallow": 1}[cloneType])
			before := b.lfsObjects()

			t.Setenv("GIT_LFS_SKIP_SMUDGE", "0")
			b.cfg.IncludeLFS = false
			u.commitBinary("three")
			if err := os.RemoveAll(filepath.Join(u.dir, ".git", "lfs", "objects")); err != nil {
				t.Fatal(err)
			}
			b.assertLFSSynced(before)
		})
	}
}

func TestAMissingLFSObjectFailsOnlyTheLFSSync(t *testing.T) {
	u := newLFSUpstream(t)
	if err := os.RemoveAll(filepath.Join(u.dir, ".git", "lfs", "objects")); err != nil {
		t.Fatal(err)
	}

	for _, cloneType := range []string{"bare", "full"} {
		stats = newStats()
		newLFSBackup(t, u, cloneType).sync()

		if failed := stats.sections[LFS].Failed; len(failed) != 1 || !strings.Contains(failed[0], "failed to fetch some objects") {
			t.Errorf("%s: LFS failures: got %v", cloneType, failed)
		}
	}
}

func TestLFSObjectsAreLeftOutByDefault(t *testing.T) {
	u := newLFSUpstream(t)
	b := newLFSBackup(t, u, "bare")
	b.cfg.IncludeLFS = false

	b.assertLFSSynced(0)
}
