package security

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// memoryBackend is a case-sensitive store like the macOS keychain, with one failure switch. items
// are filed under Service, legacy under LegacyService.
type memoryBackend struct {
	items, legacy map[string]string
	failSet       error
	failGetLegacy error
}

func (m *memoryBackend) under(service string) map[string]string {
	if service == LegacyService {
		if m.legacy == nil {
			m.legacy = map[string]string{}
		}
		return m.legacy
	}
	return m.items
}

func (m *memoryBackend) get(service, key string) (string, error) {
	if service == LegacyService && m.failGetLegacy != nil {
		return "", m.failGetLegacy
	}
	secret, ok := m.under(service)[key]
	if !ok {
		return "", ErrNoEntry
	}
	return secret, nil
}

func (m *memoryBackend) set(service, key, secret string) error {
	if m.failSet != nil {
		return m.failSet
	}
	m.under(service)[key] = secret
	return nil
}

func (m *memoryBackend) delete(service, key string) error {
	items := m.under(service)
	if _, ok := items[key]; !ok {
		return ErrNoEntry
	}
	delete(items, key)
	return nil
}

// SEC-001a: a credential saved before 4.0.0 renamed the service is moved across when first read.
func TestACredentialFromBeforeTheRenameMovesWhenFirstRead(t *testing.T) {
	refused := errors.New("the person said no")

	t.Run("read under the old name, filed under the new one, gone from the old", func(t *testing.T) {
		m := &memoryBackend{items: map[string]string{}, legacy: map[string]string{"github-token:github.com": "ghp_x"}}
		store := &Store{backend: m}
		got, err := store.Get("github-token:github.com")
		require.NoError(t, err)
		assert.Equal(t, "ghp_x", got)
		assert.Equal(t, map[string]string{"github-token:github.com": "ghp_x"}, m.items)
		assert.Empty(t, m.legacy)
	})

	t.Run("the new name wins over the old", func(t *testing.T) {
		m := &memoryBackend{items: map[string]string{"k": "new"}, legacy: map[string]string{"k": "old"}}
		got, err := (&Store{backend: m}).Get("k")
		require.NoError(t, err)
		assert.Equal(t, "new", got)
		assert.Equal(t, "old", m.legacy["k"], "not touched while the new one answers")
	})

	t.Run("under neither name: none, as before", func(t *testing.T) {
		present, err := (&Store{backend: &memoryBackend{items: map[string]string{}}}).Has("k")
		require.NoError(t, err)
		assert.False(t, present)
	})

	t.Run("a refused read of the old entry is said as it is, and nothing moves", func(t *testing.T) {
		m := &memoryBackend{items: map[string]string{}, legacy: map[string]string{"k": "s"}, failGetLegacy: refused}
		_, err := (&Store{backend: m}).Get("k")
		require.ErrorIs(t, err, refused)
		assert.Equal(t, "s", m.legacy["k"])
	})

	t.Run("a secret that cannot be filed anew is still answered, and kept under the old name", func(t *testing.T) {
		m := &memoryBackend{items: map[string]string{}, legacy: map[string]string{"k": "s"}, failSet: refused}
		got, err := (&Store{backend: m}).Get("k")
		require.NoError(t, err)
		assert.Equal(t, "s", got)
		assert.Equal(t, "s", m.legacy["k"])
	})

	t.Run("deleting removes it under both names", func(t *testing.T) {
		m := &memoryBackend{items: map[string]string{"k": "new"}, legacy: map[string]string{"k": "old", "other": "o"}}
		require.NoError(t, (&Store{backend: m}).Delete("k"))
		assert.Empty(t, m.items)
		assert.Equal(t, map[string]string{"other": "o"}, m.legacy)
	})
}

func TestMove(t *testing.T) {
	refused := errors.New("keychain locked")

	for _, tc := range []struct {
		name     string
		items    map[string]string
		from, to string
		failSet  error
		wantErr  error
		want     map[string]string
	}{
		{
			name: "re-keys the secret and removes the old name",
			from: "ado-pat:Achsdev", to: "ado-pat:achsdev",
			items: map[string]string{"ado-pat:Achsdev": "tok"},
			want:  map[string]string{"ado-pat:achsdev": "tok"},
		},
		{
			name: "onto itself is nothing to do",
			from: "ado-pat:a", to: "ado-pat:a",
			items: map[string]string{"ado-pat:a": "tok"},
			want:  map[string]string{"ado-pat:a": "tok"},
		},
		{
			name: "a missing source is a failure, not a silent success",
			from: "ado-pat:none", to: "ado-pat:b",
			items:   map[string]string{},
			wantErr: ErrNothingToMove,
			want:    map[string]string{},
		},
		{
			name: "an empty source counts as missing",
			from: "ado-pat:a", to: "ado-pat:b",
			items:   map[string]string{"ado-pat:a": ""},
			wantErr: ErrNothingToMove,
			want:    map[string]string{"ado-pat:a": ""},
		},
		{
			name: "a failed write keeps the old name",
			from: "ado-pat:a", to: "ado-pat:b",
			items:   map[string]string{"ado-pat:a": "tok"},
			failSet: refused,
			wantErr: refused,
			want:    map[string]string{"ado-pat:a": "tok"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := &memoryBackend{items: tc.items, failSet: tc.failSet}
			err := (&Store{backend: backend}).Move(tc.from, tc.to)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tc.want, backend.items)
		})
	}
}

// The command boundary must not turn "nothing to move" into success the way it does ErrNoEntry.
func TestNothingToMoveReachesTheRenderer(t *testing.T) {
	assert.ErrorIs(t, AsCommandError(ErrNothingToMove), ErrNothingToMove)
}
