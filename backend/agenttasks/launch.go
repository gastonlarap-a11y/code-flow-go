package agenttasks

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// Launch is how a task is to be started, as the person chose it in the task's dialog (TASK-033).
//
// The renderer's to read and write: nothing here is acted on by the runner, which is told what to
// do by the command that starts the task. It is kept so that a task saved without being started,
// or looked at after it was, shows what was chosen instead of the dialog's defaults.
type Launch struct {
	// Mode is "console" or "background"; "" for a task whose dialog was never filled in.
	Mode string `json:"mode"`
	// Preset is the console preset's id, for a console.
	Preset string `json:"preset"`
	// Worktree is whether the work is done in a worktree of its own, where that is a choice.
	Worktree bool `json:"worktree"`
	// Pipeline is the pipeline's id, "" for a single turn.
	Pipeline string `json:"pipeline"`
	// ApprovePlan stops a single agent's run at its plan (TASK-028).
	ApprovePlan bool `json:"approve_plan"`
	// Who is "one", "race" or "team".
	Who string `json:"who"`
	// Contenders are a race's, in order; never null.
	Contenders []Contender `json:"contenders"`
	// ReviewPlan holds a team's plan for the person to read first (TASK-018).
	ReviewPlan bool `json:"review_plan"`
	// Agent is the workspace agent of a single turn or a console, "" for none.
	Agent string `json:"agent"`
	// Model is the model of a single turn, "" for the agent's own (TASK-030); since TASK-034 it is
	// also what a pipeline's steps and a team's parts work on when their own agent names none.
	Model string `json:"model"`
	// Effort is the reasoning effort that goes with it (TASK-034), "" for the engine's default.
	Effort string `json:"effort"`
}

// launchFieldLimit bounds each of a launch's free strings: ids and model names, never prose.
const launchFieldLimit = 200

// normalized is the launch as it is stored: bounded, and with a list where the renderer maps one.
func (l Launch) normalized() Launch {
	clip := func(value string) string {
		value = strings.TrimSpace(value)
		if len(value) > launchFieldLimit {
			value = strings.ToValidUTF8(value[:launchFieldLimit], "")
		}
		return value
	}
	l.Mode, l.Preset, l.Pipeline, l.Who = clip(l.Mode), clip(l.Preset), clip(l.Pipeline), clip(l.Who)
	l.Agent, l.Model, l.Effort = clip(l.Agent), clip(l.Model), clip(l.Effort)

	contenders := make([]Contender, 0, len(l.Contenders))
	for _, contender := range l.Contenders {
		if len(contenders) == maxContenders {
			break
		}
		contenders = append(contenders, Contender{
			Provider: clip(contender.Provider), Model: clip(contender.Model), Effort: clip(contender.Effort),
		})
	}
	l.Contenders = contenders
	return l
}

func (l Launch) encode() (string, error) {
	raw, err := json.Marshal(l.normalized())
	if err != nil {
		return "", fmt.Errorf("encode a task's launch: %w", err)
	}
	return string(raw), nil
}

// decodeLaunch reads a stored launch. One that is blank or does not parse is the empty launch: the
// dialog then offers its defaults rather than the board failing to load.
func decodeLaunch(stored string) Launch {
	var launch Launch
	if stored != "" {
		if json.Unmarshal([]byte(stored), &launch) != nil {
			launch = Launch{}
		}
	}
	return launch.normalized()
}

// ---- launch templates (TASK-033) ----------------------------------------------------------------

// LaunchTemplate is a launch kept under a name, for a workspace's tasks to be started from.
type LaunchTemplate struct {
	// ID is "" for one not saved yet.
	ID     string `json:"id"`
	Name   string `json:"name"`
	Launch Launch `json:"launch"`
	// Builtin marks the ones that are code (TASK-036): they can be started from and kept under
	// another name, not replaced or deleted.
	Builtin bool `json:"builtin"`
}

const (
	templateNameLimit = 80
	// maxLaunchTemplates bounds a workspace's list: it is a menu, read whole each time.
	maxLaunchTemplates = 30
	// builtinTemplatePrefix starts the id of every built-in template. A stored one's id is a UUID,
	// which has no colon: the two cannot be mistaken for each other.
	builtinTemplatePrefix = "builtin:"
)

var (
	// ErrTemplateName refuses a template with nothing to call it by.
	ErrTemplateName = errors.New("a launch template needs a name")
	// ErrTemplateNotFound is returned when a template a save names does not exist.
	ErrTemplateNotFound = errors.New("launch template not found")
	// ErrTooManyTemplates refuses one more than a workspace keeps.
	ErrTooManyTemplates = fmt.Errorf("a workspace keeps at most %d launch templates", maxLaunchTemplates)
	// ErrBuiltinTemplate refuses to replace or delete a template that is code.
	ErrBuiltinTemplate = errors.New("a built-in launch template cannot be changed: keep it under another name and change the copy")
)

// BuiltinLaunchTemplates are the ways of starting a task every workspace has from the first day
// (TASK-036): the choices the dialog offers, already made for the work most often done.
//
// None names an engine, a model, an agent or a console preset — those are the person's, and differ
// from one machine to the next — so each runs on whatever agents' work is routed to. What they do
// name is the shape of the work and how hard to think about it: an effort the routed engine does
// not take is dropped at its boundary (AI-064), never refused. The names are the renderer's to
// translate, by id; the one here is what a renderer that does not know the id shows.
func BuiltinLaunchTemplates() []LaunchTemplate {
	background := func(pipeline, effort string) Launch {
		return Launch{Mode: "background", Worktree: true, Pipeline: pipeline, Who: "one", Effort: effort}
	}
	approved := background("plan-implement-review", "high")
	approved.ApprovePlan = true

	race := background("", "")
	race.Who = "race"
	// The same model twice, thinking differently: what the extra effort buys, side by side.
	race.Contenders = []Contender{{Effort: "medium"}, {Effort: "xhigh"}}

	team := background("implement-verify-repair", "")
	team.Who, team.ReviewPlan = "team", true

	templates := []LaunchTemplate{
		{ID: "console-worktree", Name: "Console in a worktree", Launch: Launch{Mode: "console", Worktree: true, Who: "one"}},
		{ID: "quick-change", Name: "Quick change", Launch: background("implement-verify-repair", "medium")},
		{ID: "feature-approved-plan", Name: "Feature with an approved plan", Launch: approved},
		{ID: "bug-fix", Name: "Bug fix", Launch: background("fix-bug", "high")},
		{ID: "investigate", Name: "Investigate without changing anything", Launch: background("investigate", "high")},
		{ID: "delicate-change", Name: "Delicate change, reviewed twice", Launch: background("plan-implement-double-review", "xhigh")},
		{ID: "race-two-efforts", Name: "Race of two efforts", Launch: race},
		{ID: "team-reviewed-plan", Name: "Team with a reviewed plan", Launch: team},
	}
	for i := range templates {
		templates[i].ID = builtinTemplatePrefix + templates[i].ID
		templates[i].Builtin = true
		templates[i].Launch = templates[i].Launch.normalized()
	}
	return templates
}

// LaunchTemplates lists the templates a workspace's tasks can be started from: the built-in ones,
// then its own, oldest first. Never nil.
func (s *Store) LaunchTemplates(ctx context.Context, workspaceID string) ([]LaunchTemplate, error) {
	out := BuiltinLaunchTemplates()
	err := s.db.Read(ctx, func(ctx context.Context, db *sql.DB) error {
		rows, err := db.QueryContext(ctx,
			`SELECT id, name, launch FROM agent_launch_templates WHERE workspace_id = ? ORDER BY created_at, id`, workspaceID)
		if err != nil {
			return fmt.Errorf("list launch templates: %w", err)
		}
		defer func() { _ = rows.Close() }() // a read: there is nothing to lose by a failed close

		for rows.Next() {
			var (
				template LaunchTemplate
				launch   string
			)
			if err := rows.Scan(&template.ID, &template.Name, &launch); err != nil {
				return fmt.Errorf("scan launch template: %w", err)
			}
			template.Launch = decodeLaunch(launch)
			out = append(out, template)
		}
		return rows.Err()
	})
	return out, err
}

// SaveLaunchTemplate creates a template when its id is empty and replaces it otherwise, and
// answers it as stored.
func (s *Store) SaveLaunchTemplate(ctx context.Context, workspaceID string, template LaunchTemplate) (LaunchTemplate, error) {
	if strings.HasPrefix(template.ID, builtinTemplatePrefix) {
		return LaunchTemplate{}, ErrBuiltinTemplate
	}
	template.Builtin = false
	template.Name = strings.TrimSpace(template.Name)
	if template.Name == "" {
		return LaunchTemplate{}, ErrTemplateName
	}
	if len(template.Name) > templateNameLimit {
		template.Name = strings.ToValidUTF8(template.Name[:templateNameLimit], "")
	}
	template.Launch = template.Launch.normalized()
	launch, err := template.Launch.encode()
	if err != nil {
		return LaunchTemplate{}, err
	}
	creating := template.ID == ""
	if creating {
		template.ID = uuid.NewString()
	}

	err = s.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		now := s.clock.Now()
		if !creating {
			result, err := tx.ExecContext(ctx,
				`UPDATE agent_launch_templates SET name = ?, launch = ?, updated_at = ? WHERE id = ? AND workspace_id = ?`,
				template.Name, launch, now, template.ID, workspaceID)
			if err != nil {
				return fmt.Errorf("save launch template: %w", err)
			}
			if changed, err := result.RowsAffected(); err != nil {
				return fmt.Errorf("save launch template: %w", err)
			} else if changed == 0 {
				return ErrTemplateNotFound
			}
			return nil
		}
		var kept int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_launch_templates WHERE workspace_id = ?`, workspaceID).Scan(&kept); err != nil {
			return fmt.Errorf("count launch templates: %w", err)
		}
		if kept >= maxLaunchTemplates {
			return ErrTooManyTemplates
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO agent_launch_templates (id, workspace_id, name, launch, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			template.ID, workspaceID, template.Name, launch, now, now); err != nil {
			return fmt.Errorf("save launch template: %w", err)
		}
		return nil
	})
	if err != nil {
		return LaunchTemplate{}, err
	}
	return template, nil
}

// DeleteLaunchTemplate removes a workspace's template. Removing one that is not there is not an
// error: the menu deletes an entry it may already have lost.
func (s *Store) DeleteLaunchTemplate(ctx context.Context, workspaceID, id string) error {
	if strings.HasPrefix(id, builtinTemplatePrefix) {
		return ErrBuiltinTemplate
	}
	return s.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM agent_launch_templates WHERE id = ? AND workspace_id = ?`, id, workspaceID); err != nil {
			return fmt.Errorf("delete launch template: %w", err)
		}
		return nil
	})
}
