package main

import (
	"os"
	"path/filepath"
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
