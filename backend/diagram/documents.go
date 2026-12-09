// Package diagram is the process-diagram editor's backend, and it is deliberately two commands.
//
// A diagram is a file in the user's folder — `checkout.mmd` beside the code it describes —
// so opening, saving and creating one are the file commands that already exist
// (`read_file_text`, `write_file_text`, `create_file`), the same ones the schema designer uses and
// the same path guards. Drawing, the stencils and the export live in the renderer, which is where
// the canvas is.
//
// That leaves two things a webview cannot do, or that no file command does: walking the folder,
// and deleting a document — which is this package's rather than a file command because it removes
// documents and nothing else (DIAG-020). Hence no `Deps` struct — the package has nothing to
// inject, and an empty one would only look like something was missing.
//
// The feature is specified in `docs/business-rules/16-diagrams.md` (`DIAG-*`). It is not a port:
// CodeFlow 2.x had no diagram editor, so there is no C# original to match and no `BUG-*` to
// preserve.
package diagram

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/gastonlarap-a11y/code-flow/backend/shared/docwalk"
)

// documentSuffix is what a diagram document is called (DIAG-002).
//
// `.mmd` is Mermaid's own extension, and the file really is Mermaid — the point of the format is
// that anything which reads Mermaid can read these, a model included. It was `.diagram.json` while
// the editor wrote a private format of its own.
//
// Matched as a suffix rather than an extension because `docwalk` takes one either way, and a
// multi-dot name would need it. `filepath.Ext` would do here; the shared walk does not care.
const documentSuffix = ".mmd"

// archifySuffix is an Archify document the editor shows rather than edits (ARCHIFY-005): one
// suffix, so unrelated JSON — a workflow export, a state machine — is never picked up as one.
const archifySuffix = ".archify.json"

// ListDocuments walks a folder for diagram documents (DIAG-002): the editor's Mermaid files and the
// Archify documents the code map writes beside them.
//
// Project-relative, sorted, `/`-separated on every platform, bounded by `docwalk`'s limits, with
// the directories nobody keeps documents in pruned rather than filtered.
func ListDocuments(ctx context.Context, rootPath string) ([]string, error) {
	return docwalk.List(ctx, rootPath, documentSuffix, archifySuffix)
}

// DeleteDocument removes one diagram document from a folder (DIAG-020).
//
// It is not a way to delete files: only a regular file whose name ends as a document's does — the
// suffixes ListDocuments answers — is removed, and never a directory or a link. The folder it sat
// in stays, empty or not: git does not track one, and the picker does not show one.
//
// os.Root does the containing, at the moment of the removal: a `..`, an absolute path or a link
// that leads out of the folder is refused by it rather than by a check made a moment earlier.
func DeleteDocument(rootPath, relPath string) error {
	rel := filepath.FromSlash(strings.TrimSpace(relPath))
	if !isDocument(rel) {
		return fmt.Errorf("not a diagram document: %s", relPath)
	}
	if !filepath.IsLocal(rel) {
		return fmt.Errorf("path escapes the folder: %s", relPath)
	}
	root, err := os.OpenRoot(strings.TrimSpace(rootPath))
	if err != nil {
		return fmt.Errorf("no such folder: %s", rootPath)
	}
	// A directory handle opened only to be removed through; the removal's result is the one
	// that matters.
	defer func() { _ = root.Close() }()

	info, err := root.Lstat(rel)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("no such document: %s", relPath)
	case err != nil:
		return fmt.Errorf("reading %s: %w", relPath, err)
	case !info.Mode().IsRegular():
		return fmt.Errorf("not a diagram document: %s", relPath)
	}
	if err := root.Remove(rel); err != nil {
		return fmt.Errorf("deleting %s: %w", relPath, err)
	}
	return nil
}

// isDocument reports whether a path is named as a document ListDocuments would answer, and names
// something before its suffix.
func isDocument(path string) bool {
	name := strings.ToLower(filepath.Base(path))
	for _, suffix := range []string{documentSuffix, archifySuffix} {
		if strings.HasSuffix(name, suffix) && len(name) > len(suffix) {
			return true
		}
	}
	return false
}
