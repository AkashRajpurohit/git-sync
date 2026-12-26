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
	"regexp"
	"strings"
	"time"
)

var (
	stallTimeout = 2 * time.Minute
	urlQuery     = regexp.MustCompile(`(https?://[^\s"?]+)\?[^\s"]*`)
)

func recordedAssets(jsonPath string) map[int64]Asset {
	recorded := map[int64]Asset{}

	data, err := os.ReadFile(jsonPath)
	if err != nil {
		return recorded
	}

	var release Release
	if err := json.Unmarshal(data, &release); err != nil {
		return recorded
	}
	for _, asset := range release.Assets {
		recorded[asset.ID] = asset
	}

	return recorded
}

func syncAssets(baseDir, releaseFile string, assets []Asset, recorded map[int64]Asset, download Downloader) ([]Asset, error) {
	synced := append([]Asset{}, assets...)

	taken := map[string]bool{}
	for i, asset := range synced {
		if previous, ok := recorded[asset.ID]; ok && isCurrent(baseDir, asset, previous) {
			synced[i].File = previous.File
			taken[strings.ToLower(filepath.Base(previous.File))] = true
		}
	}

	if download == nil {
		return synced, nil
	}

	var failures []error
	for i, asset := range synced {
		if asset.File != "" || asset.External {
			continue
		}

		file := filepath.Join("assets", releaseFile, reserveName(taken, safeName(asset.Name), asset.ID))
		if err := downloadAsset(filepath.Join(baseDir, file), asset, download); err != nil {
			failures = append(failures, fmt.Errorf("asset %s: %w", asset.Name, err))
			continue
		}
		synced[i].File = file
	}

	return synced, errors.Join(failures...)
}

func isCurrent(baseDir string, asset, previous Asset) bool {
	if previous.File == "" || !filepath.IsLocal(previous.File) || previous.Digest != asset.Digest || previous.Size != asset.Size {
		return false
	}

	info, err := os.Stat(filepath.Join(baseDir, previous.File))
	return err == nil && info.Mode().IsRegular() && info.Size() == asset.Size
}

type activityReader struct {
	io.Reader
	onRead func()
}

func (r activityReader) Read(buffer []byte) (int, error) {
	n, err := r.Reader.Read(buffer)
	r.onRead()
	return n, err
}

func downloadAsset(path string, asset Asset, download Downloader) error {
	if err := os.MkdirAll(filepath.Dir(path), os.ModePerm); err != nil {
		return err
	}

	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	stalled := time.AfterFunc(stallTimeout, func() {
		cancel(fmt.Errorf("the download stalled for %s", stallTimeout))
	})
	defer stalled.Stop()

	partial, err := os.CreateTemp(filepath.Dir(path), ".download-*")
	if err != nil {
		return err
	}
	defer os.Remove(partial.Name())

	if err := fetchTo(ctx, partial, asset, download, func() { stalled.Reset(stallTimeout) }); err != nil {
		if cause := context.Cause(ctx); cause != nil {
			return cause
		}
		return errors.New(urlQuery.ReplaceAllString(err.Error(), "$1"))
	}

	if err := os.Chmod(partial.Name(), 0644); err != nil {
		return err
	}

	return os.Rename(partial.Name(), path)
}

func fetchTo(ctx context.Context, file *os.File, asset Asset, download Downloader, onRead func()) error {
	defer file.Close()

	body, err := download(ctx, asset)
	if err != nil {
		return err
	}
	defer body.Close()

	hash := sha256.New()
	written, err := io.Copy(io.MultiWriter(file, hash), activityReader{Reader: body, onRead: onRead})
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}

	if written != asset.Size {
		return fmt.Errorf("downloaded %d bytes, expected %d", written, asset.Size)
	}
	if want, ok := strings.CutPrefix(asset.Digest, "sha256:"); ok && want != hex.EncodeToString(hash.Sum(nil)) {
		return errors.New("the downloaded file does not match its sha256 digest")
	}

	return nil
}
