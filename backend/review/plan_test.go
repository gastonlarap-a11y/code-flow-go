package review_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/findings"
	"github.com/gastonlarap-a11y/code-flow/backend/git"
	"github.com/gastonlarap-a11y/code-flow/backend/providers"
	"github.com/gastonlarap-a11y/code-flow/backend/repomap"
	"github.com/gastonlarap-a11y/code-flow/backend/review"
)

// changedFile is a file with that many added lines.
func changedFile(name string, added int) git.FileDiff {
	hunk := git.DiffHunk{Header: "@@", Lines: make([]git.DiffLine, 0, added)}
	for i := range added {
		number := int64(i + 1)
		hunk.Lines = append(hunk.Lines, git.DiffLine{Origin: "+", Content: fmt.Sprintf("line %d", i), NewLineNo: &number})
	}
	return git.FileDiff{NewPath: &name, Status: "added", Hunks: []git.DiffHunk{hunk}}
}

func changedFiles(count int, name func(i int) string) []git.FileDiff {
	files := make([]git.FileDiff, 0, count)
	for i := range count {
		files = append(files, changedFile(name(i), 10))
	}
	return files
}

func inFolders(i int) string { return fmt.Sprintf("pkg%d/file%02d.go", i/5, i) }

// REVIEW-050
func TestAChangeIsSplitByItsSizeAndItsLevel(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		files     []git.FileDiff
		level     findings.Level
		wantParts []int
	}{
		{"a small change is read whole", changedFiles(10, inFolders), findings.LevelCompleto, nil},
		{"past ten files completo splits five to a reviewer", changedFiles(12, inFolders), findings.LevelCompleto, []int{4, 4, 4}},
		{"ultra splits sooner and smaller", changedFiles(7, inFolders), findings.LevelUltra, []int{2, 2, 3}},
		{"basico never splits", changedFiles(40, inFolders), findings.LevelBasico, nil},
		{"past the reviewers' usual share the parts grow and no file is left out", changedFiles(30, inFolders), findings.LevelCompleto, []int{7, 8, 7, 8}},
		{"ultra has eight reviewers at most", changedFiles(40, inFolders), findings.LevelUltra, []int{5, 5, 5, 5, 5, 5, 5, 5}},
		{"few files with many lines are split too", []git.FileDiff{changedFile("a.go", 900), changedFile("b.go", 900)}, findings.LevelCompleto, []int{1, 1}},
		{"one file is never split, however long", []git.FileDiff{changedFile("a.go", 5000)}, findings.LevelCompleto, nil},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			plan := review.PlanReview(c.files, c.level, providers.StatusOpen)

			sizes := make([]int, 0, len(plan.Parts))
			seen := map[string]bool{}
			for _, part := range plan.Parts {
				sizes = append(sizes, len(part.Files))
				for _, file := range part.Files {
					seen[git.PathOf(file)] = true
				}
			}
			if c.wantParts == nil {
				assert.Empty(t, plan.Parts)
				return
			}
			assert.Equal(t, c.wantParts, sizes)
			assert.Len(t, seen, len(c.files), "every file is in exactly one part")
		})
	}
}

func TestAPartIsNamedAfterTheFolderItsFilesShare(t *testing.T) {
	t.Parallel()

	plan := review.PlanReview(changedFiles(12, inFolders), findings.LevelCompleto, providers.StatusOpen)
	require.Len(t, plan.Parts, 3)
	assert.Equal(t, "1/3 pkg0 (4 archivo(s))", plan.Parts[0].Label)
	assert.Equal(t, "2/3 varias carpetas (4 archivo(s))", plan.Parts[1].Label, "pkg0 and pkg1 share nothing")

	root := review.PlanReview(changedFiles(12, func(i int) string { return fmt.Sprintf("f%02d.go", i) }), findings.LevelCompleto, providers.StatusOpen)
	assert.Equal(t, "1/3 raíz (4 archivo(s))", root.Parts[0].Label)
}

func TestWhatHasNothingToReviewIsNeitherCountedNorSplit(t *testing.T) {
	t.Parallel()

	files := append(changedFiles(11, inFolders), changedFile("pnpm-lock.yaml", 4000), git.FileDiff{NewPath: new("logo.png"), Status: "added"})
	plan := review.PlanReview(files, findings.LevelCompleto, providers.StatusOpen)

	assert.Equal(t, 13, plan.Files)
	assert.Equal(t, 11, plan.Reviewable)
	assert.Equal(t, 110, plan.Lines, "a lock file's four thousand lines are not a large change")
	assert.Empty(t, plan.Notices)
}

// REVIEW-052
func TestAReviewWorthAskingAboutSaysWhy(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		files  []git.FileDiff
		status string
		want   []string
	}{
		{"an ordinary pull request is not asked about", changedFiles(3, inFolders), providers.StatusOpen, []string{}},
		{"only prose", []git.FileDiff{changedFile("README.md", 5), changedFile("docs/guide.mdx", 5)}, providers.StatusOpen, []string{review.NoticeDocsOnly}},
		{"only a lock file", []git.FileDiff{changedFile("go.sum", 5)}, providers.StatusOpen, []string{review.NoticeNothing}},
		{"more than a hundred files", changedFiles(101, inFolders), providers.StatusOpen, []string{review.NoticeLarge}},
		{"more than twelve thousand lines", []git.FileDiff{changedFile("a.go", 7000), changedFile("b.go", 7000)}, providers.StatusOpen, []string{review.NoticeLarge}},
		{"a draft", changedFiles(3, inFolders), providers.StatusDraft, []string{review.NoticeDraft}},
		{"already merged", changedFiles(3, inFolders), providers.StatusMerged, []string{review.NoticeClosed}},
		{"a large draft says both", changedFiles(101, inFolders), providers.StatusDraft, []string{review.NoticeLarge, review.NoticeDraft}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, review.PlanReview(c.files, findings.LevelCompleto, c.status).Notices)
		})
	}
}

func TestTheEstimateCountsEveryReviewer(t *testing.T) {
	t.Parallel()

	whole := review.PlanReview(changedFiles(3, inFolders), findings.LevelCompleto, providers.StatusOpen)
	split := review.PlanReview(changedFiles(12, inFolders), findings.LevelCompleto, providers.StatusOpen)

	assert.Equal(t, 2, whole.Calls(findings.LevelCompleto, true, true), "the review and its verifier")
	assert.Equal(t, 1, whole.Calls(findings.LevelCompleto, true, false), "verification switched off")
	assert.Equal(t, 1, whole.Calls(findings.LevelBasico, true, true), "basico verifies nothing")
	assert.Equal(t, 5, split.Calls(findings.LevelCompleto, true, true), "three parts, one across them, the verifier")
	assert.Equal(t, 4, split.Calls(findings.LevelCompleto, false, true), "no index, no reviewer across the parts")
}

// ---- through the pipeline ----------------------------------------------------------------------

func writeAndCommit(t *testing.T, repo string, files map[string]string) {
	t.Helper()
	last := ""
	for name, content := range files {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(repo, name)), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(repo, name), []byte(content), 0o600))
		last = name
	}
	commit(t, repo, last, files[last])
}

func TestALargePullRequestReachesTheModelInParts(t *testing.T) {
	reviewer := &fakeReviewer{reply: reviewReply}
	deps, _, repo := runPipeline(t, reviewer, &fakeFetcher{})

	files := make(map[string]string, 12)
	for i := range 12 {
		files[fmt.Sprintf("pkg%d/file%02d.go", i/6, i)] = fmt.Sprintf("package pkg%d\n\nfunc F%02d() {}\n", i/6, i)
	}
	writeAndCommit(t, repo, files)

	text, err := deps.Run(t.Context(), review.RunRequest{ProjectID: "p1", PRID: 7, JobID: "job-1", Level: "completo"})
	require.NoError(t, err)

	request := reviewer.last(t)
	require.Len(t, request.Parts, 3, "thirteen files, five to a reviewer")
	named := 0
	for _, part := range request.Parts {
		named += len(part.Files)
		for _, file := range part.Files {
			assert.Contains(t, part.Diff, file, "a part's diff holds its own files")
		}
	}
	assert.Equal(t, 13, named)
	assert.Contains(t, text, "nivel completo · en 3 partes · ")
	assert.Contains(t, text, "diff: 13 archivos · vio 13 (13 enteros, 0 recortados)", "and the stats line counts them all")

	preview, err := deps.Preview(t.Context(), "p1", 7, "completo")
	require.NoError(t, err)
	assert.Len(t, preview.Parts, 3, "the preview shows the split the run follows")
	assert.Equal(t, 13, preview.ReviewableFiles)
	assert.True(t, preview.Unchanged, "and that this head was already reviewed")
}

func TestASmallPullRequestIsStillOneReview(t *testing.T) {
	reviewer := &fakeReviewer{reply: reviewReply}
	deps, _, _ := runPipeline(t, reviewer, &fakeFetcher{})

	preview, err := deps.Preview(t.Context(), "p1", 7, "completo")
	require.NoError(t, err)
	assert.Equal(t, review.ReviewPreview{
		Files: 1, ReviewableFiles: 1, Lines: 2, Parts: []review.PreviewPart{}, Calls: 2, Notices: []string{},
	}, preview)

	_, err = deps.Run(t.Context(), review.RunRequest{ProjectID: "p1", PRID: 7, JobID: "job-1", Level: "completo"})
	require.NoError(t, err)
	assert.Empty(t, reviewer.last(t).Parts)
}

// REVIEW-051
func TestTheReviewIsToldWhatTheChangeTouchesAndWhoUsesIt(t *testing.T) {
	reviewer := &fakeReviewer{reply: reviewReply}
	deps, _, repo := runPipeline(t, reviewer, &fakeFetcher{})
	maps := repomap.NewService(t.TempDir())
	deps.Maps = maps

	// On main too, so it is a use the pull request does not change.
	commit(t, repo, "caller.go", "package main\n\nfunc Welcome() string {\n\treturn Greet() + \"!\"\n}\n")
	if _, build, err := maps.Snapshot(t.Context(), repo); err != nil || !build.Grammars {
		t.Skip("this build has no grammars, so no file has declarations to outline")
	}

	_, err := deps.Run(t.Context(), review.RunRequest{ProjectID: "p1", PRID: 7, JobID: "job-1", Level: "completo"})
	require.NoError(t, err)

	outline := reviewer.last(t).Outline
	lines := strings.Split(outline, "\n")
	require.NotEmpty(t, outline)
	assert.Equal(t, "app.go", lines[0])
	assert.Contains(t, outline, "func Greet() string")
	assert.Contains(t, outline, `- return "hola"`)
	assert.Contains(t, outline, `+ return "HOLA"`)
	assert.Contains(t, outline, "caller.go:4, in func Welcome() string")
}

func TestWithNoIndexTheReviewRunsWithoutAnOutline(t *testing.T) {
	reviewer := &fakeReviewer{reply: reviewReply}
	deps, _, _ := runPipeline(t, reviewer, &fakeFetcher{})

	_, err := deps.Run(t.Context(), review.RunRequest{ProjectID: "p1", PRID: 7, JobID: "job-1", Level: "completo"})
	require.NoError(t, err)
	assert.Empty(t, reviewer.last(t).Outline)
}
