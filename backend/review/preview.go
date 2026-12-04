package review

import (
	"context"

	"github.com/gastonlarap-a11y/code-flow/backend/findings"
	"github.com/gastonlarap-a11y/code-flow/backend/git"
)

// What a review will cost, before it is started (REVIEW-052).
//
// The same plan the run follows, read without a model call: how big the change is, whether it will
// be read in parts, roughly how many calls that is, and the reasons — if any — to ask first.

// ReviewPreview is what `preview_pr_review` answers.
type ReviewPreview struct {
	// Files is every file in the diff; ReviewableFiles, those a reviewer is shown.
	Files           int `json:"files"`
	ReviewableFiles int `json:"reviewable_files"`
	// Lines counts the added and removed lines of the reviewable files.
	Lines int `json:"lines"`
	// Parts is the split. Empty when one reviewer reads the change whole.
	Parts []PreviewPart `json:"parts"`
	// CrossFile says a reviewer will read across the parts, which needs the repository's index.
	CrossFile bool `json:"cross_file"`
	// Calls estimates the model calls. A repair round or a review with no serious finding moves it.
	Calls int `json:"calls"`
	// Notices are the reasons to confirm before running: `nothing_to_review`, `docs_only`, `large`,
	// `draft`, `closed`. Empty for the ordinary pull request.
	Notices []string `json:"notices"`
	// Unchanged says the pull request has not moved since its last review: running it again
	// answers that and calls no model (REVIEW-020).
	Unchanged bool `json:"unchanged"`
}

// PreviewPart is one reviewer's share.
type PreviewPart struct {
	Label string   `json:"label"`
	Files []string `json:"files"`
}

// Preview plans a review of a pull request without running it.
//
// It reads what is local, plus the one targeted fetch a GitHub pull request's head needs: the
// run's own full fetch is not repeated here, so a preview costs a diff and nothing more.
func (d PipelineDeps) Preview(ctx context.Context, projectID string, prID int64, level string) (ReviewPreview, error) {
	project, err := d.Projects.GetProject(ctx, projectID)
	if err != nil {
		return ReviewPreview{}, err
	}
	host, err := d.Hosts.HostForProject(ctx, projectID)
	if err != nil {
		return ReviewPreview{}, err
	}
	pulls, err := host.List(ctx)
	if err != nil {
		return ReviewPreview{}, err
	}
	pull, found := findPull(pulls, prID)
	if !found {
		return ReviewPreview{}, ErrPullRequestNotFound
	}

	headRef := d.headRef(ctx, host, project.LocalPath, pull, prID)
	files, err := git.BranchDiffFiles(ctx, project.LocalPath, pull.TargetBranch, headRef)
	if err != nil {
		return ReviewPreview{}, err
	}

	parsed := findings.ParseLevel(level)
	plan := PlanReview(files, parsed, pull.Status)
	indexed := d.outline(ctx, project.LocalPath, files) != ""
	verifies := d.Verifies == nil || d.Verifies(ctx)

	preview := ReviewPreview{
		Files: plan.Files, ReviewableFiles: plan.Reviewable, Lines: plan.Lines,
		Parts:     make([]PreviewPart, 0, len(plan.Parts)),
		CrossFile: len(plan.Parts) > 1 && indexed,
		Calls:     plan.Calls(parsed, indexed, verifies),
		Notices:   plan.Notices,
	}
	for _, part := range plan.Parts {
		names := make([]string, 0, len(part.Files))
		for _, file := range part.Files {
			names = append(names, git.PathOf(file))
		}
		preview.Parts = append(preview.Parts, PreviewPart{Label: part.Label, Files: names})
	}

	if previous, reviewed := d.previousRun(ctx, projectID, prID); reviewed {
		head, _ := git.ResolveSHA(ctx, project.LocalPath, headRef)
		preview.Unchanged = head != "" && AnalysedHead(previous.Meta) == head
	}
	return preview, nil
}
