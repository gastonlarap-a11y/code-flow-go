package terminal

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// An agent console can be handed MCP servers to ask about its repository (AGT-018): CodeFlow's own
// code map, and the MCP servers the user configured for the workspace. The agent queries them when
// it needs to instead of being handed the repository up front, which is what keeps this cheap.
//
// Only the two CLIs whose command line takes a server are covered. Everything else runs unchanged.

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

// ContextSource is where a console's servers come from. The app composes it: the code map's server
// for the console's folder, and the workspace's enabled servers.
type ContextSource interface {
	// Servers for a console running in root, of workspaceID ("" when it has none).
	Servers(ctx context.Context, root, workspaceID string) ([]MCPServer, error)
	// ConfigPath is where the configuration file for a console in root is written.
	ConfigPath(root string) string
}

// withContext answers command with the servers handed to it, writing their file first.
func withContext(ctx context.Context, source ContextSource, command, root, workspaceID string) (string, error) {
	servers, err := source.Servers(ctx, root, workspaceID)
	if err != nil {
		return "", err
	}
	plan, err := planContext(command, servers, source.ConfigPath(root))
	if err != nil {
		return "", err
	}
	if err := writeContextFile(plan); err != nil {
		return "", err
	}
	return plan.Command, nil
}

// agentCLI is which supported CLI a command starts, by its first word.
func agentCLI(command string) string {
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return ""
	}
	name := strings.TrimSuffix(filepath.Base(fields[0]), ".exe")
	switch name {
	case "claude", "codex":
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
func planContext(command string, servers []MCPServer, configPath string) (ContextPlan, error) {
	plan := ContextPlan{Command: command}
	if len(servers) == 0 {
		return plan, nil
	}
	program, rest := splitProgram(command)

	switch agentCLI(command) {
	case "claude":
		config := make(map[string]any, len(servers))
		for _, server := range servers {
			entry := map[string]any{"command": server.Command, "args": nonNil(server.Args)}
			if len(server.Env) > 0 {
				entry["env"] = server.Env
			}
			config[server.Name] = entry
		}
		raw, err := json.MarshalIndent(map[string]any{"mcpServers": config}, "", "  ")
		if err != nil {
			return ContextPlan{}, fmt.Errorf("encoding the console's MCP configuration: %w", err)
		}
		plan.File, plan.FilePath = raw, configPath
		plan.Command = program + " --mcp-config " + shellQuote(configPath) + rest

	case "codex":
		flags := make([]string, 0, len(servers))
		for _, server := range servers {
			if len(server.Env) > 0 {
				continue // the dialog says Codex gets only the servers without one
			}
			flags = append(flags, "-c "+shellQuote(codexServer(server)))
		}
		if len(flags) > 0 {
			plan.Command = program + " " + strings.Join(flags, " ") + rest
		}
	}
	return plan, nil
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
	if err := os.MkdirAll(filepath.Dir(plan.FilePath), 0o700); err != nil {
		return fmt.Errorf("creating the console's MCP folder: %w", err)
	}
	if err := os.WriteFile(plan.FilePath, plan.File, 0o600); err != nil {
		return fmt.Errorf("writing the console's MCP configuration: %w", err)
	}
	// WriteFile keeps an existing file's mode; a file from before must not stay wider.
	if err := os.Chmod(plan.FilePath, 0o600); err != nil {
		return fmt.Errorf("restricting the console's MCP configuration: %w", err)
	}
	return nil
}
