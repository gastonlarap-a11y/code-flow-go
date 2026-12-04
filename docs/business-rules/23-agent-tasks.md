# 23 — Agent tasks: what was asked, and where it stands

The agents view (`22-agent-terminals.md`) answers "which console needs me now". It does not answer
"what did I ask for, and what came of it": a console is a place where work happens, not the work.
A **task** is the work — a goal written down, the console it was handed to, and where it stands —
and the **board** shows every task of a workspace in five columns.

**This document is not a port.** There is no C# original, no `BUG-*` to preserve and no
`AMBIGUOUS-*` to resolve. Every rule below was decided here.

## Scope

- `backend/agenttasks/` — the store, the runner of unattended turns and their commands
- `backend/storage/schema.sql` — `agent_tasks`, `agent_task_runs`
- `frontend/src/lib/agents/tasks.ts` — the rules: which column, what a console's report changes
- `frontend/src/state/agentTasksStore.ts` — loading, saving, starting, following the consoles
- `frontend/src/components/agents/TaskBoard.tsx`, `TaskDialog.tsx` — the board and the task's form

---

### TASK-001 What is stored, and what is not
**Implementation**: `backend/storage/schema.sql` · `backend/agenttasks/store.go`
**Behaviour**:

```sql
CREATE TABLE IF NOT EXISTS agent_tasks (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    project_id   TEXT REFERENCES projects(id) ON DELETE SET NULL,
    title        TEXT NOT NULL,
    goal         TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL DEFAULT 'pending',
    console_key  TEXT NOT NULL DEFAULT '',
    result       TEXT NOT NULL DEFAULT '',
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_agent_tasks_workspace ON agent_tasks (workspace_id, created_at);
```

`status` is one of `pending`, `active`, `review`, `done` — only what has to outlive the console.
Whether an active task is *running* or *waiting on the person* is read from its console while it
lives (TASK-003) and never stored: a column that goes stale the moment the app closes would lie on
the next launch.

`console_key` is the renderer's key for the console (AGT-013), not a foreign key: consoles live in
the `agents_layout` setting, and a task outlives the console it ran in. `result` is what the agent
said when it called the task done (AGT-022).

**Edge cases**:
- Deleting a workspace deletes its tasks; deleting a project leaves them with `project_id` null,
  shown as "No project".
- A title is 1–200 bytes after trimming and a goal at most 8 000; a save past either is refused
  (`ErrTooLong`), never cut. `result` is cut at 1 000 bytes on a rune boundary: it is the agent's
  text, not the user's.

### TASK-002 The commands
**Implementation**: `backend/agenttasks/commands.go`

| Command | Parameters | Result |
|---|---|---|
| `list_agent_tasks` | `workspaceId: string` | `AgentTask[]`, oldest first; `[]` when none |
| `save_agent_task` | `task: AgentTask` | the row as stored |
| `delete_agent_task` | `id: string` | — |

`AgentTask` is `{id, workspace_id, project_id, title, goal, status, console_key, result,
created_at, updated_at}`, snake_case.

`save_agent_task` creates when `id` is empty (status defaults to `pending`) and replaces otherwise.
One command for both because the renderer holds the whole task either way and a board edits every
field of it. `workspace_id` and `created_at` are set on creation and never rewritten: the answer
carries the stored values whatever the request said.

**Edge cases**:
- An unknown `id` on save is an error (`agent task not found`); on delete it is not — the board
  deletes a card it may already have lost.
- A status outside the four is refused.

### TASK-003 The five columns
**Implementation**: `frontend/src/lib/agents/tasks.ts` (`columnOf`, `reconcile`, `waitingReason`) ·
`frontend/src/state/agentTasksStore.ts` (`settle`, `watch`)
**Behaviour**:

| Column | A task is here when |
|---|---|
| To do | `pending` |
| In progress | `active`, and its console is `running` (or has started and not reported yet) |
| Needs you | `active`, and anything else: its turn ended without the task being called done, it asked something, it waits for a permission, its console is stopped or was removed. The card says which |
| Review | `review` |
| Done | `done` |

A card moves by itself between the middle three. Two of those moves are **stored**, because they
are the agent's own word and must survive the console:

- `active` → `review` when the console reports `declared = done` (the agent called `task_done`,
  AGT-022); `result` takes the summary.
- `review` → `active` when the console is `running` again and no longer `declared = done` — the
  person answered, and the agent is back at work.

`pending` → `active` is TASK-004. `done`, and back from it, are the user's: "Mark as done" from
any of the middle three, "Reopen" from Review or Done (to `active` while the task still has a
console, to `pending` when it does not).

The tasks of the active workspace are loaded when the workspace is, not when the board opens, and
the store follows the consoles' states for the app's lifetime — an agent that calls its task done
while another view is open still moves its card. Loading also settles each task against its
console's current state, which catches up whatever was said while another workspace was active.

**Edge cases**:
- After a relaunch every console is stopped (AGT-013), so every `active` task reads "Needs you —
  its console is stopped". Starting the console again (it resumes the agent's conversation where
  the preset allows it) puts the card back in "In progress".
- A save that fails during an automatic move puts the card back where the database has it.

### TASK-004 Starting a task
**Implementation**: `frontend/src/state/agentTasksStore.ts` (`start`) ·
`frontend/src/lib/agents/tasks.ts` (`openingPrompt`) · `frontend/src/components/agents/TaskDialog.tsx`
**Behaviour**: a pending task is started from its form: which agent (only presets that take an
opening prompt, AGT-020), and whether in a worktree of its own (on by default, GIT-050). Starting
launches a console exactly as the agents view does — titled with the task's title, in the task's
project, with the repository's map attached, because the tools the task is finished with travel on
that server (AGT-018, AGT-022) — and stores `status = active` with the console's key.

The opening prompt is the goal (the title when there is none) on one line, followed by one
sentence: call `task_done` with a short summary when the work is complete and verified; call
`ask_user` and stop when a decision is needed. One line because the prompt is typed into a shell as
part of a command (AGT-006).

Saving and starting are two buttons: a board is also where work is written down before anyone is
asked to do it, and starting spends the user's quota.

**Edge cases**:
- The console is launched before the link is stored. If storing fails, the console exists, the
  task stays pending, and the form says so.
- Deleting a task touches neither its console nor its worktree.

### TASK-005 A task run with no console
**Implementation**: `backend/agenttasks/runner.go` · `backend/agenttasks/runs.go` ·
`backend/ai/agentturn.go` · `backend/app/agenttasks.go` · `backend/storage/schema.sql`
**Behaviour**: a console is for work the person watches and steers. Most tasks on a board are
handed over and looked at when done, so a task can also run **in the background**: one turn of an
agent with no terminal, to the end, after which the card says what it answered and what it spent.

```sql
CREATE TABLE IF NOT EXISTS agent_task_runs (
    id            TEXT PRIMARY KEY,
    task_id       TEXT NOT NULL REFERENCES agent_tasks(id) ON DELETE CASCADE,
    state         TEXT NOT NULL,            -- queued | running | done | failed | stopped
    step          TEXT NOT NULL DEFAULT '', -- the pipeline step, '' outside one
    provider      TEXT NOT NULL DEFAULT '',
    model         TEXT NOT NULL DEFAULT '',
    session_id    TEXT NOT NULL DEFAULT '', -- the engine's conversation
    repo_path     TEXT NOT NULL DEFAULT '',
    work_path     TEXT NOT NULL DEFAULT '', -- the worktree, or the project's folder
    branch        TEXT NOT NULL DEFAULT '', -- '' when it ran in the project's folder
    prompt        TEXT NOT NULL DEFAULT '',
    text          TEXT NOT NULL DEFAULT '',
    error         TEXT NOT NULL DEFAULT '',
    billed_tokens INTEGER,                  -- NULL: the engine reported no usage
    cached_tokens INTEGER,
    cost_usd      REAL,
    started_at    TEXT NOT NULL,
    ended_at      TEXT NOT NULL DEFAULT ''
);
```

A turn, in order:

1. **Where.** The first turn works in the task's project — in a worktree of its own
   (`agent/task-<title>-<time>`, GIT-050) when asked, which is the default, or in the project's
   folder. Every later turn goes on where the last one worked, in the same conversation
   (`session_id`), unless that folder is gone — a worktree merged or discarded — and then it starts
   over as a first turn.
2. **What it is told.** The first turn: the goal (the title when there is none). A later one: the
   person's message, or "Continue with the task: …" when there is none. Every turn also carries a
   fixed system prompt: work unattended, decide instead of asking, verify with the project's own
   commands, never weaken a check, do not commit, end with a short summary.
3. **On which engine.** The one fixes are routed to (`AI-026`): it is the engine the person chose
   to let write. As for a fix, the engine's write tools are allowed and edits are approved without
   asking — nobody is there to answer. An engine with no tool loop is refused.
4. **What becomes of it.** `done` → what changed in a worktree is committed as
   `feat(agent): <title>` (GIT-055), `agent_tasks.status` becomes `review` and `result` the answer.
   In the project's own folder nothing is committed: that checkout is the person's. `failed` (the
   engine's own error, sentinel first, or `stopped after 1h0m0s`) and `stopped` leave the task
   `active`, which the board shows as "Needs you" with the reason.

The engine's process is ended by its run id, not by the turn's context — the AI layer does not tie
the two (`AI-011`) — so stopping, and the one-hour bound, both go through `stop`.

`AgentTask` gains three read-only fields, ignored by `save_agent_task`: `run` (the latest turn, or
null), `spent_tokens` and `spent_usd` (the sums over its turns that reported usage). The usage is
Claude Code's own (`usage` and `total_cost_usd` of its result event, measured 2026-12-04 on
2.1.336): `billed_tokens` is fresh input + output + cache writes, `cached_tokens` the cache reads,
and `cost_usd` list price — an equivalent, not an invoice, on a subscription. The other engines
report none, and their turns show none.

**Edge cases**:
- A task with no project, or whose project is gone: `this task has no project to work in`.
- A second turn while one is going: `this task is already running`.
- The person marks the task done while its turn runs: the turn finishes and is recorded, and the
  task stays done.
- The task is deleted while its turn runs: the turn is stopped.
- No turn outlives the application. At start-up every row still `queued` or `running` becomes
  `stopped` with `CodeFlow was closed while this turn ran`.

### TASK-006 The run commands and the event
**Implementation**: `backend/agenttasks/commands.go`

| Command | Parameters | Result |
|---|---|---|
| `start_agent_task_run` | `request: { task_id, worktree, message, provider, model }` | the task as it now stands (`active`, `run.state = queued`); the turn outlives the call |
| `stop_agent_task_run` | `taskId: string` | — ; not an error when nothing runs |
| `list_agent_task_runs` | `taskId: string` | `AgentTaskRun[]`, oldest first |

`provider` and `model` override the routed engine; blank means as routed. `worktree` is read on
the first turn only.

Event `agent-task:changed`, payload `AgentTask`: a task whose stored half changed without the
renderer asking — its turn left the queue, ended, or moved the card. The renderer replaces its row.

### TASK-007 How many run at once
**Implementation**: `backend/agenttasks/governor.go`
**Behaviour**: at most **6** turns run at once across everything, and at most **3** on one
provider-and-model. A turn past either cap is `queued` and starts when a slot is given back.
Stopping a queued turn takes it out of the queue. The per-model cap exists because rate limits are
per model, and several agents on one model fail together on the same limit.

### TASK-008 The board, for a task in the background
**Implementation**: `frontend/src/lib/agents/tasks.ts` (`columnOf`, `waitingReason`,
`resumeInConsole`, `spentLabel`) · `frontend/src/state/agentTasksStore.ts` ·
`frontend/src/components/agents/TaskBoard.tsx`, `TaskDialog.tsx`
**Behaviour**: starting a task asks how — in a console (TASK-004) or in the background.

- An `active` task whose latest turn is `queued` or `running` is "In progress", console or not; the
  card says which, and has a stop button.
- With no console, a turn that `failed` or was `stopped` puts the card in "Needs you" with that
  reason, and a failure's message.
- A card with turns shows what they spent: tokens, and `≈ USD n.nn API` when an engine priced them.
- A task whose turn is over, and that no console took over, can be **sent back** from its form with
  a message: another background turn, same place, same conversation.
- **Continue in a console** opens a console where the turns worked and links it to the task. For
  Claude Code it resumes the conversation by id (`claude --resume <session_id>`, only when the id
  is plainly an id — it is typed into a shell); for the others, the preset's own resume command.
  A worktree the turn worked in becomes the console's worktree, so its changes, the check, the
  review and the merge are where they are for any agent (AGT-023). From then on the task is the
  console's (TASK-003).

**Edge cases**:
- A task under review whose turns are continued in a console goes back to "In progress" as soon as
  that console is working (TASK-003): opening the console is going back to work.

**Measured** (2026-12-04, macOS, Claude Code 2.1.337, the server build driven in a browser): a task
asking for one new file, started in the background in a worktree of its own, went "In progress"
(queued, then working) → "Review" by itself in about 25 s, with the agent's summary on the card and
`64.5 k tokens · ≈ USD 1.04 API` — the floor of a turn on the largest model, almost all of it the
CLI's own context being written to the cache. The change was one commit, `feat(agent): <title>`,
on `agent/task-<title>-<time>`. "Continue in a console" opened Claude Code in that worktree with
the turn's conversation on screen, and the worktree dialog showed the commit to merge and its diff.
**Not verified**: Windows. Codex, Gemini and opencode as the engine of a background turn. Stopping
a turn, a failed turn and a queued one in the running app (tests only). Sending a task back from
its form.

## Not here yet

Agents other than Claude Code and Codex reporting through a protocol of their own. A separate change.
