package findings_test

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/findings"
	"github.com/gastonlarap-a11y/code-flow/backend/review"
	"github.com/gastonlarap-a11y/code-flow/backend/tickets"
)

var update = flag.Bool("update", false, "rewrite the golden markdown files")

func readReport(t *testing.T, name string, kind findings.Kind) findings.Report {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)
	report, problems := findings.Decode(string(raw), kind)
	require.Empty(t, problems)
	return report
}

// golden compares the rendered markdown with its file. The same files are read by the renderer's
// vitest (`findingsRender.crosslang.test.ts`), so all four parsers are held to one text.
func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		require.NoError(t, os.WriteFile(path, []byte(got), 0o600))
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, string(want), got)
}

func TestTheRenderedReviewIsWhatTheFindingParserReads(t *testing.T) {
	report := readReport(t, "review.json", findings.KindReview)
	markdown := findings.Render(report, findings.LevelCompleto, findings.KindReview)
	golden(t, "review.golden.md", markdown)

	// `completo` drops the `Info` finding and the `Mayor` one at 55; the rest come out worst
	// first and numbered in that order.
	parsed := review.ParseFindings(markdown)
	require.Len(t, parsed, 3)
	ids, categories, severities := []string{}, []string{}, []string{}
	for _, f := range parsed {
		ids = append(ids, f.ID)
		categories = append(categories, f.Categoria)
		severities = append(severities, f.Severity)
	}
	assert.Equal(t, []string{"F-001", "F-002", "F-003"}, ids)
	assert.Equal(t, []string{"sql-injection", "null-dereference", "leftover-debug"}, categories)
	assert.Equal(t, []string{"critical", "warning", "info"}, severities)

	require.NotNil(t, parsed[0].Archivo)
	assert.Equal(t, "src/api/users.ts", *parsed[0].Archivo)
	assert.Equal(t, "12-14", *parsed[0].Lineas)
	assert.Equal(t, "22", *parsed[1].Lineas)
	assert.Equal(t, int64(95), *parsed[0].Confianza)
	assert.Equal(t, "El id del usuario se concatena en la consulta SQL", parsed[0].Subtitulo)

	assert.True(t, strings.HasPrefix(markdown,
		"📈 CALIDAD: Fiabilidad=C Seguridad=D Mantenibilidad=B\n🚦 Quality Gate: FAILED\n"))
	assert.Contains(t, markdown, "2 hallazgo(s) quedaron por debajo del umbral")
	// A newline inside a one-line field would start a line a parser reads as something else.
	assert.Contains(t, markdown, "sin parametrizar. Cualquiera puede")
}

func TestTheRenderedTicketReviewIsWhatTheVerdictParserReads(t *testing.T) {
	report := readReport(t, "ticket.json", findings.KindTicket)
	markdown := findings.Render(report, findings.LevelCompleto, findings.KindTicket)
	golden(t, "ticket.golden.md", markdown)

	findingsPart, _, hasVerdict := tickets.SplitReview(markdown)
	require.True(t, hasVerdict)
	require.Len(t, review.ParseFindings(findingsPart), 1)

	verdict := tickets.ParseVerdict(markdown)
	require.NotNil(t, verdict)
	require.Len(t, verdict.Criteria, 2)
	assert.Equal(t, "AC-1", verdict.Criteria[0].ID)
	assert.Equal(t, "cumple", verdict.Criteria[0].Verdict)
	assert.Equal(t, "src/export/csv.ts:5-30 — toCsv arma el archivo y el botón lo descarga.", verdict.Criteria[0].Evidence)
	assert.Equal(t, "no verificable", verdict.Criteria[1].Verdict)
	assert.Equal(t, "sin evidencia en el diff", verdict.Criteria[1].Evidence)

	require.NotNil(t, verdict.Coverage)
	assert.True(t, verdict.Coverage.Relevant)
	assert.Equal(t, "incompleta", verdict.Coverage.Coverage, "computed from the criteria, not asked of the model")
	assert.Equal(t, "nada", verdict.Coverage.Missing)
}

func TestRatingsAndGateFollowTheWorstFindingPerDimension(t *testing.T) {
	finding := func(severity, kind string) findings.Finding {
		line := 1
		return findings.Finding{
			Severity: severity, Type: kind, Category: "x", Title: "t", File: "a.go", LineStart: &line,
			Why: "w", Suggestion: "s", Confidence: 100,
		}
	}
	tests := []struct {
		name     string
		findings []findings.Finding
		header   string
	}{
		{"nothing", nil, "Fiabilidad=A Seguridad=A Mantenibilidad=A\n🚦 Quality Gate: PASSED"},
		{"a blocker bug", []findings.Finding{finding("Blocker", "Bug")}, "Fiabilidad=E Seguridad=A Mantenibilidad=A\n🚦 Quality Gate: FAILED"},
		{"a hotspot is security", []findings.Finding{finding("Mayor", "Security Hotspot")}, "Fiabilidad=A Seguridad=C Mantenibilidad=A\n🚦 Quality Gate: PASSED"},
		{"the worst wins", []findings.Finding{finding("Menor", "Code Smell"), finding("Crítico", "Code Smell")}, "Fiabilidad=A Seguridad=A Mantenibilidad=D\n🚦 Quality Gate: FAILED"},
		{"info never moves a rating", []findings.Finding{finding("Info", "Bug")}, "Fiabilidad=A Seguridad=A Mantenibilidad=A\n🚦 Quality Gate: PASSED"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report := findings.Report{Reviewed: "r", Findings: tt.findings}
			assert.Contains(t, findings.Render(report, findings.LevelAll, findings.KindReview), tt.header)
		})
	}
}

func TestTheLevelBarIsAppliedInCode(t *testing.T) {
	at := func(severity string, confidence int) findings.Finding {
		return findings.Finding{Severity: severity, Type: "Bug", Category: "x", Title: "t", File: "a.go",
			Why: "w", Suggestion: "s", Confidence: confidence}
	}
	tests := []struct {
		level findings.Level
		in    findings.Finding
		kept  bool
	}{
		{findings.LevelBasico, at("Blocker", 50), true},
		{findings.LevelBasico, at("Crítico", 74), false},
		{findings.LevelBasico, at("Mayor", 100), false},
		{findings.LevelCompleto, at("Blocker", 50), true},
		{findings.LevelCompleto, at("Mayor", 59), false},
		{findings.LevelCompleto, at("Info", 100), false},
		{findings.LevelUltra, at("Info", 50), true},
		{findings.LevelUltra, at("Mayor", 49), false},
		{findings.LevelAll, at("Info", 0), true},
	}
	for _, tt := range tests {
		t.Run(string(tt.level)+"/"+tt.in.Severity, func(t *testing.T) {
			markdown := findings.Render(findings.Report{Reviewed: "r", Findings: []findings.Finding{tt.in}}, tt.level, findings.KindReview)
			assert.Equal(t, tt.kept, len(review.ParseFindings(markdown)) == 1)
		})
	}
}

func TestNoFindingsStillSaysWhatWasReviewed(t *testing.T) {
	markdown := findings.Render(findings.Report{Reviewed: "2 archivos: a.go y b.go."}, findings.LevelCompleto, findings.KindReview)
	assert.Contains(t, markdown, "✅ 2 archivos: a.go y b.go.")
	assert.Empty(t, review.ParseFindings(markdown))
}

func TestAnUnrelatedTicketIsNotGradedCriterionByCriterion(t *testing.T) {
	report := readReport(t, "ticket.json", findings.KindTicket)
	report.Relevance = &findings.Relevance{Relevant: false, Reason: "El ticket es de otro sistema."}
	verdict := tickets.ParseVerdict(findings.Render(report, findings.LevelCompleto, findings.KindTicket))
	require.NotNil(t, verdict)
	assert.Empty(t, verdict.Criteria)
	assert.False(t, verdict.Coverage.Relevant)
	assert.Equal(t, "no verificable", verdict.Coverage.Coverage)
}

func TestAnExampleHoldingAFenceCannotCloseTheBlock(t *testing.T) {
	line := 3
	report := findings.Report{Reviewed: "r", Findings: []findings.Finding{{
		Severity: "Mayor", Type: "Bug", Category: "x", Title: "t", File: "README.md", LineStart: &line,
		Why: "w", Suggestion: "s", Confidence: 90, Example: &findings.Example{Language: "md", Code: "```go\nx\n```"},
	}}}
	markdown := findings.Render(report, findings.LevelAll, findings.KindReview)
	assert.Contains(t, markdown, "````md\n```go\nx\n```\n````")
	assert.Contains(t, markdown, "🎯 Confianza: 90/100")
}

func TestDecodeNamesEveryBrokenRule(t *testing.T) {
	tests := []struct {
		name   string
		answer string
		kind   findings.Kind
		want   []string
	}{
		{"no json", "Lo siento, no puedo.", findings.KindReview, []string{"no JSON object"}},
		{"unknown field", `{"reviewed":"r","findings":[],"good":[],"notes":[],"extra":1}`, findings.KindReview, []string{"does not match the schema"}},
		{
			"bad values",
			`{"reviewed":"","findings":[{"severity":"Alta","type":"Bug","category":"Null Deref","title":"t","file":"","line_start":5,"line_end":2,"why":"w","suggestion":"s","example":null,"confidence":120}],"good":[],"notes":[]}`,
			findings.KindReview,
			[]string{"reviewed:", "findings[0].severity", "findings[0].category", "findings[0].file", "findings[0].line_end comes before", "findings[0].confidence"},
		},
		{
			"ticket without its parts",
			`{"reviewed":"r","findings":[],"good":[],"notes":[],"criteria":[{"id":"AC-1","text":"t","verdict":"cumple","evidence":null,"confidence":80},{"id":"AC-1","text":"t","verdict":"sí","evidence":null,"confidence":80}]}`,
			findings.KindTicket,
			[]string{"relevance is missing", "coverage is missing", "never met without evidence", "criteria[1].id: AC-1 appears twice", "criteria[1].verdict"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, problems := findings.Decode(tt.answer, tt.kind)
			joined := strings.Join(problems, "\n")
			for _, want := range tt.want {
				assert.Contains(t, joined, want)
			}
		})
	}
}

func TestTheSchemasAreValidJSONInTheStrictDialect(t *testing.T) {
	for _, kind := range []findings.Kind{findings.KindReview, findings.KindTicket} {
		var schema map[string]any
		require.NoError(t, json.Unmarshal([]byte(findings.Schema(kind)), &schema))
		assertStrict(t, "$", schema)
	}
}

func assertStrictJSON(t *testing.T, schemaText string) {
	t.Helper()
	var schema map[string]any
	require.NoError(t, json.Unmarshal([]byte(schemaText), &schema))
	assertStrict(t, "$", schema)
}

// assertStrict walks every object schema: OpenAI's strict mode refuses one that leaves a
// property out of `required` or allows additional properties.
func assertStrict(t *testing.T, at string, node map[string]any) {
	t.Helper()
	if properties, ok := node["properties"].(map[string]any); ok {
		assert.Equal(t, false, node["additionalProperties"], at)
		required, _ := node["required"].([]any)
		assert.Len(t, required, len(properties), "%s: every property must be required", at)
		for name, child := range properties {
			if object, ok := child.(map[string]any); ok {
				assertStrict(t, at+"."+name, object)
			}
		}
	}
	if items, ok := node["items"].(map[string]any); ok {
		assertStrict(t, at+"[]", items)
	}
}
