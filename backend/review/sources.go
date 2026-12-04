package review

import (
	"github.com/gastonlarap-a11y/code-flow/backend/findings"
	"github.com/gastonlarap-a11y/code-flow/backend/git"
)

// GroundingSources turns a parsed diff into what a review's findings are checked against
// (REVIEW-041).
//
// Exported for the analysis of local changes and the review against a work item, which hold their
// findings to the code the same way and build their diff elsewhere (`backend/tickets`).
//
// The same function serves both routes of a pull-request review. A review against a clone hands it a diff with whole-file
// context, so every line of every changed file can be searched; a review from a link hands it the
// provider's diff, where only the hunks are known — which is also all the model was shown, so a
// quote from anywhere else was not read from the change.
func GroundingSources(files []git.FileDiff) findings.Sources {
	sources := make(findings.Sources, len(files))
	for _, file := range git.ReviewSources(files) {
		if file.Path == "" {
			continue
		}

		lines := make([]findings.SourceLine, 0, len(file.Lines))
		for _, line := range file.Lines {
			lines = append(lines, findings.SourceLine{Number: line.Number, Text: line.Content})
		}
		changed := make([]findings.LineRange, 0, len(file.Blocks))
		for _, block := range file.Blocks {
			changed = append(changed, findings.LineRange{Start: block[0], End: block[1]})
		}
		sources[file.Path] = findings.SourceFile{Lines: lines, Changed: changed, Removed: file.Removed}
	}
	return sources
}
