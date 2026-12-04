package ai_test

import (
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/ai"
	"github.com/gastonlarap-a11y/code-flow/backend/findings"
	"github.com/gastonlarap-a11y/code-flow/backend/review"
	"github.com/gastonlarap-a11y/code-flow/backend/tickets"
)

// replyQueue answers each request with the next reply, repeating the last, and keeps every
// message it was sent.
type replyQueue struct {
	mu       sync.Mutex
	replies  []string
	received []string
}

func (e *replyQueue) sent(t *testing.T, i int) string {
	t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	require.Greater(t, len(e.received), i)
	var decoded struct {
		Messages []struct {
			Content string `json:"content"`
		} `json:"messages"`
	}
	require.NoError(t, json.Unmarshal([]byte(e.received[i]), &decoded))
	return decoded.Messages[len(decoded.Messages)-1].Content
}

func (e *replyQueue) calls() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.received)
}

func scriptedOperations(t *testing.T, extra settings, replies ...string) (ai.Operations, *replyQueue) {
	t.Helper()
	engine := &replyQueue{replies: replies}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		engine.mu.Lock()
		reply := engine.replies[min(len(engine.received), len(engine.replies)-1)]
		engine.received = append(engine.received, string(body))
		engine.mu.Unlock()
		_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":` + jsonString(reply) + `}}`))
	}))
	t.Cleanup(server.Close)

	rows := settings{
		"ai_provider":        "ollama",
		"ollama_model":       "llama3.2",
		"ollama_binary_path": server.URL,
	}
	maps.Copy(rows, extra)
	return ai.NewOperations(ai.NewRouter(rows), nil, server.Client(), nil), engine
}

const validAnswer = `{"reviewed":"1 archivo: src/app.ts.","findings":[` +
	`{"severity":"Mayor","type":"Bug","category":"off-by-one","title":"El bucle se salta el último elemento",` +
	`"file":"src/app.ts","line_start":3,"line_end":4,"why":"src/app.ts:3 usa <.","suggestion":"Usar <=.",` +
	`"example":null,"confidence":80},` +
	`{"severity":"Info","type":"Code Smell","category":"confusing-naming","title":"x no dice nada",` +
	`"file":"src/app.ts","line_start":1,"line_end":1,"why":"src/app.ts:1.","suggestion":"Renombrar.",` +
	`"example":null,"confidence":90}],"good":[],"notes":[]}`

var reviewRequest = ai.ReviewRequest{Title: "t", Diff: "diff", Level: "completo", Explorable: true}

func TestAStructuredAnswerIsRenderedAsTheMarkdownTheParsersRead(t *testing.T) {
	operations, engine := scriptedOperations(t, nil, "Aquí va:\n```json\n"+validAnswer+"\n```")

	result, err := operations.Review(t.Context(), "run-1", reviewRequest)
	require.NoError(t, err)

	assert.Equal(t, 1, engine.calls(), "a valid answer needs no repair")
	assert.True(t, strings.HasPrefix(result.Text, "📈 CALIDAD: Fiabilidad=C Seguridad=A Mantenibilidad=A\n🚦 Quality Gate: PASSED"), result.Text)
	parsed := review.ParseFindings(result.Text)
	require.Len(t, parsed, 1, "`completo` leaves the Info finding out")
	assert.Equal(t, "off-by-one", parsed[0].Categoria)

	prompt := engine.sent(t, 0)
	assert.Contains(t, prompt, "## NIVEL DE REVISIÓN ACTIVO: completo")
	assert.Contains(t, prompt, "JSON SCHEMA:")
	assert.NotContains(t, prompt, "📈 CALIDAD", "the model is no longer asked to write the markdown")
}

func TestABrokenAnswerIsSentBackWithWhatBroke(t *testing.T) {
	broken := strings.Replace(validAnswer, `"Mayor"`, `"Alta"`, 1)
	operations, engine := scriptedOperations(t, nil, broken, validAnswer)

	result, err := operations.Review(t.Context(), "run-1", reviewRequest)
	require.NoError(t, err)

	require.Equal(t, 2, engine.calls())
	repair := engine.sent(t, 1)
	assert.Contains(t, repair, "YOUR PREVIOUS ANSWER WAS REJECTED")
	assert.Contains(t, repair, `findings[0].severity: "Alta"`)
	assert.Contains(t, repair, "PR TITLE: t", "the repair is a fresh run over the same payload")
	assert.Len(t, review.ParseFindings(result.Text), 1)
}

func TestRepairStopsAfterTwoRoundsAndKeepsWhatIsValid(t *testing.T) {
	// The second finding stays broken whatever the model is told; the first is fine.
	broken := strings.Replace(validAnswer, `"confusing-naming"`, `"Nombre Confuso"`, 1)
	// The second look is off: this test counts the runs a repair costs, and `ultra` would add the
	// verifier's own (REVIEW-042).
	operations, engine := scriptedOperations(t, settings{"review_verification": "off"}, broken)

	result, err := operations.Review(t.Context(), "run-1", ai.ReviewRequest{
		Title: "t", Diff: "diff", Level: "ultra", Explorable: true,
	})
	require.NoError(t, err)

	assert.Equal(t, 3, engine.calls(), "the answer and two repairs, no more")
	parsed := review.ParseFindings(result.Text)
	require.Len(t, parsed, 1)
	assert.Equal(t, "off-by-one", parsed[0].Categoria)
	assert.Contains(t, result.Text, "1 elemento(s) de la respuesta no cumplían el formato")
}

func TestAnAnswerThatIsNeverJSONIsShownAsItCame(t *testing.T) {
	operations, engine := scriptedOperations(t, nil, "No puedo revisar esto.")

	result, err := operations.Review(t.Context(), "run-1", reviewRequest)
	require.NoError(t, err)

	assert.Equal(t, 3, engine.calls())
	assert.Equal(t, "No puedo revisar esto.", result.Text)
}

func TestTheLegacyModeAsksForTheMarkdownAndStoresItAsItComes(t *testing.T) {
	answer := "📈 CALIDAD: Fiabilidad=A Seguridad=A Mantenibilidad=A\n🚦 Quality Gate: PASSED\n\n✅ nada."
	operations, engine := scriptedOperations(t, settings{"review_output_mode": "legacy"}, answer)

	result, err := operations.Review(t.Context(), "run-1", reviewRequest)
	require.NoError(t, err)

	assert.Equal(t, answer, result.Text)
	prompt := engine.sent(t, 0)
	assert.Contains(t, prompt, "📈 CALIDAD: Fiabilidad={A-E}")
	assert.NotContains(t, prompt, "JSON SCHEMA:")
}

// A standard written before 3.15 spells out the markdown itself; appending a JSON contract after
// it would hand the model two formats.
func TestAStandardWithItsOwnFormatKeepsTheMarkdownPath(t *testing.T) {
	operations, engine := scriptedOperations(t, nil, "📈 CALIDAD: Fiabilidad=A Seguridad=A Mantenibilidad=A")

	_, err := operations.Review(t.Context(), "run-1", ai.ReviewRequest{
		Title: "t", Diff: "diff", Level: "completo", Explorable: true,
		Template: "Mi estándar.\n\n📈 CALIDAD: Fiabilidad={A-E} …",
	})
	require.NoError(t, err)

	prompt := engine.sent(t, 0)
	assert.NotContains(t, prompt, "JSON SCHEMA:")
	assert.NotContains(t, prompt, "## OUTPUT FORMAT (mandatory and exact)")
	assert.Equal(t, 1, engine.calls())
}

func TestATicketReviewRendersItsVerdict(t *testing.T) {
	answer := `{"reviewed":"1 archivo.","findings":[],"good":[],"notes":[],` +
		`"relevance":{"relevant":true,"reason":"El ticket pide esto."},` +
		`"criteria":[{"id":"AC-1","text":"Exporta CSV","verdict":"cumple",` +
		`"evidence":{"file":"src/csv.ts","line_start":1,"line_end":9,"explanation":"toCsv."},"confidence":90}],` +
		`"coverage":{"missing":"","out_of_scope":"","summary":"Completo."}}`
	operations, engine := scriptedOperations(t, nil, answer)

	result, err := operations.ReviewAgainstTicket(t.Context(), "run-1", ai.TicketReviewRequest{
		Ticket: ai.TicketBlock{ExternalID: "1", Title: "CSV", CriteriaMode: "list"},
		Diff:   "diff", Level: "completo",
	})
	require.NoError(t, err)

	verdict := tickets.ParseVerdict(result.Text)
	require.NotNil(t, verdict)
	require.Len(t, verdict.Criteria, 1)
	assert.Equal(t, "completa", verdict.Coverage.Coverage)
	assert.Contains(t, engine.sent(t, 0), "`relevance`: decide it FIRST")
}

// REVIEW-041: a finding is held against the code before the level's bar is applied to it.
func TestFindingsAreGroundedBeforeTheyAreRendered(t *testing.T) {
	const answer = `{"reviewed":"1 archivo: src/app.ts.","findings":[` +
		`{"severity":"Mayor","type":"Bug","category":"off-by-one","title":"El bucle se salta el último elemento",` +
		`"file":"src/app.ts","line_start":9,"line_end":9,"why":"w","suggestion":"s","example":null,` +
		`"evidence":"for (let i = 0; i < items.length - 1; i++) {","confidence":80},` +
		`{"severity":"Mayor","type":"Bug","category":"null-dereference","title":"user puede ser null",` +
		`"file":"src/app.ts","line_start":3,"line_end":3,"why":"w","suggestion":"s","example":null,` +
		`"evidence":"const name = session.user.profile.name;","confidence":70}],"good":[],"notes":[]}`
	operations, engine := scriptedOperations(t, nil, answer)

	request := reviewRequest
	request.Sources = findings.Sources{"src/app.ts": {
		Lines: []findings.SourceLine{
			{Number: 1, Text: "export function total(items: Item[]) {"},
			{Number: 2, Text: "  let sum = 0;"},
			{Number: 3, Text: "  for (let i = 0; i < items.length - 1; i++) {"},
			{Number: 4, Text: "    sum += items[i].price;"},
			{Number: 5, Text: "  }"},
		},
		Changed: []findings.LineRange{{Start: 1, End: 5}},
		Removed: []string{},
	}}
	result, err := operations.Review(t.Context(), "run-1", request)
	require.NoError(t, err)

	assert.Equal(t, 1, engine.calls(), "grounding is code: it costs no model call")
	parsed := review.ParseFindings(result.Text)
	require.Len(t, parsed, 1)
	assert.Equal(t, "off-by-one", parsed[0].Categoria)
	assert.Contains(t, result.Text, "📍 Ubicación: src/app.ts:3\n", "moved to the line it quotes")
	assert.Contains(t, result.Text, "1 hallazgo(s) se descartaron al contrastarlos con el código: "+
		"`null-dereference` en src/app.ts:3 (la línea citada como evidencia no existe en el archivo).")
	assert.Contains(t, engine.sent(t, 0), "`evidence`", "and the model is told what the field is for")
}

func TestAnAnalysisFiltersNothing(t *testing.T) {
	operations, _ := scriptedOperations(t, nil, validAnswer)

	result, err := operations.AnalyzeChanges(t.Context(), "run-1", ai.AnalyzeRequest{Diff: "diff"})
	require.NoError(t, err)

	assert.Len(t, review.ParseFindings(result.Text), 2, "no depth selector, so the Info finding stays")
}

// REVIEW-041 reaches the analysis of local changes and the review against a work item too: a
// finding is moved to the line it quotes, and one about code the change did not touch is left out.
func TestAnAnalysisAndATicketReviewAreGroundedToo(t *testing.T) {
	const answer = `{"reviewed":"1 archivo.","findings":[` +
		`{"severity":"Mayor","type":"Bug","category":"off-by-one","title":"t","file":"src/app.ts",` +
		`"line_start":9,"line_end":9,"why":"w","suggestion":"s","example":null,` +
		`"evidence":"for (let i = 0; i < items.length - 1; i++) {","confidence":80},` +
		`{"severity":"Menor","type":"Code Smell","category":"confusing-naming","title":"t","file":"src/app.ts",` +
		`"line_start":40,"line_end":40,"why":"w","suggestion":"s","example":null,"evidence":"","confidence":80}],` +
		`"good":[],"notes":[]}`
	sources := findings.Sources{"src/app.ts": {
		Lines: []findings.SourceLine{
			{Number: 1, Text: "export function total(items: Item[]) {"},
			{Number: 2, Text: "  let sum = 0;"},
			{Number: 3, Text: "  for (let i = 0; i < items.length - 1; i++) {"},
		},
		Changed: []findings.LineRange{{Start: 1, End: 3}},
		Removed: []string{},
	}}

	t.Run("analysis", func(t *testing.T) {
		operations, _ := scriptedOperations(t, nil, answer)
		result, err := operations.AnalyzeChanges(t.Context(), "run-1", ai.AnalyzeRequest{Diff: "diff", Sources: sources})
		require.NoError(t, err)

		parsed := review.ParseFindings(result.Text)
		require.Len(t, parsed, 1)
		assert.Contains(t, result.Text, "📍 Ubicación: src/app.ts:3\n")
	})

	t.Run("ticket review", func(t *testing.T) {
		ticketAnswer := strings.TrimSuffix(answer, "}") +
			`,"relevance":{"relevant":true,"reason":"El ticket pide esto."},` +
			`"criteria":[{"id":"AC-1","text":"Suma","verdict":"cumple",` +
			`"evidence":{"file":"src/app.ts","line_start":1,"line_end":3,"explanation":"total."},"confidence":90}],` +
			`"coverage":{"missing":"","out_of_scope":"","summary":"Completo."}}`
		operations, _ := scriptedOperations(t, nil, ticketAnswer)
		result, err := operations.ReviewAgainstTicket(t.Context(), "run-1", ai.TicketReviewRequest{
			Diff: "diff", Level: "ultra", Sources: sources,
			Ticket: ai.TicketBlock{ExternalID: "1", Title: "t", CriteriaMode: "list"},
		})
		require.NoError(t, err)
		assert.Contains(t, result.Text, "📍 Ubicación: src/app.ts:3\n")
		assert.Len(t, review.ParseFindings(result.Text), 1, "the one about untouched code is left out, and said in the notes")
		assert.NotNil(t, tickets.ParseVerdict(result.Text), "and the criteria are read as before")
	})
}
