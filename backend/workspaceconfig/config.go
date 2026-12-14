// Package workspaceconfig writes what a workspace's agents are told and allowed as one JSON file,
// and reads such a file back into a workspace (WS-014): the way a workspace's configuration is
// kept under version control, moved to another machine or handed to someone else.
//
// The file is the workspace's own configuration and nothing of the machine's: no id, no date, no
// credential. MCP servers are left out for that reason — their environment is where a token is kept.
package workspaceconfig

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gastonlarap-a11y/coraflow/backend/agenttasks"
	"github.com/gastonlarap-a11y/coraflow/backend/workspaces"
)

const (
	// Version is the format this build writes and the only one it reads.
	Version = 1
	// maxFileBytes bounds a file read as a configuration: one written by hand or by Export is a
	// few kilobytes, and nothing larger is one.
	maxFileBytes = 1 << 20
)

var (
	// ErrNotAConfig is a file that is not a workspace configuration.
	ErrNotAConfig = errors.New("that file is not a CoraFlow workspace configuration")
	// ErrVersion is a configuration written by a newer CoraFlow.
	ErrVersion = errors.New("that workspace configuration was written by a newer CoraFlow")
)

// Config is the file.
//
// On the way in, a field the file does not have leaves that part of the workspace as it is:
// the pointers and the nil lists are how "not said" is told from "said, and empty".
type Config struct {
	// Format marks the file and says its version.
	Format int `json:"coraflow_workspace_config"`
	// LegacyFormat is the mark before 4.0.0 renamed the app (WS-014): read, never written.
	LegacyFormat int `json:"codeflow_workspace_config,omitzero"`
	// Name is the workspace it was exported from. Nothing reads it: it is for whoever opens the file.
	Name string `json:"name,omitempty"`
	// Instructions are what every agent console of the workspace is told on start (AGT-019).
	Instructions *string `json:"instructions,omitempty"`
	// Protected are the commands its agents may not run on their own, one pattern each (AGT-030).
	// The lists are `omitzero`, not `omitempty`: an empty one is written as `[]`, which says "none",
	// and only one that was never said is left out.
	Protected []string `json:"protected_commands,omitzero"`
	// Allowed is what its agents may do without asking in an unattended turn, one rule each (TASK-040).
	Allowed []string `json:"allowed,omitzero"`
	// Permissions is how its agents are held in an unattended turn (TASK-044).
	Permissions *string `json:"permissions,omitempty"`

	Agents         []Agent    `json:"agents,omitzero"`
	Pipelines      []Pipeline `json:"pipelines,omitzero"`
	ContextFolders []Folder   `json:"context_folders,omitzero"`
	Skills         []Skill    `json:"skills,omitzero"`
}

// Agent is one of the workspace's agents. An agent is known by its role; one with no role, by its name.
type Agent struct {
	Name     string `json:"name"`
	Role     string `json:"role"`
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
	Effort   string `json:"effort,omitempty"`
	Prompt   string `json:"prompt"`
	// Disabled rather than enabled, so that an agent written by hand is on without saying so.
	Disabled bool `json:"disabled,omitempty"`
}

// Pipeline is one of the workspace's own pipelines, known by its name. The built-in ones are
// every workspace's and are never in the file.
type Pipeline struct {
	Name       string            `json:"name"`
	Steps      []agenttasks.Step `json:"steps"`
	MaxMinutes int               `json:"max_minutes,omitempty"`
	MaxUSD     float64           `json:"max_usd,omitempty"`
}

// Folder is one of the workspace's context folders, known by its path.
type Folder struct {
	// Path starts with `~` when the folder is under the person's home, so the file means the same
	// on another machine.
	Path        string `json:"path"`
	Purpose     string `json:"purpose,omitempty"`
	Writable    bool   `json:"writable,omitempty"`
	ClosingOnly bool   `json:"closing_only,omitempty"`
	Disabled    bool   `json:"disabled,omitempty"`
}

// Skill is one of the workspace's skills, known by its name.
type Skill struct {
	Name string `json:"name"`
	// Source is where it was installed from: a repository, or `local` for a folder.
	Source   string `json:"source,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
	// Folder is where the skill's files are, for a file written by hand: relative to the file, or
	// starting with `~`. Export never writes it — a skill's files are not part of the file — and
	// Import installs from it a skill the workspace does not have.
	Folder string `json:"folder,omitempty"`
}

// Workspaces is what this package needs of the workspace store.
type Workspaces interface {
	GetWorkspace(ctx context.Context, id string) (workspaces.Workspace, error)
	GetWorkspacePrompt(ctx context.Context, workspaceID, kind string) (string, error)
	SetWorkspacePrompt(ctx context.Context, workspaceID, kind, content string) error
	ListAgents(ctx context.Context, workspaceID string) ([]workspaces.Agent, error)
	UpsertAgent(ctx context.Context, id *string, agent workspaces.Agent) (workspaces.Agent, error)
	ListContextFolders(ctx context.Context, workspaceID string) ([]workspaces.ContextFolder, error)
	UpsertContextFolder(ctx context.Context, id *string, folder workspaces.ContextFolder) (workspaces.ContextFolder, error)
	ListSkills(ctx context.Context, workspaceID string) ([]workspaces.Skill, error)
	SetSkillEnabled(ctx context.Context, id string, enabled bool) error
}

// Pipelines is what this package needs of the task store.
type Pipelines interface {
	Pipelines(ctx context.Context, workspaceID string) ([]agenttasks.Pipeline, error)
	SavePipeline(ctx context.Context, workspaceID string, pipeline agenttasks.Pipeline) (agenttasks.Pipeline, error)
}

// Deps are what the two commands work with.
type Deps struct {
	Workspaces Workspaces
	Pipelines  Pipelines
	// ImportSkill installs into a workspace the skill a folder holds.
	ImportSkill func(ctx context.Context, workspaceID, folder string) (workspaces.Skill, error)
	// Home is the person's home folder, "" when unknown: `~` is then left as written.
	Home string
}

// Export reads a workspace's configuration.
func Export(ctx context.Context, deps Deps, workspaceID string) (Config, error) {
	workspace, err := deps.Workspaces.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return Config{}, err
	}
	config := Config{Format: Version, Name: workspace.Name}

	prompt := func(kind string) (string, error) { return deps.Workspaces.GetWorkspacePrompt(ctx, workspaceID, kind) }
	instructions, err := prompt(workspaces.AgentInstructionsKind)
	if err != nil {
		return Config{}, err
	}
	config.Instructions = &instructions
	permissions, err := prompt(workspaces.AgentPermissionsKind)
	if err != nil {
		return Config{}, err
	}
	config.Permissions = &permissions
	protected, err := prompt(workspaces.ProtectedCommandsKind)
	if err != nil {
		return Config{}, err
	}
	config.Protected = lines(protected)
	allowed, err := prompt(workspaces.AgentAllowedKind)
	if err != nil {
		return Config{}, err
	}
	config.Allowed = lines(allowed)

	agents, err := deps.Workspaces.ListAgents(ctx, workspaceID)
	if err != nil {
		return Config{}, err
	}
	config.Agents = make([]Agent, 0, len(agents))
	for _, agent := range agents {
		config.Agents = append(config.Agents, Agent{
			Name: agent.Name, Role: agent.Role, Provider: agent.Provider, Model: agent.Model,
			Effort: agent.Effort, Prompt: agent.Prompt, Disabled: !agent.Enabled,
		})
	}

	pipelines, err := deps.Pipelines.Pipelines(ctx, workspaceID)
	if err != nil {
		return Config{}, err
	}
	config.Pipelines = make([]Pipeline, 0, len(pipelines))
	for _, pipeline := range pipelines {
		if pipeline.Builtin {
			continue
		}
		config.Pipelines = append(config.Pipelines, Pipeline{
			Name: pipeline.Name, Steps: stepsWith(pipeline.Steps, deps.Home, collapse),
			MaxMinutes: pipeline.MaxMinutes, MaxUSD: pipeline.MaxUSD,
		})
	}

	folders, err := deps.Workspaces.ListContextFolders(ctx, workspaceID)
	if err != nil {
		return Config{}, err
	}
	config.ContextFolders = make([]Folder, 0, len(folders))
	for _, folder := range folders {
		config.ContextFolders = append(config.ContextFolders, Folder{
			Path: collapse(folder.Path, deps.Home), Purpose: folder.Purpose,
			Writable: folder.Writable, ClosingOnly: folder.ClosingOnly, Disabled: !folder.Enabled,
		})
	}

	skills, err := deps.Workspaces.ListSkills(ctx, workspaceID)
	if err != nil {
		return Config{}, err
	}
	config.Skills = make([]Skill, 0, len(skills))
	for _, skill := range skills {
		config.Skills = append(config.Skills, Skill{Name: skill.SkillName, Source: skill.SourceRepo, Disabled: !skill.Enabled})
	}
	return config, nil
}

// Encode is a configuration as its file.
func Encode(config Config) ([]byte, error) {
	raw, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode the workspace configuration: %w", err)
	}
	return append(raw, '\n'), nil
}

// Decode reads a file's content as a configuration, or says why it is not one.
func Decode(raw []byte) (Config, error) {
	var config Config
	if err := json.Unmarshal(raw, &config); err != nil {
		return Config{}, ErrNotAConfig
	}
	if config.Format == 0 {
		config.Format, config.LegacyFormat = config.LegacyFormat, 0
	}
	if config.Format < 1 {
		return Config{}, ErrNotAConfig
	}
	if config.Format > Version {
		return Config{}, ErrVersion
	}
	return config, nil
}

// ReadFile reads the configuration at path.
func ReadFile(path string) (Config, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Config{}, fmt.Errorf("read the workspace configuration: %w", err)
	}
	if info.IsDir() || info.Size() > maxFileBytes {
		return Config{}, ErrNotAConfig
	}
	raw, err := os.ReadFile(path) //nolint:gosec // G304: the path came from a native file dialog
	if err != nil {
		return Config{}, fmt.Errorf("read the workspace configuration: %w", err)
	}
	return Decode(raw)
}

// lines are a prompt's lines that say something, as the file lists them.
func lines(content string) []string {
	out := make([]string, 0, 8)
	for line := range strings.SplitSeq(content, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

// stepsWith are a pipeline's steps with the folder of each context step (TASK-020) rewritten by
// place: a step names its folder by its full path, which is this machine's, so the file carries
// it from `~` like a context folder's own.
func stepsWith(steps []agenttasks.Step, home string, place func(path, home string) string) []agenttasks.Step {
	out := make([]agenttasks.Step, 0, len(steps))
	for _, step := range steps {
		if step.Folder != "" {
			step.Folder = place(step.Folder, home)
		}
		out = append(out, step)
	}
	return out
}

// collapse writes home at the start of path as `~`.
func collapse(path, home string) string {
	if home == "" {
		return path
	}
	if path == home {
		return "~"
	}
	if rest, found := strings.CutPrefix(path, home+string(filepath.Separator)); found {
		return "~/" + filepath.ToSlash(rest)
	}
	return path
}

// expand is collapse's inverse; a path that does not start with `~` is answered as it is.
func expand(path, home string) string {
	if home == "" {
		return path
	}
	if path == "~" {
		return home
	}
	if rest, found := strings.CutPrefix(path, "~/"); found {
		return filepath.Join(home, filepath.FromSlash(rest))
	}
	return path
}
