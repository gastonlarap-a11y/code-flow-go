package findings

import (
	"bytes"
	"cmp"
	_ "embed" // the verdict schema below is embedded at build time
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/gastonlarap-a11y/code-flow/backend/shared/jsonextract"
)

// Verification: a second reviewer whose only job is to refute (REVIEW-042).
//
// Grounding (REVIEW-041) catches a finding that cites code that is not there. It cannot catch one
// that cites real code and is wrong about it: the null it warns of is checked two lines up, the
// branch it fears is unreachable. That takes reading, so it takes a model — but a different
// question from the one the first was asked. The reviewer was asked to find problems, and a model
// asked to find problems finds them. This one is asked to disprove them, shown only the claim and
// the code, and told that doubt is not a refutation.
//
// This file is the half that is not a model call: which findings are worth the second look, what
// the verifier reads, and what its verdicts do to the report.

const (
	// MaxVerified caps how many findings one review verifies. The serious ones first; past this
	// many, a review has other problems than its false positives.
	MaxVerified = 12
	// verifyContextLines is how much of the file is quoted either side of what a finding cites.
	verifyContextLines = 25
	// maxRemovedQuoted caps the deleted lines quoted for one file.
	maxRemovedQuoted = 40

	// verdictRefuted is the one verdict that changes anything; every other value lets the finding stand.
	verdictRefuted = "refuted"
)

//go:embed schema/verify.schema.json
var verifySchema string

// VerifySchema is the JSON Schema a verifier's answer is held to, in the same strict dialect as
// the review's own.
func VerifySchema() string { return verifySchema }

// Verdict is the verifier's answer about one finding.
type Verdict struct {
	ID      string `json:"id"`
	Verdict string `json:"verdict"`
	Reason  string `json:"reason"`
}

// Verification is what the second look did.
type Verification struct {
	// Checked is how many findings were put to the verifier.
	Checked int
	// Refuted are the findings it disproved, each with its reason. They are not shown.
	Refuted []Discarded
}

// ErrNoVerdicts is an answer no verdict could be read from.
var ErrNoVerdicts = errors.New("the verifier's answer holds no verdicts")

// Candidates are the findings worth a second look, as indices into the report: those the level
// will show, of a severity the level verifies, worst first and surest first, at most MaxVerified.
//
// "Those the level will show" matters: verifying a finding the bar is about to drop pays for a
// verdict nobody reads.
func (c Contract) Candidates(level Level, report Report) []int {
	picks := make([]int, 0, len(report.Findings))
	for i, finding := range report.Findings {
		if c.verifies(finding.Severity) && level.keeps(finding) {
			picks = append(picks, i)
		}
	}
	slices.SortStableFunc(picks, func(a, b int) int {
		return cmp.Or(
			cmp.Compare(severityRank(report.Findings[a].Severity), severityRank(report.Findings[b].Severity)),
			cmp.Compare(report.Findings[b].Confidence, report.Findings[a].Confidence),
		)
	})
	if len(picks) > MaxVerified {
		picks = picks[:MaxVerified]
	}
	return picks
}

// verdictID is the id a candidate travels under. Its own sequence, not `F-NNN`: those numbers are
// assigned when the report is rendered, after this, and a refuted finding never gets one.
func verdictID(position int) string { return fmt.Sprintf("V-%d", position+1) }

// VerificationPayload is what the verifier reads: each candidate's claim, then the code it is
// about, with the file's own line numbers and `>` on the lines the finding cites.
func VerificationPayload(report Report, picks []int, sources Sources) string {
	out := &strings.Builder{}
	fmt.Fprintf(out, "FINDINGS TO VERIFY: %d\n", len(picks))

	for position, index := range picks {
		finding := report.Findings[index]
		fmt.Fprintf(out, "\n════════ %s ════════\n", verdictID(position))
		fmt.Fprintf(out, "Severity: %s · Type: %s · Category: %s\n", finding.Severity, finding.Type, finding.Category)
		fmt.Fprintf(out, "Where: %s\n", location(finding.File, finding.LineStart, finding.LineEnd))
		fmt.Fprintf(out, "Claim: %s\n", oneLine(finding.Title))
		fmt.Fprintf(out, "Reasoning: %s\n", oneLine(finding.Why))
		if quote := strings.TrimSpace(finding.Evidence); quote != "" {
			fmt.Fprintf(out, "Line it quotes: %s\n", oneLine(quote))
		}
		writeVerifiedCode(out, finding, sources)
	}
	return out.String()
}

func writeVerifiedCode(out *strings.Builder, finding Finding, sources Sources) {
	path, known := sources.resolve(finding.File)
	if !known {
		out.WriteString("Code: this file is not part of the change, so none is quoted here.\n")
		return
	}
	file := sources[path]

	if finding.LineStart != nil {
		cited := *finding.LineStart
		citedEnd := cited
		if finding.LineEnd != nil {
			citedEnd = *finding.LineEnd
		}
		first, last := cited-verifyContextLines, citedEnd+verifyContextLines

		fmt.Fprintf(out, "Code (%s, as it reads after the change):\n", path)
		for _, line := range file.Lines {
			if line.Number < first || line.Number > last {
				continue
			}
			marker := " "
			if line.Number >= cited && line.Number <= citedEnd {
				marker = ">"
			}
			fmt.Fprintf(out, "%s %d: %s\n", marker, line.Number, line.Text)
		}
	} else {
		// A finding about the file as a whole: its changed declarations are what there is to read.
		fmt.Fprintf(out, "Code (%s, the declarations the change sits in):\n", path)
		for _, line := range file.Lines {
			if slices.ContainsFunc(file.Changed, func(r LineRange) bool { return line.Number >= r.Start && line.Number <= r.End }) {
				fmt.Fprintf(out, "  %d: %s\n", line.Number, line.Text)
			}
		}
	}

	if len(file.Removed) > 0 {
		fmt.Fprintf(out, "Lines this change REMOVED from %s:\n", path)
		for i, line := range file.Removed {
			if i == maxRemovedQuoted {
				fmt.Fprintf(out, "… (%d more removed lines not shown)\n", len(file.Removed)-maxRemovedQuoted)
				break
			}
			fmt.Fprintf(out, "- %s\n", line)
		}
	}
}

// DecodeVerdicts reads the verifier's answer. Lenient where the review's own decoding is strict:
// a verdict that cannot be read simply does not apply, and a finding with no verdict stands.
func DecodeVerdicts(answer string) ([]Verdict, error) {
	raw, found := jsonextract.FirstObject(answer)
	if !found {
		return nil, ErrNoVerdicts
	}
	var decoded struct {
		Verdicts []Verdict `json:"verdicts"`
	}
	if err := json.NewDecoder(bytes.NewReader(raw)).Decode(&decoded); err != nil {
		return nil, fmt.Errorf("reading the verifier's answer: %w", err)
	}
	if len(decoded.Verdicts) == 0 {
		return nil, ErrNoVerdicts
	}
	return decoded.Verdicts, nil
}

// ApplyVerdicts removes the findings the verifier refuted and answers what stands.
//
// Only an explicit `refuted` with a reason removes anything. An id that was never given, a second
// verdict for the same finding, a verdict outside the two, a refutation that does not say why:
// none of them counts, and the finding stays — being wrong in that direction shows the reader one
// finding too many, and being wrong in the other hides a real one.
func ApplyVerdicts(report Report, picks []int, verdicts []Verdict) (Report, Verification) {
	verification := Verification{Checked: len(picks), Refuted: make([]Discarded, 0)}

	byID := make(map[string]int, len(picks))
	for position, index := range picks {
		byID[verdictID(position)] = index
	}

	refuted := make(map[int]string, len(verdicts))
	for _, verdict := range verdicts {
		index, given := byID[strings.TrimSpace(verdict.ID)]
		reason := oneLine(verdict.Reason)
		if !given || verdict.Verdict != verdictRefuted || reason == "" {
			continue
		}
		if _, already := refuted[index]; !already {
			refuted[index] = reason
		}
	}
	if len(refuted) == 0 {
		return report, verification
	}

	kept := make([]Finding, 0, len(report.Findings)-len(refuted))
	for i, finding := range report.Findings {
		if reason, gone := refuted[i]; gone {
			verification.Refuted = append(verification.Refuted, Discarded{Finding: finding, Reason: reason})
			continue
		}
		kept = append(kept, finding)
	}
	report.Findings = kept
	return report, verification
}

// Notes is what the reader is told: what was refuted and why, and that the rest of the serious
// findings survived a second look — which is the reason to believe them.
func (v Verification) Notes() []string {
	notes := make([]string, 0, 2)
	if len(v.Refuted) > 0 {
		items := make([]string, 0, len(v.Refuted))
		for _, d := range v.Refuted {
			items = append(items, fmt.Sprintf("%s — %s", named(d.Finding), strings.TrimSuffix(d.Reason, ".")))
		}
		notes = append(notes, fmt.Sprintf(
			"%d hallazgo(s) se descartaron porque una segunda verificación los refutó: %s.",
			len(items), strings.Join(items, "; ")))
	}
	if stood := v.Checked - len(v.Refuted); stood > 0 {
		notes = append(notes, fmt.Sprintf(
			"%d hallazgo(s) grave(s) pasaron una segunda verificación contra el código.", stood))
	}
	return notes
}

// Summary is the one line a run's activity log gets.
func (v Verification) Summary() string {
	return fmt.Sprintf("CodeFlow: verificación — %d confirmado(s), %d refutado(s).",
		v.Checked-len(v.Refuted), len(v.Refuted))
}
