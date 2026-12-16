package dbbrowse

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/gastonlarap-a11y/coraflow/backend/dbml"
)

// The SQL console: the person's own statements (DBB-006).

// consoleRowCap bounds what a console result carries back.
const consoleRowCap = 1000

// RefusedReadOnly is the `refused` value of a write to a read-only connection.
const RefusedReadOnly = "read_only"

// ConsoleResult is either a request for confirmation, a refusal, or what ran.
type ConsoleResult struct {
	// NeedsConfirmation is true when a statement writes and the person has not confirmed yet:
	// nothing ran, and Statements says what would.
	NeedsConfirmation bool        `json:"needs_confirmation"`
	Refused           *string     `json:"refused"`
	Statements        []Statement `json:"statements"`
	// The last statement that returned rows, capped at consoleRowCap.
	Columns   []Column    `json:"columns"`
	Rows      [][]*string `json:"rows"`
	Truncated bool        `json:"truncated"`
	// Affected sums what the writing statements changed.
	Affected  int64 `json:"affected"`
	Executed  int   `json:"executed"`
	ElapsedMS int64 `json:"elapsed_ms"`
	// Source is the table the result was read from, when the script is one read of one table
	// (DBB-006): its keys can be followed from the result (DBB-010), and with KeyColumns its rows
	// edited as a table's are.
	Source *TableRef `json:"source"`
	// KeyColumns pick out a row of Source; empty when the result cannot be edited.
	KeyColumns []string `json:"key_columns"`
	// ReadOnlyReason says why a result with rows cannot be edited, one of the Reason* values; null
	// when it can, and when there is no result.
	ReadOnlyReason *string `json:"read_only_reason"`
}

// Why a console result cannot be edited (DBB-006).
const (
	// ReasonQuery: the script is not one SELECT of plain columns from one table.
	ReasonQuery = "query"
	// ReasonReadOnly: the connection is read-only (DBB-002).
	ReasonReadOnly = "read_only"
	// ReasonNoKey: the table has nothing that picks out a row (DBB-007).
	ReasonNoKey = "no_key"
	// ReasonKeyMissing: the result leaves out a key column, or shows a column twice.
	ReasonKeyMissing = "key_missing"
	// ReasonForeignTable: an IRIS foreign table, which IRIS reads but cannot write (DBB-007).
	ReasonForeignTable = "foreign_table"
)

// editBlock is why no row of the table can be edited — the connection's mark, a foreign table, or
// no key — or nil when rows can be. A page and a console result answer it the same way.
func editBlock(readOnly bool, table dbml.SnapshotTable, keys []string) *string {
	var reason string
	switch {
	case readOnly:
		reason = ReasonReadOnly
	case table.Foreign != nil:
		reason = ReasonForeignTable
	case len(keys) == 0:
		reason = ReasonNoKey
	default:
		return nil
	}
	return &reason
}

// ErrEmptyScript refuses a script with no statement in it.
var ErrEmptyScript = errors.New("there is no statement to run")

// Run classifies a script and runs it.
//
//   - Every statement reads: it runs in a read transaction (DBB-003), rolled back at the end.
//   - Some statement writes, on a read-only connection: refused, nothing runs.
//   - Some statement writes, not confirmed: nothing runs; the statements come back to be shown.
//   - Confirmed: all of it runs in one transaction, committed at the end and rolled back whole on
//     the first error. MySQL commits a DDL statement on its own, which no transaction can undo
//     (documented in DBB-006).
func (b *Browser) Run(ctx context.Context, connectionID, script string, confirmed bool) (_ ConsoleResult, err error) {
	// The console checks no name against the schema. It reads one only when its result may be a
	// table's rows, and it has to decide that before the link is pinned (see openOnce).
	query, single := b.singleTableRead(ctx, connectionID, script)
	use := noSchema
	if single {
		use = wantSchema
	}
	s, err := b.open(ctx, connectionID, false, use)
	if err != nil {
		return ConsoleResult{}, err
	}
	defer func() { b.release(ctx, s, err) }()

	statements := Classify(script, s.connection.Driver)
	if len(statements) == 0 {
		return ConsoleResult{}, ErrEmptyScript
	}
	writes := false
	for _, st := range statements {
		writes = writes || st.Writes
	}

	result := ConsoleResult{Statements: statements, Columns: []Column{}, Rows: [][]*string{}, KeyColumns: []string{}}
	switch {
	case writes && s.connection.ReadOnly:
		refused := RefusedReadOnly
		result.Refused = &refused
		return result, nil
	case writes && !confirmed:
		result.NeedsConfirmation = true
		return result, nil
	}

	var tx *sql.Tx
	if writes {
		tx, err = s.writeTx(ctx)
	} else {
		tx, err = s.readTx(ctx)
	}
	if err != nil {
		return ConsoleResult{}, failure("begin", err)
	}
	defer func() { _ = tx.Rollback() }()

	started := time.Now()
	for _, st := range statements {
		if err := runOne(ctx, tx, st, s.dialect, &result); err != nil {
			return ConsoleResult{}, err
		}
		result.Executed++
	}
	result.ElapsedMS = time.Since(started).Milliseconds()

	if writes {
		if err := tx.Commit(); err != nil {
			return ConsoleResult{}, failure("commit", err)
		}
		// A write may have changed the tables themselves.
		b.forget(connectionID)
	}
	if len(result.Columns) > 0 {
		s.markSource(&result, query, single && !writes)
	}
	return result, nil
}

// singleTableRead says whether a script is one SELECT of one table, in the shape parseSource
// recognises. A script that cannot be classified here is left to Run to refuse or report.
func (b *Browser) singleTableRead(ctx context.Context, connectionID, script string) (sourceQuery, bool) {
	connection, err := b.resolver.LookupConnection(ctx, connectionID)
	if err != nil {
		return sourceQuery{}, false
	}
	statements := Classify(script, connection.Driver)
	if len(statements) != 1 || statements[0].Writes {
		return sourceQuery{}, false
	}
	return parseSource(statements[0].Text, connection.Driver)
}

// markSource names the table a result came from and which of its columns can be edited, by the
// same rules as a page of that table (DBB-006, DBB-007).
func (s *session) markSource(result *ConsoleResult, query sourceQuery, single bool) {
	reason := func(r string) { result.ReadOnlyReason = &r }
	if !single || !s.hasSchema {
		reason(ReasonQuery)
		return
	}
	table, found := resolveSource(s.schema, s.connection.Driver, query)
	if !found {
		reason(ReasonQuery)
		return
	}
	result.Source = &TableRef{Schema: table.Schema, Name: table.Name}

	// Each result column is the table's column of that name: the select list holds nothing else.
	own := make([]*dbml.SnapshotColumn, len(result.Columns))
	seen := make(map[string]bool, len(result.Columns))
	unique := true
	for i, c := range result.Columns {
		for j := range table.Columns {
			if table.Columns[j].Name == c.Name {
				own[i] = &table.Columns[j]
				break
			}
		}
		if own[i] == nil {
			for j := range table.Columns {
				if strings.EqualFold(table.Columns[j].Name, c.Name) {
					own[i] = &table.Columns[j]
					break
				}
			}
		}
		if own[i] != nil {
			result.Columns[i].Name = own[i].Name
			result.Columns[i].Type = own[i].Type
			unique = unique && !seen[own[i].Name]
			seen[own[i].Name] = true
		}
	}

	keys := keyColumns(table)
	if blocked := editBlock(s.connection.ReadOnly, table, keys); blocked != nil {
		result.ReadOnlyReason = blocked
		return
	}
	switch {
	case !unique:
		reason(ReasonKeyMissing)
		return
	}
	for _, key := range keys {
		if !seen[key] {
			reason(ReasonKeyMissing)
			return
		}
	}
	result.KeyColumns = keys
	for i := range result.Columns {
		result.Columns[i].Editable = own[i] != nil && !dbml.IsBinaryType(own[i].Type)
	}
}

func runOne(ctx context.Context, tx *sql.Tx, st Statement, d dialect, into *ConsoleResult) error {
	timed, cancel := bounded(ctx)
	defer cancel()

	if st.Writes {
		outcome, err := tx.ExecContext(timed, st.Text)
		if err != nil {
			return failure(st.Text, err)
		}
		// Some drivers cannot say for every statement (DDL); that is not a failure of the statement.
		if affected, err := outcome.RowsAffected(); err == nil {
			into.Affected += affected
		}
		return nil
	}

	rows, err := tx.QueryContext(timed, st.Text)
	if err != nil {
		return failure(st.Text, err)
	}
	defer func() { _ = rows.Close() }()
	columns, out, err := collect(rows, 0, consoleRowCap+1, d)
	if err != nil {
		return err
	}
	if len(columns) > 0 {
		into.Columns = columns
		into.Rows = out
		into.Truncated = len(out) > consoleRowCap
		if into.Truncated {
			into.Rows = out[:consoleRowCap]
		}
	}
	return nil
}
