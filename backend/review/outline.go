package review

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/gastonlarap-a11y/code-flow/backend/git"
	"github.com/gastonlarap-a11y/code-flow/backend/repomap"
)

// What a change touches and who uses it (REVIEW-051).
//
// A diff shows the lines that changed. It does not show the caller, three packages away, that
// still passes the argument the change removed — and that file is not in the pull request, so no
// reviewer of the diff is ever shown it. The repository's own file index knows both ends: what
// each changed file declares, and which other files mention those names.
//
// Best-effort throughout, and said so to whoever reads it: the index is of the local checkout,
// which may be on another branch than the pull request, so a declaration is matched by the lines
// the change touches on either side and never trusted for more than "look here".

// Maps reads a repository's file index.
type Maps interface {
	Snapshot(ctx context.Context, rootPath string) (*repomap.Snapshot, repomap.Build, error)
}

// The outline's bounds. It rides beside a diff that already has a budget of its own, and its job
// is to point, not to quote: a dozen declarations with a handful of uses each is what a reviewer
// can actually follow up.
const (
	outlineBudgetChars    = 12_000
	outlineDeclsPerFile   = 8
	outlineUsesPerDecl    = 6
	outlineChangesPerDecl = 10
	outlineLineChars      = 160
)

// outline lists the declarations the change touches and where each is used, or "" when the
// repository has no index to read them from. It never fails a review.
func (d PipelineDeps) outline(ctx context.Context, repoPath string, files []git.FileDiff) string {
	if d.Maps == nil {
		return ""
	}
	snapshot, build, err := d.Maps.Snapshot(ctx, repoPath)
	if err != nil || snapshot == nil || !build.Grammars {
		// No index, or a build without grammars, where no file has declarations: the review is
		// the one it was before this existed.
		return ""
	}
	return renderOutline(snapshot, files)
}

func renderOutline(snapshot *repomap.Snapshot, files []git.FileDiff) string {
	changed := make(map[string]bool, len(files))
	for _, file := range files {
		changed[git.PathOf(file)] = true
	}

	out := &strings.Builder{}
	for _, file := range files {
		name := git.PathOf(file)
		if _, skipped := git.SkipReason(name); skipped || isDocument(name) {
			continue
		}
		detail := snapshot.File(name)
		if detail == nil || !detail.Parsed {
			continue
		}
		touched := touchedDeclarations(detail.Declarations, file)
		if len(touched) == 0 {
			continue
		}

		section := &strings.Builder{}
		fmt.Fprintf(section, "%s\n", name)
		for _, row := range touched {
			writeDeclaration(section, snapshot, name, row, file, changed)
		}
		if out.Len()+section.Len() > outlineBudgetChars {
			out.WriteString("… (more changed declarations were left out for room)\n")
			break
		}
		out.WriteString(section.String())
	}
	return strings.TrimRight(out.String(), "\n")
}

// touchedDeclarations are the declarations with a changed line inside them, innermost only: a
// method that changed is named, and the class around it is not named a second time for it.
func touchedDeclarations(rows []repomap.OutlineRow, file git.FileDiff) []repomap.OutlineRow {
	numbers := changedNumbers(file)
	holds := func(row repomap.OutlineRow) bool {
		return slices.ContainsFunc(numbers, func(n int) bool { return row.Line <= n && n <= row.EndLine })
	}

	touched := make([]repomap.OutlineRow, 0, outlineDeclsPerFile)
	for i, row := range rows {
		if !holds(row) {
			continue
		}
		inner := slices.ContainsFunc(rows[i+1:], func(other repomap.OutlineRow) bool {
			return other.Depth > row.Depth && row.Line <= other.Line && other.EndLine <= row.EndLine && holds(other)
		})
		if inner {
			continue
		}
		if touched = append(touched, row); len(touched) == outlineDeclsPerFile {
			break
		}
	}
	return touched
}

// changedNumbers are the line numbers the change touches, on both sides. Both, because the index
// is of the local checkout: on the pull request's branch the new side's numbers are the file's, on
// the base branch the old side's are. Either way a changed line lands in its declaration.
func changedNumbers(file git.FileDiff) []int {
	numbers := make([]int, 0, 32)
	for _, hunk := range file.Hunks {
		for _, line := range hunk.Lines {
			switch {
			case line.Origin == "+" && line.NewLineNo != nil:
				numbers = append(numbers, int(*line.NewLineNo))
			case line.Origin == "-" && line.OldLineNo != nil:
				numbers = append(numbers, int(*line.OldLineNo))
			}
		}
	}
	return numbers
}

func writeDeclaration(
	out *strings.Builder, snapshot *repomap.Snapshot, filePath string, row repomap.OutlineRow, file git.FileDiff, changed map[string]bool,
) {
	signature := row.Signature
	if strings.TrimSpace(signature) == "" {
		signature = row.Name
	}
	fmt.Fprintf(out, "  %s   [lines %d–%d]\n", clipLine(signature), row.Line, row.EndLine)

	uses := snapshot.Usages(row.Name, filePath, outlineUsesPerDecl).Usages
	if len(uses) == 0 {
		out.WriteString("    (no use found in another file)\n")
		return
	}

	for _, line := range changesInside(file, row) {
		fmt.Fprintf(out, "    %s\n", line)
	}
	out.WriteString("    used in:\n")
	for _, use := range uses {
		fmt.Fprintf(out, "      %s:%d", use.Path, use.Line)
		if within := strings.TrimSpace(use.Within); within != "" {
			fmt.Fprintf(out, ", in %s", clipLine(within))
		}
		if changed[use.Path] {
			out.WriteString(" (also changed in this pull request)")
		}
		if !use.Confirmed {
			out.WriteString(" (by name only)")
		}
		out.WriteString("\n")
	}
}

// changesInside are the removed and added lines of a declaration, as the diff wrote them.
func changesInside(file git.FileDiff, row repomap.OutlineRow) []string {
	lines := make([]string, 0, outlineChangesPerDecl)
	for _, hunk := range file.Hunks {
		for _, line := range hunk.Lines {
			var number int
			switch {
			case line.Origin == "+" && line.NewLineNo != nil:
				number = int(*line.NewLineNo)
			case line.Origin == "-" && line.OldLineNo != nil:
				number = int(*line.OldLineNo)
			default:
				continue
			}
			if number < row.Line || number > row.EndLine || strings.TrimSpace(line.Content) == "" {
				continue
			}
			if len(lines) == outlineChangesPerDecl {
				return append(lines, "… (more changed lines)")
			}
			lines = append(lines, clipLine(line.Origin+" "+strings.TrimRight(line.Content, "\r\n")))
		}
	}
	return lines
}

func clipLine(text string) string {
	return oneLine(text, outlineLineChars)
}
