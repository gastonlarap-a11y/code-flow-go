package ai

import (
	"context"
	"fmt"
	"strings"

	"github.com/gastonlarap-a11y/code-flow/backend/findings"
)

// Structured review answers (AI-060).
//
// The three judging operations — a pull-request review, an analysis of local changes, a ticket
// review — used to ask the model to write the review's markdown itself: ratings, gate, emoji,
// numbering, order, labels with accents. A model drifts on exactly those, and every drift
// degraded silently to "no findings" in a parser. Now the model answers JSON held to a schema, the
// answer is validated, a broken one is sent back with the list of what broke (twice at most), and
// `findings.Render` writes the markdown every reader already understands.

// The values of the `review_output_mode` setting.
const (
	settingReviewOutputMode = "review_output_mode"
	// OutputModeLegacy asks the model for the markdown directly, as every version before 3.15 did.
	// The kill switch: a team that finds structured answers worse goes back without a release.
	OutputModeLegacy = "legacy"
)

// maxRepairRounds is how many times a broken answer is sent back. Each round is a whole new run
// over the same payload, so more than two costs more than the occasional raw answer it saves.
const maxRepairRounds = 2

// maxRepairQuote caps how much of the broken answer a repair round quotes back.
const maxRepairQuote = 30_000

// StructuredReviews reports whether judging operations ask for JSON (the default) or markdown.
func (r Router) StructuredReviews(ctx context.Context) bool {
	return !strings.EqualFold(r.setting(ctx, settingReviewOutputMode), OutputModeLegacy)
}

// CarriesOwnOutputFormat reports whether a stored standard still spells out the markdown output
// format itself — every customised standard written before 3.15. Such a standard keeps the
// markdown path it was written for: appending a JSON contract after it would leave the model with
// two contradictory formats. Detected by structure rather than by digest, so a standard whose
// lenses someone edited is recognised as well as one nobody touched.
func CarriesOwnOutputFormat(template string) bool {
	return strings.Contains(template, "📈 CALIDAD") || strings.Contains(template, "VEREDICTO DE COBERTURA")
}

// judgingPrompt composes the prompt of a judging run: the standard, the level directive when there
// is one, then the output contract the run will be held to. Structured is false when the answer is
// markdown to be stored as it comes.
func (o Operations) judgingPrompt(ctx context.Context, template, directive string, kind findings.Kind) (prompt string, structured bool) {
	parts := []string{strings.TrimRight(template, "\n")}
	if directive != "" {
		parts = append(parts, strings.TrimRight(directive, "\n"))
	}

	// Last of the instructions, so it overrides the language any of them names (REVIEW-053); the
	// schema, which is not an instruction, still closes a structured prompt.
	language := LanguageDirective(o.router.ReviewLanguage(ctx))

	switch {
	case CarriesOwnOutputFormat(template):
		// The standard brings its own format; nothing is added to it but the language.
		if language != "" {
			parts = append(parts, language)
		}
	case !o.router.StructuredReviews(ctx):
		parts = append(parts, Prompt(PromptOutputFindingsMarkdown))
		if kind == findings.KindTicket {
			parts = append(parts, Prompt(PromptOutputTicketMarkdown))
		}
		if language != "" {
			parts = append(parts, language)
		}
	default:
		contract := Prompt(PromptOutputFindingsJSON)
		switch kind {
		case findings.KindTicket:
			contract += Prompt(PromptOutputTicketJSON)
		case findings.KindRereview:
			contract += Prompt(PromptOutputPreviousJSON)
		case findings.KindReview:
		}
		parts = append(parts, contract)
		if language != "" {
			parts = append(parts, language)
		}
		parts = append(parts, "JSON SCHEMA:\n"+findings.Schema(kind))
		structured = true
	}
	return strings.Join(parts, "\n\n"), structured
}

// judging is how one judging run's answer is read: whether it is JSON at all, which schema it is
// held to, which bar its findings must clear, and the code they are checked against.
type judging struct {
	structured bool
	kind       findings.Kind
	level      findings.Level
	// sources is nil for a run with no parsed diff to check against; grounding is then skipped.
	sources findings.Sources
	// calibration raises the bar of the categories the repository keeps dismissing (REVIEW-043).
	calibration findings.Calibration
	// detected are the findings read off the change in code, joined to the answer (REVIEW-044).
	detected findings.Detected
	// earlier are the open findings of the previous review this answer gives a verdict on
	// (REVIEW-045). Empty for a first review.
	earlier []findings.Earlier
	// verify puts the serious findings to a second reviewer (REVIEW-042). Only a pull-request
	// review asks for it.
	verify bool
	// explorable says the run has a checkout, which is what lets the verifier open a file.
	explorable bool
}

// runJudging runs one judging invocation and, when it was asked for JSON, validates, repairs,
// grounds and renders the answer. The Result's Text is always markdown the parsers read.
func (o Operations) runJudging(ctx context.Context, runID string, config Config, inv Invocation, how judging) (Result, error) {
	if !how.structured {
		return o.invokeWith(ctx, runID, config, inv, true)
	}
	result, report, readable, err := o.answer(ctx, runID, config, inv, how.kind)
	if err != nil || !readable {
		// Never JSON: shown as it came, with `result.Text` untouched.
		return result, err
	}

	settled, verifying, err := o.settle(ctx, runID, config, inv, report, how)
	if err != nil {
		return Result{}, err
	}
	result.Text = findings.Render(settled, how.level, how.kind)
	result.Previous = findings.Rejudged(report, settled, how.level, how.earlier)
	result.Trace = append(result.Trace, verifying...)
	return result, nil
}

// answer runs one structured invocation and reads its report, sending a broken answer back with
// what broke until it decodes or the rounds run out. Readable is false when it never became JSON:
// the result then carries the text as it came.
//
// Separate from what is done with the report, because a review made in parts (REVIEW-050) reads
// several answers before it settles any of them.
func (o Operations) answer(ctx context.Context, runID string, config Config, inv Invocation, kind findings.Kind) (result Result, report findings.Report, readable bool, err error) {
	// The engine's own structured output where it has one (AI-061): Claude and Codex then answer
	// the object and nothing else, which spares most repair rounds.
	inv.OutputSchema = findings.Schema(kind)
	result, err = o.invokeStructured(ctx, runID, config, inv)
	if err != nil {
		return result, findings.Report{}, false, err
	}

	trace := result.Trace
	for round := 1; ; round++ {
		report, problems := findings.Decode(result.Text, kind)
		if len(problems) == 0 || round > maxRepairRounds {
			readable := true
			if len(problems) > 0 {
				report, readable = o.giveUp(runID, report, problems)
			}
			result.Trace = trace
			return result, report, readable, nil
		}
		if err := ctx.Err(); err != nil {
			return Result{}, findings.Report{}, false, err
		}

		o.runs.Note(runID, fmt.Sprintf(
			"CodeFlow: la respuesta no cumple el formato (%d problema(s)); reparación %d/%d…",
			len(problems), round, maxRepairRounds))

		// A fresh run with the broken answer and its problems on stdin, after the original
		// payload — not a resumed session: not every engine has one, and a fresh run cannot carry
		// a half-finished thought from the last.
		repair := inv
		repair.StdinContent = inv.StdinContent + "\n\n" + repairBrief(result.Text, problems)
		next, err := o.invokeWith(ctx, runID, config, repair, true)
		if err != nil {
			return Result{}, findings.Report{}, false, err
		}
		trace = append(trace, next.Trace...)
		result = next
	}
}

// giveUp is what is left after the last repair failed: the valid part of the report when there is
// one. Readable is false when there is none — the answer never decoded, and the caller shows it as
// it came. Never an error — the model did review the change, and a person can still read what it
// said.
func (o Operations) giveUp(runID string, report findings.Report, problems []string) (salvaged findings.Report, readable bool) {
	if strings.TrimSpace(report.Reviewed) == "" && len(report.Findings) == 0 && len(report.Criteria) == 0 {
		o.runs.Note(runID, fmt.Sprintf(
			"CodeFlow: la respuesta no es JSON válido tras %d reparaciones; se muestra tal cual.", maxRepairRounds))
		return findings.Report{}, false
	}
	salvaged, dropped := findings.Salvage(report)
	o.runs.Note(runID, fmt.Sprintf(
		"CodeFlow: tras %d reparaciones quedan %d problema(s); se descartan %d elemento(s) inválido(s).",
		maxRepairRounds, len(problems), dropped))
	if dropped > 0 {
		salvaged.Notes = append(salvaged.Notes, fmt.Sprintf(
			"%d elemento(s) de la respuesta no cumplían el formato y se descartaron.", dropped))
	}
	return salvaged, true
}

// settle turns a readable report into the one that is shown: grounded against the code it names
// (REVIEW-041), joined by what the change itself shows (REVIEW-044), held to the repository's
// record (REVIEW-043), and its serious findings put to a second reviewer (REVIEW-042).
//
// The order is the design. Grounding first, because it is free and a finding it drops is one the
// verifier is not paid to read. Verification last, on what survived and will clear the level's
// bar. The caller renders afterwards, so the ratings, the gate and the numbering describe what is
// actually shown. What each step did is said twice: in the report's notes for whoever reads the
// review, and in the run's log for whoever watches it happen.
//
// The only error is a cancellation. A verifier that fails leaves the findings as they were.
func (o Operations) settle(ctx context.Context, runID string, config Config, inv Invocation, report findings.Report, how judging) (settled findings.Report, trace []string, err error) {
	report, grounding := findings.Ground(report, how.sources, how.level)
	report.Notes = append(report.Notes, grounding.Notes()...)
	if summary := grounding.Summary(); summary != "" {
		o.runs.Note(runID, summary)
	}

	// What the change itself shows joins here: after grounding, which has nothing to check in a
	// finding that was read off the line it names, and before everything that decides what is shown.
	report = findings.Merge(report, how.detected)
	if summary := findings.DetectedSummary(how.detected); summary != "" {
		o.runs.Note(runID, summary)
	}

	// The repository's own record next: free as well, and what it leaves out is not verified either.
	report, uncalibrated := findings.Calibrate(report, how.calibration)
	if note := findings.CalibrationNote(uncalibrated); note != "" {
		report.Notes = append(report.Notes, note)
		o.runs.Note(runID, fmt.Sprintf("CodeFlow: historial de descartes — %d hallazgo(s) bajo el listón del repositorio.", len(uncalibrated)))
	}

	if how.verify {
		report, trace, err = o.verify(ctx, runID, config, inv, report, how)
		if err != nil {
			return findings.Report{}, nil, err
		}
	}
	return report, trace, nil
}

// rejectedTheSchemaFlag reports whether a CLI refused the structured-output flag itself — Claude's
// `unknown option '--json-schema'`, Codex's `unexpected argument '--output-schema'`. Matched on
// text because a CLI's argument error is a line of English on stderr and nothing more; the flag
// names are specific enough that no other failure carries them.
func rejectedTheSchemaFlag(err error) bool {
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "--json-schema") || strings.Contains(message, "--output-schema")
}

// repairBrief tells the model what was wrong with its last answer.
func repairBrief(previous string, problems []string) string {
	brief := &strings.Builder{}
	brief.WriteString("YOUR PREVIOUS ANSWER WAS REJECTED. It broke these rules:\n")
	for _, problem := range problems {
		fmt.Fprintf(brief, "- %s\n", problem)
	}
	brief.WriteString("\nYOUR PREVIOUS ANSWER:\n")
	brief.WriteString(truncateMarked(previous, maxRepairQuote))
	brief.WriteString("\n\nAnswer again with the corrected JSON object only. Keep every finding that was right; fix only what the list names.")
	return brief.String()
}
