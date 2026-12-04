package app

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeSettings struct {
	value *string
	err   error
}

func (f fakeSettings) GetSetting(_ context.Context, _ string) (*string, error) { return f.value, f.err }

func TestSavedADOOrgs(t *testing.T) {
	broken := errors.New("db closed")

	for _, tc := range []struct {
		name     string
		settings fakeSettings
		want     []string
		wantErr  bool
	}{
		{name: "nothing saved yet", settings: fakeSettings{}, want: nil},
		{name: "an empty setting", settings: fakeSettings{value: new("")}, want: nil},
		{
			name:     "the orgs as typed",
			settings: fakeSettings{value: new(`[{"org":"Achsdev"},{"org":"other"}]`)},
			want:     []string{"Achsdev", "other"},
		},
		{name: "a read failure is reported", settings: fakeSettings{err: broken}, wantErr: true},
		{name: "a corrupt setting is reported", settings: fakeSettings{value: new("{")}, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := savedADOOrgs(t.Context(), tc.settings)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestSameOrgOtherCase(t *testing.T) {
	saved := []string{"Achsdev", "contoso"}

	for _, tc := range []struct {
		name, org, want string
		found           bool
	}{
		{name: "a remote's lower-case org finds the typed one", org: "achsdev", want: "Achsdev", found: true},
		{name: "upper case finds lower case", org: "CONTOSO", want: "contoso", found: true},
		{name: "the exact spelling is not a second candidate", org: "Achsdev", found: false},
		{name: "a different org never matches", org: "achsdev2", found: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, found := sameOrgOtherCase(tc.org, saved)
			assert.Equal(t, tc.found, found)
			assert.Equal(t, tc.want, got)
		})
	}
}
