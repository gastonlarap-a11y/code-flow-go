package agenttasks

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// A workspace's own pipelines (TASK-017): the two built in are where one starts, not all there is.
// A pipeline is stored whole, as the JSON the renderer reads and writes — it is read and replaced
// as one thing, and never queried by what is inside it.

const (
	// pipelineNameLimit bounds a pipeline's name, in bytes: it is a line in a menu.
	pipelineNameLimit = 80
	// maxWorkspacePipelines bounds how many a workspace keeps of its own.
	maxWorkspacePipelines = 32
)

// Errors the pipeline commands return.
var (
	ErrBuiltinPipeline  = errors.New("a built-in pipeline cannot be changed: duplicate it and edit the copy")
	ErrPipelineName     = errors.New("a pipeline needs a name")
	ErrTooManyPipelines = fmt.Errorf("a workspace keeps at most %d pipelines of its own", maxWorkspacePipelines)
)

func builtinPipeline(id string) (Pipeline, bool) {
	for _, pipeline := range Pipelines() {
		if pipeline.ID == id {
			return pipeline, true
		}
	}
	return Pipeline{}, false
}

// Pipelines answers the pipelines a workspace's tasks can be run through: the built-in ones, then
// its own, oldest first.
func (s *Store) Pipelines(ctx context.Context, workspaceID string) ([]Pipeline, error) {
	out := Pipelines()
	err := s.db.Read(ctx, func(ctx context.Context, db *sql.DB) error {
		rows, err := db.QueryContext(ctx,
			`SELECT id, definition FROM agent_pipelines WHERE workspace_id = ? ORDER BY created_at, id`, workspaceID)
		if err != nil {
			return fmt.Errorf("list agent pipelines: %w", err)
		}
		defer func() { _ = rows.Close() }()

		for rows.Next() {
			var id, definition string
			if err := rows.Scan(&id, &definition); err != nil {
				return fmt.Errorf("scan agent pipeline: %w", err)
			}
			// A definition that does not read is one nobody can run or edit; it is left out
			// rather than failing the list, and deleting it by id still works.
			if pipeline, ok := decodePipeline(id, definition); ok {
				out = append(out, pipeline)
			}
		}
		return rows.Err()
	})
	return out, err
}

func decodePipeline(id, definition string) (Pipeline, bool) {
	var pipeline Pipeline
	if json.Unmarshal([]byte(definition), &pipeline) != nil {
		return Pipeline{}, false
	}
	pipeline.ID, pipeline.Builtin = id, false
	if pipeline.Steps == nil {
		pipeline.Steps = make([]Step, 0)
	}
	return pipeline, true
}

// Pipeline answers one pipeline by id — a built-in one, or the workspace's — validated: what it
// answers can be run.
func (s *Store) Pipeline(ctx context.Context, workspaceID, id string) (Pipeline, error) {
	if pipeline, found := builtinPipeline(id); found {
		return pipeline, pipeline.validate()
	}
	var definition string
	err := s.db.Read(ctx, func(ctx context.Context, db *sql.DB) error {
		return db.QueryRowContext(ctx,
			`SELECT definition FROM agent_pipelines WHERE id = ? AND workspace_id = ?`, id, workspaceID).Scan(&definition)
	})
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return Pipeline{}, fmt.Errorf("%w: %s", ErrUnknownPipeline, id)
	case err != nil:
		return Pipeline{}, fmt.Errorf("read agent pipeline: %w", err)
	}
	pipeline, ok := decodePipeline(id, definition)
	if !ok {
		return Pipeline{}, fmt.Errorf("%w: %s", ErrUnknownPipeline, id)
	}
	return pipeline, pipeline.validate()
}

// SavePipeline creates a workspace's pipeline when its id is empty and replaces it otherwise, and
// answers it as stored. Nothing that could not run is stored.
func (s *Store) SavePipeline(ctx context.Context, workspaceID string, pipeline Pipeline) (Pipeline, error) {
	if _, builtin := builtinPipeline(pipeline.ID); builtin {
		return Pipeline{}, ErrBuiltinPipeline
	}
	pipeline.Name = strings.TrimSpace(pipeline.Name)
	if pipeline.Name == "" {
		return Pipeline{}, ErrPipelineName
	}
	if len(pipeline.Name) > pipelineNameLimit {
		pipeline.Name = strings.ToValidUTF8(pipeline.Name[:pipelineNameLimit], "")
	}
	pipeline.Builtin = false
	if pipeline.Steps == nil {
		pipeline.Steps = make([]Step, 0)
	}
	for i := range pipeline.Steps {
		pipeline.Steps[i].ID = strings.TrimSpace(pipeline.Steps[i].ID)
		pipeline.Steps[i].Role = strings.TrimSpace(pipeline.Steps[i].Role)
		pipeline.Steps[i].OnFail = strings.TrimSpace(pipeline.Steps[i].OnFail)
		pipeline.Steps[i].ObjectTo = strings.TrimSpace(pipeline.Steps[i].ObjectTo)
		// A folder belongs to a context step alone (TASK-020); an instruction of its own to every
		// kind but a review, whose verdict is always the same thing (TASK-035).
		pipeline.Steps[i].Folder = strings.TrimSpace(pipeline.Steps[i].Folder)
		pipeline.Steps[i].Prompt = strings.TrimSpace(pipeline.Steps[i].Prompt)
		if pipeline.Steps[i].Kind != StepContext {
			pipeline.Steps[i].Folder = ""
		}
		if pipeline.Steps[i].Kind == StepReview {
			pipeline.Steps[i].Prompt = ""
		}
	}
	creating := pipeline.ID == ""
	if creating {
		pipeline.ID = uuid.NewString()
	}
	if err := pipeline.validate(); err != nil {
		return Pipeline{}, err
	}
	definition, err := json.Marshal(pipeline)
	if err != nil {
		return Pipeline{}, fmt.Errorf("encode agent pipeline: %w", err)
	}

	err = s.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		now := s.clock.Now()
		if !creating {
			result, err := tx.ExecContext(ctx,
				`UPDATE agent_pipelines SET name = ?, definition = ?, updated_at = ? WHERE id = ? AND workspace_id = ?`,
				pipeline.Name, string(definition), now, pipeline.ID, workspaceID)
			if err != nil {
				return fmt.Errorf("save agent pipeline: %w", err)
			}
			if changed, err := result.RowsAffected(); err != nil {
				return fmt.Errorf("save agent pipeline: %w", err)
			} else if changed == 0 {
				return fmt.Errorf("%w: %s", ErrUnknownPipeline, pipeline.ID)
			}
			return nil
		}
		var kept int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_pipelines WHERE workspace_id = ?`, workspaceID).Scan(&kept); err != nil {
			return fmt.Errorf("count agent pipelines: %w", err)
		}
		if kept >= maxWorkspacePipelines {
			return ErrTooManyPipelines
		}
		_, err := tx.ExecContext(ctx,
			`INSERT INTO agent_pipelines (id, workspace_id, name, definition, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			pipeline.ID, workspaceID, pipeline.Name, string(definition), now, now)
		if err != nil {
			return fmt.Errorf("save agent pipeline: %w", err)
		}
		return nil
	})
	if err != nil {
		return Pipeline{}, err
	}
	return pipeline, nil
}

// DeletePipeline removes a workspace's pipeline. A task that was being run through it keeps what
// it did; going on with it answers that the pipeline is unknown.
func (s *Store) DeletePipeline(ctx context.Context, workspaceID, id string) error {
	if _, builtin := builtinPipeline(id); builtin {
		return ErrBuiltinPipeline
	}
	return s.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM agent_pipelines WHERE id = ? AND workspace_id = ?`, id, workspaceID); err != nil {
			return fmt.Errorf("delete agent pipeline: %w", err)
		}
		return nil
	})
}
