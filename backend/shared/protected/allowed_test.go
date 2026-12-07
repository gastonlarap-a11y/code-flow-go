package protected_test

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/shared/protected"
)

// allowedCases are the cases the renderer's `parseAllowed` is held to as well: Settings says which
// lines were left out before the person saves them, and must say what Go will do.
type allowedCases struct {
	Cases []struct {
		Name    string   `json:"name"`
		Text    string   `json:"text"`
		Rules   []string `json:"rules"`
		Ignored []string `json:"ignored"`
	} `json:"cases"`
}

func TestAllowedReadsTheThreeFormsAndLeavesOutTheRest(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile("testdata/allowed.json")
	require.NoError(t, err)
	var shared allowedCases
	require.NoError(t, json.Unmarshal(raw, &shared))
	require.NotEmpty(t, shared.Cases)

	for _, tc := range shared.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			t.Parallel()

			rules, ignored := protected.Allowed(tc.Text)
			assert.Equal(t, tc.Rules, rules)
			assert.Equal(t, tc.Ignored, ignored)
		})
	}
}

func TestAllowedIsBounded(t *testing.T) {
	t.Parallel()

	var list strings.Builder
	for i := range 100 {
		list.WriteString("make target-")
		list.WriteString(strconv.Itoa(i))
		list.WriteString("\n")
	}
	tooLong := strings.Repeat("z", 201)
	rules, ignored := protected.Allowed(tooLong + "\n" + list.String())

	assert.Len(t, rules, 64, "a workspace lists no more rules than it may protect commands")
	assert.Equal(t, "Bash(make target-0)", rules[0])
	if assert.Len(t, ignored, 1, "a line too long to be a command is said, not dropped in silence") {
		assert.Len(t, ignored[0], 201)
	}
}

func TestAllowedNoteSaysTheRulesAndThatAProtectedCommandStillWins(t *testing.T) {
	t.Parallel()

	assert.Empty(t, protected.AllowedNote(nil), "nothing allowed is nothing to say")

	note := protected.AllowedNote([]string{"Bash(go test *)", "WebFetch(domain:go.dev)"})
	assert.Contains(t, note, "ALLOWED WITHOUT ASKING")
	assert.Contains(t, note, "- Bash(go test *)\n")
	assert.Contains(t, note, "- WebFetch(domain:go.dev)\n")
	assert.Contains(t, note, "protected command stays refused")
}
