package forgejo

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AkashRajpurohit/git-sync/pkg/config"
	"github.com/AkashRajpurohit/git-sync/pkg/helpers"
)

func TestAServerThatStopsAnsweringDoesNotHangTheListing(t *testing.T) {
	previous := helpers.APITimeout
	helpers.APITimeout = 50 * time.Millisecond
	t.Cleanup(func() { helpers.APITimeout = previous })

	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	t.Cleanup(server.Close)

	client := NewForgejoClient(config.Server{Protocol: "http", Domain: strings.TrimPrefix(server.URL, "http://")}, []string{"secret"})

	done := make(chan error, 1)
	go func() {
		_, err := client.getUserRepos(config.Config{})
		done <- err
	}()

	select {
	case err := <-done:
		if err == nil {
			t.Error("a server that never answered was reported as a success")
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the listing still waits for the server")
	}
}
