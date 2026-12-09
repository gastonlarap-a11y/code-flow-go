# Manual acceptance pass — macOS

What `MIGRATION-GO.md` §11 Phase 9 still owes: **step 3** (the manual acceptance checklist of every
spec document, and the WebKit list W1–W14 on the oldest supported macOS) and **the rest of step 4**
(cold start, idle memory and `get_status` on a 100 000-file repository, 2.7.1 against 3.x). Both
need a person and an open window; nothing here can be answered by `task check` or `task parity`.

This file is the macOS half. **Windows is switched off in CI and in releases** (`WINDOWS_BUILDS`
is not `true`), so the Windows half is listed in §6 only as what to run once it is back.

How to use it: work top to bottom, tick each box, and for anything that fails write the version,
the steps, what you saw and the matching lines from the logs (§0.3) right under the box. A failure
here is a finding, not something to fix in passing — a ported behaviour that looks wrong may be a
`BUG-*` kept on purpose (`docs/business-rules/91-known-bugs.md`); check there first.

When the pass is done, record the outcome in `MIGRATION-GO.md` Phase 9 steps 3 and 4 and the
numbers in the README's performance section.

---

## 0. Before you start

### 0.1 The build under test

- [ ] macOS version and Safari version written down here: `macOS ____ · Safari ____ · CodeFlow ____`
- [ ] Installed with the script the release page names, so the result is what users get:
      `curl -fsSL https://raw.githubusercontent.com/gastonlarap-a11y/code-flow-go/main/scripts/install-macos.sh | bash`
- [ ] For §1.6 (the updater) keep the **previous** release's `.dmg` at hand as well
      (`CODEFLOW_DMG=<path> ./install-macos.sh` installs a given image, digest still checked).

### 0.2 Protect your real data

Several items below are destructive (`reset_app_data`, discards, merges). Before starting:

```sh
cp -Rp ~/CodeFlow ~/CodeFlow.before-acceptance     # restore with: rm -rf ~/CodeFlow && mv ~/CodeFlow.before-acceptance ~/CodeFlow
```

Do the git items on throwaway repositories, never on a repository you care about:

```sh
mkdir -p ~/cf-accept && cd ~/cf-accept
git init demo && cd demo && git commit --allow-empty -m init
printf 'a\n' > a.txt && git add a.txt && git commit -m "add a"
```

For the provider and review items you need a **throwaway GitHub repository** with a pull request
(and, if you use it, an Azure DevOps project with a PAT).

### 0.3 Watch the logs while you work

```sh
tail -F ~/CodeFlow/logs/shell.log ~/CodeFlow/logs/errors.log ~/CodeFlow/logs/startup.log
```

`shell.log` has every window event and every quit with its reason; `errors.log` one line per
command that failed; `startup.log` exists only if a start-up stage failed.

### 0.4 Tools the AI and agent items need

- [ ] Settings → **Requirements** lists git, the AI CLIs, Node, etc. with what each is for, and
      shows the install command without running it (REQ-001…REQ-004). Install what the items you
      intend to run need; a feature missing a tool says so in place (REQ-005).

---

## 1. Shell and window (`02-bootstrap-platform.md`)

### 1.1 Window, close, Dock, tray, menu

- [ ] First launch: the window appears once its content is ready — no white flash, no blank
      window (BOOT-018, `WindowRuntimeReady` → `Show`).
- [ ] Traffic lights float over the header and do not cover any control (`MacTitleBarHiddenInset`).
- [ ] Dragging the header moves the window; buttons inside the header still click (W3).
- [ ] Red close button **hides** the window; the process keeps running, terminals and AI runs keep
      going (BOOT-007).
- [ ] Click the Dock icon while hidden → the window comes back (BOOT-011).
- [ ] Tray icon is present; left click shows the window; its menu has *Show CodeFlow* and
      *Quit CodeFlow* (BOOT-012).
- [ ] Fullscreen (⌃⌘F), then close → lands on the desktop, **not a black Space**; Dock click
      restores it (BOOT-009).
- [ ] Edit menu exists and ⌘C / ⌘V / ⌘X / ⌘A / ⌘Z work in an input and in the editor (BOOT-013).
- [ ] ⌘W behaves as the Window menu's close (hides) (W12).
- [ ] ⌘Q quits; `shell.log` shows `[shell] quitting: <reason>` (BOOT-014, BOOT-036).
- [ ] Tray *Quit CodeFlow* quits, with its own reason in `shell.log`.
- [ ] Settings → Quit button quits, with its own reason.
- [ ] Launch a second time while running (`open -n /Applications/CodeFlow.app`) → the first
      window is focused, no second instance stays up.
- [ ] Right-click in an input or on selected text gives the native menu; right-click on empty
      chrome shows no *Reload* / *Inspect* (W13).

### 1.2 Webview behaviour (`MIGRATION-GO.md` §7.4)

- [ ] W1/W2 — tooltips and row menus (`RowActions`) open next to their anchor, not at the top-left
      corner; they flip when near the window edge.
- [ ] W4 — UI chrome text (sidebar labels, headers) cannot be selected by dragging.
- [ ] W5 — every copy button copies (paste the result somewhere): provider settings, project
      settings, API environment modal, API response panel (both), code-snippet panel, stream panel.
- [ ] W6 — CodeSnap: *Copy image* puts a PNG on the clipboard (paste into Preview → New from
      Clipboard).
- [ ] W7 — opening the *Open PR link* modal does **not** show WebKit's paste callout.
- [ ] W8 — pinch on the trackpad zooms the DBML canvas (and the diagram canvas).
- [ ] W9 — external links open the system browser: Skills settings, *Open PR link* modal, PR review
      panel, links inside rendered markdown, release notes (BOOT-027).
- [ ] W11 — open a `.ts` file in the editor: syntax colours and TypeScript diagnostics appear
      (Monaco workers load).
- [ ] W12 — the shortcuts list's shortcuts reach the app (none is swallowed by WebKit).
- [ ] Error banners show the human message, never a raw sentinel such as `STALE_REVIEW: `.

### 1.3 Native dialogs (BOOT-022…BOOT-026)

- [ ] Workspace → add folder: picker opens, choosing returns the path, cancel changes nothing
      (WS-001).
- [ ] Settings → AI provider → binary path: file picker (BOOT-023).
- [ ] Review memories → export: directory picker (BOOT-024).
- [ ] Skills → import a skill folder: directory picker (BOOT-025).
- [ ] CodeSnap → *Save PNG*: save dialog writes a valid PNG (BOOT-026).
- [ ] API client → Import: dropping a collection file onto the modal imports it (BOOT-022).

### 1.4 Diagnostics

- [ ] The version the app reports matches the bundle's:
      `defaults read /Applications/CodeFlow.app/Contents/Info.plist CFBundleShortVersionString`
      (it read `3.0.0` by mistake until 3.3.0).
- [ ] Force a failing command (e.g. checkout a branch that conflicts, §2.3) → one line in
      `errors.log` with the command name, no credential in it (BOOT-030 family, redaction).

### 1.5 Reset (BOOT-001, BOOT-006, BOOT-017) — destructive, do it last of §1

- [ ] Settings → reset app data → the app quits with a reason in `shell.log`.
- [ ] Next launch starts empty (no workspaces); `~/CodeFlow` was wiped and recreated.
- [ ] Credentials in the keychain are **still there** (Keychain Access, service of SEC-001) — by
      design, the reset does not touch them.
- [ ] Restore your data from §0.2 afterwards.

### 1.6 Updater (BOOT-021, BOOT-038, BOOT-039, `MIGRATION-GO.md` §14 D7)

Needs the previous release installed (§0.1) and a GitHub token saved (update checks need one).

- [ ] The update is offered, with its notes; links in the notes open the browser.
- [ ] Download shows progress and the digest is verified (a tampered `.dmg` would be refused).
- [ ] Install replaces the bundle **in place** at the path it runs from; no second copy appears,
      no disk image stays mounted (`ls /Volumes`), the download is deleted.
- [ ] *Restart now* reopens the new version by itself (BOOT-039); `shell.log` shows the quit
      reason.
- [ ] After the update macOS asks for the keychain password once (ad-hoc signing, §14 D4) —
      expected; *Always Allow* works until the next update.
- [ ] All data (workspaces, API collections, review history) is still there.

---

## 2. Feature areas, one spec document each

### 2.1 Storage and workspaces (`03-storage.md`, `09-workspace-scoped.md`)

- [ ] Create a workspace, add two repositories: each gets a distinct colour, shown on every icon
      of it (WS-010).
- [ ] Rename the workspace; renaming to blank is refused (WS-009).
- [ ] Set a workspace git identity; a commit made through the app carries it (WS-008, GIT-028).
- [ ] Move a project to another workspace: the other workspace's settings now apply (WS-003).
- [ ] Each workspace remembers its clone folder (WS-011).
- [ ] Add a context folder; it appears for the workspace's agents (WS-012, AGT-028).
- [ ] Workspace configuration exported to a file and read back gives the same workspace (WS-014).
- [ ] Skills: install one (runs `npx`, output streams into the UI), disable it, remove it;
      a name that already exists is refused (WS-005, BUG-WS-b closed).
- [ ] Delete a workspace: its projects, prompts and skills rows go with it (WS-002, STORE-009).
- [ ] Quit and relaunch: everything above persisted.

### 2.2 Security (`10-security.md`)

Run the existing **`roundtrip` acceptance checklist** in `10-security.md` through the UI
(save a GitHub token / ADO PAT / AI API key, read it back, delete it, restart), then:

- [ ] The credential is visible in Keychain Access under the service name of SEC-001.
- [ ] Settings shows a token is set without ever displaying it (SEC-005, SEC-006).
- [ ] Rename an ADO PAT: it moves without being shown (SEC-016).
- [ ] Stage a file containing a fake AWS key / GitHub token → the staged-secrets warning names
      the file and line with a masked preview (SEC-009…SEC-013); a placeholder like
      `your_api_key_here` does not warn (SEC-011).

### 2.3 Git (`04-git.md`)

On `~/cf-accept/demo`:

- [ ] Status buckets: a modified, a new, a deleted and a renamed file each appear once in the right
      section (GIT-001, GIT-011).
- [ ] Stage/unstage a file, a folder and a selection (GIT-013, GIT-040); discard a folder and a
      selection (GIT-041); *Discard all* leaves staged and conflicted files alone (GIT-012).
- [ ] Commit with a message; commit with an AI-generated message (§2.4).
- [ ] Branches: create from HEAD and from a start point, checkout, delete; ahead/behind badges
      appear for a branch with an upstream (GIT-004…GIT-009).
- [ ] Checkout with a conflicting local change → the conflict dialog listing the files (GIT-003).
- [ ] Detached checkout of a commit; no branch moved (GIT-005).
- [ ] Stash save / apply / pop / drop / rename (GIT-014, GIT-015).
- [ ] Merge: fast-forward, clean merge, conflict → resolve in the three-way view → complete;
      and abort (GIT-016…GIT-019).
- [ ] Commit graph: HEAD only and all refs; expand a commit, diff one file (GIT-020, GIT-035).
- [ ] Reset soft / mixed / hard (GIT-002).
- [ ] Remotes: list, change URL (GIT-026). Fetch / pull / push against the throwaway GitHub repo
      show progress and finish; pull never opens an editor (GIT-034, GIT-037).
- [ ] Unpushed commits are marked (GIT-021).
- [ ] A folder that is not a git repository opens without git errors and without the git panels
      (GIT-039).
- [ ] Remote freshness shown ("how old the picture of the remote is") (GIT-056).

### 2.4 AI engines (`05-ai-engines.md`)

With at least the Claude CLI (and any other engine you use) available:

- [ ] Settings → AI: each installed provider is detected and reports its version (AI-005, AI-008,
      AI-016); a manual binary path overrides discovery (AI-007).
- [ ] Model lists load for each provider (AI-015).
- [ ] Generate a commit message; generate a PR description (AI-019, AI-020).
- [ ] Chat with the repository; a second turn keeps the context; switching engine starts a new
      session (AI-025, AI-049).
- [ ] Inline edit on a selection; empty selection is refused (AI-027).
- [ ] Analyze working changes; it appears in history (AI-024, AI-051).
- [ ] Resolve a merge conflict with AI (AI-021); a checkpoint is taken first and can be restored
      (AI-052, GIT-022…GIT-024).
- [ ] Cancel a running AI call: it stops, the child process is gone (`ps`) (AI-013).
- [ ] The activity log streams progress lines, never the answer itself (AI-011).

### 2.5 Providers and the review pipeline (`06-providers.md`, `07-review-pipeline.md`)

With the throwaway GitHub repository (and ADO, if you use it):

- [ ] The project links to GitHub automatically from its remote (REVIEW-002); manual linking works
      (PROV-044).
- [ ] Pull requests list with the right status buckets (PROV-006, REVIEW-006).
- [ ] Create a pull request from the app (REVIEW-016).
- [ ] Paste a PR link (GitHub and ADO forms) → it resolves, with or without the repository cloned
      (REVIEW-007…REVIEW-011).
- [ ] Review a pull request at each level (básico / completo / ultra); the cost is shown before it
      starts (REVIEW-052); findings render with the `VERBATIM` Spanish header format.
- [ ] Re-review without new commits → the no-op path (REVIEW-020); after a new commit → the delta
      banner and the "siguen abiertos" section (REVIEW-030, REVIEW-040, REVIEW-045).
- [ ] Post selected findings as inline comments; reply wording and partial failures (REVIEW-032…035).
- [ ] Set a finding aside from its card; ask about a finding; apply a one-click fix (REVIEW-046…048).
- [ ] Comment threads list, reply, resolve (PROV-014, PROV-018, REVIEW-055).
- [ ] Approve / request changes / close (REVIEW-036, REVIEW-037).
- [ ] A PR's checks and a failing check's log (PROV-045, REVIEW-054).
- [ ] *Open in browser* opens the right web URL (REVIEW-005).

### 2.6 User story (`24-user-story.md`)

- [ ] An Azure Boards work item URL is read through the API (needs the PAT) (STORY-001).
- [ ] Any other URL is read as a public page (STORY-002).
- [ ] The story reaches a review as one briefing section; a review with an unreadable story does
      not run (STORY-004).
- [ ] Reviewing local changes offers the two diffs of STORY-005.

### 2.7 API client (`08-api-client.md`)

- [ ] HTTP: GET / POST JSON / multipart with a file / binary download; large response is truncated,
      not an error (API-016…API-021).
- [ ] Redirects followed, with the hop list shown (API-003…API-006).
- [ ] Auth: Basic, Bearer, Digest against `httpbin.org/digest-auth/...`, AWS SigV4 (API-007…API-015).
- [ ] Cookies: `Set-Cookie` stored and shown (API-023, STORE-020).
- [ ] Environments and the Globals environment; Globals cannot be deleted (STORE-021).
- [ ] Collections: create, move, duplicate, history (STORE-017…STORE-019).
- [ ] WebSocket against an echo server: send, receive, keep-alive, close (API-025…API-029).
- [ ] Socket.IO v4 server: connect with auth, emit, receive (API-030…API-037).
- [ ] MQTT broker (`test.mosquitto.org`): connect v4 and v5, subscribe, publish, last-will
      (API-040…API-048).
- [ ] gRPC panel shows its *deferred* notice (not implemented).
- [ ] Import / export of a collection (Postman/OpenAPI, whatever the menu offers).

### 2.8 Files, search, terminal (`11-files-search-terminal.md`)

Run the existing **watcher/terminal acceptance checklist** in `11-files-search-terminal.md`
through the UI (write files from another terminal and watch the tree refresh; `exit` in the
integrated terminal), then:

- [ ] Tree: directories first, case-insensitive order (FILE-002); create, rename, move, delete;
      moving a folder into itself is refused (FILE-003); create over an existing file does not
      truncate it (FILE-004).
- [ ] Search with regex / whole word / case, include and exclude globs; `.gitignore`d files are
      not searched (FILE-007…FILE-010).
- [ ] Replace all, then undo it (FILE-011).
- [ ] *Open in VS Code*, open in the default app and reveal in Finder work (each with a path that
      has spaces).
- [ ] A long list scrolls without blank rows (FILE-018).
- [ ] Terminal: your login shell starts in the project folder, resize reflows, Ctrl-C reaches the
      child, a TUI (e.g. `vim`, `htop`) draws correctly (FILE-016, FILE-019).

### 2.9 Debugging (`12-debugging.md`)

- [ ] **Deferred** — the debug panel shows its *not implemented* notice and no button produces a raw
      `unknown command`. The document's behavioural checklists stay for when it is implemented.

### 2.10 DBML schema designer (`15-dbml.md`)

- [ ] Documents in a folder are found; a new one validates its name (DBML-001, DBML-003).
- [ ] Edit text → canvas updates; edit a card → text updates (DBML-027, DBML-028).
- [ ] Drag tables; positions persist across reopen (DBML-005, DBML-008); auto-layout never covers a
      placed table (DBML-007).
- [ ] Relationship lines attach to their columns, avoid the cards, explain on hover (DBML-009…013).
- [ ] Export SQL (each dialect offered) and Prisma; import SQL and Prisma into a new document
      (DBML-014, DBML-015, DBML-020…022).
- [ ] Connect to a database and import its schema: SQLite at least; **SQL Server / PostgreSQL /
      MySQL if you have one** — this is the recorded gap of Phase 9 step 1 (DBML-023…026). The
      password never appears in the document or the logs (DBML-024).
- [ ] The assistant proposes a change that is applied only to the buffer (DBML-016, DBML-017).

### 2.11 Diagrams (`16-diagrams.md`)

- [ ] Create a diagram; it is a Mermaid file in the project (DIAG-001, DIAG-003).
- [ ] Place shapes by clicking the palette; containers carry their children (DIAG-007, DIAG-012).
- [ ] Undo/redo per gesture; save is explicit (DIAG-008, DIAG-009).
- [ ] Text is readable on every fill, in light and dark themes (DIAG-013).
- [ ] Export a picture (DIAG-010); import creates a new document (DIAG-011).
- [ ] Close and reopen: positions are kept; a Mermaid file with no positions is laid out
      (DIAG-014, DIAG-016).

### 2.12 Usage (`17-usage.md`)

- [ ] The status bar pill shows consumption per provider; a provider with no readable source says
      so (USAGE-004, USAGE-010).

### 2.13 Code map, repository map, Archify (`18-code-map.md`, `19-repo-map.md`, `20-archify-diagrams.md`)

On a real mid-sized repository (this one works):

- [ ] Map view builds; the folder cards and imports draw; a file shows its names and uses
      (REPOMAP-005, REPOMAP-006, REPOMAP-009).
- [ ] Editing a file updates the map without a full rebuild (REPOMAP-008).
- [ ] Code map: search a symbol, open its neighbourhood, a flow, an impact with tests to run
      (CODEMAP-007…CODEMAP-010); a flow opens in the diagram editor (CODEMAP-016).
- [ ] Archify: check and draw a document, the viewer opens it (ARCHIFY-003, ARCHIFY-004); class
      diagram from the map (ARCHIFY-006); an AI-drawn diagram and one AI adjustment with undo
      (ARCHIFY-007, ARCHIFY-008).

### 2.14 Agents (`22-agent-terminals.md`, `23-agent-tasks.md`)

- [ ] Open a console from a preset, on a model and effort (AGT-010, AGT-036); its opening task is
      previewed (AGT-020).
- [ ] Layout with several consoles; quit and relaunch restores it (AGT-011, AGT-013).
- [ ] A console waiting for input is flagged for attention (AGT-012, AGT-021).
- [ ] The agent works in its own worktree; the worktree follows its base branch (GIT-050, AGT-041).
- [ ] Check an agent's work: tree of changes, line comments, AI review, send back (AGT-023…AGT-025,
      AGT-037).
- [ ] Hand the work over as a draft PR (AGT-026); merge it back, the worktree is removed
      (GIT-052, AGT-032, AGT-038).
- [ ] Commit and push from an agent are asked of you, every time (AGT-039); a protected command
      is asked too (AGT-030).
- [ ] Task board: create a task, start it in a console and in the background; the five columns move
      as it runs (TASK-003…TASK-008).
- [ ] A pipeline with a reviewer step; a race of two agents and keeping one; a team with a lead's
      plan you approve first (TASK-009…TASK-015, TASK-028, TASK-042).
- [ ] A background task that needs you notifies outside the board (TASK-043); what a background
      turn was refused is shown and can be allowed for the workspace (TASK-040, TASK-044).

### 2.15 Documents with nothing manual to walk

`00-conventions.md`, `01-ipc-surface.md` and `13-cross-language-contracts.md` are pinned by
`backend/app/contract_test.go` and the prompt-contract tests; `14-work-items.md` describes a
feature dropped in 3.46.0. A tick here means "read, nothing to run".

- [ ] Confirmed.

---

## 3. The oldest supported macOS (W1–W14 again)

`MIGRATION-GO.md` §14 D3 set the minimum to **macOS 26.0**, and the start-up
`CSS.supports("anchor-name: --a")` check is the net for a 26.0 that never updated Safari
(`position-try-fallbacks` was extended in 26.2). On Apple silicon a macOS 26.0 virtual machine
is free (UTM, or any tool on Apple's Virtualization framework, with the 26.0 restore image).

- [ ] In the VM, **before** any Safari update: install with the script, launch, and run §1.1 and
      §1.2 (W1–W13). Screenshot a tooltip and a row menu (W1's verification is a screenshot).
- [ ] If anchor positioning is missing there, the start-up check shows its "update Safari" message
      instead of a broken layout.
- [ ] Update Safari in the VM to the latest 26.x and repeat W1.

---

## 4. Performance record (Phase 9 step 4, the window-open half)

Fill the table at the end. Do every measurement on the same machine, on power, with other heavy
apps closed. Write the machine down: `Mac ____ · RAM ____ · macOS ____`.

The comparison needs 2.7.1 too. Download `CodeFlow-2.7.1-arm64.dmg` from the deprecated
`gastonlarap-a11y/code-flow` releases **with `curl`** (no quarantine flag), and copy the app to
`~/Applications/CodeFlow-2.7.1.app` so it does not replace 3.x. **2.7.1 must not open your real
data** — 3.x has migrated it; run 2.7.1 only with a throwaway `HOME` as below (2.7.1's core
resolves its data under `HOME`, which is how `tools/parity` isolates it; Electron's own
`~/Library/Application Support/CodeFlow` window state is not redirected and is harmless). Also
quit 3.x before measuring 2.7.1 and vice versa.

### 4.1 Cold start

Two numbers per version: **time to window** (scripted, 5 runs, take the median) and **time to a
usable screen** (one screen recording).

```sh
# time-to-window.sh — needs Terminal to have Accessibility permission (System Settings → Privacy).
# Usage: ./time-to-window.sh <path to .app> <process name>
app="$1"; proc="$2"
start=$(python3 -c 'import time; print(time.time())')
open -n "$app"
until osascript -e "tell application \"System Events\" to (exists process \"$proc\") and (count windows of process \"$proc\") > 0" 2>/dev/null | grep -q true; do sleep 0.02; done
python3 -c "import time; print(f'{(time.time()-$start)*1000:.0f} ms')"
```

- 3.x: `./time-to-window.sh /Applications/CodeFlow.app CodeFlow`, then ⌘Q; repeat 5×.
- 2.7.1: run it with the throwaway home —
  `HOME=$(mktemp -d) ~/Applications/CodeFlow-2.7.1.app/Contents/MacOS/CodeFlow &` — and time it the
  same way by changing the `open -n` line to that command; repeat 5×.
- **Warm** is runs 2–5. **Cold** is the first launch after a reboot (or after `sudo purge`); take
  one of each version.
- Usable screen: `screencapture -v -V 15 ~/Desktop/start.mov`, launch, then read the frames from the
  click to the first frame with the sidebar populated.

3.x shows its window on `WindowRuntimeReady`, 2.7.1 on Electron's `ready-to-show`: comparable
points, both before data has loaded — which is why the screen recording is the second number.

### 4.2 Idle memory

Open the app with one workspace and one repository, leave it untouched for **2 minutes**, then
measure the physical footprint (what Activity Monitor's *Memory* column shows) of **every**
process that belongs to it.

That set is not the same shape on both sides and is the trap of this measurement: the README says
3.x is "one process", but WKWebView runs the page in WebKit's own processes
(`com.apple.WebKit.WebContent`, `.Networking`, `.GPU`), which are **not** children of CodeFlow.
Leaving them out would understate 3.x; 2.7.1's Chromium helpers and .NET core are its children and
are easy to count.

```sh
# 3.x — the app plus the WebKit processes it is responsible for
app=$(pgrep -x CodeFlow); args="-p $app"
for p in $(pgrep -f 'com.apple.WebKit'); do
  sudo launchctl procinfo "$p" 2>/dev/null | grep -q "responsible pid = $app" && args="$args -p $p"
done
echo "$args"; footprint $args

# 2.7.1 — everything under its bundle (Electron helpers and the .NET core)
footprint $(pgrep -f 'CodeFlow-2.7.1.app' | sed 's/^/-p /')
```

These two commands were written from the tools' documentation, not run here. If `launchctl
procinfo` names the field differently or `footprint` refuses the flags on your macOS, find the WebKit processes in
Activity Monitor instead (View → All Processes, search `WebKit`, compare the *Responsible app*
when hovering) and add their *Memory* by hand. Take the **total** line of `footprint`.

### 4.3 `get_status` on a 100 000-file repository

Generate the repository once (about a minute; ~400 MB):

```sh
mkdir -p ~/cf-accept/big && cd ~/cf-accept/big && git init -q
for d in $(seq -w 0 999); do mkdir -p "src/$d"; for f in $(seq -w 0 99); do echo "$d/$f" > "src/$d/f$f.txt"; done; done
git add -A && git commit -qm "100k files"
for d in $(seq -w 0 99); do echo changed >> "src/$d/f00.txt"; done      # 100 modified
mkdir -p new && for i in $(seq 1 50); do echo "$i" > "new/n$i.txt"; done # 50 untracked
git status --porcelain | wc -l                                         # expect 101 (50 files collapse under new/)
time git status --porcelain=v2 -uall >/dev/null                        # the floor: git alone
```

Measure 3.x in a **`task dev` build** (the packaged build has no Web Inspector, BOOT-040; the Go
side is the same code): open `~/cf-accept/big` in the app, open Safari → Develop → CodeFlow →
Network, refresh the Changes panel, and read the duration of the `POST /wails/runtime` request
whose body holds `"get_status"` (every bridge call is one such request). Take 5 refreshes, median.
Also note whether the UI stays responsive while it runs and how long the Changes list takes to
draw.

2.7.1 has no inspector in its packaged build. Its figure, if wanted, comes from the core directly:
`task parity` times one request against both cores, but on its own five-file fixture — pointing it
at `~/cf-accept/big` needs a `-repo` flag the tool does not have yet.

Also worth one line in the record, because it multiplies (README, "What got faster"): the diff
panel on the 50 untracked files — `get_working_diff` spawns one `git diff --no-index` per untracked
file.

### 4.4 Installer and installed size

- Disk image 3.48.0: **20.4 MB** (`CodeFlow-3.48.0-arm64.dmg`, 20 448 497 bytes, from the release
  API). Fill 2.7.1's from its release page.
- Installed bundle: `du -sh /Applications/CodeFlow.app ~/Applications/CodeFlow-2.7.1.app`
  (README has 56 MB vs 440 MB at 3.0.0; re-measure, it has grown since).

### 4.5 Results

| Measure | 2.7.1 | 3.x (____) | Notes |
|---|---:|---:|---|
| Time to window, warm (median of 4) | | | |
| Time to window, cold | | | |
| Time to usable screen (recording) | | | |
| Idle memory, total footprint | | | process list counted: |
| `get_status`, 100 000 files (median of 5) | — | | `git status` alone: |
| `get_working_diff`, 50 untracked | — | | |
| Disk image | | 20.4 MB | |
| Installed bundle | 440 MB | | |

---

## 5. Sign-off

- [ ] §1 and §2 done on `macOS ____`, CodeFlow `____`, date `____`. Failures listed above.
- [ ] §3 done on macOS 26.0.
- [ ] §4 table filled.
- [ ] `MIGRATION-GO.md` Phase 9 steps 3 and 4 and the README's performance section updated.

## 6. Windows — when `WINDOWS_BUILDS` is back

Not runnable today: no Windows build is published. When it is, run §1–§4 on Windows as well, plus
what has no macOS equivalent (`verify` skill, "Do not"):

- Frameless window: caption buttons (`WindowControls.tsx`, BOOT-020), drag region, snap layouts.
- `C:\CodeFlow` as the data root (BOOT-003), and the NSIS installer's delete-my-data prompt.
- Terminal is Git Bash, and the exact *Git Bash not found* error without it (FILE-014).
- `npx` and VS Code through `cmd /C` (WS-005, FILE-006); no console window flashes on any spawn.
- Ctrl+P / Ctrl+F / Ctrl+0 reach the app (W12).
- Credential Manager for the keychain checklist (`10-security.md`).
- The updater hands over to the NSIS installer, which restarts the app.
- Measurements of §4 with Task Manager / `Get-Process` (WebView2's `msedgewebview2.exe` processes
  count, for the same reason as WebKit's on macOS).
