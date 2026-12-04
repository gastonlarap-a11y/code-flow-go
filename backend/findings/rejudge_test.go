package findings_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/findings"
)

// REVIEW-045: a re-review's verdicts on the findings the last review left open.

var earlier = []findings.Earlier{
	{ID: "F-001", Category: "null-dereference", File: "auth/session.go", Lines: "5", Title: "user puede\nser nil"},
	{ID: "F-002", Category: "sql-injection", File: "api/users.go", Title: "Concatena el id"},
}

func TestTheEarlierFindingsAreListedOnePerLine(t *testing.T) {
	assert.Equal(t, ""+
		"- F-001 · `null-dereference` · auth/session.go:5 — user puede ser nil\n"+
		"- F-002 · `sql-injection` · api/users.go — Concatena el id\n",
		findings.EarlierSection(earlier))
	assert.Empty(t, findings.EarlierSection(nil))
}

func TestOnlyAVerdictThatWasAskedForAndIsOneOfTheTwoCounts(t *testing.T) {
	answered := findings.Report{Reviewed: "r", Previous: []findings.PreviousVerdict{
		{ID: " F-001 ", Status: "persists", Reason: "sigue"},
		{ID: "F-001", Status: "resolved", Reason: "un segundo veredicto no cambia el primero"},
		{ID: "F-002", Status: "probably", Reason: "no es uno de los dos"},
		{ID: "F-777", Status: "resolved", Reason: "nadie preguntó"},
	}}

	verdicts := findings.Rejudged(answered, answered, findings.LevelCompleto, earlier)

	assert.Equal(t, map[string]findings.PreviousVerdict{
		"F-001": {ID: "F-001", Status: "persists", Reason: "sigue"},
	}, verdicts)
}

func TestAFirstReviewHasNoVerdicts(t *testing.T) {
	answered := findings.Report{Previous: []findings.PreviousVerdict{{ID: "F-001", Status: "persists"}}}

	verdicts := findings.Rejudged(answered, answered, findings.LevelCompleto, nil)

	assert.NotNil(t, verdicts)
	assert.Empty(t, verdicts)
}

// The model restated the finding and a later step threw it out: its "persists" is the claim that
// was just refuted.
func TestAPersistsForAFindingThatWasThrownOutIsNotCarried(t *testing.T) {
	restated := claim("Crítico", "null-dereference", 90)
	restated.File = "./auth/session.go"
	answered := findings.Report{
		Reviewed: "r", Findings: []findings.Finding{restated},
		Previous: []findings.PreviousVerdict{{ID: "F-001", Status: "persists", Reason: "sigue"}},
	}

	t.Run("refuted or ungrounded: gone from the settled report", func(t *testing.T) {
		settled := answered
		settled.Findings = []findings.Finding{}

		assert.Empty(t, findings.Rejudged(answered, settled, findings.LevelCompleto, earlier))
	})

	t.Run("under the level's bar: not shown either", func(t *testing.T) {
		doubted := restated
		doubted.Confidence = 40
		settled := answered
		settled.Findings = []findings.Finding{doubted}

		assert.Empty(t, findings.Rejudged(answered, settled, findings.LevelCompleto, earlier))
	})

	t.Run("still standing: carried", func(t *testing.T) {
		assert.Len(t, findings.Rejudged(answered, answered, findings.LevelCompleto, earlier), 1)
	})

	t.Run("not restated at all: the verdict is all there is, and it is carried", func(t *testing.T) {
		silent := answered
		silent.Findings = []findings.Finding{}

		assert.Len(t, findings.Rejudged(silent, silent, findings.LevelCompleto, earlier), 1)
	})
}

func TestTheReReviewSchemaIsTheReviewSchemaPlusTheVerdicts(t *testing.T) {
	rereview := findings.Schema(findings.KindRereview)
	assertStrictJSON(t, rereview)

	var plain, extended map[string]any
	require.NoError(t, json.Unmarshal([]byte(findings.Schema(findings.KindReview)), &plain))
	require.NoError(t, json.Unmarshal([]byte(rereview), &extended))

	assert.Contains(t, extended["required"], "previous")
	assert.NotContains(t, plain["required"], "previous", "a first review is not asked for verdicts")

	properties := extended["properties"].(map[string]any)
	assert.Equal(t, plain["properties"].(map[string]any)["findings"], properties["findings"],
		"a finding is the same object in both")
	delete(properties, "previous")
	assert.Equal(t, plain["properties"], extended["properties"])
}

func TestAnAnswerWithVerdictsDecodesAndRendersAsAReview(t *testing.T) {
	answer := `{"reviewed":"1 archivo.","findings":[],"good":[],"notes":[],` +
		`"previous":[{"id":"F-001","status":"resolved","reason":"auth/session.go:4 ya comprueba nil."}]}`

	report, problems := findings.Decode(answer, findings.KindRereview)

	require.Empty(t, problems)
	require.Len(t, report.Previous, 1)
	markdown := findings.Render(report, findings.LevelCompleto, findings.KindRereview)
	assert.NotContains(t, markdown, "F-001", "a verdict is read, never rendered")
	assert.Equal(t, findings.Render(report, findings.LevelCompleto, findings.KindReview), markdown)
}
