package isolator

import (
	"testing"

	"github.com/enr/inner/internal/testutil"
)

// withTempHome points $HOME, and the isolator's home seam, at a fresh empty
// directory for the duration of the test.
func withTempHome(t *testing.T) string {
	t.Helper()
	home := testutil.TempHome(t)
	withHome(t, home)
	return home
}
