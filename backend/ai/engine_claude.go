package ai

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/gastonlarap-a11y/code-flow/backend/shared/extradirs"
	"github.com/gastonlarap-a11y/code-flow/backend/shared/protected"
)

// The Claude CLI (AI-028 … AI-031).
//
// It is the default engine — everything unrecognised resolves here — so its two peculiarities
// carry the most weight: it streams one JSON event per line while it runs, and it reports its own
// failures on **stdout** while exiting non-zero and leaving stderr empty.

// ClaudeCommands builds argv and the stdin payload for the Claude CLI.
type ClaudeCommands struct{}

// BuildCommand assembles the arguments after the binary name.
//
// `--output-format stream-json --verbose` together are the only combination the CLI accepts
// alongside `-p`, and they are chosen rather than tolerated: plain `json` prints nothing until the
// process exits, so the activity log would stay empty for a nine-minute review and then fill at
// once. One JSON event per line is what makes it live.
func (ClaudeCommands) BuildCommand(inv Invocation) []string {
	args := []string{"-p", inv.Prompt}

	if inv.SystemPrompt != "" {
		args = append(args, "--append-system-prompt", inv.SystemPrompt)
	}
	if inv.Model != "" {
		args = append(args, "--model", inv.Model)
	}
	// AI-064. The CLI ignores a value it does not know, with a warning, and takes its default;
	// `CLAUDE_CODE_EFFORT_LEVEL` in the person's environment wins over the flag.
	if inv.Effort != "" {
		args = append(args, "--effort", inv.Effort)
	}

	// Context folders (AGT-028): every one granted with a single `--add-dir`, which takes several
	// values and is ended by the flag after it, and the rules that keep the run from editing the
	// ones it may only read. `--settings` still applies under `--setting-sources user`, and a
	// deny rule there wins over any allow. Verified with Claude Code 2.1.337 (2026-12-05).
	//
	// The workspace's protected commands (AGT-030) are denied in the same file: nobody is there to
	// approve one, and a deny holds under `--dangerously-skip-permissions` too (measured, see the
	// protected package).
	deny := protected.ClaudeRules(inv.DenyCommands)
	if len(inv.ExtraDirs) > 0 {
		args = append(args, "--add-dir")
		args = append(args, extradirs.Paths(inv.ExtraDirs)...)
		deny = append(extradirs.ClaudeDeny(inv.ExtraDirs), deny...)
	}
	// What the workspace allows its agents without asking (AI-066) travels in the same file rather
	// than in `--allowedTools`: a rule is a command line, with the spaces and commas of one, and
	// that flag splits its value on both. A deny still wins over it.
	permissions := make(map[string]any, 2)
	if len(deny) > 0 {
		permissions["deny"] = deny
	}
	if len(inv.AllowRules) > 0 {
		permissions["allow"] = inv.AllowRules
	}
	settings := make(map[string]any, 2)
	if len(permissions) > 0 {
		settings["permissions"] = permissions
	}
	// A run left to the classifier (AI-067) carries the one rule of the workspace's choice the
	// classifier would not otherwise know: a command the sandbox stopped may be retried outside
	// it. Beside the classifier's own rules, never instead of them.
	if inv.Classify {
		settings["autoMode"] = map[string]any{"allow": []string{protected.ClassifierDefaults, protected.SandboxRetryRule}}
	}
	if len(settings) > 0 {
		// Marshalling maps of string slices cannot fail.
		encoded, _ := json.Marshal(settings)
		args = append(args, "--settings", string(encoded))
	}

	// The workspace's skills, as a plugin of this run alone (AI-068). `--add-dir` loads a folder's
	// `.claude/skills` only with the `project` setting source, which the line below leaves out;
	// a plugin folder loads under `user` alone, in print mode, and its skill's own files can be
	// read by a run held to reading — measured 2026-12-07 (Claude Code 2.1.337).
	if inv.SkillsPlugin != "" {
		args = append(args, "--plugin-dir", inv.SkillsPlugin)
	}

	args = append(args, "--output-format", "stream-json", "--verbose")

	// `--setting-sources user` keeps the *analysed* repository's own configuration out of the run.
	// Without it a project's `.claude/settings.json` applied — its hooks, plugins and LSP servers
	// all loaded — and a Stop hook that type-checks and lints ran inside CodeFlow's analysis,
	// holding the process open long after the review had finished. Observed live 2026-08-02.
	args = append(args, "--setting-sources", "user")

	// Three states, not two (AI-047): nil is "unset" and leaves the CLI's own defaults; an empty
	// list is "none" — what a review below `ultra` and every link review ask for (REVIEW-039); a
	// list is what exists and runs. Testing only the length used to send nothing for "none", so
	// those runs got every default tool.
	switch {
	case inv.AllowedTools == nil:
	case len(inv.AllowedTools) == 0:
		// `--tools ""` removes only the built-in set: the user's own MCP servers — claude.ai
		// connectors included, 47 tools across Gmail, Calendar, Drive and Docs on the machine
		// measured 2026-10-14 — stay loaded. Strict MCP with no config is what makes it zero. A
		// run that brings its own config keeps it; the flag is added below with that path.
		args = append(args, "--tools", "")
		if inv.MCPConfig == "" {
			args = append(args, "--strict-mcp-config")
		}
	default:
		// Both flags, and the difference is the whole point: `--allowedTools` names what runs
		// without asking, `--tools` names what *exists*. Passing only the former changed nothing
		// measurable — Bash stayed available and went on being called seventeen times in a review
		// that took nine minutes.
		//
		// A run can also have tools that exist and are not approved (AI-066): a call to one is
		// refused, and listed in the result's `permission_denials`, unless a rule allows it.
		exist, approved := union(inv.AllowedTools, inv.Tools), approvedAhead(inv.AllowedTools)
		// A run that names its tools has no way to open a skill unless the tool that opens one is
		// among them (AI-068): the skill was listed to the model and never used — measured
		// 2026-12-07 (Claude Code 2.1.337). The tool hands over a skill's text and nothing else,
		// so it joins a run that only reads without making it one that writes.
		if inv.SkillsPlugin != "" {
			exist, approved = append(exist, skillTool), append(approved, skillTool)
		}
		args = append(args, "--tools", strings.Join(exist, ","))
		if len(approved) > 0 {
			args = append(args, "--allowedTools", strings.Join(approved, ","))
		}
		// A run that names its tools and brings no servers of its own cannot call the person's:
		// none is approved. They were still started and their tools described to the model —
		// measured 2026-12-06 (Claude Code 2.1.337), four claude.ai connectors beside six
		// built-in tools. A list that names a server keeps them: somebody chose it.
		if inv.MCPConfig == "" && !namesServer(inv.AllowedTools) && !namesServer(inv.Tools) {
			args = append(args, "--strict-mcp-config")
		}
	}
	switch {
	case inv.Classify:
		// Claude Code's own classifier decides what no rule approved (AI-067), a command that
		// asks to leave the sandbox included — which `acceptEdits` and `dontAsk` both refuse a run
		// nobody attends. Measured 2026-12-07 (Claude Code 2.1.337): `docker ps | head`, refused
		// inside the sandbox and again outside it under `acceptEdits`, ran outside it under `auto`;
		// a compound command that only reads, refused under `dontAsk`, ran. A deny rule still
		// wins: `git commit` and `cd . && git commit` were both refused and listed.
		args = append(args, "--permission-mode", "auto")
	case inv.AutoApproveEdits:
		args = append(args, "--permission-mode", "acceptEdits")
	case inv.DenyUnapproved, onlyReads(inv):
		// The mode is named rather than left to the person's own settings, which decide it for a
		// run that names none: measured 2026-12-06 (Claude Code 2.1.337), the same calls that
		// `dontAsk` refused — `git format-patch -o`, a web fetch — ran with no flag on a machine
		// whose default mode approves them. A run that only reads is held the same way: a file
		// outside its folders is refused whatever that machine's mode would have said, and its
		// structured answer still arrives (measured the same day).
		args = append(args, "--permission-mode", "dontAsk")
	}
	if inv.MCPConfig != "" {
		args = append(args, "--mcp-config", inv.MCPConfig, "--strict-mcp-config")
	}
	if inv.SessionID != "" {
		args = append(args, "--resume", inv.SessionID)
	}
	// The answer then arrives validated as the result event's `structured_output` (AI-061).
	if inv.OutputSchema != "" {
		args = append(args, "--json-schema", inv.OutputSchema)
	}
	return args
}

// StdinPayload is the data, piped: this CLI does read stdin.
func (ClaudeCommands) StdinPayload(inv Invocation) string { return inv.StdinContent }

// claudeResult is the terminal event of the stream.
type claudeResult struct {
	Type      string `json:"type"`
	IsError   bool   `json:"is_error"`
	Result    string `json:"result"`
	SessionID string `json:"session_id"`
	// StructuredOutput is the answer of a run given `--json-schema`, already validated by the CLI.
	StructuredOutput json.RawMessage `json:"structured_output"`
	ModelUsage       map[string]struct {
		InputTokens int `json:"inputTokens"`
	} `json:"modelUsage"`
	// What the run spent (measured 2026-12-04, Claude Code 2.1.336): present on every result,
	// whatever the account — a subscription still gets a list-price `total_cost_usd`.
	TotalCostUSD *float64 `json:"total_cost_usd"`
	Usage        *struct {
		InputTokens         int64 `json:"input_tokens"`
		OutputTokens        int64 `json:"output_tokens"`
		CacheCreationTokens int64 `json:"cache_creation_input_tokens"`
		CacheReadTokens     int64 `json:"cache_read_input_tokens"`
	} `json:"usage"`
	// The calls nothing approved (AI-066; measured 2026-12-06, Claude Code 2.1.337): one entry per
	// refused call, with the input the model gave it.
	PermissionDenials []struct {
		ToolName  string `json:"tool_name"`
		ToolInput struct {
			Command  string `json:"command"`
			URL      string `json:"url"`
			Query    string `json:"query"`
			FilePath string `json:"file_path"`
			// Set on a command the model asked to run outside the sandbox (AI-067; measured
			// 2026-12-07, Claude Code 2.1.337).
			Outside bool `json:"dangerouslyDisableSandbox"`
		} `json:"tool_input"`
	} `json:"permission_denials"`
}

// refused is what the run was refused, nil when it was refused nothing.
func (r claudeResult) refused() []Refusal {
	if len(r.PermissionDenials) == 0 {
		return nil
	}
	out := make([]Refusal, 0, len(r.PermissionDenials))
	for _, denial := range r.PermissionDenials {
		input := denial.ToolInput
		out = append(out, Refusal{
			Tool:    denial.ToolName,
			What:    firstNonBlank(input.Command, input.URL, input.Query, input.FilePath),
			Outside: input.Outside,
		})
	}
	return out
}

// firstNonBlank is the first of values with something in it, "" when none has.
func firstNonBlank(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// union is first and then whatever of second it does not hold yet, in order.
func union(first, second []string) []string {
	out := slices.Clone(first)
	for _, name := range second {
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// skillTool is the built-in tool that opens a skill.
const skillTool = "Skill"

// readsWhereItRuns are the tools that need no approval inside the run's folder and the folders
// added to it, and are refused everywhere else unless named bare in `--allowedTools`.
var readsWhereItRuns = map[string]bool{"Read": true, "Grep": true, "Glob": true}

// approvedAhead is what a run's tools are approved for without asking (AI-066): all of them but
// the three that read. Named bare there, `Read` opens every file the person can — measured
// 2026-12-06 (Claude Code 2.1.337), `/etc/hosts` from a review's folder. Left out, the same call
// is refused and listed, and reading in the run's own folder and its context folders goes on as
// before, under `dontAsk` and the default mode alike.
func approvedAhead(tools []string) []string {
	out := make([]string, 0, len(tools))
	for _, tool := range tools {
		if !readsWhereItRuns[tool] {
			out = append(out, tool)
		}
	}
	return out
}

// onlyReads reports whether the run names its tools and every one of them reads its folders or
// belongs to a server: a review, a judge, a question to the code map.
func onlyReads(inv Invocation) bool {
	if len(inv.AllowedTools) == 0 {
		return false
	}
	for _, tool := range union(inv.AllowedTools, inv.Tools) {
		if !readsWhereItRuns[tool] && !strings.HasPrefix(tool, "mcp__") {
			return false
		}
	}
	return true
}

// namesServer reports whether tools holds a tool of an MCP server.
func namesServer(tools []string) bool {
	return slices.ContainsFunc(tools, func(tool string) bool { return strings.HasPrefix(tool, "mcp__") })
}

// spent is the run's usage, nil when the event carried none.
func (r claudeResult) spent() *Usage {
	if r.Usage == nil {
		return nil
	}
	usage := &Usage{
		BilledTokens: r.Usage.InputTokens + r.Usage.OutputTokens + r.Usage.CacheCreationTokens,
		CachedTokens: r.Usage.CacheReadTokens,
	}
	if r.TotalCostUSD != nil {
		usage.CostUSD = *r.TotalCostUSD
	}
	return usage
}

// ClaudeInterpreter turns the stream into a reply.
type ClaudeInterpreter struct{ Binary string }

// Interpret reads the last `{"type":"result"}` line of the stream.
//
// **Stdout is parsed before the exit status is looked at**, and the order is the rule rather than
// an implementation detail. Under this output format the CLI reports an expired login or an
// unknown model as `{"is_error":true,"result":"<reason>"}` on stdout while leaving stderr empty
// and exiting non-zero. Branching on the exit status first reports an empty stderr and throws away
// the only copy of the reason.
func (c ClaudeInterpreter) Interpret(stdout, stderr string, exitCode int) (Result, error) {
	payload, found := lastResultPayload(stdout)

	if found {
		text := strings.TrimSpace(payload.Result)
		if payload.IsError {
			return Result{}, errors.New(Classify(text, false))
		}
		// With a schema the text result is often a sentence about the answer; the object is the
		// answer.
		if structured := strings.TrimSpace(string(payload.StructuredOutput)); structured != "" && structured != "null" {
			text = structured
		}
		return Result{Text: text, SessionID: payload.SessionID, Usage: payload.spent(), Refused: payload.refused()}, nil
	}

	if exitCode != 0 {
		return Result{}, errors.New(Classify(FailureDetail(c.Binary, exitCode, stdout, stderr), false))
	}

	// A zero exit with no terminal event: a CLI that ignored the flag, or a build that does not
	// stream. The whole buffer is the reply rather than an error — the run succeeded.
	return Result{Text: strings.TrimSpace(stdout)}, nil
}

// lastResultPayload scans the stream backwards for the terminal event.
//
// Backwards because the stream carries one event per line and only the last `result` is the
// answer; the intermediate lines are tool-use events that are valid JSON and are **not** the
// reply. Falling back to parsing the whole buffer covers a CLI that ignored the streaming flag.
func lastResultPayload(stdout string) (claudeResult, bool) {
	lines := strings.Split(stdout, "\n")
	for _, line := range slices.Backward(lines) {
		line := strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var payload claudeResult
		if err := json.Unmarshal([]byte(line), &payload); err == nil && payload.Type == "result" {
			return payload, true
		}
	}

	var whole claudeResult
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout)), &whole); err == nil && whole.Type == "result" {
		return whole, true
	}
	return claudeResult{}, false
}

// ModelUsed reports which model answered, when there is one honest answer.
//
// Only when exactly one model was used: a run that fanned out across several has no single answer,
// and naming one of them would be a guess the caller then stores as fact. Nothing means "fall back
// to the configured setting".
func ModelUsed(stdout string) string {
	payload, found := lastResultPayload(stdout)
	if !found || len(payload.ModelUsage) != 1 {
		return ""
	}
	for model := range payload.ModelUsage {
		return model
	}
	return ""
}
