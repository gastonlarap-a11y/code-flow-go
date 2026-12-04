// Package jsonextract finds the JSON object in a model's answer.
//
// A model asked for JSON alone still writes a sentence before it now and then, or wraps it in a
// fence. Two features read such answers — Archify diagrams and structured review findings — so the
// search lives here once.
package jsonextract

import (
	"encoding/json"
	"strings"
)

// FirstObject is the whole answer when it is one JSON object, else the first balanced `{…}` in it
// that parses as an object. The second result is false when there is none.
func FirstObject(answer string) ([]byte, bool) {
	text := strings.TrimSpace(answer)
	if strings.HasPrefix(text, "{") && json.Valid([]byte(text)) {
		return []byte(text), true
	}
	for start := strings.IndexByte(text, '{'); start >= 0; {
		if end := balancedEnd(text, start); end > start {
			candidate := text[start : end+1]
			var object map[string]json.RawMessage
			if json.Unmarshal([]byte(candidate), &object) == nil {
				return []byte(candidate), true
			}
		}
		next := strings.IndexByte(text[start+1:], '{')
		if next < 0 {
			break
		}
		start += 1 + next
	}
	return nil, false
}

// balancedEnd is the index of the brace that closes the one at start, stepping over strings, or -1.
func balancedEnd(text string, start int) int {
	depth, inString, escaped := 0, false, false
	for i := start; i < len(text); i++ {
		c := text[i]
		switch {
		case escaped:
			escaped = false
		case inString && c == '\\':
			escaped = true
		case c == '"':
			inString = !inString
		case inString:
		case c == '{':
			depth++
		case c == '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}
