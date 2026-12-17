# CoraFlow (Go + Wails v3)

Desktop code-review and API workbench: **one Go binary** hosting a Wails v3 window with the React
renderer embedded. It began as a port of CodeFlow 2.7.x (Electron shell + .NET sidecar) and is now
the product: **this repository is the only active one**, and `gastonlarap-a11y/code-flow` — the
Electron/.NET tree it replaced — is deprecated. Until 4.0.0 it was called CodeFlow and this
repository `code-flow-go`; 4.0.0 moves an install's folder, database, credentials and identity to
the new name (`02-bootstrap-platform.md` BOOT-033, `10-security.md` SEC-001a). Stored formats keep
their old marks on purpose — git refs `refs/codeflow/…`, `codeflow.diagram/1`, `%% codeflow:` in
Mermaid, the `codeflow-api` export, the `codeflow-light`/`codeflow-dark` theme ids — because
files and repositories already hold them.

The port is finished and shipped (`v3.0.0` onward); `MIGRATION-GO.md` records how it was done, not a
plan to follow, and lists what it still owes (manual acceptance on both OSes, the half of the
performance record a headless run cannot measure).
Features written since — the diagram editor, the code map (`backend/codemap/`, `backend/repomap/`),
Archify diagrams (`backend/archify/`), Settings → Requirements, the table browser in Tools → DB
connections (`backend/dbbrowse/`), the agents view (`backend/terminal/`,
`frontend/src/components/agents/`), its task board with background runs, pipelines, races and teams (`backend/agenttasks/`), the check of an agent's work (`backend/agentwork/`) and a workspace's context folders
(`backend/workspaces/contextfolders.go`, `backend/shared/extradirs/`), its configuration as a file
(`backend/workspaceconfig/`) and the user story a review reads (`backend/userstory/`, which replaced
the ported work items in 3.46.0), and keeping the agents' CLIs current (`backend/agentcli/`) — have no C# original; each is
specified in its own `docs/business-rules/` document.

`docs/` is the authoritative specification and outranks any assumption about
behaviour. `backend/app/contract_test.go` re-derives every command name from the renderer and fails
on drift in either direction: `portedCommandCount` (246) is closed history; a feature written here
rather than ported adds its name to `newSincePort`.

## Layout

| Path | What |
|---|---|
| `main.go` | Composition only — no behaviour |
| `backend/bridge/` | The one bound method: `Service.Invoke(method, params)` → command registry |
| `backend/desktop/` | **The only package that imports Wails**: window, tray, menu, quit, dialogs |
| `backend/<feature>/` | One package per feature; each exposes `Register(r, deps)` |
| `backend/repomap/` | The file index: tree-sitter under `//go:build cgo`, its own queries in `queries/`; a `!cgo` build maps files without declarations, and `--smoke-test`'s `parser` probe says which this binary is |
| `backend/irisodbc/` | InterSystems' ODBC kit for IRIS connections: fetched on first use from a pinned commit, checked against its SHA-256, two libraries kept under `{base}/drivers/` (`15-dbml.md` DBML-030); macOS arm64 only |
| `backend/archify/` | The user's Archify: finding, validating, rendering, the viewer middleware `main.go` mounts (`/archify-view/`, SEC-015), the class diagram and the AI's diagrams with their prompts in `prompts/` |
| `backend/agenttasks/prompts/` | What an unattended agent is told, as text files read through `brief`; `testdata/prompts/` holds each prompt as a turn really receives it — after changing a text, `go test ./backend/agenttasks -run 'TestWhat' -update` and read the diff |
| `backend/shared/` | `proc` (child processes), `safego` (goroutines), `sentinel` (error prefixes), `docwalk` (finding a folder's documents), `protected` (a workspace's protected commands, the commit and the push every console asks about, what its agents are allowed without asking, and how a background turn of theirs is held) |
| `frontend/` | The React 19 renderer, copied from 2.x and grown since; reaches Go only through `src/lib/bridge/host.ts` |
| `docs/business-rules/` | The specification: every command, the 15 events, the storage schema |
| `scripts/` | What the release page tells users to run: `install-macos.sh` installs without the quarantine flag that makes Gatekeeper refuse an unnotarized build |
| `tools/parity/` | The differential oracle: drives the installed 2.7.x core and this one, compares |
| `tools/inventory/` | The test audit: the 1 232 C# behaviours against this tree's, re-counted on each run |
| `build/` | Packaging assets, **generated** by `wails3 generate build-assets` — excluded from lint, and the generator overwrites `appicon.png` and `config.yml`, so never re-run it blind |

## Commands

```sh
task check            # the gate — run locally; GitHub runs no checks
task go:check         # go vet + golangci-lint + go test -race + the goroutine gate + govulncheck
task frontend:check   # pnpm typecheck + pnpm lint (oxlint) + pnpm test
task parity           # replay the scripted requests against the installed 2.7.x core (needs it)
task inventory        # audit the Go tests against the C# suite they replace
task build            # renderer + binary into bin/
task package:mac:dmg  # the published CoraFlow-<v>-arm64.dmg and its digest
task package:win      # the NSIS installer, the portable build and their digests (on Windows)
task dev              # hot reload (Go + Vite on 1420)
task smoke            # the packaged binary's own environment probes
```

Go needs `GOROOT`/`PATH` on 1.27.5 (the `toolchain` line in `go.mod`, mirrored by `GO_VERSION` in
`release.yml` — bump both together); `task` sets the macOS deployment target for you. The linter is
pinned in the Taskfile (`GOLANGCI_LINT_VERSION`), and `task go:check` installs it into `.tools/`
once, so whichever golangci-lint is on `PATH` does not matter.

**There is no CI.** Since 4.0.2 GitHub runs no checks on a push or a pull request: `task check`,
run locally, is the only gate, so run it before pushing. `release.yml` only builds and publishes the
installers when `main` carries a version not yet released — no tests run there either.

**Windows is switched off in releases** while the repository variable `WINDOWS_BUILDS` is not `true`
(the header of `.github/workflows/release.yml` says how to turn it back on). `task check` still
lints the Windows code (`go:lint:other-platform`), so keep it building.

Two things that bite on a fresh machine: **`task` itself may not be installed** — `wails3` embeds the
same runner, so `wails3 task check` runs the Taskfile as written. And **the `wails3` CLI must be the
exact Wails version in `go.mod`** — install it with the line in README, which reads it from there.

`task dev` runs the `dev:*` tasks under `dev_mode.executes` in `build/config.yml`, a hand-written
block: `wails3 generate build-assets` would replace it with commands for tasks the root Taskfile
does not include.

## Hard rules

- **Do not guess.** Behaviour marked `AMBIGUOUS-*` in `docs/` was not resolved by the port and is not
  resolved by reading the Go code either — it is still open.
- **Do not fix.** `BUG-*` rows still open in `docs/business-rules/91-known-bugs.md` are preserved on
  purpose — existing installs and the renderer depend on them. Fixing one is a separate, named change.
- **A new feature is not a port.** There is no C# original to match, so `AMBIGUOUS-*`/`BUG-*` do not
  apply to it: it gets its own document under `docs/business-rules/`, and any command it adds goes in
  `newSincePort` in `backend/app/contract_test.go`. The two rules above govern ported behaviour only.
- **`VERBATIM` is byte-level**: sentinel prefixes, prompts, regexes, keychain key formats, and the
  Spanish field names in review findings (`tipo`, `categoria`, `archivo`…). Never translate them.
- **Never wrap a sentinel-bearing error.** The renderer matches seven of them with `startsWith`.
- **No credential ever reaches a child process's environment** (SEC-007). `proc.Environment` is the
  only way to build one and cannot add a variable.
- **Goroutines start through `shared/safego.Go` only.** An unrecovered panic anywhere ends the whole
  process. `task check` greps for bare `go` statements.
- **Features never import Wails.** They take `bridge.Emitter` and small interfaces instead.
- Changed behaviour → update the owning document under `docs/` in the same change.
- Commits, pushes and PRs only on explicit request. No AI attribution anywhere.

## Engineering standards

- Every feature ships with its tests. Run `task check` before declaring work done; report real results.
- Handle errors explicitly at boundaries; never swallow exceptions or ignored error returns.
- No speculative abstractions: introduce a pattern only for a problem this repo has, and say which and why.
- Ambiguous request → ask targeted questions first. Requested approach wrong or beatable → say why and
  let the requester choose before proceeding.

<!-- dev-harness:agreement:start -->
<!-- Written by `harness repo adopt` from dev-harness/standards/agreement.md. Edit it there, then adopt again. -->

## Working agreement

- **Language**: talk to the person in Spanish; code, identifiers, comments, commit messages and
  config files are in English.
- **Authorship**: commits, pull requests and issues carry only the person's identity — no
  co-author trailer, no "generated with" footer, no AI attribution anywhere.
- **Publishing**: commit, push, open or merge a pull request only when the person orders it; then
  on a branch, with Conventional Commits (`feat|fix|refactor|test|chore(scope): message`).
- **No cost**: nothing that costs money — a paid API key, credits, a plan, paid CI minutes —
  unless the person said so first.
- **Verify before you say**: run this repository's own checks and report what they really
  printed; name what stayed unverified.
- **Look it up, or ask**: for a third-party API read its official documentation instead of
  trusting memory; when a request can be read two ways, ask.

<!-- dev-harness:agreement:end -->
