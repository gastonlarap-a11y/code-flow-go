package findings_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/findings"
)

// REVIEW-042: the serious findings get a second look whose only job is to refute them.

func findingHeaders(markdown string) int {
	return strings.Count(markdown, "\n### ")
}

func claim(severity, category string, confidence int) findings.Finding {
	f := finding(severity, 5, 5, "return user.Profile(), nil", confidence)
	f.Category = category
	return f
}

func TestOnlyWhatIsSeriousAndWillBeShownIsVerified(t *testing.T) {
	report := findings.Report{Reviewed: "r", Findings: []findings.Finding{
		claim("Menor", "leftover-debug", 90),
		claim("Mayor", "off-by-one", 80),
		claim("Crítico", "sql-injection", 70),
		claim("Blocker", "hardcoded-secret", 55),
		claim("Crítico", "broken-auth", 95),
		claim("Crítico", "under-the-bar", 40),
	}}
	categories := func(level findings.Level) []string {
		contract, _ := level.Contract()
		picked := make([]string, 0)
		for _, index := range contract.Candidates(level, report) {
			picked = append(picked, report.Findings[index].Category)
		}
		return picked
	}

	assert.Empty(t, categories(findings.LevelBasico), "a fast triage verifies nothing")
	assert.Equal(t, []string{"hardcoded-secret", "broken-auth", "sql-injection"}, categories(findings.LevelCompleto),
		"worst first, then surest; a finding the bar will drop is not paid for")
	assert.Equal(t, []string{"hardcoded-secret", "broken-auth", "sql-injection", "off-by-one"}, categories(findings.LevelUltra),
		"`ultra` looks again at `Mayor` too")
}

func TestNoMoreThanTwelveFindingsAreVerified(t *testing.T) {
	report := findings.Report{Reviewed: "r"}
	for range findings.MaxVerified + 5 {
		report.Findings = append(report.Findings, claim("Crítico", "sql-injection", 90))
	}
	contract, _ := findings.LevelCompleto.Contract()
	assert.Len(t, contract.Candidates(findings.LevelCompleto, report), findings.MaxVerified)
}

func TestTheVerifierReadsTheClaimAndTheCodeItIsAbout(t *testing.T) {
	outside := claim("Crítico", "stale-caller", 90)
	outside.File = "legacy/caller.go"
	wholeFile := claim("Crítico", "missing-test", 90)
	wholeFile.LineStart, wholeFile.LineEnd = nil, nil
	report := findings.Report{Reviewed: "r", Findings: []findings.Finding{
		claim("Crítico", "null-dereference", 90), outside, wholeFile,
	}}

	payload := findings.VerificationPayload(report, []int{0, 1, 2}, sessionSources())

	assert.Contains(t, payload, "FINDINGS TO VERIFY: 3")
	assert.Contains(t, payload, "════════ V-1 ════════\nSeverity: Crítico · Type: Bug · Category: null-dereference\nWhere: auth/session.go:5\n")
	assert.Contains(t, payload, "Line it quotes: return user.Profile(), nil")
	assert.Contains(t, payload, "> 5: \treturn user.Profile(), nil", "the cited line is marked, with the file's own number")
	assert.Contains(t, payload, "  4: \tuser := findUser(id)", "and the code around it is there to refute from")
	assert.Contains(t, payload, "Lines this change REMOVED from auth/session.go:\n- \tif user == nil { return nil, ErrNoUser }")

	assert.Contains(t, payload, "════════ V-2 ════════")
	assert.Contains(t, payload, "Code: this file is not part of the change, so none is quoted here.")

	_, afterThird, _ := strings.Cut(payload, "════════ V-3 ════════")
	assert.Contains(t, afterThird, "the declarations the change sits in")
	assert.Contains(t, afterThird, "  3: func Session(id string) (*User, error) {")
	assert.NotContains(t, afterThird, "func Unrelated", "a finding about the whole file is shown what changed, not all of it")
}

func TestVerdictsAreReadLeniently(t *testing.T) {
	tests := []struct {
		name   string
		answer string
		want   int
		fails  bool
	}{
		{name: "the object alone", answer: `{"verdicts":[{"id":"V-1","verdict":"refuted","reason":"r"}]}`, want: 1},
		{name: "wrapped in prose and a fence", answer: "Listo:\n```json\n{\"verdicts\":[{\"id\":\"V-1\",\"verdict\":\"confirmed\",\"reason\":\"r\"}]}\n```", want: 1},
		{name: "an unknown field is not a reason to lose the verdicts", answer: `{"verdicts":[{"id":"V-1","verdict":"refuted","reason":"r","note":"x"}]}`, want: 1},
		{name: "no JSON at all", answer: "No pude revisar.", fails: true},
		{name: "an object with no verdicts", answer: `{"reviewed":"r","findings":[]}`, fails: true},
		{name: "malformed", answer: `{"verdicts":[{"id":1}]}`, fails: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			verdicts, err := findings.DecodeVerdicts(tt.answer)
			if tt.fails {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Len(t, verdicts, tt.want)
		})
	}
}

func TestOnlyAnExplicitReasonedRefutationRemovesAFinding(t *testing.T) {
	report := findings.Report{Reviewed: "r", Findings: []findings.Finding{
		claim("Crítico", "null-dereference", 90),
		claim("Menor", "leftover-debug", 90),
		claim("Crítico", "sql-injection", 90),
		claim("Crítico", "broken-auth", 90),
		claim("Crítico", "race-condition", 90),
	}}
	picks := []int{0, 2, 3, 4} // V-1 … V-4; the Menor was never a candidate

	stood, verification := findings.ApplyVerdicts(report, picks, []findings.Verdict{
		{ID: "V-1", Verdict: "refuted", Reason: "auth/session.go:4 ya devuelve antes si user es nil."},
		{ID: "V-1", Verdict: "confirmed", Reason: "un segundo veredicto no cambia el primero"},
		{ID: "V-2", Verdict: "refuted", Reason: "   "},
		{ID: "V-3", Verdict: "probably-wrong", Reason: "no es uno de los dos veredictos"},
		{ID: "V-9", Verdict: "refuted", Reason: "nadie preguntó por este"},
		{ID: "F-002", Verdict: "refuted", Reason: "ni por este"},
	})

	kept := make([]string, 0, len(stood.Findings))
	for _, f := range stood.Findings {
		kept = append(kept, f.Category)
	}
	assert.Equal(t, []string{"leftover-debug", "sql-injection", "broken-auth", "race-condition"}, kept)
	assert.Equal(t, 4, verification.Checked)
	require.Len(t, verification.Refuted, 1)
	assert.Equal(t, "null-dereference", verification.Refuted[0].Finding.Category)

	assert.Equal(t, []string{
		"1 hallazgo(s) se descartaron porque una segunda verificación los refutó: " +
			"`null-dereference` en auth/session.go:5 — auth/session.go:4 ya devuelve antes si user es nil.",
		"3 hallazgo(s) grave(s) pasaron una segunda verificación contra el código.",
	}, verification.Notes())
	assert.Equal(t, "CodeFlow: verificación — 3 confirmado(s), 1 refutado(s).", verification.Summary())
}

func TestTheVerifySchemaIsInTheStrictDialect(t *testing.T) {
	assertStrictJSON(t, findings.VerifySchema())
}
