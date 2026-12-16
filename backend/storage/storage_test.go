package storage_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gastonlarap-a11y/coraflow/backend/ai"
	"github.com/gastonlarap-a11y/coraflow/backend/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func open(t *testing.T) *storage.DB {
	t.Helper()
	db, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "coraflow.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// objects lists what the live schema actually contains, which is the only thing worth asserting
// about a migration: not that a step ran, but that the result is right.
func objects(t *testing.T, db *storage.DB, kind string) []string {
	t.Helper()
	var names []string
	require.NoError(t, db.Read(t.Context(), func(ctx context.Context, sqlDB *sql.DB) error {
		rows, err := sqlDB.QueryContext(ctx,
			`SELECT name FROM sqlite_master WHERE type = ? AND sql IS NOT NULL
			   AND name NOT LIKE 'sqlite_%' ORDER BY name`, kind)
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				return err
			}
			names = append(names, name)
		}
		return rows.Err()
	}))
	return names
}

func columns(t *testing.T, db *storage.DB, table string) []string {
	t.Helper()
	var names []string
	require.NoError(t, db.Read(t.Context(), func(ctx context.Context, sqlDB *sql.DB) error {
		rows, err := sqlDB.QueryContext(ctx, "PRAGMA table_info("+table+")")
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var (
				cid        int
				name, kind string
				notNull    int
				dflt       sql.NullString
				pk         int
			)
			if err := rows.Scan(&cid, &name, &kind, &notNull, &dflt, &pk); err != nil {
				return err
			}
			names = append(names, name)
		}
		return rows.Err()
	}))
	sort.Strings(names)
	return names
}

// The count measured against a real 2.7.1 database (23 tables, 10 indexes). `03-storage.md` says
// 22/10, which is what this number corrects — the two DBML tables live in Schema.cs but were never
// transcribed into the specification.
func TestSchemaHasTwentySevenTablesAndTwelveIndexes(t *testing.T) {
	db := open(t)

	assert.Len(t, objects(t, db, "table"), 27)
	assert.Len(t, objects(t, db, "index"), 12)
}

func TestSchemaCreatesTheExpectedTables(t *testing.T) {
	db := open(t)

	assert.Equal(t, []string{
		"activity_log", "agent_launch_templates", "agent_pipelines", "agent_task_groups", "agent_task_runs", "agent_tasks", "ai_usage_ceiling", "api_collections", "api_cookies", "api_environments",
		"api_folders", "api_history", "api_requests", "app_settings", "conversation_titles",
		"db_connections", "dbml_layouts", "job_history", "projects", "review_contexts",
		"review_runs", "workspace_agents",
		"workspace_context_folders", "workspace_mcps", "workspace_prompts", "workspace_skills", "workspaces",
	}, objects(t, db, "table"))
}

func TestSchemaCreatesTheExpectedIndexes(t *testing.T) {
	db := open(t)

	assert.Equal(t, []string{
		"idx_activity_log_project", "idx_agent_launch_templates_workspace", "idx_agent_pipelines_workspace", "idx_agent_task_runs_task", "idx_agent_tasks_workspace", "idx_api_cookies_key", "idx_api_folders_parent",
		"idx_api_history_time", "idx_api_requests_parent", "idx_dbml_layouts_key",
		"idx_job_history_project", "idx_review_runs_pr",
	}, objects(t, db, "index"))
}

// The pragmas are per connection, and several behaviours depend on foreign_keys being on for every
// statement. This is what proves SetMaxOpenConns(1) actually kept them in force.
func TestPragmasAreInForce(t *testing.T) {
	db := open(t)

	require.NoError(t, db.Read(t.Context(), func(ctx context.Context, sqlDB *sql.DB) error {
		var journal string
		require.NoError(t, sqlDB.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journal))
		assert.Equal(t, "wal", strings.ToLower(journal))

		var foreignKeys int
		require.NoError(t, sqlDB.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys))
		assert.Equal(t, 1, foreignKeys, "cascade deletes depend on this")

		var synchronous int
		require.NoError(t, sqlDB.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&synchronous))
		assert.Equal(t, 1, synchronous, "NORMAL, SQLite's recommended pairing with WAL")
		return nil
	}))
}

// Running the whole procedure on every launch is the design (STORE-002); this is the assertion
// that it is safe.
func TestMigrationsAreIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "coraflow.db")

	first, err := storage.Open(t.Context(), path)
	require.NoError(t, err)
	before := objects(t, first, "table")
	require.NoError(t, first.Close())

	second, err := storage.Open(t.Context(), path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = second.Close() })

	assert.Equal(t, before, objects(t, second, "table"))
	assert.Len(t, objects(t, second, "index"), 12)

	// The step that converts the 2.x table drops a `review_contexts.project_id` whenever it finds
	// one, which is every start. The project a context is for (REVIEW-057) is therefore kept under
	// another name, and this is what says the second start left it alone.
	assert.Contains(t, columns(t, second, "review_contexts"), "scope_project_id")
	assert.NotContains(t, columns(t, second, "review_contexts"), "project_id")
}

func TestForeignKeysCascade(t *testing.T) {
	db := open(t)
	ctx := t.Context()

	require.NoError(t, db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO workspaces (id, name, created_at) VALUES ('w1', 'Work', '2026-01-01T00:00:00.0000000+00:00')`); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx,
			`INSERT INTO projects (id, workspace_id, name, local_path, created_at)
			 VALUES ('p1', 'w1', 'Repo', '/tmp/repo', '2026-01-01T00:00:00.0000000+00:00')`)
		return err
	}))

	require.NoError(t, db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM workspaces WHERE id = 'w1'`)
		return err
	}))

	require.NoError(t, db.Read(ctx, func(ctx context.Context, sqlDB *sql.DB) error {
		var count int
		require.NoError(t, sqlDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM projects`).Scan(&count))
		assert.Equal(t, 0, count, "deleting a workspace must take its projects with it")
		return nil
	}))
}

// Stored timestamps are TEXT and are ordered as strings. A format with a different number of
// fractional digits, or a `Z` instead of `+00:00`, sorts into the wrong place against every row
// 2.x wrote — and nothing fails, the list just comes back strange.
func TestTimestampFormatMatchesWhatTwoPointXWrote(t *testing.T) {
	at := time.Date(2026, 9, 17, 14, 30, 5, 123456700, time.UTC)

	got := storage.FixedClock{At: at}.Now()

	assert.Equal(t, "2026-09-17T14:30:05.1234567+00:00", got)
	assert.Regexp(t, regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{7}\+00:00$`), got)
	assert.NotContains(t, got, "Z")
}

func TestSystemClockIsUTCAndSortsAsAString(t *testing.T) {
	first := storage.SystemClock{}.Now()
	time.Sleep(2 * time.Millisecond)
	second := storage.SystemClock{}.Now()

	assert.Len(t, first, len("2026-09-17T14:30:05.1234567+00:00"))
	assert.Less(t, first, second, "later must sort after earlier as plain strings")
}

// Write must roll back on error, or a failed command leaves half its work behind.
func TestWriteRollsBackOnError(t *testing.T) {
	db := open(t)
	ctx := t.Context()

	err := db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO workspaces (id, name, created_at) VALUES ('w1', 'Work', 'now')`); err != nil {
			return err
		}
		return assert.AnError
	})

	require.ErrorIs(t, err, assert.AnError)
	require.NoError(t, db.Read(ctx, func(ctx context.Context, sqlDB *sql.DB) error {
		var count int
		require.NoError(t, sqlDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM workspaces`).Scan(&count))
		assert.Equal(t, 0, count)
		return nil
	}))
}

// bridge.Invoke recovers panics, so the process survives one — which means the *next* command
// would find the single connection inside an open transaction if this did not roll back.
func TestWriteRollsBackOnPanicAndLeavesTheConnectionUsable(t *testing.T) {
	db := open(t)
	ctx := t.Context()

	assert.Panics(t, func() {
		_ = db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO workspaces (id, name, created_at) VALUES ('w1', 'Work', 'now')`); err != nil {
				return err
			}
			panic("a handler blew up mid-transaction")
		})
	})

	require.NoError(t, db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO workspaces (id, name, created_at) VALUES ('w2', 'Other', 'now')`)
		return err
	}))

	require.NoError(t, db.Read(ctx, func(ctx context.Context, sqlDB *sql.DB) error {
		var ids []string
		rows, err := sqlDB.QueryContext(ctx, `SELECT id FROM workspaces ORDER BY id`)
		require.NoError(t, err)
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var id string
			require.NoError(t, rows.Scan(&id))
			ids = append(ids, id)
		}
		assert.Equal(t, []string{"w2"}, ids, "the panicking transaction must have left nothing")
		return rows.Err()
	}))
}

// One connection behind one mutex. Run with -race, this is what proves the serialisation holds.
func TestConcurrentReadsAndWritesAreSerialised(t *testing.T) {
	db := open(t)
	ctx := t.Context()

	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			id := string(rune('a' + i%26))
			_ = db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx,
					`INSERT OR IGNORE INTO workspaces (id, name, created_at) VALUES (?, ?, 'now')`, id, id)
				return err
			})
		})
		wg.Go(func() {
			_ = db.Read(ctx, func(ctx context.Context, sqlDB *sql.DB) error {
				var count int
				return sqlDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM workspaces`).Scan(&count)
			})
		})
	}
	wg.Wait()
}

func TestClosedDatabaseIsReportedRatherThanPanicking(t *testing.T) {
	db, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "coraflow.db"))
	require.NoError(t, err)
	require.NoError(t, db.Close())
	assert.NoError(t, db.Close(), "closing twice is what a shutdown race looks like")

	assert.ErrorIs(t, db.Read(t.Context(), func(context.Context, *sql.DB) error { return nil }), storage.ErrClosed)
	assert.ErrorIs(t, db.Write(t.Context(), func(context.Context, *sql.Tx) error { return nil }), storage.ErrClosed)
}

// ---- the backfill ----------------------------------------------------------------------------

func promptOf(t *testing.T, db *storage.DB, workspaceID, kind string) string {
	t.Helper()
	var content string
	require.NoError(t, db.Read(t.Context(), func(ctx context.Context, sqlDB *sql.DB) error {
		return sqlDB.QueryRowContext(ctx,
			`SELECT content FROM workspace_prompts WHERE workspace_id = ? AND kind = ?`,
			workspaceID, kind).Scan(&content)
	}))
	return content
}

func TestBackfillSeedsBothPromptsForEveryWorkspace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "coraflow.db")
	db, err := storage.Open(t.Context(), path)
	require.NoError(t, err)

	require.NoError(t, db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO workspaces (id, name, created_at) VALUES ('w1', 'Work', 'now')`)
		return err
	}))
	require.NoError(t, db.Close())

	// The workspace existed before this launch, so the backfill is what has to notice it.
	reopened, err := storage.Open(t.Context(), path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = reopened.Close() })

	assert.Equal(t, ai.Prompt(ai.PromptPRReviewStandard), promptOf(t, reopened, "w1", "review_standard"))
	assert.Equal(t, ai.Prompt(ai.PromptPRDescription), promptOf(t, reopened, "w1", "pr_description"))
}

// The point of SeededPromptHistory: an improvement to a built-in default must reach the people who
// never edited it, and must never touch the people who did.
func TestBackfillNeverOverwritesTheUsersOwnText(t *testing.T) {
	path := filepath.Join(t.TempDir(), "coraflow.db")
	db, err := storage.Open(t.Context(), path)
	require.NoError(t, err)

	require.NoError(t, db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO workspaces (id, name, created_at) VALUES ('w1', 'Work', 'now')`); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx,
			`INSERT INTO workspace_prompts (workspace_id, kind, content, updated_at)
			 VALUES ('w1', 'review_standard', 'my own review methodology', 'now')`)
		return err
	}))
	require.NoError(t, db.Close())

	reopened, err := storage.Open(t.Context(), path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = reopened.Close() })

	assert.Equal(t, "my own review methodology", promptOf(t, reopened, "w1", "review_standard"))
}

// A workspace created before the api_* tables were workspace-scoped needs a Globals row; without
// one the environment picker has a hole it cannot fill.
func TestEveryWorkspaceGetsExactlyOneGlobalsEnvironment(t *testing.T) {
	path := filepath.Join(t.TempDir(), "coraflow.db")
	db, err := storage.Open(t.Context(), path)
	require.NoError(t, err)

	require.NoError(t, db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO workspaces (id, name, created_at) VALUES ('w1', 'A', 'now'), ('w2', 'B', 'now')`)
		return err
	}))
	require.NoError(t, db.Close())

	reopened, err := storage.Open(t.Context(), path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = reopened.Close() })

	require.NoError(t, reopened.Read(t.Context(), func(ctx context.Context, sqlDB *sql.DB) error {
		for _, workspace := range []string{"w1", "w2"} {
			var count int
			require.NoError(t, sqlDB.QueryRowContext(ctx,
				`SELECT COUNT(*) FROM api_environments WHERE workspace_id = ? AND is_global = 1`,
				workspace).Scan(&count))
			assert.Equal(t, 1, count, workspace)
		}
		return nil
	}))

	// And running again must not add a second one.
	require.NoError(t, reopened.Close())
	third, err := storage.Open(t.Context(), path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = third.Close() })

	require.NoError(t, third.Read(t.Context(), func(ctx context.Context, sqlDB *sql.DB) error {
		var count int
		require.NoError(t, sqlDB.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM api_environments WHERE is_global = 1`).Scan(&count))
		assert.Equal(t, 2, count, "one per workspace, not one per launch")
		return nil
	}))
}

// A database from before pipelines has the two agent tables without what they keep on them; the
// batch's CREATE IF NOT EXISTS does not touch a table that exists, so a guarded step must.
func TestADatabaseFromBeforePipelinesGainsTheirColumns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "coraflow.db")
	before, err := storage.Open(t.Context(), path)
	require.NoError(t, err)
	require.NoError(t, before.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		for _, statement := range []string{
			`ALTER TABLE agent_tasks DROP COLUMN pipeline`,
			`ALTER TABLE agent_tasks DROP COLUMN pipeline_state`,
			`ALTER TABLE agent_tasks DROP COLUMN group_id`,
			`ALTER TABLE agent_tasks DROP COLUMN launch`,
			`ALTER TABLE agent_task_runs DROP COLUMN base`,
			`ALTER TABLE agent_task_runs DROP COLUMN activity`,
		} {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return err
			}
		}
		return nil
	}))
	require.NotContains(t, columns(t, before, "agent_tasks"), "pipeline")
	require.NoError(t, before.Close())

	after, err := storage.Open(t.Context(), path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = after.Close() })

	assert.Subset(t, columns(t, after, "agent_tasks"), []string{"group_id", "launch", "pipeline", "pipeline_state"})
	assert.Subset(t, columns(t, after, "agent_task_runs"), []string{"activity", "base"})
}

// TASK-034: a database from before a turn could be asked for an effort gains the two columns, and
// what is in it reads as the engine's own default — which is what every turn before this ran at.
func TestADatabaseFromBeforeEffortGainsItsColumns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "coraflow.db")
	before, err := storage.Open(t.Context(), path)
	require.NoError(t, err)
	require.NoError(t, before.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		for _, statement := range []string{
			`ALTER TABLE workspace_agents DROP COLUMN effort`,
			`ALTER TABLE agent_task_runs DROP COLUMN effort`,
			`INSERT INTO workspaces (id, name, created_at) VALUES ('w1', 'Work', 'now')`,
			`INSERT INTO workspace_agents (id, workspace_id, name, created_at) VALUES ('a1', 'w1', 'Reviewer', 'now')`,
		} {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return err
			}
		}
		return nil
	}))
	require.NotContains(t, columns(t, before, "workspace_agents"), "effort")
	require.NotContains(t, columns(t, before, "agent_task_runs"), "effort")
	require.NoError(t, before.Close())

	after, err := storage.Open(t.Context(), path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = after.Close() })

	assert.Contains(t, columns(t, after, "workspace_agents"), "effort")
	assert.Contains(t, columns(t, after, "agent_task_runs"), "effort")

	var effort string
	require.NoError(t, after.Read(t.Context(), func(ctx context.Context, db *sql.DB) error {
		return db.QueryRowContext(ctx, `SELECT effort FROM workspace_agents WHERE id = 'a1'`).Scan(&effort)
	}))
	assert.Empty(t, effort, "an agent that was there keeps the engine's default")
}

// TASK-041: a database from before a turn kept what the person said gains the column, and the
// turns in it read as begun by nobody — what they were told stays where it was, in their prompt.
func TestADatabaseFromBeforeATurnKeptWhatWasSaidGainsItsColumn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "coraflow.db")
	before, err := storage.Open(t.Context(), path)
	require.NoError(t, err)
	require.NoError(t, before.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		for _, statement := range []string{
			`ALTER TABLE agent_task_runs DROP COLUMN message`,
			`INSERT INTO workspaces (id, name, created_at) VALUES ('w1', 'Work', 'now')`,
			`INSERT INTO agent_tasks (id, workspace_id, title, created_at, updated_at) VALUES ('t1', 'w1', 'Export', 'now', 'now')`,
			`INSERT INTO agent_task_runs (id, task_id, state, prompt, started_at) VALUES ('r1', 't1', 'done', 'Use CSV.', 'now')`,
		} {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return err
			}
		}
		return nil
	}))
	require.NotContains(t, columns(t, before, "agent_task_runs"), "message")
	require.NoError(t, before.Close())

	after, err := storage.Open(t.Context(), path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = after.Close() })

	assert.Contains(t, columns(t, after, "agent_task_runs"), "message")
	var message, prompt string
	require.NoError(t, after.Read(t.Context(), func(ctx context.Context, db *sql.DB) error {
		return db.QueryRowContext(ctx, `SELECT message, prompt FROM agent_task_runs WHERE id = 'r1'`).Scan(&message, &prompt)
	}))
	assert.Empty(t, message)
	assert.Equal(t, "Use CSV.", prompt)
}

// ---- the real 2.7.1 database (§5.2) -----------------------------------------------------------

// The drop-in proof. Opening a real 2.7.1 database with the Go layer must leave its schema
// untouched — every migration guard has to recognise that it already ran.
//
// Env-gated because it needs a real database: set CORAFLOW_TEST_DB to a *copy* of one. It is
// never pointed at a live install, which is why the variable takes a path instead of defaulting
// to ~/CodeFlow.
func TestOpeningARealTwoSevenOneDatabaseChangesNothing(t *testing.T) {
	source := os.Getenv("CORAFLOW_TEST_DB")
	if source == "" {
		t.Skip("set CORAFLOW_TEST_DB to a copy of a real 2.7.1 codeflow.db")
	}

	// The -wal and -shm siblings travel with it, and that is not a detail. A live 2.7.x install
	// keeps a great deal in the write-ahead log — on the database this was first run against, the
	// bare .db file did not even contain the `workspaces` table. Copying without them tests an
	// almost-empty database and proves nothing.
	path := filepath.Join(t.TempDir(), "coraflow.db")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		data, err := os.ReadFile(source + suffix)
		if err != nil {
			if suffix == "" {
				require.NoError(t, err, "the database itself must exist")
			}
			continue // a checkpointed database has no sidecar, which is fine
		}
		require.NoError(t, os.WriteFile(path+suffix, data, 0o600))
	}

	db, err := storage.Open(t.Context(), path)
	require.NoError(t, err, "a real 2.7.1 database must open")
	t.Cleanup(func() { _ = db.Close() })

	assert.Len(t, objects(t, db, "table"), 23, "no table added or dropped")
	assert.Len(t, objects(t, db, "index"), 10, "no index added or dropped")

	// The columns that arrived through ALTER in 2.x must all still be there, whatever order they
	// sit in.
	assert.Subset(t, columns(t, db, "activity_log"),
		[]string{"engine_session_id", "engine_version", "is_error", "model", "provider", "response_time_ms", "session_id", "trace"})
	assert.Subset(t, columns(t, db, "workspaces"),
		[]string{"ado_org", "ado_project", "git_email", "git_name"})
	assert.Subset(t, columns(t, db, "projects"),
		[]string{"fetch_on_open", "github_host", "github_owner", "github_repo"})

	require.NoError(t, db.Read(t.Context(), func(ctx context.Context, sqlDB *sql.DB) error {
		var result string
		require.NoError(t, sqlDB.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&result))
		assert.Equal(t, "ok", result)
		return nil
	}))
}

// STORE-025: what the work items kept is gone after the next launch — their three tables, the
// board a workspace's tickets came from, the ticket review's methodology and its settings — and
// nothing else is touched.
func TestTheWorkItemsAreDroppedFromADatabaseThatHadThem(t *testing.T) {
	path := filepath.Join(t.TempDir(), "coraflow.db")
	db, err := storage.Open(t.Context(), path)
	require.NoError(t, err)

	// A database as 3.45 left it.
	require.NoError(t, db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		for _, statement := range []string{
			`ALTER TABLE workspaces ADD COLUMN ado_org TEXT`,
			`ALTER TABLE workspaces ADD COLUMN ado_project TEXT`,
			`INSERT INTO workspaces (id, name, created_at, ado_org, ado_project) VALUES ('w1', 'Work', 'now', 'acme', 'Pagos')`,
			`INSERT INTO projects (id, workspace_id, name, local_path, created_at) VALUES ('p1', 'w1', 'repo', '/tmp/repo', 'now')`,
			`CREATE TABLE tickets (id TEXT PRIMARY KEY, title TEXT NOT NULL)`,
			`CREATE UNIQUE INDEX idx_tickets_identity ON tickets (title)`,
			`CREATE TABLE ticket_links (project_id TEXT NOT NULL, branch TEXT NOT NULL,
				ticket_id TEXT NOT NULL REFERENCES tickets(id) ON DELETE CASCADE, PRIMARY KEY (project_id, branch))`,
			`CREATE TABLE ticket_review_runs (id TEXT PRIMARY KEY,
				ticket_id TEXT NOT NULL REFERENCES tickets(id) ON DELETE CASCADE)`,
			`INSERT INTO tickets (id, title) VALUES ('t1', 'Exportar')`,
			`INSERT INTO ticket_links (project_id, branch, ticket_id) VALUES ('p1', 'main', 't1')`,
			`INSERT INTO ticket_review_runs (id, ticket_id) VALUES ('r1', 't1')`,
			`INSERT INTO workspace_prompts (workspace_id, kind, content, updated_at) VALUES ('w1', 'ticket_review_standard', 'x', 'now')`,
			`INSERT INTO app_settings (key, value) VALUES ('tickets_root_dir', '/tmp/t'),
				('ai_provider_ticket_review', 'claude'), ('claude_ticket_review_model', 'opus'),
				('ai_provider_review', 'claude')`,
			`INSERT INTO job_history (id, project_id, kind, label, status, created_at) VALUES
				('j1', 'p1', 'ticket-review', 'AB#1', 'done', 'now'),
				('j2', 'p1', 'analyze-changes', 'Análisis', 'done', 'now')`,
		} {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("%s: %w", statement, err)
			}
		}
		return nil
	}))
	require.NoError(t, db.Close())

	reopened, err := storage.Open(t.Context(), path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = reopened.Close() })

	tables := objects(t, reopened, "table")
	for _, table := range []string{"tickets", "ticket_links", "ticket_review_runs"} {
		assert.NotContains(t, tables, table)
	}
	assert.NotContains(t, objects(t, reopened, "index"), "idx_tickets_identity")

	require.NoError(t, reopened.Read(t.Context(), func(ctx context.Context, sqlDB *sql.DB) error {
		var columns, prompts, settings, projects int
		var jobs []string
		require.NoError(t, sqlDB.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM pragma_table_info('workspaces') WHERE name IN ('ado_org', 'ado_project')`).Scan(&columns))
		require.NoError(t, sqlDB.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM workspace_prompts WHERE kind = 'ticket_review_standard'`).Scan(&prompts))
		require.NoError(t, sqlDB.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM app_settings WHERE key IN ('tickets_root_dir', 'ai_provider_ticket_review', 'claude_ticket_review_model')`).Scan(&settings))
		require.NoError(t, sqlDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM projects WHERE id = 'p1'`).Scan(&projects))
		assert.Zero(t, columns)
		assert.Zero(t, prompts)
		assert.Zero(t, settings)
		assert.Equal(t, 1, projects, "the project the link pointed at stays")

		rows, err := sqlDB.QueryContext(ctx, `SELECT id FROM job_history ORDER BY id`)
		require.NoError(t, err)
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var id string
			require.NoError(t, rows.Scan(&id))
			jobs = append(jobs, id)
		}
		require.NoError(t, rows.Err())
		assert.Equal(t, []string{"j2"}, jobs, "a ticket review leaves the history; an analysis stays")

		var review string
		require.NoError(t, sqlDB.QueryRowContext(ctx,
			`SELECT value FROM app_settings WHERE key = 'ai_provider_review'`).Scan(&review))
		assert.Equal(t, "claude", review, "a setting of another task stays")
		return nil
	}))
}

// DBB-002: a connection saved before the table browser existed starts out read-only, and a fresh
// database declares the column too.
func TestASavedConnectionBecomesReadOnlyWhenTheColumnArrives(t *testing.T) {
	path := filepath.Join(t.TempDir(), "coraflow.db")

	// A database as 4.0 left it: db_connections without read_only, holding one connection.
	raw, err := sql.Open("sqlite", "file:"+path)
	require.NoError(t, err)
	_, err = raw.ExecContext(t.Context(), `CREATE TABLE db_connections (
		id TEXT PRIMARY KEY, name TEXT NOT NULL, driver TEXT NOT NULL, host TEXT, port INTEGER,
		database TEXT, username TEXT, file_path TEXT, use_tls INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`)
	require.NoError(t, err)
	_, err = raw.ExecContext(t.Context(), `INSERT INTO db_connections (id, name, driver, created_at, updated_at)
		VALUES ('c1', 'staging', 'postgres', 'now', 'now')`)
	require.NoError(t, err)
	require.NoError(t, raw.Close())

	db, err := storage.Open(t.Context(), path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	require.NoError(t, db.Read(t.Context(), func(ctx context.Context, sqlDB *sql.DB) error {
		var readOnly int
		require.NoError(t, sqlDB.QueryRowContext(ctx, `SELECT read_only FROM db_connections WHERE id = 'c1'`).Scan(&readOnly))
		assert.Equal(t, 1, readOnly)
		return nil
	}))

	fresh, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "fresh.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = fresh.Close() })
	assert.Contains(t, columns(t, fresh, "db_connections"), "read_only")
}

// DBML-023: connections used to belong to the machine. Opening a database from then gives each the
// oldest workspace; with no workspace yet they keep none, and the next launch that has one gives it.
func TestASavedConnectionGoesToTheOldestWorkspaceWhenTheColumnArrives(t *testing.T) {
	path := filepath.Join(t.TempDir(), "coraflow.db")

	// A database as 4.3 left it: db_connections with read_only and no workspace_id.
	raw, err := sql.Open("sqlite", "file:"+path)
	require.NoError(t, err)
	_, err = raw.ExecContext(t.Context(), `CREATE TABLE db_connections (
		id TEXT PRIMARY KEY, name TEXT NOT NULL, driver TEXT NOT NULL, host TEXT, port INTEGER,
		database TEXT, username TEXT, file_path TEXT, use_tls INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL, updated_at TEXT NOT NULL, read_only INTEGER NOT NULL DEFAULT 1)`)
	require.NoError(t, err)
	_, err = raw.ExecContext(t.Context(), `INSERT INTO db_connections (id, name, driver, created_at, updated_at)
		VALUES ('c1', 'qa', 'iris', 'now', 'now')`)
	require.NoError(t, err)
	require.NoError(t, raw.Close())

	workspaceOf := func(db *storage.DB) sql.NullString {
		var workspace sql.NullString
		require.NoError(t, db.Read(t.Context(), func(ctx context.Context, sqlDB *sql.DB) error {
			return sqlDB.QueryRowContext(ctx, `SELECT workspace_id FROM db_connections WHERE id = 'c1'`).Scan(&workspace)
		}))
		return workspace
	}

	// No workspace yet: the row keeps none, and is not lost.
	db, err := storage.Open(t.Context(), path)
	require.NoError(t, err)
	assert.False(t, workspaceOf(db).Valid)
	require.NoError(t, db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		// Inserted newest first, so the order the step picks by is the app's, not the insert's.
		_, err := tx.ExecContext(ctx, `INSERT INTO workspaces (id, name, sort_order, created_at) VALUES
			('w-new', 'achs', 0, '2026-12-01T00:00:00Z'),
			('w-old', 'Flow', 0, '2026-07-29T00:00:00Z')`)
		return err
	}))
	require.NoError(t, db.Close())

	again, err := storage.Open(t.Context(), path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = again.Close() })
	assert.Equal(t, sql.NullString{String: "w-old", Valid: true}, workspaceOf(again))

	fresh, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "fresh.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = fresh.Close() })
	assert.Contains(t, columns(t, fresh, "db_connections"), "workspace_id")
}

// DBB-015: a connection saved before schemas could be picked reads every schema ('[]').
func TestASavedConnectionReadsEverySchemaWhenTheColumnArrives(t *testing.T) {
	path := filepath.Join(t.TempDir(), "coraflow.db")

	// A database as 4.5 left it: db_connections with read_only and workspace_id, no schemas.
	raw, err := sql.Open("sqlite", "file:"+path)
	require.NoError(t, err)
	_, err = raw.ExecContext(t.Context(), `CREATE TABLE db_connections (
		id TEXT PRIMARY KEY, name TEXT NOT NULL, driver TEXT NOT NULL, host TEXT, port INTEGER,
		database TEXT, username TEXT, file_path TEXT, use_tls INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL, updated_at TEXT NOT NULL, read_only INTEGER NOT NULL DEFAULT 1,
		workspace_id TEXT)`)
	require.NoError(t, err)
	_, err = raw.ExecContext(t.Context(), `INSERT INTO db_connections (id, name, driver, created_at, updated_at)
		VALUES ('c1', 'qa', 'iris', 'now', 'now')`)
	require.NoError(t, err)
	require.NoError(t, raw.Close())

	db, err := storage.Open(t.Context(), path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	var schemas string
	require.NoError(t, db.Read(t.Context(), func(ctx context.Context, sqlDB *sql.DB) error {
		return sqlDB.QueryRowContext(ctx, `SELECT schemas FROM db_connections WHERE id = 'c1'`).Scan(&schemas)
	}))
	assert.Equal(t, "[]", schemas)

	fresh, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "fresh.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = fresh.Close() })
	assert.Contains(t, columns(t, fresh, "db_connections"), "schemas")
}
