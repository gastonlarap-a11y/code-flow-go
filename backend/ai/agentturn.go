package ai

import (
	"context"
	"errors"
	"strings"

	"github.com/gastonlarap-a11y/code-flow/backend/shared/extradirs"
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
	// ExtraDirs are the workspace's context folders the turn may reach (AGT-028).
	ExtraDirs []extradirs.Dir
	// DenyCommands are the workspace's protected commands (AGT-030), as patterns: the turn is
	// refused them, where the engine can refuse.
	DenyCommands []string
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
	// Activity is the tools the turn called and the files it read; nil when the engine named none.
	Activity *Activity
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
		ExtraDirs:    turn.ExtraDirs,
		DenyCommands: turn.DenyCommands,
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

	result, err := o.agentTurn(ctx, runID, config, inv)
	// What a turn spent and which conversation it was are kept when it fails too: a stopped turn
	// still cost what it cost.
	outcome.SessionID = result.SessionID
	outcome.Usage = result.Usage
	outcome.Activity = result.Activity
	if err != nil {
		return outcome, err
	}
	outcome.Text = strings.TrimSpace(result.Text)
	return outcome, nil
}

// settingAgentTransport is the app setting that says how an agent's turn reaches a CLI that can be
// driven two ways, and TransportACP its one value that is not the default.
const (
	settingAgentTransport = "agent_transport"
	AgentTransportACP     = "acp"
)

// AgentsOverACP reports whether agent turns go over the Agent Client Protocol where the engine
// speaks it (AI-063). Off unless asked for.
func (r Router) AgentsOverACP(ctx context.Context) bool {
	return strings.EqualFold(r.setting(ctx, settingAgentTransport), AgentTransportACP)
}

// settingPipelineAutoResume is the app setting that says whether a pipeline out of quota waits and
// goes on by itself (TASK-016). Anything but `off` is on.
const settingPipelineAutoResume = "agent_pipeline_auto_resume"

// PipelinesAutoResume reports whether a pipeline whose engine ran out of quota goes on by itself
// when the quota is due back (the default).
func (r Router) PipelinesAutoResume(ctx context.Context) bool {
	return !strings.EqualFold(r.setting(ctx, settingPipelineAutoResume), "off")
}

// agentTurn hands the turn to the engine: over the protocol when the setting asks for it and the
// engine speaks it, through the CLI's own run command otherwise.
func (o Operations) agentTurn(ctx context.Context, runID string, config Config, inv Invocation) (Result, error) {
	args, speaks := acpArgs[config.Provider]
	if !speaks || !o.router.AgentsOverACP(ctx) {
		return o.invokeWith(ctx, runID, config, inv, false)
	}

	inv.Model = config.Model
	var run *Run
	if runID != "" && o.runs != nil {
		run = o.runs.Begin(runID, false)
		defer o.runs.End(run)
	}
	result, err := o.runner.ExecuteACP(ctx, run, config.Binary, args, inv)
	result.Activity = run.Activity()
	return result, err
}

// StopRun ends a run by its id, reporting whether there was one.
func (o Operations) StopRun(runID string) bool {
	if o.runs == nil {
		return false
	}
	return o.runs.Cancel(runID)
}
