package terminal

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// What is particular to an Antigravity console: its program is `agy`, and it is told things in
// ways of its own. Every flag here was read in `agy --help` and then used against agy 1.5.25
// (2026-12-07); `docs/business-rules/22-agent-terminals.md` says what each measurement was.
//
//   - It has no flag for a system prompt and reads no file of instructions it is pointed at, so
//     what the workspace has to say is the first thing it is told (agyOpening).
//   - It takes no positional prompt: the opening goes with `--prompt-interactive`.
//   - `--continue` resumes the most recent conversation of *any* folder, so a console is resumed
//     by the id of the last conversation of its own (agyResume).
//   - `--settings` takes a file of settings "for this session only, never saved", laid over the
//     saved ones (measured on 1.5.26: a folder trusted in `~/.gemini` stays trusted). It is how a
//     console is held to the workspace's protected commands and read-only folders, and kept out of
//     the alternate screen, without anything being written into the repository or into `~/.gemini`
//     (prepareAgySettings).
//   - By default agy draws in the alternate screen (`ESC[?1049h`), which has no scrollback: scrolled
//     up, a console showed only agy's last screen. `altScreenMode: "never"` keeps it in the normal
//     screen, where a resize redraws only its live region and everything printed stays scrollable.
//
//   - It takes no server on its command line, but loads a plugin found in the workspace's
//     `.agents/plugins/<name>/` — its `mcp_config.json` included — and so is handed the code map
//     and the workspace's servers as a plugin of CoraFlow's own (AGT-018). Measured on 1.5.27
//     (2026-12-08): a headless turn listed the nine `codemap_*` tools from the plugin, a call was
//     refused without a rule and answered with `mcp(codeflow_codemap/*)` — the plugin was `codeflow` before 4.0.0, `<plugin>_<server>` — and `mcp(codemap/*)`
//     allowed (AgyMapRules).
//
// What it is not handed: the state hooks, which it only reads from a `hooks.json` in the
// repository or in `~/.gemini/config`.

const (
	// agyCLI is what agentCLI answers for it.
	agyCLI = "agy"
	// agySettingsFile is the session's settings, beside the opening task in the session's folder.
	agySettingsFile = "agy-settings.json"
	// agyHistoryFile and agyUserSettingsFile are agy's own, under its folder in the user's home.
	agyHistoryFile      = "history.jsonl"
	agyUserSettingsFile = "settings.json"
	// agyHistoryTail bounds how much of the history is read to find a folder's last conversation:
	// the file only grows, and the one looked for is near its end.
	agyHistoryTail = 512 << 10
	// agyNoAltScreen is the `altScreenMode` that keeps agy out of the alternate screen. The values
	// were tried against 1.5.26: "inline", "off", "auto" and false are refused, "never" is taken.
	agyNoAltScreen = "never"

	// AgyPluginDir is where an Antigravity console is handed its servers, relative to its folder:
	// a plugin of CoraFlow's own among the workspace's (`<workspace>/.agents/plugins/<name>/`).
	AgyPluginDir = ".agents/plugins/coraflow"
	// LegacyAgyPluginDir is where the plugin was written before 4.0.0 renamed the app: removed when
	// the plugin is written anew, if it is the app's own (legacyAgyPluginMarker).
	LegacyAgyPluginDir = ".agents/plugins/codeflow"
	// agyPluginName names the plugin, and so the namespace agy may put its servers in.
	agyPluginName = "coraflow"
	// legacyAgyPluginMarker is the manifest's description before 4.0.0, byte for byte.
	legacyAgyPluginMarker = "Written by CodeFlow for its Antigravity consoles: the code map and the workspace's MCP servers. Rewritten at every launch."
	// agyPluginMarker is what tells CoraFlow's plugin from one of the same name it did not write:
	// only its own is rewritten.
	agyPluginMarker = "Written by CoraFlow for its Antigravity consoles: the code map and the workspace's MCP servers. Rewritten at every launch."
)

// AgyPluginFiles are the two files of the plugin handing servers to an Antigravity console: its
// manifest, and the servers in the format of agy's own `mcp_config.json` — which is Claude's.
func AgyPluginFiles(servers []MCPServer) (manifest, config []byte, err error) {
	manifest, err = json.MarshalIndent(map[string]string{"name": agyPluginName, "description": agyPluginMarker}, "", "  ")
	if err != nil {
		return nil, nil, fmt.Errorf("encoding the console's plugin manifest: %w", err)
	}
	if config, err = ClaudeMCPConfig(servers); err != nil {
		return nil, nil, fmt.Errorf("encoding the console's plugin servers: %w", err)
	}
	return append(manifest, '\n'), append(config, '\n'), nil
}

// IsCoraFlowPlugin reports whether manifest is the one AgyPluginFiles writes, whatever else a
// later version adds to it.
func IsCoraFlowPlugin(manifest []byte) bool { return describedAs(manifest, agyPluginMarker) }

// IsLegacyPlugin reports whether manifest is the one written before 4.0.0 renamed the app.
func IsLegacyPlugin(manifest []byte) bool { return describedAs(manifest, legacyAgyPluginMarker) }

func describedAs(manifest []byte, marker string) bool {
	var parsed struct {
		Description string `json:"description"`
	}
	return json.Unmarshal(manifest, &parsed) == nil && parsed.Description == marker
}

// AgyServerRules are the rules that let an Antigravity console call the tools of the plugin's
// server named server without asking. Both spellings: agy namespaces a plugin's server as
// `<plugin>_<server>` when it would collide, and the measured call went through with the two.
func AgyServerRules(server string) []string {
	return []string{"mcp(" + agyPluginName + "_" + server + "/*)", "mcp(" + server + "/*)"}
}

// AntigravityHome is agy's folder under a user's home: its saved settings and its history.
func AntigravityHome(home string) string {
	return filepath.Join(home, ".gemini", "antigravity-cli")
}

var (
	// agyContinueFlags pick up agy's most recent conversation, agyConversationFlags one by its id.
	agyContinueFlags     = []string{"--continue", "-c"}
	agyConversationFlags = []string{"--conversation", "-r", "--resume"}
	// agyPromptFlags bring a prompt of the command's own, or make it answer once and exit.
	agyPromptFlags = []string{"-p", "--print", "--prompt", "-i", "--prompt-interactive"}
	// agySubcommands are the words after which agy is not a session (`agy --help`, 1.5.25). The
	// renderer's copy is SUBCOMMANDS.gemini in `frontend/src/lib/agents/context.ts`.
	agySubcommands = []string{
		"acp", "agent", "agents", "changelog", "conversations", "help", "install", "mcp", "mic-serve", "models",
		"plugin", "plugins", "remote-control", "update", "usage",
	}
)

// agyTakesOpening reports whether command starts a new Antigravity session with nothing said in it
// yet: the only one there is a first message to hand to.
func agyTakesOpening(command string) bool {
	if agentCLI(command) != agyCLI {
		return false
	}
	_, rest := splitProgram(command)
	if carries(rest, agyContinueFlags...) || carries(rest, agyConversationFlags...) || carries(rest, agyPromptFlags...) {
		return false
	}
	for word := range strings.FieldsSeq(rest) {
		if slices.Contains(agySubcommands, word) {
			return false
		}
	}
	return true
}

// agyStandBy closes an opening that carries no task: without it the agent reads the workspace's
// instructions as something to act on.
const agyStandBy = "The text above is standing context for this whole session, not a task. " +
	"Answer only \"Ready\" and wait for my first request."

// agyTaskHeading separates the task from the context told before it.
const agyTaskHeading = "YOUR FIRST TASK"

// agyOpening is the first message of an Antigravity console: what the workspace tells its consoles
// (preamble), then the task. Either may be blank; both blank is no message at all.
func agyOpening(preamble, task string) string {
	preamble, task = strings.TrimSpace(preamble), strings.TrimSpace(task)
	switch {
	case preamble == "":
		return task
	case task == "":
		return preamble + "\n\n" + agyStandBy
	default:
		return preamble + "\n\n" + agyTaskHeading + "\n" + task
	}
}

// agyLevelInModel matches a model that already names its effort: `gemini-4-hydrogen-low`,
// `Gemini 4 Neon (XHigh)`. agy refuses a second one beside it — "conflicts with --effort=high".
// The unattended engine's copy is agyEffortInModel in `backend/ai/engine_cli.go`.
var agyLevelInModel = regexp.MustCompile(`(?i)(-|\()(low|medium|high|xhigh|max)\)?$`)

// agyModel is a model as agy takes it: a line of `agy models` is `id<TAB>label`, and a choice
// stored whole from one is refused, so it is cut to its id.
func agyModel(model string) string {
	id, _, _ := strings.Cut(model, "\t")
	return strings.TrimSpace(id)
}

// agyEngineFlags are the model and the effort as flags, for arguments that name neither.
//
// The effort goes only beside a model that names none, or beside no model at all: a model the
// command already carries is not known here, so an effort is not added to it.
func agyEngineFlags(rest, model, effort string) []string {
	flags := make([]string, 0, 2)
	model = agyModel(model)
	ownModel := carries(rest, "--model")
	if model != "" && !ownModel {
		flags = append(flags, "--model "+shellQuote(model))
	}
	if effort != "" && !ownModel && !carries(rest, "--effort") && !agyLevelInModel.MatchString(model) {
		flags = append(flags, "--effort "+effort)
	}
	return flags
}

// agyResume answers command with a `--continue` replaced by the conversation it should mean: the
// last one agy recorded for cwd in history, the file under its home. No such conversation — a new
// worktree, a folder never opened — is a new session, so the flag is dropped.
//
// Anything else is answered as written: a command that is not agy's, one that names its
// conversation, or a history that cannot be read — then the flag stays, and agy decides.
func agyResume(command, cwd, history string) string {
	if agentCLI(command) != agyCLI || history == "" {
		return command
	}
	program, rest := splitProgram(command)
	if !carries(rest, agyContinueFlags...) || carries(rest, agyConversationFlags...) {
		return command
	}
	id, err := agyLastConversation(history, cwd)
	if err != nil {
		return command
	}
	words := make([]string, 0, 4)
	for word := range strings.FieldsSeq(rest) {
		if !slices.Contains(agyContinueFlags, word) {
			words = append(words, word)
		}
	}
	if id != "" {
		words = append([]string{"--conversation", shellQuote(id)}, words...)
	}
	return strings.TrimRight(program+" "+strings.Join(words, " "), " ")
}

// agyConversationID is what a conversation's id looks like; anything else in the history is not
// typed into a shell.
var agyConversationID = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)

// agyLastConversation is the id of the last conversation recorded for folder in agy's history —
// one JSON object a line, `{"workspace": …, "conversationId": …}` — or "" when it has none. A
// history that does not exist yet has none; one that cannot be read is an error.
func agyLastConversation(history, folder string) (string, error) {
	file, err := os.Open(history) //nolint:gosec // G304: agy's own history, under the user's home
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("opening agy's history: %w", err)
	}
	defer func() { _ = file.Close() }() // read-only: nothing to lose on close

	if info, statErr := file.Stat(); statErr == nil && info.Size() > agyHistoryTail {
		if _, err := file.Seek(-agyHistoryTail, io.SeekEnd); err != nil {
			return "", fmt.Errorf("reading agy's history: %w", err)
		}
	}
	want := filepath.Clean(folder)
	last := ""
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64<<10), agyHistoryTail)
	for scanner.Scan() {
		var entry struct {
			Workspace      string `json:"workspace"`
			ConversationID string `json:"conversationId"`
		}
		// A line cut by the seek, or one agy wrote in a form of its own, is not this folder's.
		if json.Unmarshal(scanner.Bytes(), &entry) != nil || entry.Workspace == "" {
			continue
		}
		if filepath.Clean(entry.Workspace) == want && agyConversationID.MatchString(entry.ConversationID) {
			last = entry.ConversationID
		}
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("reading agy's history: %w", err)
	}
	return last, nil
}

// agyHoldable reports whether command starts an agy that can be handed a session's settings: one
// that does not bring its own, which a second `--settings` would compete with.
func agyHoldable(command string) bool {
	_, rest := splitProgram(command)
	return agentCLI(command) == agyCLI && !carries(rest, "--settings")
}

// agyPermissions is the `permissions` block of an agy settings file.
type agyPermissions struct {
	Allow []string `json:"allow,omitempty"`
	Ask   []string `json:"ask,omitempty"`
	Deny  []string `json:"deny,omitempty"`
}

// agySaved is what a console's settings read from the ones the person saved in agy itself.
type agySaved struct {
	Permissions agyPermissions `json:"permissions"`
	// AltScreenMode is the person's own choice of screen, nil when they made none.
	AltScreenMode json.RawMessage `json:"altScreenMode"`
}

// agySavedSettings is what the person saved in agy's own settings; nothing when the file is
// missing, unreadable or says nothing about it.
func agySavedSettings(userSettings string) agySaved {
	var saved agySaved
	if userSettings == "" {
		return saved
	}
	raw, err := os.ReadFile(userSettings) //nolint:gosec // G304: agy's own settings, under the user's home
	if err != nil || json.Unmarshal(raw, &saved) != nil {
		return agySaved{}
	}
	return saved
}

// prepareAgySettings answers command with the session's settings handed to it: the person is asked
// before a command in ask runs, and a write deny names is refused (AGT-028, AGT-030, AGT-039); and
// agy stays out of the alternate screen unless the person chose a screen of their own (AGT-040).
// A command that is not agy's, or brings settings of its own, is answered untouched.
//
// The person's own saved rules are written into the file beside these. agy does not say whether a
// session's `permissions` are added to the saved ones or stand in for them, and it could not be
// measured without changing the person's settings: carried along, their rules hold either way, and
// a rule said twice is one rule.
func prepareAgySettings(command, dir string, deny, ask, allow []string, userSettings string) (string, error) {
	if !agyHoldable(command) {
		return command, nil
	}
	saved := agySavedSettings(userSettings)
	settings := map[string]any{}
	if len(deny)+len(ask)+len(allow) > 0 {
		permissions := saved.Permissions
		permissions.Allow = union(permissions.Allow, allow)
		permissions.Ask = union(permissions.Ask, ask)
		permissions.Deny = union(permissions.Deny, deny)
		settings["permissions"] = permissions
	}
	if saved.AltScreenMode == nil {
		settings["altScreenMode"] = agyNoAltScreen
	}
	if len(settings) == 0 {
		return command, nil
	}
	raw, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return "", fmt.Errorf("encoding the console's agy settings: %w", err)
	}
	path := filepath.Join(dir, agySettingsFile)
	if err := writePrivate(path, raw); err != nil {
		return "", err
	}
	program, rest := splitProgram(command)
	return program + " --settings " + shellQuote(path) + rest, nil
}

// union is first followed by what second adds to it, each once.
func union(first, second []string) []string {
	all := make([]string, 0, len(first)+len(second))
	for _, rule := range slices.Concat(first, second) {
		if !slices.Contains(all, rule) {
			all = append(all, rule)
		}
	}
	return all
}
