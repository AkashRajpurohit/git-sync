package notification

import "testing"

func summary() *SyncSummary {
	return &SyncSummary{Sections: []Section{
		{Title: "Repositories", Synced: "successfully synced", Noun: "repositories", Success: 2, Failed: []string{"acme/alpha (Error: boom)"}},
		{Title: "Wikis", Synced: "successfully synced", Noun: "wikis"},
		{Title: "Pull requests", Synced: "repositories' pull requests synced", Noun: "pull requests", Optional: true},
	}}
}

func TestFormatMessageLeavesOutUnusedOptionalSections(t *testing.T) {
	want := "✅ Repositories: 2 successfully synced\n" +
		"❌ Failed repositories: 1\n" +
		"- acme/alpha (Error: boom)\n" +
		"✅ Wikis: 0 successfully synced\n"

	if got := summary().FormatMessage(); got != want {
		t.Errorf("message:\n%s\nwant:\n%s", got, want)
	}
}

func TestFormatMessageShowsUsedOptionalSectionsAndPreservedRefs(t *testing.T) {
	s := summary()
	s.Sections[0].Failed = nil
	s.Sections[2].Success = 3
	s.RefsPreserved = 4

	want := "✅ Repositories: 2 successfully synced\n" +
		"✅ Wikis: 0 successfully synced\n" +
		"✅ Pull requests: 3 repositories' pull requests synced\n" +
		"🛟 Rewrite protection: kept 4 branches or tags that upstream rewrote or deleted\n"

	if got := s.FormatMessage(); got != want {
		t.Errorf("message:\n%s\nwant:\n%s", got, want)
	}
	if s.HasFailures() {
		t.Error("a summary without failures reports failures")
	}
}

func TestHasFailuresLooksAtEverySection(t *testing.T) {
	s := summary()
	s.Sections[0].Failed = nil
	s.Sections[2].Failed = []string{"acme/alpha (Error: boom)"}

	if !s.HasFailures() {
		t.Error("a failed optional section was not reported")
	}
}
