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
	if len(deny) > 0 {
		// Marshalling a map of string slices cannot fail.
		settings, _ := json.Marshal(map[string]any{"permissions": map[string]any{"deny": deny}})
		args = append(args, "--settings", string(settings))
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
		list := strings.Join(inv.AllowedTools, ",")
		// Both flags, and the difference is the whole point: `--allowedTools` names what runs
		// without asking, `--tools` names what *exists*. Passing only the former changed nothing
		// measurable — Bash stayed available and went on being called seventeen times in a review
		// that took nine minutes.
		args = append(args, "--tools", list, "--allowedTools", list)
	}
	if inv.AutoApproveEdits {
		args = append(args, "--permission-mode", "acceptEdits")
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
		return Result{Text: text, SessionID: payload.SessionID, Usage: payload.spent()}, nil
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
