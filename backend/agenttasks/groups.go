package agenttasks

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

// A group is several tasks that are one piece of work: a race (TASK-012) or a team (TASK-014).
// The tasks carry its id; the group carries what is known about them together.

// The two kinds of group.
const (
	GroupRace = "race"
	GroupTeam = "team"
)

// ErrGroupNotFound is returned when a group a command names does not exist.
var ErrGroupNotFound = errors.New("agent task group not found")

// CreateGroup records a new group and answers its id.
func (s *Store) CreateGroup(ctx context.Context, workspaceID, kind string) (string, error) {
	id := uuid.NewString()
	err := s.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO agent_task_groups (id, workspace_id, kind, state, created_at) VALUES (?, ?, ?, '', ?)`,
			id, workspaceID, kind, s.clock.Now())
		if err != nil {
			return fmt.Errorf("create agent task group: %w", err)
		}
		return nil
	})
	return id, err
}

// SetGroupState replaces what a group knows, as JSON.
func (s *Store) SetGroupState(ctx context.Context, id string, state any) error {
	raw, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("encode group state: %w", err)
	}
	return s.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE agent_task_groups SET state = ? WHERE id = ?`, string(raw), id)
		if err != nil {
			return fmt.Errorf("record group state: %w", err)
		}
		if changed, err := result.RowsAffected(); err != nil {
			return fmt.Errorf("record group state: %w", err)
		} else if changed == 0 {
			return ErrGroupNotFound
		}
		return nil
	})
}

// GroupState reads what a group knows into `into` and answers its kind. A group that knows nothing
// yet leaves `into` as it was and answers false.
func (s *Store) GroupState(ctx context.Context, id string, into any) (kind string, known bool, err error) {
	var state string
	err = s.db.Read(ctx, func(ctx context.Context, db *sql.DB) error {
		err := db.QueryRowContext(ctx, `SELECT kind, state FROM agent_task_groups WHERE id = ?`, id).Scan(&kind, &state)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrGroupNotFound
		}
		if err != nil {
			return fmt.Errorf("read agent task group: %w", err)
		}
		return nil
	})
	if err != nil || state == "" {
		return kind, false, err
	}
	if err := json.Unmarshal([]byte(state), into); err != nil {
		return kind, false, fmt.Errorf("decode group state: %w", err)
	}
	return kind, true, nil
}

// DeleteGroup forgets a group. Its tasks are not touched: they stand alone from then on, whatever
// their `group_id` still says.
func (s *Store) DeleteGroup(ctx context.Context, id string) error {
	return s.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM agent_task_groups WHERE id = ?`, id); err != nil {
			return fmt.Errorf("delete agent task group: %w", err)
		}
		return nil
	})
}

// JoinGroup puts a task in a group, or with "" takes it out of the one it was in.
func (s *Store) JoinGroup(ctx context.Context, taskID, groupID string) error {
	return s.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE agent_tasks SET group_id = ? WHERE id = ?`, groupID, taskID); err != nil {
			return fmt.Errorf("group agent task: %w", err)
		}
		return nil
	})
}

// GroupTasks returns a group's tasks, oldest first, each with its latest turn.
func (s *Store) GroupTasks(ctx context.Context, groupID string) ([]Task, error) {
	out := make([]Task, 0, 4)
	if groupID == "" {
		return out, nil
	}
	err := s.db.Read(ctx, func(ctx context.Context, db *sql.DB) error {
		rows, err := db.QueryContext(ctx,
			`SELECT `+taskColumns+` FROM agent_tasks WHERE group_id = ? ORDER BY created_at, rowid`, groupID)
		if err != nil {
			return fmt.Errorf("list group tasks: %w", err)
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
