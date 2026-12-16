package terminal

import (
	"encoding/json"
	"io"
	"math"
	"os"
	"path/filepath"
	"time"
)

// How full a Claude console's context is (AGT-049). Claude Code runs a status line command after
// each message and hands it, on stdin, the conversation's context window as it sees it — measured
// 2026-12-15 with 2.1.348: `context_window.context_window_size` (1 000 000 for Opus 5.5 on that
// account, where every conversation passes 200 000 — so the window cannot be guessed from the
// model's name), `used_percentage`, the `current_usage` it is made of, and the `model`.
//
// The console's settings name this binary as the status line, the same way they name it as the
// hooks (AGT-021): it records what the bar needs as an event in the session's folder, prints
// nothing, and exits. Only when nobody else draws one: a status line the person or the project
// configured is theirs, and `--settings` would replace it, so such a console shows no context.

// StatusCommand is the argument that makes this binary record a status line update and exit.
const StatusCommand = "--agent-status"

// eventStatus is the event a status line update travels as, under a name no CLI's hooks use.
const eventStatus = "CoraFlowStatus"

// statusLastFile is the last update recorded, so an unchanged one is not written again: the
// status line runs after every message of a turn.
const statusLastFile = "status-last"

// AgentContext is how full a console's conversation is, as its agent last reported it.
type AgentContext struct {
	// Window is the context window in tokens.
	Window int64 `json:"window"`
	// Used is what the last request put in it, in tokens.
	Used int64 `json:"used"`
	// Percent is Used of Window, 0–100, as the agent rounded it.
	Percent float64 `json:"percent"`
	// Model is the model's display name; ModelID the id `/model` takes.
	Model   string `json:"model"`
	ModelID string `json:"model_id"`
}

// statusInput is the part of a status line update that is read.
type statusInput struct {
	Model struct {
		ID          string `json:"id"`
		DisplayName string `json:"display_name"`
	} `json:"model"`
	ContextWindow *struct {
		Size         int64    `json:"context_window_size"`
		UsedPercent  *float64 `json:"used_percentage"`
		CurrentUsage *struct {
			Input         int64 `json:"input_tokens"`
			CacheCreation int64 `json:"cache_creation_input_tokens"`
			CacheRead     int64 `json:"cache_read_input_tokens"`
		} `json:"current_usage"`
	} `json:"context_window"`
}

// readStatus turns a status line update into what the console shows; false when it says nothing
// about the context.
func readStatus(raw []byte) (AgentContext, bool) {
	var input statusInput
	if json.Unmarshal(raw, &input) != nil || input.ContextWindow == nil || input.ContextWindow.Size <= 0 {
		return AgentContext{}, false
	}
	window := input.ContextWindow
	out := AgentContext{Window: window.Size, Model: input.Model.DisplayName, ModelID: input.Model.ID}
	if usage := window.CurrentUsage; usage != nil {
		out.Used = usage.Input + usage.CacheCreation + usage.CacheRead
	}
	switch {
	case window.UsedPercent != nil:
		out.Percent = *window.UsedPercent
	case out.Used > 0:
		out.Percent = math.Round(float64(out.Used)*1000/float64(window.Size)) / 10
	}
	return out, true
}

// RunStatus records the status line update on stdin into the folder named by the first argument.
// Like RunHook it answers 0 whatever happens and prints nothing: an empty status line is what a
// console had before.
func RunStatus(args []string, stdin io.Reader) int {
	if len(args) == 0 {
		return 0
	}
	raw, err := io.ReadAll(io.LimitReader(stdin, hookInputLimit))
	if err != nil {
		return 0
	}
	context, ok := readStatus(raw)
	if !ok {
		return 0
	}
	encoded, err := json.Marshal(context)
	if err != nil {
		return 0
	}
	last := filepath.Join(args[0], statusLastFile)
	if held, readErr := os.ReadFile(last); readErr == nil && string(held) == string(encoded) { //nolint:gosec // G304: a fixed name in the session's own folder
		return 0
	}
	if writeHookEvent(args[0], hookEvent{Name: eventStatus, Context: &context}, time.Now(), os.Getpid()) == nil {
		_ = os.WriteFile(last, encoded, 0o600) // a lost one only writes the next update again
	}
	return 0
}

// statusCommandLine is the line Claude Code hands to a shell for its status line.
func statusCommandLine(executable, dir string) string {
	return withArgument(executable, StatusCommand, dir)
}

// statusLineTaken reports whether the person or the project draws Claude Code's status line
// already, in a settings file it reads for cwd: the user's, the project's, the project's local one.
func statusLineTaken(claudeHome, cwd string) bool {
	files := make([]string, 0, 3)
	if claudeHome != "" {
		files = append(files, filepath.Join(claudeHome, "settings.json"))
	}
	if cwd != "" {
		files = append(files, filepath.Join(cwd, ".claude", "settings.json"), filepath.Join(cwd, ".claude", "settings.local.json"))
	}
	for _, file := range files {
		raw, err := os.ReadFile(file) //nolint:gosec // G304: Claude Code's own settings files, read only
		if err != nil {
			continue
		}
		var settings struct {
			StatusLine json.RawMessage `json:"statusLine"`
		}
		if json.Unmarshal(raw, &settings) == nil && len(settings.StatusLine) > 0 && string(settings.StatusLine) != "null" {
			return true
		}
	}
	return false
}
