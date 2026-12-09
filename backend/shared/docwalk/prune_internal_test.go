package docwalk

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The renderer refuses to put a document in a folder this walk never reads (DIAG-021): written
// there, it would be listed by nothing. It decides that from a copy of prunedDirectories, and a
// copy drifts in silence — a name added here alone would bring the lost document back, and one
// added there alone would refuse a folder the picker reads perfectly well.
func TestTheRenderersUnlistedFoldersAreTheOnesTheWalkPrunes(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "..", "frontend", "src", "lib", "documentPath.ts"))
	require.NoError(t, err)

	list := regexp.MustCompile(`(?s)export const UNLISTED_FOLDERS: readonly string\[\] = \[(.*?)\];`).FindSubmatch(source)
	require.NotNil(t, list, "documentPath.ts no longer declares UNLISTED_FOLDERS the way this test reads it")

	renderer := make([]string, 0, len(prunedDirectories))
	for _, name := range regexp.MustCompile(`"([^"]+)"`).FindAllSubmatch(list[1], -1) {
		renderer = append(renderer, string(name[1]))
	}
	walk := make([]string, 0, len(prunedDirectories))
	for name := range prunedDirectories {
		walk = append(walk, name)
	}
	slices.Sort(renderer)
	slices.Sort(walk)

	assert.Equal(t, walk, renderer, "UNLISTED_FOLDERS in frontend/src/lib/documentPath.ts and prunedDirectories have to name the same folders")
}
