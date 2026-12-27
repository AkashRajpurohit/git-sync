package config

import "github.com/AkashRajpurohit/git-sync/pkg/logger"

var defaultDomains = map[string]string{
	"github":    "github.com",
	"gitlab":    "gitlab.com",
	"bitbucket": "bitbucket.org",
	"gitea":     "gitea.com",
}

func SetSensibleDefaults(cfg *Config) {
	cloudOnly := cfg.Platform == "github" || cfg.Platform == "bitbucket"
	incomplete := cfg.Server.Domain == "" || (cloudOnly && cfg.Server.Protocol == "")
	if domain := defaultDomains[cfg.Platform]; incomplete && domain != "" {
		cfg.Server = Server{Domain: domain, Protocol: "https"}
	}

	if cfg.Platform != "" && cfg.Server.Protocol == "" {
		cfg.Server.Protocol = "https"
	}

	if cfg.Platform == "bitbucket" && cfg.Email == "" && len(cfg.RawGitURLs) == 0 {
		logger.Warn("Bitbucket no longer accepts app passwords. Create an API token, put it in 'tokens' and set 'email' to your Atlassian account email. See: https://github.com/AkashRajpurohit/git-sync/wiki/Generating-Credentials")
	}

	if cfg.IncludeReleaseAssets {
		cfg.IncludeReleases = true
	}

	// TODO: Remove these before v1.0.0 release
	// If concurrency is not set, set it to 5
	if cfg.Concurrency == 0 {
		logger.Warn("Concurrency is required but not set. Add the 'concurrency' field to the config file as mentioned in the docs: https://github.com/AkashRajpurohit/git-sync/wiki/Configuration. Setting it to 5.")
		cfg.Concurrency = 5
	}

	// If no clone_type is not set in the config file, set it to bare
	if cfg.CloneType == "" {
		logger.Warn("Clone type is required but not set. Add the 'clone_type' field to the config file as mentioned in the docs: https://github.com/AkashRajpurohit/git-sync/wiki/Configuration. Setting it to 'bare'.")
		cfg.CloneType = "bare"
	}

	// If both are set, merge them with single token being first
	if cfg.Token != "" && len(cfg.Tokens) > 0 {
		logger.Warn("Both 'token' and 'tokens' fields are set. 'token' field is deprecated and will be merged with 'tokens'.")
		cfg.Tokens = append([]string{cfg.Token}, cfg.Tokens...)
	}

	// If single token is set and tokens array is empty, convert single token to array
	if cfg.Token != "" && len(cfg.Tokens) == 0 {
		logger.Warn("Using 'token' field is deprecated. Please use 'tokens' array instead.")
		cfg.Tokens = []string{cfg.Token}
	}

	// Clear the deprecated token field
	cfg.Token = ""
}
