package findings

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Grounding: holding each finding against the code it names (REVIEW-041).
//
// A model can cite a line that is not there, point at the right problem on the wrong line, or
// report something the change never touched. None of that needs a second model call to catch: the
// finding quotes one line as its evidence, and the file is already in hand. So the check is code —
// it costs no tokens, it cannot be argued with, and it runs before the level's bar so a finding
// that loses confidence here is judged on what is left.

const (
	// minEvidenceChars is the shortest quote worth looking for, counted without whitespace. Below
	// it — `}`, `return` — the quote is in every file and finding it proves nothing.
	minEvidenceChars = 8
	// ungroundedPenalty is what a finding loses when the line it quotes does not exist. Not a
	// discard on its own: a model paraphrasing a real line is still pointing at a real problem,
	// and only a finding that was already near the level's bar should fall under it.
	ungroundedPenalty = 30
	// quoteSlack is how far outside the cited range the quoted line may sit before the finding is
	// moved to it.
	quoteSlack = 2
	// changeMargin widens each changed declaration when deciding whether a finding is about code
	// the change touched.
	changeMargin = 3
)

// SourceLine is one line of a changed file as it now reads.
type SourceLine struct {
	Number int
	Text   string
}

// LineRange is an inclusive range of line numbers.
type LineRange struct {
	Start int
	End   int
}

// SourceFile is one changed file as a finding can be checked against.
type SourceFile struct {
	// Lines is the new side — whole when the diff carried the whole file, the hunks alone when it
	// did not.
	Lines []SourceLine
	// Changed are the declarations the change sits in.
	Changed []LineRange
	// Removed holds the lines the change deleted: quoting one is quoting real code.
	Removed []string
}

// Sources are the changed files, keyed by the path the prompt showed. Nil or empty means there is
// nothing to check against, and Ground then changes nothing.
type Sources map[string]SourceFile

// Discarded is a finding grounding left out, and why — in Spanish, because the reader sees it.
type Discarded struct {
	Finding Finding
	Reason  string
}

// Grounding is what the check did, so that none of it happens silently.
type Grounding struct {
	// Relocated counts the findings moved to the line they quote.
	Relocated int
	// Doubted are shown with less confidence: their evidence was not found.
	Doubted []Finding
	// Discarded are not shown.
	Discarded []Discarded
}

// The two reasons a finding is left out.
const (
	reasonUnfounded   = "la línea citada como evidencia no existe en el archivo"
	reasonPreexisting = "señala código que el cambio no tocó"
)

// Ground checks every finding against the file it names and answers the report with what stands.
//
// Three things can happen to a finding. Its evidence is found on other lines than it cites: it is
// moved there, because the quote is what the model read and the number is what it counted. Its
// evidence is found nowhere — not in the file, not among the lines the change removed, not in
// another file of the change: it loses confidence, and is left out if that takes it under a bar it
// had cleared. Or it is a minor finding wholly outside every declaration the change sits in: it is
// about code that was already there, which no review of this change should report.
//
// A finding about a file the change does not include is left alone — a caller the change breaks is
// a legitimate finding, and there is nothing here to hold it against.
func Ground(report Report, sources Sources, level Level) (Report, Grounding) {
	grounding := Grounding{Doubted: make([]Finding, 0), Discarded: make([]Discarded, 0)}
	if len(sources) == 0 || len(report.Findings) == 0 {
		return dropReplacements(report), grounding
	}

	kept := make([]Finding, 0, len(report.Findings))
	for _, finding := range report.Findings {
		path, known := sources.resolve(finding.File)
		if !known {
			vetReplacement(&finding, SourceFile{}, false, placement{})
			kept = append(kept, finding)
			continue
		}
		file := sources[path]

		var where placement
		if quote := quoteOf(finding.Evidence); quote != "" {
			switch hits, real := sources.locate(path, quote); {
			case len(hits) > 0:
				where.located = true
				if relocate(&finding, hits, file.lastLine()) {
					where.moved = true
					grounding.Relocated++
				}
			case real:
				// Real code, just not on this file's new side: a finding about a removal, or one
				// reasoning from the caller.
			default:
				cleared := level.keeps(finding)
				finding.Confidence = max(0, finding.Confidence-ungroundedPenalty)
				if cleared && !level.keeps(finding) {
					grounding.Discarded = append(grounding.Discarded, Discarded{Finding: finding, Reason: reasonUnfounded})
					continue
				}
				grounding.Doubted = append(grounding.Doubted, finding)
			}
		}

		if preexisting(finding, file) {
			grounding.Discarded = append(grounding.Discarded, Discarded{Finding: finding, Reason: reasonPreexisting})
			continue
		}
		vetReplacement(&finding, file, true, where)
		kept = append(kept, finding)
	}

	report.Findings = kept
	return report, grounding
}

// Notes is what the reader is told, one line per kind of thing that happened. Relocations are not
// among them: a finding now on the right line is simply right.
func (g Grounding) Notes() []string {
	notes := make([]string, 0, 2)
	if len(g.Discarded) > 0 {
		items := make([]string, 0, len(g.Discarded))
		for _, d := range g.Discarded {
			items = append(items, fmt.Sprintf("%s (%s)", named(d.Finding), d.Reason))
		}
		notes = append(notes, fmt.Sprintf(
			"%d hallazgo(s) se descartaron al contrastarlos con el código: %s.", len(items), strings.Join(items, "; ")))
	}
	if len(g.Doubted) > 0 {
		items := make([]string, 0, len(g.Doubted))
		for _, f := range g.Doubted {
			items = append(items, named(f))
		}
		notes = append(notes, fmt.Sprintf(
			"%d hallazgo(s) citan una línea que no se encontró en el archivo y se muestran con la confianza rebajada: %s.",
			len(items), strings.Join(items, "; ")))
	}
	return notes
}

// Summary is the one line a run's activity log gets, empty when grounding changed nothing.
func (g Grounding) Summary() string {
	if g.Relocated == 0 && len(g.Doubted) == 0 && len(g.Discarded) == 0 {
		return ""
	}
	return fmt.Sprintf("CodeFlow: contraste con el código — %d reubicado(s), %d con confianza rebajada, %d descartado(s).",
		g.Relocated, len(g.Doubted), len(g.Discarded))
}

// named is how a note refers to a finding. Not by `F-NNN`: numbers are assigned when the report is
// rendered, and a discarded finding never gets one.
func named(f Finding) string {
	return fmt.Sprintf("`%s` en %s", f.Category, location(f.File, f.LineStart, f.LineEnd))
}

// resolve finds the key of the changed file a finding names, forgiving the decorations a model
// adds to a path: backticks, a leading `./`, the diff's own `a/` or `b/`.
func (s Sources) resolve(path string) (string, bool) {
	path = strings.Trim(strings.TrimSpace(path), "`")
	if _, ok := s[path]; ok {
		return path, true
	}
	for _, prefix := range []string{"./", "/", "b/", "a/"} {
		if bare, cut := strings.CutPrefix(path, prefix); cut {
			if _, ok := s[bare]; ok {
				return bare, true
			}
		}
	}
	return "", false
}

// locate looks for a quote: the lines of the named file that hold it, and — when none does —
// whether it is real code anyway, among the lines the change removed or in another changed file.
func (s Sources) locate(path, quote string) (hits []int, real bool) {
	file := s[path]
	for _, candidate := range variants(quote) {
		if hits := file.quoting(candidate); len(hits) > 0 {
			return hits, true
		}
		if file.removed(candidate) {
			return nil, true
		}
		for other, otherFile := range s {
			if other != path && (len(otherFile.quoting(candidate)) > 0 || otherFile.removed(candidate)) {
				return nil, true
			}
		}
	}
	return nil, false
}

// variants are the readings of a quote worth trying: as given, then without a leading `+` or `-`,
// which is the diff's marker more often than the code's own first character.
func variants(quote string) []string {
	readings := []string{quote}
	if bare := strings.TrimLeft(quote, "+-"); bare != quote && len([]rune(bare)) >= minEvidenceChars {
		readings = append(readings, bare)
	}
	return readings
}

// quoting lists the line numbers that contain the quote, ascending.
func (f SourceFile) quoting(quote string) []int {
	hits := make([]int, 0, 2)
	for _, line := range f.Lines {
		if strings.Contains(squeeze(line.Text), quote) {
			hits = append(hits, line.Number)
		}
	}
	return hits
}

func (f SourceFile) removed(quote string) bool {
	return slices.ContainsFunc(f.Removed, func(line string) bool {
		return strings.Contains(squeeze(line), quote)
	})
}

func (f SourceFile) lastLine() int {
	if len(f.Lines) == 0 {
		return 0
	}
	return f.Lines[len(f.Lines)-1].Number
}

// relocate moves a finding to the quoted line when its range does not hold one, keeping the span
// it had. A finding about the file as a whole has no range and is not given one.
func relocate(finding *Finding, hits []int, lastLine int) bool {
	if finding.LineStart == nil {
		return false
	}
	start, end := *finding.LineStart, *finding.LineStart
	if finding.LineEnd != nil {
		end = *finding.LineEnd
	}

	nearest := hits[0]
	for _, hit := range hits {
		if hit >= start-quoteSlack && hit <= end+quoteSlack {
			return false
		}
		if distance(hit, start) < distance(nearest, start) {
			nearest = hit
		}
	}

	newStart, newEnd := nearest, min(nearest+(end-start), max(nearest, lastLine))
	finding.LineStart = &newStart
	if finding.LineEnd != nil {
		finding.LineEnd = &newEnd
	}
	return true
}

// preexisting reports whether a minor finding lies wholly outside what the change touched.
//
// `Blocker` and `Crítico` are exempt on purpose: a serious problem the change exposes in a line it
// did not edit — the caller left behind by a new signature — is exactly what a review is for, and
// dropping one silently costs more than showing a doubtful one.
func preexisting(finding Finding, file SourceFile) bool {
	if finding.Severity == "Blocker" || finding.Severity == "Crítico" {
		return false
	}
	if finding.LineStart == nil || len(file.Changed) == 0 {
		return false
	}
	start, end := *finding.LineStart, *finding.LineStart
	if finding.LineEnd != nil {
		end = *finding.LineEnd
	}
	return !slices.ContainsFunc(file.Changed, func(changed LineRange) bool {
		return start <= changed.End+changeMargin && end >= changed.Start-changeMargin
	})
}

// quotedLineNumber is the `> 12: ` or `  12: ` gutter of the code quoted around a change, which a
// model sometimes copies along with the line.
var quotedLineNumber = regexp.MustCompile(`^[> ]?\s*\d+:\s`)

// quoteOf reduces a finding's evidence to what is searched for: its longest line, without the
// gutter it may have been copied with, without whitespace. Empty when what is left is too short
// to prove anything.
func quoteOf(evidence string) string {
	longest := ""
	for line := range strings.SplitSeq(evidence, "\n") {
		line = quotedLineNumber.ReplaceAllString(line, "")
		line = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(line), "…"), "...")
		if squeezed := squeeze(line); len([]rune(squeezed)) > len([]rune(longest)) {
			longest = squeezed
		}
	}
	if len([]rune(longest)) < minEvidenceChars {
		return ""
	}
	return longest
}

// squeeze drops every whitespace character: a quote re-indented or re-spaced on its way through a
// model is still the same line.
func squeeze(s string) string {
	return strings.Join(strings.Fields(s), "")
}

func distance(a, b int) int {
	if a > b {
		return a - b
	}
	return b - a
}
