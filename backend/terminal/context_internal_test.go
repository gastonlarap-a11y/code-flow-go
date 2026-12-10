package terminal

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/shared/extradirs"
	"github.com/gastonlarap-a11y/code-flow/backend/shared/protected"
)

// heldNote is what every console with a workspace is told after anything else (AGT-039): that
// recording and sending the work are the person's, even when the workspace lists nothing.
var heldNote = "\n\n" + protected.Note(protected.Held(nil))

var (
	codemapServer = MCPServer{Name: "codemap", Command: "/Apps/Code Flow/CodeFlow", Args: []string{"codemap-mcp", "--root", "/w/it's"}}
	plainServer   = MCPServer{Name: "docs", Command: "npx", Args: []string{"-y", "docs-mcp"}}
	secretServer  = MCPServer{Name: "jira", Command: "jira-mcp", Env: map[string]string{"JIRA_TOKEN": "s3cret"}}
)

func TestPlanContextRewritesOnlyTheCLIsThatTakeServers(t *testing.T) {
	servers := []MCPServer{codemapServer, plainServer, secretServer}
	tests := []struct {
		name     string
		command  string
		servers  []MCPServer
		want     string
		wantFile bool
	}{
		{
			name:     "claude reads a file, flags right after its name",
			command:  "claude --continue",
			servers:  servers,
			want:     "claude --mcp-config '/cfg/mcp.json' --continue",
			wantFile: true,
		},
		{
			name:     "a path to claude is still claude",
			command:  "/usr/local/bin/claude",
			servers:  servers,
			want:     "/usr/local/bin/claude --mcp-config '/cfg/mcp.json'",
			wantFile: true,
		},
		{
			name:    "codex takes -c overrides before its subcommand, never a server with an environment",
			command: "codex resume --last",
			servers: servers,
			want: `codex -c 'mcp_servers.codemap={command="/Apps/Code Flow/CodeFlow",args=["codemap-mcp","--root","/w/it'\''s"]}'` +
				` -c 'mcp_servers.docs={command="npx",args=["-y","docs-mcp"]}' resume --last`,
		},
		{name: "codex with only secret-bearing servers is left alone", command: "codex", servers: []MCPServer{secretServer}, want: "codex"},
		{name: "any other program runs unchanged", command: "opencode --continue", servers: servers, want: "opencode --continue"},
		{name: "no servers, no change", command: "claude", servers: nil, want: "claude"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan, err := planContext(tt.command, tt.servers, "/cfg/mcp.json", ConsoleExtras{})
			require.NoError(t, err)
			assert.Equal(t, tt.want, plan.Command)
			assert.Equal(t, tt.wantFile, plan.File != nil)
		})
	}
}

func TestClaudesFileCarriesEveryServerWithItsEnvironment(t *testing.T) {
	plan, err := planContext("claude", []MCPServer{codemapServer, secretServer}, "/cfg/mcp.json", ConsoleExtras{})
	require.NoError(t, err)

	var got struct {
		MCPServers map[string]struct {
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env"`
		} `json:"mcpServers"`
	}
	require.NoError(t, json.Unmarshal(plan.File, &got))
	assert.Equal(t, codemapServer.Args, got.MCPServers["codemap"].Args)
	assert.Equal(t, []string{}, got.MCPServers["jira"].Args, "an empty list, never null")
	assert.Equal(t, "s3cret", got.MCPServers["jira"].Env["JIRA_TOKEN"], "the file is where an environment goes")
	assert.NotContains(t, plan.Command, "s3cret")
}

type fakeSource struct {
	dir          string
	instructions string
	skillsDir    string
	folders      FolderGrant
	// agents are the workspace's agents' prompts by id (AGT-031).
	agents map[string]string
	// base is the branch the console's worktree was made from (AGT-041).
	base string
	// servers replaces the one secret server the source answers by default.
	servers []MCPServer
	// blocked is what stands in the way of Antigravity's plugin; plugin records what it was asked.
	blocked string
	plugin  *[]pluginCall
}

type pluginCall struct {
	servers []string
	write   bool
}

func (f fakeSource) AntigravityPlugin(_ context.Context, _ string, servers []MCPServer, write bool) ([]string, string, error) {
	names := make([]string, 0, len(servers))
	for _, server := range servers {
		names = append(names, server.Name)
	}
	if f.plugin != nil {
		*f.plugin = append(*f.plugin, pluginCall{servers: names, write: write})
	}
	if f.blocked != "" {
		return []string{}, f.blocked, nil
	}
	return AgyServerRules("codemap"), "", nil
}

func (f fakeSource) WorktreeBase(context.Context, string) string { return f.base }

func (f fakeSource) AgentPrompt(_ context.Context, _, agentID string) (string, error) {
	return f.agents[agentID], nil
}

// AGT-031: a console that works as one of the workspace's agents is told its prompt after the
// workspace's instructions, in a file of its own.
func TestAConsoleIsToldTheAgentItWorksAs(t *testing.T) {
	source := fakeSource{dir: t.TempDir(), instructions: "Be brief.", agents: map[string]string{"a-1": " Plan first. "}}

	for _, cli := range []string{"claude", "codex"} {
		t.Run(cli, func(t *testing.T) {
			command, extras, err := withContext(t.Context(), source, cli, "/w", "ws-1", "a-1", nil, true)
			require.NoError(t, err)
			file := extras.InstructionsFile
			if cli == "codex" {
				file = extras.CodexInstructionsFile
			}
			if file == "" {
				t.Skip("this shell cannot hand Codex a file's content")
			}
			assert.NotEqual(t, source.InstructionsPath(""), strings.TrimSuffix(strings.TrimSuffix(file, ".md"), ".toml"),
				"not the folder's shared file")
			assert.Contains(t, command, file)
			raw, err := os.ReadFile(file)
			require.NoError(t, err)
			assert.Contains(t, string(raw), "Be brief.")
			assert.Contains(t, string(raw), AgentRoleHeading)
			assert.Contains(t, string(raw), "Plan first.")
		})
	}

	t.Run("an agent that is gone leaves the folder's own file", func(t *testing.T) {
		_, extras, err := withContext(t.Context(), source, "claude", "/w", "ws-1", "gone", nil, true)
		require.NoError(t, err)
		assert.Equal(t, source.InstructionsPath("")+".md", extras.InstructionsFile)
		raw, err := os.ReadFile(extras.InstructionsFile)
		require.NoError(t, err)
		assert.Equal(t, "Be brief."+heldNote+"\n", string(raw))
	})
}

func (f fakeSource) Servers(context.Context, string, string) ([]MCPServer, error) {
	if f.servers != nil {
		return f.servers, nil
	}
	return []MCPServer{secretServer}, nil
}
func (f fakeSource) ConfigPath(string) string { return filepath.Join(f.dir, "agents", "mcp.json") }
func (f fakeSource) Instructions(context.Context, string) (string, error) {
	return f.instructions, nil
}
func (f fakeSource) InstructionsPath(string) string { return filepath.Join(f.dir, "agents", "instr") }
func (f fakeSource) Skills(context.Context, string, string, string) (string, error) {
	return f.skillsDir, nil
}
func (f fakeSource) EnabledSkills(context.Context, string) ([]string, error) {
	if f.skillsDir == "" {
		return []string{}, nil
	}
	return []string{"review"}, nil
}
func (f fakeSource) SkillsPath(string) string { return f.skillsDir }
func (f fakeSource) Folders(_ context.Context, _, workspaceID string, own []extradirs.Dir) (FolderGrant, error) {
	grant := f.folders
	if workspaceID == "" {
		grant = FolderGrant{}
	}
	// The console's own after the workspace's, each with a line in the note (AGT-044).
	for _, folder := range own {
		grant.Dirs = append(slices.Clone(grant.Dirs), folder)
		grant.Note = strings.TrimSpace(grant.Note + "\nOWN " + folder.Path)
	}
	return grant, nil
}

// The preview types what a launch would, and writes nothing to get there.
func TestThePreviewMatchesTheLaunchWithoutWritingAnything(t *testing.T) {
	for _, cli := range []string{"claude", "codex"} {
		t.Run(cli, func(t *testing.T) {
			dir := t.TempDir()
			source := fakeSource{dir: dir, instructions: "Be brief.", skillsDir: filepath.Join(dir, "skills")}

			preview, err := previewContext(t.Context(), source, cli+" --flag", "/w", "ws-1", nil, true, false)
			require.NoError(t, err)
			entries, err := os.ReadDir(dir)
			require.NoError(t, err)
			assert.Empty(t, entries, "a preview writes nothing")

			launched, _, err := withContext(t.Context(), source, cli+" --flag", "/w", "ws-1", "", nil, true)
			require.NoError(t, err)
			assert.Equal(t, launched, preview.Command)
			assert.Equal(t, []string{"review"}, preview.Skills)

			if cli == "codex" {
				assert.Equal(t, []string{secretServer.Name}, preview.SkippedServers, "its credentials would be on the line")
				assert.Empty(t, preview.Servers)
				assert.Equal(t, shellSubstitutes(t.Context()), preview.Instructions)
				return
			}
			assert.Equal(t, []string{secretServer.Name}, preview.Servers)
			assert.True(t, preview.Instructions)
		})
	}

	t.Run("a command that takes no context is answered as is", func(t *testing.T) {
		preview, err := previewContext(t.Context(), fakeSource{dir: t.TempDir()}, "opencode", "/w", "ws-1", nil, true, true)
		require.NoError(t, err)
		assert.Equal(t, AgentPreview{
			Command: "opencode", Servers: []string{}, SkippedServers: []string{}, Skills: []string{},
			ContextFolders: []PreviewFolder{}, ProtectedCommands: []string{},
		}, preview)
	})
}

// A workspace's context folders reach each CLI in its own way (AGT-028): Claude is granted every
// one and told which it may not edit; Codex reads them without a grant and is granted the ones it
// may write to.
func TestContextFoldersReachEachCLIInItsOwnWay(t *testing.T) {
	folders := []extradirs.Dir{{Path: "/work/docs"}, {Path: "/work/it's notes", Writable: true}}
	tests := []struct {
		name    string
		command string
		extras  ConsoleExtras
		want    string
	}{
		{"claude gets one flag with every folder", "claude --continue", ConsoleExtras{Folders: folders},
			`claude --add-dir '/work/docs' '/work/it'\''s notes' --continue`},
		{"the staged skills are a plugin, ahead of the folders", "claude", ConsoleExtras{Folders: folders, SkillsDir: "/a/skills"},
			`claude --plugin-dir '/a/skills' --add-dir '/work/docs' '/work/it'\''s notes'`},
		{"codex is granted only what it may write to", "codex resume --last", ConsoleExtras{Folders: folders},
			`codex --add-dir '/work/it'\''s notes' resume --last`},
		{"codex with nothing writable gets no flag", "codex", ConsoleExtras{Folders: folders[:1]}, "codex"},
		{"agy gets one flag a folder, the ones to read included", "agy --model x", ConsoleExtras{Folders: folders},
			`agy --add-dir '/work/docs' --add-dir '/work/it'\''s notes' --model x`},
		{"anything else is left alone", "opencode", ConsoleExtras{Folders: folders}, "opencode"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan, err := planContext(tt.command, nil, "", tt.extras)
			require.NoError(t, err)
			assert.Equal(t, tt.want, plan.Command)
		})
	}
}

func TestTheFoldersNoteRidesWithTheInstructions(t *testing.T) {
	grant := FolderGrant{
		Dirs:    []extradirs.Dir{{Path: "/work/docs"}},
		Skipped: []SkippedFolder{{Path: "/work/gone", Reason: "missing"}},
		Note:    "CONTEXT FOLDERS\n- /work/docs",
	}

	t.Run("after the workspace's own instructions", func(t *testing.T) {
		source := fakeSource{dir: t.TempDir(), instructions: "Be brief.", folders: grant}
		command, extras, err := withContext(t.Context(), source, "claude", "/w", "ws-1", "", nil, true)
		require.NoError(t, err)
		assert.Equal(t, grant.Dirs, extras.Folders, "what the console's settings then protect")
		assert.Contains(t, command, "--add-dir '/work/docs'")
		assert.NotContains(t, command, "/work/gone")

		raw, err := os.ReadFile(source.InstructionsPath("") + ".md")
		require.NoError(t, err)
		assert.Equal(t, "Be brief.\n\nCONTEXT FOLDERS\n- /work/docs"+heldNote+"\n", string(raw))
	})

	t.Run("a workspace with folders and no instructions still says so", func(t *testing.T) {
		source := fakeSource{dir: t.TempDir(), folders: grant}
		command, _, err := withContext(t.Context(), source, "claude", "/w", "ws-1", "", nil, true)
		require.NoError(t, err)
		assert.Contains(t, command, "--append-system-prompt-file")

		raw, err := os.ReadFile(source.InstructionsPath("") + ".md")
		require.NoError(t, err)
		assert.Equal(t, "CONTEXT FOLDERS\n- /work/docs"+heldNote+"\n", string(raw))
	})

	t.Run("the preview lists them, granted and left out", func(t *testing.T) {
		source := fakeSource{dir: t.TempDir(), folders: FolderGrant{
			Dirs:    []extradirs.Dir{{Path: "/work/docs"}, {Path: "/work/notes", Writable: true}},
			Skipped: grant.Skipped,
			Note:    grant.Note,
		}}
		preview, err := previewContext(t.Context(), source, "claude", "/w", "ws-1", nil, true, true)
		require.NoError(t, err)
		assert.Equal(t, []PreviewFolder{
			{Path: "/work/docs", Protected: true},
			{Path: "/work/notes", Writable: true},
			{Path: "/work/gone", Skipped: "missing"},
		}, preview.ContextFolders)
		assert.False(t, preview.Instructions, "the workspace wrote none of its own")
		assert.Contains(t, preview.Command, "--append-system-prompt-file", "the note still needs its file")

		unprotected, err := previewContext(t.Context(), source, "claude", "/w", "ws-1", nil, true, false)
		require.NoError(t, err)
		assert.False(t, unprotected.ContextFolders[0].Protected, "held to reading by its instructions alone")
	})

	// AGT-030: the workspace's protected commands ride with the folders — told in the same file,
	// handed to the console's settings, and listed by the preview.
	t.Run("the workspace's protected commands travel with them", func(t *testing.T) {
		source := fakeSource{dir: t.TempDir(), folders: FolderGrant{
			Dirs: []extradirs.Dir{}, Skipped: []SkippedFolder{}, Protected: []string{"terraform apply *"},
		}}

		command, extras, err := withContext(t.Context(), source, "claude", "/w", "ws-1", "", nil, true)
		require.NoError(t, err)
		// AGT-039: recording and sending the work come first, in every workspace.
		held := []string{"git commit *", "git push *", "terraform apply *"}
		assert.Equal(t, held, extras.Protected)
		assert.Contains(t, command, "--append-system-prompt-file", "with no folders and no instructions, there is still this to say")
		raw, err := os.ReadFile(source.InstructionsPath("") + ".md")
		require.NoError(t, err)
		assert.Contains(t, string(raw), "PROTECTED COMMANDS\n")
		assert.Contains(t, string(raw), "- git commit *\n- git push *\n- terraform apply *\n")

		preview, err := previewContext(t.Context(), source, "claude", "/w", "ws-1", nil, true, true)
		require.NoError(t, err)
		assert.Equal(t, held, preview.ProtectedCommands)
		assert.True(t, preview.ProtectedEnforced)

		told, err := previewContext(t.Context(), source, "codex", "/w", "ws-1", nil, true, false)
		require.NoError(t, err)
		assert.Equal(t, held, told.ProtectedCommands)
		assert.False(t, told.ProtectedEnforced, "Codex is only told")
	})

	// AGT-039: a workspace that protects nothing still holds its consoles to asking before a
	// commit or a push, and says so to whichever engine it is.
	t.Run("a workspace that lists none still keeps recording and sending to the person", func(t *testing.T) {
		source := fakeSource{dir: t.TempDir()}
		command, extras, err := withContext(t.Context(), source, "claude", "/w", "ws-1", "", nil, true)
		require.NoError(t, err)
		assert.Equal(t, []string{"git commit *", "git push *"}, extras.Protected)
		assert.Contains(t, command, "--append-system-prompt-file")
		raw, err := os.ReadFile(source.InstructionsPath("") + ".md")
		require.NoError(t, err)
		assert.Equal(t, strings.TrimSpace(heldNote)+"\n", string(raw))

		preview, err := previewContext(t.Context(), source, "claude", "/w", "ws-1", nil, true, true)
		require.NoError(t, err)
		assert.Equal(t, []string{"git commit *", "git push *"}, preview.ProtectedCommands)
		assert.True(t, preview.ProtectedEnforced)
		assert.False(t, preview.Instructions, "the workspace wrote none of its own")
	})
}

func TestInstructionsAndSkillsReachEachCLIInItsOwnWay(t *testing.T) {
	extras := ConsoleExtras{
		InstructionsFile:      "/a/instr.md",
		CodexInstructionsFile: "/a/it's.toml",
		SkillsDir:             "/a/skills",
	}
	tests := []struct {
		name    string
		command string
		want    string
	}{
		{"claude takes both as flags", "claude --continue",
			"claude --append-system-prompt-file '/a/instr.md' --plugin-dir '/a/skills' --continue"},
		{"codex substitutes the TOML file into one -c override", "codex resume --last",
			`codex -c "developer_instructions=$(cat '/a/it'\''s.toml')" resume --last`},
		{"anything else is left alone", "opencode", "opencode"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan, err := planContext(tt.command, nil, "/cfg/mcp.json", extras)
			require.NoError(t, err)
			assert.Equal(t, tt.want, plan.Command)
			assert.Nil(t, plan.File, "no servers, no MCP file")
		})
	}
}

// AGT-018, AGT-019: Antigravity has no flag for a server or for instructions. What the workspace
// says — its instructions, the agent's role, the folders' and the protected commands' notes — is
// kept for its first message, and the preview does not promise what it is not handed.
func TestAntigravityIsHandedItsContextItsOwnWay(t *testing.T) {
	source := fakeSource{
		dir: t.TempDir(), instructions: "Be brief.", agents: map[string]string{"a-1": "Plan first."},
		folders: FolderGrant{Dirs: []extradirs.Dir{{Path: "/work/docs"}}, Note: "CONTEXT FOLDERS\n/work/docs"},
	}

	command, extras, err := withContext(t.Context(), source, "agy", "/w", "ws-1", "a-1", nil, true)

	require.NoError(t, err)
	assert.Equal(t, "agy --add-dir '/work/docs'", command, "no server and no instructions on the line")
	assert.Empty(t, extras.InstructionsFile)
	assert.Empty(t, extras.CodexInstructionsFile)
	for _, said := range []string{"Be brief.", AgentRoleHeading + "\nPlan first.", "CONTEXT FOLDERS", "PROTECTED COMMANDS", "git commit *"} {
		assert.Contains(t, extras.Opening, said)
	}
	entries, err := os.ReadDir(source.dir)
	require.NoError(t, err)
	assert.Empty(t, entries, "nothing is written for it before the session has a folder")

	t.Run("the preview says what it gets and what it does not", func(t *testing.T) {
		preview, err := previewContext(t.Context(), source, "agy", "/w", "ws-1", nil, true, true)

		require.NoError(t, err)
		assert.Equal(t, "agy --add-dir '/work/docs'", preview.Command)
		assert.Empty(t, preview.Servers)
		assert.Equal(t, []string{secretServer.Name}, preview.SkippedServers)
		assert.True(t, preview.Instructions)
		assert.False(t, preview.InstructionsSkipped)
		assert.True(t, preview.ProtectedEnforced)
		assert.True(t, preview.ContextFolders[0].Protected)
	})

	// A message costs a turn of the person's plan.
	t.Run("with nothing of the workspace's to say, the protected commands wait for a task", func(t *testing.T) {
		assert.False(t, extras.OpeningWaitsForTask)
		assert.Equal(t, extras.Opening, extras.openingFor(""), "instructions are worth a message of their own")

		_, bare, err := withContext(t.Context(), fakeSource{dir: t.TempDir()}, "agy", "/w", "ws-1", "", nil, true)
		require.NoError(t, err)
		assert.Contains(t, bare.Opening, "PROTECTED COMMANDS")
		assert.True(t, bare.OpeningWaitsForTask)
		assert.Empty(t, bare.openingFor("  "), "its settings hold it to them anyway")
		assert.Equal(t, bare.Opening, bare.openingFor("fix it"), "with a task the turn is spent either way")
	})

	t.Run("a conversation picked up is not told again", func(t *testing.T) {
		preview, err := previewContext(t.Context(), source, "agy --conversation abc12345", "/w", "ws-1", nil, true, true)

		require.NoError(t, err)
		assert.True(t, preview.InstructionsSkipped)
		assert.False(t, preview.Instructions)
	})
}

func TestTheInstructionsNeverReachTheCommandLine(t *testing.T) {
	const secretish = "Never push to main; ask $USER first `now`"
	for _, cli := range []string{"claude", "codex"} {
		t.Run(cli, func(t *testing.T) {
			source := fakeSource{dir: t.TempDir(), instructions: secretish}
			command, _, err := withContext(t.Context(), source, cli, "/w", "ws-1", "", nil, true)
			require.NoError(t, err)
			assert.NotContains(t, command, "Never push")

			if cli == "claude" {
				raw, err := os.ReadFile(source.InstructionsPath("") + ".md")
				require.NoError(t, err)
				assert.Equal(t, secretish+heldNote+"\n", string(raw))
				return
			}
			if !shellSubstitutes(t.Context()) {
				t.Skip("this machine's shell cannot substitute, so Codex is given no instructions")
			}
			raw, err := os.ReadFile(source.InstructionsPath("") + ".toml")
			require.NoError(t, err)
			var decoded string
			require.NoError(t, json.Unmarshal(raw, &decoded), "one TOML basic string, which JSON's is")
			assert.Equal(t, secretish+heldNote, decoded)
		})
	}
}

// The command reaches a real shell, and the substitution must hand Codex the exact text as one
// argument: no expansion of `$`, backticks or globs inside it.
func TestTheShellHandsTheTOMLStringOverIntact(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no POSIX shell guaranteed on PATH")
	}
	dir := t.TempDir()
	const text = "Ojo: $HOME `id` * 'comillas' \"dobles\"\nsegunda línea"
	file := filepath.Join(dir, "it's.toml")
	require.NoError(t, os.WriteFile(file, []byte(tomlString(text)), 0o600))

	plan, err := planContext("codex", nil, "", ConsoleExtras{CodexInstructionsFile: file})
	require.NoError(t, err)
	// printf replaces codex: it prints the argument it was handed.
	script := strings.TrimPrefix(plan.Command, "codex -c ")
	out, err := exec.CommandContext(t.Context(), "sh", "-c", "printf '%s' "+script).Output()
	require.NoError(t, err)
	assert.Equal(t, "developer_instructions="+tomlString(text), string(out))
}

func TestTheConfigurationFileIsReadableByItsOwnerOnly(t *testing.T) {
	source := fakeSource{dir: t.TempDir()}
	path := source.ConfigPath("")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte("{}"), 0o644)) // left wider by something before

	command, _, err := withContext(t.Context(), source, "claude", "/w", "", "", nil, true)
	require.NoError(t, err)
	assert.Contains(t, command, "--mcp-config")

	info, err := os.Stat(path)
	require.NoError(t, err)
	if runtime.GOOS != "windows" { // Windows has no POSIX modes to assert on
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	}
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(raw), "JIRA_TOKEN")
}

// AGT-041: a console in an agent's worktree is told, whatever its CLI, to look whether the branch
// its worktree was made from moved before trusting what it reads.
func TestAConsoleInAWorktreeIsToldToFollowItsBase(t *testing.T) {
	t.Run("with a recorded base, last", func(t *testing.T) {
		source := fakeSource{dir: t.TempDir(), instructions: "Be brief.", base: "main"}
		_, _, err := withContext(t.Context(), source, "claude", "/w", "ws-1", "", nil, true)
		require.NoError(t, err)
		raw, err := os.ReadFile(source.InstructionsPath("") + ".md")
		require.NoError(t, err)
		assert.True(t, strings.HasPrefix(string(raw), "Be brief."))
		assert.True(t, strings.HasSuffix(string(raw), baseNote("main")+"\n"))
		assert.Contains(t, baseNote("main"), "git log --oneline HEAD..main")
		assert.Contains(t, baseNote("main"), "git merge --ff-only main")
	})

	t.Run("without one, nothing", func(t *testing.T) {
		source := fakeSource{dir: t.TempDir(), instructions: "Be brief."}
		_, _, err := withContext(t.Context(), source, "claude", "/w", "ws-1", "", nil, true)
		require.NoError(t, err)
		raw, err := os.ReadFile(source.InstructionsPath("") + ".md")
		require.NoError(t, err)
		assert.NotContains(t, string(raw), "worktree was made from")
		assert.Empty(t, baseNote(""))
	})
}

// AGT-018: Antigravity is handed the map and the workspace's servers as a plugin in its folder —
// those with an environment left out, since their credentials would sit in the repository — and
// its settings let the map's tools through. Nothing about them goes on its command line.
func TestAnAntigravityConsoleIsHandedItsServersAsAPlugin(t *testing.T) {
	calls := []pluginCall{}
	source := fakeSource{dir: t.TempDir(), servers: []MCPServer{codemapServer, plainServer, secretServer}, plugin: &calls}

	for _, workspaceID := range []string{"ws-1", ""} {
		calls = calls[:0]
		command, extras, err := withContext(t.Context(), source, "agy --mode auto", "/w", workspaceID, "", nil, true)
		require.NoError(t, err)
		assert.Equal(t, []pluginCall{{servers: []string{"codemap", "docs"}, write: true}}, calls, "with or without a workspace")
		assert.Equal(t, AgyServerRules("codemap"), extras.Allow)
		assert.NotContains(t, command, "codemap")
		assert.NotContains(t, command, "jira")
	}

	t.Run("a folder that is not CodeFlow's: nothing allowed", func(t *testing.T) {
		blocked := source
		blocked.blocked = AgyPluginDir
		_, extras, err := withContext(t.Context(), blocked, "agy", "/w", "ws-1", "", nil, true)
		require.NoError(t, err)
		assert.Empty(t, extras.Allow)
	})

	t.Run("another CLI is not handed a plugin", func(t *testing.T) {
		calls = calls[:0]
		_, extras, err := withContext(t.Context(), source, "claude", "/w", "ws-1", "", nil, true)
		require.NoError(t, err)
		assert.Empty(t, calls)
		assert.Empty(t, extras.Allow)
	})
}

func TestThePreviewSaysWhatAnAntigravityConsoleIsHanded(t *testing.T) {
	calls := []pluginCall{}
	source := fakeSource{dir: t.TempDir(), servers: []MCPServer{codemapServer, plainServer, secretServer}, plugin: &calls}

	preview, err := previewContext(t.Context(), source, "agy", "/w", "ws-1", nil, true, true)
	require.NoError(t, err)
	assert.Equal(t, []string{"codemap", "docs"}, preview.Servers)
	assert.Equal(t, []string{"jira"}, preview.SkippedServers, "its credentials would sit in the repository")
	assert.Empty(t, preview.ServersBlocked)
	assert.Equal(t, []pluginCall{{servers: []string{"codemap", "docs"}, write: false}}, calls, "asked, not written")

	source.blocked = AgyPluginDir
	preview, err = previewContext(t.Context(), source, "agy", "/w", "ws-1", nil, true, true)
	require.NoError(t, err)
	assert.Equal(t, []string{}, preview.Servers)
	assert.Equal(t, []string{"codemap", "docs", "jira"}, preview.SkippedServers)
	assert.Equal(t, AgyPluginDir, preview.ServersBlocked)
}

// AGT-044: a console's own folders are handed over with the workspace's context or without it.
func TestAConsolesOwnFoldersAreHandedOver(t *testing.T) {
	own := []extradirs.Dir{{Path: "/work/mine"}, {Path: "/work/notes", Writable: true}}
	workspace := FolderGrant{Dirs: []extradirs.Dir{{Path: "/work/docs"}}, Note: "CONTEXT FOLDERS\n- /work/docs"}

	t.Run("after the workspace's, in one flag and one note", func(t *testing.T) {
		source := fakeSource{dir: t.TempDir(), folders: workspace}
		command, extras, err := withContext(t.Context(), source, "claude --continue", "/w", "ws-1", "", own, true)
		require.NoError(t, err)
		assert.Contains(t, command, "--add-dir '/work/docs' '/work/mine' '/work/notes'")
		assert.Equal(t, []extradirs.Dir{{Path: "/work/docs"}, {Path: "/work/mine"}, {Path: "/work/notes", Writable: true}}, extras.Folders,
			"what the console's settings then protect")

		raw, err := os.ReadFile(source.InstructionsPath("") + ".md")
		require.NoError(t, err)
		assert.Contains(t, string(raw), "OWN /work/mine")
	})

	t.Run("without the workspace's context they are all it is handed", func(t *testing.T) {
		source := fakeSource{dir: t.TempDir(), instructions: "Be brief.", skillsDir: "/skills", folders: workspace, agents: map[string]string{"a-1": "Lead."}}
		command, extras, err := withContext(t.Context(), source, "claude", "/w", "ws-1", "a-1", own, false)
		require.NoError(t, err)
		assert.Equal(t, own, extras.Folders)
		assert.Empty(t, extras.Protected, "held to nothing of a workspace's")
		assert.Empty(t, extras.SkillsDir)
		assert.Contains(t, command, "--add-dir '/work/mine' '/work/notes'")
		assert.NotContains(t, command, "--mcp-config")
		assert.NotContains(t, command, "/work/docs")

		raw, err := os.ReadFile(source.InstructionsPath("") + ".md")
		require.NoError(t, err)
		assert.Equal(t, "OWN /work/mine\nOWN /work/notes\n", string(raw), "nothing of the workspace's, nor of its agent")
	})

	t.Run("each CLI takes them its own way", func(t *testing.T) {
		source := fakeSource{dir: t.TempDir()}
		codex, _, err := withContext(t.Context(), source, "codex", "/w", "", "", own, false)
		require.NoError(t, err)
		assert.Contains(t, codex, "--add-dir '/work/notes'")
		assert.NotContains(t, codex, "/work/mine", "Codex reads outside its folder without being told")

		agy, _, err := withContext(t.Context(), source, "agy", "/w", "", "", own, false)
		require.NoError(t, err)
		assert.Contains(t, agy, "--add-dir '/work/mine'")
		assert.Contains(t, agy, "--add-dir '/work/notes'")
	})

	t.Run("the preview shows them, and types the same line", func(t *testing.T) {
		source := fakeSource{dir: t.TempDir(), folders: workspace}
		preview, err := previewContext(t.Context(), source, "claude", "/w", "ws-1", own, false, true)
		require.NoError(t, err)
		assert.Equal(t, []PreviewFolder{
			{Path: "/work/mine", Protected: true}, {Path: "/work/notes", Writable: true},
		}, preview.ContextFolders)
		assert.Empty(t, preview.Servers)
		assert.Empty(t, preview.ProtectedCommands)

		launched, _, err := withContext(t.Context(), source, "claude", "/w", "ws-1", "", own, false)
		require.NoError(t, err)
		assert.Equal(t, launched, preview.Command)
	})

	t.Run("none, and nothing changes", func(t *testing.T) {
		command, extras, err := withContext(t.Context(), fakeSource{dir: t.TempDir()}, "claude", "/w", "", "", nil, false)
		require.NoError(t, err)
		assert.Equal(t, "claude", command)
		assert.Empty(t, extras.Folders)
	})
}
