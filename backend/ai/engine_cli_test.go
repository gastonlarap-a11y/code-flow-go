package ai_test

import (
	"os"
	"strings"
	"testing"

	"github.com/gastonlarap-a11y/code-flow/backend/ai"
	"github.com/gastonlarap-a11y/code-flow/backend/shared/extradirs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func argsOf(builder ai.CommandBuilder, inv ai.Invocation) string {
	return strings.Join(builder.BuildCommand(inv), " ")
}

// ---- Codex ----------------------------------------------------------------------------------

// The positional argument is a fixed pointer and the real brief travels on stdin, so a multi-line
// prompt template never touches argv.
func TestCodexSendsItsBriefOnStdin(t *testing.T) {
	inv := ai.Invocation{
		SystemPrompt: "you are a reviewer",
		Prompt:       "line one\nline two",
		StdinContent: "the diff",
	}

	args := argsOf(ai.CodexCommands{}, inv)
	payload := ai.CodexCommands{}.StdinPayload(inv)

	assert.NotContains(t, args, "line two", "nothing multi-line reaches argv")
	assert.Contains(t, args, "exec")
	assert.Contains(t, payload, "you are a reviewer")
	assert.Contains(t, payload, "line one\nline two")
	assert.Contains(t, payload, "----- INPUT -----")
	assert.Contains(t, payload, "the diff")
}

func TestCodexSandboxFollowsWriteAccess(t *testing.T) {
	assert.Contains(t, argsOf(ai.CodexCommands{}, ai.Invocation{}), "--sandbox read-only")
	assert.Contains(t, argsOf(ai.CodexCommands{}, ai.Invocation{AutoApproveEdits: true}),
		"--sandbox workspace-write")
}

// The config-key form, not the flag: `codex exec` errors on --ask-for-approval as of 0.145 while
// the config key works on every version.
func TestCodexSetsApprovalThroughTheConfigKey(t *testing.T) {
	args := argsOf(ai.CodexCommands{}, ai.Invocation{})

	assert.Contains(t, args, `-c approval_policy="never"`)
	assert.NotContains(t, args, "--ask-for-approval")
	// Always: a link-only review runs in an app-owned workspace with no .git directory.
	assert.Contains(t, args, "--skip-git-repo-check")
}

// `resume <id>` is a subcommand of exec and has to come before the prompt argument.
func TestCodexResumeComesBeforeThePrompt(t *testing.T) {
	args := ai.CodexCommands{}.BuildCommand(ai.Invocation{SessionID: "roll-1"})

	require.GreaterOrEqual(t, len(args), 4)
	assert.Equal(t, []string{"exec", "resume", "roll-1"}, args[:3])
}

// Context folders (AGT-028): Codex reads outside its working directory without a grant, so only
// what it may write to is named, only for a run that writes, and before `resume`.
func TestCodexIsGrantedOnlyTheFoldersItMayWriteTo(t *testing.T) {
	dirs := []extradirs.Dir{{Path: "/work/docs"}, {Path: "/work/notes", Writable: true}}

	writing := ai.CodexCommands{}.BuildCommand(ai.Invocation{AutoApproveEdits: true, SessionID: "roll-1", ExtraDirs: dirs})
	assert.Equal(t, []string{"exec", "--add-dir", "/work/notes", "resume", "roll-1"}, writing[:5])
	assert.NotContains(t, writing, "/work/docs")

	reading := argsOf(ai.CodexCommands{}, ai.Invocation{ExtraDirs: dirs})
	assert.NotContains(t, reading, "--add-dir", "a run that only reads is granted nothing to write to")
}

// Scraped leniently from prose the CLI prints for a person, not from a committed format.
func TestCodexReadsItsSessionFromThePreamble(t *testing.T) {
	stderr := "codex 0.150\nsession id: 3f8a2b61-0000-4444-8888-aaaabbbbcccc\nworking…\n"

	result, err := ai.CodexInterpreter{Binary: "codex"}.Interpret("the answer\n", stderr, 0)

	require.NoError(t, err)
	assert.Equal(t, "the answer", result.Text)
	assert.Equal(t, "3f8a2b61-0000-4444-8888-aaaabbbbcccc", result.SessionID)
}

// A preamble that changed shape costs continuity — a fresh session next turn — rather than
// resuming an unrelated rollout, which is the better of the two failures.
func TestCodexWithNoSessionLineReportsNone(t *testing.T) {
	result, err := ai.CodexInterpreter{Binary: "codex"}.Interpret("answer\n", "a new banner shape\n", 0)

	require.NoError(t, err)
	assert.Empty(t, result.SessionID)
}

// ---- agy ------------------------------------------------------------------------------------

func TestAgyCarriesASmallBriefInline(t *testing.T) {
	inv := ai.Invocation{SystemPrompt: "system", Prompt: "ask", StdinContent: "data"}

	commands, cleanup, err := ai.PrepareBrief(inv)
	defer cleanup()
	require.NoError(t, err)

	args := argsOf(commands, inv)
	assert.Contains(t, args, "system")
	assert.Contains(t, args, "ask")
	assert.Contains(t, args, "data")
	assert.NotContains(t, args, "--add-dir")
	assert.NotContains(t, args, "--dangerously-skip-permissions",
		"an inline brief needs no file to read")
}

// A review diff alone can reach 120 000 characters, past the ~32k Windows argv limit.
func TestAgyWritesALargeBriefToAFile(t *testing.T) {
	inv := ai.Invocation{Prompt: "ask", StdinContent: strings.Repeat("x", 20_000)}

	commands, cleanup, err := ai.PrepareBrief(inv)
	defer cleanup()
	require.NoError(t, err)

	args := argsOf(commands, inv)
	assert.Contains(t, args, "--add-dir")
	// Reading it headlessly needs the flag: there is no way to answer an approval prompt.
	assert.Contains(t, args, "--dangerously-skip-permissions")
	assert.NotContains(t, args, strings.Repeat("x", 100), "the data is in the file, not in argv")

	assert.True(t, ai.IsScratchPath(commands.BriefPath), "the sweep has to recognise it")
	content, err := os.ReadFile(commands.BriefPath)
	require.NoError(t, err)
	assert.Contains(t, string(content), "ask")
}

// Deleted on every exit path, which is what closed BUG-AI-a.
func TestAgyCleansUpItsBriefDirectory(t *testing.T) {
	commands, cleanup, err := ai.PrepareBrief(ai.Invocation{StdinContent: strings.Repeat("x", 20_000)})
	require.NoError(t, err)
	require.FileExists(t, commands.BriefPath)

	cleanup()

	assert.NoFileExists(t, commands.BriefPath)
}

// The CLI does not read stdin, and saying so is a declaration AI-054 reads — not an omission.
func TestAgyAndOpenCodeDeclareTheyReadNoStdin(t *testing.T) {
	inv := ai.Invocation{StdinContent: "would be ignored"}

	assert.Empty(t, ai.AgyCommands{}.StdinPayload(inv))
	assert.Empty(t, ai.OpenCodeCommands{}.StdinPayload(inv))
}

// agySuccess is stdout of `agy -p … --output-format json` as agy 1.5.25 printed it for a resumed
// conversation: the cached part of the prompt is inside input_tokens.
const agySuccess = `{"conversation_id":"d40186af-83ad-4683-bf2d-5f966fa24df7","status":"SUCCESS","response":"FIRST\n","duration_seconds":7.887076,"num_turns":2,"usage":{"input_tokens":19351,"output_tokens":42,"thinking_tokens":38,"cache_read_tokens":15023,"total_tokens":19393}}` + "\n"

// A run names its own conversation and the next turn resumes that one. `--continue` resumes agy's
// most recent conversation of any folder, which is how two chats read each other's context
// (DIVERGENCE-AI-b).
func TestAgyResumesTheConversationItWasGiven(t *testing.T) {
	result, err := ai.AgyInterpreter{Binary: "agy"}.Interpret(agySuccess, "banner\n", 0)

	require.NoError(t, err)
	assert.Equal(t, "FIRST", result.Text, "the reply, not the object around it")
	assert.Equal(t, "d40186af-83ad-4683-bf2d-5f966fa24df7", result.SessionID)

	args := argsOf(ai.AgyCommands{}, ai.Invocation{Prompt: "ask", SessionID: result.SessionID})
	assert.Contains(t, args, "--conversation d40186af-83ad-4683-bf2d-5f966fa24df7")
	assert.NotContains(t, args, "--continue")
	assert.Contains(t, args, "--output-format json")

	first := argsOf(ai.AgyCommands{}, ai.Invocation{Prompt: "ask"})
	assert.NotContains(t, first, "--conversation")
	assert.NotContains(t, first, "--continue")
}

// What a chat stored by a build before 3.43 carries, and what an agy without the JSON format gets.
func TestAgyKeepsTheSentinelForWhatHasNoID(t *testing.T) {
	assert.Contains(t, argsOf(ai.AgyCommands{}, ai.Invocation{SessionID: "agy-last"}), "--continue")

	result, err := ai.AgyInterpreter{Binary: "agy"}.Interpret("answer\n", "banner\n", 0)
	require.NoError(t, err)
	assert.Equal(t, "answer", result.Text, "plain text is still the reply")
	assert.Equal(t, "agy-last", result.SessionID)
	assert.Nil(t, result.Usage, "nothing was counted, which is not the same as nothing spent")
}

func TestAgyReportsWhatTheRunSpent(t *testing.T) {
	result, err := ai.AgyInterpreter{Binary: "agy"}.Interpret(agySuccess, "", 0)

	require.NoError(t, err)
	require.NotNil(t, result.Usage)
	assert.Equal(t, int64(19393-15023), result.Usage.BilledTokens)
	assert.Equal(t, int64(15023), result.Usage.CachedTokens)
	assert.Zero(t, result.Usage.CostUSD, "agy names no price")
}

func TestAgyFailuresSayWhatAgySaid(t *testing.T) {
	object := `{"conversation_id":"","status":"ERROR","response":"","error":"invalid model selection (--model \"\" --effort \"max\"): gemini-4-hydrogen has no \"max\" effort (available: low, medium, high, xhigh)","usage":{"total_tokens":0}}`
	tests := []struct {
		name           string
		stdout, stderr string
		exit           int
		want, wantNot  string
	}{
		{"stderr is the sentence when there is one", object, "error: invalid model selection: no max\n", 1, "error: invalid model selection: no max", "conversation_id"},
		{"the object's error when stderr is silent", object, "", 1, `gemini-4-hydrogen has no "max" effort`, "conversation_id"},
		{"an error inside a run that exited 0", object, "", 0, `gemini-4-hydrogen has no "max" effort`, "conversation_id"},
		{"an empty reply with nothing said", `{"conversation_id":"abc","status":"SUCCESS","response":" "}`, "", 0, "agy produced no output", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ai.AgyInterpreter{Binary: "agy"}.Interpret(tt.stdout, tt.stderr, tt.exit)

			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
			if tt.wantNot != "" {
				assert.NotContains(t, err.Error(), tt.wantNot)
			}
		})
	}
}

// agy's models name their effort and it refuses a second one; a model that came from a listing
// line kept whole is refused too.
func TestAgyIsHandedAModelAndAnEffortItTakes(t *testing.T) {
	tests := []struct {
		name          string
		model, effort string
		want, wantNot string
	}{
		{"a family and an effort", "gemini-4-hydrogen", "low", "--model gemini-4-hydrogen --effort low", ""},
		{"an effort alone", "", "high", "--effort high", "--model"},
		{"an id that names its level keeps it", "gemini-4-hydrogen-low", "high", "--model gemini-4-hydrogen-low", "--effort"},
		{"so does a label", "Gemini 4 Neon (XHigh)", "low", "--model Gemini 4 Neon (XHigh)", "--effort"},
		{"a listing line is cut to its id", "gemini-4-neon-high\tGemini 4 Neon (High)", "", "--model gemini-4-neon-high --output-format", "Neon (High)"},
		{"neither", "", "", "--output-format json", "--model"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := argsOf(ai.AgyCommands{}, ai.Invocation{Prompt: "ask", Model: tt.model, Effort: tt.effort})

			assert.Contains(t, args, tt.want)
			if tt.wantNot != "" {
				assert.NotContains(t, args, tt.wantNot)
			}
		})
	}
}

// A CLI that exits 0 without a reply has failed (AI-037, AI-033). agy does it when the model reaches
// for a tool headless mode denies; it was read as an empty review.
func TestASilentSuccessIsAnError(t *testing.T) {
	denied := "jetski: no output produced — a tool required the \"command\" permission that headless mode cannot prompt for, so it was auto-denied.\n"
	tests := []struct {
		name        string
		interpreter ai.Interpreter
		stderr      string
		want        string
	}{
		{"agy says why on stderr", ai.AgyInterpreter{Binary: "agy"}, denied, "jetski: no output produced"},
		{"agy says nothing", ai.AgyInterpreter{Binary: "agy"}, "  \n", "agy produced no output"},
		{"codex says why on stderr", ai.CodexInterpreter{Binary: "codex"}, "stream disconnected\n", "stream disconnected"},
		{"codex says nothing", ai.CodexInterpreter{Binary: "codex"}, "", "codex produced no output"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tt.interpreter.Interpret(" \n", tt.stderr, 0)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}

// ---- opencode -------------------------------------------------------------------------------

// The pointer must precede --file, which is variadic and would otherwise swallow it as another
// attachment.
func TestOpenCodePutsItsPointerBeforeTheFile(t *testing.T) {
	commands, cleanup, err := ai.PreparePayload(ai.Invocation{Prompt: "ask", StdinContent: "data"})
	defer cleanup()
	require.NoError(t, err)

	args := commands.BuildCommand(ai.Invocation{})

	require.GreaterOrEqual(t, len(args), 2)
	assert.Equal(t, "run", args[0])
	assert.NotEqual(t, "--file", args[1], "the positional pointer comes first")

	pointerAt, fileAt := -1, -1
	for i, arg := range args {
		if arg == "--file" {
			fileAt = i
		}
		if strings.HasPrefix(arg, "Read the attached file") {
			pointerAt = i
		}
	}
	require.Positive(t, fileAt)
	require.GreaterOrEqual(t, pointerAt, 0)
	assert.Less(t, pointerAt, fileAt)
}

// Always set, not optional: it is the only way to recover the real session id.
func TestOpenCodeAlwaysAsksForJSON(t *testing.T) {
	assert.Contains(t, argsOf(ai.OpenCodeCommands{}, ai.Invocation{}), "--format json")
}

func TestOpenCodeReadsItsEventStream(t *testing.T) {
	stream := strings.Join([]string{
		`{"type":"start","sessionID":"ses_abc"}`,
		`{"type":"text","sessionID":"ses_abc","part":{"text":"first"}}`,
		`{"type":"text","sessionID":"ses_abc","part":{"text":"second"}}`,
	}, "\n")

	result, err := ai.OpenCodeInterpreter{Binary: "opencode"}.Interpret(stream, "", 0)

	require.NoError(t, err)
	assert.Equal(t, "first\nsecond", result.Text, "text parts joined in order")
	assert.Equal(t, "ses_abc", result.SessionID)
}

// A read-only turn runs under OpenCode's planning agent; nothing else asks for it.
func TestOpenCodeRunsAReadOnlyTurnAsThePlanAgent(t *testing.T) {
	assert.Contains(t, argsOf(ai.OpenCodeCommands{}, ai.Invocation{PlanMode: true}), "--agent plan")
	assert.NotContains(t, argsOf(ai.OpenCodeCommands{}, ai.Invocation{}), "--agent")
}

// Every step reports its own tokens and cost; the run's are their sum, cache reads apart.
func TestOpenCodeAddsUpWhatEveryStepSpent(t *testing.T) {
	stream := strings.Join([]string{
		`{"type":"step_finish","sessionID":"ses_1","part":{"reason":"tool-calls","cost":0.01,"tokens":{"input":100,"output":20,"reasoning":5,"cache":{"read":1000,"write":10}}}}`,
		`{"type":"text","sessionID":"ses_1","part":{"text":"done"}}`,
		`{"type":"step_finish","sessionID":"ses_1","part":{"reason":"stop","cost":0.02,"tokens":{"input":50,"output":10,"reasoning":0,"cache":{"read":2000,"write":0}}}}`,
	}, "\n")

	result, err := ai.OpenCodeInterpreter{Binary: "opencode"}.Interpret(stream, "", 0)

	require.NoError(t, err)
	require.NotNil(t, result.Usage)
	assert.Equal(t, int64(100+20+5+10+50+10), result.Usage.BilledTokens)
	assert.Equal(t, int64(3000), result.Usage.CachedTokens)
	assert.InDelta(t, 0.03, result.Usage.CostUSD, 1e-9)
}

// A run whose steps reported nothing is unmeasured, never free.
func TestOpenCodeWithoutStepsReportsNoUsage(t *testing.T) {
	result, err := ai.OpenCodeInterpreter{Binary: "opencode"}.
		Interpret(`{"type":"text","sessionID":"ses_1","part":{"text":"done"}}`, "", 0)

	require.NoError(t, err)
	assert.Nil(t, result.Usage)
}

// A failed run still cost what it cost. Its session is not handed back, as before: a stale one
// would be re-sent on the next turn.
func TestAFailedOpenCodeRunKeepsWhatItSpent(t *testing.T) {
	stream := strings.Join([]string{
		`{"type":"step_finish","sessionID":"ses_2","part":{"cost":0.5,"tokens":{"input":10,"output":1,"cache":{"read":0,"write":0}}}}`,
		`{"type":"error","sessionID":"ses_2","error":{"name":"Boom","data":{"message":"went wrong"}}}`,
	}, "\n")

	result, err := ai.OpenCodeInterpreter{Binary: "opencode"}.Interpret(stream, "", 1)

	require.Error(t, err)
	assert.Empty(t, result.SessionID)
	require.NotNil(t, result.Usage)
	assert.InDelta(t, 0.5, result.Usage.CostUSD, 1e-9)
}

// opencode can emit an error event on an otherwise zero-exit run — an expired provider token does
// exactly that — so the status alone would report success and hand back an empty reply.
func TestAnErrorEventBeatsACleanExitStatus(t *testing.T) {
	stream := `{"type":"error","sessionID":"ses_1","error":{"name":"AuthError","data":{"message":"token expired"}}}`

	_, err := ai.OpenCodeInterpreter{Binary: "opencode"}.Interpret(stream, "", 0)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "AuthError: token expired")
}

// The app re-sends the dead id on every turn, so the raw CLI message leaves the user with a
// conversation that looks permanently broken and no hint why.
func TestAStaleSessionGetsAnActionableMessage(t *testing.T) {
	_, err := ai.OpenCodeInterpreter{Binary: "opencode"}.
		Interpret(`{"type":"error","error":{"name":"Error","data":{"message":"Session not found"}}}`, "", 1)

	require.Error(t, err)
	assert.Equal(t, "Esta conversación ya no existe en opencode. Empieza una nueva.", err.Error())
}

// A build that ignored the format flag still works, just without a session id.
func TestOpenCodeFallsBackToPlainStdout(t *testing.T) {
	result, err := ai.OpenCodeInterpreter{Binary: "opencode"}.Interpret("just text\n", "", 0)

	require.NoError(t, err)
	assert.Equal(t, "just text", result.Text)
	assert.Empty(t, result.SessionID)
}

// Even a failed run reports which session it failed in, which is what lets the next turn avoid
// reusing it.
func TestAFailedRunStillReportsItsSession(t *testing.T) {
	stream := `{"type":"error","sessionID":"ses_9","error":{"name":"Boom","data":{"message":"went wrong"}}}`

	_, err := ai.OpenCodeInterpreter{Binary: "opencode"}.Interpret(stream, "", 1)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "Boom: went wrong")
}
