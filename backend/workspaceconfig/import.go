package workspaceconfig

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
	"github.com/gastonlarap-a11y/code-flow/backend/workspaces"
)

// Report is what an import did, as the renderer shows it.
type Report struct {
	// Prompts names which of the workspace's texts were replaced: `instructions`,
	// `protected_commands`, `allowed`, `permissions`.
	Prompts          []string `json:"prompts"`
	AgentsCreated    int      `json:"agents_created"`
	AgentsUpdated    int      `json:"agents_updated"`
	PipelinesCreated int      `json:"pipelines_created"`
	PipelinesUpdated int      `json:"pipelines_updated"`
	FoldersCreated   int      `json:"folders_created"`
	FoldersUpdated   int      `json:"folders_updated"`
	// SkillsInstalled are the skills installed from a folder the file named.
	SkillsInstalled []string `json:"skills_installed"`
	// Skipped is what the file asked for and could not be done, each with why. The rest of the
	// file was still applied.
	Skipped []Skipped `json:"skipped"`
}

// Skipped is one thing an import left undone.
type Skipped struct {
	// Kind is `agent`, `pipeline`, `context_folder` or `skill`.
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// Import applies a configuration to a workspace. configDir is the folder the file is in, which a
// skill's relative folder is read against.
//
// It adds and replaces, and never removes: an agent, a pipeline, a folder or a skill the file
// does not name stays as it is, so importing twice changes nothing the second time and a file
// that says one thing changes that one thing. One entry that cannot be applied — a folder that
// does not exist on this machine, a pipeline that could not run — is reported and the rest goes
// on: a configuration brought from another machine is expected to fit this one only in part.
func Import(ctx context.Context, deps Deps, workspaceID string, config Config, configDir string) (Report, error) {
	report := Report{Prompts: make([]string, 0, 4), SkillsInstalled: make([]string, 0), Skipped: make([]Skipped, 0)}
	if _, err := deps.Workspaces.GetWorkspace(ctx, workspaceID); err != nil {
		return report, err
	}

	if err := importPrompts(ctx, deps, workspaceID, config, &report); err != nil {
		return report, err
	}
	if err := importAgents(ctx, deps, workspaceID, config.Agents, &report); err != nil {
		return report, err
	}
	if err := importPipelines(ctx, deps, workspaceID, config.Pipelines, &report); err != nil {
		return report, err
	}
	if err := importFolders(ctx, deps, workspaceID, config.ContextFolders, &report); err != nil {
		return report, err
	}
	if err := importSkills(ctx, deps, workspaceID, config.Skills, configDir, &report); err != nil {
		return report, err
	}
	return report, nil
}

func importPrompts(ctx context.Context, deps Deps, workspaceID string, config Config, report *Report) error {
	texts := []struct {
		name, kind string
		said       bool
		content    string
	}{
		{"instructions", workspaces.AgentInstructionsKind, config.Instructions != nil, deref(config.Instructions)},
		{"protected_commands", workspaces.ProtectedCommandsKind, config.Protected != nil, strings.Join(config.Protected, "\n")},
		{"allowed", workspaces.AgentAllowedKind, config.Allowed != nil, strings.Join(config.Allowed, "\n")},
		{"permissions", workspaces.AgentPermissionsKind, config.Permissions != nil, deref(config.Permissions)},
	}
	for _, text := range texts {
		if !text.said {
			continue
		}
		if err := deps.Workspaces.SetWorkspacePrompt(ctx, workspaceID, text.kind, text.content); err != nil {
			return err
		}
		report.Prompts = append(report.Prompts, text.name)
	}
	return nil
}

func importAgents(ctx context.Context, deps Deps, workspaceID string, agents []Agent, report *Report) error {
	existing, err := deps.Workspaces.ListAgents(ctx, workspaceID)
	if err != nil {
		return err
	}
	for _, agent := range agents {
		name := strings.TrimSpace(agent.Name)
		role := strings.TrimSpace(agent.Role)
		if name == "" {
			report.skip("agent", role, "it has no name")
			continue
		}
		row := workspaces.Agent{
			WorkspaceID: workspaceID, Name: name, Role: role, Provider: agent.Provider, Model: agent.Model,
			Effort: agent.Effort, Prompt: agent.Prompt, Enabled: !agent.Disabled,
		}
		var id *string
		for _, known := range existing {
			if sameAgent(known, role, name) {
				id = &known.ID
				break
			}
		}
		saved, err := deps.Workspaces.UpsertAgent(ctx, id, row)
		if err != nil {
			report.skip("agent", name, err.Error())
			continue
		}
		if id != nil {
			report.AgentsUpdated++
			continue
		}
		report.AgentsCreated++
		// The file may name the same agent twice: the second is the first, updated.
		existing = append(existing, saved)
	}
	return nil
}

// sameAgent reports whether known is the agent a file's entry means: the one with its role, or —
// for an entry with no role — the one with its name and no role either.
func sameAgent(known workspaces.Agent, role, name string) bool {
	if role != "" {
		return strings.EqualFold(known.Role, role)
	}
	return known.Role == "" && strings.EqualFold(known.Name, name)
}

func importPipelines(ctx context.Context, deps Deps, workspaceID string, pipelines []Pipeline, report *Report) error {
	existing, err := deps.Pipelines.Pipelines(ctx, workspaceID)
	if err != nil {
		return err
	}
	for _, pipeline := range pipelines {
		name := strings.TrimSpace(pipeline.Name)
		row := agenttasks.Pipeline{
			Name: name, Steps: stepsWith(pipeline.Steps, deps.Home, expand),
			MaxMinutes: pipeline.MaxMinutes, MaxUSD: pipeline.MaxUSD,
		}
		for _, known := range existing {
			if !known.Builtin && strings.EqualFold(known.Name, name) {
				row.ID = known.ID
				break
			}
		}
		// The task store refuses what could not run, and its reason is the one to show.
		saved, err := deps.Pipelines.SavePipeline(ctx, workspaceID, row)
		if err != nil {
			report.skip("pipeline", name, err.Error())
			continue
		}
		if row.ID != "" {
			report.PipelinesUpdated++
			continue
		}
		report.PipelinesCreated++
		existing = append(existing, saved)
	}
	return nil
}

func importFolders(ctx context.Context, deps Deps, workspaceID string, folders []Folder, report *Report) error {
	existing, err := deps.Workspaces.ListContextFolders(ctx, workspaceID)
	if err != nil {
		return err
	}
	for _, folder := range folders {
		// The same checks a folder added by hand goes through: it exists, it is not the whole
		// home, it holds no credentials. A file is not a way around them.
		path, err := workspaces.CleanContextFolder(expand(strings.TrimSpace(folder.Path), deps.Home), deps.Home)
		if err != nil {
			report.skip("context_folder", folder.Path, err.Error())
			continue
		}
		row := workspaces.ContextFolder{
			WorkspaceID: workspaceID, Path: path, Purpose: strings.TrimSpace(folder.Purpose),
			Writable: folder.Writable, ClosingOnly: folder.ClosingOnly, Enabled: !folder.Disabled,
		}
		var id *string
		for _, known := range existing {
			if known.Path == path {
				id = &known.ID
				break
			}
		}
		saved, err := deps.Workspaces.UpsertContextFolder(ctx, id, row)
		if err != nil {
			report.skip("context_folder", folder.Path, err.Error())
			continue
		}
		if id != nil {
			report.FoldersUpdated++
			continue
		}
		report.FoldersCreated++
		existing = append(existing, saved)
	}
	return nil
}

func importSkills(ctx context.Context, deps Deps, workspaceID string, skills []Skill, configDir string, report *Report) error {
	existing, err := deps.Workspaces.ListSkills(ctx, workspaceID)
	if err != nil {
		return err
	}
	installed := make(map[string]workspaces.Skill, len(existing))
	for _, skill := range existing {
		installed[skill.SkillName] = skill
	}

	for _, skill := range skills {
		name := strings.TrimSpace(skill.Name)
		known, found := installed[name]
		if !found {
			if skill.Folder == "" {
				report.skip("skill", name, missingSkill(skill.Source))
				continue
			}
			if known, err = deps.ImportSkill(ctx, workspaceID, skillFolder(skill.Folder, configDir, deps.Home)); err != nil {
				report.skip("skill", name, err.Error())
				continue
			}
			// A skill is named after its folder: one filed under another name is still installed,
			// and is said under the name it has.
			installed[known.SkillName] = known
			report.SkillsInstalled = append(report.SkillsInstalled, known.SkillName)
		}
		if known.Enabled == skill.Disabled {
			if err := deps.Workspaces.SetSkillEnabled(ctx, known.ID, !skill.Disabled); err != nil {
				return err
			}
		}
	}
	return nil
}

// missingSkill says what to do about a skill the workspace does not have and the file brings no
// folder for: its files are not in the file, so it is installed where skills are.
func missingSkill(source string) string {
	if source == "" || source == workspaces.SourceLocal {
		return "this workspace does not have it, and the file does not say where its folder is: import it from its folder in Settings → Skills"
	}
	return fmt.Sprintf("this workspace does not have it: install it from %s in Settings → Skills", source)
}

// skillFolder is where a file's skill folder is: under home for `~`, as written when absolute,
// beside the file otherwise.
func skillFolder(folder, configDir, home string) string {
	folder = expand(folder, home)
	if filepath.IsAbs(folder) {
		return filepath.Clean(folder)
	}
	return filepath.Join(configDir, filepath.FromSlash(folder))
}

func (r *Report) skip(kind, name, reason string) {
	r.Skipped = append(r.Skipped, Skipped{Kind: kind, Name: name, Reason: reason})
}

func deref(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}
