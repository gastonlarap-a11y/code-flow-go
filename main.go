// CoraFlow — a code review and API workbench.
//
// One Go binary hosting a Wails v3 window, replacing the Electron shell and the .NET sidecar of
// CodeFlow 2.x. This file is composition only: it builds the pieces in dependency order, hands
// them to each other, and starts the application. Anything with a decision in it belongs in a
// package, where it can be tested without a window.
package main

import (
	"context"
	"embed"
	"os"
	"path/filepath"

	"github.com/gastonlarap-a11y/coraflow/backend/ai"
	"github.com/gastonlarap-a11y/coraflow/backend/app"
	"github.com/gastonlarap-a11y/coraflow/backend/archify"
	"github.com/gastonlarap-a11y/coraflow/backend/bridge"
	"github.com/gastonlarap-a11y/coraflow/backend/codemap"
	"github.com/gastonlarap-a11y/coraflow/backend/desktop"
	"github.com/gastonlarap-a11y/coraflow/backend/diagnostics"
	"github.com/gastonlarap-a11y/coraflow/backend/files"
	"github.com/gastonlarap-a11y/coraflow/backend/git"
	"github.com/gastonlarap-a11y/coraflow/backend/platform"
	"github.com/gastonlarap-a11y/coraflow/backend/repomap"
	"github.com/gastonlarap-a11y/coraflow/backend/security"
	"github.com/gastonlarap-a11y/coraflow/backend/shared/safego"
	"github.com/gastonlarap-a11y/coraflow/backend/storage"
	"github.com/gastonlarap-a11y/coraflow/backend/terminal"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// assets is the built renderer. `all:` so Vite's hashed asset directories — whose names begin with
// an underscore in some plugins — are not silently skipped by go:embed's default exclusion rules.
//
// frontend/dist is gitignored except for a placeholder index.html, which exists so this line
// compiles on a clean clone: without the directory, `go test ./...` fails before any test runs.
//
//go:embed all:frontend/dist
var assets embed.FS

// version is set by the build: -ldflags "-X main.version=3.0.0". The default matches what the 2.x
// core answered when it was started without --app-version, so the updater's "am I current?" logic
// sees the same shape in a development build as it did before.
var version = "0.0.0"

func main() {
	// Before anything else: a smoke test must not open a window, create directories or touch the
	// user's data. It answers "is this binary viable on this machine?" and exits.
	if len(os.Args) > 1 && os.Args[1] == "--smoke-test" {
		os.Exit(app.RunSmokeTest(app.DefaultProbes()))
	}
	// Same rule for the code map's MCP server (CODEMAP-015): an AI run CoraFlow started launches
	// this binary to ask the map questions, and it must serve stdio and nothing else — no window, no
	// single-instance lock, no write into the user's data.
	if len(os.Args) > 1 && os.Args[1] == codemap.MCPCommand {
		// The file index reads the cache the app keeps, and never writes one (REPOMAP-010).
		maps := repomap.NewReadOnlyService(repomap.CacheDir(platform.DefaultPaths().Base()))
		// Started from an agent console, it also carries the tools the agent declares its state
		// with (AGT-022); the console's folder is in the environment the agent inherited.
		declare := codemap.MCPExtension{}
		if tools := terminal.AgentTools(os.Getenv(terminal.SessionEnv)); tools != nil {
			declare = codemap.MCPExtension{Instructions: terminal.AgentToolsInstructions, Tools: tools}
		}
		os.Exit(codemap.RunMCP(context.Background(), os.Args[2:], version, maps, declare, os.Stdin, os.Stdout, os.Stderr))
	}

	// And for an agent console's hooks (AGT-021): the agent runs this binary at each step of its
	// turn to say what it is doing, so it has to record the event and be gone.
	if len(os.Args) > 1 && os.Args[1] == terminal.HookCommand {
		os.Exit(terminal.RunHook(os.Args[2:], os.Stdin, os.Stdout, git.FollowBaseForAgent))
	}

	// And for its status line (AGT-049): how full the conversation is, recorded the same way.
	if len(os.Args) > 1 && os.Args[1] == terminal.StatusCommand {
		os.Exit(terminal.RunStatus(os.Args[2:], os.Stdin))
	}

	paths := platform.DefaultPaths()
	// 4.0.0 renamed the app and its data folder: the old folder moves before anything — the logs
	// included — writes under the new one (BOOT-033). A refusal is reported by the storage stage.
	move, moveErr := platform.MigrateLegacyBase(platform.LegacyPaths(), paths, platform.LegacyRunning)
	shellLog := diagnostics.NewShellLog(paths.Logs())
	errorLog := diagnostics.NewErrorLog(paths.Logs())
	startupLog := diagnostics.NewStartupLog(paths.Logs())

	// Every recovered goroutine panic goes to the same two files a command failure does, so one
	// log tells the whole story (§3.8, BOOT-035).
	safego.SetHandler(func(r safego.Recovered) {
		shellLog.Error("[shell] " + r.String())
		errorLog.Record("goroutine/"+r.Name, recoveredError{r})
	})

	// First line of every session. A support log that does not say which build wrote it is a log
	// whose every other line has to be guessed at, and this one costs nothing.
	shellLog.Info("[shell] CoraFlow " + version + " starting")
	switch {
	case move.Moved:
		shellLog.Info("[shell] moved " + move.From + " to " + move.To)
	case move.Kept:
		shellLog.Info("[shell] " + move.From + " left in place: " + move.To + " holds data of its own")
	}
	if move.Aside != "" {
		shellLog.Info("[shell] put a start's leftovers aside at " + move.Aside)
	}

	// macOS only, and before anything is spawned: a GUI app inherits launchd's PATH, not the
	// user's, so git and every AI CLI would be missing.
	platform.ApplyLoginShellPath(shellLog)

	// The storage stage opens the database and runs every migration. A failure here is reported
	// rather than fatal, unlike 2.x: the window still opens and says what went wrong, which is a
	// great deal more useful than a process that exits before anyone sees why (BOOT-032).
	var db *storage.DB
	state := app.RunStages(paths, startupLog, func() error {
		if moveErr != nil {
			return moveErr
		}
		opened, err := storage.Open(context.Background(), paths.Database())
		if err != nil {
			return err
		}
		db = opened
		app.SettleBaseMove(context.Background(), opened, move,
			func(note string) { shellLog.Info("[shell] " + note) }, func(note string) { shellLog.Error("[shell] " + note) })
		return nil
	})
	if state.Failed() {
		shellLog.Error("[shell] " + state.Detail)
	}

	emitter := desktop.NewEmitter()
	opener := desktop.NewOpener()
	watchers := files.NewWatcherRegistry(emitter)
	terminals := terminal.NewRegistry(emitter)
	// Without its own path the consoles still open; their state is read from the output (AGT-004).
	if executable, err := os.Executable(); err == nil {
		terminals.EnableAgentHooks(executable, filepath.Join(paths.Base(), "agents", "hooks"))
	} else {
		shellLog.Error("[shell] agent hooks off: " + err.Error())
	}
	// An agent console's worktree follows the branch it was made from (AGT-041).
	terminals.FollowBase(git.FollowBaseForAgent)
	// Without the home an Antigravity console still opens; it is resumed and held as agy decides.
	if home, err := os.UserHomeDir(); err == nil {
		terminals.UseAntigravityHome(terminal.AntigravityHome(home))
		terminals.UseClaudeProjects(terminal.ClaudeProjects(home))
	}
	aiRuns := ai.NewRunRegistry(emitter, 0)

	// The feature wiring lives in app.BuildRegistry so the contract test can inspect the real
	// registry rather than a second copy of this list.
	registry, noteFailure := app.BuildRegistry(app.Deps{
		Paths:       paths,
		Version:     version,
		Emitter:     emitter,
		DB:          db,
		Credentials: security.NewStore(),
		Opener:      opener,
		Watchers:    watchers,
		Terminals:   terminals,
		AIRuns:      aiRuns,
	})

	host := desktop.NewHostService(state, paths)
	shell := desktop.New(desktop.Options{ShellLog: shellLog, Paths: paths, State: state, Host: host})

	wailsApp := application.New(application.Options{
		Name:        "CoraFlow",
		Description: "Code, Orchestration, Requests & Agents",
		Services: []application.Service{
			// Two observers on one failure: the error log records it, and the usage indicator
			// notices the ones that mean "out of quota" so it can learn that provider's ceiling
			// (USAGE-006). Composition is what joins them; neither package knows the other.
			application.NewService(bridge.NewService(registry, func(method string, err error) {
				errorLog.Record(method, err)
				noteFailure(method, err)
			})),
			application.NewService(host),
		},
		// The viewer's rendered Archify pages are served beside the renderer, each under a policy
		// of its own (ARCHIFY-004); every other request reaches the asset server untouched.
		Assets: application.AssetOptions{
			Handler:    application.AssetFileServerFS(assets),
			Middleware: archify.ViewerMiddleware(archify.ViewDir(paths.Base())),
		},

		// Closing the last window hides it; only a named quit exits (BOOT-007).
		Mac:     application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: false},
		Windows: application.WindowsOptions{DisableQuitOnLastWindowClosed: true},

		SingleInstance: &application.SingleInstanceOptions{
			UniqueID:               security.Service, // the bundle identifier and keychain service too (SEC-001)
			OnSecondInstanceLaunch: func(application.SecondInstanceData) { shell.ShowMain() },
		},

		// Wails' own handler would quit without naming anything; BOOT-036 requires every exit to
		// say who asked.
		DisableDefaultSignalHandler: true,
		ShouldQuit:                  shell.LogExternalQuit,

		// Closing the database checkpoints the write-ahead log. Without it the .db file on disk
		// can be missing entire tables — measured on a real 2.7.1 install, whose bare .db did not
		// contain `workspaces` at all — which is how a backup taken behind the app's back turns
		// out to be almost empty.
		OnShutdown: func() {
			// Before the database, because a watcher firing during shutdown would have the
			// renderer ask for a status read against a closing connection. The terminals go with
			// them: a shell left running is a process the user cannot see and did not keep.
			watchers.StopAll()
			terminals.CloseAll()
			// An AI run left alive keeps a CLI — and its model call — running and billing after
			// the window is gone.
			aiRuns.CancelAll()

			if db != nil {
				if err := db.Close(); err != nil {
					shellLog.Error("[shell] closing the database: " + err.Error())
				}
			}
			shellLog.Info("[shell] shutdown complete")
		},
	})

	emitter.Bind(wailsApp)
	opener.Bind(wailsApp)
	shell.Install(wailsApp)

	if err := wailsApp.Run(); err != nil {
		shellLog.Error("[shell] run failed: " + err.Error())
		os.Exit(1)
	}
}

// recoveredError adapts a recovered panic to the error the log expects. It is here rather than in
// safego because safego must not depend on how a particular application reports.
type recoveredError struct{ r safego.Recovered }

func (e recoveredError) Error() string { return e.r.String() }
