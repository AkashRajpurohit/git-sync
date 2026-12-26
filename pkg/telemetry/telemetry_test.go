package telemetry

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"testing"

	"github.com/AkashRajpurohit/git-sync/pkg/config"
	"github.com/AkashRajpurohit/git-sync/pkg/logger"
)

func TestMain(m *testing.M) {
	logger.InitLogger("fatal")
	os.Exit(m.Run())
}

func TestIsOptedOut_ConfigDisabled(t *testing.T) {
	cfg := config.TelemetryConfig{Enabled: false}
	if !isOptedOut(cfg) {
		t.Error("expected opt-out when config.Enabled is false")
	}
}

func TestIsOptedOut_ConfigEnabled(t *testing.T) {
	cfg := config.TelemetryConfig{Enabled: true}
	if isOptedOut(cfg) {
		t.Error("expected opt-in when config.Enabled is true and no env vars set")
	}
}

func TestIsOptedOut_GitSyncNoTelemetryEnv(t *testing.T) {
	t.Setenv("GIT_SYNC_NO_TELEMETRY", "1")
	cfg := config.TelemetryConfig{Enabled: true}
	if !isOptedOut(cfg) {
		t.Error("expected opt-out when GIT_SYNC_NO_TELEMETRY=1")
	}
}

func TestGetOrCreateDeviceID(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("HOME", tmpDir)

	id1, err := getOrCreateDeviceID()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id1 == "" {
		t.Fatal("expected non-empty device ID")
	}

	// Second call should return the same ID
	id2, err := getOrCreateDeviceID()
	if err != nil {
		t.Fatalf("unexpected error on second call: %v", err)
	}
	if id1 != id2 {
		t.Errorf("expected same device ID, got %q and %q", id1, id2)
	}

	// Verify the file exists
	idFile := filepath.Join(tmpDir, ".config", "git-sync", ".device-id")
	data, err := os.ReadFile(idFile)
	if err != nil {
		t.Fatalf("expected device ID file to exist: %v", err)
	}
	if string(data) != id1 {
		t.Errorf("file content %q doesn't match returned ID %q", string(data), id1)
	}
}

func TestCaptureEventWhenDisabled(t *testing.T) {
	Reset()
	defer Reset()

	Init(config.TelemetryConfig{Enabled: false})

	// Should not panic or cause any side effects
	CaptureEvent("test_event", map[string]interface{}{
		"key": "value",
	})
}

type recordedEvent struct {
	Event      string                 `json:"event"`
	UUID       string                 `json:"uuid"`
	DistinctID string                 `json:"distinct_id"`
	Properties map[string]interface{} `json:"properties"`
}

type recordingTransport struct {
	mu     sync.Mutex
	paths  []string
	events []recordedEvent
}

func (r *recordingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}

	var batch struct {
		Batch []recordedEvent `json:"batch"`
	}
	if err := json.Unmarshal(body, &batch); err != nil {
		return nil, err
	}

	results := map[string]map[string]string{}
	r.mu.Lock()
	r.paths = append(r.paths, req.URL.Host+req.URL.Path)
	for _, event := range batch.Batch {
		r.events = append(r.events, event)
		results[event.UUID] = map[string]string{"result": "ok"}
	}
	r.mu.Unlock()

	payload, err := json.Marshal(map[string]interface{}{"results": results})
	if err != nil {
		return nil, err
	}

	return &http.Response{
		Status:     "200 OK",
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(bytes.NewReader(payload)),
		Request:    req,
	}, nil
}

func TestCaptureEventSendsOnlyTheGivenProperties(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_SYNC_NO_TELEMETRY", "")

	recorder := &recordingTransport{}
	Reset()
	transport = recorder
	t.Cleanup(func() {
		Reset()
		transport = nil
	})

	Init(config.TelemetryConfig{Enabled: true})
	CaptureEvent("sync_completed", map[string]interface{}{
		"platform":      "github",
		"repos_success": 3,
		"os":            "linux",
	})
	Close()

	recorder.mu.Lock()
	defer recorder.mu.Unlock()

	if len(recorder.paths) != 1 || recorder.paths[0] != "us.i.posthog.com/i/v1/analytics/events" {
		t.Fatalf("expected one request to the capture endpoint, got %v", recorder.paths)
	}
	if len(recorder.events) != 1 {
		t.Fatalf("expected one event, got %d", len(recorder.events))
	}

	event := recorder.events[0]
	if event.Event != "sync_completed" {
		t.Errorf("expected event sync_completed, got %q", event.Event)
	}
	if event.DistinctID == "" || event.DistinctID != deviceID {
		t.Errorf("expected distinct id to be the device id %q, got %q", deviceID, event.DistinctID)
	}

	keys := make([]string, 0, len(event.Properties))
	for key := range event.Properties {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	want := []string{"$geoip_disable", "$lib", "$lib_version", "os", "platform", "repos_success"}
	if len(keys) != len(want) {
		t.Fatalf("expected properties %v, got %v", want, keys)
	}
	for i := range want {
		if keys[i] != want[i] {
			t.Fatalf("expected properties %v, got %v", want, keys)
		}
	}
}
