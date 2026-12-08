package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BurntSushi/toml"
)

// TestPrepare_lockHeldByReusedPID_isTreatedAsStale verifies that a lock file whose recorded PID belongs to a
// live-but-unrelated process is detected as stale. Liveness is decided by
// flock, not by kill(0) on the PID: kill(0) reports PID 1 (init) as alive and
// would cause a false conflict, while the flock is acquired → stale → removed.
func TestPrepare_lockHeldByReusedPID_isTreatedAsStale(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	dest := filepath.Join(dir, "ws", "myapp")

	// Write a fake lock file claiming PID=1 (init — always alive).
	// No flock is held on it, so the flock-based check must identify it as stale.
	fakeLock := filepath.Join(dir, ".inner-1.lock")
	ld := lockData{
		Profile: "fakepro",
		Command: "sleep 999",
		Pid:     1,
		Started: time.Now().UTC().Format(time.RFC3339),
		Dests:   []string{dest},
	}
	f, err := os.OpenFile(fakeLock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatalf("creating fake lock: %v", err)
	}
	if err := toml.NewEncoder(f).Encode(ld); err != nil {
		f.Close()
		t.Fatalf("writing fake lock: %v", err)
	}
	f.Close() // no flock held

	mgr, err := Prepare(dir, []string{dest}, RunInfo{Profile: "test", Command: "cmd"})
	if err != nil {
		t.Fatalf("Prepare failed (PID-reuse false positive): %v", err)
	}
	mgr.Release()
}

// TestPrepare_lockFile_isOwnerOnly verifies that the lock file is created with mode 0600
// so it cannot be read by other users on a shared host.
func TestPrepare_lockFile_isOwnerOnly(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	dest := filepath.Join(dir, "ws", "myapp")

	mgr, err := Prepare(dir, []string{dest}, RunInfo{Profile: "test", Command: "cmd"})
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	defer mgr.Release()

	info, err := os.Stat(mgr.lockPath)
	if err != nil {
		t.Fatalf("stat lock file: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0600 {
		t.Errorf("lock file permissions = %04o, want 0600", perm)
	}
}

// TestRelease_removesIntermediateDirsItCreated verifies that Release removes all
// directories created by MkdirAll, not just the leaf. When dest is
// "workspaces/a/b/c" and none of a/b/c exist, all three should be gone after Release.
func TestRelease_removesIntermediateDirsItCreated(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// dest is three levels deep; none of these dirs exist before Prepare.
	dest := filepath.Join(dir, "a", "b", "c")

	mgr, err := Prepare(dir, []string{dest}, RunInfo{Profile: "test", Command: "cmd"})
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	mgr.Release()

	// All intermediate dirs must be gone.
	for _, check := range []string{
		filepath.Join(dir, "a", "b", "c"),
		filepath.Join(dir, "a", "b"),
		filepath.Join(dir, "a"),
	} {
		if _, err := os.Stat(check); !os.IsNotExist(err) {
			t.Errorf("directory %q still exists after Release, want removed", check)
		}
	}
}

// TestPrepare_failure_rollsBackIntermediateDirs verifies that when Prepare fails
// mid-way (second dest uncreateable), the rollback removes intermediate dirs
// created for the first dest.
func TestPrepare_failure_rollsBackIntermediateDirs(t *testing.T) {
	t.Parallel()
	if os.Getuid() == 0 {
		t.Skip("skipping: running as root bypasses permission checks")
	}
	dir := t.TempDir()
	// First dest needs intermediate dirs.
	dest1 := filepath.Join(dir, "x", "y", "z")
	// Second dest: create a read-only directory so MkdirAll fails with EACCES.
	readonlyDir := filepath.Join(dir, "readonly")
	if err := os.MkdirAll(readonlyDir, 0o555); err != nil {
		t.Fatalf("creating readonly dir: %v", err)
	}
	t.Cleanup(func() { os.Chmod(readonlyDir, 0o755) })  //nolint:errcheck
	dest2 := filepath.Join(readonlyDir, "sub", "child") // cannot create sub inside readonly dir

	_, err := Prepare(dir, []string{dest1, dest2}, RunInfo{Profile: "test", Command: "cmd"})
	if err == nil {
		t.Fatal("Prepare should have failed due to uncreateable dest2")
	}

	// Rollback must have cleaned up dest1's intermediate dirs.
	for _, check := range []string{
		filepath.Join(dir, "x", "y", "z"),
		filepath.Join(dir, "x", "y"),
		filepath.Join(dir, "x"),
	} {
		if _, err := os.Stat(check); !os.IsNotExist(err) {
			t.Errorf("directory %q still exists after rollback, want removed", check)
		}
	}
}

// TestPrepare_rollsBackDirsCreatedBeforeMidChainFailure: a single dest's own
// os.MkdirAll call can create some of its parent
// directories on disk and then fail on a deeper one. The over-long final path
// component (> NAME_MAX, portable across ext4/tmpfs/xfs/btrfs) makes the
// deepest Mkdir fail with ENAMETOOLONG only after the two shallower
// directories above it were already created — without going through a
// separate, already-failing dest the way TestPrepare_failure_rollsBackIntermediateDirs
// does.
func TestPrepare_rollsBackDirsCreatedBeforeMidChainFailure(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	longName := strings.Repeat("a", 300) // NAME_MAX is 255 on every common Linux fs
	dest := filepath.Join(dir, "level1", "level2", longName)

	_, err := Prepare(dir, []string{dest}, RunInfo{Profile: "test", Command: "cmd"})
	if err == nil {
		t.Fatal("Prepare should have failed: final path component exceeds NAME_MAX")
	}

	for _, check := range []string{
		filepath.Join(dir, "level1", "level2"),
		filepath.Join(dir, "level1"),
	} {
		if _, err := os.Stat(check); !os.IsNotExist(err) {
			t.Errorf("directory %q still exists after the mid-chain failure, want it rolled back", check)
		}
	}
}

// TestPrepare_sameDestTwice_conflicts verifies that a second concurrent Prepare for the
// same dest is rejected while the first Manager is still live: the held flock
// is what marks the lock as live.
func TestPrepare_sameDestTwice_conflicts(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	dest := filepath.Join(dir, "ws", "myapp")

	mgr, err := Prepare(dir, []string{dest}, RunInfo{Profile: "p1", Command: "c1"})
	if err != nil {
		t.Fatalf("first Prepare: %v", err)
	}
	defer mgr.Release()

	_, err = Prepare(dir, []string{dest}, RunInfo{Profile: "p2", Command: "c2"})
	if err == nil {
		t.Fatal("second Prepare with overlapping dest should fail while first Manager is live")
	}
}
