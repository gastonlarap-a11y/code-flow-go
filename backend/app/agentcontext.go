package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/gastonlarap-a11y/code-flow/backend/codemap"
	"github.com/gastonlarap-a11y/code-flow/backend/platform"
	"github.com/gastonlarap-a11y/code-flow/backend/terminal"
	"github.com/gastonlarap-a11y/code-flow/backend/workspaces"
)

// agentContext is what an agent console is handed to ask about its repository (AGT-018): this
// binary as the code map's MCP server for the console's folder, then the workspace's enabled MCP
// servers. It lives in composition because it joins three features that do not know each other.
type agentContext struct {
	executable string // "" when this binary's path is unknown: no code map then
	store      *workspaces.Store
	paths      platform.Paths
}

func (a agentContext) Servers(ctx context.Context, root, workspaceID string) ([]terminal.MCPServer, error) {
	servers := make([]terminal.MCPServer, 0, 4)
	if a.executable != "" {
		servers = append(servers, terminal.MCPServer{
			Name:    codemap.MCPServerName,
			Command: a.executable,
			Args:    []string{codemap.MCPCommand, "--root", root},
		})
	}
	if a.store == nil || workspaceID == "" {
		return servers, nil
	}
	mcps, err := a.store.ListMCPs(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("listing the workspace's MCP servers: %w", err)
	}
	for _, mcp := range mcps {
		// The code map keeps its name: a workspace server called the same would replace it unseen.
		if !mcp.Enabled || mcp.Name == codemap.MCPServerName {
			continue
		}
		servers = append(servers, terminal.MCPServer{
			Name:    mcp.Name,
			Command: mcp.Command,
			Args:    strings.Fields(mcp.Args),
			Env:     workspaces.ParseEnvLines(mcp.Env),
		})
	}
	return servers, nil
}

// ConfigPath is one file per console folder, overwritten on each launch: a folder's servers are
// the same whichever console opens it, and a file a user can open when a server misbehaves.
func (a agentContext) ConfigPath(root string) string {
	sum := sha256.Sum256([]byte(root))
	return filepath.Join(a.paths.Base(), "agents", "mcp-"+hex.EncodeToString(sum[:4])+".json")
}
