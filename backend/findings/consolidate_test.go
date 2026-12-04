package findings_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/findings"
)

func partFinding(severity, category, file string, start, end, confidence int) findings.Finding {
	return findings.Finding{
		Severity: severity, Type: "Bug", Category: category, Title: severity + " " + category,
		File: file, LineStart: &start, LineEnd: &end, Confidence: confidence,
	}
}

// REVIEW-050
func TestConsolidateJoinsThePartsOfAReview(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		parts []findings.Part
		check func(t *testing.T, report findings.Report)
	}{
		{
			name: "the same finding seen by two parts is kept once, the graver copy",
			parts: []findings.Part{
				{Label: "a", Report: findings.Report{Findings: []findings.Finding{partFinding("Mayor", "null-dereference", "a.go", 10, 12, 80)}}},
				{Label: "entre archivos", Report: findings.Report{Findings: []findings.Finding{partFinding("Crítico", "null-dereference", "a.go", 11, 11, 70)}}},
			},
			check: func(t *testing.T, report findings.Report) {
				require.Len(t, report.Findings, 1)
				assert.Equal(t, "Crítico", report.Findings[0].Severity)
			},
		},
		{
			name: "between equals the surer one stays",
			parts: []findings.Part{
				{Label: "a", Report: findings.Report{Findings: []findings.Finding{partFinding("Mayor", "race", "a.go", 5, 5, 60)}}},
				{Label: "b", Report: findings.Report{Findings: []findings.Finding{partFinding("Mayor", "race", "a.go", 5, 6, 90)}}},
			},
			check: func(t *testing.T, report findings.Report) {
				require.Len(t, report.Findings, 1)
				assert.Equal(t, 90, report.Findings[0].Confidence)
			},
		},
		{
			name: "another category, other lines or another file is another finding",
			parts: []findings.Part{
				{Label: "a", Report: findings.Report{Findings: []findings.Finding{
					partFinding("Mayor", "race", "a.go", 5, 5, 80),
					partFinding("Mayor", "leak", "a.go", 5, 5, 80),
				}}},
				{Label: "b", Report: findings.Report{Findings: []findings.Finding{
					partFinding("Mayor", "race", "a.go", 40, 41, 80),
					partFinding("Mayor", "race", "b.go", 5, 5, 80),
				}}},
			},
			check: func(t *testing.T, report findings.Report) {
				assert.Len(t, report.Findings, 4)
			},
		},
		{
			name: "what each part read is said under its label, in order",
			parts: []findings.Part{
				{Label: "backend/ai", Report: findings.Report{Reviewed: "3 archivos.", Good: []string{"tests"}, Notes: []string{"nota a"}}},
				{Label: "frontend", Report: findings.Report{Reviewed: "2 archivos.", Good: []string{"tests", "tipos"}, Notes: []string{"nota b"}}},
			},
			check: func(t *testing.T, report findings.Report) {
				assert.Equal(t, "backend/ai: 3 archivos. frontend: 2 archivos.", report.Reviewed)
				assert.Equal(t, []string{"tests", "tipos"}, report.Good)
				assert.Equal(t, []string{"nota a", "nota b"}, report.Notes)
			},
		},
		{
			name: "a part that failed is named, and the others stand",
			parts: []findings.Part{
				{Label: "docs", Failed: "exit status 1"},
				{Label: "b", Report: findings.Report{Reviewed: "1 archivo.", Findings: []findings.Finding{partFinding("Mayor", "race", "b.go", 1, 1, 80)}}},
			},
			check: func(t *testing.T, report findings.Report) {
				require.Len(t, report.Findings, 1)
				require.Len(t, report.Notes, 1)
				assert.Contains(t, report.Notes[0], "«docs»")
				assert.Contains(t, report.Notes[0], "exit status 1")
			},
		},
		{
			name: "the verdicts on earlier findings are carried from every part",
			parts: []findings.Part{
				{Label: "a", Report: findings.Report{Previous: []findings.PreviousVerdict{{ID: "F-001", Status: findings.StatusResolved}}}},
				{Label: "b", Report: findings.Report{Previous: []findings.PreviousVerdict{{ID: "F-002", Status: findings.StatusPersists}}}},
			},
			check: func(t *testing.T, report findings.Report) {
				assert.Len(t, report.Previous, 2)
			},
		},
		{
			name:  "no parts is an empty report with no nil slice",
			parts: nil,
			check: func(t *testing.T, report findings.Report) {
				assert.NotNil(t, report.Findings)
				assert.NotNil(t, report.Good)
				assert.NotNil(t, report.Notes)
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.check(t, findings.Consolidate(c.parts))
		})
	}
}
