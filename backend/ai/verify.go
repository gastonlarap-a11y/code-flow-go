package ai

import (
	"context"
	"fmt"
	"strings"

	"github.com/gastonlarap-a11y/code-flow/backend/findings"
)

// The verification pass of a pull-request review (REVIEW-042).
//
// One more model run, after the review's own: the serious findings and the code they are about,
// handed to a reviewer whose brief is to disprove them. `backend/findings/verify.go` decides which
// findings, what is read and what a verdict does; this file is the run itself — which engine, what
// it may reach for, and what happens when it fails.

const (
	// TaskReviewVerify is the `{task}` of the verifier's two settings keys, `ai_provider_review_verify`
	// and `{provider}_review_verify_model`. Deliberately not in AllTasks: that list is the Settings
	// screen's rows, and this one inherits from `review` rather than from the global default.
	TaskReviewVerify Task = "review_verify"

	settingReviewVerification = "review_verification"
	// VerificationOff turns the pass off — the kill switch, without a release.
	VerificationOff = "off"
)

// The one line of the verifier's brief that depends on the run: whether it can open a file.
const (
	verifierMayRead = "Read the code you were given first. Open another file only when that code cannot settle the question — to follow a callee, a caller or a type."
	verifierCannot  = "You cannot open files: judge from the code you were given, and when it cannot settle the question the finding is `confirmed`."
)

// VerifiesReviews reports whether a review's serious findings get the second look (the default).
func (r Router) VerifiesReviews(ctx context.Context) bool {
	return !strings.EqualFold(r.setting(ctx, settingReviewVerification), VerificationOff)
}

// VerifierConfig resolves the engine the verifier runs on.
//
// It inherits from the review that produced the findings, not from the global default: a review
// routed to one engine for one run — by an agent, or by its own task row — is verified there
// unless someone has said otherwise. Saying otherwise is the point of the two keys: a second
// opinion from a different model catches what the first one's habits hide, and a cheaper one makes
// the pass cost a fraction of the review.
func (r Router) VerifierConfig(ctx context.Context, review Config) Config {
	verifier := review

	if provider := r.setting(ctx, "ai_provider_"+string(TaskReviewVerify)); provider != "" && provider != review.Provider {
		// Another provider entirely: its own binary and its own base model.
		verifier = r.resolveFor(ctx, provider, TaskReviewVerify, "")
	}
	if model := ModelID(r.setting(ctx, verifier.Provider+"_"+string(TaskReviewVerify)+"_model")); model != "" {
		verifier.Model = model
	}
	return verifier
}

// verifierPrompt is the brief, the reading rule for this run, and the schema the answer is held to.
//
// language is the code its reasons are written in; they are shown beside the findings, so they
// follow the review's (REVIEW-053).
func verifierPrompt(explorable bool, language string) string {
	reading := verifierCannot
	if explorable {
		reading = verifierMayRead
	}
	brief := strings.TrimRight(strings.ReplaceAll(Prompt(PromptReviewVerifier), "{{READING}}", reading), "\n")
	if directive := LanguageDirective(language); directive != "" {
		brief += "\n\n" + directive
	}
	return brief + "\n\nJSON SCHEMA:\n" + findings.VerifySchema()
}

// verify puts a report's serious findings to the second reviewer and answers what stands.
//
// It never fails a review. The findings are already validated and grounded; a verifier that errors,
// times out or answers nonsense has told us nothing about them, so they are shown as they were and
// the log says the pass did not happen. The one error is the user's own cancellation, which ends
// the operation like anywhere else.
func (o Operations) verify(ctx context.Context, runID string, review Config, inv Invocation, report findings.Report, how judging) (findings.Report, []string, error) {
	contract, bounded := how.level.Contract()
	if !bounded || !o.router.VerifiesReviews(ctx) {
		return report, nil, nil
	}
	picks := contract.Candidates(how.level, report)
	if len(picks) == 0 {
		return report, nil, nil
	}
	if err := ctx.Err(); err != nil {
		return report, nil, err
	}

	o.runs.Note(runID, fmt.Sprintf("CodeFlow: verificando %d hallazgo(s) grave(s) contra el código…", len(picks)))

	config := o.router.VerifierConfig(ctx, review)
	// Reading tools where there is something to read, none where there is not — never the engine's
	// own defaults: this run judges claims it has been handed, it does not explore.
	config.AllowedTools = []string{}
	if how.explorable {
		config.AllowedTools = append([]string(nil), defaultJudgingTools...)
	}

	result, err := o.invokeStructured(ctx, runID, config, Invocation{
		Prompt:       verifierPrompt(how.explorable, o.router.ReviewLanguage(ctx)),
		StdinContent: findings.VerificationPayload(report, picks, how.sources),
		WorkingDir:   inv.WorkingDir,
		ReadOnly:     true,
		OutputSchema: findings.VerifySchema(),
	})
	if err != nil {
		if ctx.Err() != nil {
			return report, nil, ctx.Err()
		}
		o.runs.Note(runID, fmt.Sprintf(
			"CodeFlow: la verificación no se completó (%s); los hallazgos se muestran sin verificar.", firstLine(err.Error())))
		return report, nil, nil
	}

	verdicts, err := findings.DecodeVerdicts(result.Text)
	if err != nil {
		o.runs.Note(runID, "CodeFlow: la verificación no devolvió veredictos legibles; los hallazgos se muestran sin verificar.")
		return report, result.Trace, nil
	}

	report, verification := findings.ApplyVerdicts(report, picks, verdicts)
	report.Notes = append(report.Notes, verification.Notes()...)
	o.runs.Note(runID, verification.Summary())
	return report, result.Trace, nil
}

// invokeStructured runs one invocation that carries an output schema, repeating it without the
// schema flag for a CLI too old to know it (AI-061). The prompt still states the contract, and the
// answer is validated either way.
func (o Operations) invokeStructured(ctx context.Context, runID string, config Config, inv Invocation) (Result, error) {
	result, err := o.invokeWith(ctx, runID, config, inv, true)
	if err != nil && rejectedTheSchemaFlag(err) && ctx.Err() == nil {
		o.runs.Note(runID, "CodeFlow: el motor no acepta el esquema de salida; se repite sin él.")
		inv.OutputSchema = ""
		result, err = o.invokeWith(ctx, runID, config, inv, true)
	}
	return result, err
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return line
}
