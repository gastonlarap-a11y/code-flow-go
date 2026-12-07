package protected_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/gastonlarap-a11y/code-flow/backend/shared/protected"
)

func TestMode(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"a workspace that never chose", "", protected.ModeAuto},
		{"only blanks", " \n\t", protected.ModeAuto},
		{"auto", "auto", protected.ModeAuto},
		{"rules", "rules", protected.ModeRules},
		{"rules, as a person might have typed it", "  Rules\n", protected.ModeRules},
		{"a word a later version wrote is no reason to refuse a turn everything", "ask", protected.ModeAuto},
		{"rules among other words is not the word", "rules and more", protected.ModeAuto},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, protected.Mode(tc.text))
		})
	}
}

// The rule added to the classifier's own clears one thing and says what it leaves alone: read as
// a whole by a model, so what it must say is pinned, not its wording.
func TestSandboxRetryRule(t *testing.T) {
	for _, said := range []string{"Sandbox Retry:", "with the sandbox disabled", "failed inside the sandbox", "still judged by every other rule"} {
		assert.Contains(t, protected.SandboxRetryRule, said)
	}
	assert.Equal(t, "$defaults", protected.ClassifierDefaults)
}

// What a turn left to the classifier is told names the three things it would otherwise find out
// by being refused.
func TestAutoNote(t *testing.T) {
	for _, said := range []string{"Nobody is there to approve a command", "outside the sandbox", "`git commit` and `git push` are refused", "do not reach the same effect"} {
		assert.Contains(t, protected.AutoNote, said)
	}
}
