package dbml

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// ---- InterSystems IRIS (DBML-030) ----------------------------------------------------------------
//
// Reached through InterSystems' own ODBC kit, which `ODBC` fetches the first time and loads at run
// time; every catalogue read below is `INFORMATION_SCHEMA`, which IRIS keeps complete — member order
// included (`KEY_COLUMN_USAGE.ORDINAL_POSITION`, `INDEXES.ORDINAL_POSITION`). Every rule here was
// measured against IRIS Community 2026.1.0 with the 2026.2 kit, not taken from documentation.

// ODBC opens an IRIS handle through the kit. `irisodbc.Kit` is one; `connectionString` builds the
// string around the path of the driver the kit put on disk.
type ODBC interface {
	Open(ctx context.Context, connectionString func(driver string) string) (*sql.DB, error)
}

var (
	// ErrTLSUnsupported: the kit encrypts only through a configuration file named by an environment
	// variable, which every child process would inherit. Not offered yet.
	ErrTLSUnsupported = errors.New("TLS is not supported for InterSystems IRIS connections yet: turn it off in the connection")
	// ErrNoODBC: an IRIS connection was opened by a caller that has no kit to open it with.
	ErrNoODBC = errors.New("InterSystems IRIS connections need the ODBC kit, which this caller does not have")
	// errIRISDials: IRIS has no DSN for `sql.Open`; `open` dials it through the kit instead.
	errIRISDials = errors.New("an InterSystems IRIS connection is opened through its ODBC kit")
)

const (
	irisDefaultPort      = 1972
	irisDefaultNamespace = "USER"
)

type irisIntrospector struct {
	odbc ODBC
}

func (irisIntrospector) dsn(Connection, string) (string, string, error) {
	return "", "", errIRISDials
}

// dial opens the handle through the kit; `open` pings it and applies the pooling rule.
func (i irisIntrospector) dial(ctx context.Context, connection Connection, password string) (*sql.DB, error) {
	if i.odbc == nil {
		return nil, ErrNoODBC
	}
	if connection.UseTLS {
		return nil, ErrTLSUnsupported
	}
	fields, err := irisFields(connection, password)
	if err != nil {
		return nil, err
	}
	return i.odbc.Open(ctx, func(driver string) string { return irisConnectionString(driver, fields) })
}

// irisValues are what the connection string carries, checked.
type irisValues struct {
	host, port, namespace, user, password string
}

// irisFields validates what goes into the connection string.
//
// **No value is wrapped in braces.** ODBC's `{…}` quoting is what would let a `;` through, and this
// driver does not implement it: it keeps the braces as part of the value, so `PWD={secret}` is the
// password `{secret}`, and `HOST={localhost}` a host that does not exist. Without braces every
// character but `;` arrives intact — `}`, `{`, `=`, spaces, non-ASCII — so a `;` is refused here,
// with the field named, instead of reaching the server as a wrong password.
func irisFields(connection Connection, password string) (irisValues, error) {
	host, port := splitHostPort(hostPort(connection, irisDefaultPort))
	namespace := stringOf(connection.Database)
	if namespace == "" {
		namespace = irisDefaultNamespace
	}
	values := irisValues{host: host, port: port, namespace: namespace, user: stringOf(connection.Username), password: password}

	for _, field := range []struct{ name, value string }{
		{"host", values.host}, {"namespace", values.namespace}, {"username", values.user}, {"password", values.password},
	} {
		if strings.ContainsAny(field.value, ";\x00") {
			return irisValues{}, fmt.Errorf("the InterSystems ODBC driver cannot receive a %s containing \";\"", field.name) //nolint:err113 // names the field
		}
	}
	return values, nil
}

// irisConnectionString is the measured spelling: `DATABASE`, not `NAMESPACE`, names the namespace
// in a connection string (the kit's `odbc.ini` template says `Namespace`, which only a DSN reads).
// The driver's path is braced: the driver manager, not the driver, reads `DRIVER`, and it does
// implement the quoting.
func irisConnectionString(driver string, values irisValues) string {
	return "DRIVER={" + driver + "};HOST=" + values.host + ";PORT=" + values.port +
		";DATABASE=" + values.namespace + ";UID=" + values.user + ";PWD=" + values.password
}

func splitHostPort(address string) (string, string) {
	index := strings.LastIndex(address, ":")
	return address[:index], address[index+1:]
}

func (i irisIntrospector) read(ctx context.Context, db *sql.DB, connection Connection, into *snapshotBuilder) error {
	filter := newSchemaFilter(connection)
	// Only `BASE TABLE`: IRIS's own tables (`%Library`, `%SYS`, …) are `SYSTEM TABLE`. The `Ens_*`
	// schemas are base tables and are kept on purpose — in an interoperability namespace their
	// message headers and logs are exactly what a person opens a browser to read.
	if err := i.readColumns(ctx, db, filter, into); err != nil {
		return err
	}
	if err := i.readConstraints(ctx, db, filter, into); err != nil {
		return err
	}
	if err := i.readRefs(ctx, db, filter, into); err != nil {
		return err
	}
	// A foreign table's keys are declared by the server behind it, not by IRIS.
	if err := i.readForeignKeys(ctx, db, filter, into); err != nil {
		return err
	}
	return i.readIndexes(ctx, db, filter, into)
}

func (irisIntrospector) readColumns(ctx context.Context, db *sql.DB, filter schemaFilter, into *snapshotBuilder) error {
	only, args := filter.clause("AND", "c.TABLE_SCHEMA")
	rows, done, err := query(ctx, db, "columns", `
		SELECT c.TABLE_SCHEMA, c.TABLE_NAME, c.COLUMN_NAME, c.DATA_TYPE,
		       c.CHARACTER_MAXIMUM_LENGTH, c.NUMERIC_PRECISION, c.NUMERIC_SCALE,
		       c.IS_NULLABLE, c.IS_IDENTITY, c.AUTO_INCREMENT, c.COLUMN_DEFAULT, c.ORDINAL_POSITION
		  FROM INFORMATION_SCHEMA.COLUMNS c
		  JOIN INFORMATION_SCHEMA.TABLES t
		    ON t.TABLE_SCHEMA = c.TABLE_SCHEMA AND t.TABLE_NAME = c.TABLE_NAME
		 WHERE t.TABLE_TYPE = 'BASE TABLE'`+only+`
		 ORDER BY c.TABLE_SCHEMA, c.TABLE_NAME, c.ORDINAL_POSITION`, args...)
	if err != nil {
		return err
	}
	defer done()

	for rows.Next() {
		var row columnRow
		var length, precision, scale sql.NullInt64
		var nullable, identity, autoIncrement, defaultValue sql.NullString

		if err := rows.Scan(&row.schema, &row.table, &row.name, &row.dataType,
			&length, &precision, &scale, &nullable, &identity, &autoIncrement, &defaultValue, &row.position); err != nil {
			return fmt.Errorf("scan a column: %w", err)
		}
		row.dataType = irisType(row.dataType, length, precision, scale)
		row.notNull = nullable.String == "NO"
		row.increment = identity.String == "YES" || autoIncrement.String == "YES"
		if !row.increment {
			row.defaultValue = nonEmpty(stripIRISDefault(text(defaultValue)))
		}
		into.columns = append(into.columns, row)
	}
	return rows.Err()
}

// irisType adds the arguments `DATA_TYPE` leaves out: `varchar` is `varchar(120)`, `numeric` is
// `numeric(10,2)`.
func irisType(dataType string, length, precision, scale sql.NullInt64) string {
	switch strings.ToLower(dataType) {
	case "varchar", "char", "nvarchar", "nchar", "varbinary", "binary":
		if length.Valid && length.Int64 > 0 {
			return dataType + "(" + strconv.FormatInt(length.Int64, 10) + ")"
		}
	case "numeric", "decimal":
		if precision.Valid {
			return dataType + "(" + strconv.FormatInt(precision.Int64, 10) + "," + strconv.FormatInt(scale.Int64, 10) + ")"
		}
	}
	return dataType
}

var irisCurrentTimestamp = regexp.MustCompile(`\.CurrentTimeStamp\(\d*\)$`)

// stripIRISDefault reads a default the way the class compiler stored it: a string literal in
// ObjectScript's double quotes, `CURRENT_TIMESTAMP` as the method that computes it.
func stripIRISDefault(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	switch {
	case len(trimmed) >= 2 && strings.HasPrefix(trimmed, `"`) && strings.HasSuffix(trimmed, `"`):
		trimmed = strings.ReplaceAll(trimmed[1:len(trimmed)-1], `""`, `"`)
	case irisCurrentTimestamp.MatchString(trimmed):
		trimmed = "CURRENT_TIMESTAMP"
	}
	return &trimmed
}

func (irisIntrospector) readConstraints(ctx context.Context, db *sql.DB, filter schemaFilter, into *snapshotBuilder) error {
	only, args := filter.clause("AND", "k.TABLE_SCHEMA")
	rows, done, err := query(ctx, db, "keys", `
		SELECT k.TABLE_SCHEMA, k.TABLE_NAME, k.CONSTRAINT_NAME, k.COLUMN_NAME,
		       k.CONSTRAINT_TYPE, k.ORDINAL_POSITION
		  FROM INFORMATION_SCHEMA.KEY_COLUMN_USAGE k
		  JOIN INFORMATION_SCHEMA.TABLES t
		    ON t.TABLE_SCHEMA = k.TABLE_SCHEMA AND t.TABLE_NAME = k.TABLE_NAME
		 WHERE t.TABLE_TYPE = 'BASE TABLE'
		   AND k.CONSTRAINT_TYPE IN ('PRIMARY KEY', 'UNIQUE')`+only+`
		 ORDER BY k.TABLE_SCHEMA, k.TABLE_NAME, k.CONSTRAINT_NAME, k.ORDINAL_POSITION`, args...)
	if err != nil {
		return err
	}
	defer done()

	read := make([]constraintRow, 0, 16)
	for rows.Next() {
		var row constraintRow
		var kind string
		if err := rows.Scan(&row.schema, &row.table, &row.constraint, &row.column, &kind, &row.position); err != nil {
			return fmt.Errorf("scan a key: %w", err)
		}
		row.kind = "u"
		if kind == "PRIMARY KEY" {
			row.kind = "p"
		}
		read = append(read, row)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	into.constraints = append(into.constraints, withoutIDKeyEchoes(read)...)
	return nil
}

// withoutIDKeyEchoes drops a unique constraint over exactly a table's primary-key columns.
//
// IRIS reports a primary key that is also the row's identity twice: as the key
// (`IDKEYField_As_PKey`) and as the unique `IDKEY` that stores the row. Kept, the column would read
// `[pk, unique]` — the same fact said twice.
func withoutIDKeyEchoes(rows []constraintRow) []constraintRow {
	type tableKey struct{ schema, table string }
	columnsOf := func(kind string) map[tableKey]map[string][]string {
		out := map[tableKey]map[string][]string{}
		for _, row := range rows {
			if row.kind != kind {
				continue
			}
			key := tableKey{row.schema, row.table}
			if out[key] == nil {
				out[key] = map[string][]string{}
			}
			out[key][row.constraint] = append(out[key][row.constraint], row.column)
		}
		return out
	}
	primary := columnsOf("p")
	unique := columnsOf("u")

	echoes := map[string]bool{}
	for table, constraints := range unique {
		for name, columns := range constraints {
			for _, keyColumns := range primary[table] {
				if sameSet(columns, keyColumns) {
					echoes[table.schema+"."+table.table+"."+name] = true
				}
			}
		}
	}

	kept := make([]constraintRow, 0, len(rows))
	for _, row := range rows {
		if row.kind == "u" && echoes[row.schema+"."+row.table+"."+row.constraint] {
			continue
		}
		kept = append(kept, row)
	}
	return kept
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[string]int{}
	for _, value := range a {
		seen[value]++
	}
	for _, value := range b {
		if seen[value] == 0 {
			return false
		}
		seen[value]--
	}
	return true
}

func (irisIntrospector) readRefs(ctx context.Context, db *sql.DB, filter schemaFilter, into *snapshotBuilder) error {
	// Both ends in a picked schema: a key towards a table that was not read would point at nothing.
	only, args := filter.clause("AND", "k.TABLE_SCHEMA", "k.REFERENCED_TABLE_SCHEMA")
	rows, done, err := query(ctx, db, "relations", `
		SELECT k.CONSTRAINT_NAME,
		       k.TABLE_SCHEMA, k.TABLE_NAME, k.COLUMN_NAME,
		       k.REFERENCED_TABLE_SCHEMA, k.REFERENCED_TABLE_NAME, k.REFERENCED_COLUMN_NAME,
		       r.DELETE_RULE, r.UPDATE_RULE, k.ORDINAL_POSITION
		  FROM INFORMATION_SCHEMA.KEY_COLUMN_USAGE k
		  JOIN INFORMATION_SCHEMA.REFERENTIAL_CONSTRAINTS r
		    ON r.CONSTRAINT_SCHEMA = k.CONSTRAINT_SCHEMA
		   AND r.CONSTRAINT_NAME = k.CONSTRAINT_NAME
		   AND r.CONSTRAINT_TABLE_NAME = k.TABLE_NAME
		 WHERE k.CONSTRAINT_TYPE = 'FOREIGN KEY'`+only+`
		 ORDER BY k.TABLE_SCHEMA, k.TABLE_NAME, k.CONSTRAINT_NAME, k.ORDINAL_POSITION`, args...)
	if err != nil {
		return err
	}
	defer done()

	for rows.Next() {
		var row refRow
		var onDelete, onUpdate sql.NullString

		if err := rows.Scan(&row.constraint,
			&row.fromSchema, &row.fromTable, &row.fromColumn,
			&row.toSchema, &row.toTable, &row.toColumn,
			&onDelete, &onUpdate, &row.position); err != nil {
			return fmt.Errorf("scan a relation: %w", err)
		}
		row.onDelete, row.onUpdate = text(onDelete), text(onUpdate)
		into.refs = append(into.refs, row)
	}
	return rows.Err()
}

func (irisIntrospector) readIndexes(ctx context.Context, db *sql.DB, filter schemaFilter, into *snapshotBuilder) error {
	only, args := filter.clause("AND", "i.TABLE_SCHEMA")
	rows, done, err := query(ctx, db, "indexes", `
		SELECT i.TABLE_SCHEMA, i.TABLE_NAME, i.INDEX_NAME, i.COLUMN_NAME,
		       i.NON_UNIQUE, i.PRIMARY_KEY, i.ORDINAL_POSITION
		  FROM INFORMATION_SCHEMA.INDEXES i
		  JOIN INFORMATION_SCHEMA.TABLES t
		    ON t.TABLE_SCHEMA = i.TABLE_SCHEMA AND t.TABLE_NAME = i.TABLE_NAME
		 WHERE t.TABLE_TYPE = 'BASE TABLE'`+only+`
		 ORDER BY i.TABLE_SCHEMA, i.TABLE_NAME, i.INDEX_NAME, i.ORDINAL_POSITION`, args...)
	if err != nil {
		return err
	}
	defer done()

	for rows.Next() {
		var row indexRow
		var nonUnique, primary sql.NullInt64
		var column sql.NullString

		if err := rows.Scan(&row.schema, &row.table, &row.name, &column,
			&nonUnique, &primary, &row.position); err != nil {
			return fmt.Errorf("scan an index: %w", err)
		}
		if !column.Valid {
			continue
		}
		row.column = column.String
		row.unique = nonUnique.Valid && nonUnique.Int64 == 0
		row.primary = primary.Valid && primary.Int64 == 1
		into.indexes = append(into.indexes, row)
	}
	return rows.Err()
}
