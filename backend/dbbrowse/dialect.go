package dbbrowse

import (
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gastonlarap-a11y/coraflow/backend/dbml"
)

// What differs between the five engines when the browser writes its own SQL (DBB-004): how a name
// is quoted, how a parameter is spelled, how a page is cut, and how a value read back is shown.

type dialect struct {
	driver string
}

// quote cites an identifier, doubling the closing character inside it. Every identifier the browser
// writes has already been found in the schema it read (DBB-004); quoting is what keeps a name with a
// space or a keyword in it a name.
func (d dialect) quote(name string) string {
	switch d.driver {
	case dbml.DriverMySQL:
		return "`" + strings.ReplaceAll(name, "`", "``") + "`"
	case dbml.DriverSQLServer:
		return "[" + strings.ReplaceAll(name, "]", "]]") + "]"
	default:
		return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
	}
}

// table cites a table, qualified by its schema where the engine has one.
func (d dialect) table(schema, name string) string {
	if schema == "" || d.driver == dbml.DriverSQLite {
		return d.quote(name)
	}
	return d.quote(schema) + "." + d.quote(name)
}

// param spells the n-th parameter (1-based). PostgreSQL's carries an explicit cast to the column's
// type: a value arrives as text, and pgx would otherwise have to guess how to encode `"42"` for an
// `integer` (DBB-005). The type is the catalogue's own `format_type`, which is valid SQL.
func (d dialect) param(n int, columnType string) string {
	switch d.driver {
	case dbml.DriverPostgres:
		if columnType == "" {
			return "$" + strconv.Itoa(n)
		}
		return "CAST($" + strconv.Itoa(n) + " AS " + columnType + ")"
	case dbml.DriverSQLServer:
		return "@p" + strconv.Itoa(n)
	default:
		return "?"
	}
}

// page is the SELECT of one page of `from` (a table and its WHERE), and how many rows the reader
// must drop before the page starts (DBB-001).
//
//   - SQL Server cannot `OFFSET` without an `ORDER BY`, so it gets a neutral one.
//   - IRIS pages with `TOP` and the rows before the page are dropped as they are read. IRIS hands
//     a foreign table's `LIMIT` to the server behind it, which SQL Server refuses ("Incorrect syntax
//     near 'LIMIT'", measured against 2026.2), and an IRIS before 2025.1 has no `LIMIT` at all.
//   - The rest take `LIMIT … OFFSET`.
func (d dialect) page(from, orderBy string, limit, offset int) (string, int) {
	switch d.driver {
	case dbml.DriverSQLServer:
		if orderBy == "" {
			orderBy = " ORDER BY (SELECT NULL)"
		}
		return fmt.Sprintf("SELECT * FROM %s%s OFFSET %d ROWS FETCH NEXT %d ROWS ONLY", from, orderBy, offset, limit), 0
	case dbml.DriverIRIS:
		return fmt.Sprintf("SELECT TOP %d * FROM %s%s", offset+limit, from, orderBy), offset
	default:
		return fmt.Sprintf("SELECT * FROM %s%s LIMIT %d OFFSET %d", from, orderBy, limit, offset), 0
	}
}

// insertDefaults is an insert that names no column.
func (d dialect) insertDefaults(table string) string {
	if d.driver == dbml.DriverMySQL {
		return "INSERT INTO " + table + " () VALUES ()"
	}
	return "INSERT INTO " + table + " DEFAULT VALUES"
}

// literal renders a value for the preview of a save (DBB-008). Display only: what runs is always the
// parameterised statement.
func literal(value *string) string {
	if value == nil {
		return "NULL"
	}
	return "'" + strings.ReplaceAll(*value, "'", "''") + "'"
}

// cell is `cell` with the one engine rule it needs: IRIS refuses `'true'` and `'false'` for a `BIT`
// and takes only `1` and `0`, so a boolean it returns is shown that way, and an edit of it writes
// back what the column accepts (DBB-005).
func (d dialect) cell(value any, databaseType string) *string {
	if v, ok := value.(bool); ok && d.driver == dbml.DriverIRIS {
		text := "0"
		if v {
			text = "1"
		}
		return &text
	}
	text, _ := cell(value, databaseType)
	return text
}

// cell turns a value the driver scanned into what the grid shows: text, or null (DBB-005).
func cell(value any, databaseType string) (*string, bool) {
	text := func(s string) *string { return &s }
	upper := strings.ToUpper(databaseType)

	switch v := value.(type) {
	case nil:
		return nil, false
	case []byte:
		if upper == "UNIQUEIDENTIFIER" && len(v) == 16 {
			return text(sqlServerGUID(v)), false
		}
		if utf8.Valid(v) && !dbml.IsBinaryType(databaseType) {
			return text(string(v)), false
		}
		return text(`\x` + hex.EncodeToString(v)), true
	case string:
		return text(v), false
	case time.Time:
		return text(formatTime(v, upper)), false
	case bool:
		return text(strconv.FormatBool(v)), false
	case int64:
		return text(strconv.FormatInt(v, 10)), false
	case float64:
		return text(strconv.FormatFloat(v, 'g', -1, 64)), false
	case float32:
		return text(strconv.FormatFloat(float64(v), 'g', -1, 32)), false
	case [16]byte:
		return text(fmt.Sprintf("%x-%x-%x-%x-%x", v[0:4], v[4:6], v[6:8], v[8:10], v[10:16])), false
	default:
		return text(fmt.Sprint(v)), false
	}
}

// formatTime writes a time the way the engine would read it back: a date as a date, a time as a
// time, and a zone only where the column keeps one.
func formatTime(t time.Time, upper string) string {
	switch {
	case upper == "DATE":
		return t.Format("2006-01-02")
	case upper == "TIME" || upper == "TIMETZ":
		return t.Format("15:04:05.999999999")
	case strings.Contains(upper, "TZ") || strings.Contains(upper, "OFFSET"):
		return t.Format("2006-01-02 15:04:05.999999999-07:00")
	default:
		return t.Format("2006-01-02 15:04:05.999999999")
	}
}

// sqlServerGUID formats a `uniqueidentifier`, whose first three groups SQL Server stores
// little-endian.
func sqlServerGUID(b []byte) string {
	return fmt.Sprintf("%02X%02X%02X%02X-%02X%02X-%02X%02X-%X-%X",
		b[3], b[2], b[1], b[0], b[5], b[4], b[7], b[6], b[8:10], b[10:16])
}
