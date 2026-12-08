package ai_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/ai"
)

// What reaches the model when local changes are reviewed (AI-024, STORY-005).

func analyzeRun(t *testing.T, request ai.AnalyzeRequest) (prompt, payload string) {
	t.Helper()
	operations, received := ollamaOperations(t, "## el análisis")

	_, err := operations.AnalyzeChanges(t.Context(), "run-1", request)
	require.NoError(t, err)

	var decoded struct {
		Messages []struct {
			Content string `json:"content"`
		} `json:"messages"`
	}
	require.NoError(t, json.Unmarshal([]byte(*received), &decoded))
	require.NotEmpty(t, decoded.Messages)

	sent := decoded.Messages[len(decoded.Messages)-1].Content
	prompt, payload, found := strings.Cut(sent, "----- INPUT -----")
	require.True(t, found, "the engine separates the instructions from the data")
	return prompt, payload
}

func TestAnAnalysisOfNothingIsRefusedBeforeTheModelIsInvoked(t *testing.T) {
	operations := ai.NewOperations(ai.NewRouter(nil), ai.NewRunRegistry(nil, 0), nil, nil)

	_, analyzeErr := operations.AnalyzeChanges(t.Context(), "run-1", ai.AnalyzeRequest{Diff: "   "})
	assert.ErrorIs(t, analyzeErr, ai.ErrNothingToAnalyze)
	// VERBATIM: the sentinel goes in front of exactly this sentence at the command boundary.
	assert.Equal(t, "No hay cambios sin commitear para analizar", analyzeErr.Error())
}

func TestScopeLineNamesWhichDiffTheModelIsLookingAt(t *testing.T) {
	working := ai.ScopeLine(ai.ScopeWorking, "main")
	branch := ai.ScopeLine(ai.ScopeBranch, "develop")

	assert.True(t, strings.HasPrefix(working, "SCOPE: "))
	assert.True(t, strings.HasPrefix(branch, "SCOPE: "))

	assert.Contains(t, working, "sin commitear")
	assert.Contains(t, working, "NO están en este diff",
		"the model must not assume the earlier commits are there")

	assert.Contains(t, branch, "contribución completa")
	assert.Contains(t, branch, "`develop`", "the base branch is named, since the user chose it")
	assert.Contains(t, branch, "commits ya hechos")

	// An unrecognised scope reads as the working tree, which is the narrower claim: telling the
	// model it has the whole branch when it does not is the mistake that produces wrong verdicts.
	assert.Equal(t, working, ai.ScopeLine("", "main"))
	assert.Equal(t, working, ai.ScopeLine("nonsense", "main"))
}

// `AI-024`'s own payload, with the scope line (STORY-005) added to it.
func TestTheAnalysisPayloadCarriesTheContextTheScopeAndTheDiff(t *testing.T) {
	_, payload := analyzeRun(t, ai.AnalyzeRequest{
		Contexts: []ai.ReviewContext{
			{Name: "Convenciones", Content: "los errores se envuelven"},
			{Name: "Vacío", Content: "   "},
		},
		Diff:    "--- app.go (modified)\n@@ -1 +1 @@\n-uno\n+dos\n",
		Scope:   ai.ScopeBranch,
		BaseRef: "develop",
	})

	assert.Contains(t, payload, "PROJECT CONTEXT:\n- Convenciones: los errores se envuelven")
	assert.NotContains(t, payload, "- Vacío:", "a blank context is not a line")
	assert.Contains(t, payload, "SCOPE: la contribución completa de la rama sobre `develop`")
	assert.Contains(t, payload, "DIFF:\n--- app.go (modified)")

	assert.Less(t, strings.Index(payload, "SCOPE:"), strings.Index(payload, "DIFF:"))
}

// The scope is in the **payload** and not in the methodology, and this is what says so: the built-in
// analyse template is a user-editable setting whose own text says "UNCOMMITTED changes".
func TestTheScopeIsNotInTheEditableTemplate(t *testing.T) {
	prompt, payload := analyzeRun(t, ai.AnalyzeRequest{
		Diff: "diff", Scope: ai.ScopeBranch, BaseRef: "main",
	})

	assert.NotContains(t, prompt, "SCOPE:")
	assert.Contains(t, payload, "SCOPE:")
}

func TestAnAnalysisWithNoContextsCarriesNoContextBlock(t *testing.T) {
	_, payload := analyzeRun(t, ai.AnalyzeRequest{Diff: "diff", Scope: ai.ScopeWorking})

	assert.NotContains(t, payload, "PROJECT CONTEXT")
}

// STORY-004: an attached story is a section of its own, after the standing context and before the
// scope and the diff; with none, the payload is what it always was.
func TestAnAttachedStoryReachesTheAnalysisBeforeTheChange(t *testing.T) {
	request := ai.AnalyzeRequest{
		Contexts: []ai.ReviewContext{{Name: "Convenciones", Content: "los errores se envuelven"}},
		Diff:     "--- app.go (modified)\n@@ -1 +1 @@\n-uno\n+dos\n",
		Scope:    ai.ScopeWorking,
	}
	_, without := analyzeRun(t, request)

	request.Briefing = []ai.BriefingSection{ai.StorySection("https://example.com/hu/42", "Como usuario quiero exportar la factura.")}
	_, with := analyzeRun(t, request)

	assert.NotContains(t, without, "USER STORY:")
	assert.Contains(t, with, "USER STORY:\n(The story this change was written for, read from https://example.com/hu/42.")
	assert.Contains(t, with, "Como usuario quiero exportar la factura.")
	assert.Less(t, strings.Index(with, "PROJECT CONTEXT:"), strings.Index(with, "USER STORY:"))
	assert.Less(t, strings.Index(with, "USER STORY:"), strings.Index(with, "SCOPE:"))

	// Take the section out and the rest is byte for byte what a review with no story sends.
	before, _, found := strings.Cut(with, "USER STORY:")
	require.True(t, found)
	_, after, found := strings.Cut(with, "SCOPE:")
	require.True(t, found)
	assert.Equal(t, without, before+"SCOPE:"+after)
}
