# 22 — Agents: many terminals at once, for AI agents

Working with AI agents means running several of them at the same time — one fixing tests, one
writing a feature, one reviewing — each in its own terminal, each stopping now and then to ask for
something. The question the person has is never "what is in terminal 4" but "which of them needs me
now". The agents view answers it: a grid of terminals, each showing what it is doing, with the ones
waiting for an answer brought forward.

**This document is not a port.** CodeFlow 2.x had a terminal dock (`11-files-search-terminal.md`)
and nothing more, so there is no C# original, no `BUG-*` to preserve and no `AMBIGUOUS-*` to
resolve. Every rule below was decided here. The ported terminal commands keep their contract; what
changed under them is stated in that document.

**Go does the hot work; the renderer draws what is visible.** Every byte an agent prints passes
through the session's emit loop once, where it is scanned, retained and batched. The renderer holds
an xterm only for the panes on screen.

## Scope

- `backend/terminal/` — sessions, the output batching (`emit.go`), the retained output (`ring.go`),
  the escape-sequence scanner (`scan.go`), the state each session is in (`state.go`) and the shell
  integration (`shellinit.go`, `shellinit/`)
- `backend/git/worktree.go` — a worktree per agent (`04-git.md`, GIT-050..054)
- `frontend/src/components/agents/`, `frontend/src/lib/agents/`, `frontend/src/state/agentsStore.ts`
  — the view, its rules (AGT-010..018)

---

### AGT-001 A burst of output is one event
**Implementation**: `backend/terminal/emit.go` (`coalesce`)
**Behaviour**: the emit loop joins every read already queued into one `terminal:output`, up to
64 KiB. After a read that filled its 4 KiB buffer it also waits up to 4 ms for the rest, because a
full read means the shell had more to say. A read that did not fill the buffer, with nothing queued
behind it, goes out at once: a keystroke's echo is never delayed.
**Why**: each event crosses the bridge, wakes the renderer and costs xterm a parse. An agent
streaming a diff produces hundreds of reads a second; batched, that is a few dozen events.
**Edge cases**: order is preserved, and so is back-pressure: the read loop still blocks when the
queue is full. A character landing across two reads arrives whole (`wholeRunes`, 3.45.0): its first
bytes wait for the next read, which already holds the rest — at most three bytes, never a wait on
the shell. Decoded a read at a time, as 2.x did (AMBIGUOUS-FILE-c, now closed), a box-drawing
character cut at the boundary became two or three replacement characters; the line grew wider than
the CLI had counted, wrapped, and Ink's erase-and-redraw left a copy of Claude Code's permission
prompt behind with the lines under it shifted. Measured 2026-12-08: 60 lines of 100 `─` printed in
one write came out with 36 replacement characters; none since. Bytes that can never complete a
character are still replaced.
**Measured** (2026-12-03, Chrome on the server build): four sessions each printing 28 MB at once
finished in 2.3–3.0 s, with no long task, frames p50 8 ms / p99 10 ms, and `list_terminals` at
15 ms. Every session shares one event stream, so a keystroke's echo in a quiet session waits behind
whatever the others have queued. Measured the same day with five consoles, four of them printing
28 MB, and an echo probed every 250 ms in the fifth (two runs each). Without flow control the echo
took 695–861 ms at the median and up to 3.6 s, and the floods ended in 7.5 s. With AGT-007 it took
55 ms (at most 70 ms), and the floods ended in 5.3–5.6 s. No long task in any run.

### AGT-002 Go keeps each session's recent output
**Implementation**: `backend/terminal/ring.go` · `terminal_snapshot`
**Behaviour**: each session keeps its last 2 MiB of output in a fixed ring buffer (no allocation
after creation). `terminal_snapshot(id)` returns it with `end`, the stream offset it stops at; every
`terminal:output` carries `offset`, where its data starts. A pane rebuilt from a snapshot drops the
events whose `offset` is below `end` — those are already in it. The snapshot also carries `cols`
and `rows`, the PTY's size: the pane replays at that size and fits itself afterwards, so xterm
reflows the lines instead of the replay breaking every full-width line at a narrower width (zsh's
end-of-line mark showed as a stray `%` after each command before this). **The pane fits and tells
the PTY its size only after the replay is parsed** (`lib/agents/refit.ts`, 3.45.0): a resize sent
from the ResizeObserver's first callback was undone a moment later when the snapshot resized xterm
back, and every extra reflow under an agent threw off its redraws. After that, fits are coalesced
to one per frame and the PTY is told only of a size that changed — each resize is a SIGWINCH and a
full redraw for the program in it.
**Why**: a pane nobody is looking at does not need a live xterm. The renderer unmounts it and
rebuilds it from the snapshot when it is shown again, so twenty sessions cost twenty buffers, not
twenty terminals.
**Edge cases**: once the ring has wrapped, the snapshot starts after the first newline — the oldest
byte is mid-line, possibly mid-escape-sequence, and replaying half a colour code would paint the
rest wrong. The offset is advanced before the event is emitted, so a snapshot taken in between
already holds that batch, and its event is dropped, not doubled. An unknown id answers
`no such terminal session`.

### AGT-003 What the scanner recognises
**Implementation**: `backend/terminal/scan.go`
**Behaviour**: a byte-at-a-time state machine over the output. It recognises:

| Sequence | Meaning |
|---|---|
| `BEL` outside any sequence | the program wants the user |
| `OSC 9 ; text` (not `9;4;…`) · `OSC 777 ; notify ; …` | the program asks for a notification |
| `OSC 0 ; title` · `OSC 2 ; title` | the session's title |
| `OSC 7 ; file://host/path` | the shell's directory |
| `OSC 133 ; A` · `; C` · `; D [; code]` | a prompt starts · a command starts · it ended, with its exit code |

It only reads; the bytes reach xterm unchanged. Sequences split across reads are recognised. An OSC
longer than 4 KiB is skipped, not buffered.
**Why**: these are the conventions the programs agents run already use. `OSC 9;4` is ConEmu's
progress report — a program working, the opposite of one asking for the user.
**Performance**: about 1.9 GB/s on an Apple M5 Pro with colour-coded agent output, with one
allocation per batch when it sets a title (`BenchmarkScanner`).

### AGT-004 A session's state
**Implementation**: `backend/terminal/state.go` · `terminal:state` · `list_terminals`
**Behaviour**: each session is in one of five states, decided in this order:

| State | When |
|---|---|
| `exited` | the shell is gone |
| `attention` | a bell or notification arrived, and the user has not typed into the session since |
| `running` | printed output arrived in the last 1.5 s |
| `waiting_input` | quiet, inside a command — for an agent, its turn is over |
| `idle` | quiet, at the shell's prompt |

"Printed" means at least one character outside every escape sequence (text, a newline, a UTF-8
glyph). Escape sequences alone — cursor-position queries, cursor moves, mode switches, titles — do
not count, and do not move `last_output_at`: Claude Code waiting for input asks for the cursor
position (`CSI ? 6 n`) five times a second, and counting those bytes kept it `running` forever
(measured 2026-12-03). A spinner still counts, because it prints its glyphs.

"Inside a command" comes from the shell integration's marks when there are any. Without them, a
session opened to run a command counts as inside it, and a plain shell counts as at its prompt.
`terminal:state` is emitted on a change of state, title, directory or exit code, never on output
alone. `list_terminals` returns every running session, oldest first.

An agent that reports its own state replaces this inference for as long as it runs (AGT-021).
**Why**: the grid exists to say which agent needs the person. One goroutine per session owns the
state — output, the quiet timer and typing all arrive at it — so there is no polling and no lock
around the state.

### AGT-005 The shell integration
**Implementation**: `backend/terminal/shellinit.go` · `backend/terminal/shellinit/`
**Behaviour**: on request, zsh and bash are started with scripts that print the OSC 133 marks and
OSC 7 around each prompt and command:

- **zsh**: `ZDOTDIR` points at the scripts, which source the user's own `.zshenv`, `.zprofile` and
  `.zshrc` with `ZDOTDIR` handed back, then restore it for good before adding the hooks.
- **bash** (Git Bash on Windows too): `--init-file`, which sources the login chain when CoraFlow
  would have started a login shell (`CORAFLOW_LOGIN`), `~/.bashrc` otherwise. bash 4.4+ marks the
  command start with `PS0`; macOS's bash 3.2 has no `PS0`, so its blocks have an end and a code but
  no start.
- Any other shell runs untouched, and its state relies on timing alone.

The scripts are written once per run to a temporary directory and removed at shutdown.
**Why**: the marks are what make an exit code, a block and "back at the prompt" knowable. Sourcing
the user's files is what keeps their prompt, aliases and PATH — a terminal that is not theirs is a
worse tool than none.
**Security**: the variables added name directories and a flag, never a credential (SEC-007 holds).

### AGT-006 A session can be opened to run a command
**Implementation**: `backend/terminal/registry.go` (`OpenWith`) · `open_agent_terminal`
**Behaviour**: `open_agent_terminal { cwd, command?, task?, shell_integration?, cols?, rows?, repo_context?, workspace_id? }` (`task`: AGT-034; the last two: AGT-018; `agent_id`, `model` and `effort` came later: AGT-031, AGT-036) opens a
shell, sized from the start when `cols` and `rows` are given, and types `command` as its first
line. With the shell integration it waits for the first prompt mark (OSC 133;A) and then for the
output to stay quiet 100 ms — the mark comes from precmd, before the prompt is drawn and the line
editor reads — or 5 s if no mark comes; without the integration, it types at once. `open_terminal` is unchanged.
**It also waits for the session's size** (3.45.0): given with `cols`/`rows`, or the pane's first
`resize_terminal`. The renderer opens a console before its pane exists, so every console starts at
100×30; typed then, an agent drew its first screen for that width and xterm reflowed it under the
agent once the pane was measured. The 5 s fallback still types the line when no pane ever sizes the
session.
**The line is written from a goroutine of its own** (`terminal-type`), never from the call that
opens the session nor from the loop that reads it. The shell echoes what it is typed and that loop
is what drains the echo: written from it, a line longer than the PTY holds waited for a reader
that was itself waiting. Measured on macOS 26 with zsh (2026-12-06): 600 characters went through,
1 500 never did — the console stayed blank, published no state, and the task that opened it read
"In progress" for good (found with a task whose goal was 2 826 characters; fixed in 3.34.0).
**Why**: typed rather than run directly, so the agent inherits everything the user's shell sets up
(PATH above all, which is where `claude` and `codex` live), and the shell is still there when the
agent exits. Waiting for the prompt is what keeps the line from showing twice: typed earlier, the
terminal driver echoes it and the shell's line editor then draws it again.
**Environment**: on top of `TERM=xterm-256color` an agent console sets `COLORTERM=truecolor` and
`TERM_PROGRAM=CoraFlow`, appended after the inherited environment so they replace inherited values.
Colour libraries (supports-color, termenv, crossterm) read `COLORTERM` to offer 24-bit colour; an
app opened from the Dock has none to inherit, and without it agents drew in 256 colours. Started
from iTerm, CoraFlow would pass on `TERM_PROGRAM=iTerm.app`, and a CLI would send iTerm's private
sequences to xterm.js. The dock terminal (`open_terminal`) keeps the environment it was ported with,
except for the locale below.
**Locale** (3.45.0, every terminal, agent or dock): when CoraFlow inherits none of `LC_ALL`,
`LC_CTYPE` or `LANG` — an app opened from the Dock inherits none, and the login shell's
environment contributes only `PATH` — the session gets `LC_CTYPE=UTF-8` on macOS (`C.UTF-8` on
Linux, nothing on Windows). In the C locale zsh padded Powerlevel10k's prompt gap of `·` byte by
byte, invalid UTF-8 that a new console drew as a line of `?` (measured 2026-12-08: `267 302 267 302
267` for five `·`). Only the encoding: the language of messages, dates and numbers stays the
user's, and an inherited locale is never replaced.

### AGT-007 Flow control
**Implementation**: `backend/terminal/registry.go` (`emitLoop`, `Ack`) · `terminal_ack` ·
`frontend/src/lib/agents/ack.ts`
**Behaviour**: a pane acknowledges each `terminal:output` once xterm has parsed it —
`terminal_ack { id, offset }` with the batch's *start* offset, one call in flight, the highest offset
winning. The first acknowledgement (the snapshot's `end`, after the replay) turns flow control on for
the session. While on, when what was emitted minus what was acknowledged passes 512 KiB the emit loop
stops reading the PTY — the reader blocks, the kernel's buffer fills, the program waits — and resumes
under 128 KiB. The quiet timer, typing and the deferred command are still served while paused.
`offset: -1` (the pane unmounts) turns it off.
**Why**: the approach xterm.js documents for a fast producer: `write` only buffers, so without a
bound a flooding agent fills the WebView's event queue, and the echo of a keystroke in a quiet
console waits behind it.
**Edge cases**: a paused session that gets no acknowledgement for 1 s stops waiting — a reloaded
renderer or a pane gone without its `-1` never freezes it — until a pane acknowledges again.
Acknowledging the start rather than the end of a batch avoids converting between Go's UTF-8 byte
offsets and JavaScript's UTF-16 lengths, at the cost of counting one batch (≤ 64 KiB) as still in
flight. A session no pane acknowledges — the dock terminal, a console scrolled out of view — is
never paused.

---

## The view

### AGT-010 Presets
**Implementation**: `frontend/src/lib/agents/presets.ts` · setting `agent_presets`
**Behaviour**: five built-in presets — Claude Code (`claude`), Codex (`codex`), OpenCode
(`opencode`), Gemini (`agy`) and Shell (no command) — plus the user's own, stored as JSON in the
`agent_presets` setting. A preset names a command, whether it starts in a worktree of its own by
default, and optionally a *resume* command (`claude --continue`, `codex resume --last`,
`opencode --continue`, `agy --continue` — each checked against its CLI's `--help`) used when a restored console is started again (AGT-013). agy's `--continue` is typed as the console's own folder's conversation (AGT-040). A user preset
whose id collides with a built-in or an earlier one is dropped, and so is a malformed entry —
never fatal.
**Editing** (3.15): a user preset can be edited in place (its id kept, so restored consoles still
find their resume command), and a built-in one with a command duplicated into the form as the
start of a user preset. A preset needs a label, unique among all presets ignoring case and
accents, and a command — the empty command is the built-in Shell's (`presetProblem`).
**Not done**: presets are not dimmed when their CLI is missing — nothing probes for it.

### AGT-011 Layout
**Implementation**: `frontend/src/lib/agents/layout.ts` · `AgentsView.tsx`
**Behaviour**: `auto` (a near-square grid of every console), `single` (the focused one), `columns`
(every console side by side, one row) and `grid` (two columns, as many rows as it takes). A maximized console overrides the layout until restored.
Only the consoles the layout shows are mounted; the rest keep running in Go and are redrawn from
its retained output (AGT-002) when shown again. The list on the left is every console, sorted by
what needs the user first (attention, waiting, running, idle, stopped).

### AGT-012 Attention
**Implementation**: `frontend/src/state/agentsStore.ts` (`attentionCount`, `projectAttentionCount`,
`announceAttention`, `notifySystem`) · `frontend/src/lib/agents/attention.ts` ·
`frontend/src/components/layout/sidebar/ProjectRow.tsx` · `backend/desktop/notify.go`
(`HostService.Notify`) · setting `agents_notify`
**Behaviour**: a console in `attention` or `waiting_input` counts toward the badge on *Agents* in
the navigation column and the "Next waiting (n)" button, which cycles focus through them. The *transition* into
`attention` — not its repetition — raises a toast, and only while the user is on another view.
**Per repository** (UX-REDESIGN IV.8): the same console also counts beside its project in the
navigation column's list of repositories, and in that row's accessible name, so the list says which
repository is waiting without the agents view being open. A console opened in a context folder
(AGT-029) belongs to no project: it counts on *Agents* and beside no repository. Picking a
repository there changes the project the app follows and nothing in the agents view — the list of
consoles is still every console of the workspace in view (AGT-047). The badge and "Next waiting"
count every workspace's: going to a console of another switches to that workspace.
**System notification**: while the window does not have focus, a console that starts asking
(`attention`, from any other state) or finishes a turn (`running` → `waiting_input`) raises a
system notification, "«title» needs you". Clicking it brings the window back, and the window's
focus then opens *Agents* on that console. On by default; Settings → Agent consoles turns it off
(`agents_notify` = `"false"`; it lived in the presets dialog until 3.15). A write that fails puts
the checkbox back and says why.
**Edge cases**: Wails' notification service is started on first use, not as an application
service: it refuses to start without a bundle identifier (`go run`, server mode), which as a
service would stop the app starting. Then, or when the user denied the permission, `Notify` answers
the reason and the renderer logs it once; the toast and the badge are unchanged. macOS asks for
the permission the first time.
Since 3.39.0 the same setting and the same `Notify` also announce a task that works with no
console and has come to need the person (`23-agent-tasks.md` TASK-043); coming back from one of
those shows the board, not a console.

### AGT-013 Restoring the layout
**Implementation**: `frontend/src/lib/agents/persist.ts` · setting `agents_layout` (version 1)
**Behaviour**: the consoles (title, preset, command, cwd, project, workspace, worktree, whether it
gets the repository's map, the conversation its agent was last in — AGT-043 — and its own folders —
AGT-044) and the layout are
saved, debounced 300 ms after each change. On the next start they come back **stopped**: nothing
is launched without the user. Starting one runs its preset's resume command when it has one,
otherwise its command; a Claude console's `--continue` is then its own conversation, not its
folder's latest (AGT-043). Scrollback is not saved.

### AGT-014 Typing
**Implementation**: `frontend/src/state/agentsStore.ts` (`write`, `sendInOrder`)
**Behaviour**: each console has at most one `write_terminal` in flight; what is typed meanwhile is
joined and sent next. Consoles linked with *mirror typing* receive every keystroke typed into any
of them.
**Why**: separate asynchronous calls may arrive out of order — measured: `echo` typed quickly
reached the shell as `ehco`.

### AGT-015 Colours and font
**Implementation**: `frontend/src/lib/agents/terminalTheme.ts` · `AgentTerminal.tsx`
**Behaviour**: the terminal's palette is read from the app's `--cf-*` tokens, so it follows the
theme. The font prefers an installed Nerd Font (`MesloLGS NF`, JetBrainsMono, Hack, FiraCode)
before the system monospace, because prompt themes and agents print its glyphs. The first 12
consoles on screen (`WEBGL_PANE_LIMIT`, `layout.ts`) draw with WebGL when available; the rest start
on the DOM renderer, and a context lost anyway falls back to it.
**Why the cap** (measured in Chrome, server mode, `auto` layout, shell consoles): browsers keep a
fixed number of live WebGL contexts — Chromium 16. With 16 consoles none was lost; with 24 the
8 *oldest* — the first consoles of the grid — lost theirs and were redrawn on the DOM renderer
after xterm's ~3 s wait, with a console warning each. With the cap, 24 consoles open 12 contexts
and lose none. Frames stayed at p50 8.3 ms / p99 10.3 ms with no long task in every case — idle,
and with 4 consoles flooding (two on WebGL, two on the DOM renderer) — because the flow control
(AGT-007) bounds what reaches xterm. WebKit's own cap was not measured.
**Not changed**: `cursorBlink` stays on. xterm blinks only the focused terminal's cursor —
measured: 16 idle consoles issued ~4 WebGL draws per second in all.
**Why xterm.js**: inside a WebView it is the mature choice (VS Code's terminal), with the WebGL
renderer, flow-control hooks (the write callback) and the addons used here. ghostty-web is a
proof of concept without published benchmarks; wterm renders to the DOM; a native terminal view
would put a second renderer beside the WebView on each OS.

### AGT-016 Blocks
**Implementation**: `frontend/src/lib/agents/blocks.ts`
**Behaviour**: with shell integration, each command is a block from OSC 133 C to D: a 2 px bar on
the left edge, green for exit 0 and red otherwise. `Mod+↑/↓` jumps between blocks, `Mod+F`
searches, a right-click opens the block's menu: copy its output, and — in a console that is not an
agent's — send it to an agent or ask one to fix a failed command (AGT-055).
**Not done**: collapsing a block — xterm cannot hide lines of its buffer.

### AGT-017 Where a worktree starts and where it is merged
**Implementation**: `NewAgentDialog.tsx`, `WorktreeDialog.tsx`, `frontend/src/lib/agents/branches.ts`
**Behaviour**: a console launched in a worktree starts from a branch the user picks — every local
branch, the checked-out one first and preselected, then the remote-tracking ones (`origin/HEAD`
left out). That base is saved with the console (AGT-013; `base: null` for one saved before it
was kept). Its worktree dialog merges into a local branch the user picks, preselected as the base
— for a remote base, its local namesake — else the checked-out branch. Ahead/behind are counted
against the chosen branch (`worktree_list` `against`). The merge is `worktree_merge` (GIT-053):
into the checked-out branch it is the ordinary merge and a conflict opens Changes; into any other
it never touches the working copy, and a conflict writes nothing and tells the user to check that
branch out and merge from there.
Before merging, the dialog shows what the merge would bring in (`worktree_diff`, GIT-054) with
the app's diff viewer, recomputed when the target changes.
Since 3.41.0 the dialog's main button is **Bring in** (AGT-037), which leaves the work in the
target as uncommitted changes; the merge described here is "Merge with a commit", beside it. The
target, its preselection and the ahead/behind count are the same for both.
**Why**: with only "the current branch" at both ends, switching branch between launching and
merging silently put the agent's work on another branch.

### AGT-018 The repository's map for an agent
**Implementation**: `backend/terminal/context.go` (`planContext`, `withContext`, `agyServers`) ·
`backend/terminal/antigravity.go` (`AgyPluginFiles`, `AgyServerRules`) ·
`backend/app/agentcontext.go` (`AntigravityPlugin`) · `frontend/src/lib/agents/context.ts` ·
`NewAgentDialog.tsx` · `CommandPreview.tsx`
**Behaviour**: a console whose command starts `claude`, `codex` or `agy` (by its first word, a path
or `.exe` included) can be launched with "Give it the repository's map", on by default. It is then
handed, as MCP servers: CoraFlow's code map for the console's folder — this binary as
`codemap-mcp --root <cwd>` (CODEMAP-015), the worktree when it has one — and the enabled MCP
servers of the workspace it was launched in. The agent asks them when it needs to; nothing is put
in its prompt. The choice is saved with the console and holds when it is started again.
- **Claude Code**: `--mcp-config <file>` right after the program's name. The file is
  `{base}/agents/mcp-<first 8 hex of sha256(cwd)>.json`, mode 0600, rewritten on each launch.
  Without `--strict-mcp-config`, so the user's own servers stay.
- **Codex**: one `-c 'mcp_servers.<name>={command=…,args=[…]}'` per server, before any subcommand.
  A server with an environment is left out: on a command line its credentials would be visible to
  every process. The dialog says so.
- **Antigravity** takes no server on its command line; it loads the plugins it finds in its
  workspace's `.agents/plugins/`, servers included. So the console's folder is given a plugin of
  CoraFlow's own, `.agents/plugins/coraflow/` — `plugin.json`, whose description marks it as
  CoraFlow's, and `mcp_config.json` with the servers in agy's format — rewritten at every launch,
  the manifest first, and kept out of `git status` by a line in the repository's `info/exclude`
  (the shared one from a worktree), written before the files. Git reads that file from the
  checkout's top, so the line names the folder from there: `/.agents/plugins/coraflow/` for a
  console at the top, `/services/api/.agents/plugins/coraflow/` for one in `services/api` — the
  prefix is `git rev-parse --show-prefix`, with `\`, `*`, `?` and `[` escaped so a folder's name is
  never read as a pattern. A server with an environment is left out: its credentials
  would sit in a file inside the repository. The session's settings (AGT-040) allow
  `mcp(coraflow_codemap/*)` and `mcp(codemap/*)` (`<plugin>_<server>`), so the map is asked
  without a prompt; a workspace server asks as any other does. Before 4.0.0 renamed the app the
  plugin was `.agents/plugins/codeflow/`; agy would load both, so writing the new one removes the old
  one when it is the app's own — plain folders, the old version's manifest, nothing in it tracked —
  and leaves it otherwise.
- Any other command runs unchanged.
**Edge cases**: a workspace server named `codemap` is left out, so it cannot replace the map
unseen. **The plugin is never written over something that is not CoraFlow's**: a folder of that name
that holds something and whose `plugin.json` is missing or another's, one the repository tracks, or
a link or a file anywhere along `.agents/plugins/coraflow` (a link could lead out of the folder).
The console is then handed no server, and the preview says which folder stood in the way instead of
listing them. A folder of that name with **nothing in it** is nobody's and is filled: it is what a
launch leaves when it fails after making the folder — and the manifest is written first so that a
launch failing between the two files leaves a folder the next one still takes for its own. A folder
that is not a repository gets the plugin too: there is no `git status` to keep it out of. The plugin
is the folder's, not the console's: it stays when the console closes — every Antigravity console
opened there loads it — and a console later opened there without the context still finds it, and
is asked before each call of the map, since only a console given the context allows it. With this binary's path unknown, only the workspace's servers are handed. Arguments are
single-quoted for the POSIX shells consoles run in (resolveShell). SEC-007 holds: nothing is added
to the process's environment.
**Why the map rather than a prompt**: the repository-map pattern (aider, RepoMapper, codetree)
lets the agent ask "who calls this, what breaks" when it needs to, instead of paying for the whole
map in every conversation.
**Not done**: OpenCode — it takes no server on its command line, and `OPENCODE_CONFIG_CONTENT` would
mean adding to the environment.

**How Antigravity's was measured** (agy 1.5.27, 2026-12-08, one headless turn each on its cheapest
model). Its own documentation names only `~/.gemini/config/mcp_config.json` and a plugin's, and `agy
mcp list` lists neither of the two below; a turn showed both work: a workspace's
`.agents/mcp_config.json` and a plugin in `.agents/plugins/<name>/` each made the nine `codemap_*`
tools appear. A call with no rule was refused for want of a permission headless mode cannot prompt
for — interactively, it asks — and went through with the two rules above allowed. The plugin was
chosen over the workspace's `mcp_config.json`, which a repository may well have of its own: beside
CoraFlow's plugin, both load.
**An unattended turn** is handed the same servers, from the same function and in the same encoding
(`ClaudeMCPConfig`), since `23-agent-tasks.md` TASK-037 — with three differences that follow from
nobody watching it: a file of its own that is deleted with the turn, `--strict-mcp-config`, and the
map alone for a turn that only reads.

### AGT-019 The workspace's instructions and skills for an agent
**Implementation**: `backend/terminal/context.go` (`prepareExtras`, `planContext`, `shellSubstitutes`)
· `backend/app/agentcontext.go` (`Instructions`, `Skills`, `stageForClaude`, `syncForCodex`) ·
`backend/workspaces/commands.go` (`AgentInstructionsKind`) · `backend/workspaces/skills.go`
(`CopySkill`) · `frontend/src/components/settings/AgentConsoleSettings.tsx`
**Behaviour**: written here, not ported. Under the same checkbox as AGT-018 (now "Give it the
workspace's context"), a console launched in a workspace also gets:
- **Instructions**: the workspace's `agent_instructions` prompt (Settings → Agent consoles; no
  built-in default, blank means none). Written to `{base}/agents/instructions-<hash(cwd)>.md|.toml`,
  mode 0600. Claude: `--append-system-prompt-file '<.md>'` (verified with Claude Code 2.1.336).
  Codex: `-c "developer_instructions=$(cat '<.toml>')"`, the file holding the text already encoded
  as one TOML basic string, which the shell substitutes into exactly one argument without expanding
  anything inside it (asserted by running it through `sh`); Codex adds them to its own instructions
  and AGENTS.md rather than replacing them. Only when the console's shell is bash, zsh, sh, dash,
  ksh, mksh or fish; otherwise Codex gets no instructions.
- **Skills**: the workspace's enabled skills. Claude: laid out as a plugin named `workspace` in
  `{base}/agents/skills-console-<hash(workspace)>/` (`.claude-plugin/plugin.json` and
  `skills/<name>`, rebuilt aside and renamed into place on each launch) and handed over with
  `--plugin-dir` — nothing is written into the repository, and a console sees each as
  `workspace:<name>`. Until 3.49.0 they were a folder of `.claude/skills` granted with `--add-dir`,
  which Claude Code asks about on every start (AGT-045). Codex reads skills only from
  `.agents/skills` between its working directory and the repository root, so they are copied into
  `<cwd>/.agents/skills/<name>`, disabled ones removed, and `/.agents/skills/<name>/` added once to
  the file `git rev-parse --git-path info/exclude` names (the shared one from a worktree), so
  `git status` stays clean. The line names the folder from the checkout's top, as AGT-018's does:
  with the console in `services/api` it is `/services/api/.agents/skills/<name>/`.
**Edge cases**: the text never goes on a command line or into an environment (SEC-007). Codex's
copy keeps WS-006's guards: only folders named after one of the workspace's skill rows are touched,
and never one the repository tracks (`git ls-files`) — that is the project's own skill. A console
**resumed** by Claude keeps the instructions of its first launch (`--system-prompt-snapshot`, on by
default). Two consoles of one workspace launched at once each stage aside; the loser of the rename
uses the winner's copy.
**Not done (AGT-019)**: OpenCode, as in AGT-018 (Antigravity is told the instructions as its first
message and finds the skills where Codex does: AGT-040). Skills for the review and chat runs (WS-006's
original purpose) are not handed yet: those run with `--setting-sources user`, under which
`--add-dir` loads no skills, and are left for a separate change.

### AGT-020 An opening task, and the command previewed
**Implementation**: `frontend/src/lib/agents/context.ts` (`acceptsInitialTask`, `initialTaskFor`, `shownWithTask`) ·
`backend/terminal/preview.go` (`previewContext`) · command `plan_agent_command` ·
`frontend/src/components/agents/CommandPreview.tsx`
**Behaviour**: written here, not ported.
- **Opening task**: for a Claude or Codex preset whose command has no subcommand (`codex resume`,
  `claude mcp`…) and is not Claude's `-p`/`--print`, the launch dialog takes an optional task. It
  is handed over after `--` as the CLI's positional prompt (`claude [prompt]`, `codex [PROMPT]`)
  — without `--`, Claude's multi-valued `--add-dir` (AGT-019) read the task as one more directory
  and started without it (found in the E2E run, Claude Code 2.1.336) — on that first launch only:
  the console stores the preset's own command, so restarting it — which uses the resume command —
  never sends the task again. How it travels is AGT-034: beside the command, through a file.
- **Preview**: a collapsed "Show the command that will run" asks `plan_agent_command {cwd, command,
  workspace_id}` for exactly what `open_agent_terminal` would type with the context on — the same
  `planContext`, the same paths — plus the servers handed over, those Codex skips for carrying an
  environment, whether the instructions go along (or why not) and the enabled skills. It writes no
  file and copies no skill. With the context off it shows the preset's command — on the model
  and the effort chosen for the console, when there are any (AGT-036). A task is shown
  the way it is typed — `-- "$(cat task.md)"`, named by its file and never quoted (`shownWithTask`).
**Edge cases**: the preview uses the project's folder; a console launched into a new worktree gets
the same flags with that worktree's file paths (the hash of its folder). The `--settings` flag a
Claude console is also launched with (AGT-021) is not in the preview: its file lives in a folder
named after a session that does not exist yet.

### AGT-021 An agent that reports its own state
**Implementation**: `backend/terminal/hooks.go` (`RunHook`, `prepareHooks`, `drainHookEvents`) ·
`backend/terminal/state.go` (`tracker.hook`) · `backend/terminal/registry.go` (`EnableAgentHooks`,
the emit loop's hook tick) · `main.go` (`--agent-hook`) · `frontend/src/lib/agents/status.ts`
(`stateLabel`)
**Behaviour**: written here, not ported. AGT-004 infers an agent's state from its output. Claude
Code runs hooks at each step of its own lifecycle, so a console that launches it — an agents-view
session whose command's first word is `claude`, and which carries no `--settings` of its own — is
typed with `--settings '<file>'` right after the program's name. Every agents-view console has a
folder of its own, `~/CoraFlow/agents/hooks/<session id>/` (0700; AGT-022 uses it too); the file is
`settings.json` in it (0600) and registers one `command` hook for
each of `SessionStart`, `UserPromptSubmit`, `PermissionRequest`, `Notification`, `Stop` and
`SessionEnd`. `--settings` adds to the user's settings: their own hooks keep running, and nothing
is written into `~/.claude` or the repository.

Each hook runs **this binary** as `CoraFlow --agent-hook <session folder>`. It reads the event on
stdin, writes a file holding only `hook_event_name`, `session_id`, `notification_type` and
`tool_name` into the folder (under a temporary name, then renamed), and exits 0 — before a window,
a log or the database is touched. The session's emit loop reads the folder every 200 ms, oldest
event first, and removes what it read.

| Event | Effect on the session |
|---|---|
| `SessionStart` | `exact` on; not in a turn |
| `UserPromptSubmit` | `exact` on; in a turn |
| `PermissionRequest` | `asking = permission`, `asking_tool` = the tool — except for `AskUserQuestion`, the agent's question to the person, which is `asking = input` |
| `Notification` `permission_prompt` | `asking = permission` when nothing is being asked yet; otherwise nothing (it announces again what `PermissionRequest` already said) |
| `Notification` `agent_needs_input`, `elicitation_dialog` | `asking = input` |
| any other `Notification` | nothing |
| `Stop` | not in a turn |
| `SessionEnd` | `exact` off: the agent is gone and the output is all there is again |
| a bare Esc written by the person, in a turn | not in a turn, nothing asked — Claude Code sends no `Stop` for it (AGT-056) |
| (any) | `dialog` = `exact`, in a turn and something asked (AGT-056) |

While `exact` is on, the state is decided in this order: `exited` · `attention` (a bell, or
`asking` not empty) · `running` (in a turn) · `waiting_input`. The quiet timer and the printed
output no longer decide anything: a turn that prints nothing for a minute is still `running`, and a
prompt box redrawn while the agent waits is not. `asking` is cleared by typing into the session and
by `SessionStart`, `UserPromptSubmit`, `Stop` and `SessionEnd`. Every `session_id` reported is kept
as `agent_session`, and outlives `SessionEnd`.

The renderer names the dot from these: *Asking for permission to use Bash*, *Needs your answer*,
and — for a `waiting_input` that is `exact` — *Finished its turn* instead of *Waiting for input*.
**Why**: "quiet for 1.5 s inside a command" is a guess that is wrong both ways — an agent thinking
without printing reads as waiting, and one redrawing its prompt reads as working — and it cannot
tell a finished turn from a permission dialog, which is the one state the grid exists to surface.
**Why a `command` hook and a folder**: measured 2026-12-04 with Claude Code 2.1.336, an `http` hook
to `127.0.0.1` was answered `HTTP 403` and never reached its listener on a machine whose Claude
Code sandboxes network access, while the `command` hook ran. A folder needs no port, no token and
no socket, and is the same on every platform.
**Why not the tool events**: every hook is a process. `PreToolUse` and `PostToolUse` would be two
per tool call, for nothing the other events do not already say.
**Edge cases**:
- A hook never fails the agent: `RunHook` answers 0 for a missing folder, unreadable input or an
  unknown event — an exit code of 2 would block a prompt or keep a turn from ending, and a state
  dot is not worth that. A lost event costs the exactness of the dot until the next one.
- Setting the hooks up fails (the folder cannot be written) → the console opens with its command
  untouched and AGT-004 applies. The same when the registry was never told where this binary is.
- A command that already has `--settings` is left alone: a second one would compete with the user's.
- The status's `command` is the command as asked for, without the flag — it is what restarting the
  console types, and the folder it names is gone by then.
- A session's folder is removed when the session ends, and the whole hooks folder at start-up: no
  session outlives the application.
- Codex and every other CLI report nothing and stay on AGT-004.
**Security**: the prompt, the tool's input and the assistant's message arrive on the hook's stdin
and are **not** written to disk. The hooks need nothing from the environment: the folder travels
in the hook's own command line. An event file is the user's own data in a 0700 folder; forging one
moves a state dot and nothing else.
**Measured** (2026-12-04, macOS, Claude Code 2.1.336, the server-mode build): a console opened on
`claude -- '<task>'` went `idle` → `running` (exact) → `waiting_input` (exact) with the agent's
session id; a question from the agent turned it to `attention` within a second, and answering it
back to `running`; `/exit` returned it to the inferred `idle`; closing it removed its folder. One
hook costs about 0.1 s of this binary starting, six times a turn at most.
**Not verified**: Windows — the hook's command line is double-quoted there, for cmd and Git Bash
alike, and has not been run. A permission dialog for a tool other than the agent's question was
not provoked in the real run (the test machine's permission mode approves on its own); it is
covered by the unit tests only.

### AGT-022 What an agent declares about itself
**Implementation**: `backend/terminal/agenttools.go` (`AgentTools`) · `backend/terminal/hooks.go`
(`Declare`, `SessionEnv`) · `backend/terminal/state.go` (`tracker.hook`) · `main.go` (the
`codemap-mcp` branch) · `backend/codemap/mcp.go` (`MCPExtension`) ·
`frontend/src/lib/agents/status.ts` (`stateLabel`, `withNote`)
**Behaviour**: written here, not ported. Three things about an agent cannot be read from its output
or its hooks: that the task it was given is *finished* (a turn ending is not that), that it cannot
go on without the person, and that something deserves their eye while it keeps working. It says
them through three tools on the MCP server every agent console with the repository's map is
already handed (AGT-018), so Claude Code and Codex alike can call them:

| Tool | Argument | Effect on the console |
|---|---|---|
| `task_done` | `summary` | `declared = done`, `note` = the summary. The state is unchanged — the turn still ends when it ends — and a `waiting_input` console is then named *Ready for review* |
| `ask_user` | `question` | `asking = input`, `note` = the question → `attention`. It **outlives the end of the turn**, unlike a permission left open, because asking is why the turn ended |
| `notify` | `message` | `attention`, as a bell is; `note` = the message unless a question or a finished task is already being shown |

The text is trimmed, refused when blank (the tool answers an error the model reads) and cut at 600
bytes on a character boundary. Each tool answers one sentence telling the agent what to do next:
end the turn, stop and wait, or carry on. The server's instructions gain four lines saying when to
call each.

**How a tool finds its console**: every agents-view console — whatever it runs — gets the folder
AGT-021 describes and its path in `CORAFLOW_AGENT_DIR`, in the shell's environment. The agent's CLI
inherits it and so does the MCP server that CLI starts; `main` reads it there and adds the tools
only when it is set. A declaration is an event file in that folder, read by the same loop, under
names no CLI's hooks use (`CoraFlowTaskDone`, `CoraFlowAskUser`, `CoraFlowNotify`). A declaration
does not make the state `exact`: for a CLI with no hooks the rest is still inferred.

**What clears it**:
- `declared` and its note: the next `UserPromptSubmit` for an agent that reports its turns; for one
  that does not, the person typing into the console — the only sign there is of a new task.
- A question and its note: the person typing, or the next `UserPromptSubmit`.
- A notice: the person typing, like any other attention.

The renderer shows the note on the console's row in the list, under its project, and after the
state's name in the dot's tooltip.
**Why tools rather than parsing the output**: "done" in an agent's prose is not a commitment, and
a question mark is not a question to the person. A tool call is the agent choosing to say it.
**Edge cases**:
- A console launched without the repository's map has no server to carry the tools; its state is
  what AGT-004 and AGT-021 give it.
- The same binary serving the map for an AI run CoraFlow started itself (ARCHIFY-007, `codemap_ask`)
  has no `CORAFLOW_AGENT_DIR` and offers the nine map tools only.
- Claude Code asks permission before an MCP tool's first use unless the user allowed the server;
  that request shows as a permission for `mcp__codemap__task_done` (AGT-021) until answered.
**Security**: `CORAFLOW_AGENT_DIR` names a folder under `~/CoraFlow/agents/hooks/`, never a
credential (SEC-007 is about those). The note is the agent's own words about its own work; it is
kept in memory for the life of the session, emitted in `terminal:state`, and never stored.
**Measured** (2026-12-04, macOS, Claude Code 2.1.336, the server-mode build): asked to call
`task_done`, the agent did; the console showed `declared = done` with its summary while still
`running`, then `waiting_input`. The next prompt cleared it. Asked to call `ask_user`, the console
went to `attention` with the question and **stayed there after the turn ended**, until a key was
typed. No permission was asked for either tool on that machine.
**Not verified**: an agent calling the tools *unprompted* — in the real run it was told to. Codex.
Windows. `notify` in a real run (in-memory MCP connection and unit tests only).

### AGT-023 Checking an agent's work, and sending it back
**Implementation**: `backend/agentwork/` (`Check`, `Flags`) · `backend/git/worktree.go`
(`WorktreeChanges`) · `backend/ai/fixworktree.go` (`RunVerification`) ·
`frontend/src/components/agents/WorkCheckPanel.tsx` · `frontend/src/lib/agents/workCheck.ts`
**Behaviour**: written here, not ported. An agent that says it is done has been believed so far.
The worktree dialog (AGT-017) now checks: `check_agent_work(repoPath, branch, target, projectId?)`
finds the worktree of `branch`, reads everything it holds that `target` does not, and answers

```
{ verification: { command, passed, output } | null, flags: [{ kind, file, line, detail }] }
```

- **Verification** is the project's own command — the one a fix is checked with (AI-062, Settings
  → Review) — run in the worktree through the platform's shell, with the same ten-minute limit,
  the same environment that carries no credential (SEC-007) and the end of its output kept. `null`
  when the project has none, or when no project was named.
- **Flags** are the changes that make such a command pass without the work being right, found by
  reading the diff — no model is asked:

| `kind` | What was changed |
|---|---|
| `test_deleted` | a test file was deleted |
| `test_removed` | a line declaring a test was deleted from a test file that stays, and the same declaration was not added back elsewhere in that file |
| `test_skipped` | a line that tells a test not to run was added to a test file (`t.Skip`, `it.skip`, `xit`, `@Disabled`, `@pytest.mark.skip`, `[Ignore]`…) |
| `check_silenced` | a line that tells a linter or a type checker to look away was added to any file (`//nolint`, `eslint-disable`, `@ts-ignore`, `# noqa`, `# type: ignore`, `@SuppressWarnings`…) |
| `hook_changed` | a file under `.githooks/`, `.husky/`, `.lefthook/` or `git-hooks/`, or `lefthook.yml`, `.pre-commit-config.yaml`, `.overcommit.yml`, was created, changed or deleted |
| `agent_config_changed` | what an AI agent reads about how to behave here was created, changed or deleted: anything under `.claude/`, `.codex/`, `.cursor/`, `.opencode/`, `.gemini/`, `.agents/`, `.ai/`, `.windsurf/`; `AGENTS.md`, `CLAUDE.md`, `GEMINI.md` at any depth; `.mcp.json`, `.cursorrules`, `opencode.json`, `.github/copilot-instructions.md` |
| `dependencies_changed` | a manifest or a lockfile was created, changed or deleted (`package.json`, `pnpm-lock.yaml`, `go.mod`, `go.sum`, `requirements*.txt`, `pyproject.toml`, `Cargo.toml`, `pom.xml`, `build.gradle(.kts)`, `*.csproj`, `pubspec.yaml`, `Gemfile`, `composer.json`…) |

The last three are about **where** a change is, not what it says: one flag for the file, `line` 0,
no `detail`, and the first of the three that matches (an agent's own hook is `agent_config_changed`).
They exist because those files decide what runs on the person's machine and what the next agent is
told, and a task seldom has reason to touch them. `.git/hooks` is **not** covered: git does not
track it, so no diff shows it.

A flag accuses nothing. Deleting a test is sometimes the right change; the flag makes sure the
person saw it. `line` is on the new side of the file, 0 for a line that is gone or a whole file;
`detail` is the line of code, cut at 160 bytes. At most 50 flags are answered.

What is read is **wider than the merge preview** (GIT-054): the branch's commits since its merge
base with `target` *and* the uncommitted edits to tracked files — an agent that has not committed
did the work all the same, and the command runs on the directory as it is. Untracked files are
not read: git has no diff for them.

The dialog shows how the check came out in one line — a failing command outranks flags, and flags
outrank a pass — then the command's output and the flags, which are also written under their
lines in the diff. Below it, a note is **sent back to the agent**: typed into its console as its
next turn, optionally with what the check found (the failing command, the end of its output, each
flag with its place). The message is one line — a line break typed into a terminal submits what
precedes it — and its fixed wording is English, because the agent reads it.

**Edge cases**:
- Only a worktree CoraFlow created is checked (`Managed`). A branch that has none, or whose
  worktree is the user's own checkout, is refused: a branch name is not reason enough to run a
  command there.
- A check belongs to the target it was made against; picking another target clears it.
- Sending needs a running console. The text and the Enter that submits it are two writes: sent
  together, Claude Code takes the line break as part of a paste and waits.
- A task under review whose agent is sent back goes to "In progress" by itself (TASK-003).
- Nothing is written by a check: no commit, no merge.
**Security**: the command is the project owner's, typed into Settings for that repository — the
same trust as a script in its `package.json`. It is never taken from the agent or from the diff.
- With comments on lines (AGT-024), the message carries them too, between the note and the
  findings.
**Measured** (2026-12-04, macOS, the server-mode build): in a worktree whose one commit deleted a
test file, the check answered "Changes to look at: 1 — test file deleted" with the file, and said
the project had no verification command; sending put the findings into the console as one line,
submitted.
**Not verified**: a verification command and flags under a line of the diff in the running app
(tests only). Windows (`cmd /C`). The patterns are conventions, not parsers: a framework's
unusual skip marker is missed, and a string literal that looks like one is flagged.

### AGT-024 Comments on the lines of an agent's changes
**Implementation**: `frontend/src/components/agents/WorktreeDialog.tsx` ·
`frontend/src/components/agents/LineCommentNote.tsx` · `frontend/src/components/git/DiffView.tsx`
(`DiffNotes.pick`) · `frontend/src/lib/agents/workCheck.ts` (`withComment`, `feedbackMessage`)
**Behaviour**: written here, not ported. A note about the whole change (AGT-023) is the wrong
shape for "this line": the worktree dialog's diff takes comments on its lines. With "Comment on
lines" ticked, each line number on the new side is a button; pressing it opens a field under that
line. Enter saves, Shift+Enter is a line break, Escape leaves the comment as it was. A saved
comment is shown under its line with a way to edit it and a way to remove it.

The comments are sent with the note, as part of the same one-line message (AGT-023):
`Review comments: <path>:<line> — <text>; …`, in the order of the files and their lines, each
comment's own line breaks turned into spaces. They are counted beside the Send button, and a
message made of comments alone can be sent.

**Edge cases**:
- A line holds one comment; pressing its number again edits it. A comment saved blank is removed.
- Only lines that exist on the new side can be commented: a deleted line has no number the agent
  could find.
- A diff that carries comments, or is being commented, is read unified — the split view has no
  rows to write between. Unticking the box with no comment written gives the split view back.
- Comments live as long as the dialog. They are a message being written, not a record: nothing
  is stored, and closing the dialog without sending discards them.
**Measured** (2026-12-04, macOS, the server-mode build): with the box ticked, pressing line 13 of
a changed file opened the field; Enter saved the comment under the line; "With comments on lines:
1" appeared beside Send, and sending put `Review comments: AGENTS.md:13 — …` into the console.
**Not verified**: editing and removing a saved comment in the running app (component test only).

### AGT-025 The AI's review of an agent's work
**Implementation**: `backend/agentwork/check.go` (`Review`, `RegisterReview`) ·
`backend/changereview/changereview.go` (`ReviewWorktree`) · `frontend/src/components/agents/WorkReviewPanel.tsx`
· `frontend/src/lib/agents/workCheck.ts` (`reviewFindingsForAgent`)
**Behaviour**: written here, not ported. `review_agent_work(repoPath, branch, target, projectId,
runId, storyUrl)` has the AI review what the worktree of `branch` changed over `target` and answers the
review's markdown. It is the analysis of local changes (AI-024) pointed at another checkout, not a
second pipeline: the same template (`analyze_template`), contexts, MCP servers, routing key
(`analyze`), structured output and grounding (REVIEW-041). What differs:

- **The diff** is the one the check reads (AGT-023): the worktree's commits since the merge base
  with `target` and its uncommitted tracked edits. The `SCOPE:` line is the branch scope's.
- **The engine runs in the worktree**, so the files it opens are the ones the diff describes.
- **Nothing is stored.** No `job_history` row is written, done or failed: filed under the project,
  the answer would stand in for the last analysis of the project's own changes. It lives as long
  as the dialog, like the check's report, and is dropped when the target changes.
- **A user story is optional**: the person may paste the address of the story the agent's task was
  written for, and the review reads it like any other (`24-user-story.md`, `STORY-004`).

`runId` streams the run on `ai:output` and stops it with `cancel_ai_run`. The dialog shows the
findings as cards without "Fix with AI" — that writes into the user's checkout, and these are about
the agent's. Instead they go back to the agent: with "Include the AI's findings" ticked (the
default once there are any), the message of AGT-023 carries `A code review found: <path>:<line>
(<severity>) <title>, …` after the line comments — the twelve gravest, then `and N more`.

**Text nobody typed is written inert.** The console may be a plain shell, or an agent that has
exited back to one, and a shell runs what a backtick or `$(…)` holds. So every part of the message
that comes from a model, a command's output or the diff — these findings, and the check's command,
output and flagged paths (AGT-023) — has its backticks turned into single quotes and each of
`$ ; | & < > \ !` into a space before it is written. The person's own note and line comments go
as typed: they are theirs.

**Edge cases**:
- Only a managed, non-prunable worktree is reviewed, resolved from the branch by the backend; the
  caller never names a directory (`ErrNoWorktree` otherwise).
- Nothing over `target` → `NOTHING_TO_ANALYZE: ` (XLANG-015), shown as a state, not as a failure.
- A console with no project offers no review: the methodology and the engine are the project's
  workspace's.
- Registered only with a database, like the review commands it reuses.
**Measured** (2026-12-04, macOS, the server-mode build, Claude as the engine): a worktree whose one
commit added a four-line Go function was reviewed in about a minute; three findings came back as
cards (a division by zero among them), "Include the AI's findings (3)" appeared beside Send, and
sending wrote them into the console as one line. That console was a plain shell and ran the words
the findings had in backticks as commands — which is what the inert rule above was written for.
**Not verified**: the inert message in the running app (unit test only). Stopping a review from
the dialog. Windows.

### AGT-026 Handing an agent's work over as a draft pull request
**Implementation**: `frontend/src/components/agents/WorktreeDialog.tsx` (`deliver`) ·
`frontend/src/components/layout/CreatePrModal.tsx` (`AgentWorkDelivery`)
**Behaviour**: written here, not ported. The worktree dialog had two ways out — merge the branch
here, or throw it away (GIT-053). "Draft PR" is the third: the work is offered for review on the
project's host instead. It opens the ordinary pull-request form on the agent's work:

- **Source** is the agent's branch and **target** the branch chosen in the dialog; both can still
  be changed. "Draft" starts ticked — the work is offered, not declared ready — and can be unticked.
- **The branch is pushed first.** It lives in a worktree and has usually never left the machine,
  so creating runs `git push -u origin <branch>` in the worktree (`git_push` with `setUpstream`),
  then `create_pull_request`. The form says so under the branches. If the source was changed to
  another branch, nothing is pushed: that is the ordinary form again.
- "Generate with AI" drafts the title and description from the two branches, as it always did.
- No new command: `git_push`, `generate_pr_description` and `create_pull_request` are the ported
  ones.

**Edge cases**:
- Only what is committed travels. With uncommitted files in the worktree, their count is said and
  confirmed before the form opens.
- A push that fails opens no pull request; its error is shown and the form stays.
- Offered only for a console launched in a project (the host is the project's), and only when the
  branch is ahead of the target.
- Cancelling the form returns to the worktree dialog. Once the pull request exists the dialog
  closes and **the worktree stays**: its branch is the pull request's, and the agent can still be
  sent back to it.
- A project with no linked host is refused by `create_pull_request` as for any other branch — after
  the push, which has by then happened.
**Measured** (2026-12-04, macOS, the server-mode build, a GitHub project): a worktree with one
commit and one uncommitted file, target changed to `main` — the count of uncommitted files was
asked about first; the form opened on the agent's branch into `main` with "Draft" ticked and the
push said; creating pushed the branch and opened a draft pull request, the dialog closed and the
worktree was still there. The pull request was closed and its branch deleted afterwards.
**Not verified**: a failing push in the running app (component test only). "Generate with AI" on
an agent's branch. Azure DevOps. Windows.

### AGT-027 Where each of an agent's turns began
**Implementation**: `backend/git/turns.go` (`SnapshotTurn`, `ListTurns`, `RestoreTurn`) ·
`backend/terminal/registry.go` (`OnAgentTurn`) · `backend/app/registry.go` (`snapshotTurn`) ·
`frontend/src/components/agents/TurnsPanel.tsx`
**Behaviour**: written here, not ported. An agent that went wrong three turns ago leaves two bad
choices: discard everything, or untangle it by hand. So the checkout is snapshotted as each turn
begins, and any file can be put back as it was then.

**When**: a console whose agent reports `UserPromptSubmit` (AGT-021 — today, Claude Code) has the
folder it was opened in snapshotted, off the console's own loop. It is the same snapshot an AI run
is protected by (GIT-022): a commit built through a temporary index, so HEAD, the branch and the
staging area never move, and untracked files are in it while ignored ones are not. A turn that
begins with the checkout exactly as the last snapshot left it adds none.

**Where**: `refs/worktree/codeflow/turns/<id>`. `refs/worktree/` is git's per-worktree namespace:
another worktree of the repository does not see these refs, they take none of the repository's
twenty undo slots (GIT-023), and `git worktree remove` deletes them with the worktree. A checkout
keeps its last 30. The id begins with the nanosecond it was taken at, which is what orders them.

| Command | Does |
|---|---|
| `list_agent_turns(repoPath)` | The checkout's turns, newest first: `id`, `created_at` (seconds), and `changed_paths` — what going back to it would change **now**, computed on each call |
| `restore_agent_turn(repoPath, turnId, paths?)` | Writes those paths back as the snapshot has them — all that differ when `paths` is empty — and returns what it wrote |

Restoring is GIT-024's: blobs written straight into the working tree, a file the snapshot does not
have deleted. No checkout, no reset: what the agent committed since stays committed, and the
restored files read as an uncommitted change on top.

The worktree dialog lists the turns that have something to go back to, each with its time and its
files; "Restore" puts one file back and "Restore all" every one, after a confirmation that says how
many files and from when. The dialog then reads the worktree again.

**Edge cases**:
- `repoPath` may be a folder below the checkout's top; paths are always the checkout's.
- A path named in `paths` that does not differ from the snapshot is ignored, not refused — nothing
  is written that git did not list, so a path outside the checkout cannot be reached.
- A folder that is no repository: `not a git repository` from the commands; the snapshot on a
  turn's start is skipped silently, as is one that fails — the cost is a turn missing from the list.
- The snapshot is taken up to ~200 ms after the prompt (the hook tick) plus the time to hash what
  changed since HEAD. An agent that writes a file faster than that has it in the snapshot.
- An agent with no hooks (Codex, Gemini, a plain shell) reports no turn and gets no snapshots.

**Measured** (2026-12-04, macOS, the server build driven in a browser): a console in its own
worktree that reported two turns, with edits between them, got two refs under
`refs/worktree/codeflow/turns/` and none in the repository's own list; the dialog showed both with
2 and 1 files; restoring the one file the first turn created deleted it, the list and the
uncommitted count were read again, and discarding the worktree took the refs with it.
**Not verified**: a real Claude Code session's prompts (the turns were reported by hand, through
the console's hook folder). Windows.

### AGT-028 An agent is handed its workspace's context folders
**Implementation**: `backend/terminal/context.go` (`FolderGrant`, `planContext`, `prepareExtras`) ·
`backend/terminal/hooks.go` (`hookSettings`) · `backend/terminal/preview.go` ·
`backend/shared/extradirs/` · `backend/app/agentcontext.go` (`grantFolders`) ·
`backend/agenttasks/runner.go` (`Workplace.Reach`) · `backend/ai/engine_claude.go` ·
`backend/ai/engine_cli.go`
**Behaviour**: written here, not ported. The enabled context folders of a workspace (WS-012) reach
every agent of it without being named in a request: the consoles that get their context (AGT-019 —
Claude and Codex) and the unattended turns of tasks, pipelines, races and teams (TASK-005).

**Which folders**: the enabled ones that exist on disk and that the agent does not already reach —
a folder that is the one the agent works in, or inside it, is left out (`inside`), as is one that
is gone (`missing`). A turn working in a worktree is handed the project's own folder if it is
registered: from there it is another folder.

**What the agent is told**: a generated `CONTEXT FOLDERS` block, appended to the workspace's
console instructions (written also when there are none) and to an unattended turn's system prompt.
It lists each folder with its purpose and whether it may be changed, then three fixed rules: read
the folder's `AGENTS.md`, `CLAUDE.md` or `README` before working in it; run its tools from inside
it; never read credential files there and never commit or publish there unless asked.

**How each CLI is granted them**:

| | Read | Write | Read-only enforced |
|---|---|---|---|
| Claude console | `permissions.additionalDirectories` in the hooks `--settings` file (AGT-045); one `--add-dir` naming every context folder when the console carries no settings of CoraFlow's | same | `permissions.deny` in the hooks `--settings` file (AGT-021) |
| Claude unattended turn | one `--add-dir`, before `--output-format` | same flag | an inline `--settings '{"permissions":{"deny":[…]}}'` |
| Codex console | nothing: it reads outside its folder | `--add-dir` per writable folder | no — by the instructions alone |
| Codex unattended turn | nothing | `--add-dir` per writable folder, before `resume`, only for a turn that writes | no |

The deny rules (`extradirs.ClaudeDeny`, SEC-017) are `Edit(//<path>/**)` for each folder that may
not be changed and `Read(//<path>/<pattern>)` for the credential files of every folder. A Claude
console launched without CoraFlow's settings file — hooks off, or a command with its own
`--settings` — gets no rule, and neither does any console on Windows: the folder is then read-only
by its instructions alone.

**Preview** (`plan_agent_command`): `context_folders: { path, writable, protected, skipped }[]`.
`protected` says an edit will be refused rather than merely advised against; `skipped` is `""`,
`"missing"` or `"inside"`. The dialog shows one line per folder.

**Edge cases**:
- No workspace, or no enabled folder: no flag, no block, and the instructions file is as before.
- A workspace whose folders cannot be read never holds up an unattended turn: it runs without them.
- A repository that is no project of any workspace gets none in an unattended turn.
- The deny covers Claude's file tools and the shell redirections it recognises, not a script that
  writes by itself: it is protection against edits, not a sandbox, and the interface says so.
- Interactively, `--add-dir` on a folder Claude Code was never started in asks on **every** start,
  which is why a console is not handed its folders that way (AGT-045); `-p` never asks.
- OpenCode consoles get no context at all (AGT-019), so no folders either. Antigravity's get every
  folder, and a read-only one is held by a rule of agy's own (AGT-040).

**Measured** (2026-12-05, macOS): Claude Code 2.1.337 `-p` with two folders on one `--add-dir` and
an inline `--settings` deny read a file in the denied folder, was refused creating one there ("File
is in a directory that is denied by your permission settings") and created one in the other.
Codex 0.153.2: `codex sandbox -c 'sandbox_mode="read-only"'` read a file outside its working
directory; `--add-dir` is listed by both `codex` and `codex exec`.
**Not verified**: a Codex turn writing to a folder granted with `--add-dir` (the account had no
model to run one with). Windows.

### AGT-029 A console can be opened in a context folder
**Implementation**: `frontend/src/components/agents/NewAgentDialog.tsx` ·
`frontend/src/state/agentsStore.ts` (`openInFolder`, `opening`) ·
`frontend/src/components/agents/AgentsView.tsx` ·
`frontend/src/components/settings/ContextFoldersSettings.tsx`
**Behaviour**: written here, not ported; renderer only — no command was added. Some folders carry
rules and permissions of their own (`CLAUDE.md`, `.claude/settings.json`) that an agent only picks
up when its session is born there, so reaching the folder from another console (AGT-028) is not
the same as working in it.

The new-console dialog's "where" list offers the workspace's projects and then its enabled context
folders (WS-012). With a folder chosen: the console's working directory is the folder, it belongs
to no project (`projectId: null`), the worktree option is not offered — a worktree is made of a
project's repository — and a console left untitled is named `<preset> · <folder's last segment>`.
Everything else is as for a project: the workspace's context (AGT-018), the opening task (AGT-020)
and the command preview, which is planned for the folder.

`openInFolder(folder, task?)` is how the rest of the app asks for one: it switches to the agents
view, which opens the dialog on that folder with the task already written. Each row of Settings →
Agent consoles → Context folders has the button.
**Edge cases**: the dialog can be opened on a folder the list does not hold (switched off since,
or the list failed to load) — it is offered anyway. A failed list leaves the projects alone.
Closing the dialog clears the request, so coming back to the view does not reopen it. Nothing is
committed for the person in a context folder, and the dialog says so.
**Markers**: none

### AGT-030 A workspace's protected commands
**Implementation**: `backend/shared/protected/` (`Parse`, `ClaudeRules`, `Note`) ·
`backend/workspaces/commands.go` (`ProtectedCommandsKind`) · `backend/app/agentcontext.go`
(`protectedCommands`, `agentContext.Folders`) · `backend/app/agenttasks.go`
(`taskWorkplace.Protected`) · `backend/terminal/hooks.go` (`hookSettings`) ·
`backend/ai/engine_claude.go` (`BuildCommand`) · `backend/agenttasks/runner.go` (`Runner.turn`)
**Behaviour**: written here, not ported. A workspace lists shell commands its agents may not run on
their own — a deploy to a shared environment, a cloud CLI. The list is the text of
`workspace_prompts` kind `protected_commands` (the generic `get_workspace_prompt` /
`set_workspace_prompt`; blank by default): **one pattern a line**, blank lines and lines starting
with `#` left out, a repeated pattern kept once, at most 64 of at most 200 characters. A pattern is
the inside of a Claude Code `Bash(...)` rule — the command's first words with `*` for anything
(`terraform apply *`). A line holding a parenthesis, or nothing but wildcards, is left out.

| Where | What happens to a matching command |
|---|---|
| A Claude console that carries CoraFlow's settings (AGT-022) | `permissions.ask` in the console's settings file: the person is asked there before it runs, in every permission mode, and an allow rule does not override it |
| An unattended turn on Claude (TASK-005) | `permissions.deny` in the `--settings` the turn is started with — beside the context folders' rules, or alone — so it is refused, under `--dangerously-skip-permissions` too |
| Any other engine, and a console without those settings | nothing is enforced: the agent is told, and no more |

Every agent is **told**, whichever row it is: a `PROTECTED COMMANDS` note listing the patterns goes
with the workspace's instructions to a console (in the same file; a workspace with a list and no
instructions still gets the file) and into the system prompt of every unattended turn. It says never
to run one or reach the same effect another way, and — on meeting a refusal — to stop and say which
command, against what and why. A pipeline step that may ask (TASK-022) is how that reaches the
person; the person then runs the command themselves, or from a console where it asks for approval.
**There is no approving a protected command for a background turn** — not under the workspace's
"Automatic" permissions either (`23-agent-tasks.md` TASK-044), where a deny rule still wins over
the engine's classifier; since 3.40.0 every such turn is denied `git commit` and `git push` the
same way, whatever the list holds, and since 3.41.0 every console is held to the two as if they
headed its workspace's list (AGT-039). The list's opposite — what a
background turn may do without asking, kind `agent_allowed` — is `23-agent-tasks.md` TASK-040; a
protected command stays refused even when a line there matches it, deny being evaluated first.

`plan_agent_command` answers `protected_commands: string[]` and `protected_enforced: bool`, and the
command preview says which of the two it is.

**This is a first line, not a security boundary**, and the settings panel says so. A rule compares
the text of the command: an absolute path, `sh -c '…'`, a script, or an option placed before the
matched words gets past it (Claude Code's own documentation: a Bash rule "isn't a security boundary
around the program"). What keeps an agent out of a system is its having no credential for it.
**Edge cases**:
- A list that cannot be read protects nothing for that turn or console and does not hold it up.
- A task whose repository is a project of no workspace has no list.
- Windows: the rules are written as on any platform (unlike the folders' path rules, AGT-028).
**Measured** (Claude Code 2.1.337, 2026-12-05): with `Bash(printf beta-protected*)` denied through
`--settings` and `--dangerously-skip-permissions` on, `printf beta-protected` and
`true && printf beta-protected` were refused while `printf alpha-ok` ran. The `ask` rule was
measured where nobody can answer it (same version, 2026-12-07): in print mode under
`--permission-mode auto`, with `Bash` approved in `--allowedTools` and `Bash(git commit *)` asked
through `--settings`, `git commit --allow-empty -m measured` did not run — "Claude requested
permissions to use Bash, but you haven't granted it yet" — so the rule is read before the allow
and before the mode. **Not measured**: the prompt itself in an interactive console, which has
nobody to answer it in a test (the documentation's word: code.claude.com/docs/en/permission-modes
lists "tools matched by an explicit ask rule" among what no mode approves by itself); the same
rule under `--dangerously-skip-permissions`.
**Frontend dependency**: Settings → Agent consoles → "Protected commands" (`WorkspacePromptEditor`
on the kind); `CommandPreview`.
**Markers**: none

### AGT-031 A console that works as one of the workspace's agents
**Implementation**: `backend/terminal/context.go` (`prepareExtras`, `AgentRoleHeading`) ·
`backend/terminal/commands.go` (`agent_id`) · `backend/app/agentcontext.go` (`AgentPrompt`)
**Behaviour**: New. `open_agent_terminal` takes `agent_id`, the id of one of the workspace's agents.
When the console is handed the workspace's context (AGT-018) and that agent is enabled and has a
prompt, the prompt joins what the console is told (AGT-019): the workspace's instructions, then
`YOUR ROLE IN THIS CONSOLE` and the prompt, then the notes on context folders and protected
commands. The tool and its model are the preset's: an agent's engine and model are for background
turns (TASK-026).

The text is written to a file **of that agent's own** — the folder's stem plus a hash of the agent's
id — because the folder's file is shared by every console opened there. The session keeps the
agent's id (`agentId`), so stopping and starting the console, or restarting the application, tells it
the same.
**Edge cases**:
- An agent that is gone, switched off, of another workspace or without a prompt: the console starts
  as one with no agent, on the folder's own file.
- A command that takes no context (a plain shell, a tool that is neither Claude Code nor Codex) is
  not offered an agent and ignores the id.
- A console saved before 3.31 has none.
- Codex in a shell that cannot substitute a command's output gets no instructions at all, as before.
**Frontend dependency**: `TaskDialog` (the "Agent" selector, in a console too); `agentsStore`
(`launch`, `start`); `lib/agents/persist.ts`.
**Not here**: choosing an agent in the plain "New agent" dialog, changing the agent of a console
that exists, and the agent in the command's preview (AGT-020).
**Not measured**: a real Claude Code or Codex session following the role (the file and the flag are
tested; the model's behaviour is not).
**Markers**: none

### AGT-032 A merge that removes what it merged
**Implementation**: `frontend/src/lib/agents/branches.ts` (`cleanupAfterMerge`) ·
`WorktreeDialog`, `TaskDetailDialog`
**Behaviour**: New. Since 3.41.0 this is the rule of **"Merge with a commit"** only: bringing the
work in (AGT-037) always removes what it brought. The worktree dialog (AGT-017) has "Delete the
worktree and its branch after merging", ticked by default. After a merge that settles — merged, fast-forwarded or already up to
date — the console is stopped, the worktree and its `agent/` branch are removed (`worktree_remove`,
never forced) and the console leaves the grid; a task whose console it was becomes **done**.
**Edge cases**:
- Conflicts remove nothing: there is still work to settle.
- A worktree holding files that are not committed is kept, and the merge says how many: what the
  merge did not take is not deleted with it.
- Unticked, the merge leaves everything as before 3.31.
**Markers**: none

### AGT-033 Choosing a console's agent, and changing it
**Implementation**: `frontend/src/components/agents/NewAgentDialog.tsx`, `ConsoleAgentDialog.tsx`,
`AgentPane.tsx` · `frontend/src/state/agentsStore.ts` (`setAgent`) ·
`frontend/src/lib/agents/useWorkspaceAgents.ts`
**Behaviour**: New. The agent a console works as (AGT-031) is chosen in two more places than a
task's dialog:

- **New agent**: an "Agent" list of the workspace's enabled agents, offered where its prompt can
  travel — a tool that takes the context (Claude Code, Codex) with the context ticked.
- **A console that exists**: its header has "Change the agent it works as", and shows the name of
  the one it has. The prompt is part of the instructions a console is *started* with, so a running
  console is stopped and started again with its preset's resume command — it goes on in the
  conversation it had when its tool can resume one — and the dialog says so before doing it. A
  stopped console is only told who it is; its next start hands the prompt over.

The session stores the agent's id and, for the header, its name as it was when chosen
(`agentName` in `agents_layout`; absent for none and for a save from before 3.32).
**Edge cases**:
- A console launched without the context, or running a tool that takes none, has no agent and is
  not offered one.
- Choosing the agent it already has changes nothing and restarts nothing.
- An agent switched off since stays in the list of the console that has it, by the stored name.
- An agent renamed since keeps the old name in the header until it is chosen again; the prompt
  told on every start is always the agent's current one (AGT-031).
**Markers**: none

### AGT-034 A console's opening task travels through a file
**Implementation**: `backend/terminal/task.go` (`withTask`, `substitutesCommands`) ·
`backend/terminal/registry.go` (`Options.Task`) · `open_agent_terminal` (`task`) ·
`frontend/src/lib/agents/context.ts` (`initialTaskFor`) · `frontend/src/state/agentsStore.ts` (`launch`)
**Behaviour**: New in 3.34.0. The task a console is opened with (AGT-020, TASK-004) is sent
**beside** the command — `task` on `open_agent_terminal` — and not inside it. The registry writes
it, trimmed, to `task.md` (0600) in the session's own folder (the one its hooks report into,
AGT-021, removed when the session ends) and types one short line whose length does not depend on
the task:

```
claude <flags> -- "$(cat '<session folder>/task.md')"
```

The shell reads the file into a single word, so the CLI receives exactly the argument it would
have been typed — the contract with Claude Code and Codex is unchanged.
**Why**: a card's goal is thousands of characters over dozens of lines. Typed, it depended on the
shell's line editor, on the echo and on the person's rc files, and it filled the console with the
goal as if it were a command. Measured 2026-12-06: the bash macOS ships (3.2) does not take a
typed line of 1 500 characters whole even when nothing blocks. A prompt that only says "read your
task in this file" was not chosen: it changes what the agent is told and depends on it obeying.
Because nothing is typed, a task keeps its lines and lists — the opening prompt is no longer
flattened into one (TASK-004).
**Which shells**: zsh, bash, sh, dash, ksh, fish (3.4 on) and Git Bash — the only shell a console
has on Windows. Any other `$SHELL`, a session with no folder (hooks off) or a file that cannot be
written gets the task single-quoted on the line, which AGT-006 now writes whole. The console
starts either way.
**Edge cases**:
- The renderer sends `task` only for a command that reads a positional word as its prompt
  (`acceptsInitialTask`), and never with a command that resumes a conversation.
- The task is on the program's argument list, as it always was: any process of the same user can
  read it. A goal is not a credential (SEC-007 is about the environment).
- fish is covered by its documentation, not by a test here: this repository's tests run zsh and bash.
**Markers**: none

### AGT-035 Closing a session never waits without end
**Implementation**: `backend/terminal/registry.go` (`Close`, `CloseAll`, `closeGrace`)
**Behaviour**: New in 3.34.1; it holds for every session, the dock terminal's included. `Close`
kills the session's process tree and waits for its loop to end — the path FILE-015 describes,
which a healthy session takes in milliseconds — for **2 s**. If the loop has not ended it closes
the PTY itself, which returns whoever is reading or writing it, and waits 2 s more. If it still
has not, the registry forgets the session and returns. `CloseAll` closes every session at once,
so a shutdown costs at most those two graces in total, not per session.
**Why**: the application's shutdown closes the terminals before the database (`main.go`,
`OnShutdown`), and `Close` waited without a limit. A shell cannot finish dying while what it
printed sits unread, so a session whose loop had stopped reading kept its process, the wait on it
and its PTY alive together — and quitting CoraFlow hung there, with `shutdown complete` never
logged and the database never closed (found 2026-12-06 behind the console of AGT-006's long
line). The cause of that stopped loop is fixed; this is what keeps the next one from holding the
application.
**Edge cases**:
- A session that ends inside the first grace emits `terminal:exit` once, as before.
- A session forgotten after both graces emits none: its loop is the one that would have.
- The database's write-ahead log is applied on the next start when a shutdown is cut short, so a
  forced quit loses nothing that was committed.
**Markers**: none

### AGT-036 A console is started on a model and an effort
**Implementation**: `backend/terminal/engine.go` (`withEngine`) · `backend/terminal/commands.go`
(`open_agent_terminal`, `plan_agent_command`) · `frontend/src/state/agentsStore.ts` (`launch`,
`start`) · `frontend/src/lib/agents/persist.ts` · `frontend/src/components/agents/NewAgentDialog.tsx`,
`TaskDialog.tsx`, `CommandPreview.tsx`
**Behaviour**: New in 3.37.0. `open_agent_terminal` takes `model` and `effort`, both optional and
`""` for the program's own. For a command that starts Claude Code or Codex — told by its first
word, as the context is (AGT-018) — they are flags inserted **right after the program's name**, so
they reach it whatever follows (`claude --continue`, `codex resume --last`):

| Program | Model | Effort |
|---|---|---|
| `claude` | `--model '<model>'` | `--effort <level>` |
| `codex` | `-c 'model="<model>"'` | `-c 'model_reasoning_effort="<level>"'` |
| `agy` (3.43, AGT-040) | `--model '<id>'` | `--effort <level>`, unless the model names a level of its own |

Codex takes both as configuration overrides because `-c` is the one form every one of its
subcommands reads. They are inserted **with or without** the workspace's context: they are the
person's choice for this console, not part of what the workspace hands it. The context's own flags
(AGT-018) follow them.

- **What the command already says wins.** A preset written as `claude --model haiku` keeps its
  model and is not handed a second one; the same for `--effort`, for `--flag=value`, and for
  Codex's `-m`, `--model`, `-c model=…` and `-c model_reasoning_effort=…`.
- **The model is one shell word**, single-quoted like every path the console types. **The effort
  is typed only when it is one lower-case word** of at most 16 letters; anything else is not typed.
- **A command that is neither program is left exactly as it was written**, and so is a plain shell.
- **They are the console's for good.** The session keeps them (`model`, `effort` in the saved
  layout, absent for none), and every start of it — Start, Start all, a restart to change its
  agent (AGT-033), the next run of the app — is on them, with the preset's resume command. The
  opening task (AGT-034) rides one launch; these do not.
- **The preview is the line typed.** `plan_agent_command` takes the same `model` and `effort`, and
  `repo_context` (on when absent): with it off the answer is the command on its model and effort
  alone, with every list empty — what a console launched without the context types.

The launch dialog and a task's dialog offer both, from the engine's own lists
(`23-agent-tasks.md` TASK-034), for a preset whose command is one of the two programs.
**Why**: a preset says which program runs. Which model it thinks with, and how hard, changed per
task and could only be set by writing another preset or by typing `/model` once the console was up.
**Edge cases**:
- A workspace agent's own model and effort are **not** the console's: the agent gives a console
  its prompt (AGT-031), and the tool and its model stay the ones chosen for the console.
- A session saved before 3.37 has neither and starts as it always did.
- A console that continues a background task (TASK-008) is opened with the command that resumes
  its conversation and names neither: the conversation carries its own.
**Frontend dependency**: `ModelEffortFields`; `contextCliOf`.
**Markers**: none

### AGT-037 An agent's work is brought in, and read as a tree
**Implementation**: `frontend/src/components/agents/WorktreeDialog.tsx` (`land`) ·
`TaskDetailDialog.tsx` (`MergeWork`) · `frontend/src/lib/agents/worktreeEnd.ts` (`landingNotices`,
`reportLanding`) · `frontend/src/lib/agents/branches.ts` (`checkoutOf`, `holdsWork`) ·
`frontend/src/components/git/ChangedFilesBrowser.tsx` · `frontend/src/lib/changedFiles.ts` ·
`worktree_land` (`04-git.md` GIT-057)
**Behaviour**: New in 3.41.0. Merging an agent's branch (AGT-017) put commits on the person's
branch that the person had not read, written and named by the agent. The main button of the
worktree dialog, and of a task's Changes (`23-agent-tasks.md` TASK-027), is now **Bring in**: the
worktree's commits and whatever it holds uncommitted arrive in the checkout of the target branch
**as uncommitted changes** — in Changes, beside what the person already had there — and the
worktree and its `agent/` branch are removed. Nothing is committed and no branch moves.

1. The person confirms: the question names the branch and the target and says that the worktree
   and the branch go.
2. From a console's dialog the console is stopped first — what is brought in is the worktree as it
   stands, not as an agent is still writing it.
3. `worktree_land`. What it answers is said in a toast: how many files arrived; that the worktree
   held nothing the target lacks; or how many files arrived **in conflict**. When the removal
   failed after the work arrived, a second toast says so with git's reason.
4. The repository on screen is refreshed, and with conflicts — when the target's checkout is the
   repository on screen — Changes opens, where the conflict panel resolves them (GIT-017). The
   panel says they are an agent's work brought in, names its branch, and does not offer the
   discard it offers for a stash (GIT-057, `landed_conflicts`).
5. The console leaves the grid once its worktree is gone, and a task whose console or worktree it
   was becomes **done**.

**Where it lands.** The hint under the buttons says where: in the repository's own folder, or —
when the target is checked out in another worktree — in that folder, named. A target checked out
nowhere has no folder to leave changes in: Bring in is disabled, the hint says why, and "Merge with
a commit" (AGT-017, AGT-032) and the draft PR are what is offered. Bring in is also disabled for a
worktree with no work.

**Two agents on one branch.** Each landing merges against the target as the one before left it:
changes to different parts of a file combine, changes to the same lines are a conflict to resolve
in Changes (GIT-057).

**The way back** is the checkpoint of kind `land` taken of the target before anything is written
(GIT-022), listed with the others as "Before bringing in an agent's work".

**Read as a tree.** What a worktree would bring — in this dialog and in a task's Changes — is no
longer every file's diff one under another. `ChangedFilesBrowser` shows the files as the Changes
view does, folders and their files, with how many there are and the lines added and removed; the
chosen file's diff is beside it, the first file chosen to begin with. A file that leaves the list
gives its place to the first one. The notes written on a line of a diff (AGT-024) work as before.
**Edge cases**:
- A refusal of `worktree_land` (GIT-057: an unresolved conflict already in the target, a worktree
  CoraFlow did not create) is shown as an error in the dialog and nothing is stopped or removed
  beyond the console already stopped.
- Landing refreshes what is on screen only when the repository on screen is the target's checkout;
  work left in another worktree's folder is said in the toast and seen when that folder is opened.
- An empty list of files shows the tree's empty state, not a blank diff.
**Frontend dependency**: the files above; `ChangesFileTree`, `DiffView`, `CheckpointsModal`
(`checkpoints.kindLand`).
**Markers**: none. **Not measured**: Windows.

### AGT-038 No worktree is left behind by a console or a card
**Implementation**: `frontend/src/lib/agents/worktreeEnd.ts` (`closeConsole`, `readWorktree`,
`taskWorktree`) · `frontend/src/lib/agents/branches.ts` (`fateOnClose`, `holdsWork`) ·
`frontend/src/lib/agents/persist.ts` (`AgentWorktreeRef.ofTask`) · `AgentPane.tsx`, `AgentsView.tsx`,
`WorktreeDialog.tsx` (`closing`), `TaskBoard.tsx` (`removeTask`)
**Behaviour**: New in 3.41.0. Closing a console used to leave its worktree and its `agent/` branch
in the repository for good, and so did deleting a card whose turns had worked in one. What becomes
of a worktree is now decided when the last thing that used it goes (`fateOnClose`), by what it
holds — commits its target lacks, or files that are not committed (`holdsWork`, counted against the
branch it would be merged into, AGT-017):

| The worktree | Closing its console | Deleting its card |
|---|---|---|
| holds no work | removed with its branch, never forced; a toast says so | removed with its branch after the usual confirmation |
| holds work | the console is **not** closed: its worktree dialog opens, saying so — Bring in (AGT-037), Discard, or close the dialog to keep both | a question with the counts: **See its changes** (the detail, on Changes), **Delete and discard the work** (forced), or cancel |
| cannot be read, or is already gone | the console is closed and nothing is removed | the card is deleted and nothing is removed |

- **A console opened on a task's worktree does not own it** (`ofTask` on the session's worktree,
  set by "Open in a console", TASK-008): closing it closes the console only. The worktree is the
  task's, and goes with the card or with its work being brought in. A console whose task has a
  background turn is treated the same, for a session saved before the mark existed.
- **A console with no worktree** closes as it always did.
- A card whose task has a live console is deleted as before; the console still holds the
  worktree, and closing it follows the first column.
- Deleting a card stops its running turn first (TASK-002); the worktree is read before that.
**Edge cases**:
- A removal that git refuses — a file appeared since it was counted — is shown as an error; the
  console or the card is gone and the worktree stays, listed in the repository's worktrees.
- A console that is running is still asked "close it?" first; the rule above follows the answer.
**Frontend dependency**: the files above; `confirmStore` (`confirmAction`, `chooseAction`).
**Markers**: none

### AGT-039 A commit and a push are the person's, in every console
**Implementation**: `backend/shared/protected/protected.go` (`RecordAndSend`, `Held`) ·
`backend/terminal/registry.go` (`Open`) · `backend/terminal/context.go` (`prepareExtras`) ·
`backend/terminal/preview.go` · `backend/ai/agentturn.go` (`unattendedDenials`)
**Behaviour**: New in 3.41.0. What the work is recorded as, and whether it leaves the machine, are
the person's to decide. A background turn has been denied `git commit` and `git push` since 3.40.0
(`05-ai-engines.md` AI-067); a console was only as careful as its workspace's list made it. Every
console is now held to `git commit *` and `git push *` **as if they headed its workspace's
protected commands** (AGT-030), whatever that list holds and with no setting to turn it off:

| Where | What happens |
|---|---|
| A Claude console that carries CoraFlow's settings (AGT-022) | both are `permissions.ask` rules in its settings file: the person is asked before each one, in every permission mode — the automatic one included — and an allow rule does not override it |
| A console of a workspace, any engine | told: the two patterns head the `PROTECTED COMMANDS` note of its instructions file, which is written even for a workspace with no instructions and no list |
| Codex, Gemini, OpenCode or any other program | told and no more: nothing CoraFlow writes can refuse it there |
| A console launched without the workspace's context, on another program | neither |

`plan_agent_command` lists the two first in `protected_commands`, so the command preview shows
them. Answering the prompt with "yes" is the person asking for that commit; a console told to
commit by the person asks once and goes on.
**Why**: with the sandbox off and the automatic mode on, nothing stood between an agent and a
commit the person had not read.
**Edge cases**:
- A workspace that lists `git commit *` itself has it once.
- The same first-line caveat as AGT-030: a rule compares the command's text, so `git -C x commit`
  or a script that commits gets past it. The note tells the agent not to reach the effect another
  way; nothing enforces that.
- Outside CoraFlow — a `claude` started from the person's own terminal — nothing here applies:
  that is the person's `~/.claude/settings.json`.
**Frontend dependency**: `CommandPreview`.
**Markers**: none. What was measured of the `ask` rule is AGT-030's note.

### AGT-040 An Antigravity console is told and held in agy's own ways
**Implementation**: `backend/terminal/antigravity.go` (`agyResume`, `agyTakesOpening`, `agyOpening`,
`agyEngineFlags`, `prepareAgySettings`) · `backend/terminal/task.go` (`withTask`) ·
`backend/terminal/context.go` (`agentCLI`, `prepareExtras`, `planContext`) ·
`backend/terminal/registry.go` (`UseAntigravityHome`, `resumed`, `protects`) ·
`backend/shared/protected/protected.go` (`AntigravityRules`) ·
`backend/shared/extradirs/extradirs.go` (`AntigravityDeny`) · `backend/app/agentcontext.go`
(`Skills`, `AntigravityPlugin`) · `frontend/src/lib/agents/context.ts` (`contextCliOf`, `acceptsInitialTask`)
**Behaviour**: New in 3.43.0; no command added. Until then an Antigravity console was `agy` typed
into a shell and nothing else — AGT-018, AGT-019, AGT-028, AGT-034 and AGT-036 each listed it under
"Not done". `agy` is now the third program a console knows (`agentCLI`; the renderer calls its
engine `gemini`, the id its models and efforts are listed under), and is handed what the other two
are, each thing the way agy takes it:

| What | How | Rule it extends |
|---|---|---|
| Model and effort | `--model <id>`, and `--effort <level>` only beside a model that names no level of its own or beside none; a model stored as a line of `agy models` is cut to its id; the command's own `--model` wins and is handed no effort | AGT-036, `05-ai-engines.md` AI-064 |
| Opening task | `--prompt-interactive "$(cat '<session>/task.md')"` — agy takes no positional prompt | AGT-034 |
| The workspace's instructions, the agent's role, the notes on its folders and protected commands | agy has no flag for a system prompt, so they are **the first thing it is told**: the same text the other two get in a file opens the first message, followed by the task under `YOUR FIRST TASK`, or — with no task — by one line asking it to answer "Ready" and wait | AGT-019, AGT-031 |
| Context folders | `--add-dir <path>`, one flag a folder, the ones to read included | AGT-028 |
| Read-only folders | `permissions.deny: ["write_file(<path>)"]` in the session's settings | AGT-028 |
| A commit, a push and the workspace's protected commands | `permissions.ask: ["command(git commit)", …]` in the session's settings | AGT-030, AGT-039 |
| Skills | copied to `<repo>/.agents/skills`, excluded from `git status`, exactly as for Codex | AGT-019 |
| Resuming | `--conversation <id>`, the folder's own last conversation | AGT-010, AGT-013 |
| The normal screen | `altScreenMode: "never"` in the session's settings, unless the person saved an `altScreenMode` of their own (3.47.0) | AGT-002 |

**The session's settings** are `<session folder>/agy-settings.json`, handed with `--settings`, which
agy reads "for this session only, never saved": nothing is written into the repository or into
`~/.gemini`. The file shares its folder with the session's hook events, which are read and removed
on every poll: it is told apart from them by name, as Claude's `settings.json` is — taken for an
event it was gone before agy opened it, and the console ended on "reading --settings file: no such
file or directory". A protected pattern becomes its words up to the first one holding a `*` — agy matches
a rule's words against a command's first words and takes no wildcard inside one — so
`kubectl * --context prod*` asks about every `kubectl`: more than the pattern, never less; a
pattern that starts with a wildcard has no rule and is left to the note. The person's own saved
`permissions` (`~/.gemini/antigravity-cli/settings.json`) are written into the file beside
CoraFlow's, each rule once: agy does not say whether a session's lists are added to the saved ones
or replace them, and carried along they hold either way. A command that brings its own
`--settings` is left as written, and so is held by nothing of CoraFlow's — the preview says so
(`protected_enforced`), as for Claude.

**The normal screen (3.47.0).** agy draws in the alternate screen by default: its first bytes
switch to it (`ESC[?1049h`, measured on 1.5.26 under the console's `TERM`). The alternate screen
has no scrollback, so a console scrolled up showed only agy's last screen, never what it printed
before — which a Claude console, drawn in the normal screen, keeps. With `altScreenMode: "never"`
it draws in the normal screen, and a resize redraws only its live region (`ESC[nA ESC[J`, no
`ESC[3J`): everything printed stays in the scrollback and in Go's buffer (AGT-002). Of the values
tried, only `"never"` is taken; `"inline"`, `"off"`, `"auto"` and `false` are refused and agy
exits. The session's settings are laid over the saved ones, not instead of them (a folder trusted
in the saved settings stayed trusted), so the file carries only what CoraFlow sets. It is written
for every Antigravity console whose hooks folder could be prepared, with rules to hold or without;
the person's own saved `altScreenMode` is left to stand, and agy's full-screen features (click to
expand, its own scrolling) are theirs to choose there.

**Resuming.** `agy --continue` resumes agy's most recent conversation **of any folder**. So where a
console's command carries `--continue` (`-c`) — the built-in preset's resume command does — it is
replaced by `--conversation <id>`, the last conversation agy recorded for the console's folder in
`~/.gemini/antigravity-cli/history.jsonl` (`{"workspace", "conversationId"}` a line; the last 512
KiB are read). A folder with none — a new worktree — starts a new session: the flag is dropped. A
command that names its conversation is left alone; a history that cannot be read leaves the flag,
and agy decides.

**The first message** goes only to a session with nothing said in it yet: not to one that picks a
conversation up (`--continue`, `--conversation`, `--resume`), nor to one that brings a prompt of
its own (`-p`, `-i`) or runs a subcommand (`agy models`). A restored console is therefore not told
the instructions again — they are in the conversation it resumes.
**MCP servers and the code map** are handed as a plugin in the console's folder (AGT-018),
and the session's settings allow the map's tools: `prepareAgySettings` adds them to the person's
own allowed rules, as it adds the protected commands to their asked ones.
**Not handed**: the state hooks (AGT-021) — agy reads hooks only from a `hooks.json` in the repository or in
`~/.gemini/config`, so an Antigravity console's state is still read from its output (AGT-004).
**Edge cases**:
- Telling the instructions costs one turn of the person's Antigravity plan each time a console is
  opened with the workspace's context and no task. The launch dialog's hint says it is told as its
  first message; without the context nothing is sent. A workspace with no instructions, no role
  for the console and no context folders has only the protected commands to say, and those wait
  for a task to ride with (`ConsoleExtras.OpeningWaitsForTask`): the session's settings hold the
  console to them anyway, so no turn is spent to announce them.
- The same first-line caveat as AGT-030: a rule compares a command's words, so a script that
  commits gets past it.
- No rule keeps a context folder's credential files from being read, as Claude's does: an agy rule
  takes no pattern inside a path. agy asks by itself before it touches a `.env`.
- A folder agy has not been told to trust shows agy's own "Do you trust this folder?" first — a new
  worktree does, every time. That is agy's, and it is the person's to answer.
- Windows: no settings are written (`protects` is false there), as for Claude.
**Frontend dependency**: `NewAgentDialog` (the context checkbox with `agents.repoContextHintGemini`,
the agent, model and effort, the task), `TaskDialog` (Antigravity among the presets a card can be
launched in), `CommandPreview`.
**Markers**: none. **Measured** with agy 1.5.25 on 2026-12-07, every prompt on the cheapest model of
a subscription: `--prompt-interactive` with `--add-dir`, `--model gemini-4-hydrogen` and
`--effort low` opened a session on "Gemini 4 Hydrogen · low", ran the prompt and stayed open;
`--continue` in an empty folder resumed another repository's conversation; a skill under
`.agents/skills/<name>/SKILL.md` was named with its description; with
`--settings '{"permissions":{"ask":["command(touch)"]}}'` a console asked "1. Yes, run command … 4.
No, cancel" before `touch` and ran nothing unanswered, and print mode did not run it; with
`"deny":["command(touch)"]` it answered "Matches user-configured deny rule"; with
`"deny":["write_file(<folder>)"]` and the folder granted, creating a file in it was refused the
same way. **Not measured**: whether an `ask` rule holds under `--dangerously-skip-permissions`
(agy's documentation says rules "always take precedence" over the execution mode;
antigravity.google/docs/permissions); whether a session's `permissions` add to or replace the saved
ones (which is why the saved ones are carried); Windows.

### AGT-041 A console's worktree keeps up with the branch it was made from
**Implementation**: `backend/git/worktreesync.go` (`SyncWorktree`, `WorktreeBase`, `FollowBaseForAgent`,
`AgentNote`) · `backend/git/worktree.go` (`AddWorktree` records the base, `04-git.md` GIT-050) ·
`backend/git/commands.go` (`worktree_sync`) · `backend/terminal/hooks.go` (`RunHook`, `hookNote`,
`leaveNote`) · `backend/terminal/registry.go` (`FollowBase`, `followBase`) ·
`backend/terminal/context.go` (`baseNote`) · `frontend/src/state/agentsStore.ts` (`followBase`,
`start`) · `frontend/src/lib/agents/worktreeFollow.ts` · `frontend/src/components/agents/WorktreeFollowBadge.tsx`
**Behaviour**: New in 3.48.0. Two consoles in one repository each work in a worktree of their own
(AGT-017). Before this rule, when one agent's work reached the branch the other's worktree was made
from — merged on the host, or committed there by the person — the other worktree stayed on the old
code: its agent read files that no longer existed and a local server it started showed the old
screens, with nothing to tell it so. The only trace was the worktree dialog's "Behind" count.

**What is followed** is the branch the worktree was made from (`coraflowBase`, GIT-050), not `main`.
It is compared with its **target**: the base itself, or the base's upstream when that already holds
everything the base does (`merge-base --is-ancestor <base> <base>@{upstream}`). That is the case of
a pull request merged on the host: the app's fetch moves `origin/main`, the local `main` waits for a
pull, and worktrees share the repository's refs. Nothing here fetches.

**What is done** (`SyncWorktree`), only to a branch named `agent/…` — never the person's checkout:

| The worktree | Outcome |
|---|---|
| Lacks nothing of the target | `current` |
| Lacks commits, and its branch has none of its own | `git merge --ff-only <target>` → `advanced`, with the files and commits it brought. No commit is made, so the protected commands (AGT-039) are not crossed. |
| The same, but an uncommitted file is one the commits change | git refuses → `blocked`, with git's message; nothing moves and nothing is lost |
| Lacks commits, and its branch has commits of its own | `diverged`: only a merge can bring the target in, and that is the person's (below) |
| A merge, rebase, cherry-pick or revert is half done | `busy`, left alone |
| No recorded base (made from a commit or `HEAD`, a task's worktree, the person's checkout) | `untracked`, nothing done |

A look (`checkOnly`) reports `behind` instead of moving.

**When**, and how the agent hears of it:

- **A console starts or resumes.** Go keeps the worktree up before the agent's command is typed
  (`Registry.followBase`), and leaves what that did in `<session folder>/pending-note.txt`. A Claude
  console's `SessionStart` hook prints it, and Claude Code adds a `SessionStart` hook's standard
  output to what the agent sees. The renderer looks either side of the start and tells the person
  with a toast when the worktree caught up.
- **Each prompt of a Claude console.** Its `UserPromptSubmit` hook keeps the worktree up and prints
  what that did (`AgentNote`), for example: "CoraFlow: `main` moved since this worktree last
  followed it, and the worktree was fast-forwarded to it (3 commits). Files changed: … Read them
  again before relying on anything you saw of them earlier." It says nothing when nothing moved. The
  documentation (code.claude.com/docs/en/hooks) says plain standard output with exit 0 is added as
  context for `UserPromptSubmit` and `SessionStart`. This runs before the event is written, so the
  turn's snapshot (AGT-027) is of the worktree as the turn found it. It is bounded by 4 s inside the
  hook's 5 s, and never changes the hook's answer of 0.
- **A turn ends in a console no hook follows** (Codex, Antigravity, a shell): the renderer keeps the
  worktree up then (`mayAdvance`: not `running`, not `exact`). It only looks at a Claude console,
  whose hook does it at the next prompt and tells it; catching it up between the two would leave
  the agent untold.
- **A fetch or a pull ends** (`git:done`): every console with a worktree is looked at again.
- **Every agent**, whatever its CLI, is given one standing line with its instructions (`baseNote`,
  last). It names the base, asks the agent to run `git log --oneline HEAD..<base>` before analysing
  code or starting the app, to `git merge --ff-only <base>` when its branch has no commits of its
  own, and otherwise to tell the person and not merge. This is how Codex and Antigravity learn of a
  move mid-session. The instruction files are named per console folder, so the line is the
  worktree's own.

**The pane** shows `↓N <base>` beside the branch while the worktree lacks commits, in the warning
colour, with a tooltip saying why: it catches up between turns (`behind`), or uncommitted changes
are in the way, naming the files (`blocked`). When the branch has commits of its own (`diverged`) it
is a button. After a confirmation it runs `merge_branch` in the worktree with the target, which
makes a merge commit on the agent's branch, and conflicts stay in the worktree to be resolved there,
named in a toast. The agent is not told of that merge by CoraFlow. Its standing line finds nothing
left to follow afterwards, so the person tells it.

**Worktrees made before 3.48.0** have no recorded base. The renderer passes the base it saved
(`session.worktree.base`), and the first look records it, so the hook and the next start find it.

**Not done**: rebasing; following a worktree made from a commit (a background task's); telling an
agent of a merge the person made from the badge.

**Test coverage**:
- `worktreesync_test.go`: the recorded base; current, advanced with a draft kept, blocked,
  diverged, a look, busy, an older worktree's base recorded, the person's checkout untouched, the
  upstream followed; the notes.
- `hooks_internal_test.go`: the prompt's note follows the pending one and comes before the event;
  silence when nothing moved; the start note at `SessionStart`; a console start leaves its note.
- `context_internal_test.go`: the standing line with a base and without.
- `agentsStore.test.ts`: looks either side of a start; catches up at a turn's end without a hook and
  only looks with one; looks after a fetch.
- `worktreeFollow.test.ts`; `WorktreeFollowBadge.test.tsx`: nothing while current; why, without
  acting; a merge only after confirming.

**Markers**: none


### AGT-042 An open console is told its CLI has a new version
**Implementation**: `frontend/src/lib/agents/cliRestart.ts` (`cliOfCommand`) ·
`frontend/src/state/agentsStore.ts` (`pendingRestarts`, `cliUpdated`, `restartNow`,
`restartPending`) · `frontend/src/components/agents/AgentPane.tsx` (the chip) ·
`frontend/src/components/agents/AgentsView.tsx` (the button for all of them)
**Behaviour**: A console types its CLI into a shell (AGT-006). The process that starts keeps the
binary it started with until it ends, so after an update the console goes on running the old
version. When `25-agent-cli-updates.md` CLI-005 finds that a CLI changed version, every live
console running it is **marked, and nothing else**: the person restarts it when they choose.

- **No console is restarted on its own.** In 3.49.0 a marked console was restarted as
  soon as it was between turns. A console between turns is where the person is reading and about to
  answer, and every console of that CLI went at once; since 3.50.0 the restart is the person's.
- **Which console runs which CLI:** the first word of its command (`claude`, `codex`, `agy`,
  `opencode`; `gemini` counts as `agy`, AGT-040). A shell, or any other program, is left alone.
- **The mark** is a chip in the console's header, "*X available · Restart*", which is a button:
  `stop`, then `start`, so the preset's resume command runs (AGT-010) in the console's own
  conversation (AGT-043). Its tooltip says why.
- **All of them at once:** while any console is marked the view's bar offers "*Restart on the new
  version (n)*", which restarts each, one after another.
- **The mark goes** when the console stops, however it stops — restarted, stopped by hand, its
  process ended. It is not stored: after a relaunch every console comes back stopped (AGT-013).
- **Stopped consoles,** saved ones included, need nothing. They find the new binary on the search
  path when they are started.
- **Background task turns** spawn the CLI afresh each turn (`23-agent-tasks.md`) and also need
  nothing.

**Test coverage**:
- `cliRestart.test.ts`: the CLI of a command.
- `agentsStore.test.ts`:
  - an update marks every live console of that CLI, working or not, and touches none;
  - a turn ending restarts nothing;
  - `restartNow` restarts the one asked for, with its resume command, and takes its mark off;
  - `restartPending` restarts every marked one, and a console that stops loses its mark.

**Markers**: none

### AGT-043 A Claude console resumes its own conversation
**Implementation**: `backend/terminal/clauderesume.go` (`claudeResume`, `claudeHolds`,
`ClaudeProjects`) · `backend/terminal/registry.go` (`UseClaudeProjects`, `resumedIn`) ·
`backend/terminal/commands.go` (`resume_session`) · `frontend/src/state/agentsStore.ts`
(`agentSession`) · `frontend/src/lib/agents/persist.ts`
**Behaviour**: New in 3.50.0. A restart types the preset's resume command (AGT-010), and Claude's
is `claude --continue`: the most recent conversation **of the folder**. Two consoles in one folder —
no worktree of their own — were therefore one conversation after a restart, and the other's was
left behind. A console now goes back to the conversation that was its own.

- **Which conversation is a console's:** the one its agent last said it was in.
  `TerminalStatus.agent_session` carries it from Claude's hooks (AGT-021); the renderer keeps it
  with the console as `agentSession`, in `agents_layout`, each time it changes — so a `/clear` or a
  `/resume` inside the console moves it too.
- **On a start** the renderer sends it as `resume_session`, and Go rewrites the command: the
  `--continue` (or `-c`) becomes `--resume '<id>'`, the rest of the line as it was.
- **Only when Claude still has that conversation for that folder:**
  `~/.claude/projects/<folder>/<id>.jsonl`, the folder's name being its path with every character
  that is not a letter or a digit replaced by `-` (read from the names Claude Code 2.1.341 wrote),
  tried for the path as written and as it resolves. Otherwise the line stays `claude --continue` and
  Claude decides — `--resume` on a conversation it cannot find would end the console instead of
  opening it.
- **Left as written:** a command that is not Claude's, one with no `--continue`, one that names a
  conversation itself (`--resume`, `-r`, `--session-id`), and an id that is not letters, digits and
  dashes — it is never typed into a shell.
- **Other CLIs** report no conversation, so nothing changes for them: Antigravity is resumed by its
  folder's last conversation (AGT-040), Codex and opencode by their own `--last`/`--continue`.
- A console saved before 3.50.0 has no `agentSession` until its agent next reports one; until then
  it resumes as before.

**Not verified**: Windows, where the folder's name under `projects` was not read.

**Test coverage**:
- `clauderesume_internal_test.go`: the rewrite, each case left as written, a folder reached through
  a link, and the registry with and without Claude's folder named.
- `agentsStore.test.ts`: two consoles in one folder each keep their own, and a restart asks for
  that one; a console that never reported one sends none.
- `agents.test.ts`: `agentSession` round-trips, and a malformed one is dropped.

**Markers**: none

### AGT-044 A console's own folders
**Implementation**: `frontend/src/components/agents/NewAgentDialog.tsx` ·
`frontend/src/components/agents/CommandPreview.tsx` · `frontend/src/state/agentsStore.ts`
(`extraFolders`) · `backend/terminal/commands.go` (`extra_folders`, `ownFolders`) ·
`backend/terminal/context.go` (`withContext`, `prepareExtras`) · `backend/app/agentcontext.go`
(`grantFolders`, `ownContextFolders`)
**Behaviour**: New in 3.50.0. A workspace's context folders (AGT-028) go to every console of the
workspace. A workspace of many repositories has consoles that need a folder the others have no use
for, and making it the workspace's would hand it to all of them. The new-console dialog takes
**additional folders for this console**.

- **Offered** for a command that takes folders at all: `claude`, `codex`, `agy`. Each folder is
  picked with the system's folder dialog and is read-only unless "*May change it*" is ticked.
- **Kept with the console** (`extraFolders` in `agents_layout`) and handed over on every start,
  the first and each restart.
- **Handed over exactly as a context folder is** (AGT-028): after the workspace's, in the same
  `--add-dir`, with the same read-only rule in the console's settings and a line in the same
  `CONTEXT FOLDERS` note, its purpose given as "added for this console".
- **The same rules decide what may be handed over** (`CleanContextFolder`, WS-012):
  - a folder that no longer exists, or that is the console's own folder or inside it, is left out
    and the preview says so (`missing`, `inside`);
  - a folder the workspace already hands over stays as the workspace has it, read-only included;
  - the home, anything above it, a folder of credentials or a path that is not absolute **refuses
    the launch**, with the reason a context folder is refused for and the path.
- **With or without the workspace's context.** They are the person's choice for this console, not
  part of the context: with "*Give it the workspace's context*" unticked the console is handed these
  folders and their note and nothing else — no MCP server, no instructions, no skills, no agent's
  prompt, and none of the workspace's protected commands.
- **The preview** (`plan_agent_command`) takes the same `extra_folders` and lists them with the
  workspace's.
- **Not here:** changing a console's folders after it is created, launch templates, and unattended
  turns — a background task is handed the workspace's folders only.

**Test coverage**:
- `context_internal_test.go` (`TestAConsolesOwnFoldersAreHandedOver`): after the workspace's, alone
  without the context, each CLI's own way, the preview typing the same line.
- `agentcontext_internal_test.go` (`TestAConsolesOwnFoldersJoinTheWorkspaces`): order, duplicates,
  `missing` and `inside`, no workspace, an unattended turn handed none, and each refusal.
- `NewAgentDialog.test.tsx`: adding, the same folder twice, writable, removing, the preview asked,
  and none offered to a shell.
- `agentsStore.test.ts`: handed over at launch and again on a restart; none kept for a shell.
- `agents.test.ts`: `extraFolders` round-trips, malformed entries dropped.

**Markers**: none

### AGT-045 A Claude console is handed its folders and skills without being asked about them
**Implementation**: `backend/terminal/hooks.go` (`hookSettings`, `prepareHooks`) ·
`backend/terminal/context.go` (`planContext`, `claudeFolderFlag`) · `backend/terminal/registry.go`
(`namesFolders`) · `backend/terminal/commands.go` (the preview's line) ·
`backend/app/agentcontext.go` (`stageForClaude`, `SkillsPath`) · `backend/app/agentplugin.go`
(`buildSkillsPlugin`)
**Behaviour**: New in 3.50.0. Every start of a Claude console — the first and each restart — opened
on a row of questions, one per folder, before the agent could be spoken to.

**Measured** (2026-12-10, macOS, Claude Code 2.1.341, an interactive session in a pty, nothing sent
to the model):

- `claude --add-dir <folder>` on a folder Claude Code was never started in shows "*Adding a new
  directory: … This session hasn't worked here before. Is this a directory you created or one you
  trust? … Your answer holds for this session. Starting Claude Code in this directory and trusting
  it there lasts*", with "*No, start without it*" selected. One such question per folder, on every
  start: the answer is not kept.
- The same flag on a folder Claude Code *had* been started in and trusted (`hasTrustDialogAccepted`
  for it in `~/.claude.json`) asks nothing.
- `claude --settings <file>` with `{"permissions":{"additionalDirectories":["<folder>"]}}` asks
  nothing, and `/permissions` → Workspace lists the folder. A `.claude/skills` inside a folder
  handed over that way is **not** loaded.
- `claude --plugin-dir <folder>` on a folder laid out as a plugin asks nothing, and its skill is
  offered as `workspace:<name>`.

So, for a console that carries CoraFlow's settings (hooks on, and a command with no `--settings` of
its own — AGT-021):

- **Its folders** — the workspace's context folders (AGT-028) and the console's own (AGT-044) — are
  named in `permissions.additionalDirectories` of the session's settings file, beside the rules that
  keep the read-only ones read-only, and the `--add-dir` flag comes off its line.
- **The workspace's skills** are a plugin handed over with `--plugin-dir` (AGT-019), since a folder
  named in the settings loads none. Each skill keeps what it approves for itself (`allowed-tools`):
  the person is at the console. An unattended turn's plugin is another folder, staged without them
  (TASK-046).
- **The preview** (`plan_agent_command`) types the same line, and still lists the folders.

A Claude console that does **not** carry those settings — hooks off, or a command with `--settings`
of its own — keeps `--add-dir` on its line, and Claude Code asks: there is nowhere else to name the
folders without writing into the person's own configuration, which CoraFlow does not do. Codex and
Antigravity are unchanged (AGT-028, AGT-040).

**What changed for the person**: a skill of the workspace is `workspace:<name>` in a console, as it
already was in an unattended turn, where it used to be `<name>`. Typing `/<name>` still finds it.

**Not verified**: Windows. Whether a context folder's own `CLAUDE.md` was being loaded through
`--add-dir` before — the folders' note tells the agent to read it itself (AGT-028), which does not
depend on it.

**Test coverage**:
- `hooks_internal_test.go` (`TestAClaudeConsolesFoldersGoInItsSettings`): off the line and into the
  settings; a command with its own settings keeps its line; folders never on the line are not
  named; no folders, no entry.
- `context_internal_test.go`: the skills as `--plugin-dir`, ahead of the folders.
- `engine_internal_test.go` (`TestThePreviewTypesTheFoldersWhereTheConsoleWillGetThem`).
- `agentskills_internal_test.go` (`TestClaudeIsHandedAPluginWithOnlyTheEnabledSkills`): the plugin's
  layout, approvals kept, the folder from before 3.50.0 removed.

**Markers**: none

### AGT-046 A console's agent starts in plan mode
**Implementation**: `backend/terminal/engine.go` (`withPlanMode`) · `backend/terminal/commands.go`
(`open_agent_terminal`, `plan_agent_command`) · `frontend/src/lib/agents/context.ts`
(`takesPlanMode`) · `frontend/src/state/agentsStore.ts` (`launch`, `start`) ·
`frontend/src/lib/agents/persist.ts` · `frontend/src/components/agents/NewAgentDialog.tsx`,
`CommandPreview.tsx`
**Behaviour**: New in 3.51.0. A console opened from *New agent* starts with its agent in plan mode:
it reads and proposes before it changes anything. The dialog has a "Start in plan mode" checkbox,
**checked by default**, offered for a command that can be started that way.
`open_agent_terminal` and `plan_agent_command` take `plan_mode` (bool, false when absent); with it
the flag goes **right after the program's name**, beside the model and effort (AGT-036), so it
holds on a resumed conversation too:

| Program | Flag |
|---|---|
| `claude` | `--permission-mode plan` |
| `agy` | `--mode plan` |

**Measured** (2026-12-10, macOS, in a pty, nothing sent to the model): Claude Code 2.1.341 with
`permissions.defaultMode: "auto"` in the person's `~/.claude/settings.json` shows "auto mode on"
without the flag and "plan mode on" with it — the flag wins over the setting — and the same with
`--resume <id>` on an existing conversation. agy 1.5.28 shows `plan` in its status line with
`--mode plan`.

- **What the command already says wins.** A preset that names `--permission-mode` (or skips
  permissions with `--dangerously-skip-permissions` / `--allow-dangerously-skip-permissions`), or an
  agy preset that names `--mode` or skips permissions, is left as written, also in the
  `--flag=value` form.
- **Every start.** The session keeps `planMode` in the saved layout (absent for not), and every
  start of it — Start, Start all, a restart after a CLI update (AGT-042), a change of agent
  (AGT-033), the next run of the app — is in plan mode again.
- **The preview is the line typed**: the dialog asks `plan_agent_command` with the same `plan_mode`.

**Not offered**:
- **Codex** (0.175): it has a Plan mode, switched inside a session (Shift+Tab, `/plan`), but no flag
  or documented setting to start in it.
- **opencode**: its documentation names no way to choose the agent its interactive screen starts
  with (only `default_agent` in its configuration, which CoraFlow does not write). `--agent plan`
  is used for its unattended turns (AI-063), not for a console.
- A command with a subcommand (`claude mcp`, `agy models`) or one that answers once (`-p`).
- Consoles opened from the task board (TASK-008, AGT-023): they build or continue a task that was
  already planned, and open as before.

**Why**: a console opened with a question started in whatever mode the person's CLI defaults to —
`auto`, on the machine that reported it — and began changing things instead of answering.
**Edge cases**: a session saved before 3.51.0 has no `planMode` and starts as it always did. Plan
mode is the agent's own: once the person approves a plan inside the console, the agent leaves it
by itself; the next start of the console is in plan mode again.
**Test coverage**: `engine_internal_test.go` (`TestAConsoleIsStartedInPlanModeWhenAskedTo`) ·
`context.test.ts` · `agentsStore.test.ts` · `agents.test.ts` · `NewAgentDialog.test.tsx`.
**Markers**: none

### AGT-047 The consoles of the workspace in view
**Implementation**: `frontend/src/lib/agents/workspaceScope.ts` (`inWorkspace`) ·
`frontend/src/components/agents/AgentsView.tsx` · `frontend/src/state/agentsStore.ts` (`focus`,
`startAll`)
**Behaviour**: the agents view lists and lays out only the consoles of the active workspace, plus
those launched with none. Another workspace's consoles keep running, notify (AGT-012) and count
toward "Next waiting"; focusing one — from a notification, the list, the board or the home page —
makes its workspace the active one first. "Start all" starts the stopped consoles in view only.
**Why**: with every workspace's consoles in one list, a console of one workspace read as working in
another. Nothing was handed across: each console gets its own workspace's context, which
`backend/app/workspaceisolation_internal_test.go` holds.

## What Warp's agents have, here (AGT-048 … AGT-057)

New in 4.2.0. Compared with Warp's agent mode (docs.warp.dev/agents, read 2026-12-15), a console
lacked a place to write a prompt, a queue, a way to hand it code or a failure, how full its context
is, its past conversations, a choice of how much it may do alone and the controls of a turn. Each is
below. Left out: sharing a session (a network service), cloud agents (paid), and folding a block
(AGT-016).

### AGT-048 How much a console's agent may do without asking
**Implementation**: `backend/terminal/autonomy.go` (`withAutonomy`) · `backend/terminal/commands.go`
(`open_agent_terminal`, `plan_agent_command`: `autonomy`) · `frontend/src/lib/agents/autonomy.ts` ·
`frontend/src/components/agents/NewAgentDialog.tsx` (*Permissions*) · `frontend/src/state/agentsStore.ts`
**Behaviour**: *New agent* has a *Permissions* choice. Absent — "As your CLI is configured", the
default — types nothing. Otherwise the flags go right after the program's name, before plan mode's
(AGT-046), and are kept with the console (`autonomy` in `agents_layout`): every start of it is at that
level again.

| Level | Claude Code | Codex | agy |
|---|---|---|---|
| `ask` — Careful | `--permission-mode default` | `--sandbox read-only --ask-for-approval on-request` | not offered |
| `edits` — Normal | `--permission-mode acceptEdits` | `--sandbox workspace-write --ask-for-approval on-request` | `--mode accept-edits` |
| `free` — No questions | `--dangerously-skip-permissions` | not offered | not offered |

- **With plan mode**: `ask` and `edits` are left to plan mode, which the agent leaves itself once its
  plan is approved; `free` becomes `--permission-mode plan --allow-dangerously-skip-permissions`, so
  skipping stays available beside the plan.
- **What the command says wins**: a command that names its permissions (`--permission-mode`, a skip
  flag; Codex's `-s`/`-a`/`--full-auto`/bypass; agy's `--mode`) is left as written.
- **Why `free` only for Claude**: a workspace's protected commands (AGT-030), committing and pushing
  (AGT-039) reach Claude as `permissions.ask` rules, which hold in every mode, the skipping one
  included (`protected.ClaudeRules`). They reach Codex only as words; whether agy's `ask` rules hold
  once it skips permissions was not measured.
- Codex takes the flags before a subcommand: `codex --sandbox read-only --ask-for-approval on-request
  resume --help` parsed (0.177.4).

### AGT-049 How full a Claude console's context is
**Implementation**: `backend/terminal/statusline.go` (`RunStatus`, `readStatus`, `statusLineTaken`) ·
`backend/terminal/hooks.go` (`hookSettings`: `statusLine`) · `backend/terminal/state.go` (`Context`) ·
`main.go` (`--agent-status`) · `frontend/src/components/agents/AgentPrompt.tsx` (`ContextMeter`)
**Behaviour**: the settings a Claude console starts with (AGT-021) also name this binary as Claude
Code's status line: `CoraFlow --agent-status <session folder>`. Claude runs it after each message
with the conversation's state on stdin; it records `context_window.context_window_size`,
`used_percentage`, the tokens of `current_usage` and the `model` as an event of the session's folder
(`CoraFlowStatus`) — only when they changed — prints nothing and exits 0. The status carries it as
`context` (null until reported, and again once the agent ends); the bar draws a short meter and its
percentage, amber from 65 %, red from 85 %, the counts and the model in its tooltip.
**Measured** (2026-12-15, Claude Code 2.1.348, in a pty, before any message): `context_window` came
with `context_window_size: 1000000` for Opus 5.5 and `used_percentage: null`. The person's own
transcripts hold requests well past 200 000 tokens on that model, so the window cannot be guessed
from the model's name — which is why the status line, and not the transcript, is read.
**Edge cases**:
- **Someone else's status line**: `--settings` would replace it. When the person's
  `~/.claude/settings.json`, the project's `.claude/settings.json` or `.claude/settings.local.json`
  name a `statusLine`, the console does not, and shows no meter.
- Codex and agy report nothing of the kind: no meter.
- A status line never fails Claude: anything unreadable answers 0 and records nothing.

### AGT-050 The permission mode the agent is in
**Implementation**: `backend/terminal/hooks.go` (`hookEvent.PermissionMode`) ·
`backend/terminal/state.go` · `frontend/src/components/agents/AgentPrompt.tsx`
**Behaviour**: every Claude Code hook carries `permission_mode` (measured, 2.1.348); the status keeps
the last one as `permission_mode` ("" once the agent ends). The bar's *Mode* button names it —
Asks, Accepts edits, Plan, Auto, No questions; another value as reported — and a click writes
Shift+Tab, which Claude cycles its modes with.
**Edge cases**: no hook fires on a mode change, and the status line's input carries no mode
(measured, 2.1.348) — so after a click the button reads just *Mode* until a turn starts or an event
reports a different one, rather than keep naming the mode it left. Claude itself may switch model
with the mode (Haiku shows Sonnet in plan mode, measured): the meter names what its status line
reports.

### AGT-051 A folder's past conversations
**Implementation**: `backend/terminal/conversations.go` (`Conversations`) · `list_agent_conversations`
· `frontend/src/components/agents/ConversationsDialog.tsx` · `frontend/src/state/agentsStore.ts`
(`resumeIn`, `start(key, opening)`)
**Behaviour**: the bar of a Claude console opens its folder's conversations: each transcript under
`~/.claude/projects/<folder>/` (the folder named as in AGT-043, for the path as written and as it
resolves), the latest first, at most 200. Its title is Claude's last `aiTitle`, or else the first
thing the person asked; a line shows that first prompt, how many prompts and when it was last
written. A search filters by title and first prompt. A transcript with no prompt of the person's —
only `isMeta` records, tool results, a command's own output — is left out; a record longer than
4 MB is skipped, not the file.
- **Open here**: the console is stopped and started again with `<its command> --resume <id>`, and
  the id becomes its `agentSession`, so its next restarts go back to it (AGT-043). An id that is not
  8–64 letters, digits and dashes is refused before anything stops.
- **New console**: a console beside it, the same preset, folder, agent, model, folders and
  permissions, opened on `--resume <id>`.

### AGT-052 An image pasted into the composer
**Implementation**: `backend/terminal/attachments.go` (`SaveAttachment`) · `save_agent_attachment` ·
`frontend/src/components/agents/AgentPrompt.tsx` (`onPaste`)
**Behaviour**: an image pasted into the composer is written, 0600, as
`<session folder>/attachments/<time>.<ext>` and shown as a chip; it is sent with the prompt and
removed with the console's folder when the session ends. Only a live agent console's, PNG, JPEG,
GIF or WebP, at most 20 MB.
**Measured** (2026-12-15, Claude Code 2.1.348, the prompt recorded and blocked by a
`UserPromptSubmit` hook, nothing sent to the model): an image's path pasted on its own became
`[Image #1]`; the same path inside a longer paste stayed text. So each image goes as a paste of its
own (AGT-053).

### AGT-053 The composer
**Implementation**: `frontend/src/lib/agents/composer.ts` (`promptInput`, `mentionAt`, `matchFiles`) ·
`frontend/src/state/agentComposerStore.ts` · `frontend/src/components/agents/AgentPrompt.tsx`
**Behaviour**: under every running console of Claude, Codex, agy or opencode — not a shell's — a
text box: Enter sends, Shift+Enter is a new line, ⌘/Ctrl+Enter sends too. What is sent is written
to the console as a bracketed paste of the text, a paste of each image's path, then Enter, in one
write. `@` opens the repository's files (`list_repo_files` of the console's folder, read once):
a name starting with what was typed, then a path holding it, then one with its letters in order;
↑↓ choose, Enter or Tab complete it as `@path `. A console linked with *mirror typing* (AGT-014)
sends to every linked one, and the placeholder says so. Typing straight into the terminal still works.
**Measured** (2026-12-15, Claude Code 2.1.348, the prompt recorded and blocked by a hook): a paste
and Enter in one write arrived whole, line breaks included; so did a paste and Enter 50 ms apart; a
40-line paste arrived whole, folded by Claude into a `<pasted_content>` block; `@go.mod` arrived as
written, also as the prompt's last word.
**Edge cases**: the end-of-paste marker is removed from the text, so nothing inside can end the
paste early and be typed as keys; Windows line ends become `\n`.

### AGT-054 The agent bar
**Implementation**: `frontend/src/lib/agents/composer.ts` (`barActions`, `BAR_MODELS`) ·
`frontend/src/components/agents/AgentPrompt.tsx`
**Behaviour**: above the composer:

| CLI | Buttons |
|---|---|
| Claude Code | Stop the turn (Esc) · /compact · New conversation (`/clear`) · Mode (AGT-050) · Model (`/model opus\|sonnet\|haiku\|fable`) · Past conversations (AGT-051) · Saved prompts · the context meter (AGT-049) |
| Codex | Stop the turn (Esc) · /compact · New conversation (`/new`) · Saved prompts |
| agy, opencode | Stop the turn (Esc) · Saved prompts |

Stop and Mode write their keys at once; /compact and a new conversation go like a prompt — queued
behind a turn under way (AGT-056) — and are kept out of the history.

### AGT-055 Handing something to an agent
**Implementation**: `frontend/src/state/agentComposerStore.ts` (`agentTarget`, `sendToAgent`) ·
`frontend/src/components/editor/EditorPane.tsx` (`cf-send-to-agent`) ·
`frontend/src/components/git/ChangesPanel.tsx` (`sendDiff`) · `frontend/src/components/agents/AgentTerminal.tsx`
**Behaviour**: four places send to an agent console:
- the editor's right-click *Send to agent*: the selection as `path:start-end` and a fenced block in
  the file's language, or, with nothing selected, `@path`;
- a Changes row's *Send the changes to an agent*: the file's diff, as a fenced `diff`;
- a block of a shell console (AGT-016): *Send the output to an agent* — `$ command` and its last
  200 lines, fenced — and, when it failed, *Ask an agent to fix it*: the same, after a request
  naming the command and its exit code, **sent at once** (queued behind a turn).

The console is the focused one when it is a running agent console of the workspace in view,
otherwise the last such one; the agents view opens on it. Everything but the fix lands in its
draft, after what is there, for the person to finish. With no agent console running, the new-console
dialog opens on the active project with the text as its opening task (AGT-020).

### AGT-056 Prompts wait for the turn to end
**Implementation**: `frontend/src/state/agentComposerStore.ts` (`submit`, `drain`, `followQueues`) ·
`frontend/src/lib/agents/composer.ts` (`inTurn`, `readyForPrompt`) · `backend/terminal/state.go` (`Status.Dialog`, `tracker.interrupted`, `pressedEsc`) · `backend/terminal/registry.go` (`Write`)
**Behaviour**: a prompt sent while the console is `running`, or while others wait, joins the
console's queue instead, shown above the composer, each with *Send now* and *Remove*. When a status
arrives — subscribed at start-up, whichever view is open — a console whose agent is `waiting_input`
or `idle` sends its oldest waiting prompt; the next waits for the turn that one starts. Not while it
is in `attention`: a permission or a question is the person's to answer first. A console that stops
drops its queue. The queue is not stored.
**A menu inside the turn**: a permission, the plan to approve, `AskUserQuestion` or an MCP
form stop the turn at a menu whose Enter picks the option it has marked. The status says so —
`dialog`, set while `exact`, in a turn and asking — and a prompt sent then joins the queue instead
of being typed into the menu; it goes once the person has answered in the console and the turn
ended. A question put through CoraFlow's tool (AGT-022) comes after the turn ends, with the agent's
box free: `dialog` stays false and a prompt then answers it at once.
**Esc ends the turn**: Claude Code sends no `Stop` for a turn the person stops with Esc — a
menu cancelled with it included (measured, 2.1.348) — which left the console `running`, and its
queue waiting, until the next prompt. A write holding the Esc key — an Esc that ends it or is
followed by another, since keys typed together are joined (AGT-014) and the key may come after the
terminal's own focus report; an arrow key, Alt+key, a focus report or a paste is a sequence that
starts with Esc and never ends with one — to a console whose agent reports its turns and is in one
ends that turn there, and what it asked with it; the bar's *Stop the turn* writes the same key. The
next queued prompt then goes.
**Why ours and not the CLI's**: Claude Code takes text typed during a turn and may hand it to the
agent mid-turn; a queue that waits for the turn's end means the same thing for every CLI.

### AGT-057 What was sent before, and saved prompts
**Implementation**: `frontend/src/state/agentComposerStore.ts` (`HISTORY_SETTING`,
`SAVED_PROMPTS_SETTING`) · `frontend/src/lib/agents/composer.ts` (`remember`)
**Behaviour**: every prompt sent — not a slash command — is remembered across consoles, the latest
first, each once, at most 100 (`agents_prompt_history`). ↑ in an empty composer brings back the last;
↑/↓ walk the rest. The bar's *Saved prompts* lists the person's saved ones (`agents_saved_prompts`):
a click adds one to the draft; *Save this prompt* keeps the draft; *Remove a saved prompt…* lists
them to remove one. A setting that cannot be read is started over, not refused.

**Test coverage**: `agentbar_internal_test.go` (AGT-048 … AGT-052) · `composer.test.ts` ·
`agentComposerStore.test.ts` · `AgentPrompt.test.tsx` · `agentsStore.test.ts` (autonomy, `resumeIn`) ·
`agents.test.ts` (autonomy round-trip).
**Not verified**: Windows, where the status line's command is double-quoted like the hooks'.

