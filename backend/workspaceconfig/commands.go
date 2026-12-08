package workspaceconfig

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/gastonlarap-a11y/code-flow/backend/bridge"
)

// Exported is what `export_workspace_config` answers: where the file went and what is in it.
type Exported struct {
	Path           string `json:"path"`
	Agents         int    `json:"agents"`
	Pipelines      int    `json:"pipelines"`
	ContextFolders int    `json:"context_folders"`
	Skills         int    `json:"skills"`
}

// Register adds the two commands (WS-014).
func Register(r *bridge.Registry, deps Deps) {
	r.Add("export_workspace_config", func(ctx context.Context, p bridge.Params) (any, error) {
		workspaceID, path, err := workspaceAndPath(p)
		if err != nil {
			return nil, err
		}
		config, err := Export(ctx, deps, workspaceID)
		if err != nil {
			return nil, err
		}
		raw, err := Encode(config)
		if err != nil {
			return nil, err
		}
		// The person chose the file in a save dialog, which already asked about replacing one.
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			return nil, fmt.Errorf("write the workspace configuration: %w", err)
		}
		return Exported{
			Path: path, Agents: len(config.Agents), Pipelines: len(config.Pipelines),
			ContextFolders: len(config.ContextFolders), Skills: len(config.Skills),
		}, nil
	})

	r.Add("import_workspace_config", func(ctx context.Context, p bridge.Params) (any, error) {
		workspaceID, path, err := workspaceAndPath(p)
		if err != nil {
			return nil, err
		}
		config, err := ReadFile(path)
		if err != nil {
			return nil, err
		}
		return Import(ctx, deps, workspaceID, config, filepath.Dir(path))
	})
}

func workspaceAndPath(p bridge.Params) (workspaceID, path string, err error) {
	if workspaceID, err = bridge.Arg[string](p, "workspaceId"); err != nil {
		return "", "", err
	}
	if path, err = bridge.Arg[string](p, "path"); err != nil {
		return "", "", err
	}
	if !filepath.IsAbs(path) {
		return "", "", fmt.Errorf("the configuration file must be given by its full path")
	}
	return workspaceID, filepath.Clean(path), nil
}
