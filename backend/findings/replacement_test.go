package findings_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/findings"
)

// REVIEW-048: a replacement is committed by a click, so it survives only when it can be shown to
// sit exactly on real, changed lines.
func TestAReplacementSurvivesOnlyWhereItCanBeShownToFit(t *testing.T) {
	const fix = "\tuser := findUser(id)\n\tif user == nil {\n\t\treturn nil, ErrNoUser\n\t}"
	const quote = "user := findUser(id)"

	tests := []struct {
		name        string
		file        string
		start, end  int
		evidence    string
		replacement string
		kept        bool
	}{
		{"on the changed line it quotes", "auth/session.go", 4, 4, quote, fix, true},
		{"a trailing newline is not a difference", "auth/session.go", 4, 4, quote, fix + "\n", true},
		{"no evidence to place it by", "auth/session.go", 4, 4, "", fix, false},
		{"evidence that is not in the file", "auth/session.go", 4, 4, "user := lookupUser(id)", fix, false},
		{"the finding had to be moved to its evidence", "auth/session.go", 9, 9, quote, fix, false},
		{"a range reaching outside what the change touches", "auth/session.go", 4, 8, quote, fix, false},
		{"a range past the end of the file", "auth/session.go", 4, 40, quote, fix, false},
		{"the same text that is already there", "auth/session.go", 4, 4, quote, "\tuser := findUser(id)  ", false},
		{"a fence inside the text", "auth/session.go", 4, 4, quote, "```go\n" + fix + "\n```", false},
		{"blank text", "auth/session.go", 4, 4, quote, "  \n", false},
		{"longer than a click should commit", "auth/session.go", 4, 4, quote, strings.Repeat("\tcheck()\n", 13), false},
		{"a file the change does not include", "auth/other.go", 4, 4, quote, fix, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			in := finding("Crítico", test.start, test.end, test.evidence, 90)
			in.File = test.file
			in.Replacement = &test.replacement

			report, _ := findings.Ground(findings.Report{Reviewed: "r", Findings: []findings.Finding{in}}, sessionSources(), findings.LevelAll)

			require.Len(t, report.Findings, 1, "losing the replacement never loses the finding")
			assert.Equal(t, test.kept, report.Findings[0].Replacement != nil)
		})
	}
}

func TestAWholeFileFindingHasNothingToReplace(t *testing.T) {
	fix := "package auth"
	in := findings.Finding{
		Severity: "Mayor", Type: "Code Smell", Category: "missing-tests", Title: "t", File: "auth/session.go",
		Why: "w", Suggestion: "s", Confidence: 90, Replacement: &fix,
	}

	report, _ := findings.Ground(findings.Report{Reviewed: "r", Findings: []findings.Finding{in}}, sessionSources(), findings.LevelAll)

	assert.Nil(t, report.Findings[0].Replacement)
}

// With no code in hand nothing can be vetted, so nothing is offered as a click — and the caller's
// report is not edited behind its back.
func TestWithoutSourcesNoReplacementIsOffered(t *testing.T) {
	fix := "\treturn nil"
	in := finding("Crítico", 4, 4, "user := findUser(id)", 90)
	in.Replacement = &fix
	original := findings.Report{Reviewed: "r", Findings: []findings.Finding{in}}

	report, _ := findings.Ground(original, nil, findings.LevelAll)

	assert.Nil(t, report.Findings[0].Replacement)
	assert.NotNil(t, original.Findings[0].Replacement)
}

func TestAReplacementIsRenderedAsASuggestionInPlaceOfTheExample(t *testing.T) {
	fix := "\tif user == nil {\n\t\treturn nil, ErrNoUser\n\t}\n"
	in := finding("Crítico", 4, 4, "", 90)
	in.Example = &findings.Example{Language: "go", Code: "// the idea"}
	in.Replacement = &fix

	text := findings.Render(findings.Report{Reviewed: "r", Findings: []findings.Finding{in}}, findings.LevelAll, findings.KindReview)

	assert.Contains(t, text, "🛠️ Ejemplo de solución:\n```suggestion\n\tif user == nil {\n\t\treturn nil, ErrNoUser\n\t}\n```\n\n🎯")
	assert.NotContains(t, text, "the idea")
}
