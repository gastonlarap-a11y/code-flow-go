package findings

import (
	"fmt"
	"slices"
	"strings"
)

// One report out of several (REVIEW-050).
//
// A large pull request is read in parts, each by a reviewer that saw only its own files, plus one
// that looked at how the parts fit together. Joining their answers is done here, in code: it is
// bookkeeping, and a model asked to do it rewords findings it was only meant to carry.

// maxGoodKept bounds the "what is done well" list of a consolidated report. Each part offers a few;
// eight parts' worth would bury the findings.
const maxGoodKept = 6

// Part is the answer of one reviewer of a review made in parts.
type Part struct {
	// Label says what it looked at — "backend/ai (5 archivos)", "entre archivos".
	Label  string
	Report Report
	// Failed is why this part has no answer, or "". The review still stands on the others, and
	// says which files nobody read.
	Failed string
}

// Consolidate joins the parts into one report.
//
// Two findings are the same when they name the same category on overlapping lines of one file —
// what happens when a reviewer of one part and the one reading across parts both see it. The
// graver one stays, the surer one between equals. Everything else is kept: what each part read,
// in the order the parts were given, and the notes of all of them.
func Consolidate(parts []Part) Report {
	report := Report{
		Findings: make([]Finding, 0, 16),
		Good:     make([]string, 0, maxGoodKept),
		Notes:    make([]string, 0, 4),
		Previous: make([]PreviousVerdict, 0, 4),
	}
	read := make([]string, 0, len(parts))

	for _, part := range parts {
		if part.Failed != "" {
			report.Notes = append(report.Notes, fmt.Sprintf("La parte «%s» no se pudo revisar: %s", part.Label, part.Failed))
			continue
		}
		if reviewed := strings.TrimSpace(part.Report.Reviewed); reviewed != "" {
			read = append(read, fmt.Sprintf("%s: %s", part.Label, reviewed))
		}
		for _, finding := range part.Report.Findings {
			report.Findings = keepGraver(report.Findings, finding)
		}
		for _, good := range part.Report.Good {
			if len(report.Good) < maxGoodKept && !slices.Contains(report.Good, good) {
				report.Good = append(report.Good, good)
			}
		}
		report.Notes = append(report.Notes, part.Report.Notes...)
		report.Previous = append(report.Previous, part.Report.Previous...)
	}

	report.Reviewed = strings.Join(read, " ")
	return report
}

// keepGraver adds a finding, or lets it replace the copy of itself already there when it is the
// graver of the two.
func keepGraver(kept []Finding, finding Finding) []Finding {
	for i, known := range kept {
		if finding.File != known.File || finding.Category != known.Category || !overlaps(finding, known) {
			continue
		}
		if graver(finding, known) {
			kept[i] = finding
		}
		return kept
	}
	return append(kept, finding)
}

func graver(a, b Finding) bool {
	if rankA, rankB := severityRank(a.Severity), severityRank(b.Severity); rankA != rankB {
		return rankA < rankB
	}
	return a.Confidence > b.Confidence
}
