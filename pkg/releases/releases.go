package releases

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	timeLayout    = "2006-01-02 15:04:05 UTC"
	maxNameLength = 180
)

type Asset struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Size        int64  `json:"size"`
	ContentType string `json:"content_type,omitempty"`
	URL         string `json:"url"`
	Digest      string `json:"digest,omitempty"`
	External    bool   `json:"external,omitempty"`
	File        string `json:"file,omitempty"`
}

type Release struct {
	ID          int64      `json:"id,omitempty"`
	TagName     string     `json:"tag_name"`
	Target      string     `json:"target,omitempty"`
	Name        string     `json:"name"`
	Body        string     `json:"body"`
	Draft       bool       `json:"draft"`
	Prerelease  bool       `json:"prerelease"`
	Author      string     `json:"author"`
	URL         string     `json:"url"`
	CreatedAt   time.Time  `json:"created_at"`
	PublishedAt *time.Time `json:"published_at,omitempty"`
	Assets      []Asset    `json:"assets"`
}

type IndexEntry struct {
	ID          int64      `json:"id,omitempty"`
	TagName     string     `json:"tag_name"`
	Name        string     `json:"name"`
	Draft       bool       `json:"draft"`
	Prerelease  bool       `json:"prerelease"`
	PublishedAt *time.Time `json:"published_at,omitempty"`
	File        string     `json:"file"`
}

type Downloader func(ctx context.Context, asset Asset) (io.ReadCloser, error)

func Write(backupDir, owner, repo string, all []Release, download Downloader) error {
	baseDir := filepath.Join(backupDir, owner, repo, "releases")
	for _, dir := range []string{"json", "md"} {
		if err := os.MkdirAll(filepath.Join(baseDir, dir), os.ModePerm); err != nil {
			return fmt.Errorf("failed to create the releases directory: %w", err)
		}
	}

	ordered := append([]Release(nil), all...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].ID != ordered[j].ID {
			return ordered[i].ID < ordered[j].ID
		}
		return ordered[i].TagName < ordered[j].TagName
	})

	stored, err := storedReleases(filepath.Join(baseDir, "json"))
	if err != nil {
		return fmt.Errorf("failed to read the releases that are already backed up: %w", err)
	}

	entries := map[string]IndexEntry{}
	files := map[string]string{}
	taken := map[string]bool{}
	for _, entry := range stored {
		entries[entry.File] = entry
		files[identity(entry.ID, entry.TagName)] = entry.File
		taken[strings.ToLower(entry.File)] = true
	}

	var failures []error
	for _, release := range ordered {
		file, known := files[identity(release.ID, release.TagName)]
		if !known {
			file = reserveName(taken, safeName(release.TagName), release.ID)
		}

		jsonPath := filepath.Join(baseDir, "json", file+".json")
		assets, err := syncAssets(baseDir, file, release.Assets, recordedAssets(jsonPath), download)
		if err != nil {
			failures = append(failures, fmt.Errorf("release %s: %w", release.TagName, err))
		}
		release.Assets = assets

		if err := writeJSON(jsonPath, release); err != nil {
			return fmt.Errorf("failed to write JSON for release %s: %w", release.TagName, err)
		}
		if err := os.WriteFile(filepath.Join(baseDir, "md", file+".md"), []byte(markdown(release)), 0644); err != nil {
			return fmt.Errorf("failed to write markdown for release %s: %w", release.TagName, err)
		}

		entries[file] = indexEntry(release, file)
	}

	if err := writeIndex(filepath.Join(baseDir, "index.json"), entries); err != nil {
		failures = append(failures, fmt.Errorf("failed to write the releases index: %w", err))
	}

	return errors.Join(failures...)
}

func identity(id int64, tag string) string {
	if id != 0 {
		return strconv.FormatInt(id, 10)
	}
	return "tag " + tag
}

func storedReleases(dir string) ([]IndexEntry, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}

	entries := make([]IndexEntry, 0, len(paths))
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}

		var release Release
		if err := json.Unmarshal(data, &release); err != nil {
			return nil, fmt.Errorf("%s is damaged, move it away to back up this release again: %w", path, err)
		}
		entries = append(entries, indexEntry(release, strings.TrimSuffix(filepath.Base(path), ".json")))
	}

	return entries, nil
}

func indexEntry(release Release, file string) IndexEntry {
	return IndexEntry{
		ID:          release.ID,
		TagName:     release.TagName,
		Name:        release.Name,
		Draft:       release.Draft,
		Prerelease:  release.Prerelease,
		PublishedAt: release.PublishedAt,
		File:        file,
	}
}

func writeIndex(path string, entries map[string]IndexEntry) error {
	index := make([]IndexEntry, 0, len(entries))
	for _, entry := range entries {
		index = append(index, entry)
	}
	sort.Slice(index, func(i, j int) bool { return index[i].File < index[j].File })

	return writeJSON(path, index)
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}

	temporary := path + ".tmp"
	if err := os.WriteFile(temporary, data, 0644); err != nil {
		return err
	}
	return os.Rename(temporary, path)
}

func reserveName(taken map[string]bool, name string, id int64) string {
	candidate := name
	for attempt := 1; taken[strings.ToLower(candidate)]; attempt++ {
		candidate = fmt.Sprintf("%d-%s", id, name)
		if attempt > 1 {
			candidate = fmt.Sprintf("%d-%d-%s", id, attempt, name)
		}
	}
	taken[strings.ToLower(candidate)] = true

	return candidate
}

func safeName(name string) string {
	if strings.Trim(name, ".") == "" {
		return strings.Repeat("%2E", len(name)) + "_"
	}

	var sb strings.Builder
	for _, r := range name {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`/\:*?"<>|%`, r) {
			sb.WriteString(fmt.Sprintf("%%%02X", r))
			continue
		}
		sb.WriteRune(r)
	}

	safe := sb.String()
	if len(safe) <= maxNameLength {
		return safe
	}

	digest := sha256.Sum256([]byte(name))
	return strings.ToValidUTF8(safe[:maxNameLength-17], "") + "~" + hex.EncodeToString(digest[:8])
}

func markdown(release Release) string {
	var sb strings.Builder

	title := release.Name
	if title == "" {
		title = release.TagName
	}
	sb.WriteString(fmt.Sprintf("# %s\n\n", title))
	sb.WriteString(fmt.Sprintf("- **Tag:** %s\n", release.TagName))
	sb.WriteString(fmt.Sprintf("- **Author:** %s\n", release.Author))
	if release.Draft {
		sb.WriteString("- **Draft:** yes\n")
	}
	if release.Prerelease {
		sb.WriteString("- **Prerelease:** yes\n")
	}
	sb.WriteString(fmt.Sprintf("- **Created:** %s\n", release.CreatedAt.Format(timeLayout)))
	if release.PublishedAt != nil {
		sb.WriteString(fmt.Sprintf("- **Published:** %s\n", release.PublishedAt.Format(timeLayout)))
	}
	if release.URL != "" {
		sb.WriteString(fmt.Sprintf("- **URL:** %s\n", release.URL))
	}

	sb.WriteString(fmt.Sprintf("\n---\n\n%s\n", release.Body))

	if len(release.Assets) > 0 {
		sb.WriteString("\n---\n\n## Assets\n\n")
		for _, asset := range release.Assets {
			sb.WriteString(fmt.Sprintf("- %s (%d bytes): %s\n", asset.Name, asset.Size, asset.URL))
		}
	}

	return sb.String()
}
