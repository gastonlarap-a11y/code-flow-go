package security

import (
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// SEC-001a against the real credential store: an entry filed under the old service name is read,
// moved under the new one and gone from the old. Opt-in, and only ever with a key of its own.
//
//	CORAFLOW_TEST_KEYCHAIN=1 go test ./backend/security/
func TestRealStoreMovesACredentialFromBeforeTheRename(t *testing.T) {
	if os.Getenv("CORAFLOW_TEST_KEYCHAIN") != "1" {
		t.Skip("set CORAFLOW_TEST_KEYCHAIN=1 to exercise the real OS credential store")
	}
	backend := osBackend()
	store := &Store{backend: backend}
	key := "coraflow-test:" + strings.ReplaceAll(uuid.NewString(), "-", "")
	t.Cleanup(func() { _ = store.Delete(key) })

	require.NoError(t, backend.set(LegacyService, key, "from-before"))
	got, err := store.Get(key)
	require.NoError(t, err)
	assert.Equal(t, "from-before", got)

	moved, err := backend.get(Service, key)
	require.NoError(t, err)
	assert.Equal(t, "from-before", moved)
	_, err = backend.get(LegacyService, key)
	assert.ErrorIs(t, err, ErrNoEntry)
}
