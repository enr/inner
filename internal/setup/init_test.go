package setup

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/enr/inner/internal/testutil"
)

func TestInit_createsDirectories(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := Init(dir); err != nil {
		t.Fatalf("Init: %v", err)
	}
	for _, subdir := range []string{"profiles", "logs", "directives"} {
		if _, err := os.Stat(filepath.Join(dir, subdir)); err != nil {
			t.Errorf("expected %s/ to be created: %v", subdir, err)
		}
	}
}

func TestInit_installsDefaultProfiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := Init(dir); err != nil {
		t.Fatalf("Init: %v", err)
	}
	for _, name := range []string{"claude-interactive", "claude-one-shot", "shell", "shell-oneshot", "gemini-interactive", "gemini-one-shot", "cursor-interactive"} {
		p := filepath.Join(dir, "profiles", name+".toml")
		if _, err := os.Stat(p); err != nil {
			t.Errorf("expected profile %s.toml to be installed: %v", name, err)
		}
	}
}

func TestInit_doesNotOverwriteExisting(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "profiles"), 0o755); err != nil {
		t.Fatal(err)
	}
	custom := `name = "my-custom"`
	dest := filepath.Join(dir, "profiles", "default.toml")
	if err := os.WriteFile(dest, []byte(custom), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := Init(dir); err != nil {
		t.Fatalf("Init: %v", err)
	}

	data := testutil.ReadFile(t, dest)
	if string(data) != custom {
		t.Errorf("Init overwrote existing profile; got: %q", string(data))
	}
}

func TestInit_idempotent(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := Init(dir); err != nil {
		t.Fatalf("first Init: %v", err)
	}
	if err := Init(dir); err != nil {
		t.Fatalf("second Init: %v", err)
	}
}

func TestDefaultProfilesFS_containsTomlFiles(t *testing.T) {
	t.Parallel()
	fsys := DefaultProfilesFS()
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("expected at least one embedded profile")
	}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".toml") {
			t.Errorf("unexpected non-toml file in embedded profiles: %s", e.Name())
		}
	}
}

func TestResetProfiles_overwritesDefaults(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := Init(dir); err != nil {
		t.Fatalf("Init: %v", err)
	}

	// Corrupt a built-in profile.
	shellPath := filepath.Join(dir, "profiles", "shell.toml")
	if err := os.WriteFile(shellPath, []byte("# corrupted"), 0o644); err != nil {
		t.Fatal(err)
	}

	names, err := ResetProfiles(dir)
	if err != nil {
		t.Fatalf("ResetProfiles: %v", err)
	}

	// shell must be in the reset list.
	found := false
	for _, n := range names {
		if n == "shell" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected 'shell' in reset list, got: %v", names)
	}

	// File must be restored to embedded content.
	data := testutil.ReadFile(t, shellPath)
	if string(data) == "# corrupted" {
		t.Error("ResetProfiles did not overwrite the corrupted profile")
	}
}

func TestResetProfiles_leavesUserFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := Init(dir); err != nil {
		t.Fatalf("Init: %v", err)
	}

	// Add a user-created profile.
	userPath := filepath.Join(dir, "profiles", "my-custom.toml")
	const userContent = `name = "my-custom"`
	if err := os.WriteFile(userPath, []byte(userContent), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := ResetProfiles(dir); err != nil {
		t.Fatalf("ResetProfiles: %v", err)
	}

	data, err := os.ReadFile(userPath)
	if err != nil {
		t.Fatalf("user profile deleted: %v", err)
	}
	if string(data) != userContent {
		t.Errorf("ResetProfiles modified user profile: got %q", string(data))
	}
}

func TestDefaultProfiles_nonEmpty(t *testing.T) {
	t.Parallel()
	fsys := DefaultProfilesFS()
	entries, _ := fs.ReadDir(fsys, ".")
	for _, e := range entries {
		data, err := fs.ReadFile(fsys, e.Name())
		if err != nil {
			t.Errorf("reading embedded profile %s: %v", e.Name(), err)
		}
		if len(strings.TrimSpace(string(data))) == 0 {
			t.Errorf("embedded profile %s is empty", e.Name())
		}
	}
}

func TestInitLocal_freshWorkDir_createsProfilesDirAndProjectConfig(t *testing.T) {
	t.Parallel()
	workDir := t.TempDir()

	r, err := InitLocal(workDir)

	if err != nil {
		t.Fatalf("InitLocal: %v", err)
	}
	profilesDir := filepath.Join(workDir, ".config", "inner", "profiles")
	if fi, err := os.Stat(profilesDir); err != nil || !fi.IsDir() {
		t.Fatalf("profiles dir %s not created: %v", profilesDir, err)
	}
	if len(r.DirsCreated) != 1 || r.DirsCreated[0] != profilesDir {
		t.Errorf("DirsCreated = %v, want [%s]", r.DirsCreated, profilesDir)
	}
	if !r.ConfigCreated {
		t.Error("ConfigCreated = false, want true on a fresh work dir")
	}
	data, err := os.ReadFile(filepath.Join(workDir, ".config", "inner.toml"))
	if err != nil {
		t.Fatalf("project config not written: %v", err)
	}
	if !strings.HasPrefix(string(data), "# inner project configuration") {
		t.Errorf("project config does not start with the template header:\n%s", data)
	}
}

func TestInitLocal_secondRun_isIdempotentAndKeepsUserConfig(t *testing.T) {
	t.Parallel()
	workDir := t.TempDir()
	if _, err := InitLocal(workDir); err != nil {
		t.Fatalf("first InitLocal: %v", err)
	}
	cfgPath := filepath.Join(workDir, ".config", "inner.toml")
	const userContent = "default_profile = \"mine\"\n"
	if err := os.WriteFile(cfgPath, []byte(userContent), 0o644); err != nil {
		t.Fatal(err)
	}

	r, err := InitLocal(workDir)

	if err != nil {
		t.Fatalf("second InitLocal: %v", err)
	}
	if r.ConfigCreated || len(r.DirsCreated) != 0 {
		t.Errorf("second run result = %+v, want nothing created", r)
	}
	if got, _ := os.ReadFile(cfgPath); string(got) != userContent {
		t.Errorf("project config overwritten: got %q, want %q", got, userContent)
	}
}

func TestInitLocal_configPathIsAFile_returnsError(t *testing.T) {
	t.Parallel()
	workDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workDir, ".config"), 0o755); err != nil {
		t.Fatal(err)
	}
	// .config/inner exists as a file: the profiles dir cannot be created under it.
	if err := os.WriteFile(filepath.Join(workDir, ".config", "inner"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := InitLocal(workDir)

	if err == nil || !strings.Contains(err.Error(), ".config/inner/profiles") {
		t.Errorf("err = %v, want an error about .config/inner/profiles", err)
	}
}
