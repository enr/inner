// Package testutil holds helpers shared by the tests of several packages.
// It is imported only from _test.go files, so it never reaches the binary.
package testutil

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TempHome points $HOME at a fresh empty directory for the duration of the
// test and returns it, so nothing depends on the home directory of the
// machine running the test.
func TempHome(t testing.TB) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	return home
}

// ReadFile returns the content of path, failing the test if it cannot be
// read: an unreadable file must never pass for an empty one.
func ReadFile(t testing.TB, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	return data
}

// WriteFile creates path, and its parent directories, with data and perm,
// failing the test on any error so a broken Arrange step cannot go unnoticed.
func WriteFile(t testing.TB, path string, data []byte, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, data, perm); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// WriteText is WriteFile for text content with mode 0644.
func WriteText(t testing.TB, path, content string) {
	t.Helper()
	WriteFile(t, path, []byte(content), 0o644)
}

// IndexSeq returns the index of the first occurrence of the contiguous
// subsequence needle in args, or -1. Unlike a substring search on joined
// arguments, "--bind /a /b" never matches "--bind /a /bc".
func IndexSeq(args []string, needle ...string) int {
	for i := 0; i <= len(args)-len(needle); i++ {
		if slices.Equal(args[i:i+len(needle)], needle) {
			return i
		}
	}
	return -1
}

// LastIndexSeq returns the index of the last occurrence of needle in args,
// or -1.
func LastIndexSeq(args []string, needle ...string) int {
	for i := len(args) - len(needle); i >= 0; i-- {
		if slices.Equal(args[i:i+len(needle)], needle) {
			return i
		}
	}
	return -1
}

// HasSeq reports whether needle occurs in args as a contiguous subsequence.
func HasSeq(args []string, needle ...string) bool {
	return IndexSeq(args, needle...) >= 0
}

// WriteProfile writes a profile named name, with the TOML body content, into
// the profiles directory of the config dir configDir
// (configDir/profiles/name.toml) and returns its path.
func WriteProfile(t testing.TB, configDir, name, content string) string {
	t.Helper()
	path := filepath.Join(configDir, "profiles", name+".toml")
	WriteText(t, path, content)
	return path
}
