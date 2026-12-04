package ai

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/gastonlarap-a11y/code-flow/backend/findings"
	"github.com/gastonlarap-a11y/code-flow/backend/shared/safego"
)

// A review made in parts (REVIEW-050).
//
// One model call over a large pull request reads the first files well and the last ones badly, and
// past the prompt's budget it does not read them at all. So a large change is split: several
// reviewers each read a few files, side by side, and one more reads across them — what a changed
// declaration means for the code that uses it, which no reviewer of a single part can see.
//
// Everything after the answers is the single review's own path, run once over all of them: the
// findings are joined in code, then grounded, calibrated and verified together (`settle`), so a
// finding is held to the same bar whichever reviewer wrote it.

// reviewWorkers is how many reviewers of one review run at a time. Four: enough that an eight-part
// review takes two rounds, few enough that one review does not exhaust a subscription's rate limit
// or the machine — every reviewer is a CLI process with its own runtime.
const reviewWorkers = 4

// crossFileLabel names the pass that reads across the parts, where a part is named.
const crossFileLabel = "entre archivos"

// ReviewPart is the share of a pull request one reviewer reads.
type ReviewPart struct {
	// Label says what it holds, for the log and the report — "backend/ai (5 archivos)".
	Label string
	// Files are the paths in this part, as the diff names them.
	Files []string
	// Diff and CodeContext are this part's own, shaped as a whole review's are.
	Diff        string
	CodeContext string
}

// reviewJob is one reviewer's work, and what came of it.
type reviewJob struct {
	label  string
	config Config
	inv    Invocation
	kind   findings.Kind
}

// reviewInParts runs the reviewers and settles what they found as one review.
func (o Operations) reviewInParts(ctx context.Context, runID string, request ReviewRequest, config Config, template string) (Result, error) {
	// The operation itself is registered for as long as it lasts, so stopping it reaches a reviewer
	// that has not started yet: a run that joins a stopped operation is born stopped.
	var hold *Run
	if runID != "" && o.runs != nil {
		hold = o.runs.Begin(runID, false)
		defer o.runs.End(hold)
	}
	stopped := func() error {
		if hold != nil {
			if reason := hold.StopReason(); reason != "" {
				// A sentinel, at position 0 and unwrapped: the renderer matches it.
				return errors.New(reason)
			}
		}
		return ctx.Err()
	}

	crossFile := strings.TrimSpace(request.Outline) != ""
	jobs := o.partJobs(ctx, request, config, template, crossFile)
	if crossFile {
		jobs = append(jobs, o.crossFileJob(ctx, request, config))
	}
	o.runs.Note(runID, fmt.Sprintf(
		"CodeFlow: revisión por partes — %d parte(s)%s, %d a la vez.",
		len(request.Parts), crossFileSuffix(crossFile), min(reviewWorkers, len(jobs))))

	parts, traces := o.runJobs(ctx, runID, jobs, stopped)
	if err := stopped(); err != nil {
		return Result{}, err
	}
	if failure := allFailed(parts[:len(request.Parts)]); failure != "" {
		// Nobody read the change. The cross-file pass alone is not a review of it.
		return Result{}, errors.New(failure)
	}

	kind := findings.KindReview
	if len(request.Earlier) > 0 {
		kind = findings.KindRereview
	}
	answered := findings.Consolidate(parts)
	settled, verifying, err := o.settle(ctx, runID, config, Invocation{WorkingDir: request.WorkingDir}, answered, judging{
		structured:  true,
		kind:        kind,
		earlier:     request.Earlier,
		level:       findings.ParseLevel(request.Level),
		sources:     request.Sources,
		calibration: request.Calibration,
		detected:    request.Detected,
		verify:      true,
		explorable:  request.Explorable,
	})
	if err != nil {
		return Result{}, err
	}

	level := findings.ParseLevel(request.Level)
	return Result{
		Text:     findings.Render(settled, level, kind),
		Previous: findings.Rejudged(answered, settled, level, request.Earlier),
		Trace:    append(traces, verifying...),
	}, nil
}

func crossFileSuffix(crossFile bool) string {
	if crossFile {
		return " y una pasada entre archivos"
	}
	return ""
}

// partJobs is one reviewer per part: the workspace's standard at the review's level, told which
// files are its own, over a payload that holds only them.
func (o Operations) partJobs(ctx context.Context, request ReviewRequest, config Config, template string, crossFile bool) []reviewJob {
	jobs := make([]reviewJob, 0, len(request.Parts)+1)
	for i, part := range request.Parts {
		own := request
		own.Diff, own.CodeContext, own.Outline, own.Parts = part.Diff, part.CodeContext, "", nil
		// Each reviewer answers for the earlier findings in its own files, and is told only what
		// the scan already reports there.
		own.Earlier = slices.DeleteFunc(slices.Clone(request.Earlier), func(e findings.Earlier) bool {
			return !slices.Contains(part.Files, e.File)
		})
		own.Detected.Findings = slices.DeleteFunc(slices.Clone(request.Detected.Findings), func(f findings.Finding) bool {
			return !slices.Contains(part.Files, f.File)
		})

		kind := findings.KindReview
		if len(own.Earlier) > 0 {
			kind = findings.KindRereview
		}
		directive := ReviewLevelDirective(request.Level, request.Explorable) + "\n\n" +
			workerDirective(i+1, len(request.Parts), part.Files, crossFile)
		prompt, _ := o.judgingPrompt(ctx, template, directive, kind)

		jobs = append(jobs, reviewJob{
			label:  part.Label,
			config: config,
			kind:   kind,
			inv: Invocation{
				Prompt:       prompt,
				StdinContent: reviewPayload(own),
				WorkingDir:   request.WorkingDir,
				MCPConfig:    request.MCPConfig,
				ReadOnly:     true,
			},
		})
	}
	return jobs
}

// What a part's reviewer is told about the effect of its files on code outside them. With a
// reviewer reading across the parts, that effect is that reviewer's: it is handed every use, and
// the first real review in parts reported one changed signature twice — once by each, under two
// category names, so nothing could tell they were one finding. Without one, it is the part's own
// reviewer or nobody.
const (
	outsideIsAnothers = "What a change in your files does to code OUTSIDE them — a caller of a signature you changed, a consumer of a format — is not yours to report: the reviewer that reads across the parts is given every use of it and reports it. Report only what is wrong inside your files."
	outsideIsYours    = "Nobody reads across the parts in this review. If a change in your files breaks what uses it elsewhere — a signature, a format, a contract — report it, on the declaration that changed."
)

func workerDirective(part, parts int, files []string, crossFile bool) string {
	list := &strings.Builder{}
	for _, file := range files {
		fmt.Fprintf(list, "- %s\n", file)
	}
	outside := outsideIsYours
	if crossFile {
		outside = outsideIsAnothers
	}
	return strings.NewReplacer(
		"{{PART}}", strconv.Itoa(part),
		"{{PARTS}}", strconv.Itoa(parts),
		"{{FILES}}", strings.TrimRight(list.String(), "\n"),
		"{{OUTSIDE}}", outside,
	).Replace(Prompt(PromptReviewWorker))
}

// crossFileJob is the reviewer that reads across the parts. It gets the changed declarations and
// who uses them, never the diff, and — unlike a part's reviewer at `completo` — it can open files:
// its whole question is about code the change did not touch.
func (o Operations) crossFileJob(ctx context.Context, request ReviewRequest, config Config) reviewJob {
	contract, _ := findings.ParseLevel(request.Level).Contract()
	brief := strings.NewReplacer(
		"{{REPORTED}}", contract.Reported(),
		"{{IGNORED}}", contract.Ignored(),
	).Replace(Prompt(PromptReviewCrossFile))
	prompt, _ := o.judgingPrompt(ctx, brief, "", findings.KindReview)

	config.AllowedTools = []string{}
	if request.Explorable {
		config.AllowedTools = append([]string(nil), defaultJudgingTools...)
	}
	return reviewJob{
		label:  crossFileLabel,
		config: config,
		kind:   findings.KindReview,
		inv: Invocation{
			Prompt:       prompt,
			StdinContent: crossFilePayload(request),
			WorkingDir:   request.WorkingDir,
			ReadOnly:     true,
		},
	}
}

// crossFilePayload is what the cross-file reviewer reads on stdin: what the change claims to be,
// the standing instructions, the files it touches and the declarations it changes.
func crossFilePayload(request ReviewRequest) string {
	payload := &strings.Builder{}
	fmt.Fprintf(payload, "PR TITLE: %s\n", request.Title)
	description := strings.TrimSpace(request.Description)
	if description == "" {
		description = "(no description)"
	}
	fmt.Fprintf(payload, "PR DESCRIPTION: %s\n", description)

	if block := renderContexts(request.Contexts); block != "" {
		payload.WriteString("\nPROJECT REVIEW CONTEXT:\n")
		payload.WriteString(block)
	}

	payload.WriteString("\nCHANGED FILES:\n")
	for _, part := range request.Parts {
		for _, file := range part.Files {
			fmt.Fprintf(payload, "- %s\n", file)
		}
	}

	payload.WriteString("\nCHANGED DECLARATIONS:\n")
	payload.WriteString(strings.TrimSpace(request.Outline))
	payload.WriteString("\n")
	return payload.String()
}

// runJobs runs the reviewers, a few at a time, and answers one part per job in the jobs' order.
//
// A reviewer that fails costs the review its part and nothing else: the part is named as unread.
// Only a stop ends the others — no new reviewer starts after one, and those running are stopped by
// the registry, which holds them all under the one id.
func (o Operations) runJobs(ctx context.Context, runID string, jobs []reviewJob, stopped func() error) ([]findings.Part, []string) {
	parts := make([]findings.Part, len(jobs))
	traces := make([][]string, len(jobs))

	var done sync.WaitGroup
	slots := make(chan struct{}, reviewWorkers)
	for i, job := range jobs {
		done.Add(1)
		safego.Go("review-part", func() {
			defer done.Done()
			slots <- struct{}{}
			defer func() { <-slots }()

			parts[i] = findings.Part{Label: job.label}
			if err := stopped(); err != nil {
				parts[i].Failed = firstLine(err.Error())
				return
			}

			o.runs.Note(runID, fmt.Sprintf("CodeFlow: parte «%s» — en revisión…", job.label))
			result, report, readable, err := o.answer(ctx, runID, job.config, job.inv, job.kind)
			traces[i] = result.Trace
			switch {
			case err != nil:
				parts[i].Failed = firstLine(err.Error())
			case !readable:
				parts[i].Failed = "la respuesta no fue JSON legible"
			default:
				parts[i].Report = report
			}

			if parts[i].Failed != "" {
				o.runs.Note(runID, fmt.Sprintf("CodeFlow: parte «%s» — no se completó (%s).", job.label, parts[i].Failed))
				return
			}
			o.runs.Note(runID, fmt.Sprintf("CodeFlow: parte «%s» — lista, %d hallazgo(s).", job.label, len(report.Findings)))
		})
	}
	done.Wait()

	return parts, slices.Concat(traces...)
}

// allFailed is the first failure when no part was read, or "" when at least one was.
func allFailed(parts []findings.Part) string {
	for _, part := range parts {
		if part.Failed == "" {
			return ""
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return parts[0].Failed
}
