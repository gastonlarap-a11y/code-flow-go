package ai_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/ai"
)

// CLI-007: every install of a binary on the search path, the one that is run first.
func TestEveryPlaceABinaryIsFound(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a file is executable by its extension on Windows; the search itself is the same")
	}
	first, second, without := t.TempDir(), t.TempDir(), t.TempDir()
	const binary = "codeflow-test-only-cli"
	for _, dir := range []string{first, second} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, binary), []byte("#!/bin/sh\n"), 0o755)) //nolint:gosec // an executable is the point
	}
	// Not executable: not an install.
	require.NoError(t, os.WriteFile(filepath.Join(without, binary), []byte("notes"), 0o600))
	t.Setenv("PATH", strings.Join([]string{second, without, first, second}, string(os.PathListSeparator)))

	found := ai.FindAllOnPath(binary)

	assert.Equal(t, []string{filepath.Join(second, binary), filepath.Join(first, binary)}, found,
		"in search order, a folder listed twice counted once")
	path, ok := ai.FindOnPath(binary)
	require.True(t, ok)
	assert.Equal(t, found[0], path, "the first is the one that is run")

	assert.Equal(t, []string{}, ai.FindAllOnPath("codeflow-test-no-such-cli"), "an empty list, never nil")
	assert.Equal(t, []string{}, ai.FindAllOnPath(filepath.Join(first, binary)), "a path is not searched for")
	assert.Equal(t, []string{}, ai.FindAllOnPath(""))
}
