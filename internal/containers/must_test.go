package containers

import (
	"os"
	"testing"
)

// mustReadFile returns the content of path, failing the test if it cannot be
// read: an unreadable file must never pass for an empty one.
func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	return data
}
