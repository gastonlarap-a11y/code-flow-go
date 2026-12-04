package findings

import "fmt"

// Findings the application wrote itself, by reading the change (REVIEW-044).
//
// Some problems do not need a model: a private key on an added line is a private key. Those are
// found in code — at no cost in tokens, and every time — and joined to the model's answer here.

// Detected is what a scan of the change found, and what it chose not to list.
type Detected struct {
	Findings []Finding
	// Notes are for the reader: what was found beyond the findings listed.
	Notes []string
}

// Merge adds the detected findings to a report.
//
// When the model reported the same thing — the same category on overlapping lines of the same
// file — the model's copy is the one that goes: the detected one is certain where it stands, and
// its wording never repeats the secret it found. Anything else the model said about those lines is
// a different finding and stays.
func Merge(report Report, detected Detected) Report {
	if len(detected.Findings) == 0 && len(detected.Notes) == 0 {
		return report
	}

	merged := make([]Finding, 0, len(report.Findings)+len(detected.Findings))
	for _, finding := range report.Findings {
		if !duplicates(finding, detected.Findings) {
			merged = append(merged, finding)
		}
	}
	report.Findings = append(merged, detected.Findings...)
	report.Notes = append(report.Notes, detected.Notes...)
	return report
}

func duplicates(finding Finding, detected []Finding) bool {
	for _, known := range detected {
		if finding.File == known.File && finding.Category == known.Category && overlaps(finding, known) {
			return true
		}
	}
	return false
}

// overlaps is true for two findings on the same lines, or when either is about the whole file.
func overlaps(a, b Finding) bool {
	if a.LineStart == nil || b.LineStart == nil {
		return true
	}
	return *a.LineStart <= lastLineOf(b) && *b.LineStart <= lastLineOf(a)
}

func lastLineOf(f Finding) int {
	if f.LineEnd != nil {
		return *f.LineEnd
	}
	return *f.LineStart
}

// DetectedSummary is the activity-log line for what a scan added, or "".
func DetectedSummary(detected Detected) string {
	if len(detected.Findings) == 0 {
		return ""
	}
	return fmt.Sprintf("CodeFlow: %d hallazgo(s) detectados directamente en el cambio, sin modelo.", len(detected.Findings))
}
