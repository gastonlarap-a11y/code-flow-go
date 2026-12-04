package ai_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/ai"
)

// REVIEW-053: the language of a review is one block appended after every other instruction.

func TestSpanishIsTheDefaultAndAddsNothingToAPrompt(t *testing.T) {
	tests := []struct {
		name string
		rows settings
	}{
		{name: "nothing set", rows: nil},
		{name: "spanish, named", rows: settings{"review_language": "es"}},
		{name: "a language CodeFlow does not know", rows: settings{"review_language": "tlh"}},
	}
	baseline, engine := scriptedOperations(t, nil, validAnswer)
	_, err := baseline.Review(t.Context(), "run-0", reviewRequest)
	require.NoError(t, err)
	want := engine.sent(t, 0)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			operations, engine := scriptedOperations(t, tt.rows, validAnswer)
			_, err := operations.Review(t.Context(), "run-1", reviewRequest)
			require.NoError(t, err)

			prompt := engine.sent(t, 0)
			assert.Equal(t, want, prompt, "byte for byte what a review has always sent")
			assert.NotContains(t, prompt, "## OUTPUT LANGUAGE")
			assert.Equal(t, "es", ai.NewRouter(tt.rows).ReviewLanguage(t.Context()))
		})
	}
}

func TestAnotherLanguageIsTheLastInstructionOfEveryJudgingPrompt(t *testing.T) {
	const heading = "## OUTPUT LANGUAGE: ENGLISH"

	t.Run("a structured review: after the contract, before the schema", func(t *testing.T) {
		operations, engine := scriptedOperations(t, settings{"review_language": "EN"}, validAnswer)
		_, err := operations.Review(t.Context(), "run-1", reviewRequest)
		require.NoError(t, err)

		prompt := engine.sent(t, 0)
		at := strings.Index(prompt, heading)
		require.Positive(t, at)
		assert.Greater(t, at, strings.Index(prompt, "## OUTPUT (mandatory)"), "it overrides the contract's SPANISH")
		assert.Greater(t, at, strings.Index(prompt, "## NIVEL DE REVISIÓN ACTIVO"))
		assert.Less(t, at, strings.Index(prompt, "JSON SCHEMA:"), "the schema still closes the prompt")
		assert.Contains(t, prompt, "in ENGLISH, whatever language")
		assert.NotContains(t, prompt, "{{", "no marker reaches a model")
	})

	t.Run("the markdown mode: last of all", func(t *testing.T) {
		answer := "📈 CALIDAD: Fiabilidad=A Seguridad=A Mantenibilidad=A\n🚦 Quality Gate: PASSED\n\n✅ nothing."
		operations, engine := scriptedOperations(t, settings{"review_output_mode": "legacy", "review_language": "en"}, answer)
		_, err := operations.Review(t.Context(), "run-1", reviewRequest)
		require.NoError(t, err)

		prompt := engine.sent(t, 0)
		assert.Greater(t, strings.Index(prompt, heading), strings.Index(prompt, "📈 CALIDAD: Fiabilidad={A-E}"))
	})

	t.Run("a workspace's own standard, which says Spanish", func(t *testing.T) {
		operations, engine := scriptedOperations(t, settings{"review_language": "pt"}, validAnswer)
		request := reviewRequest
		request.Template = "Review this change. Answer in Spanish."
		_, err := operations.Review(t.Context(), "run-1", request)
		require.NoError(t, err)

		prompt := engine.sent(t, 0)
		assert.Greater(t, strings.Index(prompt, "## OUTPUT LANGUAGE: PORTUGUESE"), strings.Index(prompt, "Answer in Spanish."))
	})
}

func TestTheDirectiveNamesOnlyLanguagesItKnows(t *testing.T) {
	assert.Empty(t, ai.LanguageDirective("es"))
	assert.Empty(t, ai.LanguageDirective(""))
	assert.Empty(t, ai.LanguageDirective("tlh"))

	directive := ai.LanguageDirective("en")
	assert.True(t, strings.HasPrefix(directive, "## OUTPUT LANGUAGE: ENGLISH\n"))
	assert.NotContains(t, directive, "{{")
	assert.False(t, strings.HasSuffix(directive, "\n"))
	// What must not change with the language is said in so many words: the parsers match it.
	assert.Contains(t, directive, "enumerated values are still copied exactly")
	assert.Contains(t, directive, "category slugs stay English")
}
