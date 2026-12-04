package findings

import (
	"fmt"
	"strings"
)

// Calibration: a repository's own record of what it keeps dismissing (REVIEW-043).
//
// When a team has marked the same kind of finding a false positive again and again, the next one
// of that kind is probably one too. It is not certainly one — so the category is not silenced, its
// bar is raised: the finding has to be surer than usual to be shown.

// Calibration maps a category slug to the least confidence its findings need in this repository.
// Nil or empty changes nothing.
type Calibration map[string]int

// Calibrate leaves out the findings of a calibrated category that are not sure enough, and
// answers them with the reason.
//
// `Blocker` is exempt: a repository's habit of dismissing a category must not be able to hide the
// one finding of it that says production will break. Staying quiet about a possible Blocker costs
// more than showing a false one.
func Calibrate(report Report, calibration Calibration) (Report, []Discarded) {
	discarded := make([]Discarded, 0)
	if len(calibration) == 0 {
		return report, discarded
	}

	kept := make([]Finding, 0, len(report.Findings))
	for _, finding := range report.Findings {
		bar, calibrated := calibration[finding.Category]
		if calibrated && finding.Severity != "Blocker" && finding.Confidence < bar {
			discarded = append(discarded, Discarded{
				Finding: finding,
				Reason: fmt.Sprintf(
					"este repositorio suele descartar `%s`; hace falta confianza ≥ %d y tiene %d",
					finding.Category, bar, finding.Confidence),
			})
			continue
		}
		kept = append(kept, finding)
	}
	report.Findings = kept
	return report, discarded
}

// CalibrationNote is the one line the reader gets about what calibration left out, or "".
func CalibrationNote(discarded []Discarded) string {
	if len(discarded) == 0 {
		return ""
	}
	items := make([]string, 0, len(discarded))
	for _, d := range discarded {
		items = append(items, fmt.Sprintf("%s (%s)", named(d.Finding), d.Reason))
	}
	return fmt.Sprintf("%d hallazgo(s) no se muestran por el historial de descartes del repositorio: %s.",
		len(discarded), strings.Join(items, "; "))
}
