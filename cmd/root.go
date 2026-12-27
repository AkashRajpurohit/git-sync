package cmd

import (
	"errors"
	"fmt"
	"os"

	"github.com/AkashRajpurohit/git-sync/pkg/bitbucket"
	"github.com/AkashRajpurohit/git-sync/pkg/client"
	"github.com/AkashRajpurohit/git-sync/pkg/config"
	"github.com/AkashRajpurohit/git-sync/pkg/forgejo"
	"github.com/AkashRajpurohit/git-sync/pkg/github"
	"github.com/AkashRajpurohit/git-sync/pkg/gitlab"
	"github.com/AkashRajpurohit/git-sync/pkg/logger"
	"github.com/AkashRajpurohit/git-sync/pkg/raw"
	gitSync "github.com/AkashRajpurohit/git-sync/pkg/sync"
	"github.com/AkashRajpurohit/git-sync/pkg/telemetry"
	ch "github.com/robfig/cron/v3"
	"github.com/spf13/cobra"
)

var (
	cfgFile   string
	backupDir string
	logLevel  string = "info"
	cron      string
)

var (
	errSyncFailed    = errors.New("the sync finished with failures")
	errConfigCreated = errors.New("nothing was backed up, because there was no config file. Fill in the new one and run git-sync again")
)

var rootCmd = &cobra.Command{
	Use:           "git-sync",
	Short:         "A tool to backup and sync your git repositories",
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		cmd.SilenceUsage = true
		logger.InitLogger(logLevel)

		configPath := config.GetConfigFile(cfgFile)
		var cfg config.Config

		// Check if config file exists
		if _, err := os.Stat(configPath); os.IsNotExist(err) {
			logger.Info("Config file not found, creating a new one...")
			cfg = config.GetInitialConfig()

			err = config.SaveConfig(cfg, cfgFile)
			if err != nil {
				logger.Fatal("Error in saving config file: ", err)
			}
			logger.Infof("Created new config file at: %s", configPath)
			logger.Info("Please update the configuration according to your needs. See: https://github.com/AkashRajpurohit/git-sync/wiki/Configuration")
			return errConfigCreated
		}

		// Load existing config
		cfg, err := config.LoadConfig(cfgFile)
		if err != nil {
			if _, ok := err.(*config.InvalidConfigError); ok {
				logger.Errorf("Invalid configuration: %v", err)
				logger.Info("Please check for correct configuration format at: https://github.com/AkashRajpurohit/git-sync/wiki/Configuration")
				return err
			}
			logger.Fatalf("Error loading config file: %v", err)
		}

		config.SetSensibleDefaults(&cfg)

		// If backupDir option is passed in the command line, use that instead of the one in the config file
		if backupDir != "" {
			cfg.BackupDir = config.GetBackupDir(backupDir)
		}

		// If cron option is passed in the command line, use that instead of the one in the config file
		if cron != "" {
			cfg.Cron = cron
		}

		logger.Info("Config loaded from: ", configPath)
		logger.Debug("Validating config ⏳")

		err = config.ValidateConfig(cfg)
		if err != nil {
			logger.Fatalf("Error validating config: %s", err)
		}

		if cfg.IncludeLFS {
			if err := gitSync.EnableLFS(); err != nil {
				logger.Fatal(err)
			}
		}

		telemetry.Init(cfg.Telemetry)
		defer telemetry.Close()

		// Create backup directory if it doesn't exist
		os.MkdirAll(cfg.BackupDir, os.ModePerm)

		var platformClient client.Client
		var hasRawURLs bool = len(cfg.RawGitURLs) > 0

		// Only initialize platform client if raw URLs are not provided or if both are needed
		if !hasRawURLs || (cfg.HasPlatformLogin() && len(cfg.Tokens) > 0) {
			switch cfg.Platform {
			case "github":
				platformClient = github.NewGitHubClient(cfg.Tokens)
			case "gitlab":
				platformClient = gitlab.NewGitlabClient(cfg.Server, cfg.Tokens)
			case "bitbucket":
				platformClient = bitbucket.NewBitbucketClient(cfg.Username, cfg.Email, cfg.Tokens)
			case "forgejo", "gitea":
				// Forgejo and Gitea have same API, so we can use the same client
				platformClient = forgejo.NewForgejoClient(cfg.Server, cfg.Tokens)
			default:
				if !hasRawURLs {
					logger.Fatalf("Platform %s not supported", cfg.Platform)
				}
			}
		}

		logger.Info("✅ Valid config found")
		if platformClient != nil {
			logger.Infof("Using Platform: %s", cfg.Platform)
		}
		if hasRawURLs {
			logger.Infof("Found %d raw git URLs to sync", len(cfg.RawGitURLs))
		}

		if cfg.Cron != "" {
			c := ch.New(ch.WithChain(ch.SkipIfStillRunning(cronLogger{})))
			_, err := c.AddFunc(cfg.Cron, func() {
				runSync(cfg, platformClient)
			})

			if err != nil {
				logger.Fatalf("Error adding cron job: %s", err)
			}

			c.Start()
			logger.Infof("Cron job scheduled to run at: %s", cfg.Cron)

			// Wait indefinitely
			select {}
		}

		if failed := runSync(cfg, platformClient); failed {
			return errSyncFailed
		}

		return nil
	},
}

type cronLogger struct{}

func (cronLogger) Info(msg string, keysAndValues ...interface{}) {
	if msg == "skip" {
		logger.Warn("The previous sync is still running, skipping this scheduled run")
	}
}

func (cronLogger) Error(err error, msg string, keysAndValues ...interface{}) {
	logger.Errorf("cron: %s: %v", msg, err)
}

func runSync(cfg config.Config, platformClient client.Client) bool {
	if platformClient != nil {
		if err := platformClient.Sync(cfg); err != nil {
			logger.Errorf("Error syncing platform repositories: %s", err)
			gitSync.RecordFailure(gitSync.Repos, fmt.Sprintf("%s repositories", cfg.Platform), err)
		}
	}

	if len(cfg.RawGitURLs) > 0 {
		if err := raw.NewRawClient().Sync(cfg); err != nil {
			logger.Errorf("Error syncing raw repositories: %s", err)
			gitSync.RecordFailure(gitSync.Repos, "raw repositories", err)
		}
	}

	return gitSync.LogSyncSummary(&cfg)
}

func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func init() {
	rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "config file (default is $HOME/.config/git-sync/config.yaml)")
	rootCmd.PersistentFlags().StringVar(&backupDir, "backup-dir", "", "directory to backup repositories (default is $HOME/git-backups)")
	rootCmd.PersistentFlags().StringVar(&logLevel, "log-level", "info", "log level (debug, info, warn, error, fatal)")
	rootCmd.PersistentFlags().StringVar(&cron, "cron", "", "cron expression to run the sync job periodically")
}
