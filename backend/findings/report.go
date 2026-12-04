// Package findings is the structured review answer: what a model returns as JSON, how it is
// checked, and how it becomes the markdown every reader of a review already understands.
//
// The markdown is a three-way contract (XLANG-001, XLANG-016): `review/memory.go` and
// `tickets/verdict.go` parse it in Go, `frontend/src/lib/parseAnalysis.ts` and
// `parseTicketVerdict.ts` parse it for display, and it is what is stored in every review row. So the
// model no longer writes it. It answers JSON validated against a schema, and Render writes the
// markdown — exactly, every time — computing in code what used to be asked of the model: the A–E
// ratings, the Quality Gate, the confidence floor of the level, the order and the numbering.
package findings

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"

	"github.com/gastonlarap-a11y/code-flow/backend/shared/jsonextract"
)

// Report is one review's answer.
type Report struct {
	// Reviewed says what was looked at — files, the main ones by name, the kinds of problem looked
	// for. It is the whole answer when nothing is found: a bare "no findings" is indistinguishable
	// from a run that failed silently.
	Reviewed string    `json:"reviewed"`
	Findings []Finding `json:"findings"`
	// Good and Notes are prose for the human: no id, no severity, they never move the gate.
	Good  []string `json:"good"`
	Notes []string `json:"notes"`

	// Previous is a re-review's verdict on each finding the last review left open (REVIEW-045).
	// Read, never rendered.
	Previous []PreviousVerdict `json:"previous,omitempty"`

	// The ticket review's three extra parts. Nil on a pull request or a plain analysis.
	Relevance *Relevance     `json:"relevance,omitempty"`
	Criteria  []Criterion    `json:"criteria,omitempty"`
	Coverage  *CoverageNotes `json:"coverage,omitempty"`
}

// Finding is one problem.
type Finding struct {
	Severity   string   `json:"severity"`
	Type       string   `json:"type"`
	Category   string   `json:"category"`
	Title      string   `json:"title"`
	File       string   `json:"file"`
	LineStart  *int     `json:"line_start"`
	LineEnd    *int     `json:"line_end"`
	Why        string   `json:"why"`
	Suggestion string   `json:"suggestion"`
	Example    *Example `json:"example"`
	// Evidence is one line of code quoted from the file, which Ground looks for (REVIEW-041). It
	// is never rendered: the markdown contract has no field for it, and it has done its work by
	// the time there is markdown.
	Evidence string `json:"evidence"`
	// Replacement is the complete new text of lines LineStart–LineEnd, when the fix is a drop-in
	// rewrite of exactly those lines (REVIEW-048). Nil otherwise, and nil once grounding could not
	// show it sits where it says.
	Replacement *string `json:"replacement,omitempty"`
	Confidence  int     `json:"confidence"`
}

// Example is a short fix, in the file's language.
type Example struct {
	Language string `json:"language"`
	Code     string `json:"code"`
}

// Relevance is whether the work item describes this change at all (WI-026).
type Relevance struct {
	Relevant bool   `json:"relevant"`
	Reason   string `json:"reason"`
}

// Criterion is one acceptance criterion's verdict.
type Criterion struct {
	ID         string    `json:"id"`
	Text       string    `json:"text"`
	Verdict    string    `json:"verdict"`
	Evidence   *Evidence `json:"evidence"`
	Confidence int       `json:"confidence"`
}

// Evidence is where the diff shows a criterion, and why that shows it.
type Evidence struct {
	File        string `json:"file"`
	LineStart   *int   `json:"line_start"`
	LineEnd     *int   `json:"line_end"`
	Explanation string `json:"explanation"`
}

// CoverageNotes are the model's words on the branch as a whole. The coverage value itself is
// computed from the criteria (Render), because it is a rule over them, not a judgement.
type CoverageNotes struct {
	Missing    string `json:"missing"`
	OutOfScope string `json:"out_of_scope"`
	Summary    string `json:"summary"`
}

// The closed vocabularies. Spanish where the markdown contract is Spanish (`VERBATIM` there).
var (
	Severities = []string{"Blocker", "Crítico", "Mayor", "Menor", "Info"}
	Types      = []string{"Bug", "Vulnerabilidad", "Security Hotspot", "Code Smell"}
	Verdicts   = []string{"cumple", "no cumple", "parcial", "no verificable"}
)

var (
	categorySlug = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	criterionID  = regexp.MustCompile(`^AC-[1-9][0-9]*$`)
)

// Kind says which schema an answer is held to.
type Kind int

const (
	// KindReview is a pull request review or an analysis of local changes.
	KindReview Kind = iota
	// KindTicket is a branch judged against its work item: the findings plus the criteria.
	KindTicket
	// KindRereview is a pull request reviewed again: a review, plus a verdict on each finding the
	// last one left open (REVIEW-045). Rendered and validated exactly as a review.
	KindRereview
)

// Decode reads a model's answer into a Report and lists every way it breaks the contract. An
// answer with problems is still returned as far as it could be read, so a repair round can quote
// it; an empty problem list means it is safe to Render.
func Decode(answer string, kind Kind) (Report, []string) {
	raw, found := jsonextract.FirstObject(answer)
	if !found {
		return Report{}, []string{"the answer contains no JSON object"}
	}

	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var report Report
	if err := decoder.Decode(&report); err != nil {
		return Report{}, []string{fmt.Sprintf("the JSON does not match the schema: %v", err)}
	}
	return report, Validate(report, kind)
}

// Validate lists every rule the report breaks, each naming the field, so the model can be told
// exactly what to fix.
func Validate(report Report, kind Kind) []string {
	problems := make([]string, 0)
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }

	if blank(report.Reviewed) {
		add("reviewed: say what you reviewed — it is the whole answer when there are no findings")
	}
	for i, finding := range report.Findings {
		checkFinding(fmt.Sprintf("findings[%d]", i), finding, add)
	}

	if kind == KindTicket {
		validateTicket(report, add)
	}
	return problems
}

// Salvage keeps what can be rendered safely from an answer that is still invalid after every
// repair round: the findings and criteria that break no rule, and how many were left out. A
// finding with a severity outside the five, say, would render a header no parser recognises.
func Salvage(report Report) (Report, int) {
	dropped := 0
	findings := make([]Finding, 0, len(report.Findings))
	for _, f := range report.Findings {
		if valid(func(add func(string, ...any)) { checkFinding("", f, add) }) {
			findings = append(findings, f)
		} else {
			dropped++
		}
	}
	criteria := make([]Criterion, 0, len(report.Criteria))
	seen := map[string]bool{}
	for _, c := range report.Criteria {
		if valid(func(add func(string, ...any)) { checkCriterion("", c, seen, add) }) {
			criteria = append(criteria, c)
		} else {
			dropped++
		}
	}
	report.Findings, report.Criteria = findings, criteria
	return report, dropped
}

func valid(check func(add func(string, ...any))) bool {
	ok := true
	check(func(string, ...any) { ok = false })
	return ok
}

func checkFinding(at string, finding Finding, add func(string, ...any)) {
	if !slices.Contains(Severities, finding.Severity) {
		add("%s.severity: %q is not one of %v", at, finding.Severity, Severities)
	}
	if !slices.Contains(Types, finding.Type) {
		add("%s.type: %q is not one of %v", at, finding.Type, Types)
	}
	if !categorySlug.MatchString(finding.Category) {
		add("%s.category: %q must be an English kebab-case slug such as null-dereference", at, finding.Category)
	}
	if blank(finding.Title) {
		add("%s.title is empty", at)
	}
	if blank(finding.File) {
		add("%s.file is empty: every finding names the file it is in", at)
	}
	checkLines(at, finding.LineStart, finding.LineEnd, add)
	if blank(finding.Why) {
		add("%s.why is empty", at)
	}
	if blank(finding.Suggestion) {
		add("%s.suggestion is empty", at)
	}
	if finding.Example != nil && blank(finding.Example.Code) {
		add("%s.example.code is empty: use null for no example", at)
	}
	checkConfidence(at, finding.Confidence, add)
}

func validateTicket(report Report, add func(string, ...any)) {
	if report.Relevance == nil {
		add("relevance is missing: decide first whether the ticket describes this change")
	} else if blank(report.Relevance.Reason) {
		add("relevance.reason is empty")
	}
	if report.Coverage == nil {
		add("coverage is missing")
	} else if blank(report.Coverage.Summary) {
		add("coverage.summary is empty")
	}

	seen := map[string]bool{}
	for i, criterion := range report.Criteria {
		checkCriterion(fmt.Sprintf("criteria[%d]", i), criterion, seen, add)
	}
}

// checkCriterion validates one criterion; seen collects the ids so a repeated one is caught.
func checkCriterion(at string, criterion Criterion, seen map[string]bool, add func(string, ...any)) {
	if !criterionID.MatchString(criterion.ID) {
		add("%s.id: %q must be AC-1, AC-2, …", at, criterion.ID)
	} else if seen[criterion.ID] {
		add("%s.id: %s appears twice", at, criterion.ID)
	}
	seen[criterion.ID] = true
	if blank(criterion.Text) {
		add("%s.text is empty", at)
	}
	if !slices.Contains(Verdicts, criterion.Verdict) {
		add("%s.verdict: %q is not one of %v", at, criterion.Verdict, Verdicts)
	}
	if criterion.Evidence != nil {
		if blank(criterion.Evidence.File) {
			add("%s.evidence.file is empty: use null for no evidence", at)
		}
		checkLines(at+".evidence", criterion.Evidence.LineStart, criterion.Evidence.LineEnd, add)
	}
	if criterion.Verdict == "cumple" && criterion.Evidence == nil {
		add("%s: a criterion is never met without evidence from the diff", at)
	}
	checkConfidence(at, criterion.Confidence, add)
}

func checkLines(at string, start, end *int, add func(string, ...any)) {
	if start != nil && *start < 1 {
		add("%s.line_start: lines start at 1", at)
	}
	if end != nil {
		if start == nil {
			add("%s.line_end without line_start", at)
		} else if *end < *start {
			add("%s.line_end comes before line_start", at)
		}
	}
}

func checkConfidence(at string, confidence int, add func(string, ...any)) {
	if confidence < 0 || confidence > 100 {
		add("%s.confidence: %d is outside 0–100", at, confidence)
	}
}

func blank(s string) bool { return len(bytes.TrimSpace([]byte(s))) == 0 }
