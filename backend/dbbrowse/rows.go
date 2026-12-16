package dbbrowse

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/gastonlarap-a11y/coraflow/backend/dbml"
)

// Reading a table a page at a time (DBB-001, DBB-005).

const (
	defaultPageSize = 200
	maxPageSize     = 1000
)

// ErrNotOneExpression refuses a WHERE fragment that would end the query and start another (DBB-003).
var ErrNotOneExpression = errors.New("the filter must be one condition: a ';' outside a string ends the query")

// Filter is one `column = value` condition, a value of nil meaning `IS NULL`. Following a foreign key
// builds these (DBB-010), so they travel as parameters rather than as text.
type Filter struct {
	Column string  `json:"column"`
	Value  *string `json:"value"`
}

// Order sorts by one column.
type Order struct {
	Column string `json:"column"`
	Desc   bool   `json:"desc"`
}

// BrowseRequest is one page of one table.
type BrowseRequest struct {
	Table   TableRef `json:"table"`
	Where   string   `json:"where"`
	Filters []Filter `json:"filters"`
	OrderBy []Order  `json:"order_by"`
	Limit   int      `json:"limit"`
	Offset  int      `json:"offset"`
}

// Column is one column of a result.
type Column struct {
	Name string `json:"name"`
	// Type is the catalogue's spelling where the column is a table's own, else the driver's.
	Type string `json:"type"`
	// Editable is false for a binary column, a column of a table with no key, a column the result
	// made up, and every column of a read-only connection.
	Editable bool `json:"editable"`
}

// Page is what the grid draws.
type Page struct {
	Columns []Column    `json:"columns"`
	Rows    [][]*string `json:"rows"`
	HasMore bool        `json:"has_more"`
	// KeyColumns pick out one row; empty means the table cannot be edited (DBB-007).
	KeyColumns []string `json:"key_columns"`
	ReadOnly   bool     `json:"read_only"`
	// ReadOnlyReason says why no row can be edited — `read_only`, `foreign_table` or `no_key`, as a
	// console result says it — or is null when rows can be.
	ReadOnlyReason *string `json:"read_only_reason"`
}

// Browse reads one page.
func (b *Browser) Browse(ctx context.Context, connectionID string, request BrowseRequest, refreshSchema bool) (_ Page, err error) {
	s, err := b.open(ctx, connectionID, refreshSchema, needSchema)
	if err != nil {
		return Page{}, err
	}
	defer func() { b.release(ctx, s, err) }()

	table, err := s.table(request.Table)
	if err != nil {
		return Page{}, err
	}
	where, args, err := s.whereClause(table, request.Where, request.Filters)
	if err != nil {
		return Page{}, err
	}
	orderBy, err := s.orderClause(table, request.OrderBy)
	if err != nil {
		return Page{}, err
	}

	limit := request.Limit
	if limit <= 0 {
		limit = defaultPageSize
	}
	limit = min(limit, maxPageSize)
	offset := max(request.Offset, 0)

	// One row more than the page, to know whether there is a next one without counting the table.
	statement, skip := s.dialect.page(s.dialect.table(table.Schema, table.Name)+where, orderBy, limit+1, offset)

	columns, rows, err := s.read(ctx, statement, args, skip, limit+1)
	if err != nil {
		return Page{}, err
	}

	keys := keyColumns(table)
	blocked := editBlock(s.connection.ReadOnly, table, keys)
	for i := range columns {
		own, found := columnOf(table, columns[i].Name)
		if found {
			columns[i].Type = own.Type
		}
		columns[i].Editable = found && blocked == nil && !dbml.IsBinaryType(columns[i].Type)
	}

	page := Page{Columns: columns, Rows: rows, KeyColumns: keys, ReadOnly: s.connection.ReadOnly, ReadOnlyReason: blocked}
	if len(rows) > limit {
		page.Rows = rows[:limit]
		page.HasMore = true
	}
	return page, nil
}

// Count counts the rows a filter leaves, which the grid asks for only when told to (DBB-001).
func (b *Browser) Count(ctx context.Context, connectionID string, request BrowseRequest) (_ int64, err error) {
	s, err := b.open(ctx, connectionID, false, needSchema)
	if err != nil {
		return 0, err
	}
	defer func() { b.release(ctx, s, err) }()

	table, err := s.table(request.Table)
	if err != nil {
		return 0, err
	}
	where, args, err := s.whereClause(table, request.Where, request.Filters)
	if err != nil {
		return 0, err
	}

	tx, err := s.readTx(ctx)
	if err != nil {
		return 0, failure("begin", err)
	}
	defer func() { _ = tx.Rollback() }()

	timed, cancel := bounded(ctx)
	defer cancel()
	var count int64
	statement := "SELECT COUNT(*) FROM " + s.dialect.table(table.Schema, table.Name) + where
	if err := tx.QueryRowContext(timed, statement, args...).Scan(&count); err != nil {
		return 0, failure("count the rows", err)
	}
	return count, nil
}

// whereClause joins the free fragment and the structured filters. Columns are checked against the
// schema; values are parameters.
func (s *session) whereClause(table dbml.SnapshotTable, fragment string, filters []Filter) (string, []any, error) {
	if !singleExpression(fragment, s.connection.Driver) {
		return "", nil, ErrNotOneExpression
	}

	conditions := make([]string, 0, len(filters)+1)
	if strings.TrimSpace(fragment) != "" {
		conditions = append(conditions, "("+fragment+")")
	}
	args := make([]any, 0, len(filters))
	for _, filter := range filters {
		c, err := column(table, filter.Column)
		if err != nil {
			return "", nil, err
		}
		if filter.Value == nil {
			conditions = append(conditions, s.dialect.quote(c.Name)+" IS NULL")
			continue
		}
		args = append(args, *filter.Value)
		conditions = append(conditions, s.dialect.quote(c.Name)+" = "+s.dialect.param(len(args), c.Type))
	}
	if len(conditions) == 0 {
		return "", args, nil
	}
	return " WHERE " + strings.Join(conditions, " AND "), args, nil
}

func (s *session) orderClause(table dbml.SnapshotTable, orders []Order) (string, error) {
	parts := make([]string, 0, len(orders))
	for _, order := range orders {
		c, err := column(table, order.Column)
		if err != nil {
			return "", err
		}
		direction := " ASC"
		if order.Desc {
			direction = " DESC"
		}
		parts = append(parts, s.dialect.quote(c.Name)+direction)
	}
	if len(parts) == 0 {
		return "", nil
	}
	return " ORDER BY " + strings.Join(parts, ", "), nil
}

// read runs one SELECT in a read transaction, drops its first `skip` rows and turns at most `limit`
// of the rest into text.
func (s *session) read(ctx context.Context, statement string, args []any, skip, limit int) ([]Column, [][]*string, error) {
	tx, err := s.readTx(ctx)
	if err != nil {
		return nil, nil, failure("begin", err)
	}
	defer func() { _ = tx.Rollback() }()

	timed, cancel := bounded(ctx)
	defer cancel()
	rows, err := tx.QueryContext(timed, statement, args...)
	if err != nil {
		return nil, nil, failure("read the rows", err)
	}
	defer func() { _ = rows.Close() }()
	return collect(rows, skip, limit, s.dialect)
}

// collect reads a result set into columns and text rows: it drops the first `skip` rows unread, and
// stops after `limit` more.
func collect(rows *sql.Rows, skip, limit int, d dialect) ([]Column, [][]*string, error) {
	types, err := rows.ColumnTypes()
	if err != nil {
		return nil, nil, failure("read the columns", err)
	}
	columns := make([]Column, 0, len(types))
	for _, t := range types {
		columns = append(columns, Column{Name: t.Name(), Type: strings.ToLower(t.DatabaseTypeName())})
	}

	for range skip {
		if !rows.Next() {
			break
		}
	}
	out := make([][]*string, 0, min(limit, defaultPageSize))
	for len(out) < limit && rows.Next() {
		values := make([]any, len(types))
		pointers := make([]any, len(types))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			return nil, nil, failure("read a row", err)
		}
		row := make([]*string, len(types))
		for i, value := range values {
			row[i] = d.cell(value, types[i].DatabaseTypeName())
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, failure("read the rows", err)
	}
	return columns, out, nil
}

func columnOf(table dbml.SnapshotTable, name string) (dbml.SnapshotColumn, bool) {
	c, err := column(table, name)
	return c, err == nil
}
