package review

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/gastonlarap-a11y/code-flow/backend/ai"
	"github.com/gastonlarap-a11y/code-flow/backend/bridge"
	"github.com/gastonlarap-a11y/code-flow/backend/git"
	"github.com/gastonlarap-a11y/code-flow/backend/providers"
)

// Two things a reviewer does around a review, with the model's help: read why the pull request's CI
// failed (REVIEW-054) and answer one of its threads (REVIEW-055).
//
// Neither saves anything and neither posts on its own: a diagnosis is read and a draft is edited,
// and the one command here that writes to the host sends the words a person approved.

// Assistant runs the two turns. Declared here, at the consumer, like Reviewer.
type Assistant interface {
	AnalyzeCIFailure(ctx context.Context, runID string, request ai.CIFailureRequest) (ai.CIFailure, error)
	DraftThreadReply(ctx context.Context, runID string, request ai.ThreadReplyRequest) (string, error)
}

// What the two commands answer when there is nothing to work on.
const (
	ErrNoFailedChecks = errorString("No check of this pull request has failed")
	ErrThreadNotFound = errorString("That comment thread is no longer on the pull request")
	ErrEmptyReply     = errorString("The reply is empty")
	errNoAssistant    = errorString("AI is not available")
)

// The bounds of a diagnosis: how many failed checks it reads and how much of each one's log. The
// end of a log is where it failed, and four logs' ends already fill a prompt.
const (
	maxAnalysedChecks = 4
	maxCheckLogChars  = 12_000
	// threadCodeMargin is how many lines around a thread's own are shown to the model.
	threadCodeMargin = 12
)

// RegisterAssistance adds the commands for a pull request's CI and its threads.
func RegisterAssistance(r *bridge.Registry, deps PipelineDeps) {
	r.Add("list_pr_checks", func(ctx context.Context, p bridge.Params) (any, error) {
		projectID, prID, err := projectAndPR(p)
		if err != nil {
			return nil, err
		}
		host, err := deps.Hosts.HostForProject(ctx, projectID)
		if err != nil {
			return nil, providers.CommandError(err)
		}
		checks, err := host.Checks(ctx, prID)
		if err != nil {
			return nil, providers.CommandError(err)
		}
		return checks, nil
	})

	r.Add("analyze_pr_ci_failure", func(ctx context.Context, p bridge.Params) (any, error) {
		projectID, prID, err := projectAndPR(p)
		if err != nil {
			return nil, err
		}
		runID, err := bridge.Arg[string](p, "runId")
		if err != nil {
			return nil, err
		}
		analysis, err := deps.AnalyzeCIFailure(ctx, projectID, prID, runID)
		if err != nil {
			return nil, providers.CommandError(err)
		}
		return analysis, nil
	})

	r.Add("draft_pr_thread_reply", func(ctx context.Context, p bridge.Params) (any, error) {
		projectID, prID, err := projectAndPR(p)
		if err != nil {
			return nil, err
		}
		threadID, err := bridge.Arg[int64](p, "threadId")
		if err != nil {
			return nil, err
		}
		runID, err := bridge.Arg[string](p, "runId")
		if err != nil {
			return nil, err
		}
		draft, err := deps.DraftThreadReply(ctx, projectID, prID, threadID, runID)
		if err != nil {
			return nil, providers.CommandError(err)
		}
		return draft, nil
	})

	r.Add("reply_pr_thread", func(ctx context.Context, p bridge.Params) (any, error) {
		projectID, prID, err := projectAndPR(p)
		if err != nil {
			return nil, err
		}
		threadID, err := bridge.Arg[int64](p, "threadId")
		if err != nil {
			return nil, err
		}
		content, err := bridge.Arg[string](p, "content")
		if err != nil {
			return nil, err
		}
		return nil, providers.CommandError(deps.ReplyToThread(ctx, projectID, prID, threadID, content))
	})
}

func projectAndPR(p bridge.Params) (string, int64, error) {
	projectID, err := bridge.Arg[string](p, "projectId")
	if err != nil {
		return "", 0, err
	}
	prID, err := bridge.Arg[int64](p, "prId")
	if err != nil {
		return "", 0, err
	}
	return projectID, prID, nil
}

// AnalyzeCIFailure reads the pull request's failed checks and asks the model why (REVIEW-054).
func (d PipelineDeps) AnalyzeCIFailure(ctx context.Context, projectID string, prID int64, runID string) (ai.CIFailure, error) {
	if d.Assist == nil {
		return ai.CIFailure{}, errNoAssistant
	}
	project, err := d.Projects.GetProject(ctx, projectID)
	if err != nil {
		return ai.CIFailure{}, err
	}
	host, err := d.Hosts.HostForProject(ctx, projectID)
	if err != nil {
		return ai.CIFailure{}, err
	}
	checks, err := host.Checks(ctx, prID)
	if err != nil {
		return ai.CIFailure{}, err
	}

	failed := make([]ai.FailedCheck, 0, maxAnalysedChecks)
	for _, check := range checks {
		if check.State != providers.CheckFailed || len(failed) == maxAnalysedChecks {
			continue
		}
		// Best-effort: a log that cannot be fetched — expired, or a token without the scope —
		// leaves the check's name and what the host says about it, which is still a diagnosis
		// worth asking for and one the model is told is missing its log.
		log, _ := host.CheckLog(ctx, check)
		failed = append(failed, ai.FailedCheck{Name: check.Name, Detail: check.Detail, Log: logTail(log, maxCheckLogChars)})
	}
	if len(failed) == 0 {
		return ai.CIFailure{}, ErrNoFailedChecks
	}

	pull, err := host.Get(ctx, prID)
	if err != nil {
		return ai.CIFailure{}, err
	}
	headRef := d.headRef(ctx, host, project.LocalPath, pull, prID)
	// Best-effort: without them the model cannot tell the change's failures from the rest as well,
	// and says so.
	changed, _ := git.ChangedFilesBetween(ctx, project.LocalPath, pull.TargetBranch, headRef)

	return d.Assist.AnalyzeCIFailure(ctx, runID, ai.CIFailureRequest{
		Title:        pull.Title,
		SourceBranch: pull.SourceBranch,
		TargetBranch: pull.TargetBranch,
		ChangedFiles: changed,
		Checks:       failed,
		WorkingDir:   project.LocalPath,
	})
}

// The two things a CI log carries on every line that say nothing about the failure: the runner's
// timestamp and terminal colours.
var (
	logTimestamp = regexp.MustCompile(`(?m)^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d+Z `)
	logColour    = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
)

// runnerErrorMarker opens an error line in a GitHub Actions log and in an Azure Pipelines one.
const runnerErrorMarker = "##[error]"

// logTail is the end of a log — up to its last error line when it marks any — cleaned and cut at a
// line.
func logTail(log string, limit int) string {
	// GitHub's log opens with a byte-order mark, which would keep the first line's timestamp.
	log = strings.ReplaceAll(strings.TrimPrefix(log, "\xef\xbb\xbf"), "\r\n", "\n")
	clean := logColour.ReplaceAllString(logTimestamp.ReplaceAllString(log, ""), "")
	// Measured on a real job: after the step that fails, a runner prints a few thousand characters
	// of its own clean-up, which would be all a plain tail kept. Both hosts' runners mark an error
	// line the same way, so what is read ends at the last one.
	if last := strings.LastIndex(clean, runnerErrorMarker); last >= 0 {
		if end := strings.IndexByte(clean[last:], '\n'); end >= 0 {
			clean = clean[:last+end]
		}
	}
	clean = strings.TrimSpace(clean)
	if len(clean) <= limit {
		return clean
	}
	tail := clean[len(clean)-limit:]
	// From the first whole line: a line cut in half reads as an error message that is not one.
	if _, rest, found := strings.Cut(tail, "\n"); found {
		tail = rest
	}
	return "[…the beginning of this log was cut…]\n" + tail
}

// thread finds one of the pull request's threads by its id.
func thread(ctx context.Context, host providers.PullRequestHost, prID, threadID int64) (providers.PrCommentThread, error) {
	threads, err := host.Threads(ctx, prID)
	if err != nil {
		return providers.PrCommentThread{}, err
	}
	for _, candidate := range threads {
		if candidate.ID == threadID {
			return candidate, nil
		}
	}
	return providers.PrCommentThread{}, ErrThreadNotFound
}

// DraftThreadReply asks the model for an answer to a thread, for a person to edit (REVIEW-055).
//
// The thread is read fresh from the host rather than taken from the renderer: what is answered is
// the conversation as it stands now, including a comment that arrived since the panel loaded.
func (d PipelineDeps) DraftThreadReply(ctx context.Context, projectID string, prID, threadID int64, runID string) (string, error) {
	if d.Assist == nil {
		return "", errNoAssistant
	}
	project, err := d.Projects.GetProject(ctx, projectID)
	if err != nil {
		return "", err
	}
	host, err := d.Hosts.HostForProject(ctx, projectID)
	if err != nil {
		return "", err
	}
	found, err := thread(ctx, host, prID, threadID)
	if err != nil {
		return "", err
	}
	pull, err := host.Get(ctx, prID)
	if err != nil {
		return "", err
	}

	request := ai.ThreadReplyRequest{
		Title:        pull.Title,
		SourceBranch: pull.SourceBranch,
		TargetBranch: pull.TargetBranch,
		Comments:     make([]ai.ThreadComment, 0, len(found.Comments)),
		WorkingDir:   project.LocalPath,
	}
	for _, comment := range found.Comments {
		request.Comments = append(request.Comments, ai.ThreadComment{Author: comment.Author, Content: comment.Content})
	}
	if found.FilePath != nil {
		request.FilePath = *found.FilePath
		headRef := d.headRef(ctx, host, project.LocalPath, pull, prID)
		// Best-effort: a file the head no longer has, or a head that is not local, leaves the
		// thread and its path, and a model told where it is that can still open the checkout.
		if content, present, err := git.FileAtRef(ctx, project.LocalPath, headRef, request.FilePath); err == nil && present {
			request.Code = codeAround(content, found.StartLine, found.EndLine)
		}
	}
	return d.Assist.DraftThreadReply(ctx, runID, request)
}

// codeAround is the lines a thread is on and a margin either side, numbered, `>` marking its own.
// "" for a thread whose lines the host did not give or the file no longer has.
func codeAround(content string, startLine, endLine *int64) string {
	if startLine == nil && endLine == nil {
		return ""
	}
	first, last := startLine, endLine
	if first == nil {
		first = last
	}
	if last == nil {
		last = first
	}
	from, to := int(*first), int(*last)
	if from > to {
		from, to = to, from
	}

	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	if from < 1 || from > len(lines) {
		return ""
	}
	low, high := max(1, from-threadCodeMargin), min(len(lines), to+threadCodeMargin)

	var numbered strings.Builder
	for number := low; number <= high; number++ {
		marker := " "
		if number >= from && number <= to {
			marker = ">"
		}
		fmt.Fprintf(&numbered, "%s %5d | %s\n", marker, number, lines[number-1])
	}
	return numbered.String()
}

// ReplyToThread posts a person's answer to a thread (REVIEW-055).
//
// The thread is left open — answering is not resolving — and the text goes out as written, with no
// footer: it is the user's comment, not a review's. On GitHub a comment on the pull request as a
// whole is not a thread that can be answered in place, so the answer is the next comment of the
// conversation, which is where GitHub's own reply box puts it.
func (d PipelineDeps) ReplyToThread(ctx context.Context, projectID string, prID, threadID int64, content string) error {
	content = strings.TrimSpace(content)
	if content == "" {
		return ErrEmptyReply
	}
	host, err := d.Hosts.HostForProject(ctx, projectID)
	if err != nil {
		return err
	}
	found, err := thread(ctx, host, prID, threadID)
	if err != nil {
		return err
	}
	if host.Provider() == providers.ProviderGitHub && found.FilePath == nil {
		_, err := host.OpenThread(ctx, prID, content, nil)
		return err
	}
	return host.Reply(ctx, prID, threadID, content, false)
}
