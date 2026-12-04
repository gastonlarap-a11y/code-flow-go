package terminal

import (
	"context"
	"strings"
)

// AgentPreview is what launching a console with its context would type and hand it (AGT-020),
// computed without writing a file or copying a skill.
type AgentPreview struct {
	// Command is the line that would be typed. File paths are those of the folder previewed; a
	// console launched into a new worktree gets the same flags with that worktree's paths.
	Command string `json:"command"`
	// Servers are the MCP servers handed over, the code map first.
	Servers []string `json:"servers"`
	// SkippedServers are left out because Codex would need their credentials on the command line.
	SkippedServers []string `json:"skipped_servers"`
	// Instructions says whether the workspace's console instructions go along.
	Instructions bool `json:"instructions"`
	// InstructionsSkipped: there are instructions, but this shell cannot hand them to Codex.
	InstructionsSkipped bool `json:"instructions_skipped"`
	// Skills are the enabled skills the console is given.
	Skills []string `json:"skills"`
}

// previewContext answers what withContext would do for command in root, without doing it. A
// command that takes no context answers itself and empty lists.
func previewContext(ctx context.Context, source ContextSource, command, root, workspaceID string) (AgentPreview, error) {
	preview := AgentPreview{Command: command, Servers: []string{}, SkippedServers: []string{}, Skills: []string{}}
	cli := agentCLI(command)
	if cli == "" || source == nil {
		return preview, nil
	}

	servers, err := source.Servers(ctx, root, workspaceID)
	if err != nil {
		return AgentPreview{}, err
	}
	for _, server := range servers {
		if cli == "codex" && len(server.Env) > 0 {
			preview.SkippedServers = append(preview.SkippedServers, server.Name)
			continue
		}
		preview.Servers = append(preview.Servers, server.Name)
	}

	extras := ConsoleExtras{}
	if workspaceID != "" {
		instructions, err := source.Instructions(ctx, workspaceID)
		if err != nil {
			return AgentPreview{}, err
		}
		if strings.TrimSpace(instructions) != "" {
			stem := source.InstructionsPath(root)
			switch {
			case cli == "claude":
				extras.InstructionsFile = stem + ".md"
			case shellSubstitutes(ctx):
				extras.CodexInstructionsFile = stem + ".toml"
			default:
				preview.InstructionsSkipped = true
			}
			preview.Instructions = !preview.InstructionsSkipped
		}

		skills, err := source.EnabledSkills(ctx, workspaceID)
		if err != nil {
			return AgentPreview{}, err
		}
		preview.Skills = append(preview.Skills, skills...)
		if cli == "claude" && len(skills) > 0 {
			extras.SkillsDir = source.SkillsPath(workspaceID)
		}
	}

	plan, err := planContext(command, servers, source.ConfigPath(root), extras)
	if err != nil {
		return AgentPreview{}, err
	}
	preview.Command = plan.Command
	return preview, nil
}
