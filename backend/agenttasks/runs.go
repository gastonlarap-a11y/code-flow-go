package agenttasks

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// RunState is where one unattended turn stands (TASK-005).
type RunState string

// The five states. `queued` is a turn waiting for a slot (TASK-007).
const (
	RunQueued  RunState = "queued"
	RunRunning RunState = "running"
	RunDone    RunState = "done"
	RunFailed  RunState = "failed"
	RunStopped RunState = "stopped"
)

// live reports whether the turn has not ended yet.
func (s RunState) live() bool { return s == RunQueued || s == RunRunning }

// Run is one unattended turn of an agent on a task, as the renderer reads it.
type Run struct {
	ID     string   `json:"id"`
	TaskID string   `json:"task_id"`
	State  RunState `json:"state"`
	// Step is the pipeline step the turn belonged to; empty outside a pipeline.
	Step     string `json:"step"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	// Effort is the reasoning effort the turn ran at (TASK-034): the one asked for while it is
	// queued, and once it has run the one its engine was handed — "" for the engine's default.
	Effort string `json:"effort"`
	// SessionID is the engine's conversation, to continue it from — here or in a console.
	SessionID string `json:"session_id"`
	RepoPath  string `json:"repo_path"`
	// WorkPath is where the agent worked: a worktree of its own, or the project's folder.
	WorkPath string `json:"work_path"`
	// Branch is the worktree's branch; empty when the turn ran in the project's folder.
	Branch string `json:"branch"`
	// Base is the commit the worktree was made from; empty when the turn ran in the project's folder.
	Base   string `json:"base"`
	Prompt string `json:"prompt"`
	// Message is what the person said that began this turn (TASK-041): their answers to a step's
	// questions, the changes they asked of a plan, what they wrote on going on. "" for a turn begun
	// by the run itself — a first turn, a next step, work sent back by a review — and for every turn
	// from before 3.39.0. Prompt holds it too, among what the step is told around it.
	Message string `json:"message"`
	Text    string `json:"text"`
	Error   string `json:"error"`
	// The usage is null when the engine reported none.
	BilledTokens *int64   `json:"billed_tokens"`
	CachedTokens *int64   `json:"cached_tokens"`
	CostUSD      *float64 `json:"cost_usd"`
	// Activity is the tools the turn called and where it read (TASK-029); null when the engine
	// named none, and for a turn that has not ended.
	Activity  *Activity `json:"activity"`
	StartedAt string    `json:"started_at"`
	EndedAt   string    `json:"ended_at"`
}

// ErrRunNotFound is returned when a run a command names does not exist.
var ErrRunNotFound = errors.New("agent run not found")

const runColumns = `id, task_id, state, step, provider, model, effort, session_id, repo_path, work_path, branch,
	base, prompt, message, text, error, billed_tokens, cached_tokens, cost_usd, activity, started_at, ended_at`

type scanner interface{ Scan(dest ...any) error }

func scanRun(row scanner) (Run, error) {
	var run Run
	var activity string
	err := row.Scan(&run.ID, &run.TaskID, &run.State, &run.Step, &run.Provider, &run.Model, &run.Effort, &run.SessionID,
		&run.RepoPath, &run.WorkPath, &run.Branch, &run.Base, &run.Prompt, &run.Message, &run.Text, &run.Error,
		&run.BilledTokens, &run.CachedTokens, &run.CostUSD, &activity, &run.StartedAt, &run.EndedAt)
	run.Activity = decodeActivity(activity)
	return run, err
}

// Runs returns a task's turns, oldest first.
func (s *Store) Runs(ctx context.Context, taskID string) ([]Run, error) {
	out := make([]Run, 0, 4)
	err := s.db.Read(ctx, func(ctx context.Context, db *sql.DB) error {
		rows, err := db.QueryContext(ctx,
			`SELECT `+runColumns+` FROM agent_task_runs WHERE task_id = ? ORDER BY started_at, rowid`, taskID)
		if err != nil {
			return fmt.Errorf("list agent runs: %w", err)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			run, err := scanRun(rows)
			if err != nil {
				return fmt.Errorf("scan agent run: %w", err)
			}
			out = append(out, run)
		}
		return rows.Err()
	})
	return out, err
}

// BeginRun records a turn that is about to start, and answers it with its id and start time.
func (s *Store) BeginRun(ctx context.Context, run Run) (Run, error) {
	run.ID = uuid.NewString()
	run.StartedAt = s.clock.Now()
	run.EndedAt = ""
	err := s.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO agent_task_runs (`+runColumns+`)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			run.ID, run.TaskID, run.State, run.Step, run.Provider, run.Model, run.Effort, run.SessionID,
			run.RepoPath, run.WorkPath, run.Branch, run.Base, run.Prompt, run.Message, run.Text, run.Error,
			run.BilledTokens, run.CachedTokens, run.CostUSD, encodeActivity(run.Activity), run.StartedAt, run.EndedAt)
		if err != nil {
			return fmt.Errorf("record agent run: %w", err)
		}
		return nil
	})
	return run, err
}

// UpdateRun replaces what a turn's row says. A turn that is no longer live is stamped with when it
// ended, once.
func (s *Store) UpdateRun(ctx context.Context, run Run) (Run, error) {
	if !run.State.live() && run.EndedAt == "" {
		run.EndedAt = s.clock.Now()
	}
	err := s.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `
			UPDATE agent_task_runs
			   SET state = ?, provider = ?, model = ?, effort = ?, session_id = ?, work_path = ?, branch = ?, text = ?,
			       error = ?, billed_tokens = ?, cached_tokens = ?, cost_usd = ?, activity = ?, ended_at = ?
			 WHERE id = ?`,
			run.State, run.Provider, run.Model, run.Effort, run.SessionID, run.WorkPath, run.Branch, run.Text,
			run.Error, run.BilledTokens, run.CachedTokens, run.CostUSD, encodeActivity(run.Activity), run.EndedAt, run.ID)
		if err != nil {
			return fmt.Errorf("update agent run: %w", err)
		}
		if changed, err := result.RowsAffected(); err != nil {
			return fmt.Errorf("update agent run: %w", err)
		} else if changed == 0 {
			// The task was deleted while its turn ran: there is nothing left to say it to.
			return ErrRunNotFound
		}
		return nil
	})
	return run, err
}

// WorkingAlongside counts the other tasks with a turn going in the same repository — any checkout
// of it — right now.
func (s *Store) WorkingAlongside(ctx context.Context, repo, taskID string) (int, error) {
	var others int
	err := s.db.Read(ctx, func(ctx context.Context, db *sql.DB) error {
		return db.QueryRowContext(ctx, `
			SELECT COUNT(DISTINCT task_id)
			  FROM agent_task_runs
			 WHERE state = ? AND repo_path = ? AND task_id <> ?`, RunRunning, repo, taskID).Scan(&others)
	})
	if err != nil {
		return 0, fmt.Errorf("count agents working alongside: %w", err)
	}
	return others, nil
}

// CloseAbandoned is AbandonRuns for start-up, where there is no call to inherit a context from and
// nobody to report to: a failure costs a card that says "running" until it is started again.
func (s *Store) CloseAbandoned() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, _ = s.AbandonRuns(ctx)
}

// AbandonRuns closes every turn still marked live, and answers how many there were.
//
// Called once at start-up: no turn outlives the application, so a row that says otherwise belongs
// to a process that died with the last one.
func (s *Store) AbandonRuns(ctx context.Context) (int64, error) {
	var abandoned int64
	err := s.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `
			UPDATE agent_task_runs
			   SET state = ?, error = ?, ended_at = ?
			 WHERE state IN (?, ?)`,
			RunStopped, "CodeFlow was closed while this turn ran", s.clock.Now(), RunQueued, RunRunning)
		if err != nil {
			return fmt.Errorf("close abandoned agent runs: %w", err)
		}
		if abandoned, err = result.RowsAffected(); err != nil {
			return err
		}
		// A pipeline or a team that was mid-way is halted, not running: nothing is carrying it
		// on, and halted is what lets the person go on with it (TASK-009, TASK-014).
		_, err = tx.ExecContext(ctx, `
			UPDATE agent_tasks
			   SET pipeline_state = json_set(pipeline_state, '$.state', ?, '$.note', ?)
			 WHERE pipeline_state <> '' AND json_valid(pipeline_state)
			   AND json_extract(pipeline_state, '$.state') = ?`,
			ProgressHalted, "CodeFlow was closed while this ran", ProgressRunning)
		if err != nil {
			return fmt.Errorf("halt abandoned pipelines: %w", err)
		}
		return nil
	})
	return abandoned, err
}

// attachRuns fills in each task's latest turn and what all of its turns spent.
//
// Only those tasks' rows are read, and of each task only its latest whole: a turn's row holds its
// prompt and its answer — a review's is a whole diff — and this runs for one task every time a
// turn changes state. It used to read every turn of the task's workspace to keep one.
func attachRuns(ctx context.Context, db *sql.DB, tasks []Task) error {
	if len(tasks) == 0 {
		return nil
	}
	byID := make(map[string]*Task, len(tasks))
	ids := make([]string, 0, len(tasks))
	for i := range tasks {
		byID[tasks[i].ID] = &tasks[i]
		ids = append(ids, tasks[i].ID)
	}
	// One parameter however many tasks there are: a list of ids has no bound a statement's
	// placeholders would hold it to.
	wanted, err := json.Marshal(ids)
	if err != nil {
		return fmt.Errorf("list agent runs: %w", err)
	}

	if err := attachSpend(ctx, db, string(wanted), byID); err != nil {
		return err
	}

	// The latest is the last by start, and by insertion among those that started together.
	rows, err := db.QueryContext(ctx, `
		SELECT `+runColumns+`
		  FROM agent_task_runs AS run
		 WHERE run.task_id IN (SELECT value FROM json_each(?))
		   AND run.rowid = (SELECT latest.rowid
		                      FROM agent_task_runs AS latest
		                     WHERE latest.task_id = run.task_id
		                     ORDER BY latest.started_at DESC, latest.rowid DESC
		                     LIMIT 1)`, string(wanted))
	if err != nil {
		return fmt.Errorf("list agent runs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			return fmt.Errorf("scan agent run: %w", err)
		}
		if task, found := byID[run.TaskID]; found {
			task.Run = &run
		}
	}
	return rows.Err()
}

// attachSpend adds up what every turn of each task spent. A turn whose engine reported no usage
// adds nothing: it is not a free one (TASK-005).
func attachSpend(ctx context.Context, db *sql.DB, wanted string, byID map[string]*Task) error {
	rows, err := db.QueryContext(ctx, `
		SELECT task_id, COALESCE(SUM(billed_tokens), 0), COALESCE(SUM(cost_usd), 0)
		  FROM agent_task_runs
		 WHERE task_id IN (SELECT value FROM json_each(?))
		 GROUP BY task_id`, wanted)
	if err != nil {
		return fmt.Errorf("sum agent runs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var taskID string
		var tokens int64
		var usd float64
		if err := rows.Scan(&taskID, &tokens, &usd); err != nil {
			return fmt.Errorf("scan agent runs' spend: %w", err)
		}
		if task, found := byID[taskID]; found {
			task.SpentTokens, task.SpentUSD = tokens, usd
		}
	}
	return rows.Err()
}
