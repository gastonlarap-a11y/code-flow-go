package ai

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/gastonlarap-a11y/code-flow/backend/shared/extradirs"
	"github.com/google/uuid"
)

// The three remaining subprocess engines.
//
// What separates them is not capability but where each CLI will accept a multi-line brief. Codex's
// positional argument is a fixed pointer sentence and the real instructions arrive on stdin;
// opencode reads no stdin at all and takes an attached file; agy reads neither and carries
// everything inline until the brief outgrows the argument limit. Every one of those is a property
// of the CLI, not a preference.

// briefSeparator joins the ask to its data, VERBATIM. Every engine that composes a brief uses it,
// so a prompt template written for one reads the same to another.
const briefSeparator = "\n\n----- INPUT -----\n\n"

// composeBrief is system prompt, then ask, then data — the order every engine shares.
func composeBrief(inv Invocation) string {
	var parts []string
	if inv.SystemPrompt != "" {
		parts = append(parts, inv.SystemPrompt)
	}
	if inv.Prompt != "" {
		parts = append(parts, inv.Prompt)
	}
	brief := strings.Join(parts, "\n\n")

	if inv.StdinContent != "" {
		brief += briefSeparator + inv.StdinContent
	}
	return brief
}

// ---- Codex ---------------------------------------------------------------------------------------

// codexPointer is the CLI's single positional argument. VERBATIM, single-line and ASCII.
//
// Kept shim-safe even though Codex is a native binary: a multi-line prompt template simply never
// touches argv here, which is one fewer platform difference to remember.
const codexPointer = "Follow the instructions in the input piped on stdin and reply with only the requested output."

// CodexCommands drives the `codex` CLI — a ChatGPT subscription at a flat fee, which is what
// separates it from the OpenAI engine paying per token against the same company's API.
type CodexCommands struct {
	// SchemaPath is the file `--output-schema` reads, written by PrepareCodex when the invocation
	// carries a schema (AI-061).
	SchemaPath string
}

// PrepareCodex writes the invocation's output schema to a scratch file, when there is one. The
// cleanup removes it on every exit path, like the other engines' scratch files.
func PrepareCodex(inv Invocation) (CodexCommands, func(), error) {
	if inv.OutputSchema == "" {
		return CodexCommands{}, func() {}, nil
	}
	file, err := os.CreateTemp("", codexSchemaPrefix+"*.json")
	if err != nil {
		return CodexCommands{}, func() {}, fmt.Errorf("writing the output schema: %w", err)
	}
	path := file.Name()
	cleanup := func() { _ = os.Remove(path) } // best effort: the start-up sweep claims a leftover
	if _, err := file.WriteString(inv.OutputSchema); err != nil {
		_ = file.Close() // the write error is the one worth reporting
		cleanup()
		return CodexCommands{}, func() {}, fmt.Errorf("writing the output schema: %w", err)
	}
	if err := file.Close(); err != nil {
		cleanup()
		return CodexCommands{}, func() {}, fmt.Errorf("writing the output schema: %w", err)
	}
	return CodexCommands{SchemaPath: path}, cleanup, nil
}

// BuildCommand assembles `codex exec`.
func (c CodexCommands) BuildCommand(inv Invocation) []string {
	args := []string{"exec"}

	// Context folders (AGT-028). Codex reads outside its working directory without a grant
	// (measured with `codex sandbox`, 0.153.2), so only the ones it may write to are named, and
	// only for a run that writes at all. Before `resume`, where the CLI takes it for both forms.
	if inv.AutoApproveEdits {
		for _, dir := range extradirs.Writable(inv.ExtraDirs) {
			args = append(args, "--add-dir", dir)
		}
	}

	// `resume <id>` is a subcommand of exec and goes before the prompt argument.
	if inv.SessionID != "" {
		args = append(args, "resume", inv.SessionID)
	}
	args = append(args, codexPointer, "--skip-git-repo-check")

	if inv.Model != "" {
		args = append(args, "--model", inv.Model)
	}
	// AI-064. A configuration key, as the approval policy below is: `exec` has no flag for it, and
	// `-c` overrides what the person's `config.toml` says for this run alone.
	if inv.Effort != "" {
		args = append(args, "-c", `model_reasoning_effort="`+inv.Effort+`"`)
	}

	sandbox := "read-only"
	if inv.AutoApproveEdits {
		sandbox = "workspace-write"
	}
	args = append(args, "--sandbox", sandbox)

	// The config-key form rather than the flag: `codex exec` errors on `--ask-for-approval` as of
	// 0.145 while the config key works on every version.
	args = append(args, "-c", `approval_policy="never"`)

	// The sandbox's workspace root and the process's working directory are two separate things to
	// Codex, so both are set.
	if inv.WorkingDir != "" {
		args = append(args, "--cd", inv.WorkingDir)
	}
	// Verified against codex-cli 0.153.2 with the findings schema: the final message on stdout is
	// then exactly the JSON object.
	if c.SchemaPath != "" {
		args = append(args, "--output-schema", c.SchemaPath)
	}
	return args
}

// StdinPayload is the whole brief: the positional argument is a pointer to it.
func (CodexCommands) StdinPayload(inv Invocation) string {
	brief := codexPointer
	if inv.SystemPrompt != "" {
		brief = inv.SystemPrompt + "\n\n" + brief
	}
	if inv.Prompt != "" {
		brief += "\n\n" + inv.Prompt
	}
	if inv.StdinContent != "" {
		brief += briefSeparator + inv.StdinContent
	}
	return brief
}

// codexSessionLine matches the human-readable preamble's session line.
//
// Leniently, and on purpose: the banner is prose the CLI prints for a person, not a committed
// format. A preamble that changes shape costs continuity — a fresh session next turn — rather than
// resuming an unrelated rollout, which is the better of the two failures.
var codexSessionLine = regexp.MustCompile(`(?i)session[ _]id:\s*([0-9a-f-]{8,})`)

// CodexInterpreter reads the reply from stdout, with stderr as progress.
type CodexInterpreter struct{ Binary string }

// Interpret takes stdout as the final agent message.
func (c CodexInterpreter) Interpret(stdout, stderr string, exitCode int) (Result, error) {
	session := ""
	if match := codexSessionLine.FindStringSubmatch(stderr); len(match) == 2 {
		session = match[1]
	}

	if exitCode != 0 {
		return Result{}, errors.New(Classify(FailureDetail(c.Binary, exitCode, stdout, stderr), false))
	}
	// Quota is tested over successful output too — that is BUG-AI-b's placement, shared by every
	// engine.
	text := strings.TrimSpace(stdout)
	if QuotaSignal(stderr) {
		return Result{}, errors.New(MarkQuota(text))
	}
	if text == "" {
		return Result{}, silentSuccess(c.Binary, stderr)
	}
	return Result{Text: text, SessionID: session}, nil
}

// ---- agy (the Antigravity CLI, labelled Gemini) ---------------------------------------------------

// inlineLimit is where a brief stops travelling inside the argument.
//
// A review diff alone can reach 120 000 characters, well past Windows' ~32k argv limit. Below the
// limit the brief is inline, which is simpler and leaves no file to clean up.
const inlineLimit = 12_000

// agySessionSentinel is what this engine reported as a session id before 3.43. VERBATIM.
//
// It identifies nothing: it was all there was while `agy -p` printed no id, and the engine resumed
// with `--continue`. That flag resumes agy's most recent conversation **of any folder** (measured:
// agy 1.5.25, run in an empty directory, it continued one started elsewhere), so two chats — or a
// chat and the person's own terminal — read each other's context (DIVERGENCE-AI-b, closed). A run
// now reports the conversation's own id (agyReply) and resumes it with `--conversation`; the
// sentinel is still what a chat stored by an older build carries, and still means `--continue`,
// and what an agy too old to answer in JSON is given.
const agySessionSentinel = "agy-last"

// agyReply is what `agy -p --output-format json` prints on stdout: one object, on success and on
// failure alike (measured: agy 1.5.25).
type agyReply struct {
	ConversationID string `json:"conversation_id"`
	Status         string `json:"status"`
	Response       string `json:"response"`
	Error          string `json:"error"`
	Usage          struct {
		// InputTokens counts the cached part too: with cache_read_tokens above zero, total_tokens
		// was still input_tokens + output_tokens.
		InputTokens     int64 `json:"input_tokens"`
		OutputTokens    int64 `json:"output_tokens"`
		CacheReadTokens int64 `json:"cache_read_tokens"`
		TotalTokens     int64 `json:"total_tokens"`
	} `json:"usage"`
}

// parseAgyReply reads stdout as agy's JSON object, answering false for anything else — the plain
// text an agy that predates the format prints.
func parseAgyReply(stdout string) (agyReply, bool) {
	text := strings.TrimSpace(stdout)
	if !strings.HasPrefix(text, "{") {
		return agyReply{}, false
	}
	var reply agyReply
	if err := json.Unmarshal([]byte(text), &reply); err != nil {
		return agyReply{}, false
	}
	// Any object parses into a struct of optional fields; these two are what makes it agy's.
	if reply.Status == "" && reply.ConversationID == "" {
		return agyReply{}, false
	}
	return reply, true
}

// usage is the run's spend as agy counted it, nil when it counted nothing: an unmeasured run must
// never read as a free one. agy names no price.
func (r agyReply) usage() *Usage {
	if r.Usage.TotalTokens <= 0 {
		return nil
	}
	cached := min(max(r.Usage.CacheReadTokens, 0), r.Usage.TotalTokens)
	return &Usage{BilledTokens: r.Usage.TotalTokens - cached, CachedTokens: cached}
}

// agyEffortInModel matches a model that already says how hard to think: `gemini-4-neon-high`, or
// the label `Gemini 4 Neon (High)`.
var agyEffortInModel = regexp.MustCompile(`(?i)(-|\()(low|medium|high|xhigh|max)\)?$`)

// agyEffort is the `--effort` to send beside model, "" for none.
//
// agy's models carry their effort in their name, and it refuses the two together (measured:
// `--model gemini-4-hydrogen-low --effort high` → "conflicts with --effort=high"; a family id,
// `--model gemini-4-hydrogen --effort low`, runs). So a model that names a level keeps it and the
// effort asked for is dropped, as an effort an engine does not take always is (AI-064).
func agyEffort(model, effort string) string {
	if effort == "" || agyEffortInModel.MatchString(model) {
		return ""
	}
	return effort
}

// AgyCommands drives `agy`. The provider is labelled Gemini because that is the login the user
// picks; the binary is not called gemini and that is deliberate (DIVERGENCE-AI-a).
type AgyCommands struct {
	// BriefPath is set by PrepareBrief when the brief was too large to pass inline. The runner
	// deletes the directory it lives in once the invocation ends.
	BriefPath string
}

// PrepareBrief writes an oversized brief to a scratch directory, returning the commands to use.
//
// A directory rather than a bare file because `--add-dir` grants agy a directory, and because the
// scratch sweep claims the whole entry at once. The caller deletes it on every exit path — reply,
// CLI error, launch failure or cancellation — which is what closed BUG-AI-a.
func PrepareBrief(inv Invocation) (AgyCommands, func(), error) {
	brief := composeBrief(inv)
	if len([]rune(brief)) <= inlineLimit {
		return AgyCommands{}, func() {}, nil
	}

	dir := filepath.Join(os.TempDir(), agyPrefix+uuid.NewString())
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return AgyCommands{}, func() {}, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }

	path := filepath.Join(dir, "brief.txt")
	if err := os.WriteFile(path, []byte(brief), 0o600); err != nil {
		cleanup()
		return AgyCommands{}, func() {}, err
	}
	return AgyCommands{BriefPath: path}, cleanup, nil
}

// BuildCommand assembles `agy -p …`.
func (a AgyCommands) BuildCommand(inv Invocation) []string {
	args := []string{"-p"}

	if a.BriefPath == "" {
		args = append(args, composeBrief(inv))
	} else {
		args = append(args,
			fmt.Sprintf("Read the file at %s and follow the instructions it contains.", a.BriefPath),
			"--add-dir", filepath.Dir(a.BriefPath))
	}

	// ModelID again, although the router already ran it: a model can also arrive from a task's
	// template or a workspace's agent, and a listing line kept whole is refused by agy.
	model := ModelID(inv.Model)
	if model != "" {
		args = append(args, "--model", model)
	}
	if effort := agyEffort(model, inv.Effort); effort != "" {
		args = append(args, "--effort", effort)
	}

	// Permissions are all-or-nothing here: agy has no granular allow-list flag, so reading the
	// brief file headlessly needs the same flag that lets it write.
	if inv.AutoApproveEdits || a.BriefPath != "" {
		args = append(args, "--dangerously-skip-permissions")
	}
	switch inv.SessionID {
	case "":
	case agySessionSentinel:
		args = append(args, "--continue")
	default:
		args = append(args, "--conversation", inv.SessionID)
	}
	// The one form that names the conversation and counts its tokens (agyReply).
	return append(args, "--output-format", "json")
}

// StdinPayload is empty: `-p` does not read stdin. That is a **declaration** rather than an
// omission — AI-054 reads it to tell a broken pipe from an engine that never wanted one.
func (AgyCommands) StdinPayload(Invocation) string { return "" }

// AgyInterpreter reads stdout; any banner goes to stderr and is ignored on success.
type AgyInterpreter struct{ Binary string }

// Interpret answers the reply, the conversation it belongs to and what it spent.
//
// stdout is agy's JSON object. Plain text is still read as the reply, under the sentinel: that is
// what an agy without the format prints, and failing a run that answered would be the worse reading.
func (a AgyInterpreter) Interpret(stdout, stderr string, exitCode int) (Result, error) {
	reply, structured := parseAgyReply(stdout)
	if exitCode != 0 {
		// The object's own `error` is the sentence; the object around it is noise in a banner.
		if structured && strings.TrimSpace(stderr) == "" {
			stdout = reply.Error
		}
		return Result{}, errors.New(Classify(FailureDetail(a.Binary, exitCode, stdout, stderr), false))
	}

	text, session := strings.TrimSpace(stdout), agySessionSentinel
	if structured {
		text = strings.TrimSpace(reply.Response)
		if reply.ConversationID != "" {
			session = reply.ConversationID
		}
		// Exit 0 with an error in the object: said by agy, so it is the detail (AI-037).
		if text == "" && strings.TrimSpace(reply.Error) != "" && strings.TrimSpace(stderr) == "" {
			stderr = reply.Error
		}
	}
	if QuotaSignal(stderr) {
		return Result{}, errors.New(MarkQuota(text))
	}
	if text == "" {
		return Result{}, silentSuccess(a.Binary, stderr)
	}
	return Result{Text: text, SessionID: session, Usage: reply.usage()}, nil
}

// ---- opencode -------------------------------------------------------------------------------------

// openCodePointer is the positional argument. VERBATIM, single-line and ASCII.
//
// It **must** come before `--file`, which is variadic and would otherwise swallow it as another
// attachment.
const openCodePointer = "Read the attached file and follow the instructions it contains."

// OpenCodeCommands drives `opencode run`.
//
// Three constraints shape it, all verified against a live run: the CLI reads no piped stdin, there
// is no system-prompt flag, and on Windows an npm-installed `opencode.cmd` runs through cmd.exe,
// which rejects any argument containing a newline — while every prompt template is multi-line.
// So the whole brief goes to a file.
type OpenCodeCommands struct{ PayloadPath string }

// PreparePayload writes the brief to a scratch file.
func PreparePayload(inv Invocation) (OpenCodeCommands, func(), error) {
	path := filepath.Join(os.TempDir(), openCodePrefix+uuid.NewString()+".txt")
	if err := os.WriteFile(path, []byte(composeBrief(inv)), 0o600); err != nil {
		return OpenCodeCommands{}, func() {}, err
	}
	return OpenCodeCommands{PayloadPath: path}, func() { _ = os.Remove(path) }, nil
}

// BuildCommand assembles `opencode run`.
func (o OpenCodeCommands) BuildCommand(inv Invocation) []string {
	args := []string{"run", openCodePointer}

	// Always set, not optional: it is the only way to recover the real session id.
	args = append(args, "--format", "json")

	if inv.Model != "" {
		args = append(args, "--model", inv.Model)
	}
	if inv.AutoApproveEdits {
		args = append(args, "--auto")
	}
	// The planning agent denies edits by its own rules: what holds a read-only agent turn, since
	// nothing else bounds this CLI (AI-063).
	if inv.PlanMode {
		args = append(args, "--agent", openCodePlanAgent)
	}
	if inv.WorkingDir != "" {
		args = append(args, "--dir", inv.WorkingDir)
	}
	if inv.SessionID != "" {
		args = append(args, "--session", inv.SessionID)
	}
	if o.PayloadPath != "" {
		args = append(args, "--file", o.PayloadPath)
	}
	return args
}

// openCodePlanAgent is the agent OpenCode ships that reads and plans without editing.
const openCodePlanAgent = "plan"

// StdinPayload is empty: the CLI does not read stdin.
func (OpenCodeCommands) StdinPayload(Invocation) string { return "" }

// openCodeEvent is one line of the JSON event stream.
type openCodeEvent struct {
	Type      string `json:"type"`
	SessionID string `json:"sessionID"`
	Part      struct {
		Text   string   `json:"text"`
		Cost   *float64 `json:"cost"`
		Tokens *struct {
			Input     int64 `json:"input"`
			Output    int64 `json:"output"`
			Reasoning int64 `json:"reasoning"`
			Cache     struct {
				Read  int64 `json:"read"`
				Write int64 `json:"write"`
			} `json:"cache"`
		} `json:"tokens"`
	} `json:"part"`
	Error struct {
		Name string `json:"name"`
		Data struct {
			Message string `json:"message"`
		} `json:"data"`
	} `json:"error"`
}

// staleSessionHint is the Spanish, actionable replacement for a bare "Session not found".
//
// VERBATIM. The app re-sends the dead session id on every turn, so the raw CLI message gives the
// user no hint why the conversation looks permanently broken.
const staleSessionHint = "Esta conversación ya no existe en opencode. Empieza una nueva."

// OpenCodeInterpreter reads the event stream.
type OpenCodeInterpreter struct{ Binary string }

// Interpret judges an error event **before** the exit status.
//
// opencode can emit one on an otherwise zero-exit run — an expired provider token does exactly
// that — so the status alone would report success and hand the caller an empty reply.
func (o OpenCodeInterpreter) Interpret(stdout, stderr string, exitCode int) (Result, error) {
	texts, failure, session, parsed, spent := parseOpenCodeEvents(stdout)

	// What a failed run spent is kept with it: the caller charges a failed turn too.
	if failure != "" {
		return Result{Usage: spent}, errors.New(Classify(withStaleSessionHint(failure), false))
	}
	if exitCode != 0 {
		detail := FailureDetail(o.Binary, exitCode, stdout, stderr)
		return Result{Usage: spent}, errors.New(Classify(withStaleSessionHint(detail), false))
	}

	// No parseable event at all: a build that ignored the format flag. Plain stdout is the reply,
	// just without a session id.
	if !parsed {
		return Result{Text: strings.TrimSpace(stdout)}, nil
	}
	return Result{Text: strings.Join(texts, "\n"), SessionID: session, Usage: spent}, nil
}

// withStaleSessionHint rewrites the CLI's own bare message, matched anywhere and case-insensitively.
func withStaleSessionHint(detail string) string {
	if strings.Contains(strings.ToLower(detail), "session not found") {
		return staleSessionHint
	}
	return detail
}

// parseOpenCodeEvents reads the stream, taking the session id off the first event that carries one.
//
// Including an error event: a failed run can still report which session it failed in, which is
// what lets the next turn avoid reusing it.
//
// Usage is the sum of every `step_finish`: one a model call, each reporting its own tokens and
// cost. Nil when no step reported either — an unmeasured run must not read as a free one.
func parseOpenCodeEvents(stdout string) (texts []string, failure, session string, parsed bool, spent *Usage) {
	texts = make([]string, 0, 8)

	for line := range strings.SplitSeq(stdout, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var event openCodeEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			continue
		}
		parsed = true

		if session == "" && event.SessionID != "" {
			session = event.SessionID
		}
		switch event.Type {
		case "text":
			if text := strings.TrimSpace(event.Part.Text); text != "" {
				texts = append(texts, text)
			}
		case "error":
			failure = combineOpenCodeError(event)
		case "step_finish":
			spent = addOpenCodeStep(spent, event)
		}
	}
	return texts, failure, session, parsed, spent
}

// addOpenCodeStep adds one step's account to the run's. Fresh input excludes cache reads, which
// are kept apart as every engine's are; reasoning is billed as output.
func addOpenCodeStep(spent *Usage, event openCodeEvent) *Usage {
	tokens, cost := event.Part.Tokens, event.Part.Cost
	if tokens == nil && cost == nil {
		return spent
	}
	if spent == nil {
		spent = &Usage{}
	}
	if tokens != nil {
		spent.BilledTokens += max(tokens.Input, 0) + max(tokens.Output, 0) + max(tokens.Reasoning, 0) + max(tokens.Cache.Write, 0)
		spent.CachedTokens += max(tokens.Cache.Read, 0)
	}
	if cost != nil {
		spent.CostUSD += max(*cost, 0)
	}
	return spent
}

func combineOpenCodeError(event openCodeEvent) string {
	name, message := event.Error.Name, event.Error.Data.Message
	switch {
	case name != "" && message != "":
		return name + ": " + message
	case message != "":
		return message
	default:
		return name
	}
}
