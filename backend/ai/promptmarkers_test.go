package ai_test

import (
	"regexp"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/gastonlarap-a11y/code-flow/backend/ai"
)

// A `{{MARKER}}` in a prompt file is filled by the code that composes the prompt, and nothing but
// this list joins the two: a marker added to a file and to no replacer reaches the model as
// written, in a prompt that otherwise reads fine. Each file is held to exactly the markers its
// composer fills — `ReviewLevelDirective`, `verifierPrompt`, `workerDirective`, `crossFileJob`,
// `LanguageDirective`, `assistPrompt`.
var promptMarkers = map[string][]string{
	ai.PromptReviewLevelBasico:       {"IGNORED", "REPORTED"},
	ai.PromptReviewLevelCompleto:     {"IGNORED", "REPORTED"},
	ai.PromptReviewLevelUltra:        {"REPORTED"},
	ai.PromptReviewLevelUltraNoClone: {"REPORTED"},
	ai.PromptReviewVerifier:          {"READING"},
	ai.PromptReviewWorker:            {"FILES", "OUTSIDE", "PART", "PARTS"},
	ai.PromptReviewCrossFile:         {"IGNORED", "REPORTED"},
	ai.PromptReviewLanguage:          {"LANGUAGE"},
	ai.PromptCIFailure:               {"LANGUAGE", "READING"},
	ai.PromptThreadReply:             {"LANGUAGE", "READING"},
}

var markerPattern = regexp.MustCompile(`\{\{([A-Z_]+)\}\}`)

func TestEveryPromptMarkerIsOneItsComposerFills(t *testing.T) {
	t.Parallel()

	for _, name := range ai.AllPrompts() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			found := make([]string, 0, 4)
			for _, match := range markerPattern.FindAllStringSubmatch(ai.Prompt(name), -1) {
				if !slices.Contains(found, match[1]) {
					found = append(found, match[1])
				}
			}
			slices.Sort(found)

			want := promptMarkers[name]
			if want == nil {
				want = []string{}
			}
			assert.Equal(t, want, found)
		})
	}
}
