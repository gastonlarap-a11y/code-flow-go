package workspaces

import "strings"

// SplitArgs splits an MCP server's argument line the way a person typed it: on whitespace, except
// inside single or double quotes, which group and are removed. Inside double quotes `\"` and `\\`
// are escapes; everywhere else a backslash is literal, so a Windows path survives unquoted.
//
// It replaced `strings.Fields`, which cut `--root "/Users/me/My Repo"` into three arguments, two
// of them carrying a stray quote. A line with no quotes splits exactly as before, so stored rows
// need no migration. An unclosed quote runs to the end of the line rather than failing: the line
// is stored data, and a server that starts with an odd argument says more than one that is
// silently dropped.
func SplitArgs(line string) []string {
	args := make([]string, 0, 4)
	var current strings.Builder
	inToken := false
	var quote rune

	runes := []rune(line)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case quote == '\'':
			if r == '\'' {
				quote = 0
			} else {
				current.WriteRune(r)
			}
		case quote == '"':
			switch {
			case r == '"':
				quote = 0
			case r == '\\' && i+1 < len(runes) && (runes[i+1] == '"' || runes[i+1] == '\\'):
				i++
				current.WriteRune(runes[i])
			default:
				current.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, inToken = r, true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if inToken {
				args = append(args, current.String())
				current.Reset()
				inToken = false
			}
		default:
			current.WriteRune(r)
			inToken = true
		}
	}
	if inToken {
		args = append(args, current.String())
	}
	return args
}
