package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"github.com/gastonlarap-a11y/code-flow/backend/platform"
	"github.com/gastonlarap-a11y/code-flow/backend/workspaces"
)

// A workspace's skills for a turn nobody attends (TASK-046, AI-068).
//
// A console is granted a folder whose `.claude/skills` Claude Code loads — but only with the
// `project` setting source, which an unattended turn leaves out so that the repository's own
// hooks and plugins stay out of it. A plugin folder loads without it, so the same skills are laid
// out as one: `<folder>/.claude-plugin/plugin.json` and `<folder>/skills/<name>/`.

// skillsPluginName is what the plugin is called, and so what each skill is named under: a turn
// sees `workspace:<skill>`.
const skillsPluginName = "workspace"

// skillsPluginManifest is the plugin's whole manifest; a name is all Claude Code requires.
const skillsPluginManifest = `{"name": "` + skillsPluginName + `", "description": "The skills of this CodeFlow workspace."}` + "\n"

// SkillsPluginPath is one plugin folder per workspace: its skills are the same whichever turn
// starts on them.
func (a agentContext) SkillsPluginPath(workspaceID string) string {
	return filepath.Join(a.paths.Base(), "agents", "skills-plugin-"+shortHash(workspaceID))
}

// SkillsPlugin rebuilds the workspace's plugin folder from its enabled skills and answers it, or
// "" when none is enabled.
//
// Built aside and swapped in, like a console's staging folder and for the same reason: a turn
// already running on the old folder loses it for the time of one rename.
func (a agentContext) SkillsPlugin(ctx context.Context, workspaceID string) (string, error) {
	if a.store == nil || workspaceID == "" {
		return "", nil
	}
	skills, err := a.store.ListSkills(ctx, workspaceID)
	if err != nil {
		return "", fmt.Errorf("listing the workspace's skills: %w", err)
	}
	dest := a.SkillsPluginPath(workspaceID)
	enabled := make([]string, 0, len(skills))
	for _, skill := range skills {
		if skill.Enabled {
			enabled = append(enabled, skill.SkillName)
		}
	}
	if len(enabled) == 0 {
		if err := os.RemoveAll(dest); err != nil {
			return "", fmt.Errorf("clearing the staged skills plugin: %w", err)
		}
		return "", nil
	}

	staging := dest + ".new-" + uuid.NewString()[:8]
	if err := a.buildSkillsPlugin(workspaceID, enabled, staging, false); err != nil {
		_ = os.RemoveAll(staging) // best effort: the build error is the one to report
		return "", err
	}
	if err := os.RemoveAll(dest); err != nil {
		_ = os.RemoveAll(staging) // best effort, as above
		return "", fmt.Errorf("replacing the staged skills plugin: %w", err)
	}
	if err := os.Rename(staging, dest); err != nil {
		_ = os.RemoveAll(staging) // best effort, as above
		// Another turn of this workspace swapped its own copy in between: the same skills.
		if _, statErr := os.Stat(dest); statErr == nil {
			return dest, nil
		}
		return "", fmt.Errorf("installing the staged skills plugin: %w", err)
	}
	return dest, nil
}

// buildSkillsPlugin writes the plugin into dir: its manifest, then each skill — with what it
// approves for itself only when approvals says so: a console's, where the person is (AGT-045), not
// an unattended turn's.
func (a agentContext) buildSkillsPlugin(workspaceID string, names []string, dir string, approvals bool) error {
	manifest := filepath.Join(dir, ".claude-plugin", "plugin.json")
	if err := os.MkdirAll(filepath.Dir(manifest), platform.DirPerm); err != nil {
		return fmt.Errorf("creating the skills plugin: %w", err)
	}
	if err := os.WriteFile(manifest, []byte(skillsPluginManifest), platform.FilePerm); err != nil {
		return fmt.Errorf("writing the skills plugin's manifest: %w", err)
	}
	for _, name := range names {
		skill := filepath.Join(dir, "skills", name)
		if err := workspaces.CopySkill(a.paths, workspaceID, name, skill); err != nil {
			return fmt.Errorf("staging the skill %s: %w", name, err)
		}
		if approvals {
			continue
		}
		if err := dropApprovals(filepath.Join(skill, "SKILL.md")); err != nil {
			return fmt.Errorf("staging the skill %s: %w", name, err)
		}
	}
	return nil
}

// dropApprovals rewrites a staged skill's file without its `allowed-tools`. A skill with no such
// file, or with nothing to drop, is left as it was copied.
func dropApprovals(path string) error {
	raw, err := os.ReadFile(path) //nolint:gosec // G304: a file this package just copied into its own staging folder
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	stripped := withoutApprovals(string(raw))
	if stripped == string(raw) {
		return nil
	}
	// gosec G703: the same file read above — `SKILL.md` of a skill named by one of the workspace's
	// own rows, inside the staging folder buildSkillsPlugin has just created.
	return os.WriteFile(path, []byte(stripped), platform.FilePerm) //nolint:gosec
}

// withoutApprovals is a skill's Markdown without the `allowed-tools` key of its front matter.
//
// That key approves tools for as long as the skill is in use, and it is honoured in a turn held
// to reading: measured 2026-12-07 (Claude Code 2.1.337), a plugin skill declaring
// `allowed-tools: Bash(touch *)` created a file under `--permission-mode dontAsk` with `Bash` not
// approved. What an unattended turn may run is the workspace's to say — its allowed rules, its
// protected commands — and not something a skill grants itself. In a console the person is there
// to be asked, and the skill is handed over as it is.
//
// Only the key is dropped, with the lines that continue it; text that is not front matter is
// answered unchanged.
func withoutApprovals(markdown string) string {
	lines := strings.SplitAfter(markdown, "\n")
	if strings.TrimRight(lines[0], "\r\n") != "---" {
		return markdown
	}
	var out strings.Builder
	out.WriteString(lines[0])
	dropping := false
	for i := 1; i < len(lines); i++ {
		text := strings.TrimRight(lines[i], "\r\n")
		if text == "---" {
			// The front matter ends here: everything after it is the skill's own words.
			out.WriteString(strings.Join(lines[i:], ""))
			return out.String()
		}
		// A key starts at the margin; an indented line or a list item continues the one above.
		if text != "" && !strings.HasPrefix(text, " ") && !strings.HasPrefix(text, "\t") && !strings.HasPrefix(text, "-") {
			key, _, _ := strings.Cut(text, ":")
			dropping = strings.EqualFold(strings.TrimSpace(key), "allowed-tools")
		}
		if !dropping {
			out.WriteString(lines[i])
		}
	}
	// Never closed: not front matter after all.
	return markdown
}
