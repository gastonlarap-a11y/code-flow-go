package findings

import (
	"slices"
	"strings"
)

// A finding's one-click fix (REVIEW-048).
//
// `replacement` is the complete new text of the finding's own lines. Rendered under the fence
// language `suggestion`, it is what GitHub turns into an "apply suggestion" button on a comment
// anchored to those lines. That button commits the text as written, with nobody reading it twice,
// so the bar is higher than for anything else a finding carries: a replacement that cannot be
// shown to sit exactly on real, changed lines is dropped, and the finding keeps its prose.

const (
	// SuggestionLanguage is the fence language a replacement is rendered under. GitHub's own word.
	SuggestionLanguage = "suggestion"

	// maxReplacedLines is how many lines a replacement may stand in for. A rewrite longer than this
	// is a refactor, and a refactor is reviewed, not clicked.
	maxReplacedLines = 8
	// maxReplacementLines is how long the new text may be.
	maxReplacementLines = 12
)

// placement is what grounding learned about where a finding sits.
type placement struct {
	// located: the finding's evidence was found on the file's new side.
	located bool
	// moved: the evidence was on other lines than the finding named, and the finding was moved.
	moved bool
}

// vetReplacement drops a replacement that cannot be trusted to replace exactly the lines it names.
//
// Kept only when all of this holds: the file is one the change touches; the finding has a range of
// at most eight lines, every one of them real; its quoted line was found, and found where the
// finding said — a finding that had to be moved was written against the wrong lines, and so was
// its rewrite; the range lies inside a declaration the change sits in, because a one-click rewrite
// of code the change never touched is not this review's to offer; and the text is short, is not a
// fence itself, and differs from what is already there.
func vetReplacement(finding *Finding, file SourceFile, known bool, where placement) {
	if finding.Replacement == nil {
		return
	}
	if !known || !where.located || where.moved || !replaceable(*finding, file) {
		finding.Replacement = nil
	}
}

func replaceable(finding Finding, file SourceFile) bool {
	if finding.LineStart == nil || finding.LineEnd == nil {
		return false
	}
	start, end := *finding.LineStart, *finding.LineEnd
	if end < start || end-start+1 > maxReplacedLines {
		return false
	}
	if !slices.ContainsFunc(file.Changed, func(changed LineRange) bool {
		return start >= changed.Start && end <= changed.End
	}) {
		return false
	}

	current := make([]string, 0, end-start+1)
	for _, line := range file.Lines {
		if line.Number >= start && line.Number <= end {
			current = append(current, line.Text)
		}
	}
	if len(current) != end-start+1 {
		return false // a line of the range is not in the file
	}

	code := strings.TrimRight(*finding.Replacement, "\n")
	if strings.TrimSpace(code) == "" || strings.Contains(code, "```") {
		return false
	}
	lines := strings.Split(code, "\n")
	if len(lines) > maxReplacementLines {
		return false
	}
	return !slices.EqualFunc(lines, current, func(a, b string) bool {
		return strings.TrimRight(a, " \t\r") == strings.TrimRight(b, " \t\r")
	})
}

// dropReplacements is for a report with no code to check against: nothing can be vetted, so
// nothing is offered as a click.
func dropReplacements(report Report) Report {
	if !slices.ContainsFunc(report.Findings, func(f Finding) bool { return f.Replacement != nil }) {
		return report
	}
	stripped := slices.Clone(report.Findings)
	for i := range stripped {
		stripped[i].Replacement = nil
	}
	report.Findings = stripped
	return report
}
