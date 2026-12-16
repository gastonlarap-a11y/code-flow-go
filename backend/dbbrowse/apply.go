package dbbrowse

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/gastonlarap-a11y/coraflow/backend/dbml"
)

// Writing the grid's pending edits back, in one transaction (DBB-007, DBB-008).

// RowKey picks out one row by its key columns.
type RowKey struct {
	Key map[string]*string `json:"key"`
}

// RowUpdate sets some columns of one row.
type RowUpdate struct {
	Key map[string]*string `json:"key"`
	Set map[string]*string `json:"set"`
}

// Changes are the edits a grid has pending.
type Changes struct {
	Updates []RowUpdate          `json:"updates"`
	Inserts []map[string]*string `json:"inserts"`
	Deletes []RowKey             `json:"deletes"`
}

// ApplyResult says what a save did, or — for a dry run — what it would run.
type ApplyResult struct {
	Statements []string `json:"statements"`
	Updated    int64    `json:"updated"`
	Inserted   int64    `json:"inserted"`
	Deleted    int64    `json:"deleted"`
}

// ErrNoKey refuses an edit to a table with nothing that picks out one row (DBB-007).
var ErrNoKey = errors.New("this table has no primary key or unique column, so a row cannot be picked out to change")

// ErrNotOneRow undoes a save in which an edit did not touch exactly the one row it named.
var ErrNotOneRow = errors.New("the save was undone")

// ErrForeignTable refuses a change to an IRIS foreign table: IRIS reads one but does not compile an
// UPDATE or a DELETE of it (measured on 2026.2). The table it projects is written through a
// connection to its own server.
var ErrForeignTable = errors.New("this is an IRIS foreign table, which IRIS can read but not write: connect to the server it reads from to change it")

// statement is one write, as it runs and as it is shown.
type statement struct {
	sql     string
	args    []any
	preview string
	// single is true for an UPDATE or DELETE, which must touch exactly one row.
	single bool
	kind   string
}

// Apply writes the changes in one transaction, or — with dryRun — only says what it would run.
//
// Deletes go first, then updates, then inserts: a row removed to make room for one with the same
// unique value has to be gone before the new one arrives. Every UPDATE and DELETE must touch exactly
// one row; one that touches none (the row changed under the grid) or several (the key was not one)
// undoes the whole save (DBB-008).
func (b *Browser) Apply(ctx context.Context, connectionID string, ref TableRef, changes Changes, dryRun bool) (_ ApplyResult, err error) {
	s, err := b.open(ctx, connectionID, false, needSchema)
	if err != nil {
		return ApplyResult{}, err
	}
	defer func() { b.release(ctx, s, err) }()

	if s.connection.ReadOnly {
		return ApplyResult{}, ErrReadOnly
	}
	table, err := s.table(ref)
	if err != nil {
		return ApplyResult{}, err
	}
	if table.Foreign != nil {
		return ApplyResult{}, ErrForeignTable
	}
	statements, err := s.plan(table, changes)
	if err != nil {
		return ApplyResult{}, err
	}

	result := ApplyResult{Statements: make([]string, 0, len(statements))}
	for _, st := range statements {
		result.Statements = append(result.Statements, st.preview)
	}
	if dryRun || len(statements) == 0 {
		return result, nil
	}

	tx, err := s.writeTx(ctx)
	if err != nil {
		return ApplyResult{}, failure("begin", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, st := range statements {
		timed, cancel := bounded(ctx)
		outcome, err := tx.ExecContext(timed, st.sql, st.args...)
		cancel()
		if err != nil {
			return ApplyResult{}, failure("save: "+st.preview, err)
		}
		affected, err := outcome.RowsAffected()
		if err != nil {
			return ApplyResult{}, failure("save", err)
		}
		if st.single && affected != 1 {
			return ApplyResult{}, fmt.Errorf("%w: %q touched %d rows instead of 1", ErrNotOneRow, st.preview, affected)
		}
		switch st.kind {
		case "update":
			result.Updated += affected
		case "delete":
			result.Deleted += affected
		default:
			result.Inserted += affected
		}
	}
	if err := tx.Commit(); err != nil {
		return ApplyResult{}, failure("commit", err)
	}
	return result, nil
}

// plan turns the changes into statements, checking every name against the schema.
func (s *session) plan(table dbml.SnapshotTable, changes Changes) ([]statement, error) {
	keys := keyColumns(table)
	if len(keys) == 0 && (len(changes.Updates) > 0 || len(changes.Deletes) > 0) {
		return nil, ErrNoKey
	}
	target := s.dialect.table(table.Schema, table.Name)
	out := make([]statement, 0, len(changes.Deletes)+len(changes.Updates)+len(changes.Inserts))

	for _, del := range changes.Deletes {
		where, args, preview, err := s.keyCondition(table, keys, del.Key, 0)
		if err != nil {
			return nil, err
		}
		out = append(out, statement{
			sql: "DELETE FROM " + target + " WHERE " + where, args: args,
			preview: "DELETE FROM " + target + " WHERE " + preview, single: true, kind: "delete",
		})
	}

	for _, update := range changes.Updates {
		names, err := orderedNames(table, update.Set)
		if err != nil {
			return nil, err
		}
		if len(names) == 0 {
			continue
		}
		sets := make([]string, 0, len(names))
		shown := make([]string, 0, len(names))
		args := make([]any, 0, len(names)+len(keys))
		for _, name := range names {
			c, _ := column(table, name)
			if dbml.IsBinaryType(c.Type) {
				return nil, fmt.Errorf("column %q holds bytes, which the browser does not edit", name) //nolint:err113 // names the column
			}
			value := update.Set[name]
			quoted := s.dialect.quote(name)
			shown = append(shown, quoted+" = "+literal(value))
			if value == nil {
				sets = append(sets, quoted+" = NULL")
				continue
			}
			args = append(args, *value)
			sets = append(sets, quoted+" = "+s.dialect.param(len(args), c.Type))
		}
		where, keyArgs, preview, err := s.keyCondition(table, keys, update.Key, len(args))
		if err != nil {
			return nil, err
		}
		args = append(args, keyArgs...)
		out = append(out, statement{
			sql:     "UPDATE " + target + " SET " + strings.Join(sets, ", ") + " WHERE " + where,
			args:    args,
			preview: "UPDATE " + target + " SET " + strings.Join(shown, ", ") + " WHERE " + preview,
			single:  true, kind: "update",
		})
	}

	for _, insert := range changes.Inserts {
		names, err := orderedNames(table, insert)
		if err != nil {
			return nil, err
		}
		if len(names) == 0 {
			sql := s.dialect.insertDefaults(target)
			out = append(out, statement{sql: sql, preview: sql, kind: "insert"})
			continue
		}
		cols := make([]string, 0, len(names))
		params := make([]string, 0, len(names))
		shown := make([]string, 0, len(names))
		args := make([]any, 0, len(names))
		for _, name := range names {
			c, _ := column(table, name)
			value := insert[name]
			cols = append(cols, s.dialect.quote(name))
			shown = append(shown, literal(value))
			if value == nil {
				params = append(params, "NULL")
				continue
			}
			args = append(args, *value)
			params = append(params, s.dialect.param(len(args), c.Type))
		}
		head := "INSERT INTO " + target + " (" + strings.Join(cols, ", ") + ") VALUES ("
		out = append(out, statement{
			sql: head + strings.Join(params, ", ") + ")", args: args,
			preview: head + strings.Join(shown, ", ") + ")", kind: "insert",
		})
	}
	return out, nil
}

// keyCondition is `k1 = $n AND k2 = $n+1`, for exactly the key columns and with no null among them.
func (s *session) keyCondition(table dbml.SnapshotTable, keys []string, key map[string]*string, offset int) (string, []any, string, error) {
	if len(key) != len(keys) {
		return "", nil, "", fmt.Errorf("a row is picked out by %s, and the edit named %d columns", strings.Join(keys, ", "), len(key)) //nolint:err113 // names the key
	}
	conditions := make([]string, 0, len(keys))
	shown := make([]string, 0, len(keys))
	args := make([]any, 0, len(keys))
	for _, name := range keys {
		value, ok := key[name]
		if !ok || value == nil {
			return "", nil, "", fmt.Errorf("the key column %q has no value", name) //nolint:err113 // names the column
		}
		c, _ := column(table, name)
		args = append(args, *value)
		quoted := s.dialect.quote(name)
		conditions = append(conditions, quoted+" = "+s.dialect.param(offset+len(args), c.Type))
		shown = append(shown, quoted+" = "+literal(value))
	}
	return strings.Join(conditions, " AND "), args, strings.Join(shown, " AND "), nil
}
