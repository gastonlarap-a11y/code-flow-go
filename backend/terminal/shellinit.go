package terminal

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// The scripts are named without their leading dot — embed skips dotfiles unless told otherwise —
// and written with it, because zsh looks for `.zshrc`, not `zshrc`.
//
//go:embed shellinit
var shellInitFiles embed.FS

// integrationScripts is where each embedded script is written, relative to the integration
// directory.
var integrationScripts = map[string]string{
	"shellinit/zshenv":   "zsh/.zshenv",
	"shellinit/zprofile": "zsh/.zprofile",
	"shellinit/zshrc":    "zsh/.zshrc",
	"shellinit/bashrc":   "bash/bashrc",
}

// integrationDir writes the shell integration scripts once per registry and returns where.
//
// A temporary directory rather than one under ~/CodeFlow: the scripts belong to this binary's
// version, and a directory that outlived it would hand an upgraded app's shells an old script.
type integrationDir struct {
	mu  sync.Mutex
	dir string
}

func (d *integrationDir) path() (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.dir != "" {
		return d.dir, nil
	}

	dir, err := os.MkdirTemp("", "codeflow-shell-")
	if err != nil {
		return "", fmt.Errorf("create the shell integration directory: %w", err)
	}
	for source, target := range integrationScripts {
		content, err := shellInitFiles.ReadFile(source)
		if err != nil {
			return "", fmt.Errorf("read the embedded %s: %w", source, err)
		}
		destination := filepath.Join(dir, filepath.FromSlash(target))
		if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
			return "", fmt.Errorf("create %s: %w", filepath.Dir(destination), err)
		}
		if err := os.WriteFile(destination, content, 0o600); err != nil {
			return "", fmt.Errorf("write %s: %w", destination, err)
		}
	}
	d.dir = dir
	return dir, nil
}

func (d *integrationDir) remove() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.dir != "" {
		// Best effort at shutdown: the OS clears its temporary directory eventually anyway.
		_ = os.RemoveAll(d.dir)
		d.dir = ""
	}
}

// withIntegration rewrites a shell's arguments and environment so it loads the integration
// (AGT-005), and reports whether this shell has one.
//
// zsh and bash only. Any other shell — fish, nu, a custom $SHELL — runs exactly as it would
// without the integration, and the session's state falls back to timing alone.
//
// The variables added name directories and a flag; none is a credential, so SEC-007's rule for
// child environments holds, as it does for TERM.
func withIntegration(shell Shell, env []string, dir string) (Shell, []string, bool) {
	name := strings.TrimSuffix(strings.ToLower(filepath.Base(shell.Path)), ".exe")
	switch name {
	case "zsh":
		userDir := os.Getenv("ZDOTDIR")
		if userDir == "" {
			userDir, _ = os.UserHomeDir() // empty when unknown: the scripts then source nothing
		}
		env = append(env, "ZDOTDIR="+filepath.Join(dir, "zsh"), "CODEFLOW_USER_ZDOTDIR="+userDir)
		return shell, env, true
	case "bash":
		// A login shell ignores --init-file, so the login is asked for through the script instead.
		if slices.Contains(shell.Args, "--login") || slices.Contains(shell.Args, "-l") {
			env = append(env, "CODEFLOW_LOGIN=1")
		}
		rewritten := Shell{Path: shell.Path, Args: []string{"--init-file", filepath.Join(dir, "bash", "bashrc"), "-i"}}
		return rewritten, env, true
	default:
		return shell, env, false
	}
}
