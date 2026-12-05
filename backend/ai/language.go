package ai

import (
	"context"
	"strings"
)

// The language a review is written in (REVIEW-053).
//
// Every judging prompt — the standards a workspace can edit, the output contracts, the verifier —
// says SPANISH, and a workspace's own standard may say anything. So the language is not a marker
// inside any of them: it is one block appended after them all, the way a level's directive is,
// which overrides whatever they said. Spanish, the default, appends nothing — the prompts a
// Spanish review sends are byte for byte what they were.
//
// What changes is the model's own sentences. The finding format — its Spanish field names, the
// enumerated severities and types, the headings the parsers match (XLANG-001) — is the same in
// every language.

// settingReviewLanguage is the app setting's key.
const settingReviewLanguage = "review_language"

// ReviewLanguages are the values the setting takes and the name each goes by in a prompt. The
// first is the default.
var reviewLanguages = []struct{ code, name string }{
	{"es", "SPANISH"},
	{"en", "ENGLISH"},
	{"pt", "PORTUGUESE"},
}

// ReviewLanguage is the code of the language reviews are written in: the setting when it names a
// known language, Spanish otherwise — an unknown value is a typo, not a reason to refuse a review.
func (r Router) ReviewLanguage(ctx context.Context) string {
	stored := strings.ToLower(r.setting(ctx, settingReviewLanguage))
	for _, language := range reviewLanguages {
		if language.code == stored {
			return stored
		}
	}
	return reviewLanguages[0].code
}

// LanguageName is what a prompt calls a language: the name of the one the code stands for, Spanish
// for a code that names none.
func LanguageName(code string) string {
	for _, language := range reviewLanguages {
		if language.code == code {
			return language.name
		}
	}
	return reviewLanguages[0].name
}

// LanguageDirective is the block that makes a judging prompt answer in a language, or "" for
// Spanish and for a code that names none.
func LanguageDirective(code string) string {
	for _, language := range reviewLanguages[1:] {
		if language.code == code {
			return strings.TrimRight(strings.ReplaceAll(Prompt(PromptReviewLanguage), "{{LANGUAGE}}", language.name), "\n")
		}
	}
	return ""
}
