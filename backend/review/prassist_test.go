package review_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/ai"
	"github.com/gastonlarap-a11y/code-flow/backend/providers"
	"github.com/gastonlarap-a11y/code-flow/backend/review"
)

// Why a pull request's CI failed (REVIEW-054) and the answer to one of its threads (REVIEW-055).

// fakeAssistant records what each turn was asked and answers what it was told to.
type fakeAssistant struct {
	ci       []ai.CIFailureRequest
	replies  []ai.ThreadReplyRequest
	analysis ai.CIFailure
	draft    string
	err      error
}

func (f *fakeAssistant) AnalyzeCIFailure(_ context.Context, _ string, request ai.CIFailureRequest) (ai.CIFailure, error) {
	f.ci = append(f.ci, request)
	return f.analysis, f.err
}

func (f *fakeAssistant) DraftThreadReply(_ context.Context, _ string, request ai.ThreadReplyRequest) (string, error) {
	f.replies = append(f.replies, request)
	return f.draft, f.err
}

// assisted is a pipeline over the test repository with an assistant, and the host behind it.
func assisted(t *testing.T, host *fakeHost) (review.PipelineDeps, *fakeAssistant, string) {
	t.Helper()
	deps, _, repo := runPipeline(t, &fakeReviewer{}, &fakeFetcher{})
	listing, isListing := deps.Hosts.(*fakeHosts).host.(listingHost)
	require.True(t, isListing)
	listing.fakeHost = host
	deps.Hosts.(*fakeHosts).host = listing

	assistant := &fakeAssistant{}
	deps.Assist = assistant
	return deps, assistant, repo
}

func TestACIFailureIsAnalysedFromTheFailedChecksAndTheEndOfTheirLogs(t *testing.T) {
	host := gitHubHost()
	host.checks = []providers.PrCheck{
		{Name: "Renderer", State: providers.CheckPassed},
		{Name: "Backend", State: providers.CheckFailed, Detail: "1 test failed"},
		{Name: "Deploy", State: providers.CheckRunning},
		{Name: "Scan", State: providers.CheckFailed},
	}
	host.logs = map[string]string{
		"Backend": "\xef\xbb\xbf2026-12-04T22:01:02.1234567Z \x1b[31m--- FAIL: TestGreet\x1b[0m\r\n2026-12-04T22:01:03.0000000Z exit status 1\r\n",
	}
	deps, assistant, repo := assisted(t, host)
	assistant.analysis = ai.CIFailure{Failed: "a", Cause: "b", Fix: "c", Raw: "raw"}

	analysis, err := deps.AnalyzeCIFailure(t.Context(), "p1", 7, "run-1")

	require.NoError(t, err)
	assert.Equal(t, assistant.analysis, analysis)
	require.Len(t, assistant.ci, 1)
	request := assistant.ci[0]
	assert.Equal(t, []ai.FailedCheck{
		// The runner's timestamps and colours say nothing about the failure.
		{Name: "Backend", Detail: "1 test failed", Log: "--- FAIL: TestGreet\nexit status 1"},
		{Name: "Scan"},
	}, request.Checks)
	assert.Equal(t, "Shout the greeting", request.Title)
	assert.Equal(t, []string{"app.go"}, request.ChangedFiles)
	assert.Equal(t, repo, request.WorkingDir)
}

func TestACIFailureReadsOnlyTheEndOfALongLog(t *testing.T) {
	host := gitHubHost()
	host.checks = []providers.PrCheck{{Name: "Backend", State: providers.CheckFailed}}
	host.logs = map[string]string{"Backend": strings.Repeat("ok  package\n", 5000) + "--- FAIL: TestGreet\n"}
	deps, assistant, _ := assisted(t, host)

	_, err := deps.AnalyzeCIFailure(t.Context(), "p1", 7, "run-1")

	require.NoError(t, err)
	log := assistant.ci[0].Checks[0].Log
	assert.Less(t, len(log), 12_100)
	assert.True(t, strings.HasPrefix(log, "[…the beginning of this log was cut…]\nok  package\n"), "cut at a line, and said so")
	assert.True(t, strings.HasSuffix(log, "--- FAIL: TestGreet"))
}

// What a runner prints after the failing step is its own clean-up, and it is long.
func TestACIFailureReadsALogUpToItsLastErrorLine(t *testing.T) {
	host := gitHubHost()
	host.checks = []providers.PrCheck{{Name: "Backend", State: providers.CheckFailed}}
	host.logs = map[string]string{"Backend": "--- FAIL: TestGreet\n##[error]first\nmore output\n##[error]Process completed with exit code 1.\n" +
		strings.Repeat("Post job cleanup.\n", 2000)}
	deps, assistant, _ := assisted(t, host)

	_, err := deps.AnalyzeCIFailure(t.Context(), "p1", 7, "run-1")

	require.NoError(t, err)
	assert.Equal(t, "--- FAIL: TestGreet\n##[error]first\nmore output\n##[error]Process completed with exit code 1.",
		assistant.ci[0].Checks[0].Log)
}

func TestACIFailureWithALogThatCannotBeFetchedIsStillAnalysed(t *testing.T) {
	host := gitHubHost()
	host.checks = []providers.PrCheck{{Name: "Backend", State: providers.CheckFailed, Detail: "boom"}}
	host.logErr = errors.New("410 gone")
	deps, assistant, _ := assisted(t, host)

	_, err := deps.AnalyzeCIFailure(t.Context(), "p1", 7, "run-1")

	require.NoError(t, err)
	assert.Equal(t, []ai.FailedCheck{{Name: "Backend", Detail: "boom"}}, assistant.ci[0].Checks)
}

func TestACIThatDidNotFailIsNotAnalysed(t *testing.T) {
	host := gitHubHost()
	host.checks = []providers.PrCheck{{Name: "Backend", State: providers.CheckPassed}, {Name: "Deploy", State: providers.CheckCancelled}}
	deps, assistant, _ := assisted(t, host)

	_, err := deps.AnalyzeCIFailure(t.Context(), "p1", 7, "run-1")

	require.ErrorIs(t, err, review.ErrNoFailedChecks)
	assert.Empty(t, assistant.ci, "no turn is spent on nothing")
}

func TestACIFailureReadsAtMostFourChecks(t *testing.T) {
	host := gitHubHost()
	for _, name := range []string{"a", "b", "c", "d", "e", "f"} {
		host.checks = append(host.checks, providers.PrCheck{Name: name, State: providers.CheckFailed})
	}
	deps, assistant, _ := assisted(t, host)

	_, err := deps.AnalyzeCIFailure(t.Context(), "p1", 7, "run-1")

	require.NoError(t, err)
	assert.Len(t, assistant.ci[0].Checks, 4)
}

func lines(first, last int64) (*int64, *int64) { return &first, &last }

func threadOn(id int64, file string, first, last int64, comments ...providers.PrThreadComment) providers.PrCommentThread {
	start, end := lines(first, last)
	return providers.PrCommentThread{ID: id, FilePath: &file, StartLine: start, EndLine: end, Comments: comments}
}

func TestAThreadReplyIsDraftedFromTheThreadAndTheCodeItIsOn(t *testing.T) {
	host := gitHubHost()
	host.threads = []providers.PrCommentThread{
		{ID: 1, Comments: []providers.PrThreadComment{{Author: "ana", Content: "LGTM"}}},
		threadOn(2, "app.go", 4, 4,
			providers.PrThreadComment{Author: "ana", Content: "¿Por qué en mayúsculas?"},
			providers.PrThreadComment{Author: "gus", Content: "Lo pide el ticket."}),
	}
	deps, assistant, repo := assisted(t, host)
	assistant.draft = "Porque así lo pide el ticket."

	draft, err := deps.DraftThreadReply(t.Context(), "p1", 7, 2, "run-1")

	require.NoError(t, err)
	assert.Equal(t, "Porque así lo pide el ticket.", draft)
	require.Len(t, assistant.replies, 1)
	request := assistant.replies[0]
	assert.Equal(t, []ai.ThreadComment{
		{Author: "ana", Content: "¿Por qué en mayúsculas?"},
		{Author: "gus", Content: "Lo pide el ticket."},
	}, request.Comments)
	assert.Equal(t, "app.go", request.FilePath)
	// The pull request's head, not the base: the line the thread is on says HOLA.
	assert.Equal(t, ""+
		"      1 | package main\n"+
		"      2 | \n"+
		"      3 | func Greet() string {\n"+
		">     4 | \treturn \"HOLA\"\n"+
		"      5 | }\n"+
		"      6 | \n", request.Code)
	assert.Equal(t, repo, request.WorkingDir)
	assert.Empty(t, host.replies, "a draft posts nothing")
	assert.Empty(t, host.opened)
}

func TestAThreadReplyDraftSurvivesAFileTheHeadDoesNotHave(t *testing.T) {
	cases := map[string]providers.PrCommentThread{
		"a file that is gone":       threadOn(2, "gone.go", 3, 3, providers.PrThreadComment{Author: "ana", Content: "?"}),
		"a line past the file":      threadOn(2, "app.go", 400, 401, providers.PrThreadComment{Author: "ana", Content: "?"}),
		"a thread on the whole PR":  {ID: 2, Comments: []providers.PrThreadComment{{Author: "ana", Content: "?"}}},
		"a thread with no line set": {ID: 2, FilePath: new("app.go"), Comments: []providers.PrThreadComment{{Author: "ana", Content: "?"}}},
	}
	for name, found := range cases {
		t.Run(name, func(t *testing.T) {
			host := gitHubHost()
			host.threads = []providers.PrCommentThread{found}
			deps, assistant, _ := assisted(t, host)

			_, err := deps.DraftThreadReply(t.Context(), "p1", 7, 2, "run-1")

			require.NoError(t, err)
			assert.Empty(t, assistant.replies[0].Code)
		})
	}
}

func TestAThreadThatIsGoneIsNeitherDraftedNorAnswered(t *testing.T) {
	host := gitHubHost()
	host.threads = []providers.PrCommentThread{{ID: 1, Comments: []providers.PrThreadComment{{Author: "ana", Content: "LGTM"}}}}
	deps, assistant, _ := assisted(t, host)

	_, err := deps.DraftThreadReply(t.Context(), "p1", 7, 99, "run-1")
	require.ErrorIs(t, err, review.ErrThreadNotFound)
	assert.Empty(t, assistant.replies)

	require.ErrorIs(t, deps.ReplyToThread(t.Context(), "p1", 7, 99, "hola"), review.ErrThreadNotFound)
	assert.Empty(t, host.replies)
}

func TestAReplyGoesOutAsWrittenAndLeavesTheThreadOpen(t *testing.T) {
	inline := threadOn(2, "app.go", 4, 4, providers.PrThreadComment{Author: "ana", Content: "?"})
	wholePR := providers.PrCommentThread{ID: 3, Comments: []providers.PrThreadComment{{Author: "ana", Content: "?"}}}

	t.Run("in the thread", func(t *testing.T) {
		host := gitHubHost()
		host.threads = []providers.PrCommentThread{inline, wholePR}
		deps, _, _ := assisted(t, host)

		require.NoError(t, deps.ReplyToThread(t.Context(), "p1", 7, 2, "  Lo pide el ticket.\n"))

		assert.Equal(t, []reply{{threadID: 2, content: "Lo pide el ticket.", resolved: false}}, host.replies)
		assert.Empty(t, host.opened)
	})

	// GitHub cannot thread a comment on the pull request as a whole: the answer is the next one.
	t.Run("GitHub, on the whole pull request", func(t *testing.T) {
		host := gitHubHost()
		host.threads = []providers.PrCommentThread{inline, wholePR}
		deps, _, _ := assisted(t, host)

		require.NoError(t, deps.ReplyToThread(t.Context(), "p1", 7, 3, "Gracias."))

		assert.Empty(t, host.replies)
		assert.Equal(t, []openedThread{{content: "Gracias.", location: nil}}, host.opened)
	})

	t.Run("Azure, on the whole pull request", func(t *testing.T) {
		host := azureHost()
		host.threads = []providers.PrCommentThread{inline, wholePR}
		deps, _, _ := assisted(t, host)

		require.NoError(t, deps.ReplyToThread(t.Context(), "p1", 7, 3, "Gracias."))

		assert.Equal(t, []reply{{threadID: 3, content: "Gracias.", resolved: false}}, host.replies)
		assert.Empty(t, host.opened)
	})

	t.Run("an empty reply is refused before the host is asked", func(t *testing.T) {
		host := gitHubHost()
		host.threads = []providers.PrCommentThread{inline}
		deps, _, _ := assisted(t, host)

		require.ErrorIs(t, deps.ReplyToThread(t.Context(), "p1", 7, 2, " \n "), review.ErrEmptyReply)
		assert.Empty(t, host.replies)
	})
}

func TestWithoutAnAssistantBothTurnsAreRefused(t *testing.T) {
	deps, _, _ := assisted(t, gitHubHost())
	deps.Assist = nil

	_, err := deps.AnalyzeCIFailure(t.Context(), "p1", 7, "run-1")
	require.Error(t, err)
	_, err = deps.DraftThreadReply(t.Context(), "p1", 7, 2, "run-1")
	require.Error(t, err)
}
