package ai

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// Caps, in Unicode scalars rather than bytes so a diff of accented prose is cut where a reader
// would expect. Each is a judgement about what is worth sending rather than a technical limit.
const (
	// maxDiffChars is a working diff or a file's context — the cut of last resort, which says so.
	maxDiffChars = 20_000
	// commitDiffBudget is what a staged diff is reshaped into (GIT-031) before a commit message is
	// drafted from it: every file present, each trimmed, rather than the first 20 000 characters.
	commitDiffBudget = 40_000
	// maxConflictSideChars bounds one side of a conflict. A side bigger than this is better
	// merged by hand than fed whole to a model.
	maxConflictSideChars = 40_000

	// There is no cap here for a branch comparison or a review any more. Both arrive already
	// reshaped by `GIT-031`, which spends a budget — trimming context, excluding what has no
	// signal, naming what it left out — where this file's old blunt cut dropped whatever fell past
	// 120 000 characters unmarked.
)

// ErrConflictTooLarge refuses a conflict with a side past maxConflictSideChars. VERBATIM, Spanish,
// like the other messages this file returns to the renderer.
var ErrConflictTooLarge = errors.New("El archivo es demasiado grande para resolverlo con IA; resuélvelo a mano") //nolint:staticcheck // ST1005: VERBATIM

// inlineEditRequest is the inline edit's prompt line. The instruction is in the payload.
const inlineEditRequest = "Rewrite the FRAGMENTO SELECCIONADO following the INSTRUCCIÓN, both on stdin."

// Operations is everything the AI commands do, behind one type so the transport branch is decided
// in exactly one place (AI-003).
type Operations struct {
	router  Router
	runs    *RunRegistry
	runner  Runner
	client  *http.Client
	secrets SecretReader
}

// NewOperations wires the operations.
func NewOperations(router Router, runs *RunRegistry, client *http.Client, secrets SecretReader) Operations {
	return Operations{
		router:  router,
		runs:    runs,
		runner:  NewRunner(runs),
		client:  client,
		secrets: secrets,
	}
}

// Invoke runs one invocation on whichever engine the task resolves to.
//
// The transport is branched on **before** anything subprocess-specific happens, because two of the
// six engines have no process: resolving a binary for an endpoint is how a working Ollama install
// reports itself as not found.
func (o Operations) Invoke(ctx context.Context, runID string, task Task, inv Invocation, withTrace bool) (Result, error) {
	config := o.router.Resolve(ctx, task)
	return o.invokeWith(ctx, runID, config, inv, withTrace)
}

func (o Operations) invokeWith(ctx context.Context, runID string, config Config, inv Invocation, withTrace bool) (Result, error) {
	inv.Model = config.Model
	if inv.AllowedTools == nil {
		inv.AllowedTools = config.AllowedTools
	}

	engine := EngineFor(config.Provider)
	if inv.RequireReadOnly {
		if err := checkReadOnly(engine, inv); err != nil {
			return Result{}, err
		}
	}

	if engine.Transport() != TransportSubprocess {
		// No run is registered for an HTTP turn: there is no process to kill, the request is one
		// round trip, and a stop button over something with no cancel path would lie.
		return NewHTTPEngine(o.client, o.secrets, config.Provider).Complete(ctx, config.Binary, inv)
	}

	var run *Run
	if runID != "" && o.runs != nil {
		run = o.runs.Begin(runID, withTrace)
		defer o.runs.End(run)
	}

	builder, interpreter, cleanup, err := subprocessEngine(config.Provider, config.Binary, inv)
	if err != nil {
		return Result{}, err
	}
	// Deleted on **every** exit path — reply, CLI error, launch failure, cancellation — which is
	// what closed BUG-AI-a. A defer is the only placement that covers all four.
	defer cleanup()

	result, err := o.runner.Execute(ctx, run, config.Binary, builder, interpreter, inv)
	// Kept for a run that failed too: what it read before it stopped is still what it read.
	result.Activity = withRefused(run.Activity(), result.Refused)
	return result, err
}

// ErrEngineNotReadOnly refuses a run that must only read the repository on an engine that cannot be
// held to that (AI-057).
var ErrEngineNotReadOnly = errors.New("this needs an engine that can read the repository without changing it — route the task to Claude or Codex")

// checkReadOnly is AI-057: the engine enforces reading only, nothing approves an edit, and every
// tool named only reads — Claude's file readers or an MCP server's tools, which here are the map's.
func checkReadOnly(engine Engine, inv Invocation) error {
	if !engine.EnforcesReadOnly() || inv.AutoApproveEdits {
		return fmt.Errorf("%w (%s)", ErrEngineNotReadOnly, engine.ID())
	}
	if inv.AllowedTools == nil {
		return fmt.Errorf("%w: a read-only run names its tools", ErrEngineNotReadOnly)
	}
	for _, tool := range inv.AllowedTools {
		if !readingTools[tool] && !strings.HasPrefix(tool, "mcp__") {
			return fmt.Errorf("%w: %s can change files", ErrEngineNotReadOnly, tool)
		}
	}
	return nil
}

// readingTools are the Claude tools that only read.
var readingTools = map[string]bool{"Read": true, "Grep": true, "Glob": true}

// subprocessEngine picks the command builder and interpreter for a provider, preparing whatever
// scratch file its CLI needs.
func subprocessEngine(provider, binary string, inv Invocation) (CommandBuilder, Interpreter, func(), error) {
	switch provider {
	case "codex":
		commands, cleanup, err := PrepareCodex(inv)
		if err != nil {
			return nil, nil, func() {}, err
		}
		return commands, CodexInterpreter{Binary: binary}, cleanup, nil

	case "gemini":
		commands, cleanup, err := PrepareBrief(inv)
		if err != nil {
			return nil, nil, func() {}, err
		}
		return commands, AgyInterpreter{Binary: binary}, cleanup, nil

	case "opencode":
		commands, cleanup, err := PreparePayload(inv)
		if err != nil {
			return nil, nil, func() {}, err
		}
		return commands, OpenCodeInterpreter{Binary: binary}, cleanup, nil

	default:
		return ClaudeCommands{}, ClaudeInterpreter{Binary: binary}, func() {}, nil
	}
}

// ---- the operations -------------------------------------------------------------------------------

// GenerateCommitMessage drafts a commit message from the staged diff (AI-019).
func (o Operations) GenerateCommitMessage(ctx context.Context, runID, diff string) (string, error) {
	if strings.TrimSpace(diff) == "" {
		// VERBATIM.
		return "", errors.New("No staged changes to summarize") //nolint:staticcheck // ST1005: VERBATIM
	}

	template := o.router.SharedTemplate(ctx, "commit_template", "claude_commit_template", Prompt(PromptCommit))

	result, err := o.Invoke(ctx, runID, TaskCommit, Invocation{
		Prompt:       template,
		StdinContent: truncateMarked(diff, commitDiffBudget+maxDiffChars),
		ReadOnly:     true,
	}, false)
	if err != nil {
		return "", err
	}
	return StripCodeFence(result.Text), nil
}

// PRDescriptionDraft is a drafted title and body.
type PRDescriptionDraft struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// PRDescriptionRequest is what a pull request description is drafted from.
type PRDescriptionRequest struct {
	SourceBranch string
	TargetBranch string
	// Diff arrives already reshaped for a prompt (GIT-031).
	Diff string
	// WorkspaceTemplate is the project's workspace `pr_description` prompt — what Settings →
	// Review edits. Blank means "not customised here".
	WorkspaceTemplate string
	// Commits are the subjects of the commits the branch brings in, oldest first: the author's own
	// account of why, which the diff cannot give.
	Commits []string
	// RepoTemplate is the repository's pull request template, "" when it keeps none. When present
	// the description follows its structure — it is what the team's reviewers expect to read.
	RepoTemplate string
}

// GeneratePRDescription drafts a pull request from the diff between two branches (AI-020).
//
// No host call: the diff is local git, so a description can be drafted before the pull request
// exists — which is the point, since it is what the user pastes when creating one.
func (o Operations) GeneratePRDescription(ctx context.Context, runID string, request PRDescriptionRequest) (PRDescriptionDraft, error) {
	if strings.TrimSpace(request.Diff) == "" {
		// VERBATIM, Spanish.
		return PRDescriptionDraft{}, errors.New("No hay diferencias entre las ramas para describir") //nolint:staticcheck // ST1005: VERBATIM
	}

	// The workspace's own template first: it is the one Settings → Review shows and edits. Reading
	// only the global setting — which no screen writes — made every edit there a silent no-op.
	template := request.WorkspaceTemplate
	if strings.TrimSpace(template) == "" {
		template = o.router.SharedTemplate(ctx,
			"pr_description_template", "claude_pr_description_template", Prompt(PromptPRDescription))
	}

	// The diff arrives already reshaped for a prompt (`GIT-031`), so there is no second cut here: a
	// blunt one at a fixed character count is exactly what that rule replaced — it took whatever
	// fell past the limit and dropped it unmarked, so the model described the first files and
	// nothing from the rest, with no way to tell.
	payload := &strings.Builder{}
	fmt.Fprintf(payload, "RAMA ORIGEN: %s\nRAMA DESTINO: %s\n", request.SourceBranch, request.TargetBranch)
	if len(request.Commits) > 0 {
		payload.WriteString("\nCOMMITS (oldest first):\n")
		for _, subject := range request.Commits {
			fmt.Fprintf(payload, "- %s\n", subject)
		}
	}
	if strings.TrimSpace(request.RepoTemplate) != "" {
		fmt.Fprintf(payload, "\nREPOSITORY PR TEMPLATE:\n%s\n", request.RepoTemplate)
	}
	fmt.Fprintf(payload, "\nDIFF:\n%s", request.Diff)

	result, err := o.Invoke(ctx, runID, TaskPRDescription, Invocation{
		Prompt:       template,
		StdinContent: payload.String(),
		ReadOnly:     true,
	}, false)
	if err != nil {
		return PRDescriptionDraft{}, err
	}
	return splitPRDescription(result.Text), nil
}

// splitPRDescription separates the `TITLE:`-prefixed first line from the body.
//
// The model is asked for that shape and mostly obliges; when it does not, the whole answer becomes
// the body and the title is left empty rather than guessed from the first line — a wrong title is
// harder to notice than a missing one, because it looks deliberate.
func splitPRDescription(text string) PRDescriptionDraft {
	trimmed := strings.TrimSpace(text)

	firstLine, body, _ := strings.Cut(trimmed, "\n")
	firstLine = strings.TrimSpace(firstLine)

	if !strings.HasPrefix(strings.ToUpper(firstLine), "TITLE:") {
		return PRDescriptionDraft{Body: trimmed}
	}
	return PRDescriptionDraft{
		Title: strings.TrimSpace(firstLine[len("TITLE:"):]),
		Body:  strings.TrimSpace(body),
	}
}

// ResolveConflict proposes a merged file from the three sides (AI-021).
//
// Nothing is written to disk here: the caller decides whether to accept it, which is what keeps a
// model's guess from silently becoming the resolution.
func (o Operations) ResolveConflict(ctx context.Context, runID, filePath, base, ours, theirs string) (string, error) {
	template := o.router.SharedTemplate(ctx,
		"resolve_conflict_template", "claude_resolve_conflict_template", Prompt(PromptResolveConflict))

	// Each side capped independently, and no empty-side guard: a side that is empty because one
	// branch deleted the file is information the model needs, not a missing input.
	//
	// A side past the cap is refused rather than cut: the answer is a whole file the user may accept
	// as the resolution, and a model that saw half a side writes half a file.
	for _, side := range []string{base, ours, theirs} {
		if len([]rune(side)) > maxConflictSideChars {
			return "", ErrConflictTooLarge
		}
	}
	payload := fmt.Sprintf(
		"ARCHIVO: %s\n\nVERSIÓN BASE:\n%s\n\nVERSIÓN NUESTRA:\n%s\n\nVERSIÓN DE ELLOS:\n%s",
		filePath, base, ours, theirs)

	result, err := o.Invoke(ctx, runID, TaskConflict, Invocation{
		Prompt:       template,
		StdinContent: payload,
		ReadOnly:     true,
	}, false)
	if err != nil {
		return "", err
	}
	return StripCodeFence(result.Text), nil
}

// InlineEdit rewrites an editor selection (AI-027).
//
// Nothing reaches disk: the editor applies the answer to its buffer, so the user's undo still
// works and a wrong suggestion costs one keystroke.
func (o Operations) InlineEdit(ctx context.Context, runID, relPath, fileContent, selection, instruction string) (string, error) {
	if strings.TrimSpace(selection) == "" {
		// VERBATIM, Spanish.
		return "", errors.New("No hay código seleccionado para editar") //nolint:staticcheck // ST1005: VERBATIM
	}

	payload := fmt.Sprintf(
		"ARCHIVO: %s\n\nCONTENIDO DEL ARCHIVO (contexto):\n%s\n\nFRAGMENTO SELECCIONADO:\n%s\n\nINSTRUCCIÓN:\n%s",
		relPath, truncateMarked(fileContent, maxDiffChars), selection, instruction)

	result, err := o.Invoke(ctx, runID, TaskInline, Invocation{
		// Always the built-in prompt: there is no override path for this one, because the answer
		// is spliced straight into a file and its shape is not the user's to change.
		SystemPrompt: Prompt(PromptInlineEdit),
		// The instruction itself travels once, in the payload's INSTRUCCIÓN section; sending it here
		// too put it in front of the model twice.
		Prompt:       inlineEditRequest,
		StdinContent: payload,
		ReadOnly:     true,
	}, false)
	if err != nil {
		return "", err
	}
	return StripCodeFence(result.Text), nil
}

// ApplyFindingFix lets an agent fix a review finding in the working tree (AI-026).
//
// The only operation that writes, and the two things it does differently both follow from that:
// the user's general tool list is **ignored** in favour of the engine's fixed write set — clicking
// "fix" is itself the write-access opt-in — and edits are auto-approved, because there is no way
// to answer a permission prompt headlessly.
func (o Operations) ApplyFindingFix(ctx context.Context, runID, findingPrompt, workingDir string) (string, error) {
	config := o.router.Resolve(ctx, TaskFix)

	if !agentic(config.Provider) {
		// A backstop: the UI already hides "fix with AI" for these. VERBATIM, Spanish, and it
		// names the alternatives because "not supported" alone leaves the user nowhere to go.
		return "", errors.New("Este proveedor no puede editar archivos. Usa Claude, Gemini u opencode.") //nolint:staticcheck // ST1005: VERBATIM
	}

	result, err := o.invokeWith(ctx, runID, config, Invocation{
		SystemPrompt:     Prompt(PromptFixFinding),
		Prompt:           findingPrompt,
		WorkingDir:       workingDir,
		AutoApproveEdits: true,
		AllowedTools:     fixTools(config.Provider),
		// Not read-only: repeating it would apply the agent's edits twice.
		ReadOnly: false,
	}, false)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(result.Text), nil
}

// agentic reports whether an engine has a tool loop at all. The two HTTP engines are plain
// completion endpoints: no tools, no repository, nothing to edit with.
func agentic(provider string) bool {
	return EngineFor(provider).Transport() == TransportSubprocess
}

// fixTools is the write set a fix runs with.
//
// opencode's names are flagged unverified in the original and are **never actually passed** — its
// CLI has no allow-list flag, so its write access comes entirely from `--auto` (AMBIGUOUS-AI-a).
// They are kept so the two engines that do read the list behave the same.
func fixTools(provider string) []string {
	if provider == "opencode" {
		return []string{"read", "edit", "write", "bash", "grep", "glob"}
	}
	return []string{"Read", "Edit", "Write", "Bash", "Grep", "Glob"}
}

// ---- shared helpers -------------------------------------------------------------------------------

// truncate cuts text to a number of **characters**, never bytes: cutting mid-character sends
// invalid UTF-8 to the model and fails the whole response rather than shortening it.
func truncate(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

// truncateMarked cuts like truncate and **says so**: a model that does not know its input stops
// there describes the first part as if it were all of it.
func truncateMarked(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) +
		fmt.Sprintf("\n[truncated: %d more characters not shown]", len(runes)-limit)
}

// StripCodeFence removes one outer fence (AI-018).
//
// Applied to the results meant to be used verbatim — a file, an editor selection, a commit message,
// a rewritten schema — because some models wrap their answer in a fence despite being told not to,
// and those backticks would go into the repository's history or into the user's buffer.
//
// **One** fence, and only an outer one: a genuinely fenced block inside the intended content does
// not survive a round trip, which is what the original does and what the tests pin.
//
// Exported because the schema assistant applies it to one of its three modes and not the other two
// — stripping a review's first fenced block would eat a finding (`DBML-016`).
func StripCodeFence(text string) string {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "```") {
		return trimmed
	}

	// Past the opening fence's whole line, which may carry a language tag.
	_, rest, found := strings.Cut(trimmed, "\n")
	if !found {
		return trimmed
	}

	// Without a closing fence, before is the whole rest.
	before, _, _ := strings.CutLast(rest, "```")
	return strings.TrimSpace(before)
}
