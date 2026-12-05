package protected_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/gastonlarap-a11y/code-flow/backend/shared/protected"
)

func TestParse(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []string
	}{
		{"nothing", "", []string{}},
		{"only blanks and comments", "\n  \n# deploys\n", []string{}},
		{
			"one a line, trimmed, in the person's order",
			"  terraform   apply *  \n# cloud\naz *\r\nkubectl * --context prod*\n",
			[]string{"terraform apply *", "az *", "kubectl * --context prod*"},
		},
		{"said twice, kept once", "az *\naz  *\n", []string{"az *"}},
		{"a parenthesis would close the rule", "echo $(az login)\nssh *\n", []string{"ssh *"}},
		{"nothing but wildcards would protect everything", "*\n* *\n:*\nssh *\n", []string{"ssh *"}},
		{"too long to be a command's first words", strings.Repeat("a", 201) + "\nssh *\n", []string{"ssh *"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := protected.Parse(tc.text)
			assert.NotNil(t, got)
			assert.Equal(t, tc.want, got)
		})
	}

	t.Run("bounded", func(t *testing.T) {
		var text strings.Builder
		for i := range 100 {
			text.WriteString("cmd")
			text.WriteString(strings.Repeat("x", i))
			text.WriteString(" *\n")
		}
		assert.Len(t, protected.Parse(text.String()), 64)
	})
}

func TestClaudeRules(t *testing.T) {
	assert.Equal(t, []string{"Bash(terraform apply *)", "Bash(az *)"}, protected.ClaudeRules([]string{"terraform apply *", "az *"}))
	assert.Empty(t, protected.ClaudeRules(nil))
	assert.NotNil(t, protected.ClaudeRules(nil))
}

func TestNote(t *testing.T) {
	assert.Empty(t, protected.Note(nil))

	note := protected.Note([]string{"terraform apply *", "az *"})
	assert.True(t, strings.HasPrefix(note, "PROTECTED COMMANDS\n"))
	assert.Contains(t, note, "- terraform apply *\n- az *\n")
	assert.Contains(t, note, "stop and say exactly which command")
	assert.Contains(t, note, "never reach the same effect another way")
}
