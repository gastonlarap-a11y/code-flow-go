package app_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/gastonlarap-a11y/coraflow/backend/app"
	"github.com/gastonlarap-a11y/coraflow/backend/bridge"
	"github.com/gastonlarap-a11y/coraflow/backend/platform"
	"github.com/gastonlarap-a11y/coraflow/backend/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

/*
The command-coverage contract.

The authoritative list of commands is not the specification and not this repository's Go code: it
is what the renderer actually calls, each name reached through a typed wrapper. A command the
renderer calls and Go does not register answers `unknown command '<name>'` at runtime — a dead
button with no build-time warning anywhere, which is precisely the failure a 36 000-line rewrite is
most likely to produce.

So the list is re-derived from the renderer's source on every run, and compared against the real
registry. Three outcomes are possible and each means something different:

  - registered and called      — nothing to do
  - called, not registered     — either deliberately deferred (deferred) or a gap
  - registered, never called   — dead code, or a name that drifted from the renderer's spelling

This file was the port's progress meter, and `notYetPorted` shrank by one phase's worth of names at
a time until it was empty. **That job is finished**: 235 registered plus the eleven deferred
account for the 246 the 2.x renderer called, and the port shipped. What the tests guard now is
drift in both directions, and one thing more — a command this repository invents.

`portedCommandCount` is closed history and never moves. A feature written here rather than ported
puts its name in `newSincePort`, and the expected totals move by exactly that much. The arithmetic
is not the point: the point is that growing the command surface is a line somebody wrote down
rather than a number that drifted.
*/

// invokeCall matches `invoke<Result>("command_name"` across a line break, which is how the
// formatter wraps the longer wrappers.
var invokeCall = regexp.MustCompile(`invoke<[^(]*\(\s*"([a-z_0-9]+)"`)

// rendererCommandFiles are the three files that hold every call site.
var rendererCommandFiles = []string{
	filepath.Join("..", "..", "frontend", "src", "lib", "ipc", "commands.ts"),
	filepath.Join("..", "..", "frontend", "src", "lib", "ipc", "apiCommands.ts"),
	filepath.Join("..", "..", "frontend", "src", "lib", "bridge", "updater.ts"),
}

// portedCommandCount is what the renderer called when the port finished: the 235 the 2.x core
// registered plus the 11 it answered `unknown command` for. It is a fact about a finished piece of
// work, so it never moves — everything this repository adds afterwards is counted separately.
const portedCommandCount = 246

// retiredSincePort are ported commands deliberately removed afterwards, each with its reason. They
// lower the expected total by exactly their number, so a deletion is a line somebody wrote down too.
var retiredSincePort = []string{
	// Returned DEFAULT_REVIEW_PROMPT, a fourth copy of the finding format that no review ever sent
	// and no screen ever called — it could only drift from the three that are used.
	"default_review_template",

	// The work items (14-work-items.md), removed in 3.46.0: linking a branch to a board's ticket,
	// caching and mirroring it, judging the branch against its criteria and commenting the verdict
	// back. Nobody used it; a review now reads the user story it is given (24-user-story.md).
	"update_workspace_ticket_account", "resolve_ticket_account", "sync_ticket", "get_ticket",
	"list_tickets", "get_ticket_criteria", "link_branch_ticket", "unlink_branch_ticket",
	"ticket_for_branch", "resolve_ticket_link", "suggest_ticket_for_branch", "list_sprint_tickets",
	"list_my_tickets", "preview_ticket", "list_ticket_reviews", "comment_ticket",
}

// newSincePort are the commands this repository grew after the port: features the 2.x core never
// had, so there is no C# original to compare them against and nothing to defer. A name belongs
// here from the moment the renderer calls it, and its handler is registered like any other.
var newSincePort = []string{
	// The diagram editor (16-diagrams.md). A diagram is a file in the user's folder, so everything
	// except walking for it is a file command that already existed — and deleting one (DIAG-020),
	// which no file command does.
	"diagram_list_documents",
	"diagram_delete_document",

	// The editor explorer's menu (11-files-search-terminal.md FILE-020..022): renaming in place,
	// moving to the trash, showing a file selected in the file manager.
	"rename_path",
	"trash_path",
	"reveal_path",

	// The usage indicator (17-usage.md). One command, because the panel draws its four sections
	// together and a command per section would let them disagree about what "now" means.
	"usage_snapshot",

	// Arming the watcher that reopens the app after *Restart now* (BOOT-039). Its own command
	// rather than part of the quit, so an ordinary quit does not bring the app back.
	"update_relaunch",

	// The code map (18-code-map.md). One command per question the panel asks — the status, the
	// overview, a search, a symbol, a flow, an impact — each answered from one cached map.
	"codemap_status",
	"codemap_overview",
	"codemap_search",
	"codemap_symbol",
	"codemap_flow",
	"codemap_impact",
	// Asking the AI about the code, grounded in the map and handed the map as tools (CODEMAP-014).
	"codemap_ask",
	// Drawing a flow or the overview with the user's own Archify install (CODEMAP-017).
	"codemap_archify",

	// The code map's drawn view (19-repo-map.md): the project and a folder as cards joined by their
	// imports, a file's outline, a name's declarations, its uses, and what is used most — every one
	// answered from one per-repository index, kept on disk between runs.
	"repomap_project",
	"repomap_folder",
	"repomap_file",
	"repomap_search",
	"repomap_usages",
	"repomap_most_used",

	// Archify documents in the app (20-archify-diagrams.md): what the user's install can draw, a
	// document rendered for the in-app viewer, and that page opened in the browser.
	"archify_status",
	"archify_render",
	"archify_open_external",
	// A class diagram drawn from the map's index rather than asked of a model (ARCHIFY-006).
	"archify_class_diagram",
	// Diagrams a model draws by reading the repository, a change asked of one, and the topics the
	// map suggests for them (ARCHIFY-007 … ARCHIFY-009).
	"archify_generate",
	"archify_refine",
	"archify_suggestions",
	// Whether the code a document cites changed since the commit it pins (ARCHIFY-011).
	"archify_stale",

	// What the features need installed and the app does not ship: found or not, which version, and
	// whether it will do (21-requirements.md).
	"requirements_status",

	// Staging, unstaging and discarding a folder's files or a multi-selection in one call
	// (04-git.md GIT-040/041) — the ported commands take one path each.
	"stage_paths",
	"unstage_paths",
	"discard_paths",

	// The agents view (22-agent-terminals.md): a session opened to run a command with the shell
	// integration, the retained output a pane is rebuilt from, and the list a reloaded renderer
	// reconciles against, and the acknowledgements a pane's flow control runs on.
	"open_agent_terminal",
	"terminal_snapshot",
	"list_terminals",
	"terminal_ack",
	// What a launch with the workspace's context would type, previewed (AGT-020).
	"plan_agent_command",
	// Renaming an Azure DevOps connection without the token leaving the keychain (SEC-016).
	"rename_ado_pat",

	// A git worktree per agent (04-git.md GIT-050..053), and merging one back into any local
	// branch without touching the user's checkout.
	"worktree_add",
	"worktree_list",
	"worktree_remove",
	"worktree_merge",
	"worktree_diff",
	// An agent's work left in the target's checkout as uncommitted changes (04-git.md GIT-057).
	"worktree_land",
	// Whether a checkout's conflicts were left by that landing, for the conflict panel (GIT-057).
	"landed_conflicts",
	// A console's worktree kept up with the branch it was made from (22-agent-terminals.md AGT-041).
	"worktree_sync",
	// The agents' CLIs: what each runs and the latest published, and an update with the installer
	// it came from (25-agent-cli-updates.md CLI-004).
	"agent_cli_status",
	"agent_cli_update",

	// The change a saved review judged, for reading its findings in line (07-review-pipeline.md
	// REVIEW-049).
	"get_review_run_diff",

	// What a review would cost before it is started: the split, the estimated calls, the reasons
	// to ask first (07-review-pipeline.md REVIEW-052).
	"preview_pr_review",

	// "Fix with AI" made in a worktree of the finding's branch instead of the working tree
	// (05-ai-engines.md AI-062).
	"resolve_finding_in_worktree",

	// What the user asked agents to do, and where each stands on the board (23-agent-tasks.md
	// TASK-002).
	"list_agent_tasks",
	"save_agent_task",
	"delete_agent_task",

	// The project's verification command run in an agent's worktree, and the changes that make
	// such a command pass without the work being right (22-agent-terminals.md AGT-023).
	"check_agent_work",

	// The AI's review of what an agent changed in its worktree (22-agent-terminals.md AGT-025).
	"review_agent_work",

	// What a checkout looked like as each of an agent's turns began, and going back to one, a
	// file at a time (22-agent-terminals.md AGT-027).
	"list_agent_turns",
	"restore_agent_turn",

	// A task run with no console: one unattended turn, what it answered and what it spent
	// (23-agent-tasks.md TASK-005, TASK-006).
	"start_agent_task_run",
	"stop_agent_task_run",
	"list_agent_task_runs",
	// A task read whole and handed over as one commit (23-agent-tasks.md TASK-024, TASK-025).
	"worktree_changes_since",
	"deliver_agent_task",
	// The pipelines a task can be run through (23-agent-tasks.md TASK-009).
	"list_agent_pipelines",
	// A workspace's own pipelines (23-agent-tasks.md TASK-017).
	"save_agent_pipeline",
	"delete_agent_pipeline",
	// A workspace's launch templates: how a task is started, kept under a name
	// (23-agent-tasks.md TASK-033).
	"list_agent_launch_templates",
	"save_agent_launch_template",
	"delete_agent_launch_template",
	// The suggested roster: an agent for each built-in role the workspace has nobody for
	// (23-agent-tasks.md TASK-036).
	"seed_workspace_agents",
	// A race: one goal to several agents, compared and ended in favour of one
	// (23-agent-tasks.md TASK-012, TASK-013).
	"start_agent_race",
	"get_agent_race",
	"compare_agent_race",
	"keep_agent_race_contender",
	// A team: a lead's plan, worked on as a graph (23-agent-tasks.md TASK-014, TASK-015).
	"start_agent_team",
	"get_agent_team",
	// A lead's plan changed while it waits to be reviewed (23-agent-tasks.md TASK-018).
	"save_agent_team_plan",
	// A pull request's CI and why it failed (07-review-pipeline.md REVIEW-054).
	"list_pr_checks",
	"analyze_pr_ci_failure",
	// Answering one of its threads: a draft, and the post (07-review-pipeline.md REVIEW-055).
	"draft_pr_thread_reply",
	"reply_pr_thread",
	// A workspace's context folders: the folders outside a repository its agents are handed
	// (09-workspace-scoped.md WS-012).
	"list_context_folders",
	"upsert_context_folder",
	"delete_context_folder",
	// A workspace's configuration as one file, written and read back (09-workspace-scoped.md WS-014).
	"export_workspace_config",
	"import_workspace_config",
	"preview_folder_context",
	"git_last_fetch",
	"set_project_fetch_on_open",
	// The table browser: a page of rows, a count, a save of the grid's edits and the SQL console
	// (26-db-browser.md DBB-001, DBB-008, DBB-006).
	"db_browse_rows",
	"db_count_rows",
	"db_apply_changes",
	"db_run_sql",
	// The schema the explorer reads through the browser's kept handle (DBB-009), and the schemas a
	// connection can pick from (26-db-browser.md DBB-015).
	"db_read_schema",
	"db_list_schemas",
	// A folder's past Claude conversations, to resume one (22-agent-terminals.md AGT-051), and an
	// image pasted into a console's composer kept as a file (AGT-052).
	"list_agent_conversations",
	"save_agent_attachment",
}

// deferred are the eleven names the renderer calls on purpose and the backend deliberately does
// not answer. The debugger (12-debugging.md) and gRPC were never implemented in 2.x either; the
// renderer handles the refusal, so registering them would be the change, not leaving them out.
var deferred = []string{
	"api_grpc_call", "api_grpc_describe",
	"debug_continue", "debug_evaluate", "debug_pause", "debug_properties",
	"debug_set_breakpoints", "debug_start", "debug_start_adapter", "debug_step", "debug_stop",
}

// notYetPorted was the work remaining: the commands the renderer called and this backend did not
// answer yet. Registered + deferred + pending is asserted below to equal what the renderer calls,
// which is what kept this list honest while the count moved.
//
// **It is empty, and kept as the record of how the port was tracked** — the phase blocks below say
// what each one covered. A gap found from here is not a phase's leftover, so it does not belong in
// this map; it is a missing handler, and the test that finds it says so.
//
// The names are transcribed from the renderer, never from the specification — the two do not
// always agree on spelling (the renderer says `git_clone`, the spec's prose says "clone"), and the
// renderer is the side that does the calling. The phase labels are indicative and exist so each
// phase can see its own remaining surface; moving a name between phases is free, inventing one is
// what this whole file exists to prevent.
var notYetPorted = map[string][]string{
	// Phase 2 is complete: storage and its migrations, credentials, workspaces, projects,
	// settings, prompts, review contexts, agents, MCP servers, skills, chat and job history, and
	// the review-run store. Its block is empty and stays here as the marker that it is done.
	"phase 2": {},
	// Phase 3 — git, files, watcher, secret scanner, terminal.
	//
	// Phase 3 is complete: git in full, the file operations, the palette's file list, search and
	// replace, the watcher, the secret gate and the terminal. Its block is empty and stays as the
	// marker that it is done.
	//
	// `repo_web_url` moved to phase 5 rather than being ported here. It looked like a file command
	// and is not: it rebuilds a repository's home page from its live remote, which needs the
	// GitHub Enterprise host allowlist and the Azure org/project parsing that 06-providers.md owns.
	"phase 3": {},
	// Phase 4 — AI engines and the run lifecycle. The chat and job-history *stores* came early,
	// with activity in Phase 2; what is left here is the engines that fill them.
	//
	// Phase 4 is complete: the routing cascade, binary discovery, the quota and auth signals, the
	// built-in templates, the Settings queries, the run lifecycle, all six engines, and every
	// operation including the chat turn and the pull-request description. Its block is empty and
	// stays as the marker that it is done.
	"phase 4": {},
	// Phase 5 — providers, PR review pipeline, work items.
	//
	// Phase 5 is complete: both provider clients, everything that reads or writes a pull request
	// through them, the review memory, running and publishing a review, and the work items (since
	// removed, see `retiredSincePort`). Its block is empty and stays as the marker that it is done.
	"phase 5": {},
	// Phase 6 — API client (HTTP, GraphQL, WebSocket, Socket.IO, MQTT) and its stores.
	//
	// Phase 6 is complete: everything the workbench stores, the two file readers, the HTTP send
	// with its Digest handshake and SigV4 signing, and all three streaming transports behind one
	// connection registry. Its block is empty and stays as the marker that it is done.
	"phase 6": {},
	// Phase 7 is complete: the document walk, the layout store, the connection store with its
	// credential ordering, the assistant, and the four introspectors behind one snapshot builder.
	// Its block is empty and stays as the marker that it is done.
	"phase 7": {},
	// Phase 8 is complete: the three updater commands — the running version, the feed check with
	// its five reasons, and the download that verifies an artefact against the digest the release
	// published before handing it to the operating system. Its block is empty and stays as the
	// marker that it is done.
	//
	// With it, `notYetPorted` emptied: every command the 2.x renderer called is either registered
	// or one of the eleven deferred on purpose. Phase 9 — the parity audit, the differential
	// oracle and the cutover — added no command, and the port shipped. The map stays empty.
	"phase 8": {},
}

// fullRegistry builds the registry the running app would have.
//
// A real database rather than a nil one, because half the commands are only registered when
// storage opened — and a contract test that inspected the degraded registry would happily report
// that everything is accounted for while the app was missing a feature.
func fullRegistry(t *testing.T) *bridge.Registry {
	t.Helper()
	db, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "coraflow.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	registry, _ := app.BuildRegistry(app.Deps{Paths: platform.NewPaths(t.TempDir()), DB: db})
	return registry
}

func rendererCommands(t *testing.T) []string {
	t.Helper()

	seen := map[string]bool{}
	for _, path := range rendererCommandFiles {
		source, err := os.ReadFile(path)
		require.NoError(t, err, "the renderer is the authoritative command list; %s must exist", path)

		for _, match := range invokeCall.FindAllStringSubmatch(string(source), -1) {
			seen[match[1]] = true
		}
	}

	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func pendingCommands() map[string]string {
	pending := map[string]string{}
	for phase, names := range notYetPorted {
		for _, name := range names {
			pending[name] = phase
		}
	}
	return pending
}

// The renderer's list is the contract. If this number moves, a command was added or removed on the
// renderer side and this test's expectations need looking at rather than silently adjusting: a new
// feature earns a line in `newSincePort`, and a deleted wrapper has to be explained.
func TestRendererCallsTheExpectedNumberOfCommands(t *testing.T) {
	assert.Len(t, rendererCommands(t), portedCommandCount-len(retiredSincePort)+len(newSincePort),
		"%d ported − %d retired + %d added since the port",
		portedCommandCount, len(retiredSincePort), len(newSincePort))
}

// A retired command is gone in both directions: no wrapper calls it and nothing answers it.
func TestEveryRetiredCommandIsGoneInBothDirections(t *testing.T) {
	registry := fullRegistry(t)
	called := rendererCommands(t)

	for _, name := range retiredSincePort {
		t.Run(name, func(t *testing.T) {
			assert.NotContains(t, called, name, "retired, but a renderer wrapper still calls it")
			_, registered := registry.Lookup(name)
			assert.False(t, registered, "retired, but something still registers it")
		})
	}
}

// `newSincePort` raises the expected total, so a name left in it after its wrapper was deleted
// would hide exactly the drift the count exists to catch. Both directions, for each entry.
func TestEveryCommandAddedSinceThePortIsRealInBothDirections(t *testing.T) {
	registry := fullRegistry(t)
	called := rendererCommands(t)

	for _, name := range newSincePort {
		t.Run(name, func(t *testing.T) {
			assert.Contains(t, called, name, "listed as added since the port, but no renderer wrapper calls it")
			_, registered := registry.Lookup(name)
			assert.True(t, registered, "listed as added since the port, but nothing registers it")
		})
	}
}

// The point of the whole file: nothing the renderer calls may be missing without being accounted
// for, as either deferred or scheduled.
func TestEveryRendererCommandIsRegisteredOrAccountedFor(t *testing.T) {
	registry := fullRegistry(t)
	pending := pendingCommands()

	var unaccounted []string
	for _, name := range rendererCommands(t) {
		if _, registered := registry.Lookup(name); registered {
			continue
		}
		if slices.Contains(deferred, name) {
			continue
		}
		if _, scheduled := pending[name]; scheduled {
			continue
		}
		unaccounted = append(unaccounted, name)
	}

	assert.Empty(t, unaccounted,
		"the renderer calls these and nothing answers them: add the handler, or list it in notYetPorted with its phase")
}

// The other direction. A registered command the renderer never calls is either dead weight or —
// far more likely during a port — a name that was transcribed with a typo, which would otherwise
// only show up as a dead button.
func TestEveryRegisteredCommandIsCalledByTheRenderer(t *testing.T) {
	registry := fullRegistry(t)
	called := rendererCommands(t)

	var orphaned []string
	for _, name := range registry.Names() {
		if !slices.Contains(called, name) {
			orphaned = append(orphaned, name)
		}
	}

	assert.Empty(t, orphaned, "registered but never called by the renderer — a typo, or dead code")
}

// A deferred command must stay unregistered: the renderer branches on the refusal.
func TestDeferredCommandsAreNotRegistered(t *testing.T) {
	registry := fullRegistry(t)

	for _, name := range deferred {
		_, registered := registry.Lookup(name)
		assert.False(t, registered, "%s is deferred (12-debugging.md / gRPC) and must answer 'unknown command'", name)
	}
	assert.Len(t, deferred, 11, "nine debug_* and two api_grpc_*")
}

// The arithmetic that makes the count trustworthy: everything the renderer calls is in exactly one
// of the three buckets, and they add up to what the two lists above say they should.
func TestTheThreeBucketsAccountForEveryCommand(t *testing.T) {
	registry := fullRegistry(t)

	assert.Equal(t, portedCommandCount-len(retiredSincePort)+len(newSincePort),
		registry.Len()+len(deferred)+len(pendingCommands()),
		"registered + deferred + not yet ported must equal what the renderer calls")
}

// Housekeeping, kept now that the map is empty: an entry both registered and listed as pending
// would subtract from the bucket arithmetic twice, so the totals above would agree while a real
// gap sat behind them.
func TestNotYetPortedDoesNotListSomethingAlreadyDone(t *testing.T) {
	registry := fullRegistry(t)

	for name, phase := range pendingCommands() {
		_, registered := registry.Lookup(name)
		assert.False(t, registered, "%s is registered but still listed under %s; remove it from notYetPorted", name, phase)
	}
}

// Phase 2's exit criterion, stated as a test: every feature it covers actually answers.
//
// One name per feature rather than all 61. The exhaustive list was worth keeping while there were
// ten; now the three tests above already catch drift in both directions — a command registered
// that the renderer never calls, and one still listed as pending — so restating every name here
// would only be a second place to update.
func TestPhaseTwoFeaturesAnswer(t *testing.T) {
	registry := fullRegistry(t)

	for feature, command := range map[string]string{
		"app lifecycle":     "reset_app_data",
		"credentials":       "has_github_token",
		"workspaces":        "list_workspaces",
		"projects":          "create_project",
		"settings":          "get_setting",
		"workspace prompts": "get_workspace_prompt",
		"review contexts":   "upsert_review_context",
		"agents":            "list_workspace_agents",
		"MCP servers":       "list_workspace_mcps",
		"skills":            "list_workspace_skills",
		"skill files":       "read_skill_file",
		"chat history":      "list_chat_conversations",
		"job history":       "list_job_history",
		"review runs":       "list_review_runs",
	} {
		t.Run(feature, func(t *testing.T) {
			_, registered := registry.Lookup(command)
			assert.True(t, registered, "%s is not registered", command)
		})
	}

	assert.True(t, registry.Sealed(), "the registry must be sealed before the window opens")
}

// Storage is the only stage that can fail and leave the app running, so what happens then is
// worth pinning in both directions.
//
// The storage-backed commands are simply not registered: the renderer gets `unknown command`
// rather than a nil dereference, and the banner tells the user why. Everything that needs no
// database keeps working — credentials, so "reconnect your account" is still offered, and all of
// git, because a broken install is exactly when someone is trying to get their work out.
func TestADegradedStartUpKeepsWhatNeedsNoDatabase(t *testing.T) {
	registry, _ := app.BuildRegistry(app.Deps{Paths: platform.NewPaths(t.TempDir())})

	for _, name := range []string{
		"reset_app_data", "has_github_token", "set_ado_pat",
		"get_status", "get_working_diff", "list_branches", "commit", "stage_file",
		"diagram_list_documents", "codemap_status", "codemap_flow",
	} {
		_, registered := registry.Lookup(name)
		assert.True(t, registered, "%s needs no database and must survive a failed start-up", name)
	}

	for _, name := range []string{
		"list_workspaces", "get_setting", "list_chat_conversations", "list_review_runs",
		"list_workspace_skills",
	} {
		_, registered := registry.Lookup(name)
		assert.False(t, registered, "%s needs the database and must not be registered without one", name)
	}
}
