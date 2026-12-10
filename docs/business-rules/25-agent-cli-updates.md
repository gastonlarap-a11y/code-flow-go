# 25 — The agents' CLIs, kept current

The person installs the CLIs their agents run: Claude Code, Codex, Antigravity (`agy`), opencode.
Each came from somewhere different, and each falls behind in its own way.

- Claude Code updates itself from npm while npm's global folder is writable.
- `agy` has its own background updater.
- A Codex installed with Homebrew does not update itself, and was found twenty releases behind.
- A console that types a CLI into its shell keeps running the old binary until it is started again,
  even after the CLI updated.

This document says how CodeFlow finds each CLI, how it learns what is current, how it updates the
CLI with the installer it came from, and how the open consoles are told about the new version.

**This document is not a port.** There is no C# original, no `BUG-*` to preserve and no
`AMBIGUOUS-*` to resolve. Every rule below was decided here, in 3.49.0.

**The one exception to "the app never installs anything"** (`21-requirements.md`): it updates a CLI
the person already installed, with the installer they used. It never installs a CLI that is not
there, never switches installers, and does nothing when its setting is off.

## Scope

- `backend/agentcli/` — finding each CLI, its installer, its version and the latest, and the update
- `backend/ai/version.go` (`ForgetEngineVersions`) — the AI-016 cache, cleared after an update
- `frontend/src/state/agentCliStore.ts` — the check on start and every six hours, and the setting
- `frontend/src/components/settings/AgentCliUpdates.tsx` — Settings → Requirements
- `frontend/src/lib/agents/cliRestart.ts`, `frontend/src/state/agentsStore.ts` (`cliUpdated`,
  `restartNow`) — the open consoles (`22-agent-terminals.md` AGT-042)
- `backend/ai/discovery.go` (`FindAllOnPath`) — every install of a CLI on the search path (CLI-007)

---

## Rules

### CLI-001 The CLIs

| id | name | binary | npm package | own update command | updates itself (native) |
|---|---|---|---|---|---|
| `claude` | Claude Code | `claude` | `@anthropic-ai/claude-code` | `claude update` | yes |
| `codex` | Codex | `codex` | `@openai/codex` | `codex update` | no |
| `agy` | Antigravity | `agy` | — | `agy update` | yes |
| `opencode` | opencode | `opencode` | `opencode-ai` | — | — |

- The update commands were read from each CLI's `--help`: claude 2.1, codex 0.153, agy 1.5.
- opencode's documentation names no update command.
- "Updates itself" is what each vendor's documentation says of its native install.
  - Claude Code: "Native installations automatically update in the background".
  - Antigravity: a background self-updater, opted out of with `AGY_CLI_DISABLE_AUTO_UPDATE`.

### CLI-002 Which installer a CLI came from

The binary is found as an AI run finds it (`ai.FindOnPath`, AI-004), and its symlinks are followed.
The resolved path tells the installer:

- a path containing `/node_modules/` → **npm**;
- `/Caskroom/<name>/` → a **Homebrew cask** `<name>`;
- `/Cellar/<name>/` → a **Homebrew formula** `<name>`;
- anything else → **native**: the vendor's own installer.

On this machine, for example:

- `claude` resolves to `/opt/homebrew/lib/node_modules/@anthropic-ai/claude-code/bin/claude.exe` (npm);
- `codex` resolves to `/opt/homebrew/Caskroom/codex/0.153.2/bin/codex` (cask);
- `agy` is `~/.local/bin/agy` (native).

### CLI-003 The version it runs and the latest one

**The version it runs** is the first dotted number in what `<binary> --version` prints. It is asked
afresh on every check, never from AI-016's cache: after an update, the change is the point.

**The latest one** is what that installer can move to:

- **Homebrew:** `brew outdated --json=v2 [--cask] <name>`. A CLI it lists is behind, and its
  `current_version` is the latest. One it does not list is current, and its latest is the version
  it runs, read from the CLI rather than from the version folder in its path, which a symlink can
  still name after an upgrade. It is Homebrew's answer rather
  than the npm registry's, because a cask can trail the registry by hours. An update that cannot move
  would otherwise be tried for nothing.
- **npm, or a native install of a CLI with an npm package:**
  `GET https://registry.npmjs.org/<package>/latest` with no credentials, read for `version`. Claude
  Code, Codex and opencode number their releases the same everywhere.
- **Native, with no package (`agy`):** unknown. Nothing published says it. Its version is still read
  on every check, so an update its own updater made is noticed (CLI-005).

A CLI is **outdated** when the latest is a higher version, compared number by number.

### CLI-004 `agent_cli_status` and `agent_cli_update`

- `agent_cli_status` answers every CLI of CLI-001, in that order:
  `{id, name, installed, path, method, version, latest, outdated, self_updating, can_update,
  other_installs}`.
  - `other_installs` are the other installs of the same CLI on the search path (CLI-007); an empty
    list, never null.
  - `latest` is null when unknown.
  - `self_updating` is true only for a native install that updates itself.
  - `can_update` says there is a command for this install.
  - A CLI that is not installed is reported with `installed: false`. Nothing here fails.
- `agent_cli_update(id)` runs, with the installer the CLI came from:
  - **npm:** `npm install -g <package>@latest`. This is the form Claude Code's setup page gives; it
    warns against `npm update -g`. The npm run is the one beside the binary that was found, and the
    first on the search path only when there is none there (CLI-007).
  - **Homebrew:** `brew upgrade --cask <name>` or `brew upgrade <name>`.
  - **native:** `<binary> update`, when CLI-001 names one.
- How the update runs:
  - One update at a time. Two installers writing one global folder at once is how an install ends up
    half-written.
  - The environment is `proc.Environment` (SEC-007), and the timeout is ten minutes.
  - The answer is `{id, before, after, ok, message}`. `message` is the last 600 characters of what a
    failing installer printed.
  - An unknown id, or an install with no update command, is an error.
- After every run the AI-016 cache is cleared (`ForgetEngineVersions`), so the next chat turn stamps
  the new version.

### CLI-005 When it runs, and the setting

- The setting `agent_cli_updates` takes three values:
  - **`auto`** (the default): an outdated CLI that `can_update` is updated, one after the other, and
    a success says so in a toast ("Codex updated: 0.153.2 → 0.175.0").
  - **`notify`:** a toast says which version is out and where to update it. Nothing is installed.
  - **`off`:** no automatic check at all.
- The check runs ten seconds after launch, out of the way of start-up, and then every six hours.
  - An automatic check that cannot look stays silent, as the app's own updater does (BOOT-021).
  - A failed update says why.
- **A change of version is an update, whoever made it.**
  - The store keeps the version each CLI ran at the last check.
  - A different one now, whether this app updated it or the CLI's own updater did, is passed to the
    agents view, which marks the open consoles still on the earlier one (AGT-042). None is
    restarted: that is the person's to do.
  - The first check after launch has nothing to compare with, and needs nothing: every saved console
    comes back stopped (AGT-013).

### CLI-006 Settings → Requirements

- Under the AI engines, a card lists every installed CLI with:
  - its version;
  - where it came from;
  - "*X available*", "*up to date*" or "*updates itself*";
  - an **Update** button when it `can_update`.
- The card also holds the setting's selector, **Check now** and, when something is behind,
  **Update all**.
- Opening the card looks without updating: opening Settings is not asking for one.
- A CLI installed twice says so under its row (CLI-007).

### CLI-007 Two installs of one CLI

New in 3.50.0. A machine can hold the same CLI twice — measured on 2026-12-10: Claude Code under
Homebrew's npm (`/opt/homebrew/bin/claude`) and under a version manager's Node
(`~/.local/share/mise/installs/node/24/bin/claude`). CodeFlow finds a CLI in its install folders
before the inherited search path (AI-004); a console's shell uses the search path alone. So the two
can disagree: CodeFlow read and updated one copy while every console ran the other, and marked the
consoles (AGT-042) for an update to a binary none of them was running.

- **It is said, not resolved.** `agent_cli_status` lists in `other_installs` every other place the
  binary is found on the search path that resolves to a different file than `path`. A second shim
  onto the same install is not another install, and a folder listed twice counts once.
  Settings → Requirements shows them under the CLI's row, with the one CodeFlow reads, and says to
  keep only one. CodeFlow removes nothing: which install stays is the person's choice (CLI-001).
- **The search order is not changed.** It is the one an AI run finds its engine by (AI-004).
- **An npm update goes to the install that was read:** `npm install -g` writes into the prefix of
  the npm that runs it, so the npm beside the binary is the one run. With two Nodes, the first npm
  on the path may be the other one's, and the update would land in the install nobody asked about.

## Test coverage

- `backend/agentcli/agentcli_internal_test.go`:
  - the installer read from a path;
  - comparing versions;
  - a status for each kind of install, with Homebrew's answer winning over the registry's;
  - a current cask;
  - the update command for each installer;
  - no command for a native opencode;
  - a second install reported once, a second shim onto the same one not at all, and an empty list
    otherwise (CLI-007);
  - an npm install updated by the npm beside it, and by the path's when there is none;
  - a failed update's output;
  - an unknown id.
- `frontend/src/state/agentCliStore.test.ts`:
  - `auto` updates and passes the version on;
  - `notify` only tells;
  - `off` does not look;
  - a self-update is noticed;
  - failures.
- `backend/ai/findall_test.go`: every place a binary is found, in search order.
- `frontend/src/components/settings/AgentCliUpdates.test.tsx`: the note for a CLI installed twice.
- `frontend/src/lib/agents/cliRestart.test.ts` and `frontend/src/state/agentsStore.test.ts` (AGT-042).
