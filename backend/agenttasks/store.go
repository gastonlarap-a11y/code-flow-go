// Package agenttasks keeps what the user has asked agents to do (23-agent-tasks.md): a goal, the
// console working on it and where it stands on the board.
//
// It stores and nothing else. A task's live half — running, or waiting on the person — belongs to
// its console and is read there (AGT-004, AGT-021, AGT-022); this package holds only what has to
// outlive the console.
package agenttasks

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/gastonlarap-a11y/code-flow/backend/storage"
)

// Status is where a task stands, as far as the database knows (TASK-001).
type Status string

// The four stored statuses. "Running" and "needs you" are not among them: they are what an active
// task's console says while it lives.
const (
	StatusPending Status = "pending"
	StatusActive  Status = "active"
	StatusReview  Status = "review"
	StatusDone    Status = "done"
)

func (s Status) valid() bool {
	switch s {
	case StatusPending, StatusActive, StatusReview, StatusDone:
		return true
	}
	return false
}

const (
	// titleLimit and goalLimit bound what a task holds, in bytes. A title is a card's heading; a
	// goal is typed onto an agent's command line as its opening prompt (AGT-020).
	titleLimit = 200
	goalLimit  = 8000
	// resultLimit is a little over what an agent may say in one declaration (AGT-022).
	resultLimit = 1000
)

// Task is one row, as the renderer reads and writes it.
type Task struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	// ProjectID is null once the project is gone: the task stays, and says so.
	ProjectID *string `json:"project_id"`
	Title     string  `json:"title"`
	Goal      string  `json:"goal"`
	Status    Status  `json:"status"`
	// ConsoleKey is the renderer's key for the console working on it; empty before it is started.
	ConsoleKey string `json:"console_key"`
	// Result is what the agent said when it called the task done.
	Result    string `json:"result"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`

	// Read, never written by a save: the task's latest unattended turn — null when it has had
	// none — and what all of them spent, as far as their engines said (TASK-005).
	Run         *Run    `json:"run"`
	SpentTokens int64   `json:"spent_tokens"`
	SpentUSD    float64 `json:"spent_usd"`

	// Pipeline is the pipeline the task is run through, "" for a single turn, and Progress where
	// that stands — null before it starts (TASK-009). Both are the runner's to write.
	Pipeline string    `json:"pipeline"`
	Progress *Progress `json:"progress"`
	// GroupID is the race or the team the task is one of; "" when it stands alone. Set when the
	// task is created and never rewritten.
	GroupID string `json:"group_id"`
	// Launch is how the person chose to start it (TASK-033). Written by a save, read by the
	// task's dialog; the runner never looks at it.
	Launch Launch `json:"launch"`
}

var (
	// ErrNotFound is returned when a task a command names does not exist.
	ErrNotFound = errors.New("agent task not found")
	// ErrNoTitle refuses a task with nothing to call it by.
	ErrNoTitle = errors.New("a task needs a title")
	// ErrBadStatus refuses a status the board has no column for.
	ErrBadStatus = errors.New("unknown task status")
	// ErrTooLong refuses a title or a goal past its limit rather than cutting what the user wrote.
	ErrTooLong = errors.New("the task's title or goal is too long")
)

// Store reads and writes the tasks.
type Store struct {
	db    *storage.DB
	clock storage.Clock
}

// NewStore wires the store.
func NewStore(db *storage.DB, clock storage.Clock) *Store {
	if clock == nil {
		clock = storage.SystemClock{}
	}
	return &Store{db: db, clock: clock}
}

const taskColumns = `id, workspace_id, project_id, title, goal, status, console_key, result, created_at,
	updated_at, pipeline, pipeline_state, group_id, launch`

func scanTask(row scanner) (Task, error) {
	var (
		task   Task
		state  string
		launch string
	)
	err := row.Scan(&task.ID, &task.WorkspaceID, &task.ProjectID, &task.Title, &task.Goal, &task.Status,
		&task.ConsoleKey, &task.Result, &task.CreatedAt, &task.UpdatedAt, &task.Pipeline, &state, &task.GroupID, &launch)
	if err != nil {
		return Task{}, err
	}
	task.Launch = decodeLaunch(launch)
	// A state that does not parse is no state: the pipeline starts over rather than the board
	// failing to load.
	if state != "" {
		var progress Progress
		if json.Unmarshal([]byte(state), &progress) == nil {
			// A state stored before context steps existed has no list; the renderer maps over one.
			if progress.Updated == nil {
				progress.Updated = []FolderUpdate{}
			}
			// Likewise one stored before a step's questions were kept (TASK-041).
			if progress.Questions == nil {
				progress.Questions = []Question{}
			}
			task.Progress = &progress
		}
	}
	return task, nil
}

// SetPipeline records the pipeline a task is run through and where that stands (TASK-009). The
// runner's own write: a save never touches either.
func (s *Store) SetPipeline(ctx context.Context, taskID, pipeline string, progress *Progress) error {
	state := ""
	if progress != nil {
		raw, err := json.Marshal(progress)
		if err != nil {
			return fmt.Errorf("encode pipeline state: %w", err)
		}
		state = string(raw)
	}
	return s.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE agent_tasks SET pipeline = ?, pipeline_state = ? WHERE id = ?`, pipeline, state, taskID)
		if err != nil {
			return fmt.Errorf("record pipeline state: %w", err)
		}
		return nil
	})
}

// List returns a workspace's tasks, oldest first: a board reads top to bottom in the order the
// work was asked for.
func (s *Store) List(ctx context.Context, workspaceID string) ([]Task, error) {
	out := make([]Task, 0, 16)
	err := s.db.Read(ctx, func(ctx context.Context, db *sql.DB) error {
		rows, err := db.QueryContext(ctx, `
			SELECT `+taskColumns+`
			  FROM agent_tasks
			 WHERE workspace_id = ?
			 ORDER BY created_at, id`, workspaceID)
		if err != nil {
			return fmt.Errorf("list agent tasks: %w", err)
		}
		defer func() { _ = rows.Close() }()

		for rows.Next() {
			task, err := scanTask(rows)
			if err != nil {
				return fmt.Errorf("scan agent task: %w", err)
			}
			out = append(out, task)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		return attachRuns(ctx, db, out)
	})
	return out, err
}

// Paused returns every task, of any workspace, whose pipeline is waiting for quota (TASK-016).
func (s *Store) Paused(ctx context.Context) ([]Task, error) {
	out := make([]Task, 0, 2)
	err := s.db.Read(ctx, func(ctx context.Context, db *sql.DB) error {
		rows, err := db.QueryContext(ctx, `
			SELECT `+taskColumns+`
			  FROM agent_tasks
			 WHERE pipeline_state <> '' AND json_valid(pipeline_state)
			   AND json_extract(pipeline_state, '$.state') = ?
			 ORDER BY created_at, id`, ProgressPaused)
		if err != nil {
			return fmt.Errorf("list paused agent tasks: %w", err)
		}
		defer func() { _ = rows.Close() }()

		for rows.Next() {
			task, err := scanTask(rows)
			if err != nil {
				return fmt.Errorf("scan agent task: %w", err)
			}
			if task.Progress != nil {
				out = append(out, task)
			}
		}
		return rows.Err()
	})
	return out, err
}

// Get returns one task, with its latest turn.
func (s *Store) Get(ctx context.Context, id string) (Task, error) {
	var task Task
	err := s.db.Read(ctx, func(ctx context.Context, db *sql.DB) error {
		var err error
		task, err = scanTask(db.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM agent_tasks WHERE id = ?`, id))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("read agent task: %w", err)
		}
		one := []Task{task}
		if err := attachRuns(ctx, db, one); err != nil {
			return err
		}
		task = one[0]
		return nil
	})
	return task, err
}

// Save creates a task when its id is empty and replaces it otherwise, answering the row as stored.
//
// One command for both because the renderer holds the whole task either way, and a board edits
// every field of it: a column move, a rename, a console linked. `created_at` and the workspace are
// set once and never rewritten.
func (s *Store) Save(ctx context.Context, task Task) (Task, error) {
	task.Title = strings.TrimSpace(task.Title)
	task.Goal = strings.TrimSpace(task.Goal)
	if task.Status == "" {
		task.Status = StatusPending
	}
	switch {
	case task.Title == "":
		return Task{}, ErrNoTitle
	case !task.Status.valid():
		return Task{}, ErrBadStatus
	case len(task.Title) > titleLimit || len(task.Goal) > goalLimit:
		return Task{}, ErrTooLong
	}
	if len(task.Result) > resultLimit {
		task.Result = strings.ToValidUTF8(task.Result[:resultLimit], "")
	}
	if task.ProjectID != nil && *task.ProjectID == "" {
		task.ProjectID = nil
	}
	// A task that waits to be started names no console (TASK-024): one it kept from an earlier
	// start would be read as a console that has it, by whatever starts it next.
	if task.Status == StatusPending {
		task.ConsoleKey = ""
	}

	launch, err := task.Launch.encode()
	if err != nil {
		return Task{}, err
	}

	now := s.clock.Now()
	task.UpdatedAt = now
	err = s.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if task.ID == "" {
			task.ID = uuid.NewString()
			task.CreatedAt = now
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO agent_tasks (id, workspace_id, project_id, title, goal, status, console_key, result, created_at, updated_at, group_id, launch)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				task.ID, task.WorkspaceID, task.ProjectID, task.Title, task.Goal, task.Status,
				task.ConsoleKey, task.Result, task.CreatedAt, task.UpdatedAt, task.GroupID, launch); err != nil {
				return fmt.Errorf("create agent task: %w", err)
			}
			return nil
		}

		result, err := tx.ExecContext(ctx, `
			UPDATE agent_tasks
			   SET project_id = ?, title = ?, goal = ?, status = ?, console_key = ?, result = ?, updated_at = ?, launch = ?
			 WHERE id = ?`,
			task.ProjectID, task.Title, task.Goal, task.Status, task.ConsoleKey, task.Result, task.UpdatedAt, launch, task.ID)
		if err != nil {
			return fmt.Errorf("update agent task: %w", err)
		}
		if changed, err := result.RowsAffected(); err != nil {
			return fmt.Errorf("update agent task: %w", err)
		} else if changed == 0 {
			return ErrNotFound
		}
		// What is never rewritten is read back, so the answer is the row and not the request.
		if err := tx.QueryRowContext(ctx, `SELECT workspace_id, created_at FROM agent_tasks WHERE id = ?`, task.ID).
			Scan(&task.WorkspaceID, &task.CreatedAt); err != nil {
			return fmt.Errorf("read agent task: %w", err)
		}
		return nil
	})
	if err != nil {
		return Task{}, err
	}
	// Read back whole: what a save never writes — the task's turns — belongs in the answer too.
	return s.Get(ctx, task.ID)
}

// Delete removes a task. Removing one that is not there is not an error: the board deletes a card
// it may already have lost.
func (s *Store) Delete(ctx context.Context, id string) error {
	return s.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM agent_tasks WHERE id = ?`, id); err != nil {
			return fmt.Errorf("delete agent task: %w", err)
		}
		// A race or a team is what its tasks have in common: with the last one gone it is nothing.
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM agent_task_groups
			 WHERE id NOT IN (SELECT group_id FROM agent_tasks WHERE group_id <> '')`); err != nil {
			return fmt.Errorf("forget empty agent task groups: %w", err)
		}
		return nil
	})
}
