package ai

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/gastonlarap-a11y/code-flow/backend/shared/extradirs"
	"github.com/gastonlarap-a11y/code-flow/backend/shared/protected"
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
	// Effort is the reasoning effort asked for (AI-064); "" is the engine's own default, and one
	// the routed engine does not take is dropped.
	Effort string
	// ReadOnly holds the turn to reading: for a step that judges work and must not touch it.
	ReadOnly bool
	// OutputSchema constrains the answer, where the engine can (AI-061).
	OutputSchema string
	// ExtraDirs are the workspace's context folders the turn may reach (AGT-028).
	ExtraDirs []extradirs.Dir
	// DenyCommands are the workspace's protected commands (AGT-030), as patterns: the turn is
	// refused them, where the engine can refuse.
	DenyCommands []string
	// MCPConfig is a file naming the MCP servers the turn is started with, and MCPServers their
	// names (AI-065). Claude Code alone takes them here: it is started on that file and no other
	// server, and each server's tools are allowed by name. Any other engine runs without them.
	MCPConfig  string
	MCPServers []string
	// Shell lets a turn that only reads run commands that only read (AI-066). Its caller sets it
	// where a stray file can be undone: a checkout made for the task, never the person's own.
	Shell bool
	// Allowed are the rules the workspace allows its agents without asking (AI-066): a command,
	// a site. Claude Code alone can be handed them.
	Allowed []string
	// Auto lets what nobody approved ahead run unless the engine's classifier stops it (AI-067),
	// instead of being refused. It is the workspace's to choose, and Claude Code's alone to do; a
	// protected command, a commit and a push stay refused.
	Auto bool
	// SkillsPlugin is the workspace's enabled skills, staged as a plugin folder for the turn
	// (AI-068); "" when it has none. Claude Code alone loads it.
	SkillsPlugin string
}

// mcpEngine is the engine an unattended turn's MCP servers reach (AI-065) — and, for the same
// reason, the one whose permissions a turn can be held to rule by rule (AI-066).
const mcpEngine = "claude"

// The built-in tools a turn has without their being approved (AI-066): a call is refused, the
// refusal is shown to the person, and a rule of theirs is what lets the next one through.
var (
	// askableTools are those of a turn that writes: its shell is already its own.
	askableTools = []string{"WebFetch", "WebSearch"}
	// readingShellTools are those of a turn that only reads. Of `Bash` it gets what Claude Code
	// itself counts as reading, which is not approved by anyone and cannot be turned off.
	readingShellTools = []string{"Bash", "WebFetch", "WebSearch"}
)

// readingLeaks are commands Claude Code runs as reading that write (measured 2026-12-06, Claude
// Code 2.1.337, under `dontAsk`): `git log --output=<file>` wrote the file, and `git branch <name>`
// was let through to create the branch. Denied to a turn that only reads; `git for-each-ref` lists
// branches without the second.
var readingLeaks = []string{"git * --output*", "git branch *"}

// unattendedDenials are refused to every turn that has a shell (AI-067): what a turn changes is
// recorded for it when it ends, and what leaves the machine is the person's to send. A turn is
// told so (`system.txt`); this is what holds one that tries anyway, whichever its permission mode
// — measured 2026-12-07 (Claude Code 2.1.337) under `auto`, alone and after `cd . &&`.
var unattendedDenials = protected.RecordAndSend()

// withDenials is patterns and then more, in a slice of its own.
func withDenials(patterns []string, more ...string) []string {
	return append(slices.Clone(patterns), more...)
}

// withServers is tools and, after them, every tool of each server: `mcp__<server>` allows them
// all, which is how Claude Code names a server's tools in an allow list.
func withServers(tools, servers []string) []string {
	out := make([]string, 0, len(tools)+len(servers))
	out = append(out, tools...)
	for _, server := range servers {
		out = append(out, "mcp__"+server)
	}
	return out
}

// AgentOutcome is what a finished turn came to.
type AgentOutcome struct {
	Text      string
	SessionID string
	// Provider and Model are the ones the turn was handed to.
	Provider string
	Model    string
	// Effort is the one the engine was handed: "" when none was asked for, or the engine takes none.
	Effort string
	// Usage is nil when the engine reported none.
	Usage *Usage
	// Activity is the tools the turn called and the files it read; nil when the engine named none.
	Activity *Activity
}

// agentInvocation is turn as the engine of provider is started on it, at effort — the one that
// engine takes, already settled by the caller.
func agentInvocation(provider string, turn AgentTurn, effort string) Invocation {
	inv := Invocation{
		SystemPrompt: turn.SystemPrompt,
		Prompt:       turn.Prompt,
		Effort:       effort,
		WorkingDir:   turn.WorkingDir,
		SessionID:    turn.SessionID,
		OutputSchema: turn.OutputSchema,
		ExtraDirs:    turn.ExtraDirs,
		DenyCommands: turn.DenyCommands,
	}
	ruled := provider == mcpEngine
	switch {
	case turn.ReadOnly:
		inv.AllowedTools = defaultJudgingTools
		inv.ReadOnly = true
		if turn.Shell && ruled {
			inv.Tools = readingShellTools
			// Refused unless a rule allows it, or — when the workspace says so — unless the
			// classifier stops it (AI-067). Either way the turn has nothing to edit with, and what
			// its commands leave in the checkout is removed when it ends (TASK-039).
			inv.DenyUnapproved, inv.Classify = !turn.Auto, turn.Auto
			inv.DenyCommands = withDenials(withDenials(turn.DenyCommands, readingLeaks...), unattendedDenials...)
			inv.AllowRules = turn.Allowed
		}
	default:
		// As for a fix (AI-026): asking for the work is the write-access opt-in, and nobody is
		// there to answer a permission prompt.
		inv.AllowedTools = fixTools(provider)
		inv.AutoApproveEdits = true
		if ruled {
			inv.Tools = askableTools
			inv.AllowRules = turn.Allowed
			inv.Classify = turn.Auto
			inv.DenyCommands = withDenials(turn.DenyCommands, unattendedDenials...)
		}
	}
	// Said here and not by the caller, which does not know which engine the turn is routed to: a
	// turn on another engine would be told of a classifier and a sandbox it does not have.
	if inv.Classify {
		inv.SystemPrompt = strings.TrimSpace(inv.SystemPrompt + "\n\n" + protected.AutoNote)
	}
	// The workspace's skills (AI-068), for the engine that loads a plugin folder.
	if provider == mcpEngine {
		inv.SkillsPlugin = turn.SkillsPlugin
	}
	// The servers written for the turn (AI-065). A read-only turn stays one (AI-057): a server's
	// tools are named `mcp__…`, which that check lets through, and its caller hands it only the map.
	if turn.MCPConfig != "" && provider == mcpEngine {
		inv.MCPConfig = turn.MCPConfig
		inv.AllowedTools = withServers(inv.AllowedTools, turn.MCPServers)
	}
	return inv
}

// RunAgentTurn runs one turn and waits for it. runID is what `stop_ai_run` and the output events
// know it by.
func (o Operations) RunAgentTurn(ctx context.Context, runID string, turn AgentTurn) (AgentOutcome, error) {
	config := o.router.ResolveWith(ctx, turn.Provider, turn.Model, TaskFix)
	outcome := AgentOutcome{Provider: config.Provider, Model: config.Model, Effort: EffortFor(config.Provider, turn.Effort)}
	if !agentic(config.Provider) {
		return outcome, ErrAgentCannotWrite
	}

	result, err := o.agentTurn(ctx, runID, config, agentInvocation(config.Provider, turn, outcome.Effort))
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
