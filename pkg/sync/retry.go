package sync

import (
	"fmt"
	"time"

	"github.com/AkashRajpurohit/git-sync/pkg/config"
	"github.com/AkashRajpurohit/git-sync/pkg/logger"
)

func Retry(cfg config.Config, operation func() error, operationName string) error {
	var lastErr error

	if cfg.Retry.Count <= 0 {
		return operation()
	}

	for attempt := 1; attempt <= cfg.Retry.Count; attempt++ {
		err := operation()
		if err == nil {
			if attempt > 1 {
				logger.Warnf("Operation %s succeeded after %d attempts", operationName, attempt)
			}
			return nil
		}

		lastErr = err
		if attempt < cfg.Retry.Count {
			logger.Warnf("Attempt %d/%d failed for %s: %v. Retrying in %d seconds...",
				attempt, cfg.Retry.Count, operationName, err, cfg.Retry.Delay)
			time.Sleep(time.Duration(cfg.Retry.Delay) * time.Second)
		}
	}

	return fmt.Errorf("operation failed after %d attempts: %v", cfg.Retry.Count, lastErr)
}

func RetryWithTokens(cfg config.Config, tokenCount int, operation func() error, operationName string) error {
	if cfg.Retry.Count < tokenCount {
		cfg.Retry.Count = tokenCount
	}

	return Retry(cfg, operation, operationName)
}
