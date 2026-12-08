package containers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/enr/inner/internal/testutil"
)

func TestWriteOverride_cgroupfs(t *testing.T) {
	t.Parallel()
	path, err := WriteOverride(CgroupManagerCgroupfs)
	if err != nil {
		t.Fatalf("WriteOverride: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(filepath.Dir(path)) })

	if filepath.Base(path) != "containers.conf" {
		t.Errorf("expected file named containers.conf, got %q", path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading generated file: %v", err)
	}
	content := string(b)
	if !strings.Contains(content, "[engine]") || !strings.Contains(content, `cgroup_manager = "cgroupfs"`) {
		t.Errorf("unexpected content:\n%s", content)
	}
}

func TestWriteOverride_systemd(t *testing.T) {
	t.Parallel()
	path, err := WriteOverride(CgroupManagerSystemd)
	if err != nil {
		t.Fatalf("WriteOverride: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(filepath.Dir(path)) })

	b := testutil.ReadFile(t, path)
	if !strings.Contains(string(b), `cgroup_manager = "systemd"`) {
		t.Errorf("unexpected content:\n%s", b)
	}
}

func TestWriteOverride_unknownManager(t *testing.T) {
	t.Parallel()
	if _, err := WriteOverride("kubelet"); err == nil || !strings.Contains(err.Error(), `unknown cgroup manager "kubelet"`) {
		t.Errorf("err = %v, want an unknown-cgroup-manager error naming it", err)
	}
}

// The generated file must be readable by the sandboxed process (it is bound
// read-only, but a 0600 file created by another uid mapping would still fail).
func TestWriteOverride_worldReadable(t *testing.T) {
	t.Parallel()
	path, err := WriteOverride(CgroupManagerCgroupfs)
	if err != nil {
		t.Fatalf("WriteOverride: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(filepath.Dir(path)) })

	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if fi.Mode().Perm()&0o044 == 0 {
		t.Errorf("expected group/other-readable file, got mode %v", fi.Mode().Perm())
	}
}
