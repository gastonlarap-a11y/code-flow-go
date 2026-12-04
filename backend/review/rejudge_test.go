package review_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/findings"
	"github.com/gastonlarap-a11y/code-flow/backend/review"
)

// REVIEW-045: a re-review answers for each finding the last one left open, and its silence is no
// longer the only witness.

func persists(reason string) findings.PreviousVerdict {
	return findings.PreviousVerdict{Status: findings.StatusPersists, Reason: reason}
}

func TestAVerdictDecidesWhatSilenceUsedToDecide(t *testing.T) {
	tests := []struct {
		name      string
		verdict   *findings.PreviousVerdict
		estado    string
		persisten int64
		resueltos int64
	}{
		{name: "no verdict: silence is a fix, as it always was", verdict: nil, estado: "resuelto", resueltos: 1},
		{name: "persists: it stays open", verdict: new(persists("sigue en src/a.ts:4")), estado: "abierto", persisten: 1},
		{
			name:    "resolved: fixed, and the model said so",
			verdict: &findings.PreviousVerdict{Status: findings.StatusResolved, Reason: "ya comprueba null"},
			estado:  "resuelto", resueltos: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			verdicts := map[string]findings.PreviousVerdict{}
			if tt.verdict != nil {
				verdicts["F-001"] = *tt.verdict
			}

			merged, delta := review.ReconcileJudged(
				[]review.MemoryFinding{stored("F-001", "src/a.ts", "race", "abierto", 1)},
				nil, 1, []string{"src/a.ts"}, "completo", verdicts)

			require.Len(t, merged, 1)
			assert.Equal(t, tt.estado, merged[0].Estado)
			assert.Equal(t, "F-001", merged[0].ID, "the same finding, with its thread")
			assert.Equal(t, tt.persisten, delta.Persisten)
			assert.Equal(t, tt.resueltos, delta.Resueltos)
		})
	}
}

// A verdict changes one decision. Everything a person or an earlier rule already settled stays
// settled.
func TestAVerdictDoesNotOverruleWhatWasAlreadyDecided(t *testing.T) {
	keep := map[string]findings.PreviousVerdict{"F-001": persists("sigue")}

	t.Run("a finding somebody dismissed is not re-opened", func(t *testing.T) {
		merged, delta := review.ReconcileJudged(
			[]review.MemoryFinding{stored("F-001", "src/a.ts", "race", "falso_positivo", 1)},
			nil, 1, nil, "completo", keep)

		assert.Equal(t, "falso_positivo", merged[0].Estado)
		assert.Zero(t, delta.Persisten)
	})

	t.Run("a finding from a deeper review is still out of scope", func(t *testing.T) {
		previous := stored("F-001", "src/a.ts", "race", "abierto", 1)
		previous.Nivel = new("ultra")

		merged, delta := review.ReconcileJudged([]review.MemoryFinding{previous}, nil, 1, nil, "basico", keep)

		assert.Equal(t, review.StateOutOfScope, merged[0].Estado)
		assert.Equal(t, int64(1), delta.FueraDeAlcance)
	})

	t.Run("a finding the model restated is matched as itself, whatever the verdict says", func(t *testing.T) {
		resolved := map[string]findings.PreviousVerdict{"F-001": {Status: findings.StatusResolved, Reason: "x"}}

		merged, delta := review.ReconcileJudged(
			[]review.MemoryFinding{stored("F-001", "src/a.ts", "race", "posteado", 1)},
			[]review.MemoryFinding{finding("F-009", "src/a.ts", "race")}, 1, nil, "completo", resolved)

		require.Len(t, merged, 1)
		assert.Equal(t, "F-001", merged[0].ID)
		assert.Equal(t, "posteado", merged[0].Estado)
		assert.Equal(t, int64(1), delta.Persisten)
	})
}

func TestTheReaderIsToldWhyAFindingIsStillOpen(t *testing.T) {
	judged := stored("F-002", "src/b.ts", "naming", "posteado", 3)
	untouched := stored("F-003", "src/c.ts", "typo", "abierto", 2)

	section := review.PersistingSection(
		[]review.MemoryFinding{judged, untouched}, nil,
		map[string]findings.PreviousVerdict{"F-002": persists("src/b.ts:12 sigue\nllamándose  x.")},
	)

	assert.Contains(t, section,
		"- `naming` · src/b.ts — F-002, introducido iter 3; el archivo cambió y el problema sigue: src/b.ts:12 sigue llamándose x.\n")
	assert.Contains(t, section,
		"- `typo` · src/c.ts — F-003, introducido iter 2; sin cambios en ese archivo desde entonces\n")
}

// End to end: the second review is asked about the first one's finding, and its answer keeps the
// finding open though it was not restated.
func TestAReReviewAsksAboutWhatWasLeftOpenAndBelievesTheAnswer(t *testing.T) {
	reviewer := &fakeReviewer{reply: reviewReply}
	deps, store, repo := runPipeline(t, reviewer, &fakeFetcher{})

	_, err := deps.Run(t.Context(), review.RunRequest{ProjectID: "p1", PRID: 7, JobID: "job-1", Level: "completo"})
	require.NoError(t, err)
	assert.Empty(t, reviewer.last(t).Earlier, "a first review has nothing to answer for")

	commit(t, repo, "app.go", "package main\n\nfunc Greet() string {\n\treturn \"HOLA!\"\n}\n")
	reviewer.reply = "📈 CALIDAD: Fiabilidad=A Seguridad=A Mantenibilidad=A\n🚦 Quality Gate: PASSED\n\n✅ Sin hallazgos.\n"
	reviewer.previous = map[string]findings.PreviousVerdict{"F-001": persists("app.go:4 sigue gritando.")}

	text, err := deps.Run(t.Context(), review.RunRequest{ProjectID: "p1", PRID: 7, JobID: "job-2", Level: "completo"})
	require.NoError(t, err)

	assert.Equal(t, []findings.Earlier{
		{ID: "F-001", Category: "race-condition", File: "app.go", Lines: "4", Title: "El saludo se grita"},
	}, reviewer.last(t).Earlier)

	assert.Contains(t, text, "🔁 Re-revisión (iter 1 → 2): 0 nuevos · 1 persisten · 0 resueltos")
	assert.Contains(t, text, "- `race-condition` · app.go — F-001, introducido iter 1; el archivo cambió y el problema sigue: app.go:4 sigue gritando.")

	run, err := store.GetRun(t.Context(), "job-2")
	require.NoError(t, err)
	stored := review.DecodeFindings(run.Findings)
	require.Len(t, stored, 1)
	assert.Equal(t, "abierto", stored[0].Estado)
}

// A file the re-review does not diff is not asked about: the model cannot see it.
func TestOnlyWhatThisRunCanJudgeIsAskedAbout(t *testing.T) {
	reviewer := &fakeReviewer{reply: reviewReply}
	deps, _, repo := runPipeline(t, reviewer, &fakeFetcher{})

	_, err := deps.Run(t.Context(), review.RunRequest{ProjectID: "p1", PRID: 7, JobID: "job-1", Level: "completo"})
	require.NoError(t, err)

	// The head moves, but not in the file the finding is about.
	commitFile(t, repo, "other.go", "package main\n")
	_, err = deps.Run(t.Context(), review.RunRequest{ProjectID: "p1", PRID: 7, JobID: "job-2", Level: "completo"})
	require.NoError(t, err)

	assert.Empty(t, reviewer.last(t).Earlier)
}
