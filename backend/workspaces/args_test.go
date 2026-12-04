package workspaces_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/gastonlarap-a11y/code-flow/backend/workspaces"
)

func TestSplitArgs(t *testing.T) {
	tests := []struct {
		name string
		line string
		want []string
	}{
		{"empty", "  ", []string{}},
		{"plain words split as before", "-y  @scope/server\t--port 3000", []string{"-y", "@scope/server", "--port", "3000"}},
		{"double quotes group a path with spaces", `--root "/Users/me/My Repo"`, []string{"--root", "/Users/me/My Repo"}},
		{"single quotes are literal", `--msg 'say "hi" \n'`, []string{"--msg", `say "hi" \n`}},
		{"escapes inside double quotes", `"a \"b\" c\\d"`, []string{`a "b" c\d`}},
		{"a Windows path keeps its backslashes", `C:\tools\mcp.exe --flag`, []string{`C:\tools\mcp.exe`, "--flag"}},
		{"quotes inside a word join it", `--name=Joe" "Doe`, []string{"--name=Joe Doe"}},
		{"an empty quoted argument is kept", `--x ""`, []string{"--x", ""}},
		{"an unclosed quote runs to the end", `--x "a b`, []string{"--x", "a b"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, workspaces.SplitArgs(tt.line))
		})
	}
}
