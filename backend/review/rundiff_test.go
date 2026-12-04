package review_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/bridge/jsonwire"
	"github.com/gastonlarap-a11y/code-flow/backend/review"
)

// REVIEW-049: a saved review can show the change it judged, from the clone alone.
func TestASavedReviewShowsTheChangeItJudged(t *testing.T) {
	deps, _, _ := runPipeline(t, &fakeReviewer{reply: reviewReply}, &fakeFetcher{})
	_, err := deps.Run(t.Context(), review.RunRequest{ProjectID: "p1", PRID: 7, JobID: "job-diff", Level: "completo"})
	require.NoError(t, err)

	files, known, err := deps.RunDiff(t.Context(), "job-diff")

	require.NoError(t, err)
	require.True(t, known)
	require.NotEmpty(t, files, "the fixture's branch changes a file")
	numbered := false
	for _, file := range files {
		for _, hunk := range file.Hunks {
			for _, line := range hunk.Lines {
				numbered = numbered || line.NewLineNo != nil
			}
		}
	}
	assert.True(t, numbered, "a finding is placed by the new side's line numbers")
	require.NoError(t, jsonwire.AssertNoNilSlices(files))
}

func TestARunThatCannotSayWhatItJudgedShowsNothingAndIsNotAnError(t *testing.T) {
	deps, _, _ := runPipeline(t, &fakeReviewer{reply: reviewReply}, &fakeFetcher{})
	// Saved before a run recorded its target branch.
	fileRun(t, deps, "old-run", 7, nil)

	for _, id := range []string{"old-run", "no-such-run"} {
		t.Run(id, func(t *testing.T) {
			files, known, err := deps.RunDiff(t.Context(), id)

			require.NoError(t, err)
			assert.False(t, known)
			assert.Nil(t, files)
		})
	}
}
