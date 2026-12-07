package workspaces

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gastonlarap-a11y/code-flow/backend/bridge"
)

// Context folders (WS-012): the folders outside a repository that a workspace's agents are handed
// — a team's architecture notes, a repository of templates, a sibling repository. New since the
// port. The feature knows nothing of what a folder holds: what it is for is a line the person
// writes, and the agent is told to read the folder's own instructions before working in it.

// ContextFolder is one of a workspace's context folders.
type ContextFolder struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	Path        string `json:"path"`
	// Purpose is what the folder is for and when to turn to it, in the person's words: it is what
	// lets an agent decide by itself.
	Purpose string `json:"purpose"`
	// Writable says an agent may change what is in it. Off unless the person turns it on.
	Writable bool `json:"writable"`
	// ClosingOnly narrows Writable to a pipeline's context step (WS-013, TASK-020): every other
	// agent — a console, a turn that plans, writes or reviews — is handed the folder to read.
	// It means nothing on a folder that is not writable, and is stored off for one.
	ClosingOnly bool   `json:"closing_only"`
	Enabled     bool   `json:"enabled"`
	CreatedAt   string `json:"created_at"`
}

var (
	// ErrContextFolderPath refuses a folder that is not an absolute path to an existing directory.
	ErrContextFolderPath = errors.New("a context folder must be an existing folder, given by its full path")
	// ErrContextFolderTooWide refuses a folder that would hand an agent the whole machine or the
	// person's whole home.
	ErrContextFolderTooWide = errors.New("that folder is too wide to hand to an agent: choose a folder inside it")
	// ErrContextFolderCredentials refuses a folder that credentials are kept in.
	ErrContextFolderCredentials = errors.New("that folder holds credentials and cannot be handed to an agent")
	// ErrContextFolderDuplicate refuses the same folder twice in one workspace.
	ErrContextFolderDuplicate = errors.New("this workspace already has that folder")
)

// credentialFolders are the folders under a home that hold credentials by convention.
var credentialFolders = []string{".ssh", ".aws", ".gnupg", ".kube", ".docker", ".config/gcloud", ".azure"}

// CleanContextFolder answers path as it is saved, or why it cannot be a context folder. home is
// the person's home folder, "" when unknown.
//
// Symlinks are not resolved: the path saved is the one the person chose and the one the agent is
// told, and the checks below are about what that path names.
func CleanContextFolder(path, home string) (string, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" || !filepath.IsAbs(trimmed) {
		return "", ErrContextFolderPath
	}
	clean := filepath.Clean(trimmed)
	info, err := os.Stat(clean)
	if err != nil || !info.IsDir() {
		return "", ErrContextFolderPath
	}
	if clean == filepath.VolumeName(clean)+string(filepath.Separator) {
		return "", ErrContextFolderTooWide
	}
	if home == "" {
		return clean, nil
	}
	home = filepath.Clean(home)
	if clean == home || within(home, clean) {
		// The home itself, or a folder the home is inside of (`/Users`).
		return "", ErrContextFolderTooWide
	}
	for _, name := range credentialFolders {
		folder := filepath.Join(home, filepath.FromSlash(name))
		if clean == folder || within(clean, folder) {
			return "", ErrContextFolderCredentials
		}
	}
	return clean, nil
}

// within reports whether path is strictly inside folder.
func within(path, folder string) bool {
	rel, err := filepath.Rel(folder, path)
	if err != nil || rel == "." {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// ContextNote is what an agent is told about the folders it was handed, "" when there are none.
//
// One text for a console and for an unattended turn, so both read the same rules. It names no
// kind of folder: what each is for is the person's own line.
func ContextNote(folders []ContextFolder) string {
	if len(folders) == 0 {
		return ""
	}
	var note strings.Builder
	note.WriteString("CONTEXT FOLDERS\n")
	// "Before you decide how": told only that it may look, an agent plans first and looks when
	// something is missing — which is after the plan that should have followed the folder.
	note.WriteString("Besides the folder you work in, you can reach the folders below. " +
		"Before you decide how to do what you were asked, check which of them bear on it — do not wait to be told — " +
		"and say in your answer which ones you consulted.\n\n")
	for _, folder := range folders {
		purpose := strings.Join(strings.Fields(folder.Purpose), " ")
		if purpose == "" {
			purpose = "(no description given)"
		}
		access := "read only: do not create, change or delete anything in it"
		switch {
		case folder.Writable && folder.ClosingOnly:
			access = "read only for you: it is brought up to date by a separate step after the work, so do not create, change or delete anything in it"
		case folder.Writable:
			access = "you may change files in it"
		}
		fmt.Fprintf(&note, "- %s — %s (%s)\n", folder.Path, purpose, access)
	}
	note.WriteString("\nRules for these folders:\n" +
		"- Before working in one, read its AGENTS.md, CLAUDE.md or README and follow it.\n" +
		"- Run its tools from inside that folder, not from the one you work in.\n" +
		"- Never read credential files in them (.env, keys, .ssh), and never commit or publish there unless asked.")
	return note.String()
}

// AgentsMayWrite reports whether an agent that is handed the folder beside its own — a console, an
// ordinary turn — may change it. A pipeline's context step works in the folder itself and is
// answered by Writable alone.
func (f ContextFolder) AgentsMayWrite() bool { return f.Writable && !f.ClosingOnly }

// ---- store ----------------------------------------------------------------------------------

// ListContextFolders returns a workspace's context folders, oldest first.
func (s *Store) ListContextFolders(ctx context.Context, workspaceID string) ([]ContextFolder, error) {
	out := make([]ContextFolder, 0, 4)
	err := s.db.Read(ctx, func(ctx context.Context, db *sql.DB) error {
		rows, err := db.QueryContext(ctx,
			`SELECT id, workspace_id, path, purpose, writable, closing_only, enabled, created_at
			   FROM workspace_context_folders WHERE workspace_id = ? ORDER BY created_at, id`, workspaceID)
		if err != nil {
			return fmt.Errorf("list context folders: %w", err)
		}
		defer func() { _ = rows.Close() }()

		for rows.Next() {
			var f ContextFolder
			if err := rows.Scan(&f.ID, &f.WorkspaceID, &f.Path, &f.Purpose, &f.Writable, &f.ClosingOnly, &f.Enabled, &f.CreatedAt); err != nil {
				return fmt.Errorf("scan context folder: %w", err)
			}
			out = append(out, f)
		}
		return rows.Err()
	})
	return out, err
}

// GetContextFolder returns one context folder, or ErrNotFound.
func (s *Store) GetContextFolder(ctx context.Context, id string) (ContextFolder, error) {
	var f ContextFolder
	err := s.db.Read(ctx, func(ctx context.Context, db *sql.DB) error {
		err := db.QueryRowContext(ctx,
			`SELECT id, workspace_id, path, purpose, writable, closing_only, enabled, created_at
			   FROM workspace_context_folders WHERE id = ?`, id).
			Scan(&f.ID, &f.WorkspaceID, &f.Path, &f.Purpose, &f.Writable, &f.ClosingOnly, &f.Enabled, &f.CreatedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get context folder: %w", err)
		}
		return nil
	})
	return f, err
}

// UpsertContextFolder creates or updates a context folder. The same path twice in one workspace
// is ErrContextFolderDuplicate.
func (s *Store) UpsertContextFolder(ctx context.Context, id *string, f ContextFolder) (ContextFolder, error) {
	// Narrowing a permission that was not given narrows nothing.
	f.ClosingOnly = f.ClosingOnly && f.Writable
	err := s.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var other string
		err := tx.QueryRowContext(ctx,
			`SELECT id FROM workspace_context_folders WHERE workspace_id = ? AND path = ?`, f.WorkspaceID, f.Path).Scan(&other)
		switch {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return fmt.Errorf("check context folder: %w", err)
		case id == nil || other != *id:
			return ErrContextFolderDuplicate
		}

		if id != nil && *id != "" {
			f.ID = *id
			result, err := tx.ExecContext(ctx,
				`UPDATE workspace_context_folders SET path = ?, purpose = ?, writable = ?, closing_only = ?, enabled = ? WHERE id = ?`,
				f.Path, f.Purpose, boolToInt(f.Writable), boolToInt(f.ClosingOnly), boolToInt(f.Enabled), f.ID)
			if err != nil {
				return fmt.Errorf("update context folder: %w", err)
			}
			if affected, _ := result.RowsAffected(); affected == 0 {
				return ErrNotFound
			}
			return tx.QueryRowContext(ctx,
				`SELECT workspace_id, created_at FROM workspace_context_folders WHERE id = ?`, f.ID).
				Scan(&f.WorkspaceID, &f.CreatedAt)
		}

		f.ID = newID()
		f.CreatedAt = s.clock.Now()
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO workspace_context_folders (id, workspace_id, path, purpose, writable, closing_only, enabled, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			f.ID, f.WorkspaceID, f.Path, f.Purpose, boolToInt(f.Writable), boolToInt(f.ClosingOnly), boolToInt(f.Enabled), f.CreatedAt); err != nil {
			return fmt.Errorf("create context folder: %w", err)
		}
		return nil
	})
	return f, err
}

// DeleteContextFolder removes one.
func (s *Store) DeleteContextFolder(ctx context.Context, id string) error {
	return s.update(ctx, `DELETE FROM workspace_context_folders WHERE id = ?`, id)
}

// ---- commands -------------------------------------------------------------------------------

func registerContextFolders(r *bridge.Registry, deps Deps) {
	r.Add("list_context_folders", func(ctx context.Context, p bridge.Params) (any, error) {
		workspaceID, err := bridge.Arg[string](p, "workspaceId")
		if err != nil {
			return nil, err
		}
		return deps.Store.ListContextFolders(ctx, workspaceID)
	})

	r.Add("upsert_context_folder", func(ctx context.Context, p bridge.Params) (any, error) {
		id, err := bridge.OptionalArg[string](p, "id")
		if err != nil {
			return nil, err
		}
		workspaceID, path, err := twoStrings(p, "workspaceId", "path")
		if err != nil {
			return nil, err
		}
		folder := ContextFolder{WorkspaceID: workspaceID}
		if folder.Purpose, err = bridge.ArgOr(p, "purpose", ""); err != nil {
			return nil, err
		}
		if folder.Writable, err = bridge.ArgOr(p, "writable", false); err != nil {
			return nil, err
		}
		if folder.ClosingOnly, err = bridge.ArgOr(p, "closingOnly", false); err != nil {
			return nil, err
		}
		if folder.Enabled, err = bridge.ArgOr(p, "enabled", true); err != nil {
			return nil, err
		}
		home, _ := os.UserHomeDir() // unknown home: the checks that need it are skipped
		if folder.Path, err = CleanContextFolder(path, home); err != nil {
			return nil, err
		}
		folder.Purpose = strings.TrimSpace(folder.Purpose)
		saved, err := deps.Store.UpsertContextFolder(ctx, id, folder)
		if id != nil {
			return saved, notFoundAsError("context folder", *id, err)
		}
		return saved, err
	})

	r.Add("delete_context_folder", func(ctx context.Context, p bridge.Params) (any, error) {
		id, err := bridge.Arg[string](p, "id")
		if err != nil {
			return nil, err
		}
		return nil, notFoundAsError("context folder", id, deps.Store.DeleteContextFolder(ctx, id))
	})
}
