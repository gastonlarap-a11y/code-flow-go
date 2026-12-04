package findings

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// Level is a review depth: which findings are worth showing. The model is told the same bar, but
// the bar is applied here, so it holds whatever the model did.
type Level string

const (
	LevelBasico   Level = "basico"
	LevelCompleto Level = "completo"
	LevelUltra    Level = "ultra"
	// LevelAll keeps everything: the analysis of local changes has no depth selector.
	LevelAll Level = ""
)

// ParseLevel reads the renderer's level string the way ReviewLevelDirective does: anything it does
// not recognise is `completo`, never an error.
func ParseLevel(level string) Level {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "basico", "básico":
		return LevelBasico
	case "ultra":
		return LevelUltra
	default:
		return LevelCompleto
	}
}

// severityRank orders the five severities, worst first.
func severityRank(severity string) int {
	if i := slices.Index(Severities, severity); i >= 0 {
		return i
	}
	return len(Severities)
}

var severityEmoji = map[string]string{
	"Blocker": "🔴", "Crítico": "🚨", "Mayor": "🟠", "Menor": "🟡", "Info": "🔵",
}

// grade is the A–E rating of one dimension, from the worst finding in it.
func grade(findings []Finding, types ...string) string {
	worst := ""
	for _, f := range findings {
		if !slices.Contains(types, f.Type) {
			continue
		}
		if worst == "" || severityRank(f.Severity) < severityRank(worst) {
			worst = f.Severity
		}
	}
	switch worst {
	case "Blocker":
		return "E"
	case "Crítico":
		return "D"
	case "Mayor":
		return "C"
	case "Menor":
		return "B"
	default:
		// No finding, or only `Info`: a nitpick never moves a rating.
		return "A"
	}
}

// Render writes the markdown every reader of a review understands (XLANG-001, XLANG-016).
//
// Ratings, gate, the level's bar, order and numbering are computed here — rules, not judgements —
// so a model can no longer number in one order and sort in another, or pass a gate its own
// findings fail.
func Render(report Report, level Level, kind Kind) string {
	kept := make([]Finding, 0, len(report.Findings))
	for _, f := range report.Findings {
		if level.keeps(f) {
			kept = append(kept, f)
		}
	}
	dropped := len(report.Findings) - len(kept)

	// Worst first; within a severity the surest first; then where it is, so two runs over the
	// same answer number it the same way.
	slices.SortStableFunc(kept, func(a, b Finding) int {
		return cmp.Or(
			cmp.Compare(severityRank(a.Severity), severityRank(b.Severity)),
			cmp.Compare(b.Confidence, a.Confidence),
			cmp.Compare(a.File, b.File),
			cmp.Compare(lineOf(a.LineStart), lineOf(b.LineStart)),
		)
	})

	out := &strings.Builder{}
	fmt.Fprintf(out, "📈 CALIDAD: Fiabilidad=%s Seguridad=%s Mantenibilidad=%s\n",
		grade(kept, "Bug"), grade(kept, "Vulnerabilidad", "Security Hotspot"), grade(kept, "Code Smell"))
	gate := "PASSED"
	if slices.ContainsFunc(kept, func(f Finding) bool { return f.Severity == "Blocker" || f.Severity == "Crítico" }) {
		gate = "FAILED"
	}
	fmt.Fprintf(out, "🚦 Quality Gate: %s\n\n", gate)

	if len(kept) == 0 {
		fmt.Fprintf(out, "✅ %s\n\n", strings.TrimSpace(report.Reviewed))
	}
	for i, f := range kept {
		renderFinding(out, i+1, f)
	}

	notes := slices.Clone(report.Notes)
	if dropped > 0 && level != LevelAll {
		notes = append(notes, fmt.Sprintf(
			"%d hallazgo(s) quedaron por debajo del umbral del nivel «%s» y no se muestran.", dropped, level))
	}
	renderList(out, "## 👍 Lo que está bien", report.Good)
	renderList(out, "## 🗒️ Notas", notes)

	if kind == KindTicket {
		renderTicket(out, report)
	}
	return strings.TrimRight(out.String(), "\n") + "\n"
}

func renderFinding(out *strings.Builder, n int, f Finding) {
	fmt.Fprintf(out, "### %s [%s · %s] %s · F-%03d\n\n", severityEmoji[f.Severity], f.Severity, f.Type, f.Category, n)
	fmt.Fprintf(out, "%s\n\n", oneLine(f.Title))
	fmt.Fprintf(out, "📍 Ubicación: %s\n\n", location(f.File, f.LineStart, f.LineEnd))
	fmt.Fprintf(out, "💭 Por qué: %s\n\n", oneLine(f.Why))
	fmt.Fprintf(out, "💡 Sugerencia: %s\n\n", oneLine(f.Suggestion))
	// A vetted replacement goes where the example goes, under the fence language a host reads as
	// "this text replaces the commented lines" (REVIEW-048). The markdown contract is unchanged:
	// the example's language was always free text, and every reader already carries it through.
	if f.Replacement != nil {
		code := strings.TrimRight(*f.Replacement, "\n")
		fence := fenceFor(code)
		fmt.Fprintf(out, "🛠️ Ejemplo de solución:\n%s%s\n%s\n%s\n\n", fence, SuggestionLanguage, code, fence)
	} else if f.Example != nil && strings.TrimSpace(f.Example.Code) != "" {
		fence := fenceFor(f.Example.Code)
		fmt.Fprintf(out, "🛠️ Ejemplo de solución:\n%s%s\n%s\n%s\n\n",
			fence, strings.TrimSpace(f.Example.Language), strings.TrimRight(f.Example.Code, "\n"), fence)
	}
	fmt.Fprintf(out, "🎯 Confianza: %d/100\n\n---\n\n", f.Confidence)
}

func renderList(out *strings.Builder, heading string, items []string) {
	written := false
	for _, item := range items {
		item = oneLine(item)
		if item == "" {
			continue
		}
		if !written {
			fmt.Fprintf(out, "%s\n", heading)
			written = true
		}
		fmt.Fprintf(out, "- %s\n", item)
	}
	if written {
		out.WriteString("\n")
	}
}

// renderTicket writes the two acceptance-criteria sections, always and always last (XLANG-016).
func renderTicket(out *strings.Builder, report Report) {
	relevant := report.Relevance == nil || report.Relevance.Relevant

	out.WriteString("## VERIFICACIÓN DE CRITERIOS DE ACEPTACIÓN\n\n")
	// A ticket that does not describe this change is not graded criterion by criterion (WI-026):
	// `cumple` would claim work never aimed at it, `no cumple` would blame someone for another
	// project's requirement.
	if relevant {
		for _, c := range report.Criteria {
			fmt.Fprintf(out, "### %s: %s\n", c.ID, oneLine(c.Text))
			fmt.Fprintf(out, "Veredicto: %s\n", c.Verdict)
			if c.Evidence == nil {
				out.WriteString("Evidencia: sin evidencia en el diff\n")
			} else {
				fmt.Fprintf(out, "Evidencia: %s — %s\n",
					location(c.Evidence.File, c.Evidence.LineStart, c.Evidence.LineEnd), oneLine(c.Evidence.Explanation))
			}
			fmt.Fprintf(out, "🎯 Confianza: %d/100\n\n", c.Confidence)
		}
	}

	out.WriteString("## VEREDICTO DE COBERTURA\n\n")
	relevance, reason := "corresponde", ""
	if report.Relevance != nil {
		reason = oneLine(report.Relevance.Reason)
		if !report.Relevance.Relevant {
			relevance = "no corresponde"
		}
	}
	fmt.Fprintf(out, "Relevancia: %s — %s\n", relevance, reason)
	fmt.Fprintf(out, "Cobertura: %s\n", coverageOf(relevant, report.Criteria))
	notes := CoverageNotes{}
	if report.Coverage != nil {
		notes = *report.Coverage
	}
	fmt.Fprintf(out, "Faltante: %s\n", orNada(notes.Missing))
	fmt.Fprintf(out, "Fuera de alcance: %s\n", orNada(notes.OutOfScope))
	fmt.Fprintf(out, "Resumen: %s\n", oneLine(notes.Summary))
}

// coverageOf is the branch's coverage, computed from the criteria: `completa` only when every one
// is met, `no verificable` when none can be checked or the ticket is not about this change.
func coverageOf(relevant bool, criteria []Criterion) string {
	if !relevant || len(criteria) == 0 {
		return "no verificable"
	}
	allMet, allUnverifiable := true, true
	for _, c := range criteria {
		allMet = allMet && c.Verdict == "cumple"
		allUnverifiable = allUnverifiable && c.Verdict == "no verificable"
	}
	switch {
	case allMet:
		return "completa"
	case allUnverifiable:
		return "no verificable"
	default:
		return "incompleta"
	}
}

// location is `file:start-end`, `file:start` or `file` — plain text, parsed literally.
func location(file string, start, end *int) string {
	file = strings.TrimSpace(file)
	switch {
	case start == nil:
		return file
	case end == nil || *end == *start:
		return fmt.Sprintf("%s:%d", file, *start)
	default:
		return fmt.Sprintf("%s:%d-%d", file, *start, *end)
	}
}

func lineOf(line *int) int {
	if line == nil {
		return 0
	}
	return *line
}

// fenceFor is a backtick fence longer than any run inside the code, so an example that itself
// contains a fence cannot close the block early.
func fenceFor(code string) string {
	longest, run := 0, 0
	for _, r := range code {
		if r == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	return strings.Repeat("`", max(3, longest+1))
}

// oneLine collapses a field the format keeps on one line: a newline inside it would start a line
// a parser reads as something else.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func orNada(s string) string {
	if s = oneLine(s); s == "" {
		return "nada"
	}
	return s
}
