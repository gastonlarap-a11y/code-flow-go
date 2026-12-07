package ai

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"slices"
)

// The prompt files, embedded byte-for-byte.
//
// Since 3.15 they are this repository's own text rather than VERBATIM copies of 2.x: the port is
// long finished, and they are improved like any other code. Two things still bind them: two parsers
// match on what they make the model emit (XLANG-001 pins the finding format, XLANG-016 the
// acceptance-criteria verdict block), and a stored user prompt is recognised as "still the
// default" by the SHA-256 of its bytes — so a changed seeded prompt appends its outgoing digest to
// formerDefaults below. A trailing newline added by an editor changes that digest and silently turns every
// unedited prompt in every existing install into "the user customised this".
//
// Embedded rather than read from disk for the same reason the tray icon is: a file that can go
// missing produces a degraded app that never says so.
//
//go:embed prompts/*.txt
var promptFS embed.FS

// Prompt names, as the files are called. Exported because the storage backfill, the review
// pipeline and the DBML assistant all reach for specific ones.
const (
	PromptPRReviewStandard        = "DEFAULT_PR_REVIEW_STANDARD"
	PromptTicketReviewStandard    = "DEFAULT_TICKET_REVIEW_STANDARD"
	PromptPRDescription           = "DEFAULT_PR_DESCRIPTION_TEMPLATE"
	PromptAnalyze                 = "DEFAULT_ANALYZE_TEMPLATE"
	PromptCommit                  = "DEFAULT_COMMIT_TEMPLATE"
	PromptResolveConflict         = "DEFAULT_RESOLVE_CONFLICT_TEMPLATE"
	PromptChatSystem              = "DEFAULT_CHAT_SYSTEM_PROMPT"
	PromptInlineEdit              = "DEFAULT_INLINE_EDIT_PROMPT"
	PromptFixFinding              = "FIX_FINDING_SYSTEM_PROMPT"
	PromptDBMLEdit                = "DBML_EDIT_PROMPT"
	PromptDBMLExplain             = "DBML_EXPLAIN_PROMPT"
	PromptDBMLReview              = "DBML_REVIEW_PROMPT"
	PromptReviewLevelBasico       = "REVIEW_LEVEL_BASICO"
	PromptReviewLevelCompleto     = "REVIEW_LEVEL_COMPLETO"
	PromptReviewLevelUltra        = "REVIEW_LEVEL_ULTRA"
	PromptReviewLevelUltraNoClone = "REVIEW_LEVEL_ULTRA_NO_CLONE"

	// The output contracts are CodeFlow's, not the user's: appended after an editable standard and
	// never seeded into a row, so a parser and the text that feeds it always change together.
	PromptOutputFindingsJSON     = "OUTPUT_CONTRACT_FINDINGS"
	PromptOutputTicketJSON       = "OUTPUT_CONTRACT_TICKET"
	PromptOutputFindingsMarkdown = "OUTPUT_FORMAT_FINDINGS_MARKDOWN"
	PromptOutputTicketMarkdown   = "OUTPUT_FORMAT_TICKET_MARKDOWN"
	// PromptOutputPreviousJSON is added to the findings contract on a re-review (REVIEW-045).
	PromptOutputPreviousJSON = "OUTPUT_CONTRACT_PREVIOUS"

	// PromptReviewVerifier is the second reviewer's whole brief (REVIEW-042). CodeFlow's too.
	PromptReviewVerifier = "REVIEW_VERIFIER"
	// PromptReviewWorker is appended to the standard for a reviewer that has one part of a large
	// pull request; PromptReviewCrossFile is the whole brief of the one that reads across the
	// parts (REVIEW-050). CodeFlow's as well.
	PromptReviewWorker    = "REVIEW_WORKER"
	PromptReviewCrossFile = "REVIEW_CROSSFILE"
	// PromptReviewLanguage is appended last to a judging prompt that is not to answer in Spanish
	// (REVIEW-053).
	PromptReviewLanguage = "REVIEW_LANGUAGE"
	// PromptCIFailure is the whole brief of the turn that reads why a pull request's CI failed
	// (REVIEW-054); PromptThreadReply of the one that drafts an answer to a thread (REVIEW-055).
	PromptCIFailure   = "CI_FAILURE_ANALYSIS"
	PromptThreadReply = "PR_THREAD_REPLY"
)

// WorkspacePromptKinds maps each `workspace_prompts.kind` that has a built-in default to the prompt
// that backs it. The one list both the storage backfill (which seeds and refreshes the rows) and
// the Settings editor (which shows "the default") read, so the two cannot drift again: they were
// two copies, and both forgot `ticket_review_standard`, which made the editor offer the pull
// request standard as the ticket one's default.
var WorkspacePromptKinds = map[string]string{
	"review_standard":        PromptPRReviewStandard,
	"ticket_review_standard": PromptTicketReviewStandard,
	"pr_description":         PromptPRDescription,
}

// AllPrompts is every embedded name, for the test that proves none went missing in the move from
// docs/verbatim/.
func AllPrompts() []string {
	return []string{
		PromptPRReviewStandard, PromptTicketReviewStandard, PromptPRDescription,
		PromptAnalyze, PromptCommit, PromptResolveConflict, PromptChatSystem, PromptInlineEdit,
		PromptFixFinding, PromptDBMLEdit, PromptDBMLExplain, PromptDBMLReview,
		PromptReviewLevelBasico, PromptReviewLevelCompleto, PromptReviewLevelUltra,
		PromptReviewLevelUltraNoClone,
		PromptOutputFindingsJSON, PromptOutputTicketJSON, PromptOutputFindingsMarkdown, PromptOutputTicketMarkdown,
		PromptReviewVerifier, PromptOutputPreviousJSON,
		PromptReviewWorker, PromptReviewCrossFile, PromptReviewLanguage,
		PromptCIFailure, PromptThreadReply,
	}
}

// Prompt returns one prompt's text. It panics on an unknown name: every caller passes one of the
// constants above, so a miss is a typo caught at start-up rather than an empty prompt sent to a
// model — which would produce a plausible-looking review with none of the rules applied.
func Prompt(name string) string {
	data, err := promptFS.ReadFile("prompts/" + name + ".txt")
	if err != nil {
		panic("ai: unknown prompt " + name)
	}
	return string(data)
}

// Digest is the lowercase hex SHA-256 of a prompt's UTF-8 bytes, which is the identity
// SeededPromptHistory compares against.
func Digest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// formerDefaults are the digests of prompts CodeFlow shipped in earlier versions.
//
// The problem they solve: a workspace's `review_standard` row is seeded with the built-in default
// when the workspace is created. When a release improves that default, every workspace that never
// touched it is still holding the old text — and the app cannot tell "never edited" from
// "deliberately kept" without remembering what the old default was.
//
// So it remembers. A stored row whose digest matches one of these is an unedited former default
// and is replaced by the current one; anything else is the user's own writing and is never touched.
//
// **Before changing a seeded prompt, append its outgoing digest here.** Forgetting means every
// user who never edited it keeps the old text forever, silently.
var formerDefaults = map[string][]string{
	PromptPRReviewStandard: {
		"6b8bdda6da739ae4f60809830e7854a91278d0a32862a8e80385ac76d1f3d0c4", // v2.5.1
		"c8d89419c291a6e6b84bdff0e73c85a7ba6dd98b751651fb023d2d70d80751c8", // v3.14.0, the last with its own output format
		"9dcb3b8f18e04468f4f7442ce5d14bacb6eafd6b75ae71a040a7b51e24bf74d9", // v3.15.0–v3.23.0, before "what makes a finding"
	},
	PromptTicketReviewStandard: {
		"a5cb429d5f7e034aec95e3e381164cc8198293f339b6b6c606653ebc6cc1756c", // v2.5.1
		"d3e2d4d7249f76266e1227ba97cfbaa91c177097a49f91b1087b793c6b0d8041", // v3.14.0, the last with its own output format
		"b21d08f5676eead6eb6cf8cc3eb579f5791d66a508c837de2db0499022528134", // v3.15.0–v3.36.0, before reading existing code and judging it were told apart
	},
	PromptPRDescription: {
		"77fb806db72a4cc1937cb5a305663f975636ffdafeb86a8548ccf04484eb325a", // v3.14.0
	},
}

// IsFormerDefault reports whether stored text is a superseded built-in default of the named
// prompt, and therefore safe to replace.
func IsFormerDefault(name, stored string) bool {
	digest := Digest(stored)
	return slices.Contains(formerDefaults[name], digest)
}

// RefreshSeededPrompt returns the text a stored prompt row should hold now.
//
// The three cases, in the order they are tested:
//
//	empty            → the current default (empty means "use the built-in", so it is reseeded)
//	a former default → the current default (unedited, so the improvement lands)
//	anything else    → unchanged (the user wrote it)
func RefreshSeededPrompt(name, stored string) string {
	if stored == "" || IsFormerDefault(name, stored) {
		return Prompt(name)
	}
	return stored
}

// VerifyPrompts checks that every declared prompt is present and non-empty. Called by the storage
// migration that backfills them, so a packaging mistake fails at start-up with a name in the
// message rather than at the moment someone asks for a review.
func VerifyPrompts() error {
	for _, name := range AllPrompts() {
		data, err := promptFS.ReadFile("prompts/" + name + ".txt")
		if err != nil {
			return fmt.Errorf("prompt %s is missing from the binary: %w", name, err)
		}
		if len(data) == 0 {
			return fmt.Errorf("prompt %s is empty", name)
		}
	}
	return nil
}
