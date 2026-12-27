package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/AkashRajpurohit/git-sync/pkg/logger"
	"github.com/spf13/viper"
)

type Server struct {
	Domain   string `mapstructure:"domain"`
	Protocol string `mapstructure:"protocol"`
}

type RetryConfig struct {
	Count int `mapstructure:"count"`
	Delay int `mapstructure:"delay"` // in seconds
}

type NotificationConfig struct {
	Enabled      bool          `mapstructure:"enabled"`
	OnlyFailures bool          `mapstructure:"only_failures" yaml:"only_failures"`
	Ntfy         *NtfyConfig   `mapstructure:"ntfy"`
	Gotify       *GotifyConfig `mapstructure:"gotify"`
}

type NtfyConfig struct {
	Topic    string   `mapstructure:"topic"`
	Server   string   `mapstructure:"server"`   // Optional, defaults to ntfy.sh
	Priority int      `mapstructure:"priority"` // Optional, 1-5 (min-max), defaults to 3
	Username string   `mapstructure:"username"` // Optional, for authentication
	Password string   `mapstructure:"password"` // Optional, for authentication
	Tags     []string `mapstructure:"tags"`     // Optional, git-sync tag is always included
}

type GotifyConfig struct {
	URL      string `mapstructure:"url"`
	AppToken string `mapstructure:"app_token" yaml:"app_token"`
	Priority int    `mapstructure:"priority"`
}

type RewriteProtectionConfig struct {
	Enabled       bool `mapstructure:"enabled"`
	RetentionDays int  `mapstructure:"retention_days" yaml:"retention_days"`
}

type TelemetryConfig struct {
	Enabled bool `mapstructure:"enabled"`
}

type Config struct {
	Username             string             `mapstructure:"username"`
	Email                string             `mapstructure:"email"`
	Token                string             `mapstructure:"token"`  // Deprecated: Use Tokens instead
	Tokens               []string           `mapstructure:"tokens"` // New field for multiple tokens
	Platform             string             `mapstructure:"platform"`
	Server               Server             `mapstructure:"server"`
	IncludeRepos         []string           `mapstructure:"include_repos"`
	ExcludeRepos         []string           `mapstructure:"exclude_repos"`
	IncludeOrgs          []string           `mapstructure:"include_orgs"`
	ExcludeOrgs          []string           `mapstructure:"exclude_orgs"`
	IncludeForks         bool               `mapstructure:"include_forks"`
	IncludeWiki          bool               `mapstructure:"include_wiki"`
	IncludeIssues        bool               `mapstructure:"include_issues"`
	IncludeLFS           bool               `mapstructure:"include_lfs"`
	IncludePullRequests  bool               `mapstructure:"include_pull_requests"`
	IncludeReleases      bool               `mapstructure:"include_releases"`
	IncludeReleaseAssets bool               `mapstructure:"include_release_assets"`
	BackupDir            string             `mapstructure:"backup_dir"`
	Workspace            string             `mapstructure:"workspace"`
	Cron                 string             `mapstructure:"cron"`
	CloneType            string             `mapstructure:"clone_type"`
	RawGitURLs           []string           `mapstructure:"raw_git_urls"`
	Concurrency          int                `mapstructure:"concurrency"`
	Retry                RetryConfig        `mapstructure:"retry"`
	Notification         NotificationConfig `mapstructure:"notification"`
	Telemetry            TelemetryConfig    `mapstructure:"telemetry"`

	RewriteProtection RewriteProtectionConfig `mapstructure:"rewrite_protection"`
}

func (c Config) HasPlatformLogin() bool {
	return c.Username != "" || (c.Platform == "bitbucket" && c.Email != "")
}

func expandPath(path string) string {
	if !startsInHomeFolder(path) {
		return path
	}

	homeDir, err := os.UserHomeDir()
	if err != nil {
		return path
	}

	return filepath.Join(homeDir, path[1:])
}

func startsInHomeFolder(path string) bool {
	return path == "~" || strings.HasPrefix(path, "~/")
}

func GetDefaultConfigDir() string {
	return filepath.Join(os.Getenv("HOME"), ".config", "git-sync")
}

func GetConfigFile(cfgFile string) string {
	if cfgFile != "" {
		logger.Debug("Using config file: ", cfgFile)
		return expandPath(cfgFile)
	}

	if os.Getenv("GIT_SYNC_CONFIG_FILE") != "" {
		logger.Debug("Using OS env GIT_SYNC_CONFIG_FILE: ", os.Getenv("GIT_SYNC_CONFIG_FILE"))
		return expandPath(os.Getenv("GIT_SYNC_CONFIG_FILE"))
	}

	defaultConfigFilePath := filepath.Join(os.Getenv("HOME"), ".config", "git-sync", "config.yaml")
	logger.Debug("Using default config file: ", defaultConfigFilePath)
	return expandPath(defaultConfigFilePath)
}

func GetBackupDir(backupDir string) string {
	if backupDir != "" {
		logger.Debug("Using backup directory: ", backupDir)
		return expandPath(backupDir)
	}

	if os.Getenv("GIT_SYNC_BACKUP_DIR") != "" {
		logger.Debug("Using OS env GIT_SYNC_BACKUP_DIR: ", os.Getenv("GIT_SYNC_BACKUP_DIR"))
		return expandPath(os.Getenv("GIT_SYNC_BACKUP_DIR"))
	}

	defaultBackupDir := filepath.Join(os.Getenv("HOME"), "git-backups")
	logger.Debug("Using default backup directory: ", defaultBackupDir)
	return expandPath(defaultBackupDir)
}

func LoadConfig(cfgFile string) (Config, error) {
	var config Config
	configFile := GetConfigFile(cfgFile)

	viper.AddConfigPath(filepath.Dir(configFile))
	viper.SetConfigFile(configFile)
	viper.SetConfigType("yaml")

	viper.SetDefault("telemetry.enabled", true)
	viper.SetDefault("rewrite_protection.enabled", true)

	if err := viper.ReadInConfig(); err != nil {
		return config, err
	}

	err := viper.Unmarshal(&config)
	if err != nil {
		return config, NewInvalidConfigError(fmt.Sprintf("failed to parse config file: %v.", err))
	}

	config.BackupDir = expandPath(config.BackupDir)

	return config, nil
}

func SaveConfig(config Config, cfgFile string) error {
	configFile := GetConfigFile(cfgFile)

	os.MkdirAll(filepath.Dir(configFile), 0o700)
	viper.SetConfigFile(configFile)
	viper.SetConfigPermissions(0o600)

	viper.Set("username", config.Username)
	viper.Set("email", config.Email)
	viper.Set("tokens", config.Tokens) // Save only tokens array
	viper.Set("include_repos", config.IncludeRepos)
	viper.Set("exclude_repos", config.ExcludeRepos)
	viper.Set("include_orgs", config.IncludeOrgs)
	viper.Set("exclude_orgs", config.ExcludeOrgs)
	viper.Set("include_forks", config.IncludeForks)
	viper.Set("include_wiki", config.IncludeWiki)
	viper.Set("include_issues", config.IncludeIssues)
	viper.Set("include_lfs", config.IncludeLFS)
	viper.Set("include_pull_requests", config.IncludePullRequests)
	viper.Set("include_releases", config.IncludeReleases)
	viper.Set("include_release_assets", config.IncludeReleaseAssets)
	viper.Set("backup_dir", config.BackupDir)
	viper.Set("platform", config.Platform)
	viper.Set("server", config.Server)
	viper.Set("workspace", config.Workspace)
	viper.Set("cron", config.Cron)
	viper.Set("clone_type", config.CloneType)
	viper.Set("raw_git_urls", config.RawGitURLs)
	viper.Set("concurrency", config.Concurrency)
	viper.Set("retry", config.Retry)
	viper.Set("notification", config.Notification)
	viper.Set("telemetry", config.Telemetry)
	viper.Set("rewrite_protection", config.RewriteProtection)

	return viper.WriteConfig()
}

func GetInitialConfig() Config {
	return Config{
		Username: "",
		Tokens:   []string{},
		Platform: "github",
		Server: Server{
			Domain:   "github.com",
			Protocol: "https",
		},
		IncludeRepos:         []string{},
		ExcludeRepos:         []string{},
		IncludeOrgs:          []string{},
		ExcludeOrgs:          []string{},
		IncludeForks:         false,
		IncludeWiki:          true,
		IncludeIssues:        false,
		IncludeLFS:           false,
		IncludePullRequests:  false,
		IncludeReleases:      false,
		IncludeReleaseAssets: false,
		Workspace:            "",
		Cron:                 "",
		BackupDir:            GetBackupDir(""),
		CloneType:            "bare",
		RawGitURLs:           []string{},
		Concurrency:          5,
		Retry: RetryConfig{
			Count: 3,
			Delay: 5,
		},
		Telemetry: TelemetryConfig{
			Enabled: true,
		},
		RewriteProtection: RewriteProtectionConfig{
			Enabled:       true,
			RetentionDays: 0,
		},
		Notification: NotificationConfig{
			Enabled:      false,
			OnlyFailures: true,
			Ntfy: &NtfyConfig{
				Priority: 3, // Default priority (1-5)
				Tags:     []string{"git-sync"},
			},
		},
	}
}
