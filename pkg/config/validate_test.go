package config

import (
	"runtime"
	"strings"
	"testing"
)

func TestValidateGitURL(t *testing.T) {
	tests := []struct {
		name    string
		url     string
		wantErr bool
	}{
		{
			name:    "Valid HTTPS URL",
			url:     "https://github.com/user/repo.git",
			wantErr: false,
		},
		{
			name:    "Valid SSH URL",
			url:     "git@github.com:user/repo.git",
			wantErr: false,
		},
		{
			name:    "Invalid HTTPS URL - No .git suffix",
			url:     "https://github.com/user/repo",
			wantErr: true,
		},
		{
			name:    "Invalid SSH URL - Wrong format",
			url:     "git@github.com/user/repo.git",
			wantErr: true,
		},
		{
			name:    "Invalid Protocol",
			url:     "ftp://github.com/user/repo.git",
			wantErr: true,
		},
		{
			name:    "Invalid URL format",
			url:     "not-a-url",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := validateGitURL(tt.url); (err != nil) != tt.wantErr {
				t.Errorf("validateGitURL() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestValidateConfig(t *testing.T) {
	tests := []struct {
		name    string
		cfg     Config
		wantErr bool
	}{
		{
			name: "Valid Config with Single Token",
			cfg: Config{
				BackupDir:   "test",
				CloneType:   "bare",
				Concurrency: 5,
				Platform:    "github",
				Server: Server{
					Domain:   "test",
					Protocol: "https",
				},
				Username: "test",
				Token:    "test",
			},
			wantErr: false,
		},
		{
			name: "Valid Config with Multiple Tokens",
			cfg: Config{
				BackupDir:   "test",
				CloneType:   "bare",
				Concurrency: 5,
				Platform:    "github",
				Server: Server{
					Domain:   "test",
					Protocol: "https",
				},
				Username: "test",
				Tokens:   []string{"token1", "token2", "token3"},
			},
			wantErr: false,
		},
		{
			name: "Valid Config with Both Token and Tokens",
			cfg: Config{
				BackupDir:   "test",
				CloneType:   "bare",
				Concurrency: 5,
				Platform:    "github",
				Server: Server{
					Domain:   "test",
					Protocol: "https",
				},
				Username: "test",
				Token:    "single_token",
				Tokens:   []string{"token1", "token2"},
			},
			wantErr: false,
		},
		{
			name: "Invalid Config - No Tokens",
			cfg: Config{
				BackupDir:   "test",
				CloneType:   "bare",
				Concurrency: 5,
				Platform:    "github",
				Server: Server{
					Domain:   "test",
					Protocol: "https",
				},
				Username: "test",
			},
			wantErr: true,
		},
		{
			name: "Invalid Concurrency - Zero",
			cfg: Config{
				BackupDir:   "test",
				CloneType:   "bare",
				Concurrency: 0,
				Platform:    "github",
				Server: Server{
					Domain:   "test",
					Protocol: "https",
				},
				Username: "test",
				Tokens:   []string{"token1"},
			},
			wantErr: true,
		},
		{
			name: "Invalid Concurrency - Negative",
			cfg: Config{
				BackupDir:   "test",
				CloneType:   "bare",
				Concurrency: -1,
				Platform:    "github",
				Server: Server{
					Domain:   "test",
					Protocol: "https",
				},
				Username: "test",
				Tokens:   []string{"token1"},
			},
			wantErr: true,
		},
		{
			name: "Valid Concurrency - Custom",
			cfg: Config{
				BackupDir:   "test",
				CloneType:   "bare",
				Concurrency: 10,
				Platform:    "github",
				Server: Server{
					Domain:   "test",
					Protocol: "https",
				},
				Username: "test",
				Tokens:   []string{"token1"},
			},
			wantErr: false,
		},
		{
			name: "Empty BackupDir",
			cfg: Config{
				BackupDir: "",
			},
			wantErr: true,
		},
		{
			name: "Invalid Clone Type",
			cfg: Config{
				BackupDir: "test",
				CloneType: "invalid",
			},
			wantErr: true,
		},
		{
			name: "Invalid Cron Expression",
			cfg: Config{
				BackupDir: "test",
				CloneType: "bare",
				Cron:      "invalid",
			},
			wantErr: true,
		},
		{
			name: "Valid Raw Git URLs Only",
			cfg: Config{
				BackupDir:   "test",
				CloneType:   "bare",
				Concurrency: 5,
				RawGitURLs: []string{
					"https://github.com/user/repo1.git",
					"git@github.com:user/repo2.git",
				},
			},
			wantErr: false,
		},
		{
			name: "Invalid Raw Git URL",
			cfg: Config{
				BackupDir:   "test",
				CloneType:   "bare",
				Concurrency: 5,
				RawGitURLs: []string{
					"https://github.com/user/repo1", // Missing .git
					"git@github.com:user/repo2.git",
				},
			},
			wantErr: true,
		},
		{
			name: "Empty Username with No Raw URLs",
			cfg: Config{
				BackupDir:   "test",
				CloneType:   "bare",
				Concurrency: 5,
				Tokens:      []string{"token1"},
				Platform:    "github",
				Server: Server{
					Domain:   "test",
					Protocol: "https",
				},
			},
			wantErr: true,
		},
		{
			name: "Empty Server Domain with No Raw URLs",
			cfg: Config{
				Username:    "test",
				Tokens:      []string{"token1"},
				BackupDir:   "test",
				CloneType:   "bare",
				Platform:    "github",
				Concurrency: 5,
				Server: Server{
					Protocol: "https",
				},
			},
			wantErr: true,
		},
		{
			name: "Invalid Server Protocol with No Raw URLs",
			cfg: Config{
				Username:    "test",
				Tokens:      []string{"token1"},
				BackupDir:   "test",
				CloneType:   "bare",
				Concurrency: 5,
				Server: Server{
					Domain:   "test",
					Protocol: "ftp",
				},
			},
			wantErr: true,
		},
		{
			name: "Empty Platform",
			cfg: Config{
				Username:    "test",
				Tokens:      []string{"token1"},
				BackupDir:   "test",
				CloneType:   "bare",
				Concurrency: 5,
			},
			wantErr: true,
		},
		{
			name: "Empty Workspace for Bitbucket with No Raw URLs",
			cfg: Config{
				Username:    "test",
				Tokens:      []string{"token1"},
				BackupDir:   "test",
				CloneType:   "bare",
				Concurrency: 5,
				Platform:    "bitbucket",
				Server: Server{
					Domain:   "test",
					Protocol: "https",
				},
				Workspace: "",
			},
			wantErr: true,
		},
		{
			name: "Valid Mixed Config (Platform + Raw URLs)",
			cfg: Config{
				Username:    "test",
				Tokens:      []string{"token1", "token2"},
				BackupDir:   "test",
				CloneType:   "bare",
				Concurrency: 5,
				Server: Server{
					Domain:   "test",
					Protocol: "https",
				},

				RawGitURLs: []string{
					"https://github.com/user/repo1.git",
					"git@github.com:user/repo2.git",
				},
			},
			wantErr: false,
		},
		{
			name: "Bitbucket API token with an email and no username",
			cfg: Config{
				BackupDir:   "test",
				CloneType:   "bare",
				Concurrency: 5,
				Platform:    "bitbucket",
				Workspace:   "acme",
				Server: Server{
					Domain:   "bitbucket.org",
					Protocol: "https",
				},
				Email:  "test@example.com",
				Tokens: []string{"test"},
			},
			wantErr: false,
		},
		{
			name: "An email does not replace the username on other platforms",
			cfg: Config{
				BackupDir:   "test",
				CloneType:   "bare",
				Concurrency: 5,
				Platform:    "github",
				Server: Server{
					Domain:   "github.com",
					Protocol: "https",
				},
				Email:  "test@example.com",
				Tokens: []string{"test"},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := ValidateConfig(tt.cfg); (err != nil) != tt.wantErr {
				t.Errorf("ValidateConfig() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestValidateConfigNeedsAServerForForgejo(t *testing.T) {
	cfg := Config{
		Platform:    "forgejo",
		Username:    "user",
		Tokens:      []string{"token"},
		BackupDir:   "/backups",
		CloneType:   "bare",
		Concurrency: 5,
	}

	for name, urls := range map[string][]string{
		"account only":          nil,
		"account with raw URLs": {"https://example.com/owner/repo.git"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := cfg
			cfg.RawGitURLs = urls
			SetSensibleDefaults(&cfg)
			if err := ValidateConfig(cfg); err == nil || !strings.Contains(err.Error(), "server.domain is required") {
				t.Errorf("without a server: got %v", err)
			}

			cfg.Server.Domain = "codeberg.org"
			if err := ValidateConfig(cfg); err != nil {
				t.Errorf("with a server: got %v", err)
			}
		})
	}
}

func TestValidateConfigAcceptsRawURLsWithoutAForgejoServer(t *testing.T) {
	cfg := Config{
		Platform:    "forgejo",
		Username:    "user",
		BackupDir:   "/backups",
		CloneType:   "bare",
		Concurrency: 5,
		RawGitURLs:  []string{"https://example.com/owner/repo.git"},
	}

	SetSensibleDefaults(&cfg)
	if err := ValidateConfig(cfg); err != nil {
		t.Errorf("raw URLs without a token: got %v", err)
	}
}

func TestValidateConfigRejectsAnUnknownHomeFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the home folder is not read from HOME on windows")
	}

	t.Setenv("HOME", "")

	cfg := Config{
		BackupDir:   expandPath("~/git-backups"),
		CloneType:   "bare",
		Concurrency: 5,
		RawGitURLs:  []string{"https://example.com/owner/repo.git"},
	}

	SetSensibleDefaults(&cfg)
	if err := ValidateConfig(cfg); err == nil || !strings.Contains(err.Error(), "home folder") {
		t.Errorf("without a home folder: got %v", err)
	}
}
