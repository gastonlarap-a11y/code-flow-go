package findings_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/gastonlarap-a11y/code-flow/backend/findings"
)

// REVIEW-043: a category the repository keeps dismissing needs a surer finding to be shown.

func TestACalibratedCategoryNeedsASurerFinding(t *testing.T) {
	calibration := findings.Calibration{"missing-timeout": 85}

	tests := []struct {
		name       string
		severity   string
		category   string
		confidence int
		shown      bool
	}{
		{name: "under the repository's bar", severity: "Mayor", category: "missing-timeout", confidence: 84, shown: false},
		{name: "at the bar", severity: "Mayor", category: "missing-timeout", confidence: 85, shown: true},
		{name: "a Crítico is held to it as well", severity: "Crítico", category: "missing-timeout", confidence: 70, shown: false},
		{name: "a Blocker is never hidden by a habit", severity: "Blocker", category: "missing-timeout", confidence: 55, shown: true},
		{name: "another category is untouched", severity: "Mayor", category: "sql-injection", confidence: 60, shown: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report := findings.Report{Reviewed: "r", Findings: []findings.Finding{claim(tt.severity, tt.category, tt.confidence)}}

			kept, discarded := findings.Calibrate(report, calibration)

			assert.Equal(t, tt.shown, len(kept.Findings) == 1)
			assert.Equal(t, !tt.shown, len(discarded) == 1)
		})
	}
}

func TestNoRecordChangesNothing(t *testing.T) {
	report := findings.Report{Reviewed: "r", Findings: []findings.Finding{claim("Menor", "missing-timeout", 10)}}

	kept, discarded := findings.Calibrate(report, nil)

	assert.Len(t, kept.Findings, 1)
	assert.Empty(t, discarded)
	assert.Empty(t, findings.CalibrationNote(discarded))
}

func TestTheReaderIsToldWhatTheRecordLeftOut(t *testing.T) {
	report := findings.Report{Reviewed: "r", Findings: []findings.Finding{claim("Mayor", "missing-timeout", 70)}}

	_, discarded := findings.Calibrate(report, findings.Calibration{"missing-timeout": 85})

	assert.Equal(t,
		"1 hallazgo(s) no se muestran por el historial de descartes del repositorio: "+
			"`missing-timeout` en auth/session.go:5 (este repositorio suele descartar `missing-timeout`; hace falta confianza ≥ 85 y tiene 70).",
		findings.CalibrationNote(discarded))
}
