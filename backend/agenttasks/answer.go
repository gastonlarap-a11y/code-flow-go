package agenttasks

import (
	"encoding/json"
	"slices"
	"strings"
)

// readAnswer reads the JSON object an agent's answer carries. An engine held to a schema answers
// the object alone (AI-061); one that is not — OpenCode, agy — may put prose or a fence around it,
// and prose has braces of its own: "the handler returns {id, name}", a snippet of code. So every
// outermost group of braces is tried, the last first — an answer ends with its object more often
// than it begins with it — and the first that decodes and fits is the answer.
//
// fits tells the object asked for from another that happens to decode: any object at all decodes
// into a struct, as its zero value.
func readAnswer[T any](text string, fits func(T) bool) (T, bool) {
	for _, candidate := range slices.Backward(objects(text)) {
		var answer T
		if json.Unmarshal([]byte(candidate), &answer) == nil && fits(answer) {
			return answer, true
		}
	}
	var none T
	return none, false
}

// objects answers every outermost `{…}` group of text, in the order they appear. A brace that
// opens a group nothing closes is not one, and what follows it is read on its own.
func objects(text string) []string {
	found := make([]string, 0, 2)
	for at := 0; at < len(text); {
		open := strings.IndexByte(text[at:], '{')
		if open < 0 {
			break
		}
		open += at
		end := closing(text, open)
		if end < 0 {
			at = open + 1
			continue
		}
		found = append(found, text[open:end+1])
		at = end + 1
	}
	return found
}

// closing is the index of the brace that closes the one at open, read as JSON reads them — a brace
// inside a string is text — or -1 when none does.
func closing(text string, open int) int {
	depth, quoted, escaped := 0, false, false
	for i := open; i < len(text); i++ {
		c := text[i]
		switch {
		case escaped:
			escaped = false
		case quoted && c == '\\':
			escaped = true
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '{':
			depth++
		case c == '}':
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return -1
}

// repair is what an agent is told, once and in the same conversation, when its answer could not be
// used: why, and the shape again. The conversation already holds the task and what it read, so
// nothing else is repeated — and without a conversation to go on in, there is no asking again.
func repair(why, shape string) string {
	return "Your last answer could not be used: " + why + ". Nothing else about the task has changed, and you do not need to read anything again." +
		answerShape(shape)
}
