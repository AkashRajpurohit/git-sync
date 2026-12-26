package notification

import (
	"fmt"
	"strings"

	"github.com/AkashRajpurohit/git-sync/pkg/config"
	"github.com/AkashRajpurohit/git-sync/pkg/logger"
)

type NotificationProvider interface {
	Send(title, message string) error
}

type Section struct {
	Title    string
	Synced   string
	Noun     string
	Optional bool
	Success  int
	Failed   []string
}

func (s Section) SuccessLine() string {
	return fmt.Sprintf("✅ %s: %d %s", s.Title, s.Success, s.Synced)
}

func (s Section) FailureLine() string {
	return fmt.Sprintf("❌ Failed %s: %d", s.Noun, len(s.Failed))
}

type SyncSummary struct {
	Sections      []Section
	RefsPreserved int
}

func (s *SyncSummary) Shown() []Section {
	var shown []Section
	for _, section := range s.Sections {
		if !section.Optional || section.Success > 0 || len(section.Failed) > 0 {
			shown = append(shown, section)
		}
	}

	return shown
}

func (s *SyncSummary) HasFailures() bool {
	for _, section := range s.Sections {
		if len(section.Failed) > 0 {
			return true
		}
	}

	return false
}

func (s *SyncSummary) PreservedLine() string {
	return fmt.Sprintf("🛟 Rewrite protection: kept %d branches or tags that upstream rewrote or deleted", s.RefsPreserved)
}

func (s *SyncSummary) FormatMessage() string {
	var sb strings.Builder

	for _, section := range s.Shown() {
		sb.WriteString(section.SuccessLine() + "\n")
		if len(section.Failed) > 0 {
			sb.WriteString(section.FailureLine() + "\n")
			for _, failure := range section.Failed {
				sb.WriteString(fmt.Sprintf("- %s\n", failure))
			}
		}
	}

	if s.RefsPreserved > 0 {
		sb.WriteString(s.PreservedLine() + "\n")
	}

	return sb.String()
}

func NotifyAll(cfg *config.NotificationConfig, summary *SyncSummary) error {
	if !cfg.Enabled {
		return nil
	}

	if cfg.OnlyFailures && !summary.HasFailures() {
		return nil
	}

	title := "Git-Sync Operation Summary"
	message := summary.FormatMessage()

	var errors []string

	if cfg.Ntfy != nil {
		ntfy := NewNtfyProvider(cfg.Ntfy)
		if err := ntfy.Send(title, message); err != nil {
			errors = append(errors, fmt.Sprintf("ntfy: %v", err))
		}
	}

	if cfg.Gotify != nil {
		gotify := NewGotifyProvider(cfg.Gotify)
		if err := gotify.Send(title, message); err != nil {
			errors = append(errors, fmt.Sprintf("gotify: %v", err))
		}
	}

	if len(errors) > 0 {
		return fmt.Errorf("notification errors: %s", strings.Join(errors, "; "))
	}

	logger.Infof("Notifications sent successfully")

	return nil
}
