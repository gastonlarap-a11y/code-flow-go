# CoraFlow

**Code, Orchestration, Requests & Agents.**

A desktop code-review and API workbench: pull-request review driven by AI engines, a Git client, a
terminal, an HTTP/WebSocket/MQTT client, a database schema designer and a diagram editor that
stores its drawings as Mermaid, in one window.

Until 4.0.0 it was called CodeFlow, and this repository `code-flow-go`; 4.0.0 renamed both and
moves an existing install's data, credentials and identity across on its first start
(`docs/business-rules/02-bootstrap-platform.md`).

This repository **is CoraFlow**, a rewrite of CodeFlow 2.7.x as a single Go binary hosting a
[Wails v3](https://v3.wails.io) window. It replaced an Electron shell plus a .NET sidecar, and 3.0.0
shipped as a drop-in replacement: it installs over 2.7.x and keeps the same database, the same
keychain entries and the same update feed.

> **Status: shipped.** The rewrite is complete and released — every release since `v3.0.0` has
> been published from here. The Electron/.NET repository, `gastonlarap-a11y/code-flow`, is **deprecated**;
> its 2.7.1 artefacts stay published so an install can be rolled back. All 246 backend commands the
> renderer calls are accounted for: 235 answer, and 11 — the debugger and gRPC — are deferred on
> purpose, exactly as 2.x deferred them.
>
> `docs/` is the authoritative specification of the behaviour. `MIGRATION-GO.md` is
> the record of how the port was done, kept because its measurements and its decisions are still the
> reasons things are the way they are; it is not a plan to follow.
>
> Git no longer goes through libgit2 — every operation is a `git` invocation, so parity is proven
> by tests against real temporary repositories rather than by reasoning about library semantics.
> Three of `MIGRATION-GO.md` §8.6's proposed commands turned out to be wrong when measured, and the
> tests that caught them are in `backend/git`.
>
> Storage has been proven against a real 2.7.1 database: it opens, migrates and leaves the schema
> byte-identical (23 tables, 10 indexes, `integrity_check` clean). Doing that turned up two errors
> in the specification, both now corrected in `docs/business-rules/03-storage.md`: the table count
> was wrong, and the migration call order was missing two steps whose absence would have left four
> columns off every upgraded database.

## Why the rewrite

| | 2.7.1 (Electron + .NET) | 3.0 (Go + Wails) |
|---|---|---|
| Installed size | 440 MB | **56 MB** (measured, macOS arm64: the `.app` bundle `task package:mac` produces) |
| Processes | Electron main + renderer + GPU + utility, plus the .NET core | one |
| Backend languages | TypeScript + C# | Go |
| Renderer | bundled Chromium | the OS webview (WKWebView / WebView2) |

A whole class of defects disappears with the sidecar: the named-pipe address bug, socket errors
ending the app, the "core is down" state and the 64 MiB frame cap all lived in a transport that no
longer exists. The cost is the webview: Electron shipped its own Chromium, so the UI was identical
on both platforms; Wails uses the system's, which is why there is a minimum macOS below.

## What got faster, and what did not

Measured at 3.0.0 by `task parity -- -time`, which sends the same request to the installed 2.7.1
core and to this one and times both. 2.7.1's figure includes one round trip over its unix socket,
because that is what the command cost a user; the other is an in-process call, because there is no
transport left to include. Nothing since has changed the shape of either side, so the table stands
as the comparison it was taken to be.

| Request | 2.7.1 | 3.0 | |
|---|---:|---:|---|
| `list_workspaces` (empty) | 2.39 ms | **82 µs** | 29× |
| `api_load_tree` | 4.42 ms | **229 µs** | 19× |
| `get_setting` (absent) | 233 µs | **35 µs** | 7× |
| an unknown command | 6.95 ms | **1 µs** | — |
| `get_status` | 12.6 ms | **9.7 ms** | 1.3× |
| `list_branches` | 5.67 ms | 8.06 ms | **0.7×** |
| `get_staged_diff` | 1.99 ms | 8.49 ms | **0.2×** |
| `get_working_diff` | 8.05 ms | 22.7 ms | **0.4×** |
| `get_commit_diff` | 748 µs | 14.8 ms | **0.05×** |

**Everything that reads the database or answers from memory is an order of magnitude faster**, and
for one reason: it is a function call now. The transport was most of what those commands cost.

**Everything that touches git is slower**, for the reason named in `backend/git`'s package comment:
this port replaced libgit2 with the `git` command line, so each git read is a process spawn — about
5–7 ms on macOS before git does any work. The fixture these numbers come from holds five files, so
what the git rows measure is almost entirely that fixed cost. On a large repository the work
dominates and the gap should narrow; **that has not been measured**, and until it is, the honest
claim is the narrow one: the port pays a per-command spawn, not that it is slower on real
repositories.

One consequence is worth knowing because it multiplies: `get_working_diff` renders each untracked
file with its own `git diff --no-index`, so a tree with fifty new files spawns fifty processes. It
is correct and it is what makes untracked content appear in the diff at all, but it is linear in
something a user controls.

Cold start, idle memory and a 100 000-file repository are **not** in the table: they need the window
open on each operating system, and they are part of the manual acceptance pass rather than something
this machine can answer alone.

## Installing a published build

The builds are ad-hoc signed and not notarized (§14 D4), so a `.dmg` **downloaded with a browser**
is refused on first launch — every time, on every version, because Gatekeeper evaluates each
quarantined bundle it is set on. `curl` sets no such flag, which is what `scripts/install-macos.sh`
is for:

```sh
curl -fsSL https://raw.githubusercontent.com/gastonlarap-a11y/coraflow/main/scripts/install-macos.sh | bash
```

It resolves the latest release, checks the disk image against the `.sha256` published beside it —
the same digest contract the in-app updater enforces (BOOT-021) — and copies the bundle into
`/Applications`. `CORAFLOW_DMG=<path>` installs from an image you already have, verifying it the
same way. The release workflow smoke-tests it against every image it publishes.

## Requirements

| | Version | Notes |
|---|---|---|
| Go | 1.27.5 | `mise use -g go@1.27.5` |
| wails3 CLI | the `github.com/wailsapp/wails/v3` version in `go.mod` | must match it exactly; the install line below reads it from there |
| Node | 24 | |
| pnpm | 12.25.1 | pinned by `frontend/package.json` |
| git | 2.40+ | a runtime dependency, not just a build one |
| C compiler | clang or gcc | cgo links the tree-sitter grammars (`19-repo-map.md`): the Xcode Command Line Tools on macOS, MinGW-w64 gcc on Windows. The build states `CGO_ENABLED=1`, so a missing compiler fails it instead of producing a map that reads no declaration |
| macOS | **26 (Tahoe) or newer** | Apple stopped patching macOS 14 in September 2026; every supported version ships Safari 26+, which the renderer relies on for CSS anchor positioning, the Popover API and `light-dark()` |
| Windows | 10 or 11 | needs the WebView2 runtime (preinstalled on 11) |

```sh
mise use -g go@1.27.5
go install "github.com/wailsapp/wails/v3/cmd/wails3@$(go list -m -f '{{.Version}}' github.com/wailsapp/wails/v3)"
wails3 doctor          # must be clean before anything else
pnpm -C frontend install --frozen-lockfile
```

golangci-lint needs no install of its own: `task go:check` puts CI's version into `.tools/` the
first time it runs.

**What the features need on a user's machine** is a different list, and the app shows it itself:
**Settings → Requirements** names each program a feature drives (git, Node.js, Go, Archify, an AI
engine), whether this computer has it, and the vendor's command to install it
(`docs/business-rules/21-requirements.md`).

## Commands

Run with `task <name>` (or `wails3 task <name>`, which bundles the runner).

| Command | What it does |
|---|---|
| `task dev` | Hot reload: Go rebuild plus Vite on port 1420 |
| `task build` | Builds the renderer and the binary into `bin/` |
| `task check` | The gate, run locally: GitHub runs no checks |
| `task go:check` | `go vet`, `golangci-lint`, `go test -race`, the goroutine gate and `govulncheck` |
| `task frontend:check` | `pnpm typecheck`, `pnpm lint` (oxlint) and `pnpm test` |
| `task smoke` | Runs the built binary's own environment probes |

`bin/CoraFlow --smoke-test` answers "is this binary viable on this machine?" and exits 0 or 1. Three
probes, the same three 2.x had, each doing the thing rather than checking the library loads:

- **git** — `git --version`, then a repository initialised and read back in a temp directory with an
  isolated `HOME`, which is what a locked-down laptop actually fails;
- **storage** — a database opened and every migration run against it, because `modernc.org/sqlite`
  is SQLite transpiled to Go and its failures are platform-shaped;
- **pty** — a pseudo-terminal allocated and handed back. The terminal has no fallback: if the OS
  refuses, the panel simply never opens.

CI runs it on both operating systems against the binary it just built, and the release workflow runs
it against each installer before uploading — a probe missing here is a class of broken build that
ships.

## Layout

```
main.go              composition only
backend/
  bridge/            the one bound method: Service.Invoke(method, params) → a command registry
  desktop/           the only package that imports Wails: window, tray, menu, quit, dialogs
  app/               start-up stages, the state the window reports, the smoke test
  platform/          paths, the login-shell PATH, transient-network detection, the HTTP client
  diagnostics/       errors.log, startup.log, shell.log, and the redaction they share
  shared/            proc (child processes), safego (goroutines), sentinel (error prefixes)
frontend/            the React 19 renderer, embedded with go:embed
docs/                the specification: 246 commands, 13 events, the storage schema
```

The renderer reaches Go through exactly one file, `frontend/src/lib/bridge/host.ts`, and every
backend command travels through one bound method rather than one binding per command. That is
deliberate — the renderer already owns 246 typed wrappers keyed by command name, and keeping them
untouched is what made a host swap of this size possible. `MIGRATION-GO.md` §3.3 has the reasoning.

## Data locations

CoraFlow reads and writes exactly where 2.7.x did. Both are literal and neither is configurable.

| | Path |
|---|---|
| macOS | `~/CoraFlow` |
| Windows | `C:\CoraFlow` |

Inside it: `coraflow.db` (SQLite), `logs/`, `repos/`, `workspaces/`. A `tickets/` folder left by a
version before 3.46.0 is no longer read and can be deleted. Credentials live in
the macOS keychain or Windows Credential Manager under `com.coraflow.app` (`com.codeflow.app` before 4.0.0, moved across on first read), never in the database.

## Known gaps

- **ESLint does not run; oxlint stands in for it.** typescript-eslint refuses to load against
  TypeScript 7 until 7.1 ships a compiler API (scheduled for November 2026). `pnpm lint` is oxlint,
  type-aware on typescript-go, configured in `frontend/.oxlintrc.json` to mirror
  `eslint.config.js` rule for rule; `pnpm lint:eslint` and its config are kept for the day support
  lands, when one of the two should be retired.
- **Windows builds are switched off for now.** Since 3.27.1 the release starts no Windows runner and
  carries no Windows installer: the repository variable `WINDOWS_BUILDS` decides, and the header of
  `.github/workflows/release.yml` says how to turn it back on. `task check` still lints the Windows
  code (`go:lint:other-platform`).
- **There is no CI.** Since 4.0.2 GitHub runs no checks on a push or a pull request; `task check`,
  run locally, is the gate. The release workflow builds and publishes the installers only when
  `main` carries a version not yet released, and runs no tests.
- **Windows was verified by machine, not by hand.** Until then the gate and the smoke test both ran
  on `windows-2025`, and the installer was built and published from CI — so the suite, the packaging
  and the binary's own environment probes were exercised there every run. What has not happened is a
  person walking the app: the frameless window, the caption buttons, ConPTY and the console-window
  suppression have never been looked at on a real Windows desktop.
- **Unsigned builds.** As in 2.x: Gatekeeper and SmartScreen warn on first run. On macOS the
  warning is not once per machine but once per **browser-downloaded copy**, so it returns with each
  version fetched from the releases page; an update the app downloads itself carries no quarantine
  flag and is never refused. `scripts/install-macos.sh` avoids it altogether (see *Installing a
  published build*).
- **The first keychain read of a 2.7.x credential will prompt.** With ad-hoc signing the keychain
  partition is the code's own hash, which changes on every build, so macOS asks for the login
  password once per update before handing over a token it previously allowed. *Always Allow*
  settles it until the next build; a stable signing identity would settle it for good.

## A note on backups

CoraFlow's database runs in WAL mode, so `coraflow.db` on its own is **not** a backup — the
`-wal` sibling can hold entire tables that have not been checkpointed yet. On the install this was
measured against, the bare `.db` file did not contain the `workspaces` table at all. Copy
`coraflow.db`, `coraflow.db-wal` and `coraflow.db-shm` together, or quit the app first (shutdown
closes the database, which checkpoints the log).

## Licence

MIT.
