package workspaces

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/gastonlarap-a11y/code-flow/backend/shared/docwalk"
	"github.com/gastonlarap-a11y/code-flow/backend/shared/extradirs"
)

// A review context read from a context folder (REVIEW-056).
//
// A context used to be only text someone pasted. One that names a context folder (WS-012) is read
// from disk each time a review is briefed instead, so the review judges against what the folder
// says today. What is read is decided by patterns the person writes, and is bounded: a folder is
// not a prompt.

const (
	// MaxFolderContextChars bounds one context read from a folder. Just under the size a pasted
	// context is cut to (`ai.maxContextChars`, 30 000), with room for the line that says where it
	// was read from: a folder is never worth more than a paste, and is cut here, at a file's edge
	// and saying so, rather than there in the middle of one.
	MaxFolderContextChars = 29_000
	// MaxFolderContextsChars bounds every folder context of one review together.
	MaxFolderContextsChars = 90_000
	// maxFolderContextFileBytes is the most read of one file. A longer one is read to here and
	// said to be cut.
	maxFolderContextFileBytes = 64 << 10
	// DefaultFolderContextPatterns is what a context with no pattern reads: the folder's Markdown.
	DefaultFolderContextPatterns = "*.md"
)

// ErrContextFolderNotInWorkspace refuses a review context reading another workspace's folder.
var ErrContextFolderNotInWorkspace = errors.New("that context folder is not one of this workspace's")

// ErrProjectNotInWorkspace refuses a review context limited to another workspace's project.
var ErrProjectNotInWorkspace = errors.New("that project is not one of this workspace's")

// FolderContextFile is one file a pattern matched, and what became of it.
type FolderContextFile struct {
	// Path is relative to the folder and `/`-separated.
	Path  string `json:"path"`
	Chars int    `json:"chars"`
	// Skipped is "" for a file that is read, or why it is not: `secret`, `binary`, `unreadable`,
	// `budget` (the context was already full).
	Skipped string `json:"skipped"`
	// Cut says the file was read only in part.
	Cut bool `json:"cut"`
}

// FolderContext is what a context reads from its folder: the text, and the account of it.
type FolderContext struct {
	Files []FolderContextFile `json:"files"`
	// Chars is the size of the text that enters the prompt.
	Chars int `json:"chars"`
	// Limit is the most one context may hold.
	Limit   int    `json:"limit"`
	Content string `json:"-"`
}

// folderPatterns splits what the person wrote — patterns separated by commas or line breaks — into
// the patterns themselves, the default when there is none.
func folderPatterns(raw string) []string {
	fields := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '\n' || r == '\r' })
	patterns := make([]string, 0, len(fields))
	for _, field := range fields {
		if pattern := strings.Trim(filepath.ToSlash(strings.TrimSpace(field)), "/"); pattern != "" {
			patterns = append(patterns, pattern)
		}
	}
	if len(patterns) == 0 {
		return []string{DefaultFolderContextPatterns}
	}
	return patterns
}

// matchesFolderPattern reports whether a file, by its path under the folder, is one a pattern names.
//
// A pattern is `[dir/]name`: name is a shell pattern for the file's own name (`*.md`, `ADR-*.md`),
// matched without regard to case, and dir — when given — is a folder the file must be somewhere
// under. So `*.md` is every Markdown file of the tree and `decisions/*.md` every one under
// `decisions/`, at any depth. Deliberately less than a glob language: there is no `**` to learn.
func matchesFolderPattern(pattern, relative string) bool {
	dir, name := path.Split(pattern)
	dir = strings.TrimSuffix(dir, "/")
	if dir != "" && !strings.HasPrefix(strings.ToLower(relative), strings.ToLower(dir)+"/") {
		return false
	}
	matched, err := path.Match(strings.ToLower(name), strings.ToLower(path.Base(relative)))
	// A malformed pattern matches nothing; the account of an empty context is what says so.
	return err == nil && matched
}

// folderContextCandidates lists the files of root the patterns could name, by their path under it.
//
// A pattern with a folder in front is walked from that folder, not from root: the walk stops at
// `docwalk.MaxDocuments` files, and in a large folder that many came before the pattern's own — so
// `projects/x/decisions/*.md` matched nothing in a repository of a few thousand files, without a
// word. A pattern with no folder, or one whose folder is not there as written (the match folds
// case, the disk may not), is still walked from root.
func folderContextCandidates(ctx context.Context, root string, patterns []string) ([]string, error) {
	seen := make(map[string]bool)
	candidates := make([]string, 0, 16)
	walked := make(map[string]bool)

	for _, pattern := range patterns {
		dir := strings.TrimSuffix(path.Dir(pattern), "/")
		if dir == "." || !filepath.IsLocal(filepath.FromSlash(dir)) {
			dir = ""
		}
		start := filepath.Join(root, filepath.FromSlash(dir))
		if info, err := os.Stat(start); dir != "" && (err != nil || !info.IsDir()) {
			dir, start = "", root
		}
		if walked[dir] {
			continue
		}
		walked[dir] = true

		found, err := docwalk.List(ctx, start, "")
		if err != nil {
			return nil, err
		}
		for _, relative := range found {
			if dir != "" {
				relative = dir + "/" + relative
			}
			if !seen[relative] {
				seen[relative] = true
				candidates = append(candidates, relative)
			}
		}
	}

	sort.Strings(candidates)
	return candidates, nil
}

// ReadFolderContext reads the files of root that patterns name into one text, each under a line
// naming it, until budget characters are used.
//
// Never read: what `docwalk` prunes (`.git`, `node_modules`…), a credential file (SEC-017), and a
// file that is not text. The account lists every match, read or not, so the person sees what a
// pattern costs before a review pays for it.
func ReadFolderContext(ctx context.Context, root, patterns string, budget int) (FolderContext, error) {
	out := FolderContext{Files: make([]FolderContextFile, 0, 8), Limit: MaxFolderContextChars}
	budget = min(budget, MaxFolderContextChars)

	wanted := folderPatterns(patterns)
	all, err := folderContextCandidates(ctx, root, wanted)
	if err != nil {
		return out, err
	}

	text := &strings.Builder{}
	for _, relative := range all {
		matched := false
		for _, pattern := range wanted {
			if matchesFolderPattern(pattern, relative) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}

		file := FolderContextFile{Path: relative}
		switch {
		case extradirs.Secret(relative):
			file.Skipped = "secret"
		case out.Chars >= budget:
			file.Skipped = "budget"
		default:
			body, cut, readErr := readFolderContextFile(filepath.Join(root, filepath.FromSlash(relative)))
			switch {
			case readErr != nil:
				file.Skipped = "unreadable"
			case body == "":
				file.Skipped = "binary"
			default:
				header := fmt.Sprintf("\n--- %s ---\n", relative)
				room := budget - out.Chars - utf8.RuneCountInString(header)
				if room <= 0 {
					file.Skipped = "budget"
					break
				}
				if runes := []rune(body); len(runes) > room {
					body, cut = string(runes[:room]), true
				}
				if cut {
					body += "\n… (the rest of this file was left out)"
				}
				file.Chars, file.Cut = utf8.RuneCountInString(body), cut
				text.WriteString(header)
				text.WriteString(body)
				text.WriteString("\n")
				out.Chars = utf8.RuneCountInString(text.String())
			}
		}
		out.Files = append(out.Files, file)
	}

	left := 0
	for _, file := range out.Files {
		if file.Skipped == "budget" {
			left++
		}
	}
	if left > 0 {
		fmt.Fprintf(text, "\n… (%d more file(s) of this folder were left out: the context is full)\n", left)
	}
	out.Content = strings.TrimSpace(text.String())
	out.Chars = utf8.RuneCountInString(out.Content)
	return out, nil
}

// readFolderContextFile reads a text file, up to its bound. A file that is not text — a NUL byte,
// or bytes that are not UTF-8 — answers "" and no error.
func readFolderContextFile(name string) (body string, cut bool, err error) {
	file, err := os.Open(name) //nolint:gosec // G304: a file the walk found under a folder the person registered
	if err != nil {
		return "", false, err
	}
	// Opened to be read: there is nothing a failed close could lose.
	defer func() { _ = file.Close() }()

	raw, err := io.ReadAll(io.LimitReader(file, maxFolderContextFileBytes+1))
	if err != nil {
		return "", false, err
	}
	if len(raw) > maxFolderContextFileBytes {
		raw, cut = raw[:maxFolderContextFileBytes], true
		// The cut may have fallen inside a character.
		for len(raw) > 0 && !utf8.Valid(raw) && len(raw) > maxFolderContextFileBytes-utf8.UTFMax {
			raw = raw[:len(raw)-1]
		}
	}
	if bytes.IndexByte(raw, 0) >= 0 || !utf8.Valid(raw) {
		return "", false, nil
	}
	return strings.TrimSpace(string(raw)), cut, nil
}

// ReviewContextsForPrompt answers a workspace's review contexts as a review is briefed with them:
// a pasted one as it is stored, and one that reads a context folder with what the folder holds now.
//
// A context whose folder is gone, switched off or unreadable comes back with no content, which a
// briefing leaves out — a review is never refused for a folder it was only going to read.
//
// projectID is the project under review (REVIEW-057): a context limited to another project is left
// out, and with "" — a review with no project, as one made from a pasted link — so is every
// limited one. The limit is applied before anything is read, so another project's folder costs
// this review neither time nor budget.
func (s *Store) ReviewContextsForPrompt(ctx context.Context, workspaceID, projectID string) ([]ReviewContext, error) {
	all, err := s.ListReviewContexts(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	stored := make([]ReviewContext, 0, len(all))
	for _, row := range all {
		if row.ProjectID == "" || row.ProjectID == projectID {
			stored = append(stored, row)
		}
	}

	budget := MaxFolderContextsChars
	for i := range stored {
		row := &stored[i]
		if row.FolderID == "" || !row.Enabled {
			continue
		}
		note := strings.TrimSpace(row.Content)
		row.Content = ""

		folder, err := s.GetContextFolder(ctx, row.FolderID)
		if err != nil || !folder.Enabled || folder.WorkspaceID != workspaceID || budget <= 0 {
			continue
		}
		read, err := ReadFolderContext(ctx, folder.Path, row.Patterns, budget)
		if err != nil || read.Content == "" {
			continue
		}
		budget -= read.Chars
		// What the person wrote on the context says how to read what follows.
		row.Content = strings.TrimSpace(note + "\n(read from " + folder.Path + ")\n" + read.Content)
	}
	return stored, nil
}

// PreviewFolderContext is the account of what a context would read from a folder with patterns,
// for the editor: nothing is stored.
func (s *Store) PreviewFolderContext(ctx context.Context, folderID, patterns string) (FolderContext, error) {
	folder, err := s.GetContextFolder(ctx, folderID)
	if err != nil {
		return FolderContext{}, err
	}
	return ReadFolderContext(ctx, folder.Path, patterns, MaxFolderContextChars)
}
