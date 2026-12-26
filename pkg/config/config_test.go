package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/AkashRajpurohit/git-sync/pkg/logger"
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
