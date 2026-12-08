package extradirs_test

import (
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/gastonlarap-a11y/code-flow/backend/shared/extradirs"
)

func TestPaths(t *testing.T) {
	dirs := []extradirs.Dir{{Path: "/docs"}, {Path: "/notes", Writable: true}}

	assert.Equal(t, []string{"/docs", "/notes"}, extradirs.Paths(dirs))
	assert.Equal(t, []string{"/notes"}, extradirs.Writable(dirs))
	assert.Empty(t, extradirs.Paths(nil))
	assert.NotNil(t, extradirs.Writable(nil), "never a nil slice")
}

func TestSecret(t *testing.T) {
	tests := []struct {
		path string
		want bool
	}{
		{".env", true},
		{"services/api/.env.production", true},
		{"services/api/.ENV", true},
		{".env.example", false},
		{"deploy/.env.template", false},
		{"certs/server.pem", true},
		{"certs/server.key", true},
		{"keys/id_rsa.pub", true},
		{".ssh-keys/config", true},
		{".aws/credentials", true},
		{"docs/environment.md", false},
		{"docs/keys.md", false},
		{"awsome/notes.md", false},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			assert.Equal(t, tt.want, extradirs.Secret(tt.path))
		})
	}
}

func TestClaudeDeny(t *testing.T) {
	if runtime.GOOS == "windows" {
		assert.Empty(t, extradirs.ClaudeDeny([]extradirs.Dir{{Path: `C:\docs`}}))
		return
	}

	tests := []struct {
		name    string
		dirs    []extradirs.Dir
		has     []string
		lacks   []string
		isEmpty bool
	}{
		{name: "no folder, no rule", isEmpty: true},
		{
			name: "a folder to read cannot be edited, and its credentials cannot be read",
			dirs: []extradirs.Dir{{Path: "/Users/me/docs"}},
			has:  []string{"Edit(//Users/me/docs/**)", "Read(//Users/me/docs/**/.env)", "Read(//Users/me/docs/**/.ssh*/**)"},
		},
		{
			name:  "a writable folder keeps only the credential rules",
			dirs:  []extradirs.Dir{{Path: "/Users/me/notes", Writable: true}},
			has:   []string{"Read(//Users/me/notes/**/*.pem)"},
			lacks: []string{"Edit(//Users/me/notes/**)"},
		},
		{
			name: "a trailing slash does not double",
			dirs: []extradirs.Dir{{Path: "/Users/me/docs/"}},
			has:  []string{"Edit(//Users/me/docs/**)"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			rules := extradirs.ClaudeDeny(test.dirs)
			if test.isEmpty {
				assert.Empty(t, rules)
				assert.NotNil(t, rules)
			}
			for _, rule := range test.has {
				assert.Contains(t, rules, rule)
			}
			for _, rule := range test.lacks {
				assert.NotContains(t, rules, rule)
			}
		})
	}
}

// agy names the folder and the rule holds for what is under it.
func TestAntigravityDeny(t *testing.T) {
	if runtime.GOOS == "windows" {
		assert.Empty(t, extradirs.AntigravityDeny([]extradirs.Dir{{Path: `C:\docs`}}))
		return
	}
	tests := []struct {
		name string
		dirs []extradirs.Dir
		want []string
	}{
		{"no folder, no rule", nil, []string{}},
		{"a folder to read cannot be written to", []extradirs.Dir{{Path: "/Users/me/docs/"}}, []string{"write_file(/Users/me/docs)"}},
		{"a writable folder has no rule", []extradirs.Dir{{Path: "/Users/me/notes", Writable: true}, {Path: "/Users/me/specs"}}, []string{"write_file(/Users/me/specs)"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			rules := extradirs.AntigravityDeny(test.dirs)
			assert.Equal(t, test.want, rules)
			assert.NotNil(t, rules)
		})
	}
}
