package git

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
)

// BranchDiff is what one branch adds relative to another.
//
// Three dots, not two, and the difference is the whole point: `a..b` shows everything that differs
// between the two tips, which after the target branch has moved on includes other people's work.
// `a...b` compares against the merge base — what *this* branch changed — which is what a pull
// request is, and what a description drafted from it should describe.
func BranchDiff(ctx context.Context, repo, source, target string) (string, error) {
	result, err := NewRunner(repo).Run(ctx, "diff", "--no-color", target+"..."+source)
	if err != nil {
		return "", err
	}
	if result.Failed() {
		return "", fmt.Errorf("git diff failed: %s", result.Detail())
	}
	return strings.TrimRight(result.Stdout, "\n"), nil
}

// maxBranchSubjects bounds how many commit subjects a pull request description is given. A branch
// with more is a long-lived one whose oldest subjects no longer say what it is for.
const maxBranchSubjects = 50

// BranchSubjects is the subject line of each commit the source branch has and the target does not,
// oldest first — the author's own account of the change, which a diff alone cannot give.
//
// Two dots here, unlike BranchDiff: `target..source` is exactly "commits reachable from the source
// and not from the target", which is what a pull request would bring in.
func BranchSubjects(ctx context.Context, repo, source, target string) ([]string, error) {
	result, err := NewRunner(repo).Run(ctx, "log", "--no-color", "--format=%s",
		fmt.Sprintf("--max-count=%d", maxBranchSubjects), target+".."+source)
	if err != nil {
		return nil, err
	}
	if result.Failed() {
		return nil, fmt.Errorf("git log failed: %s", result.Detail())
	}
	subjects := make([]string, 0, maxBranchSubjects)
	for line := range strings.SplitSeq(strings.TrimRight(result.Stdout, "\n"), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			subjects = append(subjects, line)
		}
	}
	slices.Reverse(subjects)
	return subjects, nil
}

// pullRequestTemplatePaths are where GitHub and Azure DevOps look for a repository's pull request
// template, in the order each host would pick one. The case variants are GitHub's own: it accepts
// both spellings of the file name.
var pullRequestTemplatePaths = []string{
	".github/pull_request_template.md",
	".github/PULL_REQUEST_TEMPLATE.md",
	"pull_request_template.md",
	"PULL_REQUEST_TEMPLATE.md",
	"docs/pull_request_template.md",
	"docs/PULL_REQUEST_TEMPLATE.md",
	".azuredevops/pull_request_template.md",
	".vsts/pull_request_template.md",
}

// maxTemplateBytes caps a pull request template read into a prompt.
const maxTemplateBytes = 16 * 1024

// PullRequestTemplate is the repository's own pull request template, "" when it has none.
//
// A team that keeps one expects every description in that shape; a drafted description that
// ignores it is the first thing a reviewer asks to be rewritten. A missing file is not an error —
// most repositories have none — but an unreadable one is.
//
// Read through `os.Root`, which refuses a symlink pointing out of the repository: the template's
// text is sent to a model, and a cloned repository could otherwise aim it at a private file.
func PullRequestTemplate(repo string) (string, error) {
	root, err := os.OpenRoot(repo)
	if err != nil {
		return "", fmt.Errorf("open the repository for its pull request template: %w", err)
	}
	defer func() { _ = root.Close() }() // read-only handle: a close error loses nothing

	for _, rel := range pullRequestTemplatePaths {
		data, err := root.ReadFile(rel)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("read the pull request template %s: %w", rel, err)
		}
		if len(data) > maxTemplateBytes {
			data = data[:maxTemplateBytes]
		}
		return strings.TrimSpace(string(data)), nil
	}
	return "", nil
}
