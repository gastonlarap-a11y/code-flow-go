package findings_test

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/gastonlarap-a11y/code-flow/backend/findings"
)

// REVIEW-044: findings read off the change join the model's answer.

func at(category, file string, start, end int) findings.Finding {
	f := claim("Menor", category, 90)
	f.File, f.LineStart, f.LineEnd = file, &start, &end
	return f
}

func TestTheModelsCopyOfADetectedFindingGoes(t *testing.T) {
	wholeFile := claim("Crítico", "committed-env-file", 80)
	wholeFile.File, wholeFile.LineStart, wholeFile.LineEnd = ".env", nil, nil

	report := findings.Report{Reviewed: "r", Notes: []string{"n"}, Findings: []findings.Finding{
		at("leftover-debug", "src/app.ts", 10, 12),   // the same thing, on overlapping lines
		at("null-dereference", "src/app.ts", 11, 11), // another finding about the same line
		at("leftover-debug", "src/app.ts", 40, 40),   // the same kind, somewhere else
		at("leftover-debug", "src/other.ts", 11, 11), // the same kind, in another file
		wholeFile,
	}}
	detectedEnv := wholeFile
	detectedEnv.Confidence = 95
	detected := findings.Detected{
		Findings: []findings.Finding{at("leftover-debug", "src/app.ts", 11, 11), detectedEnv},
		Notes:    []string{"3 más"},
	}

	merged := findings.Merge(report, detected)

	where := make([]string, 0, len(merged.Findings))
	for _, f := range merged.Findings {
		line := 0
		if f.LineStart != nil {
			line = *f.LineStart
		}
		where = append(where, f.Category+"@"+f.File+":"+strconv.Itoa(line))
	}
	assert.Equal(t, []string{
		"null-dereference@src/app.ts:11",
		"leftover-debug@src/app.ts:40",
		"leftover-debug@src/other.ts:11",
		"leftover-debug@src/app.ts:11",
		"committed-env-file@.env:0",
	}, where)
	assert.Equal(t, 95, merged.Findings[4].Confidence, "the detected copy is the one kept")
	assert.Equal(t, []string{"n", "3 más"}, merged.Notes)
}

func TestNothingDetectedLeavesTheReportAsItWas(t *testing.T) {
	report := findings.Report{Reviewed: "r", Findings: []findings.Finding{at("x", "a.go", 1, 1)}}

	assert.Equal(t, report, findings.Merge(report, findings.Detected{}))
	assert.Empty(t, findings.DetectedSummary(findings.Detected{}))
}
