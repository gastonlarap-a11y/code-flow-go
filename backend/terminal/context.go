package terminal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/gastonlarap-a11y/code-flow/backend/shared/extradirs"
	"github.com/gastonlarap-a11y/code-flow/backend/shared/protected"
)

// An agent console can be handed MCP servers to ask about its repository (AGT-018): CodeFlow's own
// code map, and the MCP servers the user configured for the workspace. The agent queries them when
// it needs to instead of being handed the repository up front, which is what keeps this cheap.
//
// Claude and Codex take their servers on the command line. Antigravity takes none there: it is
// handed them as a plugin of CodeFlow's own in the console's folder (AntigravityPlugin), and the
// rest of the context its own way (antigravity.go). Everything else runs unchanged.

// MCPServer is one server an agent console is given.
type MCPServer struct {
	Name    string
	Command string
	Args    []string
	// Env may carry the server's own credentials. It is only ever written to a file readable by
	// this user, never onto a command line, where any process could read it.
	Env map[string]string
}

// ContextPlan is what giving a console its servers takes: the command to type, and the
// configuration file to write first when the CLI reads one.
type ContextPlan struct {
	Command string
	// File is written to FilePath (0600) before the command runs; nil when nothing is written.
	File     []byte
	FilePath string
}

// ContextSource is where a console's context comes from. The app composes it: the code map's server
// for the console's folder, the workspace's enabled servers, its standing instructions and its
// enabled skills.
type ContextSource interface {
	// Servers for a console running in root, of workspaceID ("" when it has none).
	Servers(ctx context.Context, root, workspaceID string) ([]MCPServer, error)
	// ConfigPath is where the configuration file for a console in root is written.
	ConfigPath(root string) string
	// Instructions are the workspace's standing instructions for its consoles; "" when none
	// (AGT-019).
	Instructions(ctx context.Context, workspaceID string) (string, error)
	// InstructionsPath is the stem the instruction files of a console in root are written to.
	InstructionsPath(root string) string
	// WorktreeBase is the branch the worktree at root was made from, "" when it is not an agent's
	// worktree or none was recorded (AGT-041).
	WorktreeBase(ctx context.Context, root string) string
	// AgentPrompt is the prompt of one of the workspace's agents, by its id, for a console that
	// works as it (AGT-031); "" when the agent is gone, switched off, of another workspace or has
	// no prompt.
	AgentPrompt(ctx context.Context, workspaceID, agentID string) (string, error)
	// Skills hands the workspace's enabled skills to a console of cli ("claude" or "codex") in
	// root, answering a plugin folder to hand over with `--plugin-dir`, or "" when nothing is to be
	// added to the command line (no skills, or skills the CLI finds on its own).
	Skills(ctx context.Context, root, workspaceID, cli string) (string, error)
	// EnabledSkills names the workspace's enabled skills, touching nothing (the preview).
	EnabledSkills(ctx context.Context, workspaceID string) ([]string, error)
	// SkillsPath is the folder Skills stages a workspace's skills in for Claude.
	SkillsPath(workspaceID string) string
	// Folders are the workspace's context folders for a console in root (AGT-028), then own, the
	// folders of the console itself (AGT-044), touching nothing: the preview asks for them too. A
	// folder of the console's own that may not be handed to an agent is an error, said as it is.
	Folders(ctx context.Context, root, workspaceID string, own []extradirs.Dir) (FolderGrant, error)
	// AntigravityPlugin hands servers to an Antigravity console in root as a plugin of CodeFlow's
	// own inside it (AGT-018), written only when write is set — the preview asks without. It
	// answers the rules that let the console call the code map without asking, or the
	// folder-relative path that stood in the way, in which case nothing is handed.
	AntigravityPlugin(ctx context.Context, root string, servers []MCPServer, write bool) (allow []string, blocked string, err error)
}

// FolderGrant is the context folders a console is handed (AGT-028).
type FolderGrant struct {
	// Dirs are the folders the console can be given, in the workspace's order.
	Dirs []extradirs.Dir
	// Skipped are the ones left out, each with why.
	Skipped []SkippedFolder
	// Note is what the agent is told about Dirs; "" when there are none.
	Note string
	// Protected are the workspace's protected commands (AGT-030), as patterns: what a console's
	// settings ask the person about before running. They ride with the folders because both are
	// what the workspace holds a console to. Never nil from the app's source.
	Protected []string
}

// SkippedFolder is a context folder a console is not given.
type SkippedFolder struct {
	Path string
	// Reason is `missing` (no such folder any more) or `inside` (the console's own folder, or one
	// within it: the agent reaches it already).
	Reason string
}

// ConsoleExtras is what a console is given beyond its MCP servers (AGT-019).
type ConsoleExtras struct {
	// Folders are the context folders the console is granted (AGT-028).
	Folders []extradirs.Dir
	// Protected are what the console is held to: a commit and a push (AGT-039), then the
	// workspace's protected commands (AGT-030).
	Protected []string
	// InstructionsFile holds the instructions as plain text, for Claude.
	InstructionsFile string
	// CodexInstructionsFile holds the same text as one TOML string, for Codex's
	// `developer_instructions` override. Empty when the console's shell cannot substitute a
	// command's output, because then there is no way to pass it without the text on the line.
	CodexInstructionsFile string
	// SkillsDir is the workspace's skills laid out as a plugin, handed to Claude with
	// `--plugin-dir` (AGT-045).
	SkillsDir string
	// Allow are rules the console's settings let through without asking: the code map's tools,
	// for an Antigravity console it was handed to.
	Allow []string
	// Opening is the same text for Antigravity, which has no place for it but its first message.
	Opening string
	// OpeningWaitsForTask: Opening says nothing worth a message of its own, and is told only
	// ahead of a task.
	OpeningWaitsForTask bool
}

// openingFor is what an Antigravity console is told ahead of task: the opening, unless it waits
// for a task and there is none.
func (e ConsoleExtras) openingFor(task string) string {
	if e.OpeningWaitsForTask && strings.TrimSpace(task) == "" {
		return ""
	}
	return e.Opening
}

// withContext answers command with its context handed to it, writing every file first, and the
// context folders it was granted: what the console's settings then protect (AGT-028).
//
// The extras it answers carry what the console's settings then hold it to: its folders and the
// workspace's protected commands (AGT-030).
//
// agentID is the workspace's agent the console works as, "" for none (AGT-031).
//
// own are the folders of the console itself (AGT-044). They are the person's choice for this
// console, not part of the workspace's context: with workspace false — the context left out —
// they are all the console is handed, with the note that says what they are.
func withContext(ctx context.Context, source ContextSource, command, root, workspaceID, agentID string, own []extradirs.Dir, workspace bool) (string, ConsoleExtras, error) {
	var servers []MCPServer
	if workspace {
		var err error
		if servers, err = source.Servers(ctx, root, workspaceID); err != nil {
			return "", ConsoleExtras{}, err
		}
	} else {
		workspaceID, agentID = "", ""
	}
	extras, err := prepareExtras(ctx, source, agentCLI(command), root, workspaceID, agentID, own)
	if err != nil {
		return "", ConsoleExtras{}, err
	}
	// Antigravity reads its servers from files, not its command line: a plugin of CodeFlow's own in
	// the folder. With or without a workspace, as Claude gets the map without one.
	if agentCLI(command) == agyCLI {
		handed, _ := agyServers(servers)
		if extras.Allow, _, err = source.AntigravityPlugin(ctx, root, handed, true); err != nil {
			return "", ConsoleExtras{}, err
		}
	}
	plan, err := planContext(command, servers, source.ConfigPath(root), extras)
	if err != nil {
		return "", ConsoleExtras{}, err
	}
	if err := writeContextFile(plan); err != nil {
		return "", ConsoleExtras{}, err
	}
	return plan.Command, extras, nil
}

// prepareExtras writes the instruction files and stages the skills for one console.
//
// The text never goes on the command line: a line is visible to every process on the machine and
// lands in the shell's history, and the instructions are the user's own prose. Nothing goes into
// an environment either (SEC-007).
func prepareExtras(ctx context.Context, source ContextSource, cli, root, workspaceID, agentID string, own []extradirs.Dir) (ConsoleExtras, error) {
	extras := ConsoleExtras{}
	if workspaceID == "" && len(own) == 0 {
		return extras, nil
	}

	instructions := ""
	if workspaceID != "" {
		var err error
		if instructions, err = source.Instructions(ctx, workspaceID); err != nil {
			return ConsoleExtras{}, err
		}
	}
	// The agent the console works as speaks after the workspace (AGT-031). Its file is its own:
	// the folder's file is shared by every console opened there, and they are not all this agent.
	suffix := ""
	if workspaceID != "" && agentID != "" {
		prompt, err := source.AgentPrompt(ctx, workspaceID, agentID)
		if err != nil {
			return ConsoleExtras{}, err
		}
		if prompt = strings.TrimSpace(prompt); prompt != "" {
			instructions = withFolderNote(instructions, AgentRoleHeading+"\n"+prompt)
			sum := sha256.Sum256([]byte(agentID))
			suffix = "-" + hex.EncodeToString(sum[:4])
		}
	}
	grant, err := source.Folders(ctx, root, workspaceID, own)
	if err != nil {
		return ConsoleExtras{}, err
	}
	extras.Folders = grant.Dirs
	// Recording and sending are held in every workspace, before its own list (AGT-039). A console
	// handed only folders of its own is held to nothing of a workspace's.
	if workspaceID != "" {
		extras.Protected = protected.Held(grant.Protected)
	}
	// The folders' note and the protected commands ride with the instructions: a workspace with
	// no instructions of its own still has something to say.
	// The worktree's base rides last: it is about this folder, not the workspace (AGT-041).
	standing := withFolderNote(grant.Note, withFolderNote(protected.Note(extras.Protected), baseNote(source.WorktreeBase(ctx, root))))
	if text := withFolderNote(instructions, standing); text != "" {
		stem := source.InstructionsPath(root) + suffix
		switch cli {
		case "claude":
			extras.InstructionsFile = stem + ".md"
			if err := writePrivate(extras.InstructionsFile, []byte(text+"\n")); err != nil {
				return ConsoleExtras{}, err
			}
		case "codex":
			if shellSubstitutes(ctx) {
				extras.CodexInstructionsFile = stem + ".toml"
				// No trailing newline: `$(…)` strips it anyway, and the value is one TOML string.
				if err := writePrivate(extras.CodexInstructionsFile, []byte(tomlString(text))); err != nil {
					return ConsoleExtras{}, err
				}
			}
		case agyCLI:
			// No file and no flag: agy is told as its first message (agyOpening), which the
			// session writes beside its task. A message costs a turn, so with nothing of the
			// workspace's to say — only the protected commands, which its settings hold it to
			// anyway — it waits for a task to ride with.
			extras.Opening = text
			extras.OpeningWaitsForTask = withFolderNote(instructions, grant.Note) == ""
		}
	}

	if workspaceID == "" {
		return extras, nil
	}
	if extras.SkillsDir, err = source.Skills(ctx, root, workspaceID, cli); err != nil {
		return ConsoleExtras{}, err
	}
	return extras, nil
}

// AgentRoleHeading introduces the prompt of the agent a console works as (AGT-031).
const AgentRoleHeading = "YOUR ROLE IN THIS CONSOLE"

// withFolderNote is what a console is told: the workspace's instructions, then the note on its
// context folders. Either may be blank.
func withFolderNote(instructions, note string) string {
	return strings.TrimSpace(strings.TrimSpace(instructions) + "\n\n" + strings.TrimSpace(note))
}

// substitutingShells are the shells known to expand `"$(cat 'file')"` into one argument holding
// the file's exact bytes: bash (Git Bash on Windows too), zsh, the POSIX sh family, and fish ≥ 3.4.
var substitutingShells = []string{"bash", "zsh", "sh", "dash", "ksh", "mksh", "fish"}

// shellSubstitutes reports whether the console's shell is one of them.
func shellSubstitutes(ctx context.Context) bool {
	shell, err := resolveShell(ctx)
	if err != nil {
		return false
	}
	name := strings.TrimSuffix(filepath.Base(shell.Path), ".exe")
	return slices.Contains(substitutingShells, name)
}

// agentCLI is which supported CLI a command starts, by its first word.
func agentCLI(command string) string {
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return ""
	}
	name := strings.TrimSuffix(filepath.Base(fields[0]), ".exe")
	switch name {
	case "claude", "codex", agyCLI:
		return name
	}
	return ""
}

// planContext rewrites command to hand it servers, inserting the flags right after the program's
// name so they reach it whatever subcommand follows (`codex resume --last`, `claude --continue`).
//
// Claude Code reads a JSON file (`--mcp-config`); without `--strict-mcp-config` it adds these to
// the user's own servers rather than replacing them. Codex takes each server as a `-c` override,
// which is a command line — so a server with an environment is skipped there, never inlined.
//
// Instructions and skills (AGT-019) go the same way: Claude takes `--append-system-prompt-file`
// and `--add-dir`; Codex takes `-c "developer_instructions=$(cat '<file>')"`, the file holding the
// text already encoded as a TOML string, and finds its skills in the repository by itself.
func planContext(command string, servers []MCPServer, configPath string, extras ConsoleExtras) (ContextPlan, error) {
	plan := ContextPlan{Command: command}
	program, rest := splitProgram(command)
	flags := make([]string, 0, len(servers)+2)

	switch agentCLI(command) {
	case "claude":
		if len(servers) > 0 {
			raw, err := ClaudeMCPConfig(servers)
			if err != nil {
				return ContextPlan{}, fmt.Errorf("encoding the console's MCP configuration: %w", err)
			}
			plan.File, plan.FilePath = raw, configPath
			flags = append(flags, "--mcp-config "+shellQuote(configPath))
		}
		if extras.InstructionsFile != "" {
			flags = append(flags, "--append-system-prompt-file "+shellQuote(extras.InstructionsFile))
		}
		// The skills as a plugin, not as a folder: Claude Code asks about every `--add-dir` folder
		// it was never started in, on every start, and a plugin folder it loads without asking
		// (AGT-045).
		if extras.SkillsDir != "" {
			flags = append(flags, "--plugin-dir "+shellQuote(extras.SkillsDir))
		}
		// The folders on the line. A console that carries CodeFlow's settings names them there
		// instead, and this flag is taken back off (prepareHooks, AGT-045).
		if flag := claudeFolderFlag(extras.Folders); flag != "" {
			flags = append(flags, flag)
		}

	case "codex":
		for _, server := range servers {
			if len(server.Env) > 0 {
				continue // the dialog says Codex gets only the servers without one
			}
			flags = append(flags, "-c "+shellQuote(codexServer(server)))
		}
		if extras.CodexInstructionsFile != "" {
			// Double quotes so the substitution is one argument; the path inside is single-quoted,
			// which `$(…)` opens a fresh quoting context for.
			flags = append(flags, `-c "developer_instructions=$(cat `+shellQuote(extras.CodexInstructionsFile)+`)"`)
		}
		// Codex reads outside its working directory without being granted anything (measured with
		// `codex sandbox`, 0.153.2): `--add-dir` is for the folders it may write to.
		for _, path := range extradirs.Writable(extras.Folders) {
			flags = append(flags, "--add-dir "+shellQuote(path))
		}

	case agyCLI:
		// Every folder, one flag each (`--add-dir … (repeatable)`): outside its workspace agy asks
		// before it reads in some modes and before it writes in all. The ones to read only are
		// held by the session's settings (prepareAgySettings). No server: agy takes none here, and
		// is handed them as a plugin in its folder (withContext).
		for _, folder := range extras.Folders {
			flags = append(flags, "--add-dir "+shellQuote(folder.Path))
		}
	}

	if len(flags) > 0 {
		plan.Command = program + " " + strings.Join(flags, " ") + rest
	}
	return plan, nil
}

// agyServers splits servers into those an Antigravity console can be handed and those it cannot:
// a server with an environment would leave its credentials in a file inside the repository.
func agyServers(servers []MCPServer) (handed, skipped []MCPServer) {
	handed, skipped = make([]MCPServer, 0, len(servers)), make([]MCPServer, 0)
	for _, server := range servers {
		if len(server.Env) > 0 {
			skipped = append(skipped, server)
			continue
		}
		handed = append(handed, server)
	}
	return handed, skipped
}

// ClaudeMCPConfig is servers as the JSON file Claude Code reads with `--mcp-config`. One encoding
// for a console and for an unattended turn (TASK-037), so both are handed a server the same way.
// A server's `env` is in it, which is why whoever writes the file makes it readable by this user alone.
func ClaudeMCPConfig(servers []MCPServer) ([]byte, error) {
	config := make(map[string]any, len(servers))
	for _, server := range servers {
		entry := map[string]any{"command": server.Command, "args": nonNil(server.Args)}
		if len(server.Env) > 0 {
			entry["env"] = server.Env
		}
		config[server.Name] = entry
	}
	return json.MarshalIndent(map[string]any{"mcpServers": config}, "", "  ")
}

// codexServer is one server as a Codex config override: `mcp_servers.<name>={command=…,args=[…]}`,
// the value in TOML. JSON strings are valid TOML basic strings, which is why they encode it.
func codexServer(server MCPServer) string {
	args := make([]string, 0, len(server.Args))
	for _, arg := range server.Args {
		args = append(args, tomlString(arg))
	}
	return fmt.Sprintf("mcp_servers.%s={command=%s,args=[%s]}", tomlKey(server.Name), tomlString(server.Command), strings.Join(args, ","))
}

var bareTomlKey = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func tomlKey(name string) string {
	if bareTomlKey.MatchString(name) {
		return name
	}
	return tomlString(name)
}

func tomlString(s string) string {
	raw, err := json.Marshal(s)
	if err != nil {
		return `""` // a Go string always marshals; unreachable
	}
	return string(raw)
}

// claudeFolderFlag is the flag that hands Claude folders on its command line, "" for none: one
// flag with every folder after it, which is the form the CLI documents; the opening task goes
// after `--` so it is not read as one more (AGT-020).
func claudeFolderFlag(folders []extradirs.Dir) string {
	if len(folders) == 0 {
		return ""
	}
	granted := make([]string, 0, len(folders))
	for _, folder := range folders {
		granted = append(granted, shellQuote(folder.Path))
	}
	return "--add-dir " + strings.Join(granted, " ")
}

// splitProgram separates the first word from the rest, keeping the rest's leading space.
func splitProgram(command string) (string, string) {
	trimmed := strings.TrimLeft(command, " \t")
	if i := strings.IndexAny(trimmed, " \t"); i >= 0 {
		return trimmed[:i], trimmed[i:]
	}
	return trimmed, ""
}

// shellQuote quotes for the POSIX shells consoles run in — the user's `$SHELL`, Git Bash on
// Windows (resolveShell).
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func nonNil(args []string) []string {
	if args == nil {
		return []string{}
	}
	return slices.Clone(args)
}

// writeContextFile writes a plan's file, readable by this user only: a workspace server's `env`
// can hold its credentials.
func writeContextFile(plan ContextPlan) error {
	if plan.File == nil {
		return nil
	}
	return writePrivate(plan.FilePath, plan.File)
}

// writePrivate writes a file only this user can read, creating its folder the same way.
func writePrivate(path string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("creating the console's context folder: %w", err)
	}
	if err := os.WriteFile(path, content, 0o600); err != nil {
		return fmt.Errorf("writing %s: %w", filepath.Base(path), err)
	}
	// WriteFile keeps an existing file's mode; a file from before must not stay wider.
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("restricting %s: %w", filepath.Base(path), err)
	}
	return nil
}

// baseNote is the standing line a console in an agent's worktree is given about the branch the
// worktree was made from (AGT-041): every CLI reads it, hooks or not, so an agent that was not told
// at its prompt still looks before it trusts what it saw.
func baseNote(base string) string {
	if base == "" {
		return ""
	}
	b := "`" + base + "`"
	return "This console's worktree was made from " + b + ", which others may move while you work. Before you " +
		"analyse code or start the app, run `git log --oneline HEAD.." + base + "`. If it lists commits, " + b +
		" moved: when `git log --oneline " + base + "..HEAD` lists nothing, run `git merge --ff-only " + base +
		"` and read again what changed; otherwise tell the person, and do not merge."
}
