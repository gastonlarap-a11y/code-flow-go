package git_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/git"
)

// REVIEW-041: what a review's findings are checked against comes out of the parsed diff alone.

func TestAReviewSourceIsTheFileAsItNowReads(t *testing.T) {
	lines := sourceLines(goSource)
	changed := indexOfLine(t, lines, `	return fmt.Sprintf("hola %s", name)`)

	sources := git.ReviewSources([]git.FileDiff{file("main.go", lines, changed)})

	require.Len(t, sources, 1)
	source := sources[0]
	assert.Equal(t, "main.go", source.Path)
	require.Len(t, source.Lines, len(lines), "whole-file context means every line is there")
	assert.Equal(t, git.SourceLine{Number: changed, Content: lines[changed-1]}, source.Lines[changed-1])

	// The declaration the change sits in, doc comment to closing brace — and not the next one.
	require.Len(t, source.Blocks, 1)
	assert.Equal(t, [2]int{
		indexOfLine(t, lines, "// Greet says hello to somebody."),
		indexOfLine(t, lines, "}"),
	}, source.Blocks[0])
	assert.Empty(t, source.Removed)
}

func TestAReviewSourceKeepsTheLinesTheChangeRemoved(t *testing.T) {
	const diff = `diff --git a/auth/session.go b/auth/session.go
index 1111111..2222222 100644
--- a/auth/session.go
+++ b/auth/session.go
@@ -10,5 +10,4 @@ func Session(id string) (*User, error) {
 	user := findUser(id)
-	if user == nil {
-		return nil, ErrNoUser
-	}
+	audit(id)
 	return user.Profile(), nil
 }
`
	sources := git.ReviewSources(git.ParseDiffText(diff))

	require.Len(t, sources, 1)
	source := sources[0]
	assert.Equal(t, "auth/session.go", source.Path)
	assert.Equal(t, []string{"	if user == nil {", "		return nil, ErrNoUser", "	}"}, source.Removed)

	// A provider's diff carries the hunks alone: those are the lines there are, with their own numbers.
	assert.Equal(t, []git.SourceLine{
		{Number: 10, Content: "	user := findUser(id)"},
		{Number: 11, Content: "	audit(id)"},
		{Number: 12, Content: "	return user.Profile(), nil"},
		{Number: 13, Content: "}"},
	}, source.Lines)
	require.NotEmpty(t, source.Blocks)
	assert.LessOrEqual(t, source.Blocks[0][0], 11)
	assert.GreaterOrEqual(t, source.Blocks[0][1], 11)
}

func TestADiffTheParserDoesNotRecogniseHasNoSources(t *testing.T) {
	assert.Empty(t, git.ReviewSources(git.ParseDiffText("not a diff at all")))
}
