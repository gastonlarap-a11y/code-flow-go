package ai_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/ai"
	"github.com/gastonlarap-a11y/code-flow/backend/findings"
	"github.com/gastonlarap-a11y/code-flow/backend/review"
)

// REVIEW-042: after the review, its serious findings are put to a reviewer told to refute them.

const twoSeriousFindings = `{"reviewed":"1 archivo: src/app.ts.","findings":[` +
	`{"severity":"Crítico","type":"Bug","category":"null-dereference","title":"user puede ser null",` +
	`"file":"src/app.ts","line_start":2,"line_end":2,"why":"src/app.ts:2 lee user.id sin comprobarlo.","suggestion":"Comprobarlo.",` +
	`"example":null,"evidence":"const id = user.id;","confidence":90},` +
	`{"severity":"Crítico","type":"Vulnerabilidad","category":"sql-injection","title":"El id se concatena en la consulta",` +
	`"file":"src/app.ts","line_start":3,"line_end":3,"why":"src/app.ts:3 concatena id.","suggestion":"Parametrizar.",` +
	`"example":null,"evidence":"db.query(\"SELECT * FROM users WHERE id = \" + id);","confidence":85},` +
	`{"severity":"Menor","type":"Code Smell","category":"leftover-debug","title":"Queda un console.log",` +
	`"file":"src/app.ts","line_start":4,"line_end":4,"why":"src/app.ts:4.","suggestion":"Quitarlo.",` +
	`"example":null,"evidence":"console.log(id);","confidence":90}],"good":[],"notes":[]}`

func verifiableRequest(level string) ai.ReviewRequest {
	return ai.ReviewRequest{
		Title: "t", Diff: "diff", Level: level, Explorable: true,
		Sources: findings.Sources{"src/app.ts": {
			Lines: []findings.SourceLine{
				{Number: 1, Text: "if (!user) return;"},
				{Number: 2, Text: "const id = user.id;"},
				{Number: 3, Text: `db.query("SELECT * FROM users WHERE id = " + id);`},
				{Number: 4, Text: "console.log(id);"},
			},
			Changed: []findings.LineRange{{Start: 1, End: 4}},
			Removed: []string{},
		}},
	}
}

func categoriesOf(markdown string) []string {
	parsed := review.ParseFindings(markdown)
	categories := make([]string, 0, len(parsed))
	for _, finding := range parsed {
		categories = append(categories, finding.Categoria)
	}
	return categories
}

func TestARefutedFindingIsNotShownAndTheReaderIsToldWhy(t *testing.T) {
	verdicts := `{"verdicts":[` +
		`{"id":"V-1","verdict":"refuted","reason":"src/app.ts:1 ya retorna cuando user es nulo."},` +
		`{"id":"V-2","verdict":"confirmed","reason":"La consulta concatena el parámetro."}]}`
	operations, engine := scriptedOperations(t, nil, twoSeriousFindings, verdicts)

	result, err := operations.Review(t.Context(), "run-1", verifiableRequest("completo"))
	require.NoError(t, err)

	require.Equal(t, 2, engine.calls(), "the review, then one verification — no more")
	assert.Equal(t, []string{"sql-injection", "leftover-debug"}, categoriesOf(result.Text))
	assert.Contains(t, result.Text, "1 hallazgo(s) se descartaron porque una segunda verificación los refutó: "+
		"`null-dereference` en src/app.ts:2 — src/app.ts:1 ya retorna cuando user es nulo.")
	assert.Contains(t, result.Text, "1 hallazgo(s) grave(s) pasaron una segunda verificación contra el código.")
	assert.Contains(t, result.Text, "🚦 Quality Gate: FAILED", "the gate describes what is shown: one Crítico stands")

	brief := engine.sent(t, 1)
	assert.Contains(t, brief, "try to REFUTE each one")
	assert.Contains(t, brief, "Open another file only when", "a run with a checkout may read")
	assert.NotContains(t, brief, "{{READING}}")
	assert.Contains(t, brief, "FINDINGS TO VERIFY: 2", "the Menor is not worth a second look")
	assert.Contains(t, brief, "> 2: const id = user.id;")
	assert.Contains(t, brief, `"enum": ["confirmed", "refuted"]`, "and the schema its answer is held to")
	assert.NotContains(t, brief, "PR TITLE", "the verifier reads the claims and the code, not the review's payload")
}

func TestRefutingEverySeriousFindingOpensTheGate(t *testing.T) {
	verdicts := `{"verdicts":[` +
		`{"id":"V-1","verdict":"refuted","reason":"src/app.ts:1 ya retorna."},` +
		`{"id":"V-2","verdict":"refuted","reason":"id es numérico: src/app.ts:2."}]}`
	operations, _ := scriptedOperations(t, nil, twoSeriousFindings, verdicts)

	result, err := operations.Review(t.Context(), "run-1", verifiableRequest("completo"))
	require.NoError(t, err)

	assert.Equal(t, []string{"leftover-debug"}, categoriesOf(result.Text))
	assert.Contains(t, result.Text, "🚦 Quality Gate: PASSED")
	assert.NotContains(t, result.Text, "pasaron una segunda verificación")
}

func TestAVerifierThatAnswersNonsenseChangesNothing(t *testing.T) {
	for name, answer := range map[string]string{
		"prose":             "No pude revisar los hallazgos.",
		"the wrong object":  `{"reviewed":"r","findings":[],"good":[],"notes":[]}`,
		"unknown ids":       `{"verdicts":[{"id":"F-001","verdict":"refuted","reason":"r"}]}`,
		"refuted, no cause": `{"verdicts":[{"id":"V-1","verdict":"refuted","reason":""}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			operations, engine := scriptedOperations(t, nil, twoSeriousFindings, answer)

			result, err := operations.Review(t.Context(), "run-1", verifiableRequest("completo"))
			require.NoError(t, err, "a verifier that fails never fails the review")

			assert.Equal(t, 2, engine.calls(), "and it is not asked again")
			assert.Equal(t, []string{"null-dereference", "sql-injection", "leftover-debug"}, categoriesOf(result.Text))
			assert.NotContains(t, result.Text, "se descartaron porque")
		})
	}
}

func TestWhenThereIsNothingToVerifyNoRunIsSpent(t *testing.T) {
	tests := []struct {
		name     string
		settings settings
		level    string
	}{
		{name: "a fast triage verifies nothing", level: "basico"},
		{name: "the pass is switched off", settings: settings{"review_verification": "off"}, level: "ultra"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			operations, engine := scriptedOperations(t, tt.settings, twoSeriousFindings)

			_, err := operations.Review(t.Context(), "run-1", verifiableRequest(tt.level))
			require.NoError(t, err)
			assert.Equal(t, 1, engine.calls())
		})
	}

	t.Run("no finding is serious enough", func(t *testing.T) {
		operations, engine := scriptedOperations(t, nil, validAnswer)
		_, err := operations.Review(t.Context(), "run-1", reviewRequest)
		require.NoError(t, err)
		assert.Equal(t, 1, engine.calls(), "`completo` does not look twice at a Mayor")
	})

	t.Run("an analysis of local changes is never verified", func(t *testing.T) {
		operations, engine := scriptedOperations(t, nil, twoSeriousFindings)
		_, err := operations.AnalyzeChanges(t.Context(), "run-1", ai.AnalyzeRequest{Diff: "diff"})
		require.NoError(t, err)
		assert.Equal(t, 1, engine.calls())
	})
}

func TestAReviewWithNoCheckoutIsVerifiedFromWhatItWasGiven(t *testing.T) {
	operations, engine := scriptedOperations(t, nil, twoSeriousFindings, `{"verdicts":[]}`)

	request := verifiableRequest("completo")
	request.Explorable = false
	_, err := operations.Review(t.Context(), "run-1", request)
	require.NoError(t, err)

	brief := engine.sent(t, 1)
	assert.Contains(t, brief, "You cannot open files")
	assert.NotContains(t, brief, "Open another file only when")
}

// REVIEW-043: the briefing is read after the standing contexts and before the change; a calibrated
// category is filtered before the verifier is paid to read it.
func TestTheBriefingReachesTheModelAheadOfTheDiff(t *testing.T) {
	operations, engine := scriptedOperations(t, nil, validAnswer)

	request := reviewRequest
	request.Briefing = []ai.BriefingSection{
		{Heading: "PROJECT CONVENTIONS:", Purpose: "The repository's own rules.", Body: "Never log a token.\n"},
		{Heading: "EXISTING DISCUSSION:", Purpose: "p", Body: "   "},
	}
	_, err := operations.Review(t.Context(), "run-1", request)
	require.NoError(t, err)

	sent := engine.sent(t, 0)
	assert.Contains(t, sent, "\nPROJECT CONVENTIONS:\n(The repository's own rules.)\nNever log a token.\n\nDIFF:\n")
	assert.NotContains(t, sent, "EXISTING DISCUSSION:", "a section with nothing in it is not announced")
}

func TestACalibratedFindingIsLeftOutBeforeItIsVerified(t *testing.T) {
	operations, engine := scriptedOperations(t, nil, twoSeriousFindings,
		`{"verdicts":[{"id":"V-1","verdict":"confirmed","reason":"r"}]}`)

	request := verifiableRequest("completo")
	request.Calibration = findings.Calibration{"sql-injection": 90}
	result, err := operations.Review(t.Context(), "run-1", request)
	require.NoError(t, err)

	assert.Equal(t, []string{"null-dereference", "leftover-debug"}, categoriesOf(result.Text))
	assert.Contains(t, result.Text, "1 hallazgo(s) no se muestran por el historial de descartes del repositorio: `sql-injection` en src/app.ts:3")
	assert.Contains(t, engine.sent(t, 1), "FINDINGS TO VERIFY: 1", "the verifier is not paid to read it")
}

// REVIEW-044: what the caller read off the change is shown beside what the model found, and the
// model's own copy of it is not shown twice.
func TestDetectedFindingsAreShownWithTheModels(t *testing.T) {
	operations, _ := scriptedOperations(t, settings{"review_verification": "off"}, twoSeriousFindings)

	line := 4
	request := verifiableRequest("completo")
	request.Detected = findings.Detected{
		Findings: []findings.Finding{{
			Severity: "Menor", Type: "Code Smell", Category: "leftover-debug", Title: "Queda una instrucción de depuración",
			File: "src/app.ts", LineStart: &line, LineEnd: &line,
			Why: "src/app.ts:4 añade `console.log(id);`.", Suggestion: "Quitar la línea.", Confidence: 95,
		}},
		Notes: []string{"Hay 2 caso(s) más de `leftover-debug` en el cambio que no se listan uno a uno."},
	}
	result, err := operations.Review(t.Context(), "run-1", request)
	require.NoError(t, err)

	assert.Equal(t, []string{"null-dereference", "sql-injection", "leftover-debug"}, categoriesOf(result.Text),
		"one leftover-debug, not the model's and the scan's")
	assert.Contains(t, result.Text, "Queda una instrucción de depuración", "and it is the scan's wording that is kept")
	assert.Contains(t, result.Text, "Hay 2 caso(s) más de `leftover-debug`")
}

// Found in a real review: the model reported a focused test as `untested-path` beside the scan's
// `focused-test`. Dropping the model's copy only works for the same slug, so it is told up front.
func TestTheModelIsToldWhatTheScanAlreadyReports(t *testing.T) {
	operations, engine := scriptedOperations(t, nil, validAnswer)

	line := 5
	request := reviewRequest
	request.Detected = findings.Detected{Findings: []findings.Finding{{
		Severity: "Mayor", Type: "Bug", Category: "focused-test", Title: "Un test enfocado desactiva el resto de la suite",
		File: "src/app.test.ts", LineStart: &line, LineEnd: &line, Why: "w", Suggestion: "s", Confidence: 95,
	}}}
	_, err := operations.Review(t.Context(), "run-1", request)
	require.NoError(t, err)

	sent := engine.sent(t, 0)
	assert.Contains(t, sent, "\nALREADY REPORTED:\n(CodeFlow found these by reading the change")
	assert.Contains(t, sent, "- `focused-test` · src/app.test.ts:5 — Un test enfocado desactiva el resto de la suite\n\nDIFF:\n")
}

// REVIEW-045: with earlier findings to answer for, the run is a re-review — another schema, one
// more block of contract, the list on stdin, and the verdicts back beside the markdown.
func TestAReReviewIsAskedForAVerdictOnEachEarlierFinding(t *testing.T) {
	answer := `{"reviewed":"1 archivo: src/app.ts.","findings":[],"good":[],"notes":[],"previous":[` +
		`{"id":"F-001","status":"persists","reason":"src/app.ts:2 sigue leyendo user.id."},` +
		`{"id":"F-404","status":"resolved","reason":"nadie preguntó"}]}`
	operations, engine := scriptedOperations(t, nil, answer)

	request := verifiableRequest("completo")
	request.Earlier = []findings.Earlier{
		{ID: "F-001", Category: "null-dereference", File: "src/app.ts", Lines: "2", Title: "user puede ser null"},
	}
	result, err := operations.Review(t.Context(), "run-1", request)
	require.NoError(t, err)

	assert.Equal(t, map[string]findings.PreviousVerdict{
		"F-001": {ID: "F-001", Status: "persists", Reason: "src/app.ts:2 sigue leyendo user.id."},
	}, result.Previous)
	assert.Contains(t, result.Text, "✅ 1 archivo: src/app.ts.")
	assert.NotContains(t, result.Text, "F-001", "the verdict is beside the markdown, not in it")

	sent := engine.sent(t, 0)
	assert.Contains(t, sent, "## EARLIER FINDINGS (this is a re-review)")
	assert.Contains(t, sent, `"previous"`, "the schema asks for the verdicts")
	assert.Contains(t, sent, "\nPREVIOUS FINDINGS STILL OPEN:\n(What the last review of this pull request found")
	assert.Contains(t, sent, "- F-001 · `null-dereference` · src/app.ts:2 — user puede ser null\n\nDIFF:\n")
}

func TestAFirstReviewIsNotAskedAboutEarlierFindings(t *testing.T) {
	operations, engine := scriptedOperations(t, nil, validAnswer)

	result, err := operations.Review(t.Context(), "run-1", reviewRequest)
	require.NoError(t, err)

	assert.Empty(t, result.Previous)
	sent := engine.sent(t, 0)
	assert.NotContains(t, sent, "EARLIER FINDINGS")
	assert.NotContains(t, sent, `"previous"`)
	assert.NotContains(t, sent, "PREVIOUS FINDINGS STILL OPEN")
}

// The verifier inherits the review's engine and is overridden by its own two keys.
func TestTheVerifierRunsWhereTheReviewDidUnlessToldOtherwise(t *testing.T) {
	reviewed := ai.Config{Provider: "claude", Model: "opus", Binary: "/bin/claude"}

	tests := []struct {
		name     string
		rows     settings
		provider string
		model    string
		binary   string
	}{
		{name: "nothing set: the review's own engine and model", rows: settings{}, provider: "claude", model: "opus", binary: "/bin/claude"},
		{
			name: "a cheaper model on the same engine", rows: settings{"claude_review_verify_model": "haiku"},
			provider: "claude", model: "haiku", binary: "/bin/claude",
		},
		{
			name:     "a second opinion from another engine",
			rows:     settings{"ai_provider_review_verify": "codex", "codex_model": "gpt", "codex_binary_path": "/bin/codex"},
			provider: "codex", model: "gpt", binary: "/bin/codex",
		},
		{
			name:     "another engine with its own verifier model",
			rows:     settings{"ai_provider_review_verify": "codex", "codex_model": "gpt", "codex_review_verify_model": "gpt-mini"},
			provider: "codex", model: "gpt-mini", binary: "codex",
		},
		{
			name: "naming the review's own engine changes nothing", rows: settings{"ai_provider_review_verify": "claude"},
			provider: "claude", model: "opus", binary: "/bin/claude",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := ai.NewRouter(tt.rows).VerifierConfig(t.Context(), reviewed)
			assert.Equal(t, tt.provider, config.Provider)
			assert.Equal(t, tt.model, config.Model)
			assert.Equal(t, tt.binary, config.Binary)
		})
	}
}

// AI-022: the directive's bar is filled from the contract, never written in the prompt file.
func TestTheLevelDirectiveStatesTheContractsBar(t *testing.T) {
	for _, name := range []string{
		ai.PromptReviewLevelBasico, ai.PromptReviewLevelCompleto, ai.PromptReviewLevelUltra, ai.PromptReviewLevelUltraNoClone,
	} {
		assert.NotContains(t, ai.Prompt(name), "≥", "%s: a number written here can drift from the filter", name)
		assert.Contains(t, ai.Prompt(name), "{{REPORTED}}", name)
	}

	tests := []struct {
		level      string
		explorable bool
		states     string
	}{
		{"basico", true, "`Blocker` with confidence ≥ 50; `Crítico` with confidence ≥ 75. Ignore `Mayor`, `Menor` and `Info` entirely."},
		{"completo", true, "Report `Blocker` with confidence ≥ 50; `Crítico`, `Mayor` and `Menor` with confidence ≥ 60; leave `Info` out."},
		{"ultra", true, "Report `Blocker`, `Crítico`, `Mayor`, `Menor` and `Info` with confidence ≥ 50."},
		{"ultra", false, "Report `Blocker`, `Crítico`, `Mayor`, `Menor` and `Info` with confidence ≥ 50."},
	}
	for _, tt := range tests {
		t.Run(tt.level, func(t *testing.T) {
			directive := ai.ReviewLevelDirective(tt.level, tt.explorable)
			assert.Contains(t, directive, tt.states)
			assert.False(t, strings.Contains(directive, "{{"), "no marker reaches the model")
		})
	}
}
