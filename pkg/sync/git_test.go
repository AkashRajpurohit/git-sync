package sync

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/AkashRajpurohit/git-sync/pkg/config"
)

func requireGit(t *testing.T) {
	t.Helper()

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()

	command := exec.Command("git", append([]string{"-C", dir}, args...)...)
	command.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
	)

	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, output)
	}

	return strings.TrimSpace(string(output))
}

func TestGitCommandAnswersCredentialRequests(t *testing.T) {
	requireGit(t)

	auth := &gitAuth{server: "https://example.com", username: "alice", token: "s3cret%token"}
	command := gitCommand(auth, "credential", "fill")
	command.Stdin = strings.NewReader("protocol=https\nhost=example.com\n\n")

	output, err := command.Output()
	if err != nil {
		t.Fatalf("git credential fill: %v", err)
	}

	for _, want := range []string{"username=alice", "password=s3cret%token"} {
		if !strings.Contains(string(output), want) {
			t.Errorf("credential output is missing %q:\n%s", want, output)
		}
	}

	for _, arg := range command.Args {
		if strings.Contains(arg, "s3cret") {
			t.Errorf("the token is in the command line: %q", arg)
		}
	}
}

func TestGitCommandKeepsTheTokenFromOtherServers(t *testing.T) {
	requireGit(t)

	auth := &gitAuth{server: "https://example.com", username: "alice", token: "s3cret"}

	for _, request := range []string{
		"protocol=https\nhost=evil.example.org\n\n",
		"protocol=http\nhost=example.com\n\n",
		"protocol=https\nhost=example.com.evil.example.org\n\n",
	} {
		command := gitCommand(auth, "credential", "fill")
		command.Stdin = strings.NewReader(request)

		output, _ := command.CombinedOutput()
		if strings.Contains(string(output), "s3cret") {
			t.Errorf("the token was offered for %q:\n%s", request, output)
		}
	}
}

func TestGitCommandAuthenticatesOverHTTP(t *testing.T) {
	requireGit(t)

	var mu sync.Mutex
	var logins []string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		username, password, ok := r.BasicAuth()
		if !ok {
			w.Header().Set("WWW-Authenticate", `Basic realm="test"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		mu.Lock()
		logins = append(logins, username+":"+password)
		mu.Unlock()

		http.NotFound(w, r)
	}))
	t.Cleanup(server.Close)

	auth := &gitAuth{server: server.URL, username: "alice", token: "s3cret"}
	command := gitCommand(auth, "ls-remote", server.URL+"/acme/alpha.git")
	command.Run()

	mu.Lock()
	defer mu.Unlock()

	if len(logins) == 0 || logins[0] != "alice:s3cret" {
		t.Errorf("logins the server received: got %v, want alice:s3cret", logins)
	}
}

func TestGitCommandWithoutAuthIsLeftAlone(t *testing.T) {
	command := gitCommand(nil, "clone", "https://example.com/acme/alpha.git")

	if got := strings.Join(command.Args, " "); got != "git clone https://example.com/acme/alpha.git" {
		t.Errorf("command: got %q", got)
	}
	if command.Env != nil {
		t.Errorf("environment was changed for a command without credentials")
	}
}

func TestPlatformRepoURLCarriesNoCredentials(t *testing.T) {
	InitTokenManager([]string{"s3cret"})
	t.Cleanup(func() { tokenManager = nil })

	cfg := config.Config{Username: "alice", Server: config.Server{Protocol: "https", Domain: "example.com"}}

	if got := platformRepoURL(cfg, "acme/alpha", ".wiki.git"); got != "https://example.com/acme/alpha.wiki.git" {
		t.Errorf("url: got %q", got)
	}
	if auth := platformAuth(cfg); auth.server != "https://example.com" || auth.username != "alice" || auth.token != "s3cret" {
		t.Errorf("auth: got %+v", auth)
	}
}

func TestPlatformAuthUsesTheFixedBitbucketUsernameForAPITokens(t *testing.T) {
	InitTokenManager([]string{"s3cret"})
	t.Cleanup(func() { tokenManager = nil })

	server := config.Server{Protocol: "https", Domain: "bitbucket.org"}

	cases := []struct {
		name string
		cfg  config.Config
		want string
	}{
		{"api token", config.Config{Platform: "bitbucket", Username: "alice", Email: "alice@example.com", Server: server}, "x-bitbucket-api-token-auth"},
		{"no email", config.Config{Platform: "bitbucket", Username: "alice", Server: server}, "alice"},
		{"another platform", config.Config{Platform: "github", Username: "alice", Email: "alice@example.com", Server: server}, "alice"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := platformAuth(tc.cfg).username; got != tc.want {
				t.Errorf("git username: got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestScrubStoredCredentialsRewritesAnOldRemote(t *testing.T) {
	requireGit(t)

	for _, layout := range []string{"bare", "worktree"} {
		t.Run(layout, func(t *testing.T) {
			repo := filepath.Join(t.TempDir(), "alpha.git")
			if layout == "bare" {
				git(t, filepath.Dir(repo), "init", "--bare", repo)
			} else {
				git(t, filepath.Dir(repo), "init", repo)
			}
			git(t, repo, "remote", "add", "origin", "https://alice:s3cret@example.com/acme/alpha.git")

			if clean := scrubStoredCredentials(repo, "https://example.com/acme/alpha.git"); !clean {
				t.Error("the remote was not reported as clean after the rewrite")
			}

			if got := git(t, repo, "config", "--get", "remote.origin.url"); got != "https://example.com/acme/alpha.git" {
				t.Errorf("remote url: got %q", got)
			}

			stored, err := os.ReadFile(filepath.Join(gitDir(repo), "config"))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(stored), "s3cret") {
				t.Errorf("the token is still in the repository config:\n%s", stored)
			}
		})
	}
}

func TestScrubStoredCredentialsLeavesOtherRemotesAlone(t *testing.T) {
	requireGit(t)

	for _, remote := range []string{
		"https://mirror.example.com/acme/alpha.git",
		"ssh://git@mirror.example.com/acme/alpha.git",
		"https://alice@example.com/acme/alpha.git",
		"git@example.com:acme/alpha.git",
	} {
		repo := filepath.Join(t.TempDir(), "alpha.git")
		git(t, filepath.Dir(repo), "init", "--bare", repo)
		git(t, repo, "remote", "add", "origin", remote)

		if clean := scrubStoredCredentials(repo, "https://example.com/acme/alpha.git"); clean {
			t.Errorf("%s was reported as the clean platform remote", remote)
		}

		if got := git(t, repo, "config", "--get", "remote.origin.url"); got != remote {
			t.Errorf("remote url: got %q, want %q", got, remote)
		}
	}
}

func TestScrubStoredCredentialsAcceptsTheCleanRemote(t *testing.T) {
	requireGit(t)

	repo := filepath.Join(t.TempDir(), "alpha.git")
	git(t, filepath.Dir(repo), "init", "--bare", repo)
	git(t, repo, "remote", "add", "origin", "https://example.com/acme/alpha.git")

	if clean := scrubStoredCredentials(repo, "https://example.com/acme/alpha.git"); !clean {
		t.Error("the clean platform remote was not accepted")
	}
}

func TestScrubStoredCredentialsNeverTouchesAnEnclosingRepository(t *testing.T) {
	requireGit(t)

	outer := t.TempDir()
	git(t, outer, "init", outer)
	git(t, outer, "remote", "add", "origin", "https://alice:s3cret@example.com/acme/outer.git")

	inner := filepath.Join(outer, "backups", "alpha.git")
	if err := os.MkdirAll(inner, 0o755); err != nil {
		t.Fatal(err)
	}

	if clean := scrubStoredCredentials(inner, "https://example.com/acme/alpha.git"); clean {
		t.Error("a directory that is not a repository was reported as clean")
	}

	if got := git(t, outer, "config", "--get", "remote.origin.url"); got != "https://alice:s3cret@example.com/acme/outer.git" {
		t.Errorf("the enclosing repository's remote was changed to %q", got)
	}
}

func TestRunGitMasksTokensAndExplainsFailures(t *testing.T) {
	InitTokenManager([]string{"s3cret"})
	t.Cleanup(func() { tokenManager = nil })

	output, err := runGit(exec.Command("sh", "-c", "echo 'fatal: could not read https://alice:s3cret@example.com'; exit 128"))
	if err == nil {
		t.Fatal("runGit returned no error for a failing command")
	}
	if strings.Contains(output, "s3cret") || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("the token leaked: output %q, error %q", output, err)
	}
	if !strings.Contains(err.Error(), "fatal: could not read") {
		t.Errorf("the error does not say why git failed: %q", err)
	}
}
