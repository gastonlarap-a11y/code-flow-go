package security

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// memoryBackend is a case-sensitive store like the macOS keychain, with one failure switch.
type memoryBackend struct {
	items   map[string]string
	failSet error
}

func (m *memoryBackend) get(_, key string) (string, error) {
	secret, ok := m.items[key]
	if !ok {
		return "", ErrNoEntry
	}
	return secret, nil
}

func (m *memoryBackend) set(_, key, secret string) error {
	if m.failSet != nil {
		return m.failSet
	}
	m.items[key] = secret
	return nil
}

func (m *memoryBackend) delete(_, key string) error {
	if _, ok := m.items[key]; !ok {
		return ErrNoEntry
	}
	delete(m.items, key)
	return nil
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
