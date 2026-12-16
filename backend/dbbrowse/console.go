package dbbrowse

import (
	"context"
	"database/sql"
	"errors"
	"time"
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
	// The console checks no name against the schema, so it does not read one.
	s, err := b.open(ctx, connectionID, false, false)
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

	result := ConsoleResult{Statements: statements, Columns: []Column{}, Rows: [][]*string{}}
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
	return result, nil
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
	columns, out, err := collect(rows, consoleRowCap+1, d)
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
