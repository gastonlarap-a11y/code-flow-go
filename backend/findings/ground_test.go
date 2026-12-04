package findings_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/findings"
)

// REVIEW-041: every finding is held against the code it names before anyone reads it.

const sessionSource = `package auth

func Session(id string) (*User, error) {
	user := findUser(id)
	return user.Profile(), nil
}

func Unrelated() int {
	total := computeTotal()
	return total
}`

// sessionFile is a changed file whose only change sits in Session (lines 3–6).
func sessionFile() findings.SourceFile {
	lines := strings.Split(sessionSource, "\n")
	file := findings.SourceFile{
		Lines:   make([]findings.SourceLine, 0, len(lines)),
		Changed: []findings.LineRange{{Start: 3, End: 6}},
		Removed: []string{"	if user == nil { return nil, ErrNoUser }"},
	}
	for i, text := range lines {
		file.Lines = append(file.Lines, findings.SourceLine{Number: i + 1, Text: text})
	}
	return file
}

func sessionSources() findings.Sources {
	return findings.Sources{
		"auth/session.go": sessionFile(),
		"auth/caller.go": {
			Lines:   []findings.SourceLine{{Number: 1, Text: "	profile := Session(request.ID).Name"}},
			Changed: []findings.LineRange{{Start: 1, End: 1}},
			Removed: []string{},
		},
	}
}

func finding(severity string, start, end int, evidence string, confidence int) findings.Finding {
	return findings.Finding{
		Severity: severity, Type: "Bug", Category: "null-dereference", Title: "t",
		File: "auth/session.go", LineStart: &start, LineEnd: &end,
		Why: "w", Suggestion: "s", Evidence: evidence, Confidence: confidence,
	}
}

func TestGroundHoldsEachFindingAgainstTheCode(t *testing.T) {
	tests := []struct {
		name    string
		in      findings.Finding
		level   findings.Level
		kept    bool
		lines   [2]int
		conf    int
		reason  string
		moved   bool
		doubted bool
	}{
		{
			name: "evidence on the cited line leaves the finding alone",
			in:   finding("Crítico", 5, 5, "return user.Profile(), nil", 90), level: findings.LevelCompleto,
			kept: true, lines: [2]int{5, 5}, conf: 90,
		},
		{
			name: "evidence re-indented by the model is still the same line",
			in:   finding("Crítico", 5, 5, "    return   user.Profile(),nil", 90), level: findings.LevelCompleto,
			kept: true, lines: [2]int{5, 5}, conf: 90,
		},
		{
			name: "evidence copied with the gutter of the quoted code",
			in:   finding("Crítico", 5, 5, "> 5: \treturn user.Profile(), nil", 90), level: findings.LevelCompleto,
			kept: true, lines: [2]int{5, 5}, conf: 90,
		},
		{
			name: "evidence copied with the diff's marker",
			in:   finding("Crítico", 5, 5, "+	return user.Profile(), nil", 90), level: findings.LevelCompleto,
			kept: true, lines: [2]int{5, 5}, conf: 90,
		},
		{
			name: "evidence within two lines of the range is close enough",
			in:   finding("Crítico", 3, 3, "return user.Profile(), nil", 90), level: findings.LevelCompleto,
			kept: true, lines: [2]int{3, 3}, conf: 90,
		},
		{
			name: "evidence found elsewhere moves the finding there, keeping its span",
			in:   finding("Crítico", 9, 10, "user := findUser(id)", 90), level: findings.LevelCompleto,
			kept: true, lines: [2]int{4, 5}, conf: 90, moved: true,
		},
		{
			name: "a line the change removed is real code",
			in:   finding("Crítico", 4, 4, "if user == nil { return nil, ErrNoUser }", 90), level: findings.LevelCompleto,
			kept: true, lines: [2]int{4, 4}, conf: 90,
		},
		{
			name: "a line of another changed file is real code",
			in:   finding("Crítico", 4, 4, "profile := Session(request.ID).Name", 90), level: findings.LevelCompleto,
			kept: true, lines: [2]int{4, 4}, conf: 90,
		},
		{
			name: "evidence found nowhere costs confidence",
			in:   finding("Crítico", 5, 5, "return cache.Lookup(id).Profile()", 95), level: findings.LevelCompleto,
			kept: true, lines: [2]int{5, 5}, conf: 65, doubted: true,
		},
		{
			name: "and drops a finding it takes under a bar it had cleared",
			in:   finding("Crítico", 5, 5, "return cache.Lookup(id).Profile()", 80), level: findings.LevelCompleto,
			kept: false, reason: "la línea citada como evidencia no existe en el archivo",
		},
		{
			name: "a quote too short to prove anything is not searched for",
			in:   finding("Crítico", 5, 5, "}", 80), level: findings.LevelCompleto,
			kept: true, lines: [2]int{5, 5}, conf: 80,
		},
		{
			name: "no evidence at all is not held against the finding",
			in:   finding("Crítico", 5, 5, "", 80), level: findings.LevelCompleto,
			kept: true, lines: [2]int{5, 5}, conf: 80,
		},
		{
			name: "a minor finding outside what the change touched is pre-existing",
			in:   finding("Mayor", 10, 10, "total := computeTotal()", 90), level: findings.LevelCompleto,
			kept: false, reason: "señala código que el cambio no tocó",
		},
		{
			name: "a serious finding outside what the change touched is kept",
			in:   finding("Crítico", 10, 10, "total := computeTotal()", 90), level: findings.LevelCompleto,
			kept: true, lines: [2]int{10, 10}, conf: 90,
		},
		{
			name: "a minor finding within three lines of the change is about the change",
			in:   finding("Mayor", 9, 9, "func Unrelated() int {", 90), level: findings.LevelCompleto,
			kept: true, lines: [2]int{9, 9}, conf: 90,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report := findings.Report{Reviewed: "r", Findings: []findings.Finding{tt.in}}

			grounded, grounding := findings.Ground(report, sessionSources(), tt.level)

			if !tt.kept {
				assert.Empty(t, grounded.Findings)
				require.Len(t, grounding.Discarded, 1)
				assert.Equal(t, tt.reason, grounding.Discarded[0].Reason)
				return
			}
			require.Len(t, grounded.Findings, 1)
			got := grounded.Findings[0]
			assert.Equal(t, tt.lines, [2]int{*got.LineStart, *got.LineEnd})
			assert.Equal(t, tt.conf, got.Confidence)
			assert.Equal(t, tt.moved, grounding.Relocated == 1)
			assert.Equal(t, tt.doubted, len(grounding.Doubted) == 1)
			assert.Empty(t, grounding.Discarded)
		})
	}
}

func TestGroundLeavesAloneWhatItCannotCheck(t *testing.T) {
	outside := finding("Mayor", 40, 41, "legacy.Session(id).Name", 90)
	outside.File = "legacy/caller.go"
	wholeFile := finding("Mayor", 0, 0, "return cache.Lookup(id).Profile()", 90)
	wholeFile.LineStart, wholeFile.LineEnd = nil, nil
	report := findings.Report{Reviewed: "r", Findings: []findings.Finding{outside, wholeFile}}

	t.Run("a file the change does not include", func(t *testing.T) {
		grounded, grounding := findings.Ground(report, sessionSources(), findings.LevelUltra)
		assert.Equal(t, outside, grounded.Findings[0])
		assert.Empty(t, grounding.Discarded)
	})

	t.Run("a finding about the file as a whole is never called pre-existing", func(t *testing.T) {
		grounded, _ := findings.Ground(report, sessionSources(), findings.LevelUltra)
		require.Len(t, grounded.Findings, 2)
		assert.Nil(t, grounded.Findings[1].LineStart)
		assert.Equal(t, 60, grounded.Findings[1].Confidence, "its unfound evidence still costs confidence")
	})

	t.Run("no sources at all", func(t *testing.T) {
		grounded, grounding := findings.Ground(report, nil, findings.LevelCompleto)
		assert.Equal(t, report, grounded)
		assert.Empty(t, grounding.Summary())
		assert.Empty(t, grounding.Notes())
	})
}

func TestGroundForgivesHowAModelWritesAPath(t *testing.T) {
	for _, path := range []string{"auth/session.go", "./auth/session.go", "b/auth/session.go", "`auth/session.go`", " /auth/session.go "} {
		t.Run(path, func(t *testing.T) {
			in := finding("Mayor", 10, 10, "total := computeTotal()", 90)
			in.File = path
			_, grounding := findings.Ground(findings.Report{Reviewed: "r", Findings: []findings.Finding{in}},
				sessionSources(), findings.LevelCompleto)
			assert.Len(t, grounding.Discarded, 1, "the file was recognised, so the finding was checked")
		})
	}
}

func TestAnalysisWithNoLevelLosesConfidenceButNoFinding(t *testing.T) {
	in := finding("Info", 5, 5, "return cache.Lookup(id).Profile()", 10)

	grounded, grounding := findings.Ground(findings.Report{Reviewed: "r", Findings: []findings.Finding{in}},
		sessionSources(), findings.LevelAll)

	require.Len(t, grounded.Findings, 1)
	assert.Equal(t, 0, grounded.Findings[0].Confidence, "never below zero")
	assert.Len(t, grounding.Doubted, 1)
}

func TestWhatGroundingDidIsSaidToTheReader(t *testing.T) {
	report := findings.Report{Reviewed: "r", Findings: []findings.Finding{
		finding("Crítico", 5, 5, "return cache.Lookup(id).Profile()", 80),
		finding("Mayor", 10, 10, "total := computeTotal()", 90),
		finding("Crítico", 5, 5, "return cache.Lookup(id).Profile()", 99),
		finding("Crítico", 9, 10, "user := findUser(id)", 90),
	}}

	_, grounding := findings.Ground(report, sessionSources(), findings.LevelCompleto)

	notes := grounding.Notes()
	require.Len(t, notes, 2)
	assert.Equal(t, "2 hallazgo(s) se descartaron al contrastarlos con el código: "+
		"`null-dereference` en auth/session.go:5 (la línea citada como evidencia no existe en el archivo); "+
		"`null-dereference` en auth/session.go:10 (señala código que el cambio no tocó).", notes[0])
	assert.Equal(t, "1 hallazgo(s) citan una línea que no se encontró en el archivo y se muestran con la "+
		"confianza rebajada: `null-dereference` en auth/session.go:5.", notes[1])
	assert.Equal(t, "CodeFlow: contraste con el código — 1 reubicado(s), 1 con confianza rebajada, 2 descartado(s).",
		grounding.Summary())
}

func TestEvidenceIsReadButNeverRendered(t *testing.T) {
	answer := `{"reviewed":"r","findings":[{"severity":"Mayor","type":"Bug","category":"off-by-one","title":"t",` +
		`"file":"a.go","line_start":1,"line_end":1,"why":"w","suggestion":"s","example":null,` +
		`"evidence":"for i := 0; i < len(items)-1; i++ {","confidence":80}],"good":[],"notes":[]}`

	report, problems := findings.Decode(answer, findings.KindReview)
	require.Empty(t, problems)
	assert.Equal(t, "for i := 0; i < len(items)-1; i++ {", report.Findings[0].Evidence)
	assert.NotContains(t, findings.Render(report, findings.LevelAll, findings.KindReview), "len(items)-1",
		"the markdown contract (XLANG-001) has no field for it")
}
