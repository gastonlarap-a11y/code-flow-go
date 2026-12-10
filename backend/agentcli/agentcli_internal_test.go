package agentcli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeMachine is a machine with some CLIs installed: where each binary sits, what it says its
// version is, and what Homebrew answers. Every program run is recorded.
type fakeMachine struct {
	mu       sync.Mutex
	paths    map[string]string   // binary → path on the search path
	real     map[string]string   // path → where it really lives
	versions map[string]string   // path → `--version` output
	brew     string              // `brew outdated --json=v2` output
	fail     map[string]string   // program → output of a failing run
	all      map[string][]string // binary → every place it is found, in search order
	ran      [][]string
	// onRun lets an update change what the next `--version` answers.
	onRun func(name string, args []string)
}

func (m *fakeMachine) service(registry string) *Service {
	return &Service{
		Find: func(binary string) (string, bool) {
			path, ok := m.paths[binary]
			if !ok {
				return binary, false
			}
			return path, true
		},
		Resolve: func(path string) (string, error) {
			if real, ok := m.real[path]; ok {
				return real, nil
			}
			return path, nil
		},
		All: func(binary string) []string { return m.all[binary] },
		Run: func(_ context.Context, name string, args ...string) ([]byte, error) {
			m.mu.Lock()
			defer m.mu.Unlock()
			m.ran = append(m.ran, append([]string{name}, args...))
			if len(args) == 1 && args[0] == "--version" {
				return []byte(m.versions[name]), nil
			}
			if len(args) > 0 && args[0] == "outdated" {
				return []byte(m.brew), nil
			}
			if out, ok := m.fail[name]; ok {
				return []byte(out), errors.New("exit status 1")
			}
			if m.onRun != nil {
				m.onRun(name, args)
			}
			return nil, nil
		},
		Registry: registry,
		HTTP:     http.DefaultClient,
	}
}

func (m *fakeMachine) ranWith(prefix string) [][]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out [][]string
	for _, run := range m.ran {
		if run[0] == prefix && (len(run) < 2 || run[1] != "--version") {
			out = append(out, run)
		}
	}
	return out
}

// registry answers the npm registry's `/<pkg>/latest` with the versions given.
func registry(t *testing.T, latest map[string]string) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pkg := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), "/latest")
		version, ok := latest[pkg]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = fmt.Fprintf(w, `{"name":%q,"version":%q}`, pkg, version)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func statusOf(t *testing.T, statuses []Status, id string) Status {
	t.Helper()
	for _, st := range statuses {
		if st.ID == id {
			return st
		}
	}
	t.Fatalf("no status for %s", id)
	return Status{}
}

func TestTheInstallerIsReadFromWhereTheBinaryLives(t *testing.T) {
	tests := []struct{ path, method, brew string }{
		{"/opt/homebrew/lib/node_modules/@anthropic-ai/claude-code/bin/claude.exe", MethodNpm, ""},
		{"/opt/homebrew/Caskroom/codex/0.153.2/bin/codex", MethodBrewCask, "codex"},
		{"/opt/homebrew/Cellar/opencode/1.2.0/bin/opencode", MethodBrewFormula, "opencode"},
		{"/Users/me/.local/bin/agy", MethodNative, ""},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			assert.Equal(t, tt.method, methodOf(tt.path))
			assert.Equal(t, tt.brew, brewName(tt.path))
		})
	}
}

func TestVersionsCompareByNumberNotByText(t *testing.T) {
	assert.True(t, newer("0.175.0", "0.153.2"))
	assert.True(t, newer("2.1.10", "2.1.9"))
	assert.False(t, newer("2.1.337", "2.1.337"))
	assert.False(t, newer("1.4", "1.5.27"))
}

func TestEachCLIIsReportedWithItsVersionAndTheLatestItsInstallerOffers(t *testing.T) {
	m := &fakeMachine{
		paths: map[string]string{
			"claude": "/opt/homebrew/bin/claude",
			"codex":  "/opt/homebrew/bin/codex",
			"agy":    "/Users/me/.local/bin/agy",
			"npm":    "/opt/homebrew/bin/npm",
			"brew":   "/opt/homebrew/bin/brew",
		},
		real: map[string]string{
			"/opt/homebrew/bin/claude": "/opt/homebrew/lib/node_modules/@anthropic-ai/claude-code/bin/claude.exe",
			"/opt/homebrew/bin/codex":  "/opt/homebrew/Caskroom/codex/0.153.2/bin/codex",
		},
		versions: map[string]string{
			"/opt/homebrew/bin/claude": "2.1.337 (Claude Code)\n",
			"/opt/homebrew/bin/codex":  "codex-cli 0.153.2\n",
			"/Users/me/.local/bin/agy": "1.5.27\n",
		},
		brew: `{"formulae":[],"casks":[{"name":"codex","installed_versions":["0.153.2"],"current_version":"0.174.0"}]}`,
	}
	// The registry is ahead of the cask: Homebrew's answer wins for a brew install.
	url := registry(t, map[string]string{"@anthropic-ai/claude-code": "2.1.337", "@openai/codex": "0.175.0"})

	statuses := m.service(url).Statuses(t.Context())

	require.Len(t, statuses, len(CLIs))
	claude := statusOf(t, statuses, "claude")
	assert.Equal(t, MethodNpm, claude.Method)
	assert.Equal(t, "2.1.337", claude.Version)
	assert.False(t, claude.Outdated)
	assert.False(t, claude.SelfUpdating, "an npm install is updated here, not by its own updater")
	assert.True(t, claude.CanUpdate)

	codex := statusOf(t, statuses, "codex")
	assert.Equal(t, MethodBrewCask, codex.Method)
	assert.Equal(t, "0.153.2", codex.Version)
	require.NotNil(t, codex.Latest)
	assert.Equal(t, "0.174.0", *codex.Latest)
	assert.True(t, codex.Outdated)

	agy := statusOf(t, statuses, "agy")
	assert.Equal(t, MethodNative, agy.Method)
	assert.Equal(t, "1.5.27", agy.Version)
	assert.Nil(t, agy.Latest, "agy publishes no latest version")
	assert.True(t, agy.SelfUpdating)
	assert.True(t, agy.CanUpdate)

	opencode := statusOf(t, statuses, "opencode")
	assert.False(t, opencode.Installed)
	assert.Nil(t, opencode.Latest)
}

func TestABrewInstallThatIsNotOutdatedIsAtTheLatest(t *testing.T) {
	m := &fakeMachine{
		paths: map[string]string{"codex": "/b/codex", "brew": "/b/brew"},
		// The path still names the version it was installed as; what runs is what counts.
		real:     map[string]string{"/b/codex": "/opt/homebrew/Caskroom/codex/0.153.2/bin/codex"},
		versions: map[string]string{"/b/codex": "codex-cli 0.175.0\n"},
		brew:     `{"formulae":[],"casks":[]}`,
	}

	codex := statusOf(t, m.service(registry(t, nil)).Statuses(t.Context()), "codex")

	require.NotNil(t, codex.Latest)
	assert.Equal(t, "0.175.0", *codex.Latest)
	assert.False(t, codex.Outdated)
}

func TestAnUpdateUsesTheInstallerTheCLICameFrom(t *testing.T) {
	tests := []struct {
		name string
		id   string
		real string
		want []string
	}{
		{"npm", "claude", "/opt/homebrew/lib/node_modules/@anthropic-ai/claude-code/bin/claude.exe",
			[]string{"/b/npm", "install", "-g", "@anthropic-ai/claude-code@latest"}},
		{"brew cask", "codex", "/opt/homebrew/Caskroom/codex/0.153.2/bin/codex",
			[]string{"/b/brew", "upgrade", "--cask", "codex"}},
		{"brew formula", "opencode", "/opt/homebrew/Cellar/opencode/1.2.0/bin/opencode",
			[]string{"/b/brew", "upgrade", "opencode"}},
		{"native", "agy", "/Users/me/.local/bin/agy", []string{"/b/agy", "update"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bin := "/b/" + tt.id
			m := &fakeMachine{
				paths:    map[string]string{tt.id: bin, "npm": "/b/npm", "brew": "/b/brew"},
				real:     map[string]string{bin: tt.real},
				versions: map[string]string{bin: "1.0.0\n"},
			}
			m.onRun = func(string, []string) { m.versions[bin] = "1.1.0\n" }
			forgot := false
			service := m.service(registry(t, nil))
			service.Updated = func() { forgot = true }

			result, err := service.Update(t.Context(), tt.id)

			require.NoError(t, err)
			assert.True(t, result.OK)
			assert.Equal(t, "1.0.0", result.Before)
			assert.Equal(t, "1.1.0", result.After)
			assert.True(t, forgot, "the cached engine versions are forgotten")
			var ran [][]string
			for _, run := range m.ran {
				if len(run) < 2 || run[1] != "--version" {
					ran = append(ran, run)
				}
			}
			assert.Equal(t, [][]string{tt.want}, ran)
		})
	}
}

func TestANativeInstallWithNoUpdateCommandIsNotUpdated(t *testing.T) {
	m := &fakeMachine{paths: map[string]string{"opencode": "/Users/me/.opencode/bin/opencode"}}

	_, err := m.service(registry(t, nil)).Update(t.Context(), "opencode")

	require.ErrorIs(t, err, ErrCannotUpdate)
	assert.Empty(t, m.ranWith("/Users/me/.opencode/bin/opencode"))
}

func TestAFailedUpdateSaysWhatTheInstallerPrinted(t *testing.T) {
	m := &fakeMachine{
		paths:    map[string]string{"codex": "/b/codex", "brew": "/b/brew"},
		real:     map[string]string{"/b/codex": "/opt/homebrew/Caskroom/codex/0.153.2/bin/codex"},
		versions: map[string]string{"/b/codex": "codex-cli 0.153.2\n"},
		fail:     map[string]string{"/b/brew": "Error: Download failed"},
	}

	result, err := m.service(registry(t, nil)).Update(t.Context(), "codex")

	require.NoError(t, err)
	assert.False(t, result.OK)
	require.NotNil(t, result.Message)
	assert.Equal(t, "Error: Download failed", *result.Message)
	assert.Equal(t, result.Before, result.After)
}

func TestAnUnknownCLIIsRefused(t *testing.T) {
	_, err := (&fakeMachine{}).service("").Update(t.Context(), "nope")

	require.ErrorIs(t, err, ErrUnknownCLI)
}

// CLI-007: two installs of one CLI on the search path are said, since a console's shell may run
// the one that is not read and updated here.
func TestOtherInstallsOfTheSameCLIAreReported(t *testing.T) {
	const (
		brewShim = "/opt/homebrew/bin/claude"
		brewReal = "/opt/homebrew/lib/node_modules/@anthropic-ai/claude-code/bin/claude.exe"
		miseShim = "/Users/me/.local/share/mise/installs/node/24/bin/claude"
		miseReal = "/Users/me/.local/share/mise/installs/node/24.23.0/lib/node_modules/@anthropic-ai/claude-code/bin/claude.exe"
	)
	machine := &fakeMachine{
		paths:    map[string]string{"claude": brewShim, "codex": "/usr/local/bin/codex"},
		real:     map[string]string{brewShim: brewReal, miseShim: miseReal, "/usr/local/bin/claude": brewReal},
		versions: map[string]string{brewShim: "2.1.341 (Claude Code)", "/usr/local/bin/codex": "codex-cli 0.153.2"},
		all: map[string][]string{
			// The one found, a second shim onto it, and another install — listed twice by a path
			// that names its folder twice.
			"claude": {brewShim, "/usr/local/bin/claude", miseShim, miseShim},
			"codex":  {"/usr/local/bin/codex"},
		},
	}
	statuses := machine.service(registry(t, nil)).Statuses(t.Context())

	assert.Equal(t, []string{miseShim}, statusOf(t, statuses, "claude").OtherInstalls)
	assert.Equal(t, []string{}, statusOf(t, statuses, "codex").OtherInstalls, "one install: an empty list, never null")
	assert.Equal(t, []string{}, statusOf(t, statuses, "agy").OtherInstalls, "not installed: the same")

	t.Run("a service that is not told how to look reports none", func(t *testing.T) {
		service := machine.service(registry(t, nil))
		service.All = nil
		assert.Equal(t, []string{}, statusOf(t, service.Statuses(t.Context()), "claude").OtherInstalls)
	})
}

// CLI-007: an npm install is updated by the npm it belongs to, so the update lands in the install
// that was read and not in another Node's.
func TestAnNpmInstallIsUpdatedByTheNpmBesideIt(t *testing.T) {
	const (
		shim = "/Users/me/.local/share/mise/installs/node/24/bin/claude"
		real = "/Users/me/.local/share/mise/installs/node/24.23.0/lib/node_modules/@anthropic-ai/claude-code/bin/claude.exe"
		own  = "/Users/me/.local/share/mise/installs/node/24/bin/npm"
	)
	claude, ok := lookup("claude")
	require.True(t, ok)
	find := func(known map[string]string) func(string) (string, bool) {
		return func(binary string) (string, bool) {
			path, ok := known[binary]
			return path, ok
		}
	}

	t.Run("its own npm, whatever is first on the path", func(t *testing.T) {
		command := updateCommand(claude, MethodNpm, shim, real, find(map[string]string{own: own, "npm": "/opt/homebrew/bin/npm"}))
		assert.Equal(t, []string{own, "install", "-g", "@anthropic-ai/claude-code@latest"}, command)
	})

	t.Run("the path's npm when none sits beside it", func(t *testing.T) {
		command := updateCommand(claude, MethodNpm, shim, real, find(map[string]string{"npm": "/opt/homebrew/bin/npm"}))
		assert.Equal(t, []string{"/opt/homebrew/bin/npm", "install", "-g", "@anthropic-ai/claude-code@latest"}, command)
	})

	t.Run("no npm at all is no update", func(t *testing.T) {
		assert.Nil(t, updateCommand(claude, MethodNpm, shim, real, find(nil)))
	})
}
