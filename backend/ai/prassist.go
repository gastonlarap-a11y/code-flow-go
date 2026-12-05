package ai

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Two turns that help with a pull request without judging it: why its CI failed (REVIEW-054) and a
// draft of an answer to one of its threads (REVIEW-055).
//
// Both run on the review's routing — they are part of reviewing, and a twelfth row in Settings for
// each would be a choice nobody asked to make — and both only read: what they produce is text a
// person decides what to do with.

// FailedCheck is one check that did not pass, with the end of what it printed.
type FailedCheck struct {
	Name string
	// Detail is what the host says about how it ended; "" when it says nothing.
	Detail string
	// Log is the tail of the check's output; "" when the host keeps none that can be read.
	Log string
}

// CIFailureRequest is what diagnosing a pull request's CI needs.
type CIFailureRequest struct {
	Title        string
	SourceBranch string
	TargetBranch string
	// ChangedFiles are the paths the pull request touches, so a failure can be told from the
	// change's own.
	ChangedFiles []string
	Checks       []FailedCheck
	// WorkingDir is the project's checkout, "" when there is none to read.
	WorkingDir string
}

// CIFailure is the diagnosis, in the three parts the prompt asks for.
//
// Raw is the whole answer. The three parts are empty when the model did not keep to the headings:
// the answer is then shown as it came rather than cut at a guess.
type CIFailure struct {
	Failed string `json:"failed"`
	Cause  string `json:"cause"`
	Fix    string `json:"fix"`
	Raw    string `json:"raw"`
}

// ErrNoFailedChecks refuses a diagnosis with nothing to diagnose.
var ErrNoFailedChecks = errors.New("no failed check to analyze")

// The two things a turn can be told about the checkout, filled into `{{READING}}`.
const (
	assistMayRead = "You are in a checkout of the repository, which may be on another branch than the pull request's: open the files a claim depends on before making it, and say so when what you read may not be the pull request's version."
	assistCannot  = "You cannot open any file: work only from what you were given, and say so where that leaves a claim unverified."
)

// assistPrompt fills a brief's two markers.
func assistPrompt(name string, explorable bool, language string) string {
	reading := assistCannot
	if explorable {
		reading = assistMayRead
	}
	return strings.NewReplacer(
		"{{READING}}", reading,
		"{{LANGUAGE}}", LanguageName(language),
	).Replace(Prompt(name))
}

// assistConfig is the review's routing with the tools a reading turn gets: the three readers when
// there is a checkout to read, none otherwise.
func (o Operations) assistConfig(ctx context.Context, workingDir string) Config {
	config := o.router.Resolve(ctx, TaskReview)
	config.AllowedTools = []string{}
	if workingDir != "" {
		config.AllowedTools = []string{"Read", "Grep", "Glob"}
	}
	return config
}

// AnalyzeCIFailure reads why a pull request's checks failed (REVIEW-054).
func (o Operations) AnalyzeCIFailure(ctx context.Context, runID string, request CIFailureRequest) (CIFailure, error) {
	if len(request.Checks) == 0 {
		return CIFailure{}, ErrNoFailedChecks
	}

	payload := &strings.Builder{}
	fmt.Fprintf(payload, "PULL REQUEST: %s\nSOURCE BRANCH: %s\nTARGET BRANCH: %s\n",
		request.Title, request.SourceBranch, request.TargetBranch)
	if len(request.ChangedFiles) > 0 {
		payload.WriteString("\nFILES IT CHANGES:\n")
		for _, path := range request.ChangedFiles {
			fmt.Fprintf(payload, "- %s\n", path)
		}
	}
	for _, check := range request.Checks {
		fmt.Fprintf(payload, "\n════ FAILED CHECK: %s ════\n", check.Name)
		if check.Detail != "" {
			fmt.Fprintf(payload, "THE HOST SAYS: %s\n", check.Detail)
		}
		if strings.TrimSpace(check.Log) == "" {
			payload.WriteString("LOG: not available — the host keeps none that can be read for this check.\n")
			continue
		}
		fmt.Fprintf(payload, "END OF ITS LOG:\n%s\n", check.Log)
	}

	result, err := o.invokeWith(ctx, runID, o.assistConfig(ctx, request.WorkingDir), Invocation{
		Prompt:       assistPrompt(PromptCIFailure, request.WorkingDir != "", o.router.ReviewLanguage(ctx)),
		StdinContent: payload.String(),
		WorkingDir:   request.WorkingDir,
		ReadOnly:     true,
	}, false)
	if err != nil {
		return CIFailure{}, err
	}
	return splitCIFailure(result.Text), nil
}

// The three headings the brief fixes, in order.
const (
	headingFailed = "### FAILED"
	headingCause  = "### CAUSE"
	headingFix    = "### FIX"
)

// splitCIFailure cuts the answer at its three headings. All three, in order, or none: an answer
// with one of them missing is shown whole.
func splitCIFailure(text string) CIFailure {
	raw := strings.TrimSpace(text)
	whole := CIFailure{Raw: raw}

	_, afterFailed, found := strings.Cut(raw, headingFailed)
	if !found {
		return whole
	}
	failed, afterCause, found := strings.Cut(afterFailed, headingCause)
	if !found {
		return whole
	}
	cause, fix, found := strings.Cut(afterCause, headingFix)
	if !found {
		return whole
	}
	return CIFailure{
		Failed: strings.TrimSpace(failed),
		Cause:  strings.TrimSpace(cause),
		Fix:    strings.TrimSpace(fix),
		Raw:    raw,
	}
}

// ThreadComment is one comment of the thread being answered.
type ThreadComment struct {
	Author  string
	Content string
}

// ThreadReplyRequest is what drafting an answer to a thread needs.
type ThreadReplyRequest struct {
	Title        string
	SourceBranch string
	TargetBranch string
	Comments     []ThreadComment
	// FilePath and Code are where the thread is anchored and the numbered lines around it; both ""
	// for a thread on the pull request as a whole, and Code alone when the file could not be read.
	FilePath string
	Code     string
	// WorkingDir is the project's checkout, "" when there is none to read.
	WorkingDir string
}

// ErrEmptyThread refuses a draft for a thread with nothing to answer.
var ErrEmptyThread = errors.New("the thread has no comment to answer")

// DraftThreadReply writes an answer to a pull request thread for a person to edit and post
// (REVIEW-055). Nothing is posted here.
func (o Operations) DraftThreadReply(ctx context.Context, runID string, request ThreadReplyRequest) (string, error) {
	if len(request.Comments) == 0 {
		return "", ErrEmptyThread
	}

	payload := &strings.Builder{}
	fmt.Fprintf(payload, "PULL REQUEST: %s\nSOURCE BRANCH: %s\nTARGET BRANCH: %s\n",
		request.Title, request.SourceBranch, request.TargetBranch)
	if request.FilePath != "" {
		fmt.Fprintf(payload, "\nTHE THREAD IS ON: %s\n", request.FilePath)
		if request.Code != "" {
			fmt.Fprintf(payload, "CODE AROUND IT:\n%s\n", request.Code)
		}
	} else {
		payload.WriteString("\nTHE THREAD IS ON THE PULL REQUEST AS A WHOLE.\n")
	}
	payload.WriteString("\nTHREAD:\n")
	for index, comment := range request.Comments {
		fmt.Fprintf(payload, "\n[%d] %s:\n%s\n", index+1, comment.Author, comment.Content)
	}

	result, err := o.invokeWith(ctx, runID, o.assistConfig(ctx, request.WorkingDir), Invocation{
		Prompt:       assistPrompt(PromptThreadReply, request.WorkingDir != "", o.router.ReviewLanguage(ctx)),
		StdinContent: payload.String(),
		WorkingDir:   request.WorkingDir,
		ReadOnly:     true,
	}, false)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(result.Text), nil
}
