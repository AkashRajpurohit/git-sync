package releases

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const helloDigest = "sha256:2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"

type fakeServer struct {
	content   map[int64]string
	downloads int
}

func (f *fakeServer) download(_ context.Context, asset Asset) (io.ReadCloser, error) {
	f.downloads++
	return io.NopCloser(strings.NewReader(f.content[asset.ID])), nil
}

func release(id int64, tag string, assets ...Asset) Release {
	return Release{ID: id, TagName: tag, Name: "Release " + tag, Body: "Notes of " + tag, Assets: assets}
}

func readRelease(t *testing.T, dir, file string) Release {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(dir, "acme", "alpha", "releases", "json", file+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var stored Release
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatal(err)
	}
	return stored
}

func indexedFiles(t *testing.T, dir string) []string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(dir, "acme", "alpha", "releases", "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var entries []IndexEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, entry := range entries {
		files = append(files, entry.File)
	}
	return files
}

func TestWriteDownloadsAnAssetOnceUntilItChanges(t *testing.T) {
	dir := t.TempDir()
	server := &fakeServer{content: map[int64]string{1: "hello", 2: "howdy"}}
	path := filepath.Join(dir, "acme", "alpha", "releases", "assets", "v1", "tool.bin")

	for range 2 {
		if err := Write(dir, "acme", "alpha", []Release{release(1, "v1", Asset{ID: 1, Name: "tool.bin", Size: 5, Digest: helloDigest})}, server.download); err != nil {
			t.Fatal(err)
		}
	}
	if content, _ := os.ReadFile(path); string(content) != "hello" || server.downloads != 1 {
		t.Errorf("got %q after %d downloads, want hello after 1", content, server.downloads)
	}

	replaced := release(1, "v1", Asset{ID: 2, Name: "tool.bin", Size: 5})
	if err := Write(dir, "acme", "alpha", []Release{replaced}, server.download); err != nil {
		t.Fatal(err)
	}
	if content, _ := os.ReadFile(path); string(content) != "howdy" {
		t.Errorf("an asset replaced by one of the same size was not downloaded: %q", content)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := Write(dir, "acme", "alpha", []Release{replaced}, server.download); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("a deleted asset was not downloaded again: %v", err)
	}
}

func TestWriteReportsADamagedAssetAndKeepsTheRest(t *testing.T) {
	for name, damaged := range map[string]Asset{
		"wrong digest": {ID: 1, Name: "bad.bin", Size: 5, Digest: helloDigest},
		"cut short":    {ID: 1, Name: "bad.bin", Size: 9},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			server := &fakeServer{content: map[int64]string{1: "wrong", 2: "hello"}}

			err := Write(dir, "acme", "alpha", []Release{release(1, "v1", damaged, Asset{ID: 2, Name: "good.bin", Size: 5})}, server.download)
			if err == nil || !strings.Contains(err.Error(), "bad.bin") {
				t.Errorf("error: got %v, want one naming bad.bin", err)
			}

			assets := filepath.Join(dir, "acme", "alpha", "releases", "assets", "v1")
			entries, _ := os.ReadDir(assets)
			if len(entries) != 1 || entries[0].Name() != "good.bin" {
				t.Errorf("files on disk: got %v, want only good.bin", entries)
			}

			stored := readRelease(t, dir, "v1")
			if stored.Assets[0].File != "" || stored.Assets[1].File == "" {
				t.Errorf("recorded files: got %+v", stored.Assets)
			}
		})
	}
}

func TestWriteWithoutADownloaderRecordsAssetsOnly(t *testing.T) {
	dir := t.TempDir()
	if err := Write(dir, "acme", "alpha", []Release{release(1, "v1", Asset{ID: 1, Name: "tool.bin", Size: 5})}, nil); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(dir, "acme", "alpha", "releases", "assets")); !os.IsNotExist(err) {
		t.Errorf("assets were written: %v", err)
	}
	if stored := readRelease(t, dir, "v1"); len(stored.Assets) != 1 || stored.Assets[0].Name != "tool.bin" {
		t.Errorf("recorded assets: got %+v", stored.Assets)
	}
}

func TestWriteNeverDownloadsExternalAssets(t *testing.T) {
	server := &fakeServer{}
	if err := Write(t.TempDir(), "acme", "alpha", []Release{release(1, "v1", Asset{ID: 1, Name: "x", External: true})}, server.download); err != nil {
		t.Fatal(err)
	}
	if server.downloads != 0 {
		t.Errorf("downloads: got %d, want 0", server.downloads)
	}
}

func TestWriteStaysInsideTheReleasesDirectory(t *testing.T) {
	dir := t.TempDir()
	server := &fakeServer{content: map[int64]string{1: "hello", 2: "hello", 3: "hello"}}

	err := Write(dir, "acme", "alpha", []Release{release(1, "team/v1",
		Asset{ID: 1, Name: "../../../escape", Size: 5},
		Asset{ID: 2, Name: "..", Size: 5},
		Asset{ID: 3, Name: "../../../escape", Size: 5},
	)}, server.download)
	if err != nil {
		t.Fatal(err)
	}

	var files []string
	filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			relative, _ := filepath.Rel(filepath.Join(dir, "acme", "alpha", "releases"), path)
			files = append(files, filepath.ToSlash(relative))
		}
		return nil
	})

	want := []string{
		"assets/team%2Fv1/%2E%2E_",
		"assets/team%2Fv1/..%2F..%2F..%2Fescape",
		"assets/team%2Fv1/3-..%2F..%2F..%2Fescape",
		"index.json",
		"json/team%2Fv1.json",
		"md/team%2Fv1.md",
	}
	if strings.Join(files, "\n") != strings.Join(want, "\n") {
		t.Errorf("files:\n%s\nwant:\n%s", strings.Join(files, "\n"), strings.Join(want, "\n"))
	}
}

func TestWriteKeepsReleasesThatWereDeletedUpstream(t *testing.T) {
	dir := t.TempDir()
	if err := Write(dir, "acme", "alpha", []Release{release(1, "v1"), release(2, "v2")}, nil); err != nil {
		t.Fatal(err)
	}
	if err := Write(dir, "acme", "alpha", []Release{release(3, "v2"), release(2, "v2")}, nil); err != nil {
		t.Fatal(err)
	}

	if got := strings.Join(indexedFiles(t, dir), " "); got != "3-v2 v1 v2" {
		t.Errorf("index: got %q, want v1, v2 and the second release of v2", got)
	}
}

func TestAssetsWithClashingNamesAreAllKept(t *testing.T) {
	dir := t.TempDir()
	server := &fakeServer{content: map[int64]string{1: "one", 2: "two", 3: "333", 4: "four", 5: "five5"}}
	assets := []Asset{
		{ID: 1, Name: "3-file", Size: 3},
		{ID: 2, Name: "file", Size: 3},
		{ID: 3, Name: "FILE", Size: 3},
		{ID: 4, Name: "archive.part", Size: 4},
		{ID: 5, Name: "archive", Size: 5},
	}
	if err := Write(dir, "acme", "alpha", []Release{release(1, "v1", assets...)}, server.download); err != nil {
		t.Fatal(err)
	}

	seen := map[string]bool{}
	for _, asset := range readRelease(t, dir, "v1").Assets {
		if seen[strings.ToLower(asset.File)] {
			t.Errorf("two assets share the file %s", asset.File)
		}
		seen[strings.ToLower(asset.File)] = true

		content, err := os.ReadFile(filepath.Join(dir, "acme", "alpha", "releases", asset.File))
		if err != nil || string(content) != server.content[asset.ID] {
			t.Errorf("asset %s: got %q (%v), want %q", asset.Name, content, err, server.content[asset.ID])
		}
	}
}

func TestTagsThatDifferOnlyInCaseGetTheirOwnFiles(t *testing.T) {
	dir := t.TempDir()
	for _, order := range [][]Release{{release(0, "v1"), release(0, "V1")}, {release(0, "V1"), release(0, "v1")}} {
		if err := Write(dir, "acme", "alpha", order, nil); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(indexedFiles(t, dir), " "); got != "0-v1 V1" {
			t.Errorf("index: got %q, want the same two files in any order", got)
		}
	}
}

func TestAReleaseMadeAgainUnderTheSameTagKeepsTheOldOne(t *testing.T) {
	dir := t.TempDir()
	server := &fakeServer{content: map[int64]string{1: "hello", 2: "howdy"}}

	if err := Write(dir, "acme", "alpha", []Release{release(1, "v1", Asset{ID: 1, Name: "tool", Size: 5})}, server.download); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := Write(dir, "acme", "alpha", []Release{release(2, "v1", Asset{ID: 2, Name: "tool", Size: 5})}, server.download); err != nil {
			t.Fatal(err)
		}
	}

	if got := strings.Join(indexedFiles(t, dir), " "); got != "2-v1 v1" {
		t.Errorf("index: got %q, want the deleted and the new release", got)
	}
	for file, want := range map[string]string{"v1": "hello", "2-v1": "howdy"} {
		if content, _ := os.ReadFile(filepath.Join(dir, "acme", "alpha", "releases", "assets", file, "tool")); string(content) != want {
			t.Errorf("asset of %s: got %q, want %q", file, content, want)
		}
	}
}

func TestADamagedReleaseFileStopsTheBackupInsteadOfBeingOverwritten(t *testing.T) {
	dir := t.TempDir()
	if err := Write(dir, "acme", "alpha", []Release{release(1, "v1")}, nil); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "acme", "alpha", "releases", "json", "v1.json")
	if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := Write(dir, "acme", "alpha", []Release{release(2, "v1")}, nil); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Errorf("error: got %v, want one about the damaged file", err)
	}
	if content, _ := os.ReadFile(path); string(content) != "{" {
		t.Errorf("the damaged file was overwritten: %s", content)
	}
}

func TestReleasesAreRecognisedWithoutTheIndex(t *testing.T) {
	dir := t.TempDir()
	if err := Write(dir, "acme", "alpha", []Release{release(1, "v1")}, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "acme", "alpha", "releases", "index.json")); err != nil {
		t.Fatal(err)
	}
	if err := Write(dir, "acme", "alpha", []Release{release(2, "v1")}, nil); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(indexedFiles(t, dir), " "); got != "2-v1 v1" {
		t.Errorf("index: got %q, want both releases", got)
	}
}

func TestLongNamesFitTheFileSystemAndStayDistinct(t *testing.T) {
	dir := t.TempDir()
	server := &fakeServer{content: map[int64]string{1: "one", 2: "two"}}
	long := strings.Repeat("é/", 80)

	err := Write(dir, "acme", "alpha", []Release{
		release(1, long+"a", Asset{ID: 1, Name: long + "x", Size: 3}, Asset{ID: 2, Name: long + "y", Size: 3}),
		release(2, long+"b"),
	}, server.download)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(indexedFiles(t, dir)); got != 2 {
		t.Errorf("releases in the index: got %d, want 2", got)
	}
}

func TestDownloadErrorsHideSignedURLs(t *testing.T) {
	err := downloadAsset(filepath.Join(t.TempDir(), "tool"), Asset{Size: 1}, func(context.Context, Asset) (io.ReadCloser, error) {
		return nil, &url.Error{Op: "Get", URL: "https://storage.example/tool?X-Signature=secret", Err: io.ErrUnexpectedEOF}
	})
	if err == nil || strings.Contains(err.Error(), "secret") || !strings.Contains(err.Error(), "storage.example/tool") {
		t.Errorf("error: got %v, want the address without its signature", err)
	}
}

type stalledBody struct{ ctx context.Context }

func (s stalledBody) Read([]byte) (int, error) {
	<-s.ctx.Done()
	return 0, s.ctx.Err()
}

func TestAStalledDownloadIsGivenUp(t *testing.T) {
	previous := stallTimeout
	stallTimeout = 50 * time.Millisecond
	t.Cleanup(func() { stallTimeout = previous })

	err := downloadAsset(filepath.Join(t.TempDir(), "tool.bin"), Asset{Size: 10}, func(ctx context.Context, _ Asset) (io.ReadCloser, error) {
		return io.NopCloser(io.MultiReader(bytes.NewReader([]byte("half")), stalledBody{ctx})), nil
	})
	if err == nil || !strings.Contains(err.Error(), "stalled") {
		t.Errorf("error: got %v, want a stalled download", err)
	}
}
