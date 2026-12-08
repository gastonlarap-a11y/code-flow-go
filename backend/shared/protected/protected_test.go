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

// AGT-039: recording and sending the work are held in every workspace, before its own list.
func TestHeld(t *testing.T) {
	cases := []struct {
		name     string
		patterns []string
		want     []string
	}{
		{"a workspace that lists nothing", nil, []string{"git commit *", "git push *"}},
		{"before the workspace's own", []string{"terraform apply *", "az *"}, []string{"git commit *", "git push *", "terraform apply *", "az *"}},
		{"one the workspace listed too is said once", []string{"az *", "git push *"}, []string{"git commit *", "git push *", "az *"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, protected.Held(tc.patterns))
		})
	}

	t.Run("each caller gets a list of its own", func(t *testing.T) {
		first := protected.RecordAndSend()
		first[0] = "changed"
		assert.Equal(t, []string{"git commit *", "git push *"}, protected.RecordAndSend())
	})
}

func TestClaudeRules(t *testing.T) {
	assert.Equal(t, []string{"Bash(terraform apply *)", "Bash(az *)"}, protected.ClaudeRules([]string{"terraform apply *", "az *"}))
	assert.Empty(t, protected.ClaudeRules(nil))
	assert.NotNil(t, protected.ClaudeRules(nil))
}

// agy matches a rule's words against a command's first words and takes no wildcard inside one.
func TestAntigravityRules(t *testing.T) {
	tests := []struct {
		name     string
		patterns []string
		want     []string
	}{
		{"a commit and a push", protected.RecordAndSend(), []string{"command(git commit)", "command(git push)"}},
		{"a bare command", []string{"terraform"}, []string{"command(terraform)"}},
		{"a wildcard in the middle asks about everything before it", []string{"kubectl * --context prod*"}, []string{"command(kubectl)"}},
		{"a word that ends in one is not a word to match", []string{"az deploy* now"}, []string{"command(az)"}},
		{"nothing before the first wildcard is left to the note", []string{"* --force", "*"}, []string{}},
		{"two patterns that come to the same rule are one", []string{"az *", "az * --yes"}, []string{"command(az)"}},
		{"none", nil, []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rules := protected.AntigravityRules(tt.patterns)
			assert.Equal(t, tt.want, rules)
			assert.NotNil(t, rules)
		})
	}
}

func TestNote(t *testing.T) {
	assert.Empty(t, protected.Note(nil))

	note := protected.Note([]string{"terraform apply *", "az *"})
	assert.True(t, strings.HasPrefix(note, "PROTECTED COMMANDS\n"))
	assert.Contains(t, note, "- terraform apply *\n- az *\n")
	assert.Contains(t, note, "stop and say exactly which command")
	assert.Contains(t, note, "never reach the same effect another way")
}
