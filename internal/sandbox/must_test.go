package sandbox

import (
	"os"
	"path/filepath"
	"testing"
)

// mustWriteFile creates path (and its parent directories) with data and perm,
// failing the test on any error so a broken Arrange step cannot go unnoticed.
func mustWriteFile(t *testing.T, path string, data []byte, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, data, perm); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
