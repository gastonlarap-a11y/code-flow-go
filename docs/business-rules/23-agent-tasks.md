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
    updated_at   TEXT NOT NULL,
    pipeline       TEXT NOT NULL DEFAULT '',   -- TASK-009
    pipeline_state TEXT NOT NULL DEFAULT '',   -- TASK-009, JSON
    group_id       TEXT NOT NULL DEFAULT '',   -- the race or team it is one of
    launch         TEXT NOT NULL DEFAULT ''    -- TASK-033, JSON
);
CREATE INDEX IF NOT EXISTS idx_agent_tasks_workspace ON agent_tasks (workspace_id, created_at);
```

The last four columns, and `agent_task_runs.base` and `.activity`, came after the tables shipped: a database that
already has the tables gains them through the guarded step `agent orchestration columns`
(`backend/storage/migrations.go`). `agent_task_runs.effort` came later still (TASK-034), through
the step `agent effort columns`, and `agent_task_runs.message` in 3.39.0 (TASK-041), through
`agent run message`.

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
- Because a save rewrites the whole row, **the renderer saves over the task as its store holds it
  at that moment**, changing only what the caller owns. The task's dialog (`TaskDialog`) is handed
  a copy when it opens and owns the title, the goal, the project and — while the task is pending —
  how it is started; until 3.37.0 it saved that copy, and so put back the column, the result and
  the console the task had before an agent that finished meanwhile changed them.
- A task is read with its **latest turn** and the **sums** of what all its turns spent
  (`attachRuns`): two queries scoped to the tasks asked for. Until 3.37.0 reading one task read
  every turn of its workspace, prompts and answers included, on each change of a turn's state.

### TASK-003 The five columns
**Implementation**: `frontend/src/lib/agents/tasks.ts` (`columnOf`, `reconcile`, `waitingReason`) ·
`frontend/src/state/agentTasksStore.ts` (`settle`, `watch`)
**Behaviour**:

| Column | A task is here when |
|---|---|
| To do | `pending` |
| In progress | `active`, and its console is `running` — or has started and not reported yet, for the 10 s starting is given (TASK-031) |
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

The opening prompt is the goal (the title when there is none) as it was written — its lines and
lists kept — followed, after a blank line, by one paragraph of four sentences (TASK-038; one
sentence until 3.37.0): read the repository's instructions and the code before writing; do the task
and nothing beside it, then run the project's own checks; call `task_done` with a short summary —
what changed, what was run, what is left — once the task is complete **and its checks were seen to
pass**; call `ask_user` and stop when a decision is needed. Until 3.34.0 it was flattened into one
line, because it was typed into a shell; it now reaches the agent through a file (AGT-034).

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
    effort        TEXT NOT NULL DEFAULT '', -- TASK-034: the effort the engine was handed; '' for its own
    session_id    TEXT NOT NULL DEFAULT '', -- the engine's conversation
    repo_path     TEXT NOT NULL DEFAULT '',
    work_path     TEXT NOT NULL DEFAULT '', -- the worktree, or the project's folder
    branch        TEXT NOT NULL DEFAULT '', -- '' when it ran in the project's folder
    base          TEXT NOT NULL DEFAULT '', -- the commit the worktree was made from
    activity      TEXT NOT NULL DEFAULT '', -- TASK-029, JSON; '' for none
    prompt        TEXT NOT NULL DEFAULT '',
    message       TEXT NOT NULL DEFAULT '', -- TASK-041: what the person said that began the turn; '' when the run began it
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
   **A commit the repository refuses is a failed turn**, not a finished one: the commit runs the
   repository's own hooks and needs its identity, and either may say no. The run is then `failed`
   with `the turn finished, but its changes could not be committed: <git's reason> — they are in
   the worktree, uncommitted…`, its answer and what it spent kept on its row, and the task stays
   `active`. Everything after reads the commit — a review, a team's merge — so until 3.37.0, when
   the refusal was swallowed, a team merged a branch that held none of the part's work and then
   removed, forced, the worktree that did (TASK-015).

The engine's process is ended by its run id, not by the turn's context — the AI layer does not tie
the two (`AI-011`) — so stopping, and the one-hour bound, both go through `stop`.

`AgentTask` gains three read-only fields, ignored by `save_agent_task`: `run` (the latest turn, or
null), `spent_tokens` and `spent_usd` (the sums over its turns that reported usage). The usage is
Claude Code's own (`usage` and `total_cost_usd` of its result event, measured 2026-12-04 on
2.1.336): `billed_tokens` is fresh input + output + cache writes, `cached_tokens` the cache reads,
and `cost_usd` list price — an equivalent, not an invoice, on a subscription. The other engines
report none, and their turns show none — except OpenCode driven over the Agent Client Protocol
(`AI-063`, opt-in), whose turns report tokens and the session's cost, and report them for a turn
that failed or was stopped as well.

**Working alongside others.** When a turn starts while another task has a turn `running` in the
same repository — any checkout of it (`Store.WorkingAlongside`, on `repo_path`) — `ParallelNote` is
appended to what the turn is told: stay in the current directory, leave other worktrees and
branches alone, do not rely on files outside the task, and report what is missing instead of
writing it. Said only when it is true at that moment; a turn that started alone is told nothing,
and a count that cannot be read adds no note. It applies to single turns and to every step of a
pipeline, a race or a team.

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
| `start_agent_task_run` | `request: { task_id, worktree, message, provider, model, effort, pipeline }` (`effort`: TASK-034) | the task as it now stands (`active`, `run.state = queued`); the turn outlives the call |
| `stop_agent_task_run` | `taskId: string` | — ; not an error when nothing runs |
| `list_agent_pipelines` | `workspaceId: string` | `AgentPipeline[]`: the built-in pipelines (TASK-009), then the workspace's own (TASK-017) |
| `list_agent_task_runs` | `taskId: string` | `AgentTaskRun[]`, oldest first; each with `activity` (TASK-029), `null` when unknown |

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

**The hour of TASK-005 is the turn's, counted from the moment it has its slot.** Until 3.37.0 it was
counted from when the turn was queued, so one that waited behind others for most of an hour failed
`stopped after 1h0m0s` without its engine ever having been started. A queued turn has no bound of
its own: it is stopped by the person, or by the pipeline's `max_minutes`.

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

**A console that was removed has taken nothing over** (3.37.1). `console_key` is a name, and the
console it names may be gone: removing a console does not rewrite the task. Until 3.37.1 the board
read the task by the console the agents view held, and its detail and its form by the name alone —
so a task whose plan waited to be approved (TASK-028) showed "Approve the plan" on its card and,
once opened, "Its console was removed" with no box to approve, to answer or to merge in. Now
everything that asks "does a console have this task" asks the same thing, `hasConsole(task,
sessions)`: the name, and a console of that name in the agents view. A task with turns of its own
and no such console is read, answered, approved and merged from its detail; the line about the
removed console is said only where the console was all the task had (TASK-032).

Two rules keep the name from outliving its use, in Go, where every row is written:
- `Store.Save` stores a `pending` task with no `console_key` (the rule of TASK-024, for whoever
  saves it).
- `Runner.begin` clears it when a turn with no console starts: that turn is the task's own.

**Edge cases**:
- A task under review whose turns are continued in a console goes back to "In progress" as soon as
  that console is working (TASK-003): opening the console is going back to work.
- A row written before 3.37.1 that still names a removed console needs no repair: it reads as a
  task with no console, and its next background turn clears the name.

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

### TASK-009 A task done in steps: pipelines
**Implementation**: `backend/agenttasks/pipeline.go` (what a pipeline is) · `pipelinerun.go` (running
one) · `runner.go` (`Start`, `beginPipeline`)
**Behaviour**: `start_agent_task_run` with `pipeline: <id>` runs the task through that pipeline's
steps instead of one turn. Every step is an unattended turn of its own (TASK-005) — its own row in
`agent_task_runs` with `step` set, its own slot (TASK-007), its own conversation — and all of them
work in the task's **one worktree**, always: a pipeline never runs in the project's own folder,
because its work is committed step by step and reviewed against the commit the worktree started from
(`agent_task_runs.base`).

A step has a kind:

| Kind | The turn | Passing |
|---|---|---|
| `plan` | read-only; told to write a plan | always; its answer is handed to the `work` steps after it |
| `work` | writes; what it changed is committed (`feat(agent): <title>`) | when the step has `check` and the project has a verification command (AI-062), that command exiting zero in the worktree; otherwise always |
| `review` | read-only; given the diff since `base` — or, when its `on_fail` is a `plan` step, that plan (TASK-042); held to the verdict schema (TASK-010) | verdict `ok` |
| `context` | writes, **in a context folder** and not in the worktree; commits nothing (TASK-020) | always |

A step that does not pass sends the work to its `on_fail` step — itself when blank — which is told
why: the command and the end of its output, or the reviewer's requirements. That step goes on **in
its own conversation** (the session of its last turn), so it does not read the repository again.
A step may fail `retries` times; one more stops the pipeline.

The first built in (`list_agent_pipelines`; a workspace adds its own, `TASK-017`):

| Id | Steps |
|---|---|
| `plan-implement-review` | `plan` (architect) → `implement` (developer, check, 2 retries) → `review` (reviewer, back to `implement`, 3 retries); 180 minutes |
| `implement-verify-repair` | `implement` (developer, check, 3 retries); 120 minutes |

`plan-implement` came with TASK-028, and four more — `investigate`, `fix-bug`,
`implement-test-review`, `plan-implement-double-review` — with TASK-035, which also lets a `plan`
or a `work` step be told something of its own.

Where it stands is stored on the task — `pipeline` (the id) and `pipeline_state` (JSON), read back
as `progress: { step, step_index, steps, attempt, dispatches, state, note }` with `state` one of
`running`, `done`, `halted`. Both are the runner's: `save_agent_task` never writes them.

- **Done** — the last step passed: the card goes to `review` with the last `work` step's own account
  and, under "Reviewer's notes:", what the reviewer said without requiring. A pipeline with no
  `work` step — one that only reads — has no such account: its result is its last plan. One with
  several `work` steps says each one's account under its step's id (TASK-035).
- **Halted** — the task stays `active`, which the board shows as "Needs you", with `note` saying why.
  It halts when: a turn failed or was stopped (the note is the turn's error, or `stopped`); a step
  ran out of retries; a `work` step's change could not be committed (the note is TASK-005's, with
  git's reason — the step is not repeated: its work is done and in the worktree); a reviewer's
  answer is still not a verdict after being asked for once more (TASK-010), or is `fix` with
  nothing in `must`; the reviewer required **the same fixes twice running** (two agents that will
  not agree); there is no change to review (the note then quotes what the work step answered, up
  to 1 500 characters: whether it decided nothing needed changing is the next question); or a
  bound was hit — 32 turns in one run of the pipeline, its `max_minutes`, its `max_usd`.
- **Resuming** — starting a halted task again with no `pipeline` goes on at the step it halted at,
  in the same worktree, each step in the conversation it already had, with fresh retries. `message`
  is what that step is told; a `work` step with nothing said is told to continue. With the worktree
  gone (merged or discarded) there is nothing to go on from and the pipeline starts over.

A pipeline is validated before anything starts: 1–16 steps, unique ids, known kinds, and work only
ever sent back to a step that exists — from a review, one that writes, or the plan it stands right
after and checks (TASK-042). An unknown id is
`unknown pipeline: <id>`. Starting one turn on a task that was in a pipeline clears both columns.

**Edge cases**:
- An exhausted quota is not a failed step: the pipeline pauses and goes on by itself (`TASK-016`).
- `max_usd` counts what the engines priced; an engine that reports no cost never reaches it.
- A project without a verification command passes every `check`: `implement-verify-repair` is then
  one turn and a commit.
- Stopping (`stop_agent_task_run`) ends the turn that is running and halts the pipeline there.

**Measured** (2026-12-04, macOS, Claude Code 2.1.337, the server build driven in a browser):
`plan-implement-review` on a task asking for one new file ran its three steps in 70 s — 35 s, 16 s,
18 s — each in a conversation of its own, the card reading "Step n of 3: <step>" as it went and
landing in "Review" with the developer's account and `200.7 k tokens · ≈ USD 3.37 API`: three
turns at the floor of one (TASK-008), which is why the bound on turns is 32. The read-only plan
left the worktree untouched, the work was one commit, and the reviewer — held to the schema —
answered a bare `{"verdict":"ok",…}`. It did put a sentence saying the change was fine in `nit`;
the prompt has since told it to leave a list empty rather than fill it with that.
**Not verified** in the running app: a failed check and its repair, a `fix` verdict and the round it
starts, a halt and resuming it, a workspace agent taking a role — tests against a fake engine only
(`pipeline_test.go`). Windows.

### TASK-010 The reviewer's verdict
**Implementation**: `backend/agenttasks/pipeline.go` (`Verdict`, `VerdictSchema`) ·
`pipelinerun.go` (`parseVerdict`, `judge`)
**Behaviour**: a `review` step answers

```json
{ "verdict": "ok" | "fix",
  "must":   [{ "file": "…", "line": 0, "text": "…" }],
  "should": [ … ], "nit": [ … ] }
```

`VerdictSchema` is passed to the engine as the turn's output schema (AI-061), so an engine that can
be held to one is. One that cannot (OpenCode, agy) only knows the shape if it is told, so the
prompt **ends with the shape itself** (`VerdictShape`) and the instruction to answer with that one
object and nothing else — as the lead's does with `PlanShape` (TASK-014) and the judge's with
`JudgeShape` (TASK-013). It may still wrap the object in prose or a fence, and prose has braces of
its own ("the handler returns {id, name}", a snippet of code). So **every outermost `{…}` group of
the answer is tried, the last first, and the first that is JSON of the shape asked for is the
answer** (`answer.go`, `readAnswer`): braces are counted as JSON counts them — one inside a string
is text — and a brace nothing closes is skipped. A verdict, a plan, a ranking and a step's signal
(TASK-022, TASK-023) are all read this way. Until 3.37.0 what was read was the text from the first
`{` to the last `}`, which a single brace in the prose made unreadable.

**An answer that cannot be read is asked for once more.** The reviewer has done its review and
only the answer is missing, so it takes one more turn **in its own conversation**, told `Your last
answer could not be used: it could not be read as a verdict…` and the shape again — not the
change, which the conversation holds. That turn is not one of the step's attempts. A second
unreadable answer halts the pipeline, as does a first from an engine that reported no conversation
to go on in. A lead's plan (TASK-014) and a judge's ranking (TASK-013) are asked for again the same way.

Only `must` sends work back; `should` and `nit` end on the card.
The reviewer is told that a change with nothing to require is `ok` — a valid result, not a failure
to look — and to open the files the change touches before judging.

A review that checks a plan (TASK-042) answers the same object and is read the same way. Its
`should` and `nit` are about a plan, so they are read in the journey beside it and are **not** the
card's tally (TASK-024) nor the result's "Reviewer's notes", which are about the change.

### TASK-011 Roles
**Implementation**: `backend/agenttasks/pipeline.go` (`Roles`) · `backend/app/agenttasks.go`
(`taskWorkplace.Role`)
**Behaviour**: a step names a role, and the role is a few sentences appended to the turn's system
prompt. Eight are built in: `lead`, `architect`, `developer`, `backend`, `frontend`, `qa`,
`reviewer`, `security`. A workspace **overrides** one with an agent of its own (Settings → Agents,
`workspace_agents`): the first enabled agent whose `role` equals the role's id, case ignored, and
whose prompt is not empty replaces the built-in sentences, and its `provider`, `model` and `effort`
(TASK-034), when set, are what that step runs on — which is how the reviewer is made a different
model from the developer, or the same one thinking harder.

Settings → SDD / Harness → Agents offers the role as a list — no role, or one of the eight
(`lib/agents/agentRoles.ts`) — since a role typed freely stood in for nobody unless it happened to
spell an id. A role written before the list existed is kept and shown as free text that matches none.
"Add suggested roster" there gives the workspace an agent for each role it has nobody for (TASK-036).

### TASK-012 A race: one goal, several agents
**Implementation**: `backend/agenttasks/race.go` (`StartRace`) · `groups.go` ·
`frontend/src/components/agents/TaskDialog.tsx`
**Behaviour**: `start_agent_race` gives one task to 2–4 **contenders** at once — each an engine, a
model and an effort (TASK-034), blank for as routed — and each works in a worktree of its own.

A contender is an ordinary task, which is the whole design: it runs, is stopped, is continued in a
console and is reviewed like any other. The task the race was started from becomes the first
contender; a copy of it (same goal, same project) is made for each of the others; every title gains
` · <provider model effort>` (or ` · #n` with none of them) — and contenders that would read the
same, two attempts alike in all three, are numbered in order: ` · claude opus #1`, ` · claude opus #2`;
all carry the same `group_id`, the id of a row in

```sql
CREATE TABLE IF NOT EXISTS agent_task_groups (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    kind         TEXT NOT NULL,              -- 'race' | 'team'
    state        TEXT NOT NULL DEFAULT '',   -- JSON; for a race, its last comparison
    created_at   TEXT NOT NULL
);
```

Each contender is then started as a background turn in a worktree (TASK-005), or through
`pipeline` when one is named (TASK-009), on its own engine. They share the slots of TASK-007.

**Edge cases**:
- Fewer than 2 or more than 4 contenders, an unknown pipeline, a task with no project, or a task
  that has already run, has a console or is in a group: refused before anything is made.
- A contender that cannot be started — its engine cannot write, say — does not stop the others:
  the command answers an error naming it, and that task stays on the board, pending.

### TASK-013 Comparing a race, and keeping one
**Implementation**: `backend/agenttasks/race.go` (`Compare`, `rank`, `Keep`) ·
`frontend/src/components/agents/RaceDialog.tsx`
**Behaviour**: `compare_agent_race` is refused while any contender's turn is live
(`some contenders are still working; stop them or wait`). Otherwise, for every contender whose work
**finished** — its task is under review or done, and its worktree is still there — it:

1. runs the project's verification command (AI-062) in the worktree, when the project has one;
2. measures the change since the worktree's base commit: files, lines added, lines removed;
3. with two or more finished, asks a **judge**: one read-only turn in the project's folder, held to
   `JudgeSchema` — `{ ranking: [{ id, rank, reason }], summary }` — and shown, per attempt, the
   check's result, the size, the contender's own account and its diff (60 000 characters each).
   Attempts are named `A`, `B`, … so a title never stands where an id does. It is told to rank by
   which it would merge: correct and does the task, then the check, then the smaller change. Each
   standing carries that letter as `label`, and the dialog shows it: the judge's reasons name the
   other attempts by theirs.

The answer — `standings[]` (one per contender, finished or not), `winner`, `summary`, `judge_note`,
`compared_at` — is stored as the group's state and read back by `get_agent_race` (null before the
first comparison). With one finished contender it is ranked first without a judge; with none,
`judge_note` is `no contender finished`. A judge that cannot be asked, or whose answer is not a
ranking, leaves the facts unranked and `judge_note` saying why: the comparison is still an answer.
The judge's prompt ends with the shape (`JudgeShape`), for an engine that cannot be held to the
schema, and a ranking that cannot be read is asked for once more in the judge's own conversation
(TASK-010) before the facts are left unranked.

`keep_agent_race_contender` ends the race in favour of one task: every other contender's worktree
is removed with its branch (forced — GIT-052), its task deleted, and the group forgotten. The one
kept leaves the group and **stays as it is**: under review, in its worktree, to be merged or handed
over as a draft pull request like any agent's work (AGT-023, AGT-026). It is not merged for the
person — a merge into their checkout is theirs to start, and can conflict. It is refused while a
contender is working, and a worktree that cannot be removed stops it there, with what was already
discarded gone. The one exception to "stays as it is", since 3.36.0: a contender whose pipeline
ends by updating context folders goes on to do that, and then comes back to Review (TASK-020).

The dialog compares only when asked: it runs a check per contender and spends a turn.

**Measured** (2026-12-04, macOS, Claude, the app in server mode): two contenders on one small
task, each done in about 20 s in its own worktree (≈ USD 1.0 each); comparing took one judge turn
of about 15 s and ranked both with a reason; keeping the first removed the other's worktree, branch
and card and left the kept one under review, out of any group. That run is what added `label` —
the reasons spoke of "A" and "B" and the dialog showed neither — and the single-line rule for the
summary. Not measured: a project with a check, a contender that fails, three or four contenders,
engines other than Claude.

### TASK-014 A team: a lead's plan
**Implementation**: `backend/agenttasks/team.go` (`StartTeam`, `plan`, `Plan.validate`) ·
`frontend/src/components/agents/TaskDialog.tsx`
**Behaviour**: `start_agent_team` makes a task a **team's card**. A group of kind `team` is made
(TASK-012's table) and the task joins it; then a **lead** — one read-only turn in the project's
folder, in the `lead` role (TASK-011), recorded as a run of the task with `step = lead` — is asked
to break the task into parts and is held to `PlanSchema`:

```json
{ "summary": "…",
  "items": [{ "id": "a", "role": "backend", "title": "…", "goal": "…", "depends_on": [] }] }
```

The lead's prompt ends with that shape (`PlanShape`) and the instruction to answer with the one
object and nothing else: an engine that cannot be held to a schema answers in prose otherwise —
OpenCode 1.19.6 answered a Markdown plan, and the team halted, until 3.27.1 said it.

The plan is **validated before a turn is spent on any part**: 1–8 parts; every part with an id, a
title and a goal; no id twice; no dependency on a part that is not there, or on itself; no circle.
A role that is not one of the built-in ones becomes `developer`. A plan that fails any of this, or
an answer that is not a plan, is **asked for once more**: the lead takes a second turn in the same
conversation — it has read the repository already — told why the first was refused (`…depends on
"z", which is not a part`) and the shape again. A second refusal, a first from an engine that
reported no conversation, or a lead's turn that failed, **halts** the team with the reason.

With a valid plan a branch `agent/team-<title>-<time>` is made where the project stands, with no
worktree: the **integration branch**. The team's state — `{ group_id, task_id, repo, branch,
pipeline, items[], state, note, summary }`, `state` one of `planning`, `running`, `done`, `halted`
— is the group's state, read by `get_agent_team`.

The card carries `pipeline = "team"` and a `progress` in a pipeline's terms: `step` is `plan` or
`parts`, `step_index` of `steps` are the parts merged. So it is "In progress" while the team works,
though no turn of its own runs, and "Needs you" once halted. It is stopped like a turn —
`stop_agent_task_run` on the card ends the lead or every part that is running — and deleting it
does the same. `start_agent_task_run` on it is refused (`this task is a team: continue it as one`).

**Edge cases**:
- A task that has run, or has a console: refused (`a team starts from a task that has not run yet`),
  as is one with no project, and a team that finished.
- `start_agent_team` on a **halted** team goes on with it: every part that is not merged is tried
  again by a task of its own — the one that failed stays on the board — and the lead is not asked
  again, unless the team halted before it had a plan.

### TASK-015 A team's parts: the graph and the integration branch
**Implementation**: `backend/agenttasks/team.go` (`schedule`, `launch`, `runPart`, `land`) ·
`backend/git/worktree.go` (`ForkAgentBranch`) · `frontend/src/components/agents/TeamDialog.tsx`
**Behaviour**: the plan is worked on as a graph. Every part whose dependencies are **merged** is
started, at once — bounded only by TASK-007's slots — and each is an ordinary task in the team's
group, titled `<task> · <part>`, running in a worktree **made from the integration branch** on a
turn of its own, or through `pipeline` when the team was started with one, in the part's role.
Its goal is the part's, followed by the larger task and the titles of the other parts, which it is
told not to do. A task holds 8 000 bytes: when the three do not fit, **what is shortened is the
larger task** (ending in `…`), never the part's own goal nor the others' titles — until 3.37.0 the
text was cut at its end, which is where those titles are.

When a part's work reaches review it is **merged into the integration branch** by the merge that
touches no checkout (GIT-053) — one part at a time, in the order they finish. Merged, its task
is `done` and its worktree and branch are removed: they hold nothing the integration branch does
not. **A worktree found to hold uncommitted files is kept** — what the project's check wrote, or
anything a commit did not take — as is one whose state cannot be read: removing it is forced, and
it stays listed with the project's worktrees for the person to look at. A part whose change could
not be committed never gets this far: its turn failed (TASK-005) and so did the part.
A part whose dependencies are now all in starts from the branch as it then stands.

| A part's state | Meaning |
|---|---|
| `waiting` | not started: a dependency is not merged yet, or never will be |
| `running` | its task is being worked on |
| `merged` | in the integration branch |
| `failed` | its turn or pipeline did not end in review, or the merge itself failed; `note` says why |
| `conflict` | it finished, conflicts with what is already merged, and its one automatic try at settling it did not work (`TASK-019`); `note` lists the paths and says why |

A part that fails or conflicts is left where it is — task, worktree and branch — and what depends
on it never starts; the rest of the graph goes on. When nothing is running and nothing more can
start the team ends: **done**, with every part merged — the card goes to `review` with the lead's
summary and `n parts merged into <branch>` — or **halted**, with how many are in and the first
reason. The integration branch is the team's work: nothing is merged into the person's branch for
them; they merge it or open it as a pull request. Between every part being merged and **done**,
a pipeline's closing runs once (TASK-020, since 3.36.0); the card's result then lists its folders.

**Edge cases**:
- Two parts that do not depend on each other and edit the same file: the second to finish
  conflicts. The lead is told to plan against it; when it happens all the same, the part's own
  agent gets one try at settling it (`TASK-019`).
- Deleting a task deletes any group left with no task in it — a team's or a race's (measured:
  deleting a finished team's cards used to leave its group row behind).
- Closing CodeFlow mid-way leaves the card halted, not running (`AbandonRuns` halts every progress
  left `running`, a pipeline's included): going on with it tries the unfinished parts again.

**Measured** (2026-12-04, macOS, Claude, the app in server mode): a task asking for two independent
files. The lead answered a two-part plan in 10 s (≈ USD 0.21); both parts started in the same
second, each finished in under 15 s (≈ USD 1.0 each) and was merged; 23 s in all. The integration
branch held both files and one merge commit, the parts' worktrees and branches were gone, and the
project's own checkout was untouched. Not measured: a failed part, a conflict, going on with a
halted team, a team whose parts run through a pipeline — those are tests against a fake engine and
a fake workplace (`team_test.go`).

### TASK-016 A pipeline out of quota waits for it
**Implementation**: `backend/agenttasks/pause.go` (`Runner.pause`, `quotaWait`, `Runner.ResumePaused`, `Policy`) ·
`backend/agenttasks/pipelinerun.go` · `backend/agenttasks/store.go` (`Paused`) · `backend/ai/agentturn.go`
(`Router.PipelinesAutoResume`) · `backend/app/registry.go` · `frontend/src/lib/agents/tasks.ts`
(`isPaused`, `resumeTime`) · `frontend/src/components/settings/PipelineAutoResumeSetting.tsx`
**Behaviour**: a step whose turn failed because the engine ran out of quota (`ai.QuotaSignal` on the
turn's error, `AI-056`) did not fail at its work: it would pass an hour later. So the pipeline does
not halt. Its progress becomes `paused` with `resume_at`, nothing runs, and when the time comes the
**same step** is given the same prompt in the conversation the failed turn left — a new turn row.

How long it waits, in order:

| The engine's message | Wait |
|---|---|
| Names a delay (`try again in 45 minutes`, `retry in 2h 30m`, `in 90 seconds`) | That, plus one minute |
| Names a time of day (`resets 6pm`, `resets at 15:15`) | Until the next time the person's clock reads it, plus one minute |
| Either of the above, further than 6 hours away | As if it named nothing: a weekly limit is the person's to decide on |
| Names nothing this can read | 30 minutes the first time, 60 the second, 120 the third |

A bare number (`resets 5 hour window`) is not a time of day: it needs its minutes or its am/pm.

Bounds: at most **three** pauses per run of the pipeline; a fourth exhausted quota halts it with
`the engine was still out of quota after 3 waits`. The time waited does not count against
`max_minutes`. `stop_agent_task_run` during the wait ends it and halts the pipeline (`stopped`); a
paused task is still claimed, so starting it again answers `this task is already running`.

Switched off by the app setting `agent_pipeline_auto_resume` = `off` (anything else is on): the
pipeline then halts as before, with a note that says when the quota should be back.

`Progress` gains `resume_at` (RFC 3339, `null` in every state but `paused`) and the state `paused`.

**Across a restart**: `AbandonRuns` leaves a `paused` progress as it is — no turn of it was live. At
start-up `ResumePaused` takes each one up: it waits until its `resume_at` and starts the task, which
resumes the pipeline at its step. A paused task that is a team's part is halted instead — its team
was halted with it, and going on with the team tries the part again — and so is every paused task
when waiting is switched off.
**Edge cases**: only pipelines wait; a single turn out of quota fails as before, with the engine's
message. Whether a message means quota is the engine layer's phrase list, with `BUG-AI-b`'s known
false positive: a turn that failed for another reason while its error mentions one of the phrases
would be waited on — bounded by the three pauses.
**Frontend dependency**: a paused card stays in "In progress" and reads "Paused until HH:MM"; Stop
is what the person can do. Settings → Agent consoles carries the switch.
**Not verified** against a real exhausted quota: tests against a fake engine and a held clock
(`pause_test.go`).

### TASK-017 A workspace's own pipelines

The built-in ones (seven since TASK-035) are where one starts. A workspace keeps up to **32** of
its own beside them, in `agent_pipelines`:

| Column | Type | Notes |
|---|---|---|
| `id` | TEXT PK | a UUID, minted on creation |
| `workspace_id` | TEXT NOT NULL | → `workspaces(id)` ON DELETE CASCADE |
| `name` | TEXT NOT NULL | trimmed, at most 80 bytes |
| `definition` | TEXT NOT NULL | the pipeline whole, as the JSON the renderer reads |
| `created_at`, `updated_at` | TEXT NOT NULL | |

Index `idx_agent_pipelines_workspace (workspace_id, created_at)`. The built-in pipelines are code,
never rows; `AgentPipeline.builtin` tells the two apart.

| Command | Parameters | Result |
|---|---|---|
| `list_agent_pipelines` | `workspaceId: string` | `AgentPipeline[]`: the built-in ones, then the workspace's, oldest first |
| `save_agent_pipeline` | `workspaceId: string`, `pipeline: AgentPipeline` | the pipeline as stored; `id: ""` creates, any other replaces |
| `delete_agent_pipeline` | `workspaceId: string`, `id: string` | — ; not an error when it is already gone |

**Nothing that could not run is stored.** Saving applies the rule a run applies
(`Pipeline.validate`): 1–16 steps; each with an id used once and a kind of `plan`, `work`,
`review` or `context` (TASK-020, with its own rules); `retries` 0–8; `max_minutes` 0–1440 and `max_usd` ≥ 0 (0 is no bound); `on_fail` naming a
step that exists and writes — or, from a `review`, the plan it stands right after (TASK-042). The refusal names the pipeline as the person named it and is shown as
it is. A built-in pipeline is refused by both commands (`ErrBuiltinPipeline`): it is duplicated, and
the copy edited. Replacing an id the workspace does not have is `ErrUnknownPipeline`.

A pipeline is resolved **per workspace** wherever one is named — a turn, a race, a team
(`Store.Pipeline`): another workspace's id is unknown. Deleting a pipeline leaves the tasks run
through it as they are; going on with one that had halted answers `ErrUnknownPipeline` rather than
starting over through something else. A stored definition that no longer reads is left out of the
list and can still be deleted by id.

**Frontend dependency**: the board's **Pipelines** button opens `PipelinesDialog` — the list, with
Duplicate on every row and Edit/Delete on the workspace's own, and one draft at a time: name, the
steps in order (name, kind, role, where the work goes back to, retries, whether the project's
verification runs, and for a `plan` or a `work` step what it is told of its own — TASK-035), the
two bounds. `lib/agents/pipelines.ts` holds the draft's changes (renaming a
step follows it where others send work back to it); whether the draft can run is the backend's to
say. The role picker lists the eight built-in roles (`TASK-011`); a workspace agent's role already
on a step is kept, but cannot be picked there yet.

### TASK-018 A lead's plan read before it is carried out

`start_agent_team`'s request carries `review_plan`. With it, a team whose lead has answered with a
valid plan does **not** start its parts: it becomes `planned`, the integration branch already made,
and its card reads `progress: { step: "plan", state: "planned" }` — active, nothing running, so it
sits in **Needs you** ("The team's plan waits for your review"). `review_plan` is stored on the team
and read when it is first started, and when one that halted before it had a plan plans again.

| Command | Parameters | Result |
|---|---|---|
| `save_agent_team_plan` | `groupId: string`, `plan: { items: { id, role, title, goal, depends_on }[], summary }` | the `AgentTeam`, its parts replaced and all `waiting` |

- Only a `planned` team's plan is changed (`ErrPlanNotOpen` otherwise; `ErrGroupNotFound` for a
  group that is not a team). Nothing has run, so nothing is lost.
- The plan is held to what the lead's own answer is held to (`Plan.validate`, TASK-014): 1–8 parts,
  ids used once, a title and a goal each, dependencies on parts that exist, no circle. Ids, titles
  and goals are trimmed; a title holds 200 bytes and a goal 8000, as a task's do; a role nobody has
  becomes `developer`. A refused plan changes nothing.
- `start_agent_team` on a `planned` team carries the plan out, exactly as a team that was not held
  goes on after its lead. The lead is not asked again.
- A `planned` team survives the app closing: it is at rest, not mid-way.

**Frontend dependency**: the task dialog's "Review the plan before running it" under *Team with a
lead*; `TeamDialog` shows `TeamPlanEditor` for a `planned` team — the approach, and each part's
title, role, goal and what it waits on (only the parts that would not make a circle are offered),
remove, add (up to 8) — with **Save plan** and **Run plan**. Run writes the plan back first when it
changed, and shows the backend's reason when it is refused. A part's id is not editable: others
name it.

### TASK-019 A part that conflicts gets one automatic try

A finished part whose branch does not merge into the integration branch is not given up at once.
**Once per part, never twice** (`Runner.reconcile`, from `land`):

1. The integration branch is merged **into the part's own worktree** (`Workplace.MergeInto` →
   `git.MergeIntoWorktree`): what did not conflict is there, what did is left in the files with
   git's markers, and the merge is unfinished.
2. The agent that wrote the part is given **one turn** in that checkout, in its own conversation
   (the session, provider and model of the part's last turn) and under the part's role: the list of
   conflicted files, and the instruction to keep **both** intentions, leave no marker, edit only
   what the conflicts need, and run no git command that changes history. It is a run row of its
   own, `step: "conflict"`, so its tokens and cost count with the part's; the part's card is
   `active` while it runs and back in `review` after.
3. The files that conflicted are read for a marker left behind (`<<<<<<< ` or `>>>>>>> ` at the
   start of a line — `git.ConflictMarkersIn`; a line of `=======` alone is not one).
4. The project's verification command (`AI-062`), when it has one, is run on the result.
5. The worktree is committed (`merge: bring the team's work into <title>`), which concludes the
   merge with both parents, and the part is merged into the integration branch again.

The part is `merged` when all of it holds. Anything else — the turn failed or was stopped, a marker
was left, verification failed, the commit failed, it conflicts again — makes it `conflict`, as
before, the note saying which: `conflicts with what is already merged: <paths> — settling it
automatically did not work: <why>`. In every case but "conflicts again" the unfinished merge is
undone (`Workplace.Abandon` → `git reset --hard HEAD`): the checkout is back at the part's own last
commit, which is the part's work, untouched. After "conflicts again" the checkout holds the merge
commit the agent's settlement produced, on the part's branch.

**Edge cases**:
- While a part is being settled no other part lands: the scheduler does one thing at a time, so
  the integration branch the settlement was made against is the one it is merged into.
- Going on with a halted team tries a `conflict` part again with a task of its own (`TASK-014`),
  from the integration branch as it now is — the usual way out of a conflict that was not settled.
- No verification command means step 4 is skipped, as for a pipeline's step.

**Measured live** (2026-12-05, OpenCode 1.19.6 over ACP, a free model, a throwaway repository):
two parts changed the same function — one added an overflow check, the other a log line and an
import. The integration branch merged into the part's checkout left one conflicted file; the turn
with the prompt above took 41 s, kept both changes, left no marker and ran no git command; the
commit concluded the merge and the part then got in as a fast-forward. **Not measured**: the whole
of `reconcile` driven by a real team (`teamconflict_test.go` drives it with a fake engine and
workplace, `backend/git/worktree_conflict_test.go` the git half on real repositories), a conflict
across several files, and Windows.

### TASK-020 A step that updates a context folder
**Implementation**: `backend/agenttasks/pipeline.go` (`StepContext`, `FolderUpdate`, `validate`) ·
`backend/agenttasks/pipelinerun.go` (`ContextStepSystemPrompt`, `stepPrompt`, `judge`) ·
`backend/app/agenttasks.go` (`ContextFolder`) · `backend/git/uncommitted.go` ·
`frontend/src/components/agents/PipelinesDialog.tsx` · `frontend/src/components/agents/FolderUpdates.tsx`
**Behaviour**: written here, not ported. Work in a repository often owes something to a folder
outside it — a decision to record, a changelog, a shared document. A pipeline's step of kind
`context` does that after the work: the person picks one of the workspace's context folders
(`09-workspace-scoped.md` WS-012) and writes what is to be done there. CodeFlow knows nothing about
the folder's format; the request and the folder's own instructions say it.

A step gains two fields, blank on every other kind: `folder` (the context folder's path) and
`prompt`. `Progress` gains `updated: { step, folder, files: { path, added, removed }[], summary }[]`,
never null.

**What a pipeline may hold** (`validate`, on saving): a context step needs an absolute `folder` and
a `prompt`; it has no `check`, no `retries` and no `on_fail` — it has no verdict to fail at — and no
other step may send work back to it.

**In a race or a team** (since 3.36.0; `closing.go`). The context steps a pipeline **ends with**
are its *closing*, and a group runs it **once** — before, a pipeline with any context step was
refused for a group outright.

- A pipeline with a context step anywhere before its closing, or made of nothing else, is still
  refused (`a pipeline that updates a context folder before its last steps runs one task at a
  time…`, `groupable`): each of the group's tasks would write to the same folder at once. The
  dialog disables that combination and says why (TASK-033).
- **Every task of a group stops before the closing** (`job.holdClosing`, true for a task with a
  `group_id`): a contender or a part goes to Review with its progress `done` at the step before,
  `step_index` short of `steps`, and never looks at the folder.
- **A race**: `keep_agent_race_contender` discards the others as before and, when the one kept
  finished everything before the closing and its worktree is still there, goes on with its
  pipeline at the first closing step — the same way a halted pipeline is resumed, so the step is
  told the work's own account and reads the contender's own checkout. It comes back to Review
  with the folders listed. A contender kept before it finished owes nothing here: it stands alone
  from then on, and resuming it runs the pipeline to its end, closing included.
- **A team**: once every part is merged, each closing step runs as a turn of the lead's task, in
  its folder, reading a worktree of the integration branch made for it (`closing-…`) and
  discarded afterwards. It is told the team's task, the lead's summary, the parts' titles and
  what the branch holds that the commit the first part started from does not. `Team` gains
  `closing_steps` and `closing` (the updates, never null); the lead's card carries them in
  `progress.updated`, counts them in `steps`, and stands on the step `closing` meanwhile.
- **What stops it**: the folder not being clean, or the workspace's to update, or the turn
  failing. The kept contender then waits on the person — active, halted at the closing step,
  with the reason — and starting it again retries that step. The team halts (`all N parts are in
  <branch>; the closing did not finish: …`), and going on with it runs only the closing steps
  that have not run: no part is worked on again.
- Not carried over to the kept contender's result: what its reviewer noted without requiring,
  which the first Review showed.

**Before its turn**, each time, the step halts the pipeline with the reason unless the folder is:
an enabled context folder of the task's workspace; one agents may change; a git repository; and
**clean**. The last is what makes "what the step changed" mean something: with nothing uncommitted
before, everything uncommitted after is the step's. Halted this way, no turn is spent, and resuming
the task goes on at this step.

**The turn** runs with the folder as its working directory, so the folder's own `AGENTS.md`,
`CLAUDE.md` and settings are the ones in force. It is given the step's `prompt`, the task's goal,
the last work step's own account, the task's diff since `base` (when there is one) and the path of
the task's worktree, which it is handed read-only (AGT-028: `--add-dir` and, for Claude, an edit
deny). It is told to change only that folder, to follow the folder's instructions, and **not to
commit, push or publish**. It is not handed the workspace's other context folders. Its row in
`agent_task_runs` is one of the task's, with the task's own `work_path` — the folder is the step's,
not the run's — so resuming, comparing and merging the worktree are as before.

**After it**, nothing is committed — by the step or by CodeFlow, whose commit is for work steps in
the task's worktree alone. The uncommitted files of the folder are listed (`git diff --numstat`
against `HEAD` and the untracked, unignored files, scoped to the folder) and kept in `updated`.
The step always passes; a step that changed nothing says so.

**For the person**: the card's result ends with one block per folder (`Context folder <path> — N
file(s) changed, NOT committed:` and each file with `+added −removed`), and the card lists each
folder with its files and a button that opens a console **in that folder** (AGT-029) asked to show
the changes and commit nothing. What becomes of them is the person's decision, there.
**Edge cases**:
- Resumed with a message, the step is told it after its request (`The person adds:`).
- A folder inside a larger repository answers for itself alone.
- A folder with no commit yet is a repository: everything in it is listed as added.
- Codex reads the task's worktree without a grant and is only told not to change it (SEC-017).
- A step that the engine's quota interrupts waits and goes on like any other (TASK-016).
- A pipeline saved with a folder that is later removed or made read-only still loads; it halts at
  that step with the reason.
**Not measured**: a real engine's turn in a real folder (the runner is driven with a fake engine
and workplace in `contextstep_test.go`; the folder checks and the listing run on real git
repositories in `backend/app` and `backend/git`). Windows.

### TASK-021 A turn is told the workspace's instructions
**Implementation**: `backend/agenttasks/runner.go` (`Runner.turn`, `WorkspaceInstructionsHeading`,
`Workplace.Instructions`) · `backend/app/agenttasks.go` (`taskWorkplace.Instructions`)
**Behaviour**: what the person wrote for every agent of a workspace (`agent_instructions`, AGT-019)
reached only its consoles. Every unattended turn of a task whose project belongs to that workspace
is now told it too: the text, trimmed, is appended to the turn's system prompt under the line
`INSTRUCTIONS OF THIS WORKSPACE (written by the person, for every agent working in it):`, after the
role and the note about other agents and before the note about context folders (AGT-028).

It is every turn — a plan, a review, a context step (TASK-020), a lead's — because that text is
where a rule such as "ask before touching a shared environment" lives, and such a rule holds
whichever folder the turn works in.
**Edge cases**:
- A workspace with no instructions, a repository that is no project, or a store that cannot be read
  adds nothing and the turn runs: a turn is never held up for them.
- The text is read as each turn starts, so an edit reaches the next turn of a pipeline already running.
- Skills of the workspace are still a console's alone. Its MCP servers, and the code map, reach a
  turn since TASK-037.

### TASK-022 A step that may ask the person
**Implementation**: `backend/agenttasks/signals.go` (`parseSignal`, `signalsNote`, `asked`,
`AskShape`) · `backend/agenttasks/pipelinerun.go` (`job.heed`, `beginStep`, `stepPrompt`) ·
`backend/agenttasks/runner.go` (`beginPipeline`)
**Behaviour**: every unattended turn is told that nobody can answer and that it must decide. A
`plan` or `work` step saved with `ask: true` is told otherwise, in the last paragraph of its prompt:
when it cannot do the step properly without a decision that is the person's, it answers with one
JSON object and nothing else —
`{"signal":"ask","questions":[{"question","options":[],"recommended"}]}` — instead of its work.

Such an answer is **not the step's work**: nothing is judged, recorded, committed or handed on. The
pipeline halts at that step (the board's **Needs you**) with a note that lists each question, its
options and the recommended one. The person answers by resuming the task with a message
(`start_agent_task` with `message`), which goes to **the same step in the same conversation**. A plan
step resumed with a message is asked for the complete plan again, since it replaces the earlier one.

A step may ask **3 times** in one run (`maxAsks`). The count is kept in `progress.asks` so it
survives the halt each question is; past it the step is no longer offered the question, and one that
asks anyway halts with `asked again after its 3 rounds of questions`.
**Edge cases**:
- `ask` is off unless the pipeline says so; the built-in pipelines never ask. A signal from a step
  that was not offered it is that step's ordinary answer. **One exception since 3.38.0**: a `plan`
  step of a run started with `approve_plan` is offered the question whatever its pipeline says
  (`job.mayAsk`) — somebody is there to read the plan, so somebody is there to answer (TASK-041).
- Since 3.38.0 the questions are kept as they were asked, beside the note: `progress.questions`,
  each `{question, options, recommended}`, empty in every state but a halt for an answer and never
  `null` (TASK-041). The note is unchanged.
- The answer's object is read as a verdict's is (TASK-010), so a fence, a word before it or a
  brace in the prose does not hide it. Questions with no text are dropped; with none left it is
  no signal.
- `review` and `context` steps cannot ask: saving such a pipeline is refused.
- Nothing was written by a step that asked, as far as CodeFlow knows; what a work step left in the
  checkout before asking stays there for its next turn.
**Frontend dependency**: `PipelinesDialog` — "May stop to ask me" on a plan or work step;
`TaskDialog` shows the halted pipeline's whole note above the box the answer is written in. Since
3.38.0 the detail offers each question with its choices instead (`TaskQuestions`, TASK-041).

### TASK-023 A step that may object to an earlier one
**Implementation**: `backend/agenttasks/signals.go` (`Objection`, `objectionFor`, `ObjectShape`) ·
`backend/agenttasks/pipelinerun.go` (`job.heed`, `job.settled`, `job.objected`, `finish`)
**Behaviour**: a `plan` or `work` step saved with `object_to: "<an earlier plan or work step>"` may
answer `{"signal":"object","claim","evidence"}` instead of its work, when what that step answered
cannot be done as written **and it can show it** — a file and line, a command's output, an error.

- **With evidence**: the objected step runs again, in its own conversation, told the claim and the
  evidence, and asked to check it and either correct its answer or keep it and say why. The steps
  after it run again in order; the objector starts **a new conversation**, from what now stands, and
  is told that an earlier turn of it objected and was answered.
- **Without evidence** it does not count: the same step is told so and it costs one of its attempts
  (`retries`); the step objected to is not troubled.
- **Two rounds** between the same two steps in one run (`maxObjectionRounds`). A third objection
  halts the pipeline for the person, with every objection, its evidence and its answer in the note.

A pipeline that finishes says, in the card's result, each objection raised and what was answered
(`Objections between steps:`). The whole run stays within the 32 turns of `maxDispatches`.
**Edge cases**:
- An objection commits nothing. What the objector had changed before objecting stays uncommitted in
  the checkout and its next turn finds it there.
- The count of rounds is the run's: a pipeline resumed by the person starts it again, the person
  having settled what stood.
- Objecting to a later step, to itself, or to a step that reviews or updates a folder is refused
  when the pipeline is saved; so is a `review` or `context` step that objects. A review's way of
  sending work back is its verdict (TASK-010).
- Renaming, removing or moving a step in the editor follows or clears the `object_to` that named it.
**Frontend dependency**: `PipelinesDialog` — "May object to", listing the earlier steps that plan or
write; `lib/agents/pipelines.ts` (`objectTargets`, `maySignal`).
**Not measured**: a real engine choosing to ask or to object (the runner is driven with a fake
engine in `signals_test.go`); how often a model signals when it should not.

### TASK-024 A task read whole, and what its card asks for

A card whose task has a background turn opens, by its title, **the task's detail**
(`TaskDetailDialog`). None of it needs a console.

- **Journey**: every turn, oldest first (`list_agent_task_runs`) — its step, how it ended, engine
  and model, tokens, its error and its whole answer. An answer that is a reviewer's verdict
  (`{"verdict","must","should","nit"}`) is shown as that: approved or not, then its remarks by
  weight with their `file:line`. Anything else is shown as it came. Since 3.41.0 a turn is one
  line until it is opened (TASK-045).
- **Changes**: what the task's worktree holds that the commit it was made from does not, uncommitted
  edits to tracked files included (`worktree_changes_since`, the base being the turn's own `base`),
  with the project's check of it (`check_agent_work`, AGT-023, whose `target` may be that commit).
  A task that worked in the project's folder has no worktree and says so. Since 3.41.0 the files
  are a tree — folders and their files on the left, the chosen file's diff on the right
  (`ChangedFilesBrowser`, `22-agent-terminals.md` AGT-037) — instead of every file's diff one
  under another.
- **Answering**: the box that sends the agent back to work (TASK-005) is in the detail; each remark
  of a verdict has "Ask for this change", which adds it to the box as `- file:line — text`, once.

**The card.** A pipeline's progress carries `review` — the last review step's verdict by its
counts (`verdict`, `must`, `should`, `nit`), `null` until one answered — and the card says it:
"Reviewer: approved", "approved · suggestions: N", "required changes: N".

The card has **one named button** for what it asks of the person (`cardAction`), and everything
else under "More actions":

| The card | Button | Opens |
|---|---|---|
| Under review | Review changes | the detail, on Changes |
| Needs you, with a console | Go to the console | the console |
| Needs you, a step asked (TASK-022) | Answer | the detail |
| Needs you, a plan waits (TASK-028) | Approve the plan | the detail |
| Needs you, its step was refused something (TASK-044) | Decide | the detail |
| Needs you, anything else that ran | See why | the detail |
| Needs you, with neither a console nor a turn | Start again | the task's dialog, the task back in Pending |

**What it waits for** (3.38.0, `waitsFor`). A pipeline halted to ask is not one that is stuck, and
its card says which, in the person's language: "The plan is ready: read it and decide", "It has
questions for you (N)" or, since 3.40.0, "It was refused something: decide (N)" (TASK-044). The
step's note — English, written for the step — is then left to the
detail; a pipeline halted for any other reason still shows "The pipeline stopped and waits for
your decision" with its note under it.

**Start again** (3.34.2). A task started in a console keeps nothing of its own: remove the console
and the task is active with no console to go to and no turn to read. Its card had no button, and
nothing under More started it — only a pending task can be started, and only a card under Review
or Done could be reopened. The button saves the task as pending **without its console** and opens
its dialog, where it is started in a console or in the background.

**A pending task names no console.** Whatever sends a task back to Pending — Start again, or
Reopen on a card whose console is gone — clears `console_key`. Reopen kept it before, so a task
started again still named a console that had been removed. Since 3.37.1 the store holds to it as
well (`Store.Save`), for a row saved by anything else (TASK-008).

**Column.** An active task whose last background turn ended well and whose console is not
running and not asking sits in **Review**, not in Needs you: a console opened on finished work and
left idle is not a question. A halted pipeline, a failed turn or a console that asks still need the
person.
**Edge cases**:
- A worktree that is no longer there — merged and removed (AGT-032), or discarded — is said in
  Changes, with git's reason under it, and nothing is offered on it; Journey is unaffected.
- A team's card has no button of its own: its plan is its dialog (TASK-014).
- The file count is the detail's, not the card's: counting it for every card would diff every
  worktree on each load.
**Frontend dependency**: `TaskDetailDialog`, `TaskBoard`; `lib/agents/taskDetail.ts`
(`parseVerdict`, `withRequest`, `reviewLine`, `cardAction`, `worktreeOf`); `columnOf`.

### TASK-025 Handing the work over as one commit

Every turn that changes a worktree commits it (`feat(agent): <title>`): a pipeline's steps are
judged against those commits and a step gone back to starts from them. They are checkpoints. Before
the work leaves the worktree the person can replace them by **one commit**:
`deliver_agent_task {taskId, message, paths}`.

- The branch is moved back to the commit the worktree was made from, keeping every file as it is;
  only `paths` are staged and committed, under `message`. Untracked files among them are taken.
- What is not among `paths` stays in the worktree, **uncommitted**.
- The author and the hooks are git's own for that worktree, as for any commit made there. No
  prefix is imposed on the message; "Generate with AI" is `generate_commit_message` over the chosen
  files' diff.
- When the commit cannot be made — a hook refuses, nothing of what was chosen is a change — the
  branch is put back on the commit it stood on, the files untouched, and git's reason is the error.

**Refused**: no message; no path; a task with no worktree of its own (`this task has no worktree of
its own to hand over`); a task being worked on (`this task is already running`).
**Edge cases**:
- Handing over twice is fine: the second replaces the first, and takes what was left uncommitted
  if it is now ticked.
- A turn sent afterwards commits on top, as a checkpoint; hand over again when it is done.
- A team's and a race's cards keep their own way of taking work (TASK-013, TASK-015).
**Frontend dependency**: `TaskDetailDialog` (Changes); `deliverablePaths`.
**Not measured**: a repository whose hooks rewrite the index during the commit.

### TASK-026 The agent of a single turn, and a pipeline's cast

`start_agent_task_run` takes `agent`: the id of one of the workspace's agents. A **single turn**
then works as it — its prompt after the built-in one, its engine and model unless the request names
others. An agent that is gone, switched off or of another workspace leaves the turn as routed. A
pipeline does not read it: its steps choose by role (TASK-011).

Choosing a pipeline in the dialog shows **its cast**: each step that has a role with the agent that
would do it — the first enabled one of that role with a prompt, as the runner chooses — or, in the
warning colour, that no agent has the role and the built-in one does it.
**Frontend dependency**: `TaskDialog`; `castOf`.
A task started **in a console** takes an agent too, when its tool is one that is handed the
workspace's context: the console is told the agent's prompt (`22-agent-terminals.md` AGT-031). The
tool and its model stay the preset's.

### TASK-027 Taking a task's work from its detail

The detail's Changes tab takes the task's work into a local branch of the person's — the
checked-out one by default — so work done in the background needs no console to be taken. Offered
when the task has no console (with one, it is the console's dialog, AGT-017), is not being worked
on and is not done.

Since 3.41.0 the main button is **Bring in** (`worktree_land`, GIT-057): the work — its commits and
whatever the worktree holds uncommitted — arrives in the target branch's checkout **as uncommitted
changes**, the worktree and its `agent/` branch are removed, and the task becomes **done**. What
the work is recorded as, and when, is the person's (`22-agent-terminals.md` AGT-037 has the rule
whole: the confirmation, conflicts, a target checked out nowhere). **Merge with a commit**
(`worktree_merge`, GIT-053) stays beside it as the secondary button, and is the only one offered
for a target that is checked out nowhere — there is no folder to leave changes in, and the panel
says so. What follows is that merge's:

- A branch with more than one commit of its own says so, pointing at the hand-over above it
  (TASK-025): merging does not squash. Said only where the merge is what is offered — bringing in
  leaves no commits to count.
- Conflicts merge nothing into a branch that is not checked out, and leave the checked-out one
  mid-merge for the Changes view; either way the task stays where it is and the dialog says which.
- A merge that settles marks the task **done** and, when "Delete the worktree and its branch after
  merging" is ticked (the default), removes both — unless the worktree holds files that are not
  committed, which keeps it and says how many (AGT-032).
**Frontend dependency**: `TaskDetailDialog` (`MergeWork`); `cleanupAfterMerge`, `uncommittedCount`;
`lib/agents/worktreeEnd.ts` (`reportLanding`), `branches.ts` (`checkoutOf`).

### TASK-028 A plan the person approves before anything is built on it
**Implementation**: `backend/agenttasks/pipelinerun.go` (`runPipeline`) · `runner.go`
(`beginPipeline`, `StartRequest.ApprovePlan`, `StartRequest.Approve`) · `pipeline.go`
(`Progress.Awaiting`, `Progress.ApprovePlan`, `PlanThenImplement`)
**Behaviour**: New. `start_agent_task_run` with `approve_plan: true` runs a pipeline that **halts
when a `plan` step has answered**, before the step after it starts: `progress.state` is `halted`,
`progress.awaiting` is `plan`, the step is still the plan's, and no attempt is spent — waiting is
not failing. A plan step is read-only (TASK-009), so nothing has been changed when it halts. What
the person answers is the next `start_agent_task_run`:

| Answer | Request | What happens |
|---|---|---|
| Approve | `approve: true` | The run goes on at the step after the plan, which is handed that plan as on any run, told what a first turn is |
| Ask for changes | `message` | The plan step again, in its own conversation, asked for the complete plan (TASK-022's rule); it halts again when it answers |
| Reject | none — `save_agent_task` with `status: "pending"` | Nothing is started. The task is among the pending ones, and starting it is starting it: a pending task is never resumed |

`approve_plan` is kept in `progress` so that it outlives each halt. `approve` on a run that is not
waiting for its plan means nothing: the run resumes where it stopped.

**One turn** has no plan to approve, so the dialog starts the built-in pipeline `plan-implement`
(a `plan` by the architect, then a `work` step with the project's check) in its place.
**Edge cases**:
- A plan with nothing after it is not held back: there is nothing to build on it.
- A `plan` step that asks (TASK-022) or is objected to (TASK-023) is not a plan answered; the halt
  for approval comes when its plan does. Since 3.38.0 such a step may ask even when its pipeline
  does not say so (TASK-041), within the same 3 rounds.
- Since 3.38.0 approving and asking for changes leave the detail open on the turn that follows;
  only Reject closes it (TASK-041).
- A race and a team are not offered it: a team's plan has its own review (TASK-018).
- The plan's worktree stays after a rejection, as after any halt; removing it is the agents view's.
- Since 3.39.0 a plan that has checks (TASK-042) halts for approval **after** them, still on the
  plan's step; approving goes on at the step after the plan and its checks, and a plan changed on
  request is checked again before it waits again.
**Frontend dependency**: `TaskDialog` ("Approve the plan before implementing", kept with the
task's launch since 3.35.0, TASK-033); `TaskDetailDialog` (the plan, and Approve / Ask for changes /
Reject); the card's action `plan`. `plansAhead`, `pipelineToApprove`, `awaitsPlan`, `planToApprove`.

**Why not the engine's own plan mode**: Claude Code's `--permission-mode plan` presents its plan
to somebody at a terminal, and an unattended turn has nobody there; it is also one engine's. The
halt is the pipeline's, so it holds for every engine a step can run on.

### TASK-029 A turn read as it happens, and what it is remembered to have done
**Implementation**: `backend/ai/activity.go` (`Run.tally`, `Run.Activity`) · `backend/ai/logview.go`
(`reduce`) · `backend/agenttasks/activity.go` (`summarise`) · `runner.go` (`turn`) · `runs.go`
**Behaviour**: New. Two things, from the same events of the engine (AI-012):

- **While a turn runs**, the task's detail shows its activity log under the turn: what the agent
  writes, that it is thinking, and each tool it calls with the argument the log names it by. No new
  event: a task's turn has always emitted `ai:output` under its run id. The renderer's log listens
  from the moment the board loads, so a detail opened mid-turn shows what came before — up to the
  log's tail of 400 lines. The log is read there, not driven: stopping a task stays the card's,
  which also settles the task. A turn that ended drops its lines.
- **When a turn ends** — done, failed or stopped alike — it keeps a summary in
  `agent_task_runs.activity` (JSON, `''` for none), returned as `activity` on each run:

```json
{ "tools": [{ "name": "Read", "count": 36 }],
  "reads": [{ "root": "/…/worktree", "kind": "work", "files": 14 },
            { "root": "/…/context-folder", "kind": "context", "files": 20 },
            { "root": "", "kind": "elsewhere", "files": 2 }],
  "refused": [{ "tool": "Bash", "what": "go test ./...", "outside": false }],
  "undone": 0 }
```

  `refused` (TASK-040) and `undone` (TASK-039) joined it in 3.37.0; a summary stored before reads
  back with `refused: []` and `undone: 0`. A refusal's `outside` — the command asked to run
  outside the engine's sandbox (TASK-044) — joined in 3.40.0 and reads back `false` from before.

  `tools` is most called first, then by name. `reads` counts the **distinct files** the turn read
  (the engine's `Read` tool, `read` for opencode) under where it worked, then under **every context
  folder it could reach (AGT-028) — one it read nothing in included, with `files: 0`** — then
  `elsewhere`, present only when it has any. A file inside two of those folders counts under the
  innermost. The summary exists for one question: did the agent look where it was pointed?

A turn's answer is shown as the markdown it is written in (sanitized, as a repository's file is)
with a button that copies it as the agent wrote it; the plan waiting for approval likewise.
**Edge cases**:
- `activity` is `null` for an engine that names no tool call (one that does not stream events, an
  HTTP engine) and for a turn that only answered — unless it was refused something or left a file
  that was removed, which is a summary of its own. Null is "not known", never "read nothing".
- A search (`Grep`, `Glob`) or a shell command that reads a file is counted among `tools` and not
  among `reads`: only a file the engine said it opened is a file read.
- A path the log cut (over 300 characters) is counted as a call and not as a file. At most 500
  files are kept per turn.
- Thinking the engine withholds arrives as an empty part: the log shows the mark alone.
**Frontend dependency**: `TaskDetailDialog` (`LiveActivity`, `ActivityLine`, `Answer`); `AiRunLog`;
`readPlace`, `folderName`; `agentTasksStore` (`watch`).
**Not measured**: an engine other than Claude Code and the stand-in used to verify this.

### TASK-030 The model of a single turn
**Implementation**: `backend/agenttasks/runner.go` (`work`) — unchanged; the renderer now sends it.
**Behaviour**: New in the dialog. A single background turn can be given a model: `model` on
`start_agent_task_run`, which wins over the chosen agent's own (TASK-026). Offered as that engine's
list when the agent names its engine, typed otherwise; blank is the agent's model, or the routed
one with no agent. Changing the agent clears it — another engine may not have that model.
**Edge cases**: a race is not offered it: it names a model per contender. A pipeline's steps keep
the model of each step's agent (TASK-011), which wins over the request's. Until 3.37.0 a pipeline
and a team were not offered it either; since then the dialog's model is what their steps work on
where their own agent names none (TASK-034).
**Frontend dependency**: `TaskDialog`; `aiModelsStore`, `modelOptionsFor`.

### TASK-031 A console that says nothing is not at work
**Implementation**: `frontend/src/lib/agents/tasks.ts` (`columnOf`, `isStarting`,
`CONSOLE_STARTING_MS`, `waitingReason`, `neverSpoke`) · `frontend/src/state/agentsStore.ts` (`openedAt`,
`refreshStatuses`) · `frontend/src/components/agents/TaskBoard.tsx`
**Behaviour**: New in 3.34.0. A console that has reported no state counts as starting — and its
task as "In progress" — for 10 s from the moment this run of the app opened it. Past that:

1. the store asks `list_terminals` once and takes Go's word for every session it has not heard
   from (an event is newer than a list and is kept); a session Go no longer has is stopped;
2. the board is read again. A console that still has not spoken puts its task in "Needs you",
   with "Its console did not respond when it opened. Open it, or start the task again."

**"Has not spoken" is not "has no state"** (`neverSpoke`, corrected in 3.37.0). Go holds a state
for every session from the instant it opens — `idle`, `last_output_at` 0, `exact` false
(`backend/terminal/state.go`) — so what step 1 takes from the list for a console that never printed
anything *is* a state. 3.34.0 tested only for its absence: after step 1 the card moved to "Needs
you", as it should, and said "The agent ended its turn" over a console no agent had started in. A
console has spoken once it has output, or its agent reported its own state (`exact`), or it exited.
The defect was reported by two `completo` reviews of the change that introduced it (REVIEW-039's
measurement) and held when read against the code; a component test now goes through step 1.

The board holds one timer, for the first console to run out of time, and none when no console is
inside it. The opening instant is kept in memory only: after a reload a session is known by the
state Go lists for it, and one with neither a state nor an opening instant is not starting.
**Why**: "has not reported yet" had no end, so a console that failed to open was indistinguishable
from an agent working — a task sat in "In progress" for half an hour over a console that had never
been typed its command (AGT-006).
**Edge cases**: a console that reports within the 10 s is read from its state from then on, as
before. A task whose work goes on without a console (TASK-005) is not affected.

### TASK-032 Where a task that works in a console is watched
**Implementation**: `frontend/src/components/agents/TaskBoard.tsx` (the card's title) ·
`TaskDetailDialog.tsx` (`ConsoleLine`)
**Behaviour**: New in 3.34.0. A console's turns are not stored, so there is nothing of them to
read outside the console. Two places now lead there:

- **The card's title.** A task with a console and no background turn has no detail to open
  (TASK-024); its title opens its console, in whichever column the card sits. Before, a card "In
  progress" had no visible way to its console — only "Open its console" under More.
- **The detail**, for a task that has both — background turns, and a console opened on their work
  since (TASK-008). A line above its tabs gives the console's state as the agents view names it
  (the same dot and words), "This task works in a console: what the agent does is read there",
  and "Open its console", which closes the detail and shows that console. When the console was
  removed the line is not shown and the detail is that of a task with no console (TASK-008,
  3.37.1); a task with no turn of its own, whose console was all it had, is still told so.
**Why**: what a background turn does is read in the detail (TASK-029); a task in a console had
nothing to read and, while it worked, no visible way to where its work is.

### TASK-033 How a task is started is kept with it, and under a name
**Implementation**: `backend/agenttasks/launch.go` · `store.go` · `commands.go` ·
`frontend/src/lib/agents/taskLaunch.ts` · `frontend/src/components/agents/TaskDialog.tsx` ·
`frontend/src/components/settings/EngineModelField.tsx`
**Behaviour**: New in 3.35.0.

**What is kept.** A task has a `launch`, what its dialog's "Start with" was left on:

```ts
{ mode: "" | "console" | "background", preset: string, worktree: boolean, pipeline: string,
  approve_plan: boolean, who: "one" | "race" | "team", contenders: { provider, model, effort }[],
  review_plan: boolean, agent: string, model: string, effort: string }
```

`effort`, and each contender's, came in 3.37.0 (TASK-034); a launch kept before reads them as `""`.

`save_agent_task` writes it and every read answers it; `contenders` is never null. It is the
**renderer's**: the runner never reads it and is told what to do by the command that starts the
task, exactly as before. `mode: ""` is a task whose dialog was never filled in. Each string is cut
at 200 bytes and the contenders at four; a stored value that does not parse reads as the empty
launch. A database that already has the table gains the column through the guarded step
`agent orchestration columns`.

- **Save** keeps the launch without starting; **opening the dialog again** shows it as it was
  left. Before, only the title, the goal and the project outlived the dialog.
- A task **already started** keeps the launch it was started with, and its dialog says so
  ("Started with", as the sentences below). Start again (TASK-024) begins from it.
- A **new** task opens on what the workspace started last — the setting
  `agent_tasks_last_launch:<workspaceId>`, `{ template, launch }`, written on every start — and
  on a console in a worktree when there is none. It replaces `agent_tasks_approve_plan`, which
  remembered one box.

**Templates.** A workspace keeps launches under a name:

```sql
CREATE TABLE IF NOT EXISTS agent_launch_templates (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name         TEXT NOT NULL,
    launch       TEXT NOT NULL,   -- the same JSON a task keeps
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL
);
```

| Command | Parameters | Answers |
|---|---|---|
| `list_agent_launch_templates` | `workspaceId: string` | the built-in templates (TASK-036), then the workspace's, oldest first; never null |
| `save_agent_launch_template` | `workspaceId: string`, `template: { id, name, launch, builtin }` | the template as stored; `id: ""` creates, any other replaces; `builtin` sent is ignored |
| `delete_agent_launch_template` | `workspaceId: string`, `id: string` | — ; not an error when it is already gone |

Each template answered carries `builtin: boolean` since 3.37.0 — `false` for every one stored.

A name is 1–80 bytes after trimming (`a launch template needs a name`); a workspace keeps at most
30 (`a workspace keeps at most 30 launch templates`); replacing one of another workspace answers
`launch template not found`. In the dialog, "Template" sets every choice at once and each can
still be changed for the one task; "Templates…" saves the choices as a new template, replaces the
one chosen — its name included — or deletes it. The select names the template the choices are
the same as (`templateOf`, which compares each template as it would run here — TASK-036): a task
opened again says which one it was left on, and a choice changed since says none. Which template
a task came from is not stored.

**What goes together** (`resolveLaunch`). The dialog draws what this decides and decides nothing
itself:

- A race and a team are background work; a console is one agent's.
- A race or a team cannot run a pipeline that updates a context folder before its last steps
  (TASK-020; in 3.35.0, any pipeline with a context step). Those options are **disabled, with
  the reason beside them**, in whichever of the two selects would make the combination; the
  engine's refusal was the only notice before, on Start and in English. One that only ends by
  updating folders can, and the summary says who updates them and when (`closingFolders`).
  Nor can they run a pipeline that only reads (TASK-035), disabled the same way with its own reason.
- The plan is the person's to approve for one agent's own run only (TASK-028).
- The agent is chosen for a single turn; a pipeline casts its own (TASK-026). The model and the
  effort are chosen for everything but a race, which names them per contender (TASK-034). The
  worktree is a choice for a console and a single turn.
- What a kept launch names that is gone — a pipeline, an agent, a console preset — falls back to
  its default **and is said**, under the summary. A list that has not arrived drops nothing.

**What it will do** (`describeLaunch`). Under the choices, in sentences: a console and where it
works; a single turn, or the plan it stops at; a pipeline's steps in order with who does each, its
stop at the plan, and the folder it closes in; a race; a team and what each part runs.

**Models are chosen, not typed** (`EngineModelField`). The model of a single turn, of each
contender of a race, and of a workspace agent (Settings → SDD → Agents) is a list: what the engine
itself lists (`list_ai_models`) or the built-in list when it lists nothing, with a custom id left
for one neither knows. With no engine named, the list is of the engine agents' work is routed to
(the `fix` task). Changing an agent's or a contender's engine sets its model back to the default.

**What the engine refuses a start with** is shown in the person's language where it has words
(`launchErrorKey`): the pipeline that cannot be a group's, a task with no project, one already
running, an unknown pipeline, no engine. Anything else is shown as it came.
**Why**: the dialog lost everything but three fields when it closed, so a task could not be
prepared and started later, and nothing said what it had been started with; four controls
cancelled each other out silently; and a model had to be typed from memory.
**Edge cases**:
- A move on the board saves the whole task, so the launch comes back with it unchanged.
- A team's parts and a race's contenders are tasks the runner makes: their launch is empty.
- The worktree's name is made when the dialog opens and is not kept: it carries the date.
- Escape with a menu open closes the menu, not the dialog (`Modal` leaves an Escape that was
  already taken): before, it closed both and the choices were lost. True of every dialog.
**Markers**: none

### TASK-034 The effort a model is asked for, and a model for everything that is started
**Implementation**: `backend/agenttasks/runner.go` (`StartRequest.Effort`, `work`,
`beginPipeline`) · `pipelinerun.go` (`castAs`) · `race.go` (`Contender.Effort`, `label`) ·
`team.go` (`TeamRequest`, `Team.startedWith`) · `pipeline.go` (`Role.Effort`, `Progress`) ·
`launch.go` · `runs.go` · `backend/ai/effort.go` (AI-064) · `backend/workspaces/store.go` ·
`backend/storage/migrations.go` (`addAgentEffortColumns`) · `frontend/src/lib/agents/effort.ts` ·
`taskLaunch.ts` (`launchEngine`, `choosesEngine`, `sharesEngine`) ·
`frontend/src/components/settings/ModelEffortFields.tsx`, `EffortField.tsx`
**Behaviour**: New in 3.37.0. Every way a task is started can be told **how hard its model is to
think** — its reasoning effort — and the model itself, which until now only a single turn and a
race's contenders could be given.

**The effort** is one of the levels the engine takes (AI-064: `low`, `medium`, `high`, `xhigh`,
`max` for Claude Code and Codex; none for the others) or `""`, the engine's own default. It
travels beside the model, on the same wire and by the same rules:

| Where | Field | Who wins |
|---|---|---|
| A single turn | `effort` on `start_agent_task_run` | the request, then the agent chosen for the turn (TASK-026), then the engine's default |
| A pipeline's step | the same request | **the step's own agent**, then the request, then the default |
| A race's contender | `effort` on each of `contenders` | the contender's; a step of its pipeline still prefers its own agent's |
| A team | `provider`, `model`, `effort` on `start_agent_team` | the lead's and each part's own agent, then the team's |
| A workspace's agent | `workspace_agents.effort`, `effort` on `upsert_workspace_agent` | — |
| A console | `model`, `effort` on `open_agent_terminal` | `22-agent-terminals.md` AGT-036 |

An effort the turn's engine does not take is **dropped where the turn is handed to the engine,
never refused**: a template made for Claude Code runs as it is on OpenCode. Each turn's row keeps
the effort its engine was really handed (`agent_task_runs.effort`, `''` for none), and the detail's
Journey shows it beside the engine and the model.

**A pipeline and a team take a model too** (`castAs`). The runner already read the request's model
for a step whose agent named none; the dialog withheld it. It now sends it — with one rule the
runner gained: a model is an engine's, so **the request's model is handed only to a step that
runs on the request's engine**: one whose agent names no engine, or names the request's
`provider`. A step whose agent is on another engine works on that engine's default model. The
dialog therefore sends a model **with the engine it was chosen from** — `provider` on the request,
on a team and on a contender left "as routed" — and names no engine when no model is chosen, so a
run given an effort alone stays as routed. The effort has no such tie: it is dropped at the
engine's boundary when it does not apply.

**What a run was started with outlives its halts.** A pipeline keeps `provider`, `model` and
`effort` in its `progress`; going on with it — approving its plan (TASK-028), answering its
question (TASK-022), a pause for quota ending by itself (TASK-016), the person pressing Continue —
names none of them, and the steps that follow work on what the run was started with. A request
that does name one wins. A team keeps `provider`, `model` and `effort` with its plan, for the parts a halted
team is gone on with and for its closing (TASK-020). A **single turn** gone on with from the
dialog is sent the agent, the model and the effort its launch kept: its conversation is that
engine's, and its agent's prompt is told on every turn. Until 3.37.0 it was sent none, and a turn
started as an agent on another engine was continued on the routed one.

**In the dialog** the model and the effort are one row ("Model and effort"), chosen from the
engine's own lists (`launchEngine`): a console's by the program its preset types, a single turn's
by its agent, otherwise the engine agents' work is routed to. The effort is drawn only for an
engine that takes one. For a pipeline, a plan to approve and a team the row is what every step
falls back to, and says so; a race has the row on each contender instead. The cast (TASK-026)
shows each step's agent with what it will work on — its own model and effort, else the row's. The
summary says them as they will be asked for: an effort the engine does not take is not promised.

**A race can be the same model at two efforts.** A contender's title carries its effort
(`Export CSV · claude opus xhigh`), and two contenders alike in all three are numbered (TASK-012).
**Why**: the effort is the largest lever on what a turn costs and how far it thinks, and it could
only be set by editing each CLI's own configuration, for everything at once. A pipeline's steps
without an agent ran on whatever the engine defaulted to, with no way to say otherwise.
**Edge cases**:
- A database from before gains the two columns through the guarded step `agent effort columns`;
  every row in it reads `''`, which is what those turns ran at.
- `launch`, `progress` and a team's stored plan are JSON: a value kept before has no effort and
  reads `""`. A contender kept in "what the workspace started last" from before is read the same.
- Changing a single turn's agent sets its model back to the default — another engine may not have
  it — and leaves the effort: the levels are the engines' common ones.
- A model's own extra level (Codex lists `ultra` for one of its models) is not offered: the list
  is the engine's, not each model's.
- `CLAUDE_CODE_EFFORT_LEVEL` in the person's environment wins over `--effort` (Claude Code's own
  rule); CodeFlow neither sets nor clears it (SEC-007).
**Frontend dependency**: `TaskDialog`, `NewAgentDialog`, `SddSettings`, `TaskDetailDialog`;
`agentTasksStore` (`startUnattended`, `startTeam`), `agentsStore`.
**Markers**: none

### TASK-035 A step told something of its own, and the pipelines that come built in
**Implementation**: `backend/agenttasks/pipeline.go` (`Step.Prompt`, `Pipelines`, `inGroup`) ·
`pipelinerun.go` (`stepPrompt`, `workSoFar`, `account`) · `prompts.go` and `prompts/step-*.txt` ·
`frontend/src/components/agents/PipelinesDialog.tsx` · `frontend/src/lib/agents/pipelines.ts`
**Behaviour**: New in 3.37.0.

**A step's own instruction.** `prompt`, until now a `context` step's alone (TASK-020), is also a
`plan` and a `work` step's — optional, at most **4 000 bytes** (`step "<id>" is told too much`),
trimmed when saved. A `review` step takes none and one sent for it is dropped: what a verdict is
does not change. Blank is the step exactly as it was.

| Kind | With a `prompt` |
|---|---|
| `plan` | the prompt **replaces** "Write an implementation plan…": the turn is told the prompt, `Do not change any file.` and the task. It is still read-only, and its answer is still what the `work` steps after it are handed. Asked again — the person's answer (TASK-022), an objection (TASK-023), a plan to change (TASK-028) — it is told to answer **in full again**, with the prompt repeated under "What this step is for:", instead of "the complete plan" |
| `work` | the prompt comes **after** the task and the plan, under `For this step:`. When an earlier `work` step has already answered, it is told first that the work is committed on this branch, `git diff <base>` to see all of it, and that step's own account (cut at 1 500 bytes) — it works in the same checkout but in a conversation of its own, and would otherwise have to find out that the task is already done |

The step's signals (TASK-022, TASK-023) and its role's sentences are added as for any step. A step
gone back to with a reason — a failed check, a reviewer's requirements — is told the reason alone,
in its own conversation, as before.

**The pipelines built in** are seven. The three there were (TASK-009, TASK-028) are unchanged; the
four new ones:

| Id | Steps | For |
|---|---|---|
| `investigate` | `report` (plan, architect, told `step-report`); 60 min | a question answered from the code, with nothing changed: the report is the task's result |
| `fix-bug` | `diagnose` (plan, qa, told `step-diagnose`) → `fix` (work, developer, check, 2 retries, may object to `diagnose`, told `step-fix`) → `review` (reviewer, back to `fix`, 3 retries); 180 min | a bug: the cause first, by a step that only reads, then the fix — test first — which may object to the diagnosis with evidence instead of fixing what it does not believe |
| `implement-test-review` | `implement` (work, developer, check, 2 retries) → `test` (work, qa, check, 2 retries, told `step-test`) → `review` (reviewer, back to `implement`, 3 retries); 180 min | a change whose tests are somebody else's turn |
| `plan-implement-double-review` | `plan` → `implement` (check, 2 retries) → `review` (reviewer, 3 retries) → `security` (review, security, 2 retries), both back to `implement`; 240 min | a change that must not be wrong: read twice, the second time for what an attacker controls |

Their steps' instructions are files — `backend/agenttasks/prompts/step-report.txt`,
`step-diagnose.txt`, `step-fix.txt`, `step-test.txt` — embedded in the binary and read once
(`brief`), as Archify's are. A `plan` step is read-only and has `Read`, `Grep` and `Glob` alone
(AI-061), so `step-diagnose` and `step-report` say so: the diagnosis names the cause from the code
and writes the reproduction **as the test the next step adds**, which is the step that can run it.

**A result that says everything written.** Where more than one `work` step answered, the card's
result is each one's latest account under its step's id, in the pipeline's order
(`implement:` … `test:` …): the last one's alone said what was tested and not what was built. With
one `work` step it is that step's account, as before; with none, the last plan (TASK-009).

**A pipeline that only reads is one agent's.** `start_agent_race` and `start_agent_team` refuse a
pipeline with no `work` step — `a pipeline that only reads leaves nothing to compare or merge: it
cannot be used for a race or a team` — since a race compares changes and a team merges them. The
dialog disables those options and says why beside them (`groupBlock`, `tasks.launch.blocked.readOnly`),
as it does for TASK-020's.
**Why**: three pipelines covered one shape of work — build it, perhaps plan it first. A bug, a
question and a change that needs its tests written by someone else each had to be forced through
one of them or run as a single turn, and a step could only be told apart from another by its role.
**Edge cases**:
- A plan to approve (TASK-028) can be `fix-bug`'s diagnosis: it is a `plan` step with steps after
  it, and the run stops there the same way. `investigate` has nothing after its step to hold back.
- A read-only pipeline still runs in a worktree of its own (TASK-009), which it leaves untouched.
- **What its card offers under review is the report** (`onlyReads`, `cardAction`,
  `tasks.action.report`): "Read the report" opens the detail on its Journey. Until this was
  written the card said "Review changes" like any other and opened on a diff with nothing in it.
  A task whose pipeline can no longer be found — deleted since — says "Review changes", as before.
- In the dialog, the sentence that says why a race and a team are disabled for such a pipeline is
  shown in the muted tone of a hint while "One agent" is chosen, and as a warning only when one of
  the disabled choices had been asked for: with one agent nothing is wrong.
- A workspace's own copy of a built-in pipeline (TASK-017) carries its steps' instructions as text,
  the person's to change; a later version's better wording does not reach the copy.
- The renderer's field takes 4 000 characters; text over 4 000 bytes in fewer characters is
  refused by the backend, with its message.
- `TestEveryBuiltInHasItsNameInTheRenderer` fails when a built-in pipeline or template has no
  line in `PIPELINE_LABEL` / `TEMPLATE_LABEL` (`lib/agents/tasks.ts`).
**Not verified** in the running app with a real engine: only against the fake one
(`builtins_test.go`). What the four instructions make a model do is not measured here.
**Frontend dependency**: `PipelinesDialog` ("What this step is told"), `TaskDialog`, `taskLaunch.ts`
**Markers**: none

### TASK-036 What a workspace has from the first day: launch templates and a roster
**Implementation**: `backend/agenttasks/launch.go` (`BuiltinLaunchTemplates`) · `pipeline.go`
(`SuggestedAgents`) · `backend/workspaces/store.go` (`SeedAgents`) · `commands.go` ·
`backend/app/agenttasks.go` (`agentSeeds`) · `frontend/src/lib/agents/taskLaunch.ts` (`templateOf`,
`templateLabel`) · `TaskDialog.tsx` · `frontend/src/components/settings/SddSettings.tsx`
**Behaviour**: New in 3.37.0.

**Launch templates.** `list_agent_launch_templates` answers eight built-in templates **before** the
workspace's own (TASK-033), each with `builtin: true` and an id `builtin:<name>`:

| Id | Launch |
|---|---|
| `builtin:console-worktree` | a console, in a worktree |
| `builtin:quick-change` | background · `implement-verify-repair` · effort `medium` |
| `builtin:feature-approved-plan` | background · `plan-implement-review` · the plan approved first (TASK-028) · `high` |
| `builtin:bug-fix` | background · `fix-bug` · `high` |
| `builtin:investigate` | background · `investigate` · `high` |
| `builtin:delicate-change` | background · `plan-implement-double-review` · `xhigh` |
| `builtin:race-two-efforts` | a race of two single turns, as routed, at `medium` and at `xhigh` |
| `builtin:team-reviewed-plan` | a team whose plan is read first (TASK-018), each part through `implement-verify-repair` |

**None names an engine, a model, an agent or a console preset** — those are the person's and
differ from one machine to the next — so each runs on what agents' work is routed to; an effort
that engine does not take is dropped at its boundary (AI-064). They are code, not rows:
nothing is written to `agent_launch_templates`, and they do not count against a workspace's 30.

- `save_agent_launch_template` with a `builtin:` id and `delete_agent_launch_template` of one
  answer `a built-in launch template cannot be changed: keep it under another name and change the
  copy`. Saved with `id: ""` it is the workspace's own (`builtin: false`), changed like any other.
- The dialog names a built-in template in the person's language, by its id (`TEMPLATE_LABEL`); an
  id it does not know shows the `name` Go sent. "Templates…" on one offers only "Save as a new
  template", with the name left for the person to give.
- **A template is recognised by what choosing it does** (`templateOf`): each is read against the
  workspace as the dialog reads a launch (`resolveLaunch`) before it is compared with the
  choices. A built-in one names no preset, and one of the person's may name a pipeline that is
  gone; compared as stored, the select said "None" the moment such a template was chosen.

**The roster.** `seed_workspace_agents { workspaceId }` gives the workspace an agent for each
built-in role (TASK-011) **none of its agents has yet**, and answers its agents as they then are.

| Role | Name | Effort |
|---|---|---|
| `lead` | Tech lead | `high` |
| `architect` | Architect | `high` |
| `developer` · `backend` · `frontend` | Developer · Backend developer · Frontend developer | `medium` |
| `qa` | QA | `medium` |
| `reviewer` · `security` | Reviewer · Security reviewer | `high` |

Each is enabled, has the role's own built-in sentences as its prompt — the person's to make
theirs — and no `provider` or `model`: it works on what is routed, at its effort (TASK-034). The
efforts are where thinking longer pays: what to build and whether it was built right are read by
everything after them, while the writing is checked by the project's own command and a reviewer.

- A role is **taken** by any agent that names it, trimmed and case ignored, **switched on or
  not**: the person turned it off, and a second agent beside it is not what they meant.
- The new agents go after the ones there are, in the roles' order. Asked again, nothing is added;
  a role whose agent was deleted since is offered again.
- The roles are the task engine's and the table is the workspaces feature's: the roster reaches
  `workspaces.Deps.AgentSeeds` from the composition root (`agentSeeds`), and neither package
  imports the other. With no roster the command adds nothing and answers the agents there are.
- Settings → SDD / Harness → Agents has "Add suggested roster", which says how many were added, or
  that every role already had one.

**The dialog asks three things.** Under "Start with", after the template: **Where it runs** (how,
the console's program, the worktree and its name), **What flow** (the pipeline, the plan approved
first, the cast, how many agents — background work only), **With what** (the agent, the model and
effort, a race's contenders — shown when there is one of them to choose). The controls and what
they decide are TASK-033's and TASK-034's, unchanged; only their order and the three headings are new.
**Why**: a workspace started with nothing to choose from — no template, no agent, three pipelines —
so the first task was a form of a dozen controls, and the engine's effort, the largest lever on
cost, was at its default everywhere until someone found it.
**Edge cases**:
- A seeded agent **replaces** its role's built-in sentences in that workspace's pipelines
  (TASK-011), with the same words until the person edits them; what changes at once is the effort.
- A seeded agent's prompt is the built-in one **as of the version that seeded it**: later
  versions' wording reaches the built-in roles, not the copies.
- A built-in template whose pipeline or effort a later version renames keeps its id; a launch
  kept with a task or as "what the workspace started last" is the launch itself, not a
  reference to the template, and is unaffected.
- The names of the seeded agents are English in either language: they are data, renamed in Settings.
**Frontend dependency**: `TaskDialog`, `SddSettings`, `lib/ipc/commands.ts` (`seedWorkspaceAgents`)
**Markers**: none

### TASK-037 A turn is handed the code map and the workspace's MCP servers
**Implementation**: `backend/agenttasks/runner.go` (`Workplace.Tools`, `Toolbox`, `Runner.equip`,
`Turn.MCPConfig`, `Turn.MCPServers`) · `backend/agenttasks/race.go` (`Runner.ask`) ·
`backend/agenttasks/prompts/map-note.txt` · `backend/app/agenttasks.go` (`taskWorkplace.Tools`,
`turnServerName`, `writeTurnFile`) · `backend/app/agentcontext.go` (`agentContext.Servers`) ·
`backend/terminal/context.go` (`ClaudeMCPConfig`) · `backend/ai/agentturn.go` (AI-065)
**Behaviour**: new in 3.37.0, written here. A console is started with the code map of its folder
and the workspace's enabled MCP servers (AGT-018); an unattended turn had neither, so it found a
function's callers by searching for its name. Every turn — a single turn, each step of a pipeline,
a team's lead and its parts, a race's judge — is now handed, as it starts:

| The turn | What it is handed |
|---|---|
| Writes (a single turn, a `work` or `context` step, a team's part, a conflict's repair) | The code map, then every **enabled** MCP server of the workspace the task's project belongs to — the list a console gets, from the same function |
| Only reads (a `plan` or `review` step, a lead, a judge) | **The code map alone** |

- **The map is of the task's checkout** — its worktree, or the project's folder when it has none —
  served by this binary (`CodeFlow codemap-mcp --root <checkout>`, CODEMAP-015). A context step
  (TASK-020) works in another folder and is still handed the map of the task's checkout: that is
  the code it is there to write about. A lead or a judge reads the project's folder and gets its map.
- **One file per turn.** The servers are written as the JSON Claude Code reads with `--mcp-config`
  — the encoding a console's file has, `terminal.ClaudeMCPConfig` — to a file of the turn's own in
  the temporary folder, readable by this user alone (a server's `env` can hold its credentials),
  and **deleted when the turn ends**, whatever its end. A console's file is one per folder and kept;
  a turn's is not, because two turns of one worktree can differ (a review and a repair) and nobody
  opens a turn's file.
- **Claude Code only** (AI-065). The turn is started with `--mcp-config <file> --strict-mcp-config`,
  so it sees those servers and **no other**: not the person's own connectors, not a repository's
  `.mcp.json`. Each server is allowed as `mcp__<name>`, which is every tool it serves. On any other
  engine the file is written, ignored and removed, and the turn runs as it did before.
- **What the turn is told.** When the map is among its servers, the turn's system prompt gains
  `prompts/map-note.txt` after everything else it is told: what the map's tools answer, to ask it
  who calls and what depends on a function or type **before changing it**, and — measured below —
  that the three symbol tools know only code that could be compiled, so a name they do not know is
  asked of the file index instead. The note says "if you have tools whose names start with
  `mcp__codemap__`", because it is also added on an engine that was handed none.
  `TestTheMapNoteNamesOnlyToolsTheMapServes` reads `backend/codemap/mcp.go` and fails when the note
  names a tool the server does not register.

**The risk the person accepts by switching a server on**: a turn that writes calls it **without
asking** — nobody is there to ask. A server that writes somewhere else (a ticket, a database, a
deployment) is therefore used unattended, by whatever the task's text leads the agent to do. That
is why a turn that only reads gets the map alone — "read-only" would not be true of a turn holding
such a server — and why Settings → MCPs says so above the list (`settings.mcpsUnattended`).
Switching a server off keeps it from consoles and turns alike. The protected commands (AGT-030)
are patterns over shell commands and do **not** reach a server's tools.
**Edge cases**:
- A workspace server whose name has anything but letters, digits, `-` and `_` (`turnServerName`)
  is **not handed to a turn**: the name goes into the engine's allow list, a comma-separated
  command-line value. A console still gets it. The server's row in Settings says so while it is
  enabled (`settings.mcpNameUnattended`).
- A server called `codemap` never replaces the map (AGT-018's rule, same function).
- A repository that is no project, a workspace whose servers cannot be listed, or a build that does
  not know its own path: the turn gets what is left — the map alone, the servers alone, or nothing
  — and runs. A turn is never held up for its tools (TASK-021's rule).
- A turn that only reads, in a build with no map, is handed nothing and no file is written.
- The servers are read as each turn starts, so one switched off reaches the next step of a
  pipeline already running.
- The app ending mid-turn leaves the turn's file in the temporary folder, as readable as it was;
  the operating system clears that folder.
- The map's server, started by a turn, carries no `task_done`/`ask_user` tools (AGT-022): those
  exist only with a console's session folder in the environment, and a turn has none.
**Frontend dependency**: `McpSettings` (the two texts). No command added.
**Markers**: none. **Measured** (2026-12-06, this repository — 1 215 code files — in a checkout
made a moment before, Apple silicon): the server answers `initialize` in under a second; the file
index's first answer (`codemap_files`) takes 0.4 s; the symbol graph's first answer
(`codemap_impact`), which builds it, 1.7 s. That is why the map goes to every turn rather than to
the reading steps only. **What the same run showed**: without `node_modules` the symbol graph has
the Go half only (6 238 symbols against 11 961 in the installed checkout) — `codemap_symbol` does
not know a React component there, while `codemap_declarations` and `codemap_name_usages` do. The
note tells the agent which to ask. **From the running app** (the same day, a server-mode build
over a throwaway home and a three-package Go repository, Claude Code 2.1.337): a `plan` step was
started with `--tools Read,Grep,Glob,mcp__codemap` and a file naming the map alone; a `work` step
with the six writing tools, `mcp__codemap` and the workspace's `mcp__probe-notes`, and a file naming
both — a third server, called `my server, v2`, was in neither; both files were mode 0600 while the
turn ran and gone when it ended. The real `work` turn, told only to make a function return an
error and update its callers, called `mcp__codemap__codemap_impact` once before editing (the
turn's activity lists it beside 5 `Read`, 5 `Edit`, 3 `Write`) and changed both callers.
**Not measured**: a turn calling a tool of a workspace's own server — it was handed one and had no
use for it — and a repository large enough for the first build to pass the server's 20-second
patience, where the first call answers "still being built" and the next one has it.

### TASK-038 What an agent is told: read first, a bounded task, a verified end, a report under five headings
**Implementation**: `backend/agenttasks/prompts/*.txt` · `backend/agenttasks/prompts.go` (`brief`) ·
`backend/agenttasks/runner.go` (`SystemPrompt`) · `backend/agenttasks/pipelinerun.go`
(`ReadOnlySystemPrompt`, `ContextStepSystemPrompt`, `stepPrompt`, `reviewBrief`, `job.demanded`) ·
`backend/agenttasks/pipeline.go` (`Roles`) · `backend/agenttasks/team.go` (`leadPrompt`,
`partGoal`, `Runner.delivered`) · `backend/agenttasks/race.go` (`judgeRole`) ·
`backend/workspaces/contextfolders.go` (`ContextNote`) · `frontend/src/lib/agents/tasks.ts`
(`openingPrompt`) · `backend/agenttasks/testdata/prompts/`
**Behaviour**: new in 3.37.0, written here. The prompts were a few lines each and said what to do
without saying in what order or how to end: a turn could write before reading the repository's
own rules, report "verified" without a command, and a reviewer asked again was shown the change
with no memory of what it had required. Every text an agent is told is now a file under
`prompts/` — prose kept as prose — and says the following. No command, no stored shape and no
schema changes: `VerdictSchema`, `PlanSchema` and `JudgeSchema` are as they were.

| Who | File | What it is told that it was not |
|---|---|---|
| A turn that writes | `system.txt` | Five parts. **Before you write**: the repository's instructions, the files to change with their callers and tests, how the repository already solves the like, which context folders and what of the map bear on it. **While you work**: the task whole and nothing beside it; no special-casing a test's inputs; a file already modified is someone's work. **Verify**: run the project's own checks and read them; never weaken a test; name what could not be run and never claim a pass not seen. **Know when to stop**: finish in this turn; one verification of the final state; stop when re-editing the same files without progress. **Report**: `Summary`, `Changes`, `Verification`, `Decisions`, `Not done` |
| A turn that only reads | `system-readonly.txt` | That where it has a shell, commands that only read run and are worth running, that one which writes, builds or reaches the network may be refused (TASK-039), and to say what it would have run, never that it ran; every claim grounded in code it opened, with file and line; to answer and stop |
| Every turn | `system.txt`, `system-readonly.txt`, `system-context.txt` | **A refusal is the person's decision** (TASK-040): not retried, not reworded, not reached another way; the turn goes on with what does not depend on it and names what was refused — under `Not done` where it reports under headings |
| A context step | `system-context.txt` | To read how the folder is organised before writing, and to write from the checkout rather than from the summary it is handed |
| A `plan` step with no prompt of its own | `step-plan.txt` | That another agent carries the plan out and cannot ask; seven headings, in order: `Acceptance criteria`, `Findings` (with `file:line`), `Approach` (and one alternative set aside), `Steps` (files, change, how each is verified), `Risks`, `Out of scope`, `Assumptions` |
| A `review` step | `step-review.txt` | A procedure — the task, the change, the whole of each function it touches and its callers — four questions in order (does the task, correct, proven, follows the rules), and that each `must` carries **what is wrong, the evidence and the fix expected** |
| A `review` step, from its second round | `step-review-again.txt`, before the above | **What it required the round before** and **what the work answered** (the account of the step it sends the work back to, clipped at 1 500 characters): check those first; one made is left out, one not made goes in `must` again; what it accepted and the new work did not touch stays accepted unless it is a defect it can show |
| The work sent back by a review | (in `judge`) | To open the code each requirement names, answer under its five headings saying what it did about each, and that the reviewer reads that answer |
| A step repeated after being refused something (TASK-044, 3.40.0) | `step-redo.txt` | That some of its calls were refused for want of anyone to approve them, that what the person chose to allow is allowed from here on and the rest stays refused; to do what it could not, go on from what is there, and answer in full again |
| Each built-in role | `role-<id>.txt` | Three to five sentences where there was one: what it cares about, what it hands over, what it leaves alone |
| A team's lead | `lead.txt` | To read the code before splitting, and to write each part's `goal` **to stand alone**: what and where by path, the names and shapes shared with other parts spelled the same in each, what not to touch, how to know it is done; a file two parts need goes to one of them |
| A team's part | (`partGoal`) | After its own goal: the team's approach (the plan's `summary`), and **what each part it depends on said it delivered** — that task's result on one line, clipped at 700 characters, under the part's title — with the instruction to read that code before building on it |
| A race's judge | `judge.txt` | That the folder it reads holds the code before any attempt, to open what an attempt touches before ranking it, and that an account claiming more than its change shows is judged by the change |
| Any agent handed context folders | `ContextNote` | To check which folders bear on the task **before deciding how to do it**, and to say which it consulted |
| A turn that only reads (3.39.0) | `system-readonly.txt` | Three rules of analysis. **A claim of absence is searched for under every name the thing goes by** — the code's, another system's, the people's — and is said with what was searched, where, and the closest thing found and why it is not it. **What was read later outranks what was concluded earlier**: every conclusion reached along the way is gone back over before answering. **A claim rests on what was decided or answered**, not on what was only asked, proposed or assumed |
| A `plan` step with no prompt of its own (3.39.0) | `step-plan.txt` | Under `Steps`, what a step's verification does **not** prove when it runs against a fake or a fixture |
| A `review` step that checks a plan (3.39.0) | `step-review-plan.txt`, `step-review-plan-again.txt` | TASK-042 |
| A console started for a task | `openingPrompt` | TASK-004's paragraph |

- **The second round's memory is by reviewer.** `job.demanded` holds, per review step, what it
  required and has not yet passed; an "ok" clears it. A pipeline with two reviewers
  (`plan-implement-double-review`) reminds each of its own requirements only. A pipeline resumed
  after a halt rebuilds it from the stored turns, as it rebuilds the plan and the accounts.
- **A part's dependencies' accounts are the first to give way** when the goal would pass its 8 000
  bytes, then the larger task's text (TASK-015's rule); the part's own goal and the list of the
  other parts never do.
- **The texts are checked whole.** `prompts_test.go` compares what a turn is really told — a single
  turn's system prompt with the workspace's instructions, protected commands, context folders and
  the map; each step of a pipeline through a review that requires a fix; a lead, a part with a
  dependency, a judge — with the files under `testdata/prompts/`. A change to a prompt fails there
  until the test is run with `-update`, and then shows in review as a diff of prose.
  `TestNoPromptShouts` refuses `CRITICAL`, `IMPORTANT`, `MUST`, `NEVER` and `ALWAYS` in capitals.
**Why these and not others**: the texts follow the two vendors' own guidance for their current
models (Anthropic's prompting best practices and OpenAI's Codex prompting guide, read
2026-12-06): say plainly what is wanted and why; do not shout, which is over-applied; keep the
change to what was asked; do not describe code that was not opened; do not special-case tests;
finish the task in the turn, and stop when re-editing without progress. Both guides tell an agent
to stop and ask in some cases; an unattended turn cannot, so those became "decide and say what you
decided". Neither guide says what a delegated task must contain or how a reviewer should weigh
evidence: the lead's and the reviewer's texts are this repository's own.
**Edge cases**:
- A workspace's own agent (TASK-011) replaces its role's sentences, as before; an agent seeded
  from the roster (TASK-036) before 3.37.0 keeps the shorter words it was seeded with.
- A `plan` step with a prompt of its own (TASK-035) is told that prompt, not the seven headings.
- The five headings are asked for, not parsed: a turn that ends otherwise is recorded as it ended.
  Nothing reads the report by heading.
- A reviewer whose engine keeps a conversation is still shown the reminder: the conversation
  holds what it said, not that the next message is a new round of the same review.
**Frontend dependency**: `lib/agents/tasks.ts` (`openingPrompt`). No command added.
**Markers**: none. **Seen once, which measures nothing** (2026-12-06, the real turn of TASK-037's
note): the answer came under the five headings, named the three commands it ran with what each
answered, and the turn added a test file for each caller it changed.

**Before and after, on a real engine** (2026-12-06, Claude Code 2.1.337, the engine's default
model, no effort named). Two builds — `main` at 3.36.0 and this tree — each on a data folder of its
own, the same sample Go module (three packages, its rules in `AGENTS.md`), three tasks as one
unattended turn each in a worktree of its own, twice per build: a small feature with its test, a
bug shown by a failing test, a signature change with three callers. After each turn the module's
own `go vet ./...` and `go test ./...` were run in the worktree.

| | 3.36.0 | this tree |
|---|---|---|
| module's checks pass after the turn | 6 of 6 | 6 of 6 |
| files changed that the task did not call for | 0 | 0 |
| distinct files read (feature · bug · callers) | 4 · 3 · 8 | 6 · 7 · 8 |
| code-map calls per turn | none | 1–2 in each |
| answer under the five headings | 0 of 6 | 6 of 6 |
| duration, seconds (feature · bug · callers) | 31–37 · 24–27 · 76 | 33–38 · 31 · 70–73 |
| billed tokens per turn | 65.7 k–81.3 k | 19.8 k–26.6 k |

Twelve turns are an indication, not a result. What they show: the checks did not get worse, which
was the condition for keeping the texts; the bug turn read the code around the defect before
changing it (7 files against 3) and took a few seconds longer; every answer came in the asked-for
shape. **The drop in billed tokens is not the prompts'**: the two builds differ in more than the
texts, and the larger part was found afterwards. On `main` a turn that brought no MCP file carried
no `--strict-mcp-config`, so it loaded the person's own servers — measured the same day, a turn with
the agents' tools started with four claude.ai connectors and with none once the flag was there
(AI-047). The branch's turns had the flag only because they carry the code map's file (TASK-037);
since 3.37.0 every run that names its tools has it. How much of the two thirds is the connectors'
and how much the map's was not separated. **Not measured**: rounds per task with a reviewer, a pipeline of several steps,
a repository of real size, an engine other than Claude.

### TASK-039 A step that only reads may run the commands that only read
**Implementation**: `backend/agenttasks/runner.go` (`Runner.turn`, `ownCheckout`, `keepPristine`,
`Workplace.Restore`) · `backend/agenttasks/activity.go` (`Activity.Undone`) ·
`backend/ai/agentturn.go` (`agentInvocation`, `readingShellTools`, `readingLeaks`) ·
`backend/ai/engine_claude.go` (`--tools`, `--allowedTools`, `--permission-mode`) ·
`backend/git/uncommitted.go` (`RestoreClean`) · `backend/app/agenttasks.go`
(`taskWorkplace.Restore`) · `backend/agenttasks/prompts/system-readonly.txt`,
`step-diagnose.txt`, `step-report.txt`
**Behaviour**: new in 3.37.0, written here. Until it, a `plan`, `review`, `diagnose` or `report`
step on Claude Code had `Read`, `Grep` and `Glob` and no shell at all: it could not ask git who
last changed a line or what a commit said, and its prompts told it "you cannot run anything" —
which was already untrue on Codex, whose read-only sandbox runs commands.

A turn that only reads **and works in the worktree CodeFlow made for its task** is now started
with a shell that exists without being approved:

| | Before | Now |
|---|---|---|
| Tools that exist (`--tools`) | `Read,Grep,Glob` | `Read,Grep,Glob,Bash,WebFetch,WebSearch` (+ the map's server) |
| Tools that run without asking (`--allowedTools`) | the same list | only the map's server; reading needs no approval where the turn works, and gets none elsewhere (below) |
| Permission mode | none named | `dontAsk`: whatever is not approved is refused, never asked |
| Denied through `--settings` | the protected commands | those, then `Bash(git * --output*)` and `Bash(git branch *)` |
| Allowed through `--settings` | — | the workspace's list (TASK-040) |

Since 3.40.0 the mode in that table is the one of a workspace that chose "Only what is allowed".
By default the same turn — the same tools, the same denials and two more, the same guard — is
started with `auto`, and a command nothing allowed is the engine's classifier's to decide instead
of refused (TASK-044). What follows describes `dontAsk`.

Under `dontAsk` Claude Code still runs, on its own, the commands it classifies as reading. That
classification is the engine's, is not configurable and is **not exact**. Measured 2026-12-06 with
Claude Code 2.1.337 in a disposable repository, the shell existing and not approved:

| Ran | Refused |
|---|---|
| `git log`, `git status`, `git blame`, `git diff`, `git show`, `git grep`, `git stash list`, `git remote -v`, `git worktree list`, `ls`, `cat` and `sed -n` on files of the folder | `go version`, `go env GOARCH`, `touch`, any redirect to a file, `git tag`, `git config` (set), `git archive -o`, `git format-patch -o`, `cat /etc/hosts`, `WebFetch` of a site outside the engine's own list |

Two commands it let through **wrote**: `git log -1 --output=<file>` created the file, and
`git branch <name>` created the branch. Both are now denied by rule (the `--output` denial was
measured to refuse both spellings). The documentation says of these rules that they are not a
security boundary, and nothing here claims they are.

- **The guard.** Before a reading turn starts in a task's worktree, CodeFlow counts what is
  uncommitted there (`Workplace.Pending`). If it was clean before and is not after, the worktree is
  put back — `git reset --hard HEAD`, then `git clean -fd`, so what git ignores (a build cache,
  installed dependencies) stays — and the turn's summary says how many files were removed
  (`activity.undone`, shown in its Journey). A worktree that held something before the turn is
  never restored: that is somebody's work, and is not removed on a guess. A restore that fails
  claims no count; the next step's commit shows what was left.
- **Only in a checkout made for the task.** A team's lead and a race's judge read the repository's
  own folder — the person's checkout. They keep `Read`, `Grep`, `Glob` and nothing else: a stray
  file there would be the person's to find, and no guard may reset their work.
- **What any turn reads is its folder and the workspace's context folders.** `Read`, `Grep` and
  `Glob` exist in every turn and are approved ahead in none (AI-066): Claude Code runs them inside
  the folder the turn works in and the folders added to it (AGT-028), and a `-p` run is refused
  anything else. Measured 2026-12-06 (Claude Code 2.1.337): approved bare, a reading turn read
  `/etc/hosts`; not approved, it read its folder and an added one, searched them, and was refused
  `/etc/hosts` with the refusal in its summary — under `dontAsk`, under no mode on a machine whose
  default asks, and under `acceptEdits`. A lead and a judge, which named no mode, name `dontAsk`
  since then, so the refusal does not depend on the person's default. The refusal shows where
  every other does (TASK-040), and a folder the agents should read is added to the workspace's
  context folders, not allowed by rule.
- **Only Claude Code.** Codex's read-only sandbox already runs commands and has no way to be told
  what to approve from outside; opencode and the rest are unchanged.
- **A turn that writes** gains nothing here but `WebFetch` and `WebSearch` existing without being
  approved (TASK-040); its shell was already its own.
**Accepted risk**: "only reads" now means what Claude Code classifies as reading, plus two denials
and a guard that undoes files left in the worktree. A form of writing nobody measured — outside
the worktree, or through git's own metadata — is not excluded. The person chose this on
2026-12-06 over keeping reading steps without a shell; what really keeps a turn out of a system
is its not having that system's credentials (SEC-007).
**Edge cases**:
- A context step (TASK-020) writes, in another folder: not a reading turn, no guard.
- A reading turn stopped or out of time is still undone: the guard runs on a context of its own,
  bounded at 30 seconds.
- A turn whose engine named no tool call and left a file still has a summary, holding only the count.
- A worktree whose state cannot be read before the turn (`Workplace.Pending` fails — git missing,
  the folder gone) is treated as one that held something: no guard, and no restore after. Removing
  files from a folder nobody could look at first would be the guess the guard exists to avoid; the
  cost is a reading turn that could leave a file there unnoticed until the next step's commit.
- **The person's own Claude settings still apply** (`--setting-sources user`, AI-028): an allow
  rule of theirs, or a hook of theirs that approves a command, approves it in a reading step too —
  that is their approval, given in their own configuration, and CodeFlow neither reads it nor
  overrides it. Seen from the running app on 2026-12-06: `go test ./...` ran in a `report` step on
  a machine whose user hooks handle test commands, and then failed inside that person's own
  sandbox (the section below); `go env GOARCH`, which nothing of theirs approves, was refused.
**Frontend dependency**: `TaskDetailDialog.tsx` (`ActivityLine`, the "removed" line). No command added.
**Markers**: none. **From the running app** (2026-12-06, a server-mode build of this tree, a
disposable home and repository, Claude Code 2.1.337): a task run through `investigate` started its
`report` step with `--tools Read,Grep,Glob,mcp__codemap,Bash,WebFetch,WebSearch --allowedTools
Read,Grep,Glob,mcp__codemap --permission-mode dontAsk` and `--settings
{"permissions":{"deny":["Bash(git * --output*)","Bash(git branch *)"]}}`; it ran `git log
--oneline -5`, was refused `go env GOARCH`, said so in its report without retrying, and its
worktree was left clean (`undone` 0). Those are the flags of the build that was run; the reading
tools left `--allowedTools` later in the same release (the bullet above), so the same step now
carries `--allowedTools mcp__codemap`.

### TASK-040 What a turn was refused is shown, and can be allowed for the workspace
**Implementation**: `backend/ai/engine_claude.go` (`claudeResult.PermissionDenials`, `refused`) ·
`backend/ai/activity.go` (`Refusal`, `withRefused`) · `backend/agenttasks/activity.go`
(`Refused`, `Activity.Refused`) · `backend/shared/protected/allowed.go` (`Allowed`,
`AllowedNote`) · `backend/workspaces/commands.go` (`AgentAllowedKind`) · `backend/app/agenttasks.go`
(`taskWorkplace.Allowed`) · `backend/agenttasks/runner.go` (`Workplace.Allowed`, `Turn.Allowed`) ·
`frontend/src/lib/agents/allowed.ts` · `frontend/src/components/agents/RefusedList.tsx` ·
`frontend/src/components/settings/AgentConsoleSettings.tsx`
**Behaviour**: new in 3.37.0, written here. An unattended turn has nobody to ask, so what was not
approved ahead of time is refused. Until now a refusal was visible only if the agent mentioned it.

1. **Kept.** Claude Code's last event lists what it refused (`permission_denials`: the tool and
   its input). Each is kept with the turn's summary as `{tool, what}` — `what` being the command,
   the address, the search or the file — once each, at most 20, each clipped at 300 characters.
   It is part of the `activity` JSON already stored (`agent_task_runs.activity`): no migration;
   a turn kept before 3.37.0 reads back with an empty list. On the wire `refused` is never `null`.
2. **Shown.** The turn's Journey lists them under "Refused in this turn". Until 3.40.0 each
   command, site and search carried its own **Allow in this workspace** button there; since then
   the turn's list only says where each line stands, and what is allowed is allowed from **one
   list for the whole task** (TASK-044), which offers the rules that would allow it —
   `go test *` for `go test ./...`, `WebFetch(domain:pkg.go.dev)` for an address there — in a field
   the person can narrow or widen, and saves them only on their word. Anything else (a file the
   turn may not edit, an MCP tool) says no rule can allow it.
3. **Allowed.** The rule joins the workspace's list — `workspace_prompts` kind `agent_allowed`,
   beside `protected_commands`, edited in Settings → Agents under "Allowed without asking", read and
   written with the existing `get_workspace_prompt` / `set_workspace_prompt`. It holds from the
   next turn; nothing is re-run.

**The list** — one rule a line, `#` comments, empty by default:

| Line | Rule handed to Claude Code |
|---|---|
| `go test *` or `Bash(go test *)` | `Bash(go test *)` — a command by its text, `*` for anything; a space before a trailing `*` also matches the bare command (measured with `go version *`) |
| `WebSearch` | `WebSearch` |
| `WebFetch(domain:pkg.go.dev)`, `WebFetch(domain:*.example.com)` | the same, the host in lower case |
| `WebFetch` | `WebFetch` — any site |

Everything else is left out and Settings names the lines under the field: a whole tool (`Bash`,
`Edit`, `Write`, `Read`…, spelled as the engine spells them — `task` is a command), an MCP server
(`mcp__…`), a pattern of nothing but wildcards, one holding a parenthesis, one over 200 bytes. At
most 64 rules. The text is stored as written; `protected.Allowed` (Go) decides what a turn is
started on and `parseAllowed` (TypeScript) what Settings says, both held to
`backend/shared/protected/testdata/allowed.json`.

- **How it reaches a turn.** `Workplace.Allowed` → `Turn.Allowed` → `AgentTurn.Allowed` →
  `permissions.allow` in the turn's `--settings` (not `--allowedTools`, which splits on spaces and
  commas). Measured 2026-12-06: under `dontAsk`, with `Bash(go version *)` and `Bash(go vet *)`
  allowed, `go version` and `go vet ./...` ran and `go env GOARCH` was refused and listed.
- **The agent is told** (`AllowedNote`, in its system prompt): the rules, and that a protected
  command stays refused. A step that only reads would otherwise never try the test run it was
  allowed.
- **A protected command wins** (AGT-030): deny is evaluated before allow.
- **The web, in a turn that writes.** `WebFetch` and `WebSearch` now exist for every Claude turn
  without being approved. Measured the same day under `acceptEdits`: `WebFetch` of
  `https://example.com/` was refused and listed; with `WebFetch(domain:example.com)` or
  `WebFetch` allowed it ran; `WebSearch` was refused without its rule. Claude Code approves
  `WebFetch` on its own for a list of documentation sites it keeps — `https://go.dev/doc/` ran
  with no rule — which is the engine's and not this list's.
- **The agent does not work around it** (TASK-038's row): a refusal is named, not retried.
**Edge cases**:
- Claude Code only: no other engine reports refusals or takes the rules. Their turns show none.
- A repository that is a project of no workspace has no list: nothing is allowed.
- A list that cannot be read allows nothing for that turn: the turn is refused what it would have
  been allowed — which shows — rather than allowed something on a guess.
- A lead and a judge have no shell (TASK-039), so a command rule does nothing for them; they are
  handed no rules.
- The same refusal in two turns is listed in each turn and once in the task's list (TASK-044);
  allowing it writes the rule once.
**Frontend dependency**: `RefusedList.tsx`, `RefusedPanel.tsx`, `lib/agents/allowed.ts`,
`AgentConsoleSettings.tsx`, `WorkspacePromptEditor.tsx` (`leftOut`). No command added.
**Markers**: none. **From the running app** (2026-12-06, the run of TASK-039's note): the turn's
Journey listed `Bash · go env GOARCH` under "Refused in this turn"; **Allow in this workspace**
offered `go env *`, saving it stored that line under `agent_allowed`, and the same task started
again was run with `"allow":["Bash(go env *)"]` beside the two denials, ran `go env GOARCH`
(`arm64`) and listed no refusal.

### TASK-041 A background task followed as a session
**Implementation**: `backend/agenttasks/pipeline.go` (`Progress.Questions`) ·
`backend/agenttasks/pipelinerun.go` (`job.questions`, `job.mayAsk`, `questionsIn`) ·
`backend/agenttasks/signals.go` (`signalsNote`, `parseSignal`) · `backend/agenttasks/store.go` ·
`frontend/src/lib/agents/taskQuestions.ts` · `frontend/src/components/agents/TaskQuestions.tsx` ·
`TaskDetailDialog.tsx` · `TaskDialog.tsx` (`onFollow`) · `TaskBoard.tsx` · `lib/agents/tasks.ts`
(`waitsFor`)
**Behaviour**: new in 3.38.0, written here. Everything a background task needed from the person
existed — the turn read as it happens (TASK-029), the step's questions (TASK-022), the plan to
approve (TASK-028) — but in three places, each reached by hand, and each answer closed the detail.
A task is now followed in one place, from its start to the work it hands over:

1. **It opens by itself.** Starting **one agent in the background** from the task's dialog opens
   the task's detail on Journey, where the live turn is (`TaskDialog.onFollow` → `TaskBoard`). A
   console start opens its console as before; a race and a team have their own dialogs.
2. **It stays open.** Answering a question, asking for changes and approving a plan start the next
   turn and leave the detail open on Journey, the live turn scrolled into view; when that turn
   ends in questions or a plan, the box that answers it is scrolled into view in its turn.
   **Reject** closes it: nothing is left to follow. A start that is refused leaves the box as it was, with the error.
3. **Questions are answered by choosing.** A step halted to ask leaves its questions in
   `progress.questions` (`{question, options, recommended}`; empty in every other state, never
   `null`; an option list is never `null` either). The detail shows each with its choices as
   radio buttons, the one the step's recommendation begins with marked **Recommended**, the
   recommendation's own line under them, and a box for an answer in the person's words — writing
   in it replaces the choice, emptying it leaves the question unanswered. **Answer and continue**
   is enabled once every question has an answer. An optional note goes with them.
4. **What the step receives** is the message it would have been written by hand, through the
   command that already existed (`start_agent_task_run` with `message`; **no command added**):

   ```
   My answers to your questions:
   1. <the question as asked>
      Answer: <the choice, or the person's words>

   <the note, when there is one>
   ```

   It is English, as everything a step is told is; the answers are the person's own.
5. **A plan to approve may ask.** A `plan` step of a run started with `approve_plan` is offered the
   question even when its pipeline does not set `ask` — the built-in `plan-implement` does not —
   because the person asked to be there. `ask` on a `work` step is still the pipeline's alone.
   The 3 rounds of TASK-022 hold; past them the step decides, and the person corrects the plan with
   **Ask for changes**.
6. **The card says what it waits for** (TASK-024, `waitsFor`), in the person's language.
7. **The plan is said once.** On Journey the plan is its turn's answer; the approval box no longer
   repeats it there. On Changes the box still carries it.
8. **A turn that asked is read as its questions.** On Journey its answer is listed under "It
   stopped to ask:" — each question, its choices on a line — and not as the JSON it was written
   in (`parseAsk`). This is for reading only: what is answered is `progress.questions`, which Go
   read. An answer Go understood and the renderer does not (inside a fence, after a word) is shown
   as it came.
9. **What the person said is read where they said it** (3.39.0). A turn begun by something the
   person wrote — their answers, the changes they asked of a plan, what they wrote on going on with
   a halted run or on continuing a single turn — keeps it in `agent_task_runs.message`
   (`AgentTaskRun.message`), trimmed, and Journey shows it as **You said** above what that turn
   answered. Until then it was only inside the turn's `prompt`, among what the step is told around
   it. `""` for a turn the run began by itself: a first turn, a next step, work a review sent
   back, the step after an approved plan — and for a `review` step gone on at with something
   written, which is told the change or the plan and never the message. A turn retried after a
   quota pause (TASK-016) does not repeat it: it is the first one's. Turns from before 3.39.0
   have none and show nothing; **no command added**.

**What this is not.** A question still ends the turn that asks it, and the answer starts another in
the same conversation: the engine's own mid-turn question (`AskUserQuestion`) needs somebody at a
terminal, and an unattended turn has nobody there (TASK-028's reason). A message arrives whole, not
letter by letter. The agent's thinking is shown when the engine hands its text over and as a mark
when it does not — measured 2026-12-06 on Claude Code 2.1.337: a plan turn's 34 thinking blocks
all came empty.
**Edge cases**:
- A task whose console is alive is answered there: the detail offers neither the questions nor the
  plan's buttons (TASK-008, `hasConsole`).
- A task halted before 3.38.0 has a note and no `questions`: it reads back as an empty list and is
  answered in the plain box, as before.
- A question with no options is a box alone; a recommendation that names none of the options marks
  none and is still shown.
- The questions are dropped from `progress` as soon as the step goes on, and a halt for any other
  reason carries none.
- A plan that waits takes precedence over questions: it is the plan's box that is shown.
**Frontend dependency**: `TaskQuestions.tsx`, `lib/agents/taskQuestions.ts` (`questionsOf`,
`answersMessage`, `recommendedIndex`, `unanswered`), `TaskDetailDialog`, `TaskDialog`, `TaskBoard`.
**Markers**: none. **Not measured**: a real engine asking through a built-in pipeline (driven with
a fake engine in `approveplan_test.go` and a stand-in `claude` in the running app).

### TASK-042 A plan checked before it is approved or built on
**Implementation**: `backend/agenttasks/pipeline.go` (`validate`, `checkedPlan`, `afterPlan`) ·
`pipelinerun.go` (`planCheck`, `planToApprove`, `haltUnsettled`, `judge`) · `runner.go`
(`beginPipeline`) · `prompts/step-review-plan.txt`, `step-review-plan-again.txt` ·
`frontend/src/lib/agents/pipelines.ts` (`checkablePlan`, `checksPlan`, `failTargets`, `addStep`) ·
`PipelinesDialog.tsx`
**Behaviour**: new in 3.39.0, written here. A plan was read by nobody before the person: the
pipeline's reviews read a change, so a plan's mistakes reached either the person approving it or
the step building on it. Measured on a real plan (2026-12-07, Claude Code, 70 tool calls): the
turn concluded early that something was documented nowhere, found the document 6 searches later,
and its final answer still said "nowhere" and cited the first search — every `file:line` it gave
was right. Nothing wrong with its reading; nobody read what it wrote.

A `review` step whose `on_fail` names a **`plan`** step checks that plan:

- **Where it may stand.** Right after the plan, with nothing between them but other checks of the
  same plan — so a plan may have two (a reviewer, then security). Anything else is refused on
  saving: `step "<id>" checks the plan of "<plan>", so it comes right after it, with only other
  checks of that plan between them`. Once something has been written on a plan there is a change,
  and that is what a review reads.
- **What it is told** (`step-review-plan.txt`). The task and the plan as its step last answered
  it — no diff: there is none. To open **every citation** and see that it says what the plan says;
  to **search again, itself**, for whatever the plan says is missing, undocumented, unanswered or
  unknown, under the code's name, another system's and the people's; to find what each proposal
  **rests on** — the task, the repository's rules, something decided or answered, never something
  only asked or proposed unless the plan calls it an assumption; that the plan answers **the whole
  task**, under the headings the task asks for; and that its parts hold together — a step that
  depends on what another part calls unknown, a verification that only runs against a fake. It is
  told not to rewrite the plan nor to require another approach: the author decides how. When the
  plan step has a prompt of its own (a diagnosis, a report — TASK-035), the check is told what was
  asked for instead of an implementation plan.
- **Its verdict** is TASK-010's object, held to the same schema; `must` carries, in `file` and
  `line`, where what contradicts the plan was found. It does not set the card's tally nor the
  result's notes (TASK-010).
- **`fix`** sends the requirements to the plan step, in the plan's own conversation, which answers
  with the **complete plan again** (the path "Ask for changes" already took). The check then runs
  again in **its** conversation, first reminded what it required (`step-review-plan-again.txt`),
  within the check's `retries`.
- **With a plan to approve (TASK-028)** the halt for the person comes after the plan's checks have
  passed it, on the plan's step: nobody is asked to approve a plan its check has not read.
  Approving goes on at the step after the plan and its checks; asking for changes writes the plan
  again, checks it again, and waits again.
- **A check that does not pass by itself** — out of attempts, or the same requirements twice
  running — is two agents that do not agree. Where the person approves the plan, **the plan
  reaches them anyway**, halted for approval with `Step "<id>" checked it and still requires:` and
  the requirements in the note: they decide, and their approval stands over the check's objection.
  Where nobody approves it, the run halts at the check as any review does, and nothing is built.
- **A plan with a check and nothing after them** is a verified report: it ends with the plan as
  the task's result, and nothing waits to be approved.

The built-in pipelines are unchanged: a check is one more turn for every plan, so it is the
workspace's to add (TASK-017). In the editor a `review` step standing right after a plan is offered
that plan among where it goes back to — `<plan> — check this plan` — and says under it what
choosing it means; a review added right after a plan starts as its check.
**Edge cases**:
- Going on with a run halted at a check runs the check again, on the plan as it stands.
- A plan step that asks (TASK-022) between two rounds halts for its answer as it always did; the
  check follows the plan that comes back.
- A check whose answer cannot be read is asked once more and then halts (TASK-010) — an ordinary
  halt, whether or not the plan is to be approved: there is nothing it requires to show.
- A race and a team run a pipeline with a check as any other (TASK-020's rule on the closing holds).
**Frontend dependency**: `PipelinesDialog`, `lib/agents/pipelines.ts`. The check's verdict is read
on Journey by what already read a review's (`VerdictView`).
**Markers**: none. **Not measured**: a real engine as the check — whether it finds what the plan's
author missed is what the step is for, and is only shown with a fake engine (`plancheck_test.go`)
and a stand-in `claude` in the running app.

### TASK-043 A background task that needs the person says so outside the board
**Implementation**: `frontend/src/lib/agents/taskCalls.ts` (`callOf`) ·
`frontend/src/state/agentTasksStore.ts` (`announce`, `watch`) · `agentsStore.ts` (`mode`) ·
`backend/desktop/notify.go` (AGT-012, unchanged)
**Behaviour**: new in 3.39.0, written here. A console that needs the person raises a system
notification (AGT-012); a task working with no console moved its card to "Needs you" and said
nothing else, so a plan could wait a day for someone who was in another window. Each
`agent-task:changed` (TASK-006) is now read for what the task calls the person for:

| The task, as Go says it stands | Call |
|---|---|
| Halted with `awaiting: plan`, or a team's plan to be read (TASK-018) | its plan is ready |
| Halted with questions (TASK-022) | it has questions |
| Halted with `awaiting: refused` (TASK-044, 3.40.0) | it was refused N things and waits for a decision |
| Halted for anything else, except stopped by the person | it stopped before finishing |
| A single turn that failed | its turn failed |
| In `review` | the work is ready to be read |

Nothing while it works, waits for quota (TASK-016), is pending or done, was stopped by the person,
or **has a console** — that console announces itself. One of a group that is ready to be read is
said once, by the group: a team's card speaks for its parts, and a race when its last contender is
ready. A call is said **once** per time the task comes to it: the same halt announced again is not
news; working and halting again is.

Where it is said: with the window **not in front**, a system notification (`host.notify`, under
the setting AGT-012 already has — its label now names background tasks too), and coming back to
the window shows **Agents → Board**; with the window in front and the board not on screen, a
toast; on the board itself the card moving is the announcement. A task of another workspace is
announced too, but coming back does not change what is on screen: the board shows one workspace.
**Edge cases**:
- No notification can be shown (no bundle, turned off in System Settings): the reason is logged
  once, and the board and the toast still say it.
- What the agents view shows — consoles or board — is held in `agentsStore.mode` since this
  change, so it survives leaving the view.
- Tasks that already waited when the application started are not announced: nothing changed.
**Frontend dependency**: `agentTasksStore`, `agentsStore`, `AgentsView`, `AgentConsoleSettings`.
**Markers**: none. **Not measured**: the system notification in the packaged application — the
server build has no bundle to notify from; the path is the consoles' own (AGT-012).

### TASK-044 A background turn runs by itself, and what it was still refused is decided once
**Implementation**: `backend/shared/protected/mode.go` (`Mode`, `AutoNote`) ·
`backend/workspaces/commands.go` (`AgentPermissionsKind`) · `backend/app/agenttasks.go`
(`taskWorkplace.Auto`) · `backend/agenttasks/runner.go` (`Workplace.Auto`, `Turn.Auto`,
`beginPipeline`) · `backend/agenttasks/pipelinerun.go` (`job.refusedTo`, `job.redo`,
`contextPrompt`) · `backend/agenttasks/pipeline.go` (`AwaitingRefused`, `refusedAwaits`) ·
`backend/agenttasks/activity.go` (`Refused.Outside`, `decidable`) ·
`backend/agenttasks/prompts/step-redo.txt` · `frontend/src/lib/agents/allowed.ts` (`rulesFor`,
`covers`, `isKept`, `standingOf`, `withAllowedLines`, `parsePermissions`) · `refusals.ts` ·
`pending.ts` · `useWorkspaceRules.ts` · `frontend/src/components/agents/RefusedPanel.tsx` ·
`RefusedList.tsx` · `PendingStrip.tsx` · `TaskDetailDialog.tsx` ·
`frontend/src/components/settings/AgentPermissionsSetting.tsx`
**Behaviour**: new in 3.40.0, written here. A task run in the background on 2026-12-07 could not
start what it needed — Docker, an install — was refused the same commands turn after turn, ended
under "Review" with "Reviewer: approved" over a step that said it had run no test, and what it
had been refused was spread over eight turns, each offering to allow the same line again. Four
things changed.

**1. How a workspace's agents are held** — Settings → Agents, "Background permissions", per
workspace: `workspace_prompts` kind `agent_permissions`, read and written with the existing
`get_workspace_prompt` / `set_workspace_prompt`.

| Choice | Stored | A turn with a shell on Claude Code |
|---|---|---|
| **Automatic** (default) | `auto`, or nothing | started with `--permission-mode auto`: a command runs unless the engine's classifier stops it or a rule denies it; one the sandbox stopped may be retried outside it, which the classifier is told with one rule of the turn's own settings (AI-067) |
| **Only what is allowed** | `rules` | as before 3.40.0: what no rule allows is refused (AI-066, TASK-039, TASK-040) |

Either way the protected commands (AGT-030) are denied, and so are **`git commit` and
`git push`**: a rule since 3.40.0, where before the agent was only told. The checkpoints CodeFlow
records on the task's branch are CodeFlow's, not the turn's, and are unchanged (TASK-025).

**2. A step that wrote and was refused something stops the run.** When a `work` or `context`
step passes and its turn was refused anything but a commit or a push, the pipeline halts there
with `progress.awaiting: "refused"`, before anything is built on or judged from work the agent may
not have been able to verify. The note names the step and up to five refusals. The person then:

| Does | Sent | What happens |
|---|---|---|
| **Go on without it** | `approve: true` | the run goes on at the next step; past the last one it ends as that step left it |
| **Allow N and repeat "step"** | the ticked rules saved to `agent_allowed`, then a message "Allowed: …" and whatever the person adds | the step takes its turn again **in its own conversation**, told why (`step-redo.txt`): do what it could not, go on from what is there, answer in full again |
| **Repeat "step"** (nothing ticked) | the person's words, or none | the same, with nothing allowed: for what the person fixed themselves |

Not stopped: a step that only reads (it is judged by its answer, and a reviewer that could not
run something says so there); a step whose check or review failed (it goes round as it always
did); a task of a race or a team (its card stands for the group, with no turn of its own to
repeat); a single turn outside a pipeline, which ends under "Review" and says it there (4).

**3. One list for the task** (`RefusedPanel`). The detail reads every turn's refusals against the
workspace's two lists as they are **now**, and each has one standing:

| Standing | When | Said as |
|---|---|---|
| `kept` | a protected pattern matches a command of the line, or the line commits or pushes | "protected: yours to run" / "never left to an agent" |
| `allowed` | the workspace's rules cover every command of the line | "already allowed in this workspace" |
| `open` | a rule could allow it and none does | "not allowed" |
| `fixed` | no rule can: a file, an MCP tool, a substitution | "no rule here can allow it" |

- The list holds what the **latest** turn was refused, whatever its standing, and of earlier
  turns only what is still `open`; each thing once, however many turns asked for it. A commit and
  a push are left out — there is nothing to decide. Where the run waits (2) the list is in its
  place in the Journey; otherwise it is folded under "Refused and not allowed yet (N)" and absent
  when nothing is open.
- **A rule for each command of a line.** `docker ps … | head -3` offers `docker ps *` and
  `head *`: measured, the first alone left the line refused. Assignments, substitutions and
  repeated commands offer none; the field is the person's to narrow or widen, and a line that is
  no rule saves nothing.
- The latest turn's open lines are ticked, earlier ones are not. A line that asked to run outside
  the sandbox says so.
- Under each turn "Refused in this turn" is **read-only**: the line and its standing. Opening the
  task again after allowing something reads "already allowed", and nothing is asked twice.

**4. What waits on the person is at the top** (`PendingStrip`, "Waiting on you"), each with one
button to where it is done: the plan to approve, the questions, the refusals to decide on, a
pipeline that stopped, a turn that failed (→ the answer box); work that is ready with its files
(→ Changes); a context folder a step left files in (→ a console in that folder); and, for a run
that did not stop for it, "Its last turn was refused N thing(s): what it says may not be verified"
(→ the list). Nothing waits: no strip. A task a console has shows none — what it needs is there.

The card says the halt in the person's language — "It was refused something: decide (N)", button
**Decide** (TASK-024) — and it is announced outside the board (TASK-043). A card under "Review"
whose last turn was refused something says so in a line.
**Inputs / outputs**: no command added. `AgentTaskRefusal.outside: boolean`;
`AgentTaskProgress.awaiting` gains `"refused"`.
**Edge cases**:
- A repository that is a project of no workspace has no setting: `auto`. A workspace that cannot
  be looked up, or whose choice cannot be read, is held to `rules` for that turn — the stricter
  one, never the looser on a guess. A stored word this version does not know reads as `auto`.
- Only Claude Code. Another engine's turn is started as before, is not told of a classifier, and
  reports no refusals — so its pipeline never halts for one.
- A **protected** command that was refused stops the step too: it is the person's to run, and the
  step is then repeated with nothing allowed, or gone on without. No rule is offered for it.
- A `context` step repeated finds its own first turn's files uncommitted in the folder; that is
  not the halt "the folder holds uncommitted work" it would be for a first turn, and the folder is
  reported once, as it stands after.
- On any resume of a halted pipeline the folders its steps updated and its last review's counts
  are restored from the stored progress; until 3.40.0 a run resumed past its review lost them from
  the card.
- A list that cannot be read in the detail is an empty one: every refusal reads as `open`.
- Refusals are kept at most 20 a turn (TASK-040): a turn refused more shows the first 20.
**Frontend dependency**: the files above; `TaskBoard.tsx`, `lib/agents/tasks.ts` (`waitsFor`,
`awaitsRefused`), `taskDetail.ts` (`cardAction`), `taskCalls.ts` (`callOf`, `callCount`).
**Markers**: none. What was measured against the real CLI is AI-067's note.

### TASK-045 The journey is read folded
**Implementation**: `frontend/src/lib/agents/taskDetail.ts` (`openTurns`, `turnGist`) ·
`frontend/src/components/agents/TaskDetailDialog.tsx` (`Journey`)
**Behaviour**: New in 3.41.0. A task of a dozen turns was a dozen whole answers one under another,
and the turn that mattered was found by scrolling. Each turn of the Journey (TASK-024) is now
**one line** — its step, how it ended, engine and model, what it spent, and a gist — and opens when
the line is pressed (`aria-expanded`); its answer, its error, its refusals and what the person said
to it are inside.

- **Open to begin with** (`openTurns`): the turn that is running, and the last turn when the task
  waits for the person's answer — a step that asked, a plan to approve, a refusal to decide
  (TASK-022, TASK-028, TASK-044). Every other turn starts folded. What the person opens or folds
  by hand is kept while the detail is open, and wins over that default.
- **The gist** (`turnGist`) is a reviewer's verdict in its own words (TASK-024); "It asks N
  question(s)" for a turn that asked; otherwise the first line of its error or its answer that says something —
  a line that only opens a code fence is passed over, Markdown marks are taken off, and it is cut
  at 140 characters with `…`.
- **Open all / Fold all** above the list, when the task has more than one turn.
**Edge cases**:
- A task with one turn shows no button; its turn follows the same rule.
- A turn with neither answer nor error has no gist and still opens.
- Following a live task (TASK-041) scrolls to the running turn, which is open by the rule above.
**Frontend dependency**: `TaskDetailDialog`.
**Markers**: none

### TASK-046 A background turn is handed the workspace's skills
**Implementation**: `backend/agenttasks/runner.go` (`Turn.SkillsPlugin`, `Workplace.Skills`,
`Runner.turn`) · `backend/app/agenttasks.go` (`taskWorkplace.Skills`, `taskEngine.Turn`) ·
`backend/app/agentplugin.go` (`agentContext.SkillsPlugin`)
**Behaviour**: New in 3.41.0. A console of a workspace has always had its enabled skills
(`22-agent-terminals.md` AGT-019); a background turn had none, so how a team builds, tests and
names things reached the work only when someone watched it. Every turn of a task whose repository
is a project of a workspace — one that writes, one that only reads, a pipeline's step, a judge —
is now started with them, where its engine can load them (Claude Code, `05-ai-engines.md` AI-068).

- **Staged per workspace**, as each turn starts: `{base}/agents/skills-plugin-<hash(workspace)>/`,
  built aside and renamed into place, holding the enabled skills only and removed when none is
  enabled. Nothing is written into the repository or into the person's Claude Code.
- **Not the folder a console is granted.** A console's copy is the skill as installed; a turn's
  copy has each skill's `allowed-tools` removed (AI-068), because a skill may not approve for
  itself what nobody is there to be asked about.
- **The turn is told nothing more.** The engine lists the skills to the model by name and
  description, as `workspace:<name>`; the prompts of `backend/agenttasks/prompts/` are unchanged.
**Edge cases**:
- Skills that cannot be listed or staged are no skills for that turn: it runs as it did before
  3.41.0 and is not held up.
- A repository that is a project of no workspace has none.
- A turn routed to another engine is started without them and is not told of them.
- A skill switched off between two turns of a pipeline is gone from the next one.
**Frontend dependency**: none — Settings → Skills is what it always was.
**Markers**: none. What was measured against the real CLI is AI-068's note.

### What an unattended turn may run is the person's own configuration

A turn is started with `--setting-sources user` (AI-028), so the person's own Claude Code settings
apply to it — their sandbox included. Measured 2026-12-05 with Claude Code 2.1.337: under a sandbox
that does not allow binding local ports, `dotnet test` inside a turn fails with
`SocketException (13): Permission denied`, because its test host listens on one; the same turn with
`sandbox.network.allowLocalBinding: true` passes. `node --test` needs no port and ran either way.
CodeFlow does not loosen that sandbox: it is the person's to configure. Since 3.40.0 a turn in a
workspace left on "Automatic" may run a command the sandbox stopped once more outside it, where
Claude Code's classifier lets it (TASK-044); under "Only what is allowed" that retry is refused,
as it was. The project's own
verification command (`check_agent_work`, a work step's `check`) is run by CodeFlow, outside it.

## Not here yet

Agents other than Claude Code and Codex reporting through a protocol of their own. A separate change.
