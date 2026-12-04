package git

// What a review's findings are checked against (REVIEW-041).
//
// A model asked to review a diff can cite a line that is not there. Everything needed to catch that
// is already in the parsed diff: the file as it now reads, the lines the change removed, and — by
// the same indentation reading that quotes the code around a change (`GIT-033`) — the declarations
// the change sits in. Nothing here touches the filesystem.

// SourceLine is one line of a changed file as it now reads.
type SourceLine struct {
	Number  int
	Content string
}

// ReviewSource is one changed file, in the three views grounding needs.
type ReviewSource struct {
	// Path is the file's path as the prompt showed it.
	Path string
	// Lines is the new side. The whole file when the diff carries whole-file context, the hunks
	// alone when it came from a provider.
	Lines []SourceLine
	// Blocks are the declarations the change sits in, as inclusive line-number ranges.
	Blocks [][2]int
	// Removed holds the lines the change deleted.
	Removed []string
}

// ParseDiffText parses a diff that arrived as text — a provider's own, for a review with no clone.
// A shape the parser does not recognise answers no files, never an error.
func ParseDiffText(diffText string) []FileDiff {
	return parseUnifiedDiff(diffText)
}

// ReviewSources is every changed file a finding can be checked against.
func ReviewSources(files []FileDiff) []ReviewSource {
	sources := make([]ReviewSource, 0, len(files))
	for _, file := range files {
		sources = append(sources, reviewSource(file))
	}
	return sources
}

func reviewSource(file FileDiff) ReviewSource {
	source := ReviewSource{
		Path:    displayPath(file),
		Lines:   make([]SourceLine, 0, 256),
		Blocks:  make([][2]int, 0, 4),
		Removed: make([]string, 0, 16),
	}

	for _, hunk := range file.Hunks {
		for _, line := range hunk.Lines {
			if line.Origin == "-" {
				source.Removed = append(source.Removed, line.Content)
			}
		}
	}

	lines := newSide(file)
	for i, line := range lines {
		source.Lines = append(source.Lines, SourceLine{Number: int(line.number), Content: line.content})

		if !line.changed {
			continue
		}
		if last := len(source.Blocks) - 1; last >= 0 && int(line.number) <= source.Blocks[last][1] {
			// Already inside the block the previous change opened.
			continue
		}
		block := blockAround(lines, i)
		source.Blocks = append(source.Blocks, [2]int{int(lines[block[0]].number), int(lines[block[1]].number)})
	}
	return source
}
