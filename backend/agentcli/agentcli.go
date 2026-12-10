// Package agentcli keeps the agents' CLIs up to date (CLI-001…CLI-007).
//
// The person installs claude, codex, agy or opencode themselves; this finds which installer each
// came from, reads the version it runs and the latest one published, and updates it with that same
// installer. It is the one named exception to Requirements' "the app never installs anything"
// (21-requirements.md): it never installs a CLI that is not there, and never switches installers.
package agentcli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Where a CLI was installed from, read from the path its binary resolves to (CLI-002).
const (
	MethodNpm         = "npm"
	MethodBrewCask    = "brew-cask"
	MethodBrewFormula = "brew-formula"
	MethodNative      = "native"
)

const (
	versionTimeout = 10 * time.Second
	feedTimeout    = 60 * time.Second
	updateTimeout  = 10 * time.Minute
	// outputTail is how much of an installer's output an update reports when it fails.
	outputTail = 600
)

// CLI is one agent CLI this package knows how to keep current.
type CLI struct {
	ID   string
	Name string
	// Binary is the name looked up on the search path.
	Binary string
	// Package is its npm package: where an npm install updates from, and the published version for
	// any install of a CLI whose releases are numbered the same everywhere (claude, codex, opencode).
	Package string
	// SelfUpdate is the CLI's own update subcommand, for a native install. Empty: it has none.
	SelfUpdate []string
	// SelfUpdating says the CLI's native install updates itself in the background (its vendor's
	// documentation), so a newer version may appear without this package doing anything.
	SelfUpdating bool
}

// CLIs are the agents' CLIs, in the order Settings lists them. The update subcommands were read
// from each CLI's `--help` (claude 2.1, codex 0.153, agy 1.5); opencode documents none.
var CLIs = []CLI{
	{ID: "claude", Name: "Claude Code", Binary: "claude", Package: "@anthropic-ai/claude-code",
		SelfUpdate: []string{"update"}, SelfUpdating: true},
	{ID: "codex", Name: "Codex", Binary: "codex", Package: "@openai/codex", SelfUpdate: []string{"update"}},
	{ID: "agy", Name: "Antigravity", Binary: "agy", SelfUpdate: []string{"update"}, SelfUpdating: true},
	{ID: "opencode", Name: "opencode", Binary: "opencode", Package: "opencode-ai"},
}

// Status is what is known of one CLI.
type Status struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Installed bool    `json:"installed"`
	Path      string  `json:"path"`
	Method    string  `json:"method"`
	Version   string  `json:"version"`
	Latest    *string `json:"latest"`
	Outdated  bool    `json:"outdated"`
	// SelfUpdating: the install updates itself; CodeFlow still notices when it did.
	SelfUpdating bool `json:"self_updating"`
	// CanUpdate: there is a command to update this install.
	CanUpdate bool `json:"can_update"`
	// OtherInstalls are other copies of the same CLI on the search path, each a different install
	// from Path (CLI-007): a shell that orders its path differently runs one of those, so what is
	// read and updated here may not be what a console runs. Never nil.
	OtherInstalls []string `json:"other_installs"`
}

// Result is what an update did.
type Result struct {
	ID      string  `json:"id"`
	Before  string  `json:"before"`
	After   string  `json:"after"`
	OK      bool    `json:"ok"`
	Message *string `json:"message"`
}

// Runner runs a program and answers its combined output.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// Service finds, reads and updates the CLIs. Its fields are what tests replace.
type Service struct {
	// Find resolves a binary name to an absolute path (ai.FindOnPath).
	Find func(binary string) (string, bool)
	// Resolve follows symlinks, so a shim on the search path names the install behind it.
	Resolve func(path string) (string, error)
	// All answers every place a binary is found on the search path, the one Find answers first
	// (ai.FindAllOnPath). Nil: no other install is looked for.
	All func(binary string) []string
	Run Runner
	// Registry is the npm registry's base URL.
	Registry string
	HTTP     *http.Client
	// Updated is told a binary changed, so anything caching its version forgets it.
	Updated func()

	mu sync.Mutex
}

// ErrUnknownCLI is an id this package does not know.
var ErrUnknownCLI = errors.New("unknown agent CLI")

// ErrCannotUpdate is a CLI with no update command for the way it was installed.
var ErrCannotUpdate = errors.New("no update command for this install")

// Statuses reads every CLI. A missing one is reported as not installed; nothing here fails.
func (s *Service) Statuses(ctx context.Context) []Status {
	out := make([]Status, 0, len(CLIs))
	for _, cli := range CLIs {
		out = append(out, s.status(ctx, cli))
	}
	return out
}

func (s *Service) status(ctx context.Context, cli CLI) Status {
	st := Status{ID: cli.ID, Name: cli.Name, OtherInstalls: []string{}}
	path, found := s.Find(cli.Binary)
	if !found {
		return st
	}
	st.Installed = true
	st.Path = path
	real := path
	if resolved, err := s.Resolve(path); err == nil {
		real = resolved
	}
	st.OtherInstalls = s.otherInstalls(cli.Binary, real)
	st.Method = methodOf(real)
	st.SelfUpdating = cli.SelfUpdating && st.Method == MethodNative
	st.CanUpdate = updateCommand(cli, st.Method, path, real, s.Find) != nil
	st.Version = s.version(ctx, path)
	if latest := s.latest(ctx, cli, st.Method, real, st.Version); latest != "" {
		st.Latest = &latest
		st.Outdated = st.Version != "" && newer(latest, st.Version)
	}
	return st
}

// otherInstalls are the places binary is found that are not the install at real (CLI-007): each
// resolved, so a second shim onto the same install is not counted, and each install named once by
// the path it was found at. Never nil.
func (s *Service) otherInstalls(binary, real string) []string {
	others := []string{}
	if s.All == nil {
		return others
	}
	seen := map[string]bool{real: true}
	for _, path := range s.All(binary) {
		resolved := path
		if r, err := s.Resolve(path); err == nil {
			resolved = r
		}
		if seen[resolved] {
			continue
		}
		seen[resolved] = true
		others = append(others, path)
	}
	return others
}

// Update runs the update for one CLI with the installer it came from. One at a time: two installers
// writing the same global folder at once is how an install ends up half-written.
func (s *Service) Update(ctx context.Context, id string) (Result, error) {
	cli, ok := lookup(id)
	if !ok {
		return Result{}, fmt.Errorf("%w: %s", ErrUnknownCLI, id)
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	path, found := s.Find(cli.Binary)
	if !found {
		return Result{}, fmt.Errorf("%w: %s is not installed", ErrCannotUpdate, cli.Name)
	}
	real := path
	if resolved, err := s.Resolve(path); err == nil {
		real = resolved
	}
	command := updateCommand(cli, methodOf(real), path, real, s.Find)
	if command == nil {
		return Result{}, fmt.Errorf("%w: %s", ErrCannotUpdate, cli.Name)
	}

	result := Result{ID: id, Before: s.version(ctx, path)}
	runCtx, cancel := context.WithTimeout(ctx, updateTimeout)
	defer cancel()
	out, err := s.Run(runCtx, command[0], command[1:]...)
	if s.Updated != nil {
		s.Updated()
	}
	result.After = s.version(ctx, path)
	if err != nil {
		message := tail(strings.TrimSpace(string(out)))
		if message == "" {
			message = err.Error()
		}
		result.Message = &message
		return result, nil
	}
	result.OK = true
	return result, nil
}

func lookup(id string) (CLI, bool) {
	for _, cli := range CLIs {
		if cli.ID == id {
			return cli, true
		}
	}
	return CLI{}, false
}

// methodOf tells the installer from where the binary really lives.
func methodOf(real string) string {
	slashed := filepath.ToSlash(real)
	switch {
	case strings.Contains(slashed, "/node_modules/"):
		return MethodNpm
	case strings.Contains(slashed, "/Caskroom/"):
		return MethodBrewCask
	case strings.Contains(slashed, "/Cellar/"):
		return MethodBrewFormula
	default:
		return MethodNative
	}
}

// brewName is the cask or formula a Homebrew path belongs to: the folder after Caskroom/Cellar.
func brewName(real string) string {
	parts := strings.Split(filepath.ToSlash(real), "/")
	for i, part := range parts {
		if (part == "Caskroom" || part == "Cellar") && i+1 < len(parts) {
			return parts[i+1]
		}
	}
	return ""
}

// updateCommand is the program and arguments that update this install, or nil.
func updateCommand(cli CLI, method, path, real string, find func(string) (string, bool)) []string {
	switch method {
	case MethodNpm:
		// The npm beside the binary first: `npm install -g` writes into the prefix of the npm that
		// runs it, and with two Node installs the first npm on the path may belong to the other one
		// — the update would then land in an install nobody asked about (CLI-007).
		npm, ok := find(filepath.Join(filepath.Dir(path), "npm"))
		if !ok {
			npm, ok = find("npm")
		}
		if !ok || cli.Package == "" {
			return nil
		}
		// The form Claude Code's setup page gives; `npm update -g` is the one it says to avoid.
		return []string{npm, "install", "-g", cli.Package + "@latest"}
	case MethodBrewCask, MethodBrewFormula:
		brew, ok := find("brew")
		name := brewName(real)
		if !ok || name == "" {
			return nil
		}
		if method == MethodBrewCask {
			return []string{brew, "upgrade", "--cask", name}
		}
		return []string{brew, "upgrade", name}
	default:
		if len(cli.SelfUpdate) == 0 {
			return nil
		}
		return append([]string{path}, cli.SelfUpdate...)
	}
}

var versionPattern = regexp.MustCompile(`\d+\.\d+(?:\.\d+)?`)

// version asks the CLI itself, uncached: after an update the answer is the point.
func (s *Service) version(ctx context.Context, path string) string {
	ctx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()
	out, err := s.Run(ctx, path, "--version")
	if err != nil && len(out) == 0 {
		return ""
	}
	return versionPattern.FindString(string(out))
}

// latest is the newest version this install can move to, or "" when nothing says.
func (s *Service) latest(ctx context.Context, cli CLI, method, real, current string) string {
	if method == MethodBrewCask || method == MethodBrewFormula {
		return s.brewLatest(ctx, method, real, current)
	}
	if cli.Package == "" {
		return ""
	}
	return s.npmLatest(ctx, cli.Package)
}

// brewLatest asks Homebrew, which is what an upgrade installs from: the npm registry can be a few
// hours ahead of a cask, and an update that cannot move would be retried for nothing.
func (s *Service) brewLatest(ctx context.Context, method, real, current string) string {
	brew, ok := s.Find("brew")
	name := brewName(real)
	if !ok || name == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, feedTimeout)
	defer cancel()
	args := []string{"outdated", "--json=v2"}
	if method == MethodBrewCask {
		args = append(args, "--cask")
	}
	out, err := s.Run(ctx, brew, append(args, name)...)
	if err != nil && len(out) == 0 {
		return ""
	}
	var report struct {
		Formulae []brewEntry `json:"formulae"`
		Casks    []brewEntry `json:"casks"`
	}
	if json.Unmarshal(out, &report) != nil {
		return ""
	}
	for _, entry := range append(report.Formulae, report.Casks...) {
		if entry.Name == name {
			return entry.CurrentVersion
		}
	}
	// Not outdated: what runs is the latest Homebrew has. Read from the CLI rather than from the
	// path's version folder, which a symlink may still name after an upgrade.
	return current
}

type brewEntry struct {
	Name           string `json:"name"`
	CurrentVersion string `json:"current_version"`
}

// npmLatest reads the `latest` tag from the npm registry. No credentials: it is public.
func (s *Service) npmLatest(ctx context.Context, pkg string) string {
	ctx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(s.Registry, "/")+"/"+pkg+"/latest", nil)
	if err != nil {
		return ""
	}
	response, err := s.HTTP.Do(request)
	if err != nil {
		return ""
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return ""
	}
	var body struct {
		Version string `json:"version"`
	}
	if json.NewDecoder(response.Body).Decode(&body) != nil {
		return ""
	}
	return versionPattern.FindString(body.Version)
}

// newer reports whether a is a later version than b, comparing up to three numeric parts.
func newer(a, b string) bool {
	pa, pb := parts(a), parts(b)
	for i := range 3 {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	return false
}

func parts(version string) [3]int {
	var out [3]int
	for i, part := range strings.SplitN(versionPattern.FindString(version), ".", 3) {
		n, err := strconv.Atoi(part)
		if err != nil {
			return out
		}
		out[i] = n
	}
	return out
}

func tail(text string) string {
	if runes := []rune(text); len(runes) > outputTail {
		return "…" + string(runes[len(runes)-outputTail:])
	}
	return text
}
