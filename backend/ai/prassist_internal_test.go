package ai

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestACIFailureIsCutAtItsThreeHeadingsOrShownWhole(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		text string
		want CIFailure
	}{
		"the three headings": {
			text: "### FAILED\nBackend: `TestGreet`\n\n### CAUSE\napp.go:4\n\n### FIX\n- Restore it\n",
			want: CIFailure{Failed: "Backend: `TestGreet`", Cause: "app.go:4", Fix: "- Restore it"},
		},
		"words before the first heading are dropped": {
			text: "Here it is.\n\n### FAILED\na\n### CAUSE\nb\n### FIX\nc",
			want: CIFailure{Failed: "a", Cause: "b", Fix: "c"},
		},
		"a heading missing": {
			text: "### FAILED\na\n### FIX\nc",
			want: CIFailure{},
		},
		"the headings out of order": {
			text: "### CAUSE\nb\n### FAILED\na\n### FIX\nc",
			want: CIFailure{},
		},
		"no headings at all": {
			text: "  The log was cut before the error.  ",
			want: CIFailure{},
		},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := splitCIFailure(test.text)

			assert.Equal(t, test.want.Failed, got.Failed)
			assert.Equal(t, test.want.Cause, got.Cause)
			assert.Equal(t, test.want.Fix, got.Fix)
			assert.NotEmpty(t, got.Raw, "the whole answer is always kept")
		})
	}
}

func TestAnAssistPromptSaysWhatItMayReadAndWhichLanguageToAnswerIn(t *testing.T) {
	t.Parallel()

	for _, name := range []string{PromptCIFailure, PromptThreadReply} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			withCheckout := assistPrompt(name, true, "en")
			assert.Contains(t, withCheckout, assistMayRead)
			assert.Contains(t, withCheckout, "Answer in ENGLISH")
			assert.NotContains(t, withCheckout, "{{")

			without := assistPrompt(name, false, "")
			assert.Contains(t, without, assistCannot)
			assert.Contains(t, without, "Answer in SPANISH", "an unset language is Spanish, like a review's")
		})
	}
}
