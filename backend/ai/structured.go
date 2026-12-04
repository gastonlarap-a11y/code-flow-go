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

	switch {
	case CarriesOwnOutputFormat(template):
		// The standard brings its own format; nothing is added.
	case !o.router.StructuredReviews(ctx):
		parts = append(parts, Prompt(PromptOutputFindingsMarkdown))
		if kind == findings.KindTicket {
			parts = append(parts, Prompt(PromptOutputTicketMarkdown))
		}
	default:
		contract := Prompt(PromptOutputFindingsJSON)
		if kind == findings.KindTicket {
			contract += Prompt(PromptOutputTicketJSON)
		}
		parts = append(parts, contract, "JSON SCHEMA:\n"+findings.Schema(kind))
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
}

// runJudging runs one judging invocation and, when it was asked for JSON, validates, repairs,
// grounds and renders the answer. The Result's Text is always markdown the parsers read.
func (o Operations) runJudging(ctx context.Context, runID string, config Config, inv Invocation, how judging) (Result, error) {
	if !how.structured {
		return o.invokeWith(ctx, runID, config, inv, true)
	}
	kind := how.kind

	// The engine's own structured output where it has one (AI-061): Claude and Codex then answer
	// the object and nothing else, which spares most repair rounds.
	inv.OutputSchema = findings.Schema(kind)
	result, err := o.invokeWith(ctx, runID, config, inv, true)
	if err != nil && rejectedTheSchemaFlag(err) && ctx.Err() == nil {
		// A CLI older than its schema flag. The prompt still carries the contract and the answer
		// is validated either way, so the run goes on without the flag rather than failing.
		o.runs.Note(runID, "CodeFlow: el motor no acepta el esquema de salida; se repite sin él.")
		inv.OutputSchema = ""
		result, err = o.invokeWith(ctx, runID, config, inv, true)
	}
	if err != nil {
		return result, err
	}

	trace := result.Trace
	for round := 1; ; round++ {
		report, problems := findings.Decode(result.Text, kind)
		if len(problems) == 0 {
			result.Text = o.render(runID, report, how)
			result.Trace = trace
			return result, nil
		}

		if round > maxRepairRounds {
			result.Text = o.giveUp(runID, result.Text, report, problems, how)
			result.Trace = trace
			return result, nil
		}
		if err := ctx.Err(); err != nil {
			return Result{}, err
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
			return Result{}, err
		}
		trace = append(trace, next.Trace...)
		result = next
	}
}

// giveUp is the answer after the last repair failed: the valid part of the report when there is
// one, the raw text otherwise. Never an error — the model did review the change, and a person can
// still read what it said.
func (o Operations) giveUp(runID, raw string, report findings.Report, problems []string, how judging) string {
	if strings.TrimSpace(report.Reviewed) == "" && len(report.Findings) == 0 && len(report.Criteria) == 0 {
		o.runs.Note(runID, fmt.Sprintf(
			"CodeFlow: la respuesta no es JSON válido tras %d reparaciones; se muestra tal cual.", maxRepairRounds))
		return raw
	}
	salvaged, dropped := findings.Salvage(report)
	o.runs.Note(runID, fmt.Sprintf(
		"CodeFlow: tras %d reparaciones quedan %d problema(s); se descartan %d elemento(s) inválido(s).",
		maxRepairRounds, len(problems), dropped))
	if dropped > 0 {
		salvaged.Notes = append(salvaged.Notes, fmt.Sprintf(
			"%d elemento(s) de la respuesta no cumplían el formato y se descartaron.", dropped))
	}
	return o.render(runID, salvaged, how)
}

// render grounds a valid report against the code it names, then writes its markdown (REVIEW-041).
//
// Grounding runs here — after validation, before the level's bar — so that it sees every finding
// the model wrote and the bar is applied to the confidence grounding leaves. What it did is said
// twice: in the report's notes for whoever reads the review, and in the run's log for whoever
// watches it happen.
func (o Operations) render(runID string, report findings.Report, how judging) string {
	report, grounding := findings.Ground(report, how.sources, how.level)
	report.Notes = append(report.Notes, grounding.Notes()...)
	if summary := grounding.Summary(); summary != "" {
		o.runs.Note(runID, summary)
	}
	return findings.Render(report, how.level, how.kind)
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
