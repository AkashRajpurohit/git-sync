package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/AkashRajpurohit/git-sync/pkg/logger"
	"github.com/spf13/viper"
)

func TestSaveConfigKeepsTheFilePrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes are not enforced on windows")
	}

	logger.InitLogger("fatal")

	path := filepath.Join(t.TempDir(), "nested", "config.yaml")

	cfg := GetInitialConfig()
	cfg.Tokens = []string{"s3cret"}
	if err := SaveConfig(cfg, path); err != nil {
		t.Fatalf("SaveConfig returned an error: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("config file mode: got %o, want 600", mode)
	}
}

func TestSaveConfigKeepsTheEmail(t *testing.T) {
	logger.InitLogger("fatal")

	path := filepath.Join(t.TempDir(), "config.yaml")

	cfg := GetInitialConfig()
	cfg.Platform = "bitbucket"
	cfg.Email = "akash@example.com"
	if err := SaveConfig(cfg, path); err != nil {
		t.Fatalf("SaveConfig returned an error: %v", err)
	}

	loaded, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig returned an error: %v", err)
	}
	if loaded.Email != "akash@example.com" {
		t.Errorf("email after a save and load: got %q", loaded.Email)
	}
}

func TestSaveConfigWritesKeysThatLoadBack(t *testing.T) {
	logger.InitLogger("fatal")

	path := filepath.Join(t.TempDir(), "config.yaml")

	cfg := GetInitialConfig()
	cfg.Notification.Gotify = &GotifyConfig{AppToken: "app-token"}
	cfg.RewriteProtection.RetentionDays = 90
	if err := SaveConfig(cfg, path); err != nil {
		t.Fatalf("SaveConfig returned an error: %v", err)
	}

	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	loaded, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig returned an error: %v", err)
	}

	for _, key := range []string{"retention_days: 90", "only_failures: true", "app_token: app-token"} {
		if !strings.Contains(string(written), key) {
			t.Errorf("the written config is missing %q:\n%s", key, written)
		}
	}

	if !loaded.RewriteProtection.Enabled || loaded.RewriteProtection.RetentionDays != 90 {
		t.Errorf("rewrite_protection after a save and load: got %+v\n%s", loaded.RewriteProtection, written)
	}
	if !loaded.Notification.OnlyFailures {
		t.Errorf("notification.only_failures after a save and load: got false\n%s", written)
	}
}

func TestLoadConfigExpandsTheHomeFolderInBackupDir(t *testing.T) {
	logger.InitLogger("fatal")

	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home folder")
	}

	absolute := filepath.Join(t.TempDir(), "backups")
	tests := map[string]string{
		"~/git-backups": filepath.Join(home, "git-backups"),
		"~":             home,
		"~other/backup": "~other/backup",
		absolute:        absolute,
	}

	for written, want := range tests {
		viper.Reset()
		path := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(path, []byte("backup_dir: '"+written+"'\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		loaded, err := LoadConfig(path)
		if err != nil {
			t.Fatalf("LoadConfig returned an error: %v", err)
		}
		if loaded.BackupDir != want {
			t.Errorf("backup_dir %q: got %q, want %q", written, loaded.BackupDir, want)
		}
	}
}
