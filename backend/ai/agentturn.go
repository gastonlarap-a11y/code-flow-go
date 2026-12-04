package ai

import (
	"context"
	"errors"
	"strings"
)

// One unattended turn of an agent on a task (TASK-005).
//
// The same engine a fix runs on, for the same reason: it is the task the person routed to an
// engine that may write. What differs from a fix is that the work is theirs to describe, the turn
// can be resumed, and what it spent is reported.

// ErrAgentCannotWrite refuses an agent turn on an engine with no tool loop.
var ErrAgentCannotWrite = errors.New("this engine cannot edit files — route fixes to Claude, Codex, Gemini or opencode")

// AgentTurn is what one turn is asked.
type AgentTurn struct {
	Prompt       string
	SystemPrompt string
	// WorkingDir is the checkout the agent works in.
	WorkingDir string
	// SessionID continues an earlier turn's conversation, where the engine keeps one.
	SessionID string
	// Provider and Model override the routed ones; a blank provider means "as routed".
	Provider string
	Model    string
	// ReadOnly holds the turn to reading: for a step that judges work and must not touch it.
	ReadOnly bool
	// OutputSchema constrains the answer, where the engine can (AI-061).
	OutputSchema string
}

// AgentOutcome is what a finished turn came to.
type AgentOutcome struct {
	Text      string
	SessionID string
	// Provider and Model are the ones the turn was handed to.
	Provider string
	Model    string
	// Usage is nil when the engine reported none.
	Usage *Usage
}

// RunAgentTurn runs one turn and waits for it. runID is what `stop_ai_run` and the output events
// know it by.
func (o Operations) RunAgentTurn(ctx context.Context, runID string, turn AgentTurn) (AgentOutcome, error) {
	config := o.router.ResolveWith(ctx, turn.Provider, turn.Model, TaskFix)
	outcome := AgentOutcome{Provider: config.Provider, Model: config.Model}
	if !agentic(config.Provider) {
		return outcome, ErrAgentCannotWrite
	}

	inv := Invocation{
		SystemPrompt: turn.SystemPrompt,
		Prompt:       turn.Prompt,
		WorkingDir:   turn.WorkingDir,
		SessionID:    turn.SessionID,
		OutputSchema: turn.OutputSchema,
	}
	if turn.ReadOnly {
		inv.AllowedTools = defaultJudgingTools
		inv.ReadOnly = true
	} else {
		// As for a fix (AI-026): asking for the work is the write-access opt-in, and nobody is
		// there to answer a permission prompt.
		inv.AllowedTools = fixTools(config.Provider)
		inv.AutoApproveEdits = true
	}

	result, err := o.invokeWith(ctx, runID, config, inv, false)
	if err != nil {
		return outcome, err
	}
	outcome.Text = strings.TrimSpace(result.Text)
	outcome.SessionID = result.SessionID
	outcome.Usage = result.Usage
	return outcome, nil
}

// StopRun ends a run by its id, reporting whether there was one.
func (o Operations) StopRun(runID string) bool {
	if o.runs == nil {
		return false
	}
	return o.runs.Cancel(runID)
}
