package dbbrowse

import (
	"strings"
	"unicode"

	"github.com/gastonlarap-a11y/coraflow/backend/dbml"
)

// Which table a console result came from, so the result can be edited and its keys followed as a
// table's rows are (DBB-006, DBB-010).
//
// Only one shape is recognised, and anything else leaves the result read-only:
//
//	SELECT [TOP n | TOP (n)] * | t.* | col, t.col, … FROM [schema.]table [[AS] alias]
//	       [WHERE … | ORDER BY … | LIMIT … | OFFSET … | FETCH …]
//
// No join, no second table after a comma, no subquery in FROM, no UNION, GROUP BY, HAVING or
// DISTINCT, and no column that is not a column: an alias, an expression or a function would make a
// result column stand for something that is not the table's own, and an edit of it would write the
// wrong place. Failing to recognise a query is always safe; recognising a wrong one is not.

// sqlName is one part of a name as written: quoted names compare exactly, bare ones in any case.
type sqlName struct {
	text   string
	quoted bool
}

func (n sqlName) matches(actual string) bool {
	if n.quoted {
		return n.text == actual
	}
	return strings.EqualFold(n.text, actual)
}

// sourceQuery is what a recognised SELECT reads.
type sourceQuery struct {
	schema *sqlName
	table  sqlName
}

type tokenKind int

const (
	tokenWord   tokenKind = iota // a bare word: a keyword or a name
	tokenQuoted                  // a quoted name
	tokenNumber
	tokenString
	tokenPunct
)

type token struct {
	kind tokenKind
	text string
}

func (t token) is(keyword string) bool {
	return t.kind == tokenWord && strings.EqualFold(t.text, keyword)
}

func (t token) punct(p string) bool {
	return t.kind == tokenPunct && t.text == p
}

func (t token) name() (sqlName, bool) {
	switch t.kind {
	case tokenWord:
		if reserved[strings.ToUpper(t.text)] {
			return sqlName{}, false
		}
		return sqlName{text: t.text}, true
	case tokenQuoted:
		return sqlName{text: t.text, quoted: true}, true
	default:
		return sqlName{}, false
	}
}

// reserved are the words that cannot be a bare name here: they start a clause, or make the query
// something other than a read of one table.
var reserved = map[string]bool{
	"SELECT": true, "FROM": true, "WHERE": true, "ORDER": true, "BY": true, "GROUP": true, "HAVING": true,
	"LIMIT": true, "OFFSET": true, "FETCH": true, "UNION": true, "EXCEPT": true, "INTERSECT": true,
	"MINUS": true, "JOIN": true, "INNER": true, "LEFT": true, "RIGHT": true, "FULL": true, "OUTER": true,
	"CROSS": true, "NATURAL": true, "ON": true, "USING": true, "AS": true, "DISTINCT": true, "ALL": true,
	"TOP": true, "INTO": true, "WINDOW": true, "FOR": true, "WITH": true, "LATERAL": true, "APPLY": true,
	"PIVOT": true, "UNPIVOT": true, "TABLESAMPLE": true, "QUALIFY": true, "CONNECT": true, "START": true,
}

// tokenize reads a statement into tokens, dropping comments. Quoting follows the engine: `"…"` is a
// name except on MySQL, where it is a string; backticks are MySQL's and brackets SQL Server's.
func tokenize(text, driver string) []token {
	src := []rune(text)
	tokens := make([]token, 0, 32)
	for i := 0; i < len(src); {
		r := src[i]
		next := rune(0)
		if i+1 < len(src) {
			next = src[i+1]
		}
		switch {
		case unicode.IsSpace(r):
			i++
		case r == '-' && next == '-', r == '#' && driver == dbml.DriverMySQL:
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case r == '/' && next == '*':
			i += 2
			for i < len(src) && (src[i] != '*' || i+1 >= len(src) || src[i+1] != '/') {
				i++
			}
			i += 2
		case r == '\'' || (r == '"' && driver == dbml.DriverMySQL):
			text, end := quoted(src, i, r)
			tokens = append(tokens, token{kind: tokenString, text: text})
			i = end
		case r == '"' || (r == '`' && driver == dbml.DriverMySQL):
			text, end := quoted(src, i, r)
			tokens = append(tokens, token{kind: tokenQuoted, text: text})
			i = end
		case r == '[' && driver == dbml.DriverSQLServer:
			text, end := quoted(src, i, ']')
			tokens = append(tokens, token{kind: tokenQuoted, text: text})
			i = end
		case unicode.IsLetter(r) || r == '_' || r == '%' || r == '@' || r == '$':
			start := i
			for i < len(src) && (unicode.IsLetter(src[i]) || unicode.IsDigit(src[i]) || strings.ContainsRune("_%@$#", src[i])) {
				i++
			}
			tokens = append(tokens, token{kind: tokenWord, text: string(src[start:i])})
		case unicode.IsDigit(r):
			start := i
			for i < len(src) && (unicode.IsDigit(src[i]) || src[i] == '.') {
				i++
			}
			tokens = append(tokens, token{kind: tokenNumber, text: string(src[start:i])})
		default:
			tokens = append(tokens, token{kind: tokenPunct, text: string(r)})
			i++
		}
	}
	return tokens
}

// quoted reads a quoted run starting at src[start], where the opening character is src[start] and
// the closing one is `closing`; a doubled closing character stands for itself. It returns the text
// inside and the index after the closing character.
func quoted(src []rune, start int, closing rune) (string, int) {
	var b strings.Builder
	for i := start + 1; i < len(src); i++ {
		if src[i] == closing {
			if i+1 < len(src) && src[i+1] == closing {
				b.WriteRune(closing)
				i++
				continue
			}
			return b.String(), i + 1
		}
		b.WriteRune(src[i])
	}
	return b.String(), len(src)
}

// parseSource recognises the one shape above, or says no.
func parseSource(text, driver string) (sourceQuery, bool) {
	p := parser{tokens: tokenize(text, driver)}
	if !p.take("SELECT") {
		return sourceQuery{}, false
	}
	if p.take("TOP") {
		if !p.top() {
			return sourceQuery{}, false
		}
	}

	// The select list, kept until the table is known: a qualified column must name it.
	var qualifiers [][]sqlName
	for {
		parts, ok := p.qualifiedName(true)
		if !ok {
			return sourceQuery{}, false
		}
		if len(parts) > 1 {
			qualifiers = append(qualifiers, parts[:len(parts)-1])
		}
		if !p.peek().punct(",") {
			break
		}
		p.pos++
	}

	if !p.take("FROM") {
		return sourceQuery{}, false
	}
	table, ok := p.qualifiedName(false)
	if !ok || len(table) > 2 {
		return sourceQuery{}, false
	}
	query := sourceQuery{table: table[len(table)-1]}
	if len(table) == 2 {
		query.schema = &table[0]
	}

	var alias *sqlName
	if p.take("AS") {
		name, ok := p.peek().name()
		if !ok {
			return sourceQuery{}, false
		}
		p.pos++
		alias = &name
	} else if name, ok := p.peek().name(); ok {
		p.pos++
		alias = &name
	}

	for _, q := range qualifiers {
		if !qualifies(q, query, alias) {
			return sourceQuery{}, false
		}
	}

	// What follows the table is a filter, an order or a limit — never a second table.
	if !p.done() && !p.peek().is("WHERE") && !p.peek().is("ORDER") && !p.peek().is("LIMIT") &&
		!p.peek().is("OFFSET") && !p.peek().is("FETCH") {
		return sourceQuery{}, false
	}
	depth := 0
	for ; !p.done(); p.pos++ {
		t := p.peek()
		switch {
		case t.punct("("):
			depth++
		case t.punct(")"):
			depth--
		case depth == 0 && (t.is("GROUP") || t.is("HAVING") || t.is("UNION") || t.is("EXCEPT") ||
			t.is("INTERSECT") || t.is("MINUS") || t.is("JOIN") || t.is("INTO") || t.is("WINDOW") ||
			t.is("FOR") || t.punct(",") && !inLimit(p.tokens, p.pos)):
			return sourceQuery{}, false
		}
	}
	return query, true
}

// inLimit says whether a comma belongs to MySQL's `LIMIT offset, count` or to an ORDER BY list,
// where it is harmless; anywhere else at the top level after FROM it would add a table.
func inLimit(tokens []token, at int) bool {
	for i := at - 1; i >= 0; i-- {
		switch {
		case tokens[i].is("LIMIT"), tokens[i].is("ORDER"):
			return true
		case tokens[i].is("WHERE"), tokens[i].is("FROM"):
			return false
		}
	}
	return false
}

// qualifies says whether a column's qualifier names the table read: its alias when it has one,
// otherwise the table, with or without its schema.
func qualifies(qualifier []sqlName, query sourceQuery, alias *sqlName) bool {
	if alias != nil {
		return len(qualifier) == 1 && qualifier[0].text == alias.text && qualifier[0].quoted == alias.quoted ||
			len(qualifier) == 1 && !qualifier[0].quoted && !alias.quoted && strings.EqualFold(qualifier[0].text, alias.text)
	}
	same := func(a, b sqlName) bool {
		if a.quoted || b.quoted {
			return a.text == b.text
		}
		return strings.EqualFold(a.text, b.text)
	}
	switch len(qualifier) {
	case 1:
		return same(qualifier[0], query.table)
	case 2:
		return query.schema != nil && same(qualifier[0], *query.schema) && same(qualifier[1], query.table)
	default:
		return false
	}
}

type parser struct {
	tokens []token
	pos    int
}

func (p *parser) done() bool { return p.pos >= len(p.tokens) }

func (p *parser) peek() token {
	if p.done() {
		return token{kind: tokenPunct}
	}
	return p.tokens[p.pos]
}

func (p *parser) take(keyword string) bool {
	if p.peek().is(keyword) {
		p.pos++
		return true
	}
	return false
}

// top reads the count after TOP: `n` or `(n)`.
func (p *parser) top() bool {
	if p.peek().punct("(") {
		p.pos++
		if p.peek().kind != tokenNumber {
			return false
		}
		p.pos++
		if !p.peek().punct(")") {
			return false
		}
		p.pos++
		return true
	}
	if p.peek().kind != tokenNumber {
		return false
	}
	p.pos++
	return true
}

// qualifiedName reads `a`, `a.b` or `a.b.c`. With `star`, the last part may be `*`, returned as a
// part of its own so a bare `*` has no qualifier.
func (p *parser) qualifiedName(star bool) ([]sqlName, bool) {
	parts := make([]sqlName, 0, 3)
	for {
		t := p.peek()
		if star && t.punct("*") {
			p.pos++
			return append(parts, sqlName{text: "*"}), true
		}
		name, ok := t.name()
		if !ok {
			return nil, false
		}
		p.pos++
		parts = append(parts, name)
		if !p.peek().punct(".") || len(parts) == 3 {
			return parts, true
		}
		p.pos++
	}
}

// defaultSchemas are where an engine looks for a table named without a schema.
var defaultSchemas = map[string]string{
	dbml.DriverPostgres:  "public",
	dbml.DriverSQLServer: "dbo",
	dbml.DriverIRIS:      "SQLUser",
}

// resolveSource finds the table a query names in the schema read: by its schema when given, else the
// one table of that name, else the one in the engine's default schema. Two candidates and no way to
// choose leave the result read-only.
func resolveSource(snapshot dbml.SchemaSnapshot, driver string, query sourceQuery) (dbml.SnapshotTable, bool) {
	var found []dbml.SnapshotTable
	for _, table := range snapshot.Tables {
		if !query.table.matches(table.Name) {
			continue
		}
		if query.schema != nil && !query.schema.matches(table.Schema) {
			continue
		}
		found = append(found, table)
	}
	// A bare name that matches in two cases picks the one written exactly.
	if len(found) > 1 && !query.table.quoted {
		exact := make([]dbml.SnapshotTable, 0, 1)
		for _, table := range found {
			if table.Name == query.table.text {
				exact = append(exact, table)
			}
		}
		if len(exact) > 0 {
			found = exact
		}
	}
	if len(found) > 1 && query.schema == nil {
		for _, table := range found {
			if table.Schema == defaultSchemas[driver] {
				return table, true
			}
		}
	}
	if len(found) != 1 {
		return dbml.SnapshotTable{}, false
	}
	return found[0], true
}
