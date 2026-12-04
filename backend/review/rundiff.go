package review

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/gastonlarap-a11y/code-flow/backend/git"
)

// The change a saved review judged, for reading its findings where they are (REVIEW-049).

// readingContext is how many unchanged lines surround each hunk. Wider than git's three: a finding
// is anchored inside the declaration a change sits in, which is often a few lines off the edit.
const readingContext = 8

// judged is what a run's meta says about the code it looked at.
type judged struct {
	HeadSHA      string `json:"head_sha"`
	TargetBranch string `json:"target_branch"`
}

// RunDiff is the diff of the pull request as the run saw it: the head it analysed against the
// branch it targets, read from the project's clone. No host is asked and nothing is fetched.
//
// The second result is false when there is nothing to show and nobody is at fault: the run is
// gone, or it was saved before a run recorded its target branch, or it never knew its head.
func (d PipelineDeps) RunDiff(ctx context.Context, runID string) ([]git.FileDiff, bool, error) {
	run, err := d.Store.GetRun(ctx, runID)
	if errors.Is(err, ErrNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}

	var seen judged
	if err := json.Unmarshal([]byte(run.Meta), &seen); err != nil || seen.HeadSHA == "" || seen.TargetBranch == "" {
		// An unreadable meta is an old or foreign row, not a failure of this request.
		return nil, false, nil //nolint:nilerr // see above
	}

	project, err := d.Projects.GetProject(ctx, run.ProjectID)
	if err != nil {
		return nil, false, err
	}
	files, err := git.BranchDiffForReading(ctx, project.LocalPath, seen.TargetBranch, seen.HeadSHA, readingContext)
	if err != nil {
		return nil, false, err
	}
	return files, true, nil
}
