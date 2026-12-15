package dbbrowse

import (
	"strings"
	"unicode"
)

// Splitting a script into statements, and telling the ones that read from the ones that write
// (26-db-browser.md DBB-006).
//
// This is the first of the two walls that keep a read from writing (DBB-003); the engine's own
// read-only transaction is the second. It is therefore deliberately pessimistic: anything it does
// not recognise as a read is a write, so the worst a misreading can do is ask for a confirmation
// that was not needed.

// Statement is one statement of a script, and whether it may change the database.
type Statement struct {
	Text   string `json:"text"`
	Writes bool   `json:"writes"`
}

// word is a bare word outside strings and comments, upper-cased, with the parenthesis depth it sat at.
type word struct {
	text  string
	depth int
}

// piece is one statement as the scanner found it.
type piece struct {
	text  string
	words []word
}

// split cuts a script at every `;` that is not inside a string, a quoted identifier, a comment or
// (PostgreSQL) a dollar-quoted body. Empty statements are dropped.
func split(script, driver string) []piece {
	s := scanner{src: []rune(script), driver: driver}
	return s.run()
}

type scanner struct {
	src    []rune
	driver string
	pos    int

	pieces  []piece
	start   int
	words   []word
	depth   int
	current strings.Builder
}

// next is the rune after the current one, or 0 at the end.
func (s *scanner) next() rune {
	if s.pos+1 < len(s.src) {
		return s.src[s.pos+1]
	}
	return 0
}

func (s *scanner) run() []piece {
	for s.pos < len(s.src) {
		r := s.src[s.pos]
		switch {
		case r == '-' && s.next() == '-', r == '#' && s.driver == "mysql":
			s.flushWord()
			s.skipLine()
		case r == '/' && s.next() == '*':
			s.flushWord()
			s.skipBlockComment()
		case r == '\'':
			s.flushWord()
			s.skipQuoted('\'', s.driver == "mysql")
		case r == '"':
			s.flushWord()
			s.skipQuoted('"', s.driver == "mysql")
		case r == '`' && s.driver == "mysql":
			s.flushWord()
			s.skipQuoted('`', false)
		case r == '[' && s.driver == "sqlserver":
			s.flushWord()
			s.skipQuoted(']', false)
		case r == '$' && s.driver == "postgres" && s.dollarTag() != "":
			s.flushWord()
			s.skipDollar(s.dollarTag())
		case r == ';':
			s.flushWord()
			s.cut(s.pos)
			s.pos++
			s.start = s.pos
		case r == '(':
			s.flushWord()
			s.depth++
			s.pos++
		case r == ')':
			s.flushWord()
			if s.depth > 0 {
				s.depth--
			}
			s.pos++
		case unicode.IsLetter(r) || r == '_':
			s.current.WriteRune(unicode.ToUpper(r))
			s.pos++
		case unicode.IsDigit(r) && s.current.Len() > 0:
			s.current.WriteRune(r)
			s.pos++
		default:
			s.flushWord()
			if r == '=' {
				// Recorded as a word of its own: `PRAGMA x = 1` writes where `PRAGMA x` reads.
				s.words = append(s.words, word{text: "=", depth: s.depth})
			}
			s.pos++
		}
	}
	s.flushWord()
	s.cut(len(s.src))
	return s.pieces
}

func (s *scanner) flushWord() {
	if s.current.Len() == 0 {
		return
	}
	s.words = append(s.words, word{text: s.current.String(), depth: s.depth})
	s.current.Reset()
}

func (s *scanner) cut(end int) {
	text := strings.TrimSpace(string(s.src[s.start:end]))
	if text != "" && len(s.words) > 0 {
		s.pieces = append(s.pieces, piece{text: text, words: s.words})
	}
	s.words = nil
	s.depth = 0
}

func (s *scanner) skipLine() {
	for s.pos < len(s.src) && s.src[s.pos] != '\n' {
		s.pos++
	}
}

// skipBlockComment honours PostgreSQL's nested comments; the other engines never nest, and a nested
// opener inside one of theirs is rare enough that over-skipping is the safer error.
func (s *scanner) skipBlockComment() {
	s.pos += 2
	depth := 1
	for s.pos < len(s.src) && depth > 0 {
		switch {
		case s.src[s.pos] == '/' && s.next() == '*':
			depth++
			s.pos += 2
		case s.src[s.pos] == '*' && s.next() == '/':
			depth--
			s.pos += 2
		default:
			s.pos++
		}
	}
}

// skipQuoted passes a string or quoted identifier. A doubled closing character is an escaped one in
// every engine; MySQL also escapes with a backslash inside its strings.
func (s *scanner) skipQuoted(closing rune, backslash bool) {
	s.pos++
	for s.pos < len(s.src) {
		r := s.src[s.pos]
		switch {
		case backslash && r == '\\':
			s.pos += 2
		case r == closing && s.next() == closing:
			s.pos += 2
		case r == closing:
			s.pos++
			return
		default:
			s.pos++
		}
	}
}

// dollarTag reads a PostgreSQL dollar-quote opener (`$$` or `$tag$`) at the current position, or ""
// when the `$` is something else (a `$1` parameter).
func (s *scanner) dollarTag() string {
	end := s.pos + 1
	for end < len(s.src) && (unicode.IsLetter(s.src[end]) || s.src[end] == '_' ||
		(end > s.pos+1 && unicode.IsDigit(s.src[end]))) {
		end++
	}
	if end < len(s.src) && s.src[end] == '$' {
		return string(s.src[s.pos : end+1])
	}
	return ""
}

func (s *scanner) skipDollar(tag string) {
	s.pos += len([]rune(tag))
	closing := []rune(tag)
	for s.pos < len(s.src) {
		if s.src[s.pos] == '$' && s.pos+len(closing) <= len(s.src) &&
			string(s.src[s.pos:s.pos+len(closing)]) == tag {
			s.pos += len(closing)
			return
		}
		s.pos++
	}
}

// readOnlyLeaders open a statement that cannot change anything — subject to the checks in `writes`.
var readOnlyLeaders = map[string]bool{
	"SELECT": true, "WITH": true, "VALUES": true, "TABLE": true, "SHOW": true,
	"DESCRIBE": true, "DESC": true, "EXPLAIN": true, "PRAGMA": true,
}

// dataChanging are the words that make a `WITH` or a `SELECT` write: a data-modifying CTE, or a
// `SELECT … INTO` that creates a table (PostgreSQL, SQL Server) or a file (MySQL).
var dataChanging = map[string]bool{
	"INSERT": true, "UPDATE": true, "DELETE": true, "MERGE": true, "INTO": true,
	"TRUNCATE": true, "DROP": true, "ALTER": true, "CREATE": true, "GRANT": true,
}

// writes classifies one statement. Pessimistic by design: anything unrecognised writes.
func (p piece) writes() bool {
	if len(p.words) == 0 {
		return true
	}
	leader := p.words[0].text
	if !readOnlyLeaders[leader] {
		return true
	}

	switch leader {
	case "EXPLAIN":
		// `EXPLAIN ANALYZE` runs the statement it explains, so it writes whenever that one does.
		for i, w := range p.words[1:] {
			if w.text == "ANALYZE" || w.text == "ANALYSE" {
				return piece{words: p.words[i+2:]}.writesAfterOptions()
			}
		}
		return false
	case "PRAGMA":
		// `PRAGMA user_version = 3` sets; `PRAGMA table_info(t)` reads.
		for _, w := range p.words {
			if w.text == "=" {
				return true
			}
		}
		return false
	}

	for _, w := range p.words[1:] {
		if dataChanging[w.text] {
			return true
		}
	}
	return false
}

// writesAfterOptions classifies what follows `EXPLAIN ANALYZE`, past any option words.
func (p piece) writesAfterOptions() bool {
	for i, w := range p.words {
		if readOnlyLeaders[w.text] || !isExplainOption(w.text) {
			return piece{words: p.words[i:]}.writes()
		}
	}
	return false
}

func isExplainOption(text string) bool {
	switch text {
	case "VERBOSE", "COSTS", "BUFFERS", "TIMING", "SUMMARY", "FORMAT", "TEXT", "JSON", "XML",
		"YAML", "SETTINGS", "WAL", "TRUE", "FALSE", "ON", "OFF":
		return true
	}
	return false
}

// Classify splits a script and says which of its statements write.
func Classify(script, driver string) []Statement {
	pieces := split(script, driver)
	out := make([]Statement, 0, len(pieces))
	for _, p := range pieces {
		out = append(out, Statement{Text: p.text, Writes: p.writes()})
	}
	return out
}

// singleExpression reports whether a WHERE fragment is one expression: no top-level `;`, so it
// cannot end the query and start another.
func singleExpression(fragment, driver string) bool {
	return !hasTopLevelSemicolon(fragment, driver)
}

func hasTopLevelSemicolon(fragment, driver string) bool {
	s := scanner{src: []rune(fragment), driver: driver}
	semicolons := 0
	for s.pos < len(s.src) {
		r := s.src[s.pos]
		switch {
		case r == '-' && s.next() == '-', r == '#' && driver == "mysql":
			s.skipLine()
		case r == '/' && s.next() == '*':
			s.skipBlockComment()
		case r == '\'':
			s.skipQuoted('\'', driver == "mysql")
		case r == '"':
			s.skipQuoted('"', driver == "mysql")
		case r == '`' && driver == "mysql":
			s.skipQuoted('`', false)
		case r == '[' && driver == "sqlserver":
			s.skipQuoted(']', false)
		case r == '$' && driver == "postgres" && s.dollarTag() != "":
			s.skipDollar(s.dollarTag())
		case r == ';':
			semicolons++
			s.pos++
		default:
			s.pos++
		}
	}
	return semicolons > 0
}
