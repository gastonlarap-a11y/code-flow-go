package ai

import "testing"

// IsolateSearch makes binary discovery see only the test's PATH: no install directory under the
// real home, %APPDATA% or %LOCALAPPDATA%, and none of the system ones — where the machine running
// the tests may well have the very CLI a test is asking about.
func IsolateSearch(t *testing.T) {
	t.Helper()
	empty := t.TempDir()
	t.Setenv("HOME", empty)
	t.Setenv("USERPROFILE", empty)
	t.Setenv("APPDATA", empty)
	t.Setenv("LOCALAPPDATA", empty)
	saved := systemInstallDirs
	systemInstallDirs = nil
	t.Cleanup(func() { systemInstallDirs = saved })
}
