package review

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/gastonlarap-a11y/code-flow/backend/ai"
	"github.com/gastonlarap-a11y/code-flow/backend/findings"
	"github.com/gastonlarap-a11y/code-flow/backend/git"
	"github.com/gastonlarap-a11y/code-flow/backend/providers"
)

// Deciding how a pull request is read before anything is spent on it (REVIEW-050).
//
// Pure: a parsed diff and a level in, a plan out. The same plan is what the preview shows
// (`preview_pr_review`) and what the run follows, so the two cannot say different things.

// partition is how a level splits a change: how many files a reviewer gets, how many reviewers at
// most, and how big a change must be before it is split at all.
type partition struct {
	perPart  int
	maxParts int
	// A change is split when it has more reviewable files than fromFiles, or more changed lines
	// than fromLines. Below both, one reviewer reads it whole, as it always did.
	fromFiles int
	fromLines int
}

// partitions is the split of each level. `basico` has none: it is the cheap pass, and several
// reviewers are not cheap. `ultra` reads the method around every change, so it gets fewer files
// per reviewer and splits sooner.
var partitions = map[findings.Level]partition{
	findings.LevelCompleto: {perPart: 5, maxParts: 4, fromFiles: 10, fromLines: 1500},
	findings.LevelUltra:    {perPart: 3, maxParts: 8, fromFiles: 6, fromLines: 800},
}

// The size past which a review is asked about before it starts: it will cost real money and time,
// and a pull request that large is more often a mistake in the base branch than a change.
const (
	largeFromFiles = 100
	largeFromLines = 12_000
)

// The reasons a review is confirmed before it runs. VERBATIM: the renderer words each one.
const (
	NoticeNothing  = "nothing_to_review"
	NoticeDocsOnly = "docs_only"
	NoticeLarge    = "large"
	NoticeDraft    = "draft"
	NoticeClosed   = "closed"
)

// documentExtensions are prose. A change of nothing else has no code to review.
var documentExtensions = []string{".md", ".mdx", ".markdown", ".txt", ".rst", ".adoc"}

// Plan is how one pull request will be read.
type Plan struct {
	// Files is every file in the diff; Reviewable, those with something to review in them — not a
	// lock file, not generated, not binary. Lines counts the added and removed lines of those.
	Files      int
	Reviewable int
	Lines      int
	// Parts is the split, each a group of files. Empty means one reviewer reads the change whole.
	Parts []PlannedPart
	// Notices are the reasons to ask before running, in the order above. Empty for the ordinary
	// pull request, which is not asked about.
	Notices []string
}

// PlannedPart is one reviewer's share.
type PlannedPart struct {
	Label string
	Files []git.FileDiff
}

// PlanReview decides how a change is read at a level.
func PlanReview(files []git.FileDiff, level findings.Level, status string) Plan {
	reviewable := make([]git.FileDiff, 0, len(files))
	lines, code := 0, false
	for _, file := range files {
		changed := changedLines(file)
		if _, skipped := git.SkipReason(git.PathOf(file)); skipped || changed == 0 {
			continue
		}
		reviewable = append(reviewable, file)
		lines += changed
		code = code || !isDocument(git.PathOf(file))
	}

	plan := Plan{
		Files: len(files), Reviewable: len(reviewable), Lines: lines,
		Parts:   split(reviewable, lines, level),
		Notices: make([]string, 0, 2),
	}
	switch {
	case len(reviewable) == 0:
		plan.Notices = append(plan.Notices, NoticeNothing)
	case !code:
		plan.Notices = append(plan.Notices, NoticeDocsOnly)
	case len(reviewable) > largeFromFiles || lines > largeFromLines:
		plan.Notices = append(plan.Notices, NoticeLarge)
	}
	switch status {
	case providers.StatusDraft:
		plan.Notices = append(plan.Notices, NoticeDraft)
	case providers.StatusClosed, providers.StatusMerged:
		plan.Notices = append(plan.Notices, NoticeClosed)
	}
	return plan
}

// Calls estimates the model calls the plan costs: one per reviewer, one across the parts when the
// change is split and there is an index to read from, and the verifier's when the level has one.
// An estimate, and said as one: a repair round or a finding-free review moves it by one.
func (p Plan) Calls(level findings.Level, indexed, verifies bool) int {
	calls := max(1, len(p.Parts))
	if len(p.Parts) > 1 && indexed {
		calls++
	}
	if contract, bounded := level.Contract(); bounded && verifies && len(contract.Verified) > 0 {
		calls++
	}
	return calls
}

func changedLines(file git.FileDiff) int {
	changed := 0
	for _, hunk := range file.Hunks {
		for _, line := range hunk.Lines {
			if line.Origin == "+" || line.Origin == "-" {
				changed++
			}
		}
	}
	return changed
}

func isDocument(filePath string) bool {
	return slices.Contains(documentExtensions, strings.ToLower(path.Ext(filePath)))
}

// split groups the reviewable files, or answers nothing when one reviewer is enough.
//
// By path, in order: files of one package or one folder sit next to each other when sorted, so a
// reviewer gets code that belongs together without anything here knowing what a package is. When
// the change has more files than the level's reviewers can take at their usual share, the parts
// grow instead of files being left out — a file nobody reads is worse than a reviewer with eight.
func split(reviewable []git.FileDiff, lines int, level findings.Level) []PlannedPart {
	how, splits := partitions[level]
	if !splits || len(reviewable) < 2 || (len(reviewable) <= how.fromFiles && lines <= how.fromLines) {
		return []PlannedPart{}
	}

	sorted := slices.Clone(reviewable)
	slices.SortStableFunc(sorted, func(a, b git.FileDiff) int {
		return strings.Compare(git.PathOf(a), git.PathOf(b))
	})

	count := min(how.maxParts, max(2, (len(sorted)+how.perPart-1)/how.perPart))
	parts := make([]PlannedPart, 0, count)
	for i := range count {
		// Balanced: the first `len % count` parts take one more.
		from, to := i*len(sorted)/count, (i+1)*len(sorted)/count
		group := sorted[from:to]
		parts = append(parts, PlannedPart{
			Label: fmt.Sprintf("%d/%d %s (%d archivo(s))", i+1, count, commonFolder(group), len(group)),
			Files: group,
		})
	}
	return parts
}

// commonFolder is the deepest folder every file of a group is under, or "varias carpetas".
func commonFolder(files []git.FileDiff) string {
	common := strings.Split(path.Dir(git.PathOf(files[0])), "/")
	for _, file := range files[1:] {
		segments := strings.Split(path.Dir(git.PathOf(file)), "/")
		shared := 0
		for shared < len(common) && shared < len(segments) && common[shared] == segments[shared] {
			shared++
		}
		common = common[:shared]
	}
	switch folder := strings.Join(common, "/"); folder {
	case "":
		return "varias carpetas"
	case ".":
		return "raíz"
	default:
		return folder
	}
}

// reviewParts renders each planned part as a reviewer reads it, and the coverage of all of them
// together — the stats line's raw material, as one review's is.
func reviewParts(plan Plan, all []git.FileDiff) ([]ai.ReviewPart, git.DiffCoverage) {
	parts := make([]ai.ReviewPart, 0, len(plan.Parts))
	// Touched is the whole change, and what is in no part is what was never going to be read: a
	// lock file, a generated one, a binary.
	coverage := git.DiffCoverage{Touched: len(all), Excluded: make([]string, 0, 4)}
	inPart := make(map[string]bool, plan.Reviewable)

	for _, planned := range plan.Parts {
		diff, own := git.ShapeForPrompt(planned.Files, git.PromptBudgetChars, nil)
		names := make([]string, 0, len(planned.Files))
		for _, file := range planned.Files {
			names = append(names, git.PathOf(file))
			inPart[git.PathOf(file)] = true
		}
		parts = append(parts, ai.ReviewPart{
			Label: planned.Label, Files: names, Diff: diff,
			CodeContext: git.RenderChangeContext(planned.Files, git.ChangeContextBudgetChars),
		})

		coverage.Shown += own.Shown
		coverage.Truncated += own.Truncated
		coverage.Excluded = append(coverage.Excluded, own.Excluded...)
		coverage.Omitted = append(coverage.Omitted, own.Omitted...)
	}
	for _, file := range all {
		if name := git.PathOf(file); !inPart[name] {
			coverage.Excluded = append(coverage.Excluded, name)
		}
	}
	return parts, coverage
}
