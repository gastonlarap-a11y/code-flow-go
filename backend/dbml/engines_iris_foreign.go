package dbml

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// ---- IRIS foreign tables: their keys, read from the server behind them (DBML-030) ----------------
//
// A foreign table (`CREATE FOREIGN TABLE … SERVER s TABLE 'schema.table'`) is listed as a base
// table, but IRIS declares no constraint for it: `INFORMATION_SCHEMA.TABLE_CONSTRAINTS` has no row,
// so read like any other table it has no primary key and no reference, though the table it projects
// has both. IRIS does know what it projects (`INFORMATION_SCHEMA.FOREIGN_TABLES`), and it can ask
// that server's own catalogue with a pass-through query (`THROUGH SERVER s SELECT …`), so the keys
// are read there and placed on the IRIS tables that project them.
//
// Measured against IRIS Community 2026.2 with a JDBC foreign server to SQL Server 2022:
//   - `FOREIGN_TABLES.PARAMETERS` reads `COLUMNS="", QUERY="", TABLE="siniestro.Siniestro", VALUES="…"`;
//   - `THROUGH` refuses a parameter ("THROUGH statement may not contain parameters"), so the remote
//     schemas go in as literals;
//   - the server answers its standard `INFORMATION_SCHEMA`: the key, the unique constraints and the
//     references, with their member order.
//
// None of this may fail the read: an IRIS from before foreign tables has no `FOREIGN_TABLES`, and a
// server can be down, refuse the pass-through (it needs `%Gateway_Object:USE`) or have no
// `INFORMATION_SCHEMA`. Each of those leaves the tables it concerns without keys, as before.

// foreignTable is one IRIS foreign table and the remote table it projects.
type foreignTable struct {
	schema, table string // in IRIS, spelled as INFORMATION_SCHEMA.COLUMNS spells it
	server        string // SERVER_SCHEMA.SERVER_NAME
	remoteSchema  string
	remoteTable   string
	spelled       string // the TABLE parameter as written
}

// readForeignKeys marks the foreign tables among the tables read and adds the keys and references
// their server declares. It returns only a cancelled context's error.
func (irisIntrospector) readForeignKeys(ctx context.Context, db *sql.DB, filter schemaFilter, into *snapshotBuilder) error {
	tables, err := readForeignTables(ctx, db, filter, into.columns)
	if err != nil {
		// No FOREIGN_TABLES (an IRIS from before foreign tables), or no right to read it: the
		// tables stay as IRIS declares them.
		return ctx.Err()
	}
	if len(tables) == 0 {
		return nil
	}

	into.foreign = make(map[string]ForeignSource, len(tables))
	byServer := map[string][]foreignTable{}
	servers := make([]string, 0, 2)
	for _, table := range tables {
		into.foreign[table.schema+"."+table.table] = ForeignSource{Server: table.server, Table: table.spelled}
		if _, seen := byServer[table.server]; !seen {
			servers = append(servers, table.server)
		}
		byServer[table.server] = append(byServer[table.server], table)
	}

	columns := columnsByTable(into.columns)
	for _, server := range servers {
		projected := byServer[server]
		keys, refs, err := readRemoteKeys(ctx, db, server, remoteSchemas(projected))
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// This server cannot be asked; its tables keep no keys, and the others still get theirs.
			continue
		}
		placedKeys, placedRefs := placeRemoteKeys(projected, columns, keys, refs)
		into.constraints = append(into.constraints, placedKeys...)
		into.refs = append(into.refs, placedRefs...)
	}
	return nil
}

// readForeignTables lists the foreign tables of the schemas read that name a remote table, spelled
// as the column rows spell them. One defined by a query (`QUERY '…'`) names none and is left out.
func readForeignTables(ctx context.Context, db *sql.DB, filter schemaFilter, read []columnRow) ([]foreignTable, error) {
	only, args := filter.clause("WHERE", "TABLE_SCHEMA")
	rows, done, err := query(ctx, db, "foreign tables", `
		SELECT TABLE_SCHEMA, TABLE_NAME, SERVER_SCHEMA, SERVER_NAME, PARAMETERS
		  FROM INFORMATION_SCHEMA.FOREIGN_TABLES`+only, args...)
	if err != nil {
		return nil, err
	}
	defer done()

	spelling := tableSpelling(read)
	tables := make([]foreignTable, 0, 16)
	for rows.Next() {
		var schema, table, serverSchema, serverName string
		var parameters sql.NullString
		if err := rows.Scan(&schema, &table, &serverSchema, &serverName, &parameters); err != nil {
			return nil, fmt.Errorf("scan a foreign table: %w", err)
		}
		spelled, found := foreignTableParameter(parameters.String)
		if !found {
			continue
		}
		remoteSchema, remoteTable, found := splitRemoteTable(spelled)
		if !found {
			continue
		}
		known, found := spelling[strings.ToLower(schema+"."+table)]
		if !found {
			continue // not among the tables read
		}
		tables = append(tables, foreignTable{
			schema: known[0], table: known[1],
			server:       serverSchema + "." + serverName,
			remoteSchema: remoteSchema, remoteTable: remoteTable,
			spelled: spelled,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Slice(tables, func(i, j int) bool {
		if tables[i].schema != tables[j].schema {
			return tables[i].schema < tables[j].schema
		}
		return tables[i].table < tables[j].table
	})
	return tables, nil
}

// readRemoteKeys asks one foreign server for the keys, unique constraints and references declared
// in the given schemas, in the standard INFORMATION_SCHEMA every engine IRIS reaches has.
func readRemoteKeys(ctx context.Context, db *sql.DB, server string, schemas []string) ([]constraintRow, []refRow, error) {
	keysStatement, refsStatement := remoteKeyStatements(server, schemas)

	rows, done, err := query(ctx, db, "foreign keys", keysStatement)
	if err != nil {
		return nil, nil, err
	}
	keys := make([]constraintRow, 0, 16)
	for rows.Next() {
		var row constraintRow
		var kind string
		if err := rows.Scan(&row.schema, &row.table, &row.constraint, &row.column, &kind, &row.position); err != nil {
			done()
			return nil, nil, fmt.Errorf("scan a foreign key: %w", err)
		}
		row.kind = "u"
		if kind == "PRIMARY KEY" {
			row.kind = "p"
		}
		keys = append(keys, row)
	}
	err = rows.Err()
	done()
	if err != nil {
		return nil, nil, err
	}

	rows, done, err = query(ctx, db, "foreign relations", refsStatement)
	if err != nil {
		return nil, nil, err
	}
	defer done()
	refs := make([]refRow, 0, 16)
	for rows.Next() {
		var row refRow
		var onDelete, onUpdate sql.NullString
		if err := rows.Scan(&row.constraint, &row.fromSchema, &row.fromTable, &row.fromColumn,
			&row.toSchema, &row.toTable, &row.toColumn, &onDelete, &onUpdate, &row.position); err != nil {
			return nil, nil, fmt.Errorf("scan a foreign relation: %w", err)
		}
		row.onDelete, row.onUpdate = text(onDelete), text(onUpdate)
		refs = append(refs, row)
	}
	return keys, refs, rows.Err()
}

// remoteKeyStatements are the two pass-through reads: the keys and unique constraints, then the
// references, each member with its position.
//
// **Every name is cast to VARCHAR.** SQL Server's catalogue answers in NVARCHAR (`sysname`), which
// a pass-through hands IRIS's ODBC driver as a type it does not name, and the value arrives empty —
// measured with the 2026.2 kit: `”` for every schema, table and column, the positions intact. A
// VARCHAR arrives whole. PostgreSQL accepts the same cast; MySQL spells it `CHAR`, so a MySQL
// server refuses these reads and its tables keep no keys.
func remoteKeyStatements(server string, schemas []string) (string, string) {
	through := "THROUGH SERVER " + quoteServer(server) + " "
	in := sqlLiterals(schemas)
	name := func(column, as string) string { return "CAST(" + column + " AS VARCHAR(128)) AS " + as }

	keys := through + "SELECT " + strings.Join([]string{
		name("k.TABLE_SCHEMA", "table_schema"), name("k.TABLE_NAME", "table_name"),
		name("k.CONSTRAINT_NAME", "constraint_name"), name("k.COLUMN_NAME", "column_name"),
		name("c.CONSTRAINT_TYPE", "constraint_type"), "k.ORDINAL_POSITION",
	}, ", ") +
		` FROM INFORMATION_SCHEMA.TABLE_CONSTRAINTS c` +
		` JOIN INFORMATION_SCHEMA.KEY_COLUMN_USAGE k` +
		` ON k.CONSTRAINT_SCHEMA = c.CONSTRAINT_SCHEMA AND k.CONSTRAINT_NAME = c.CONSTRAINT_NAME` +
		` AND k.TABLE_SCHEMA = c.TABLE_SCHEMA AND k.TABLE_NAME = c.TABLE_NAME` +
		` WHERE c.CONSTRAINT_TYPE IN ('PRIMARY KEY', 'UNIQUE') AND c.TABLE_SCHEMA IN (` + in + `)`

	refs := through + "SELECT " + strings.Join([]string{
		name("fk.CONSTRAINT_NAME", "constraint_name"),
		name("fk.TABLE_SCHEMA", "from_schema"), name("fk.TABLE_NAME", "from_table"), name("fk.COLUMN_NAME", "from_column"),
		name("pk.TABLE_SCHEMA", "to_schema"), name("pk.TABLE_NAME", "to_table"), name("pk.COLUMN_NAME", "to_column"),
		name("r.DELETE_RULE", "delete_rule"), name("r.UPDATE_RULE", "update_rule"), "fk.ORDINAL_POSITION",
	}, ", ") +
		` FROM INFORMATION_SCHEMA.REFERENTIAL_CONSTRAINTS r` +
		` JOIN INFORMATION_SCHEMA.KEY_COLUMN_USAGE fk` +
		` ON fk.CONSTRAINT_SCHEMA = r.CONSTRAINT_SCHEMA AND fk.CONSTRAINT_NAME = r.CONSTRAINT_NAME` +
		` JOIN INFORMATION_SCHEMA.KEY_COLUMN_USAGE pk` +
		` ON pk.CONSTRAINT_SCHEMA = r.UNIQUE_CONSTRAINT_SCHEMA AND pk.CONSTRAINT_NAME = r.UNIQUE_CONSTRAINT_NAME` +
		` AND pk.ORDINAL_POSITION = fk.ORDINAL_POSITION` +
		` WHERE fk.TABLE_SCHEMA IN (` + in + `)`
	return keys, refs
}

// placeRemoteKeys turns one server's keys and references into rows of the IRIS tables that project
// them. A remote name is matched without regard to case, as SQL Server's default collation does; a
// column by its exact name first, then without regard to case. A constraint is placed only whole:
// one member the IRIS table does not show, and it is dropped. A reference is placed only when its
// target is projected too, by exactly one table read — otherwise it would point at nothing.
func placeRemoteKeys(projected []foreignTable, columns map[string][]string, keys []constraintRow, refs []refRow) ([]constraintRow, []refRow) {
	bySource := map[string][]foreignTable{}
	for _, table := range projected {
		key := remoteKey(table.remoteSchema, table.remoteTable)
		bySource[key] = append(bySource[key], table)
	}

	placedKeys := make([]constraintRow, 0, len(keys))
	for _, group := range groupConstraints(keys) {
		for _, table := range bySource[remoteKey(group[0].schema, group[0].table)] {
			placed := make([]constraintRow, 0, len(group))
			for _, member := range group {
				column, found := matchColumn(columns[table.schema+"."+table.table], member.column)
				if !found {
					placed = nil
					break
				}
				member.schema, member.table, member.column = table.schema, table.table, column
				placed = append(placed, member)
			}
			placedKeys = append(placedKeys, placed...)
		}
	}

	placedRefs := make([]refRow, 0, len(refs))
	for _, group := range groupRefs(refs) {
		targets := bySource[remoteKey(group[0].toSchema, group[0].toTable)]
		if len(targets) != 1 {
			continue
		}
		target := targets[0]
		for _, source := range bySource[remoteKey(group[0].fromSchema, group[0].fromTable)] {
			placed := make([]refRow, 0, len(group))
			for _, member := range group {
				from, found := matchColumn(columns[source.schema+"."+source.table], member.fromColumn)
				if !found {
					placed = nil
					break
				}
				to, found := matchColumn(columns[target.schema+"."+target.table], member.toColumn)
				if !found {
					placed = nil
					break
				}
				member.fromSchema, member.fromTable, member.fromColumn = source.schema, source.table, from
				member.toSchema, member.toTable, member.toColumn = target.schema, target.table, to
				placed = append(placed, member)
			}
			placedRefs = append(placedRefs, placed...)
		}
	}
	return placedKeys, placedRefs
}

// groupConstraints gathers the members of each remote constraint, in the order they came.
func groupConstraints(rows []constraintRow) [][]constraintRow {
	order := make([]string, 0, len(rows))
	members := map[string][]constraintRow{}
	for _, row := range rows {
		key := remoteKey(row.schema, row.table) + "\x00" + row.constraint
		if _, seen := members[key]; !seen {
			order = append(order, key)
		}
		members[key] = append(members[key], row)
	}
	groups := make([][]constraintRow, 0, len(order))
	for _, key := range order {
		groups = append(groups, members[key])
	}
	return groups
}

// groupRefs gathers the members of each remote reference, in the order they came.
func groupRefs(rows []refRow) [][]refRow {
	order := make([]string, 0, len(rows))
	members := map[string][]refRow{}
	for _, row := range rows {
		key := remoteKey(row.fromSchema, row.fromTable) + "\x00" + row.constraint
		if _, seen := members[key]; !seen {
			order = append(order, key)
		}
		members[key] = append(members[key], row)
	}
	groups := make([][]refRow, 0, len(order))
	for _, key := range order {
		groups = append(groups, members[key])
	}
	return groups
}

func remoteKey(schema, table string) string {
	return strings.ToLower(schema) + "." + strings.ToLower(table)
}

// matchColumn finds a remote column among an IRIS table's: by its exact name, else by the only
// name equal to it without regard to case.
func matchColumn(names []string, remote string) (string, bool) {
	match, matches := "", 0
	for _, name := range names {
		if name == remote {
			return name, true
		}
		if strings.EqualFold(name, remote) {
			match, matches = name, matches+1
		}
	}
	return match, matches == 1
}

// columnsByTable lists each table's columns by "schema.table".
func columnsByTable(read []columnRow) map[string][]string {
	columns := map[string][]string{}
	for _, row := range read {
		key := row.schema + "." + row.table
		columns[key] = append(columns[key], row.name)
	}
	return columns
}

// tableSpelling maps a lower-cased "schema.table" to the schema and table as the column rows spell
// them: IRIS answers one catalogue view in one case and the next in another.
func tableSpelling(read []columnRow) map[string][2]string {
	spelling := map[string][2]string{}
	for _, row := range read {
		spelling[strings.ToLower(row.schema+"."+row.table)] = [2]string{row.schema, row.table}
	}
	return spelling
}

func remoteSchemas(tables []foreignTable) []string {
	seen := map[string]bool{}
	schemas := make([]string, 0, 2)
	for _, table := range tables {
		if !seen[table.remoteSchema] {
			seen[table.remoteSchema] = true
			schemas = append(schemas, table.remoteSchema)
		}
	}
	sort.Strings(schemas)
	return schemas
}

// foreignTableParameter reads `TABLE="…"` out of FOREIGN_TABLES.PARAMETERS, a doubled quote being
// one quote. Empty or absent — a table defined by a query — is not found.
var foreignTableParam = regexp.MustCompile(`(?:^|,)\s*TABLE="((?:[^"]|"")*)"`)

func foreignTableParameter(parameters string) (string, bool) {
	match := foreignTableParam.FindStringSubmatch(parameters)
	if match == nil {
		return "", false
	}
	table := strings.ReplaceAll(match[1], `""`, `"`)
	return table, strings.TrimSpace(table) != ""
}

// splitRemoteTable splits `schema.table` (the last two parts of a longer name), each part freed of
// the quotes, brackets or backticks its engine writes around it. A name with no schema is not
// split: which schema the server would resolve it in is not known here.
func splitRemoteTable(spelled string) (string, string, bool) {
	parts := strings.Split(spelled, ".")
	if len(parts) < 2 {
		return "", "", false
	}
	schema := unquoteName(parts[len(parts)-2])
	table := unquoteName(parts[len(parts)-1])
	return schema, table, schema != "" && table != ""
}

func unquoteName(part string) string {
	part = strings.TrimSpace(part)
	if len(part) >= 2 {
		first, last := part[0], part[len(part)-1]
		if (first == '"' && last == '"') || (first == '[' && last == ']') || (first == '`' && last == '`') {
			return part[1 : len(part)-1]
		}
	}
	return part
}

// quoteServer writes SERVER_SCHEMA.SERVER_NAME as two delimited names.
func quoteServer(server string) string {
	schema, name, found := strings.Cut(server, ".")
	if !found {
		return quoteIRISName(server)
	}
	return quoteIRISName(schema) + "." + quoteIRISName(name)
}

func quoteIRISName(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// sqlLiterals writes the values as a list of string literals, a quote doubled.
func sqlLiterals(values []string) string {
	quoted := make([]string, 0, len(values))
	for _, value := range values {
		quoted = append(quoted, "'"+strings.ReplaceAll(value, "'", "''")+"'")
	}
	return strings.Join(quoted, ", ")
}
