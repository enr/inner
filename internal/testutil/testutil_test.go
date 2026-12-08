package testutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIndexSeq(t *testing.T) {
	args := []string{"--bind", "/a", "/b", "--bind", "/a", "/bc", "--bind", "/a", "/b"}
	cases := []struct {
		name        string
		needle      []string
		first, last int
	}{
		{"repeated sequence", []string{"--bind", "/a", "/b"}, 0, 6},
		{"no partial element match", []string{"--bind", "/a", "/bc"}, 3, 3},
		{"absent", []string{"--bind", "/b"}, -1, -1},
		{"longer than args", make([]string, 20), -1, -1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IndexSeq(args, tc.needle...); got != tc.first {
				t.Errorf("IndexSeq = %d, want %d", got, tc.first)
			}
			if got := LastIndexSeq(args, tc.needle...); got != tc.last {
				t.Errorf("LastIndexSeq = %d, want %d", got, tc.last)
			}
			if got := HasSeq(args, tc.needle...); got != (tc.first >= 0) {
				t.Errorf("HasSeq = %v, want %v", got, tc.first >= 0)
			}
		})
	}
}

func TestWriteFile_createsParentsWithMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a", "b", "f")

	WriteFile(t, path, []byte("x"), 0o600)

	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("stat = %v, %v; want a 0600 file", fi, err)
	}
	if got := string(ReadFile(t, path)); got != "x" {
		t.Errorf("content = %q, want %q", got, "x")
	}
}

func TestTempHome_setsHOME(t *testing.T) {
	home := TempHome(t)
	if os.Getenv("HOME") != home {
		t.Errorf("HOME = %q, want %q", os.Getenv("HOME"), home)
	}
}

func TestWriteProfile_writesUnderProfilesDir(t *testing.T) {
	dir := t.TempDir()

	path := WriteProfile(t, dir, "dev", `name = "dev"`)

	if want := filepath.Join(dir, "profiles", "dev.toml"); path != want {
		t.Errorf("path = %q, want %q", path, want)
	}
	if got := string(ReadFile(t, path)); got != `name = "dev"` {
		t.Errorf("content = %q", got)
	}
}
