package isolator

import "testing"

// withTempHome points $HOME at a fresh empty directory for the duration of the
// test, so nothing depends on the home directory of the machine running it.
func withTempHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	withHome(t, home)
	return home
}
