package terminal

import (
	"context"
	"strings"

	"github.com/gastonlarap-a11y/code-flow/backend/shared/extradirs"
	"github.com/gastonlarap-a11y/code-flow/backend/shared/protected"
)

// AgentPreview is what launching a console with its context would type and hand it (AGT-020),
// computed without writing a file or copying a skill.
type AgentPreview struct {
	// Command is the line that would be typed. File paths are those of the folder previewed; a
	// console launched into a new worktree gets the same flags with that worktree's paths.
	Command string `json:"command"`
	// Servers are the MCP servers handed over, the code map first.
	Servers []string `json:"servers"`
	// SkippedServers are left out because they would carry their credentials where others read
	// them: Codex's command line, Antigravity's file in the repository.
	SkippedServers []string `json:"skipped_servers"`
	// ServersBlocked is the folder that keeps an Antigravity console from being handed any server
	// — one the repository tracks, or one CodeFlow did not write — "" when nothing does.
	ServersBlocked string `json:"servers_blocked"`
	// Instructions says whether the workspace's console instructions go along.
	Instructions bool `json:"instructions"`
	// InstructionsSkipped: there are instructions, but this shell cannot hand them to Codex.
	InstructionsSkipped bool `json:"instructions_skipped"`
	// Skills are the enabled skills the console is given.
	Skills []string `json:"skills"`
	// ContextFolders are the workspace's context folders, granted or left out (AGT-028).
	ContextFolders []PreviewFolder `json:"context_folders"`
	// ProtectedCommands are what the console is held to, as patterns: a commit and a push first
	// (AGT-039), then the workspace's protected commands (AGT-030). ProtectedEnforced: its settings ask the person before one runs; false when it
	// is only told — Codex, or a Claude console that does not carry CodeFlow's settings.
	ProtectedCommands []string `json:"protected_commands"`
	ProtectedEnforced bool     `json:"protected_enforced"`
}

// PreviewFolder is one context folder as a console would get it.
type PreviewFolder struct {
	Path     string `json:"path"`
	Writable bool   `json:"writable"`
	// Protected: the console's settings refuse an edit in it. False for a writable folder, and for
	// a read-only one that is held to reading by its instructions alone — Codex, or a Claude
	// console that does not carry CodeFlow's settings.
	Protected bool `json:"protected"`
	// Skipped is why the console does not get it (`missing`, `inside`); "" when it does.
	Skipped string `json:"skipped"`
}

// previewContext answers what withContext would do for command in root, without doing it. A
// command that takes no context answers itself and empty lists. protects says whether a console
// of this command carries the settings that protect a read-only folder.
//
// own and workspace are withContext's: the console's own folders (AGT-044), and whether the
// workspace's context goes along or only those.
func previewContext(
	ctx context.Context, source ContextSource, command, root, workspaceID string, own []extradirs.Dir, workspace, protects bool,
) (AgentPreview, error) {
	preview := AgentPreview{
		Command: command, Servers: []string{}, SkippedServers: []string{}, Skills: []string{},
		ContextFolders: []PreviewFolder{}, ProtectedCommands: []string{},
	}
	cli := agentCLI(command)
	if cli == "" || source == nil {
		return preview, nil
	}

	var servers []MCPServer
	if workspace {
		var err error
		if servers, err = source.Servers(ctx, root, workspaceID); err != nil {
			return AgentPreview{}, err
		}
	} else {
		workspaceID = ""
	}
	if cli == agyCLI {
		// A plugin in the folder, which a server's environment would leave in the repository.
		handed, skipped := agyServers(servers)
		_, blocked, err := source.AntigravityPlugin(ctx, root, handed, false)
		if err != nil {
			return AgentPreview{}, err
		}
		if blocked != "" {
			preview.ServersBlocked, skipped = blocked, servers
			handed = nil
		}
		for _, server := range handed {
			preview.Servers = append(preview.Servers, server.Name)
		}
		for _, server := range skipped {
			preview.SkippedServers = append(preview.SkippedServers, server.Name)
		}
	}
	for _, server := range servers {
		if cli == agyCLI {
			break
		}
		// Codex takes a server only on its command line, where an environment would be in plain
		// sight.
		if cli == "codex" && len(server.Env) > 0 {
			preview.SkippedServers = append(preview.SkippedServers, server.Name)
			continue
		}
		preview.Servers = append(preview.Servers, server.Name)
	}

	extras := ConsoleExtras{}
	if workspaceID != "" || len(own) > 0 {
		instructions := ""
		if workspaceID != "" {
			var err error
			if instructions, err = source.Instructions(ctx, workspaceID); err != nil {
				return AgentPreview{}, err
			}
		}
		grant, err := source.Folders(ctx, root, workspaceID, own)
		if err != nil {
			return AgentPreview{}, err
		}
		extras.Folders = grant.Dirs
		if workspaceID != "" {
			extras.Protected = protected.Held(grant.Protected)
			preview.ProtectedCommands = append(preview.ProtectedCommands, extras.Protected...)
			preview.ProtectedEnforced = protects
		}
		for _, folder := range grant.Dirs {
			preview.ContextFolders = append(preview.ContextFolders, PreviewFolder{
				Path: folder.Path, Writable: folder.Writable, Protected: protects && !folder.Writable,
			})
		}
		for _, folder := range grant.Skipped {
			preview.ContextFolders = append(preview.ContextFolders, PreviewFolder{Path: folder.Path, Skipped: folder.Reason})
		}

		// The folders' note travels in the same file, so there is one to hand over with either.
		if withFolderNote(instructions, withFolderNote(grant.Note, protected.Note(extras.Protected))) != "" {
			stem := source.InstructionsPath(root)
			switch {
			case cli == "claude":
				extras.InstructionsFile = stem + ".md"
			case cli == agyCLI:
				// Its first message, so there is none for a session that picks one up.
				preview.InstructionsSkipped = !agyTakesOpening(command)
			case shellSubstitutes(ctx):
				extras.CodexInstructionsFile = stem + ".toml"
			default:
				preview.InstructionsSkipped = true
			}
			preview.Instructions = !preview.InstructionsSkipped && strings.TrimSpace(instructions) != ""
		}

		if workspaceID != "" {
			skills, err := source.EnabledSkills(ctx, workspaceID)
			if err != nil {
				return AgentPreview{}, err
			}
			preview.Skills = append(preview.Skills, skills...)
			if cli == "claude" && len(skills) > 0 {
				extras.SkillsDir = source.SkillsPath(workspaceID)
			}
		}
	}

	plan, err := planContext(command, servers, source.ConfigPath(root), extras)
	if err != nil {
		return AgentPreview{}, err
	}
	preview.Command = plan.Command
	return preview, nil
}
