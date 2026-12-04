package findings

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
)

// Re-judging what an earlier review found (REVIEW-045).
//
// A re-review used to learn what happened to an earlier finding from the model's silence: not
// restated, so fixed. Silence is a poor witness — a model that words the same problem under
// another slug, or simply does not mention it this time, closed a finding nobody fixed. Here the
// model is shown the open findings and has to answer for each one.

// The two answers a model can give about an earlier finding.
const (
	StatusPersists = "persists"
	StatusResolved = "resolved"
)

// Earlier is one finding of the previous review that is still open, as the model is shown it.
type Earlier struct {
	ID       string
	Category string
	File     string
	// Lines is the location as it was stored — "12", "12-18" or empty. The code may have moved
	// since, so it is a hint for the reader and never matched on.
	Lines string
	Title string
}

// PreviousVerdict is the model's answer about one earlier finding.
type PreviousVerdict struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}

// MaxEarlier caps how many earlier findings a re-review is asked about. Past it, the rest are
// reconciled the way they always were.
const MaxEarlier = 40

// EarlierSection is the list a re-review is shown, one finding per line, or "".
func EarlierSection(earlier []Earlier) string {
	body := &strings.Builder{}
	for _, e := range earlier {
		fmt.Fprintf(body, "- %s · `%s` · %s", e.ID, e.Category, e.File)
		if e.Lines != "" {
			fmt.Fprintf(body, ":%s", e.Lines)
		}
		fmt.Fprintf(body, " — %s\n", strings.Join(strings.Fields(e.Title), " "))
	}
	return body.String()
}

// Rejudged reads a model's verdicts into the ones that can be acted on, by the earlier finding's id.
//
// `answered` is the report as the model wrote it and `settled` the one that is shown, after
// grounding, calibration and verification. The difference matters for one case: an earlier finding
// the model restated and a later step then threw out. Its "persists" is the claim that was just
// refuted, so it is not carried — and the finding is then reconciled as it would have been with
// no verdict at all.
//
// Lenient everywhere else, because a verdict is optional help: an id nobody asked about, a status
// outside the two, a second verdict for the same finding — each is ignored, never an error.
func Rejudged(answered, settled Report, level Level, earlier []Earlier) map[string]PreviousVerdict {
	verdicts := make(map[string]PreviousVerdict, len(answered.Previous))
	if len(earlier) == 0 {
		return verdicts
	}

	asked := make(map[string]Earlier, len(earlier))
	for _, e := range earlier {
		asked[e.ID] = e
	}

	for _, verdict := range answered.Previous {
		id := strings.TrimSpace(verdict.ID)
		subject, known := asked[id]
		if _, seen := verdicts[id]; !known || seen {
			continue
		}
		switch verdict.Status {
		case StatusResolved:
		case StatusPersists:
			if restates(answered.Findings, subject) && !shows(settled, level, subject) {
				continue
			}
		default:
			continue
		}
		verdict.ID = id
		verdicts[id] = verdict
	}
	return verdicts
}

func restates(findings []Finding, subject Earlier) bool {
	for _, finding := range findings {
		if sameFinding(finding, subject) {
			return true
		}
	}
	return false
}

func shows(settled Report, level Level, subject Earlier) bool {
	for _, finding := range settled.Findings {
		if sameFinding(finding, subject) && level.keeps(finding) {
			return true
		}
	}
	return false
}

// sameFinding is the identity a re-review reconciles on: the category, and the file with the
// decorations a model adds to a path forgiven.
func sameFinding(finding Finding, subject Earlier) bool {
	if !strings.EqualFold(strings.TrimSpace(finding.Category), strings.TrimSpace(subject.Category)) {
		return false
	}
	a, b := barePath(finding.File), barePath(subject.File)
	if a == "" || b == "" {
		return a == b
	}
	return a == b || strings.HasSuffix(a, "/"+b) || strings.HasSuffix(b, "/"+a)
}

func barePath(path string) string {
	path = strings.ToLower(strings.Trim(strings.TrimSpace(path), "`"))
	path = strings.TrimPrefix(path, "./")
	return strings.TrimPrefix(path, "/")
}

// rereviewSchema is the review schema with the `previous` list added. Built from the review schema
// rather than kept as a third file, so the two cannot drift: a field added to a finding is in both.
var rereviewSchema = sync.OnceValue(func() string {
	var schema map[string]any
	if err := json.Unmarshal([]byte(reviewSchema), &schema); err != nil {
		// The review schema is embedded and covered by its own test; unreadable means a broken
		// build, and the plain schema is the answer that still reviews.
		return reviewSchema
	}
	properties, _ := schema["properties"].(map[string]any)
	required, _ := schema["required"].([]any)
	if properties == nil {
		return reviewSchema
	}

	properties["previous"] = map[string]any{
		"type":        "array",
		"description": "One entry for every id listed under PREVIOUS FINDINGS STILL OPEN.",
		"items": map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []any{"id", "status", "reason"},
			"properties": map[string]any{
				"id":     map[string]any{"type": "string", "description": "The id as listed, e.g. F-003."},
				"status": map[string]any{"type": "string", "enum": []any{StatusPersists, StatusResolved}},
				"reason": map[string]any{"type": "string", "description": "One sentence citing file and line. In Spanish."},
			},
		},
	}
	schema["required"] = append(required, "previous")

	encoded, err := json.MarshalIndent(schema, "", "  ")
	if err != nil {
		return reviewSchema
	}
	return string(encoded)
})
