package findings_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/findings"
)

// AI-022: one contract per level, read by the directive the model is given and by the bar its
// answer is held to.

func TestEachLevelStatesItsBarInWords(t *testing.T) {
	tests := []struct {
		level    findings.Level
		reported string
		ignored  string
		verified []string
	}{
		{
			level:    findings.LevelBasico,
			reported: "`Blocker` with confidence ≥ 50; `Crítico` with confidence ≥ 75",
			ignored:  "`Mayor`, `Menor` and `Info`",
			verified: nil,
		},
		{
			level:    findings.LevelCompleto,
			reported: "`Blocker` with confidence ≥ 50; `Crítico`, `Mayor` and `Menor` with confidence ≥ 60",
			ignored:  "`Info`",
			verified: []string{"Blocker", "Crítico"},
		},
		{
			level:    findings.LevelUltra,
			reported: "`Blocker`, `Crítico`, `Mayor`, `Menor` and `Info` with confidence ≥ 50",
			ignored:  "",
			verified: []string{"Blocker", "Crítico", "Mayor"},
		},
	}
	for _, tt := range tests {
		t.Run(string(tt.level), func(t *testing.T) {
			contract, bounded := tt.level.Contract()
			require.True(t, bounded)
			assert.Equal(t, tt.reported, contract.Reported())
			assert.Equal(t, tt.ignored, contract.Ignored())
			assert.Equal(t, tt.verified, contract.Verified)
		})
	}
}

func TestAnAnalysisHasNoContract(t *testing.T) {
	_, bounded := findings.LevelAll.Contract()
	assert.False(t, bounded, "no depth selector: everything is shown and nothing is verified")
}

// The words and the filter are one table, so they cannot disagree — this is the proof.
func TestTheBarInWordsIsTheBarApplied(t *testing.T) {
	for _, level := range []findings.Level{findings.LevelBasico, findings.LevelCompleto, findings.LevelUltra} {
		contract, _ := level.Contract()
		for _, severity := range findings.Severities {
			bar, reported := contract.Bars[severity]
			for _, confidence := range []int{bar - 1, bar} {
				shown := len(rendered(level, severity, confidence)) == 1
				assert.Equal(t, reported && confidence >= bar, shown, "%s %s at %d", level, severity, confidence)
			}
		}
	}
}

func rendered(level findings.Level, severity string, confidence int) []string {
	report := findings.Report{Reviewed: "r", Findings: []findings.Finding{{
		Severity: severity, Type: "Bug", Category: "x", Title: "t", File: "a.go",
		Why: "w", Suggestion: "s", Confidence: confidence,
	}}}
	shown := make([]string, 0, 1)
	if findingHeaders(findings.Render(report, level, findings.KindReview)) > 0 {
		shown = append(shown, severity)
	}
	return shown
}
