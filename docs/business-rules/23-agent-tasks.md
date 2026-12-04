# 23 — Agent tasks: what was asked, and where it stands

The agents view (`22-agent-terminals.md`) answers "which console needs me now". It does not answer
"what did I ask for, and what came of it": a console is a place where work happens, not the work.
A **task** is the work — a goal written down, the console it was handed to, and where it stands —
and the **board** shows every task of a workspace in five columns.

**This document is not a port.** There is no C# original, no `BUG-*` to preserve and no
`AMBIGUOUS-*` to resolve. Every rule below was decided here.

## Scope

- `backend/agenttasks/` — the store and its three commands
- `backend/storage/schema.sql` — `agent_tasks`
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

## Not here yet

Headless runs with tokens and cost per task, a cap on concurrent runs, and agents other than
Claude Code and Codex reporting through a protocol of their own. They are separate changes.
