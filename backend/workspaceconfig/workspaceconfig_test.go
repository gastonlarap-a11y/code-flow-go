package workspaceconfig_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/coraflow/backend/agenttasks"
	"github.com/gastonlarap-a11y/coraflow/backend/bridge"
	"github.com/gastonlarap-a11y/coraflow/backend/bridge/jsonwire"
	"github.com/gastonlarap-a11y/coraflow/backend/platform"
	"github.com/gastonlarap-a11y/coraflow/backend/storage"
	"github.com/gastonlarap-a11y/coraflow/backend/workspaceconfig"
	"github.com/gastonlarap-a11y/coraflow/backend/workspaces"
)

var fixedClock = storage.FixedClock{At: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)}

// fixture is two workspaces on one database and a home folder that is nobody's.
type fixture struct {
	deps   workspaceconfig.Deps
	store  *workspaces.Store
	home   string
	source workspaces.Workspace
	target workspaces.Workspace
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	db, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "coraflow.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	store := workspaces.NewStore(db, fixedClock)
	skillDeps := workspaces.SkillDeps{Store: store, Paths: platform.NewPaths(t.TempDir())}
	home := t.TempDir()
	source, err := store.CreateWorkspace(t.Context(), "Work", "folder", "#6366f1", nil)
	require.NoError(t, err)
	target, err := store.CreateWorkspace(t.Context(), "Other", "folder", "#6366f1", nil)
	require.NoError(t, err)

	return fixture{
		store: store, home: home, source: source, target: target,
		deps: workspaceconfig.Deps{
			Workspaces: store,
			Pipelines:  agenttasks.NewStore(db, fixedClock),
			Home:       home,
			ImportSkill: func(ctx context.Context, workspaceID, folder string) (workspaces.Skill, error) {
				return workspaces.ImportSkill(ctx, skillDeps, workspaceID, folder)
			},
		},
	}
}

// folder makes a folder under the fixture's home and answers its full path.
func (f fixture) folder(t *testing.T, rel string) string {
	t.Helper()
	path := filepath.Join(f.home, filepath.FromSlash(rel))
	require.NoError(t, os.MkdirAll(path, 0o755))
	return path
}

// skill makes a skill's folder and answers it.
func (f fixture) skill(t *testing.T, rel string) string {
	t.Helper()
	path := f.folder(t, rel)
	require.NoError(t, os.WriteFile(filepath.Join(path, "SKILL.md"), []byte("---\nname: x\n---\n"), 0o600))
	return path
}

// configured fills the source workspace with one of everything and answers what it exports.
func (f fixture) configured(t *testing.T) workspaceconfig.Config {
	t.Helper()
	ctx, id := t.Context(), f.source.ID
	docs := f.folder(t, "code/docs")

	for kind, content := range map[string]string{
		workspaces.AgentInstructionsKind: "Answer in Spanish.\nNever commit.",
		workspaces.ProtectedCommandsKind: "git push --force *\n\n  kubectl delete *  \n",
		workspaces.AgentAllowedKind:      "Bash(go test *)",
		workspaces.AgentPermissionsKind:  "rules",
	} {
		require.NoError(t, f.store.SetWorkspacePrompt(ctx, id, kind, content))
	}
	_, err := f.store.UpsertAgent(ctx, nil, workspaces.Agent{
		WorkspaceID: id, Name: "Backend", Role: "backend", Provider: "claude", Model: "sonnet", Effort: "high",
		Prompt: "You write Go.", Enabled: true,
	})
	require.NoError(t, err)
	_, err = f.store.UpsertAgent(ctx, nil, workspaces.Agent{WorkspaceID: id, Name: "Scribe", Prompt: "You take notes."})
	require.NoError(t, err)
	_, err = f.store.UpsertContextFolder(ctx, nil, workspaces.ContextFolder{
		WorkspaceID: id, Path: docs, Purpose: "The specification.", Writable: true, ClosingOnly: true, Enabled: true,
	})
	require.NoError(t, err)
	_, err = f.deps.Pipelines.SavePipeline(ctx, id, agenttasks.Pipeline{
		Name: "Change", MaxMinutes: 30,
		Steps: []agenttasks.Step{
			{ID: "plan", Kind: agenttasks.StepPlan, Role: "backend", Ask: true},
			{ID: "build", Kind: agenttasks.StepWork, Role: "backend", Check: true, Retries: 1},
			{ID: "record", Kind: agenttasks.StepContext, Folder: docs, Prompt: "Record what changed."},
		},
	})
	require.NoError(t, err)
	_, err = f.deps.ImportSkill(ctx, id, f.skill(t, "skills/research"))
	require.NoError(t, err)

	config, err := workspaceconfig.Export(ctx, f.deps, id)
	require.NoError(t, err)
	return config
}

func TestAnExportedWorkspaceIsWhatItWasToldAndNothingOfTheMachine(t *testing.T) {
	f := newFixture(t)
	config := f.configured(t)

	assert.Equal(t, workspaceconfig.Version, config.Format)
	assert.Equal(t, "Work", config.Name)
	assert.Equal(t, "Answer in Spanish.\nNever commit.", *config.Instructions)
	assert.Equal(t, "rules", *config.Permissions)
	assert.Equal(t, []string{"git push --force *", "kubectl delete *"}, config.Protected, "blank lines say nothing")
	assert.Equal(t, []string{"Bash(go test *)"}, config.Allowed)
	assert.Equal(t, []workspaceconfig.Agent{
		{Name: "Backend", Role: "backend", Provider: "claude", Model: "sonnet", Effort: "high", Prompt: "You write Go."},
		{Name: "Scribe", Prompt: "You take notes.", Disabled: true},
	}, config.Agents)
	assert.Equal(t, []workspaceconfig.Folder{{Path: "~/code/docs", Purpose: "The specification.", Writable: true, ClosingOnly: true}}, config.ContextFolders)
	assert.Equal(t, []workspaceconfig.Skill{{Name: "research", Source: workspaces.SourceLocal}}, config.Skills)

	require.Len(t, config.Pipelines, 1, "the built-in pipelines are every workspace's, never in the file")
	assert.Equal(t, "Change", config.Pipelines[0].Name)
	assert.Equal(t, "~/code/docs", config.Pipelines[0].Steps[2].Folder, "a context step's folder is carried from ~")

	raw, err := workspaceconfig.Encode(config)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), f.home, "the home folder is this machine's")
	assert.NotContains(t, string(raw), f.source.ID, "an id means nothing anywhere else")
	assert.NotContains(t, string(raw), "created_at")

	read, err := workspaceconfig.Decode(raw)
	require.NoError(t, err)
	assert.Equal(t, config, read, "the file reads back as what was written")

	t.Run("a workspace with nothing says so, rather than saying nothing", func(t *testing.T) {
		blank, err := workspaceconfig.Export(t.Context(), f.deps, f.target.ID)
		require.NoError(t, err)
		raw, err := workspaceconfig.Encode(blank)
		require.NoError(t, err)
		for _, said := range []string{`"instructions": ""`, `"protected_commands": []`, `"allowed": []`, `"agents": []`, `"skills": []`} {
			assert.Contains(t, string(raw), said)
		}

		// Read into the configured workspace, it clears the texts it says are empty and removes
		// no agent, pipeline, folder or skill: an import never removes.
		read, err := workspaceconfig.Decode(raw)
		require.NoError(t, err)
		_, err = workspaceconfig.Import(t.Context(), f.deps, f.source.ID, read, f.home)
		require.NoError(t, err)
		after, err := workspaceconfig.Export(t.Context(), f.deps, f.source.ID)
		require.NoError(t, err)
		assert.Empty(t, *after.Instructions)
		assert.Empty(t, after.Protected)
		assert.Equal(t, config.Agents, after.Agents)
		assert.Equal(t, config.Pipelines, after.Pipelines)
		assert.Equal(t, config.ContextFolders, after.ContextFolders)
	})
}

func TestImportMakesAnotherWorkspaceTheSame(t *testing.T) {
	f := newFixture(t)
	config := f.configured(t)
	ctx := t.Context()

	report, err := workspaceconfig.Import(ctx, f.deps, f.target.ID, config, f.home)
	require.NoError(t, err)
	assert.Equal(t, workspaceconfig.Report{
		Prompts:       []string{"instructions", "protected_commands", "allowed", "permissions"},
		AgentsCreated: 2, PipelinesCreated: 1, FoldersCreated: 1,
		SkillsInstalled: []string{},
		// A skill's files are not in the file: it says where the skill comes from instead.
		Skipped: []workspaceconfig.Skipped{{
			Kind: "skill", Name: "research",
			Reason: "this workspace does not have it, and the file does not say where its folder is: import it from its folder in Settings → Skills",
		}},
	}, report)

	imported, err := workspaceconfig.Export(ctx, f.deps, f.target.ID)
	require.NoError(t, err)
	want := config
	want.Name, want.Skills = "Other", []workspaceconfig.Skill{}
	assert.Equal(t, want, imported)

	t.Run("a second import changes nothing", func(t *testing.T) {
		report, err := workspaceconfig.Import(ctx, f.deps, f.target.ID, config, f.home)
		require.NoError(t, err)
		assert.Zero(t, report.AgentsCreated+report.PipelinesCreated+report.FoldersCreated)
		assert.Equal(t, []int{2, 1, 1}, []int{report.AgentsUpdated, report.PipelinesUpdated, report.FoldersUpdated})

		again, err := workspaceconfig.Export(ctx, f.deps, f.target.ID)
		require.NoError(t, err)
		assert.Equal(t, want, again)
	})

	t.Run("the workspace it came from is untouched", func(t *testing.T) {
		source, err := workspaceconfig.Export(ctx, f.deps, f.source.ID)
		require.NoError(t, err)
		assert.Equal(t, config, source)
	})
}

func TestImportLeavesAloneWhatTheFileDoesNotSay(t *testing.T) {
	f := newFixture(t)
	before := f.configured(t)
	ctx := t.Context()

	// One agent, by its role, and one text said empty. Everything else is not said.
	empty := ""
	report, err := workspaceconfig.Import(ctx, f.deps, f.source.ID, workspaceconfig.Config{
		Format:      workspaceconfig.Version,
		Permissions: &empty,
		Agents:      []workspaceconfig.Agent{{Name: "Backend engineer", Role: "BACKEND", Prompt: "You write Go and its tests."}},
	}, f.home)
	require.NoError(t, err)
	assert.Equal(t, []string{"permissions"}, report.Prompts)
	assert.Equal(t, 1, report.AgentsUpdated)
	assert.Zero(t, report.AgentsCreated)

	after, err := workspaceconfig.Export(ctx, f.deps, f.source.ID)
	require.NoError(t, err)
	want := before
	want.Permissions = &empty
	want.Agents = []workspaceconfig.Agent{
		{Name: "Backend engineer", Role: "BACKEND", Prompt: "You write Go and its tests."},
		before.Agents[1],
	}
	assert.Equal(t, want, after)
}

func TestWhatCannotBeAppliedIsSaidAndTheRestGoesOn(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	here := f.folder(t, "code/here")

	report, err := workspaceconfig.Import(ctx, f.deps, f.target.ID, workspaceconfig.Config{
		Format: workspaceconfig.Version,
		Agents: []workspaceconfig.Agent{{Role: "ghost"}, {Name: "QA", Role: "qa"}},
		Pipelines: []workspaceconfig.Pipeline{
			{Name: "Empty"},
			{Name: "Check", Steps: []agenttasks.Step{{ID: "check", Kind: agenttasks.StepWork, Role: "qa", Check: true}}},
		},
		ContextFolders: []workspaceconfig.Folder{
			{Path: "~/code/not-on-this-machine"},
			{Path: "~"},
			{Path: "~/code/here", Disabled: true},
		},
		Skills: []workspaceconfig.Skill{{Name: "deploy", Source: "acme/skills"}},
	}, f.home)
	require.NoError(t, err)

	assert.Equal(t, []int{1, 1, 1}, []int{report.AgentsCreated, report.PipelinesCreated, report.FoldersCreated})
	kinds := make([]string, 0, len(report.Skipped))
	for _, skipped := range report.Skipped {
		kinds = append(kinds, skipped.Kind+" "+skipped.Name)
		assert.NotEmpty(t, skipped.Reason)
	}
	assert.Equal(t, []string{
		"agent ghost", "pipeline Empty", "context_folder ~/code/not-on-this-machine", "context_folder ~", "skill deploy",
	}, kinds)
	assert.Contains(t, report.Skipped[4].Reason, "install it from acme/skills")

	folders, err := f.store.ListContextFolders(ctx, f.target.ID)
	require.NoError(t, err)
	require.Len(t, folders, 1)
	assert.Equal(t, here, folders[0].Path)
	assert.False(t, folders[0].Enabled)
}

func TestASkillIsInstalledFromTheFolderTheFileNames(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	// The file is in <home>/harness/workspace; its skills are beside that folder.
	configDir := f.folder(t, "harness/workspace")
	f.skill(t, "harness/skills/research")
	f.skill(t, "elsewhere/cleanup")

	config := workspaceconfig.Config{
		Format: workspaceconfig.Version,
		Skills: []workspaceconfig.Skill{
			{Name: "research", Folder: "../skills/research"},
			{Name: "cleanup", Folder: "~/elsewhere/cleanup", Disabled: true},
			{Name: "nowhere", Folder: "../skills/nowhere"},
		},
	}
	report, err := workspaceconfig.Import(ctx, f.deps, f.target.ID, config, configDir)
	require.NoError(t, err)
	assert.Equal(t, []string{"research", "cleanup"}, report.SkillsInstalled)
	require.Len(t, report.Skipped, 1)
	assert.Equal(t, "nowhere", report.Skipped[0].Name)

	skills, err := f.store.ListSkills(ctx, f.target.ID)
	require.NoError(t, err)
	enabled := make(map[string]bool, len(skills))
	for _, skill := range skills {
		enabled[skill.SkillName] = skill.Enabled
	}
	assert.Equal(t, map[string]bool{"research": true, "cleanup": false}, enabled)

	t.Run("one the workspace already has is not installed again, only switched", func(t *testing.T) {
		config.Skills = []workspaceconfig.Skill{{Name: "research", Folder: "../skills/gone", Disabled: true}}
		report, err := workspaceconfig.Import(ctx, f.deps, f.target.ID, config, configDir)
		require.NoError(t, err)
		assert.Empty(t, report.SkillsInstalled)
		assert.Empty(t, report.Skipped)

		skills, err := f.store.ListSkills(ctx, f.target.ID)
		require.NoError(t, err)
		for _, skill := range skills {
			assert.False(t, skill.Enabled, skill.SkillName)
		}
	})
}

func TestDecodeRefusesWhatIsNotAConfiguration(t *testing.T) {
	tests := []struct {
		name, raw string
		want      error
	}{
		{"not JSON", `agents: []`, workspaceconfig.ErrNotAConfig},
		{"some other JSON file", `{"name":"package","version":"1.0.0"}`, workspaceconfig.ErrNotAConfig},
		{"a list", `[]`, workspaceconfig.ErrNotAConfig},
		{"a newer format", `{"coraflow_workspace_config":2}`, workspaceconfig.ErrVersion},
		{"a newer format under the mark before 4.0.0", `{"codeflow_workspace_config":2}`, workspaceconfig.ErrVersion},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := workspaceconfig.Decode([]byte(tt.raw))
			assert.ErrorIs(t, err, tt.want)
		})
	}

	config, err := workspaceconfig.Decode([]byte(`{"coraflow_workspace_config":1}`))
	require.NoError(t, err)
	assert.Nil(t, config.Instructions, "a text the file does not have is not said, rather than said empty")
	assert.Nil(t, config.Protected)
}

func TestTheTwoCommands(t *testing.T) {
	f := newFixture(t)
	f.configured(t)
	registry := bridge.NewRegistry()
	workspaceconfig.Register(registry, f.deps)
	registry.Seal()
	service := bridge.NewService(registry, nil)
	file := filepath.Join(t.TempDir(), "work.json")

	params := func(workspaceID, path string) json.RawMessage {
		raw, err := json.Marshal(map[string]string{"workspaceId": workspaceID, "path": path})
		require.NoError(t, err)
		return raw
	}

	out, err := service.Invoke(t.Context(), "export_workspace_config", params(f.source.ID, file))
	require.NoError(t, err)
	assert.JSONEq(t, `{"path":`+string(mustJSON(t, file))+`,"agents":2,"pipelines":1,"context_folders":1,"skills":1}`, string(out))
	info, err := os.Stat(file)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm(), "instructions are the person's own")

	out, err = service.Invoke(t.Context(), "import_workspace_config", params(f.target.ID, file))
	require.NoError(t, err)
	var report workspaceconfig.Report
	require.NoError(t, json.Unmarshal(out, &report))
	assert.Equal(t, 2, report.AgentsCreated)

	t.Run("a file that says nothing answers lists, never null", func(t *testing.T) {
		blank := filepath.Join(t.TempDir(), "blank.json")
		require.NoError(t, os.WriteFile(blank, []byte(`{"coraflow_workspace_config":1}`), 0o600))
		out, err := service.Invoke(t.Context(), "import_workspace_config", params(f.target.ID, blank))
		require.NoError(t, err)
		assert.JSONEq(t, `{"prompts":[],"agents_created":0,"agents_updated":0,"pipelines_created":0,"pipelines_updated":0,
			"folders_created":0,"folders_updated":0,"skills_installed":[],"skipped":[]}`, string(out))

		var report workspaceconfig.Report
		require.NoError(t, json.Unmarshal(out, &report))
		require.NoError(t, jsonwire.AssertNoNilSlices(report))
	})

	refused := []struct {
		name, command string
		params        json.RawMessage
	}{
		{"a path that is not a full one", "export_workspace_config", params(f.source.ID, "work.json")},
		{"a workspace that does not exist", "export_workspace_config", params("nobody", file)},
		{"a file that is not there", "import_workspace_config", params(f.target.ID, filepath.Join(t.TempDir(), "gone.json"))},
		{"a workspace that does not exist, on the way in", "import_workspace_config", params("nobody", file)},
		{"no path at all", "import_workspace_config", json.RawMessage(`{"workspaceId":"` + f.target.ID + `"}`)},
	}
	for _, tt := range refused {
		t.Run(tt.name+" is refused", func(t *testing.T) {
			_, err := service.Invoke(t.Context(), tt.command, tt.params)
			assert.Error(t, err)
		})
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(t, err)
	return raw
}

// WS-014: a file exported before 4.0.0 renamed the app carries the old mark, and is still read; a
// file exported now carries the new one only.
func TestAConfigurationExportedBeforeTheRenameIsStillRead(t *testing.T) {
	config, err := workspaceconfig.Decode([]byte(`{"codeflow_workspace_config":1,"instructions":"be brief"}`))
	require.NoError(t, err)
	assert.Equal(t, 1, config.Format)
	require.NotNil(t, config.Instructions)
	assert.Equal(t, "be brief", *config.Instructions)

	raw, err := workspaceconfig.Encode(workspaceconfig.Config{Format: workspaceconfig.Version})
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"coraflow_workspace_config": 1`)
	assert.NotContains(t, string(raw), "codeflow")
}
