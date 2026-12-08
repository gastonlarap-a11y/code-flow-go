package ai

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/gastonlarap-a11y/code-flow/backend/findings"
)

// Reviewing local changes: the uncommitted tree, or everything a branch contributes over a base
// (STORY-005).

// ErrNothingToAnalyze refuses a clean working tree before the model is invoked (XLANG-015).
//
// The sentence is `VERBATIM`; the sentinel is put in front of it at the command boundary, never
// here. The renderer shows an empty state for it and no job row is written — filing it was right
// while reaching this needed a deliberate click, but the analyse tab starts a run when it is merely
// *opened*, and on a clean tree that left a permanent red row for a request nobody made.
var ErrNothingToAnalyze = errors.New("No hay cambios sin commitear para analizar") //nolint:staticcheck // ST1005: VERBATIM

// The two scopes, `VERBATIM` — they arrive from the renderer as these strings.
const (
	ScopeWorking = "working"
	ScopeBranch  = "branch"
)

// ScopeLine is what tells the model which diff it is looking at (STORY-005).
//
// It reaches the model as a line of the payload rather than through the prompt, and that is the
// rule: `analyze_template` is a user-editable setting whose built-in text says "UNCOMMITTED
// changes", so anyone who had edited theirs would have been describing the wrong diff — silently,
// and only for the people who had customised it.
func ScopeLine(scope, baseRef string) string {
	if scope == ScopeBranch {
		return fmt.Sprintf(
			"SCOPE: la contribución completa de la rama sobre `%s` — incluye commits ya hechos y lo que falta por commitear. Júzgalo como un solo cuerpo de trabajo.",
			baseRef)
	}
	return "SCOPE: solo los cambios sin commitear del árbol de trabajo. Los commits previos de la rama NO están en este diff."
}

// AnalyzeRequest is one review of local changes (AI-024).
type AnalyzeRequest struct {
	// Contexts are the enabled project contexts, each capped by renderContexts.
	Contexts []ReviewContext
	// Diff arrives already reshaped for a prompt (`GIT-031`); this does not cut it again.
	Diff string
	// Scope and BaseRef produce the `SCOPE:` line.
	Scope      string
	BaseRef    string
	WorkingDir string
	// Template is the workspace's `analyze_template`, blank meaning the built-in one.
	Template string
	// Sources are the changed files each finding is held against before it is shown (REVIEW-041).
	// Nil skips the check.
	Sources   findings.Sources
	MCPConfig string
	Agent     *AgentOverride
	// Briefing is what the reviewer should know beyond the standing contexts: the user story the
	// person attached, when there is one (STORY-004).
	Briefing []BriefingSection
}

// AnalyzeChanges reviews local changes (AI-024).
func (o Operations) AnalyzeChanges(ctx context.Context, runID string, request AnalyzeRequest) (Result, error) {
	if strings.TrimSpace(request.Diff) == "" {
		return Result{}, ErrNothingToAnalyze
	}

	template := request.Template
	if strings.TrimSpace(template) == "" {
		template = o.router.SharedTemplate(ctx, "analyze_template", "claude_analyze_template", Prompt(PromptAnalyze))
	}

	payload := &strings.Builder{}
	if block := renderContexts(request.Contexts); block != "" {
		payload.WriteString("PROJECT CONTEXT:\n")
		payload.WriteString(block)
		payload.WriteString("\n")
	}
	briefing := &strings.Builder{}
	writeBriefing(briefing, request.Briefing)
	if block := strings.TrimSpace(briefing.String()); block != "" {
		payload.WriteString(block)
		payload.WriteString("\n\n")
	}
	payload.WriteString(ScopeLine(request.Scope, request.BaseRef))
	payload.WriteString("\n\nDIFF:\n")
	payload.WriteString(request.Diff)

	config := o.configFor(ctx, TaskAnalyze, request.Agent)
	// No level directive: the analysis has no depth selector, so nothing is filtered either.
	prompt, structured := o.judgingPrompt(ctx, template, "", findings.KindReview)
	return o.runJudging(ctx, runID, config, Invocation{
		Prompt:       prompt,
		StdinContent: payload.String(),
		WorkingDir:   request.WorkingDir,
		MCPConfig:    request.MCPConfig,
		ReadOnly:     true,
	}, judging{structured: structured, kind: findings.KindReview, level: findings.LevelAll, sources: request.Sources})
}

// configFor resolves the cascade for a task, or an agent's own provider and model when the person
// driving this run chose one. The same decision a chat turn and a pull-request review make.
func (o Operations) configFor(ctx context.Context, task Task, agent *AgentOverride) Config {
	if agent != nil &&
		strings.TrimSpace(agent.Provider) != "" && strings.TrimSpace(agent.Model) != "" {
		return o.router.ResolveWith(ctx, agent.Provider, agent.Model, task)
	}
	return o.router.Resolve(ctx, task)
}
