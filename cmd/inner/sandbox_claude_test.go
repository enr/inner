package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/enr/inner/internal/config"
)

// TestMain redirects applyClaude warnings (e.g. "claude not found in PATH") to
// io.Discard so expected warnings do not pollute test output, and zeroes the
// autoConfirm delay so tests that exercise that path don't sleep for 1 second.
func TestMain(m *testing.M) {
	claudeWarningWriter = io.Discard
	claudeAutoConfirmDelay = 0
	// A developer machine may have xdg-dbus-proxy installed: keep the tests
	// that exercise the unfiltered passthrough independent of it. The proxy
	// path has its own tests, which install a fake proxy explicitly.
	dbusProxyLookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	// Likewise the kernel's Landlock support: without this, every test that
	// prepares a network_mode = "full" sandbox would see a different
	// entrypoint on a 6.12+ kernel than on the CI runner. cmd_scope_test.go
	// sets it explicitly.
	landlockABI = func() int { return 0 }
	if os.Getenv(fakeDBusProxyEnv) != "" {
		os.Exit(fakeDBusProxyMain())
	}
	os.Exit(m.Run())
}

// testbinDir returns the absolute path to cmd/inner/testbin, which contains
// shim scripts for testing subprocess-dependent functions.
func testbinDir(t *testing.T) string {
	t.Helper()
	// The test binary runs from the package directory, so testbin/ is a sibling.
	abs, err := filepath.Abs("testbin")
	if err != nil {
		t.Fatalf("testbinDir: %v", err)
	}
	return abs
}

// withTestbin prepends testbin/ to PATH for the duration of the test so that
// exec.LookPath("claude") resolves to the shim script.
func withTestbin(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", testbinDir(t)+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// makeClaudeHome builds a fake ~/.claude directory in dir with the given files.
func makeClaudeHome(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
}

// ── prepareClaude ─────────────────────────────────────────────────────────────

func TestPrepareClaude_copiesCredentials(t *testing.T) {
	src := t.TempDir()
	makeClaudeHome(t, src, map[string]string{
		".credentials.json": `{"token":"abc"}`,
	})

	dst, cleanup, err := prepareClaude(src)
	if err != nil {
		t.Fatalf("prepareClaude: %v", err)
	}
	defer cleanup()

	data, err := os.ReadFile(filepath.Join(dst, ".credentials.json"))
	if err != nil {
		t.Fatalf("reading credentials in sandbox: %v", err)
	}
	if string(data) != `{"token":"abc"}` {
		t.Errorf("credentials content mismatch: %s", data)
	}
}

func TestPrepareClaude_expiredToken_camelCase_ms(t *testing.T) {
	src := t.TempDir()
	expiredAt := (time.Now().Unix() - 3600) * 1000 // one hour ago, in ms (Claude Code format)
	makeClaudeHome(t, src, map[string]string{
		".credentials.json": fmt.Sprintf(`{"expiresAt":%d}`, expiredAt),
	})

	_, cleanup, err := prepareClaude(src)
	if err == nil {
		cleanup()
		t.Fatal("expected error for expired token, got nil")
	}
	if !strings.Contains(err.Error(), "expired") {
		t.Errorf("error should mention 'expired', got: %v", err)
	}
}

func TestPrepareClaude_freshToken_camelCase_ms(t *testing.T) {
	src := t.TempDir()
	freshAt := (time.Now().Unix() + 3600) * 1000 // one hour from now, in ms
	makeClaudeHome(t, src, map[string]string{
		".credentials.json": fmt.Sprintf(`{"expiresAt":%d}`, freshAt),
	})

	_, cleanup, err := prepareClaude(src)
	if err != nil {
		t.Fatalf("expected no error for fresh token, got: %v", err)
	}
	cleanup()
}

func TestPrepareClaude_expiredToken_snakeCase_seconds(t *testing.T) {
	src := t.TempDir()
	expiredAt := time.Now().Unix() - 3600 // one hour ago, in seconds
	makeClaudeHome(t, src, map[string]string{
		".credentials.json": fmt.Sprintf(`{"expires_at":%d}`, expiredAt),
	})

	_, cleanup, err := prepareClaude(src)
	if err == nil {
		cleanup()
		t.Fatal("expected error for expired token, got nil")
	}
	if !strings.Contains(err.Error(), "expired") {
		t.Errorf("error should mention 'expired', got: %v", err)
	}
}

func TestPrepareClaude_nestedExpiresAt_expired(t *testing.T) {
	src := t.TempDir()
	expiredAt := time.Now().Unix() - 3600
	makeClaudeHome(t, src, map[string]string{
		".credentials.json": fmt.Sprintf(`{"oauth_token":{"expires_at":%d}}`, expiredAt),
	})

	_, cleanup, err := prepareClaude(src)
	if err == nil {
		cleanup()
		t.Fatal("expected error for expired nested token, got nil")
	}
	if !strings.Contains(err.Error(), "expired") {
		t.Errorf("error should mention 'expired', got: %v", err)
	}
}

func TestPrepareClaude_noExpiryField_succeeds(t *testing.T) {
	src := t.TempDir()
	makeClaudeHome(t, src, map[string]string{
		".credentials.json": `{"access_token":"abc"}`, // no expiry field
	})

	_, cleanup, err := prepareClaude(src)
	if err != nil {
		t.Fatalf("expected no error when expiry field is absent, got: %v", err)
	}
	cleanup()
}

func TestPrepareClaude_missingCredentials_returnsError(t *testing.T) {
	src := t.TempDir() // no .credentials.json
	_, cleanup, err := prepareClaude(src)
	if err == nil {
		cleanup()
		t.Fatal("expected error for missing .credentials.json")
	}
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), ".credentials.json") {
		t.Errorf("err = %v, want a not-exist error about .credentials.json", err)
	}
}

func TestPrepareClaude_copiesSettings(t *testing.T) {
	src := t.TempDir()
	makeClaudeHome(t, src, map[string]string{
		".credentials.json": `{}`,
		"settings.json":     `{"effortLevel":"high"}`,
	})

	dst, cleanup, err := prepareClaude(src)
	if err != nil {
		t.Fatalf("prepareClaude: %v", err)
	}
	defer cleanup()

	if _, err := os.Stat(filepath.Join(dst, "settings.json")); err != nil {
		t.Error("settings.json not copied to sandbox")
	}
}

func TestPrepareClaude_missingSettings_noError(t *testing.T) {
	src := t.TempDir()
	makeClaudeHome(t, src, map[string]string{
		".credentials.json": `{}`,
	})

	_, cleanup, err := prepareClaude(src)
	if err != nil {
		t.Fatalf("expected no error when settings.json missing, got: %v", err)
	}
	cleanup()
}

func TestPrepareClaude_copiesSkills(t *testing.T) {
	src := t.TempDir()
	makeClaudeHome(t, src, map[string]string{
		".credentials.json": `{}`,
		"skills/foo.md":     "# skill foo",
	})

	dst, cleanup, err := prepareClaude(src)
	if err != nil {
		t.Fatalf("prepareClaude: %v", err)
	}
	defer cleanup()

	if _, err := os.Stat(filepath.Join(dst, "skills", "foo.md")); err != nil {
		t.Error("skills not copied to sandbox")
	}
}

func TestPrepareClaude_createsFreshDirs(t *testing.T) {
	src := t.TempDir()
	makeClaudeHome(t, src, map[string]string{
		".credentials.json": `{}`,
	})

	dst, cleanup, err := prepareClaude(src)
	if err != nil {
		t.Fatalf("prepareClaude: %v", err)
	}
	defer cleanup()

	for _, d := range []string{"sessions", "cache", "projects", "history", "todos"} {
		info, err := os.Stat(filepath.Join(dst, d))
		if err != nil {
			continue // not all dirs are required; skip missing ones
		}
		if !info.IsDir() {
			t.Errorf("%s should be a directory", d)
		}
	}
	// Verify sessions is empty (no cross-contamination).
	entries, _ := os.ReadDir(filepath.Join(dst, "sessions"))
	if len(entries) != 0 {
		t.Errorf("sessions dir should be empty, got %d entries", len(entries))
	}
}

func TestPrepareClaude_stripsSettingsMcpServers(t *testing.T) {
	src := t.TempDir()
	makeClaudeHome(t, src, map[string]string{
		".credentials.json": `{}`,
		"settings.json":     `{"effortLevel":"high","mcpServers":{"my-server":{}},"enabledPlugins":["p"]}`,
	})

	dst, cleanup, err := prepareClaude(src)
	if err != nil {
		t.Fatalf("prepareClaude: %v", err)
	}
	defer cleanup()

	data, err := os.ReadFile(filepath.Join(dst, "settings.json"))
	if err != nil {
		t.Fatalf("reading sandboxed settings.json: %v", err)
	}
	if strings.Contains(string(data), "mcpServers") {
		t.Error("mcpServers should be stripped from sandboxed settings.json")
	}
	if strings.Contains(string(data), "enabledPlugins") {
		t.Error("enabledPlugins should be stripped from sandboxed settings.json")
	}
	if !strings.Contains(string(data), "effortLevel") {
		t.Error("effortLevel should be preserved in sandboxed settings.json")
	}
}

func TestPrepareClaude_doesNotExposeHistoryFromSrc(t *testing.T) {
	src := t.TempDir()
	makeClaudeHome(t, src, map[string]string{
		".credentials.json": `{}`,
		"history.jsonl":     `{"event":"secret"}`,
	})

	dst, cleanup, err := prepareClaude(src)
	if err != nil {
		t.Fatalf("prepareClaude: %v", err)
	}
	defer cleanup()

	// history.jsonl must NOT be copied into the sandbox.
	if _, err := os.Stat(filepath.Join(dst, "history.jsonl")); err == nil {
		t.Error("history.jsonl should not be present in sandbox")
	}
}

// ── sandboxPS1 ────────────────────────────────────────────────────────────────

func TestSandboxPS1_containsInner(t *testing.T) {
	ps1 := sandboxPS1("myprofile")
	if ps1 == "" {
		t.Fatal("sandboxPS1 returned empty string")
	}
	if !strings.Contains(ps1, "inner") {
		t.Errorf("PS1 should mention 'inner', got: %q", ps1)
	}
}

func TestSandboxPS1_containsUserAndProfile(t *testing.T) {
	ps1 := sandboxPS1("myprofile")
	if !strings.Contains(ps1, `\u`) || !strings.Contains(ps1, "myprofile") {
		t.Errorf("PS1 should contain \\u and profile name, got: %q", ps1)
	}
}

// ── prepareInteractiveShell ───────────────────────────────────────────────────

func TestPrepareInteractiveShell_injectsBashInitFile(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	rc := &config.RunConfig{
		Entrypoint: config.Entrypoint{Cmd: "/bin/bash", Interactive: true, History: []string{"mvn test"}},
	}
	cleanup, err := prepareInteractiveShell(rc, "(inner) $ ")
	if err != nil {
		t.Fatalf("prepareInteractiveShell: %v", err)
	}
	defer cleanup()
	// bash is pointed at the fixed in-sandbox path, which the isolator binds
	// to the host file recorded on rc.
	if !slices.Equal(rc.Entrypoint.Args, []string{"--init-file", config.SandboxShellInitPath}) {
		t.Errorf("expected --init-file %s, got: %v", config.SandboxShellInitPath, rc.Entrypoint.Args)
	}
	// Init file must exist, set PS1, and NOT source ~/.bashrc
	// (sourcing it would leak personal data that clearenv is meant to block).
	content, err := os.ReadFile(rc.ShellInitPath)
	if err != nil {
		t.Fatalf("reading init file: %v", err)
	}
	if strings.Contains(string(content), ".bashrc") {
		t.Error("init file must not source .bashrc (would leak env vars past clearenv)")
	}
	if !strings.Contains(string(content), "PS1=") {
		t.Error("init file should set PS1")
	}
	if !strings.Contains(string(content), `history -s 'mvn test'`) {
		t.Errorf("init file should pre-seed history, got:\n%s", content)
	}
}

// Regression: the init file used to be written to ~/.config/inner/shell-init.sh,
// so every run of any profile rewrote that shared host file, and two sessions
// started together could swap prompts and history. Each run must now get its
// own file, removed by the cleanup.
func TestPrepareInteractiveShell_perRunFileRemovedByCleanup(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	newRC := func() *config.RunConfig {
		return &config.RunConfig{Entrypoint: config.Entrypoint{Cmd: "bash", Interactive: true}}
	}
	rcA, rcB := newRC(), newRC()
	cleanupA, err := prepareInteractiveShell(rcA, "A $ ")
	if err != nil {
		t.Fatalf("prepareInteractiveShell A: %v", err)
	}
	cleanupB, err := prepareInteractiveShell(rcB, "B $ ")
	if err != nil {
		t.Fatalf("prepareInteractiveShell B: %v", err)
	}
	defer cleanupB()
	if rcA.ShellInitPath == rcB.ShellInitPath {
		t.Fatalf("two runs share the init file %q", rcA.ShellInitPath)
	}
	if a, _ := os.ReadFile(rcA.ShellInitPath); !strings.Contains(string(a), `PS1='A $ '`) {
		t.Errorf("run A's init file was overwritten: %q", a)
	}
	cleanupA()
	if _, err := os.Stat(rcA.ShellInitPath); !os.IsNotExist(err) {
		t.Errorf("cleanup must remove the init file, stat err = %v", err)
	}
	if _, err := os.Stat(rcB.ShellInitPath); err != nil {
		t.Errorf("cleanup of run A must not touch run B's file: %v", err)
	}
}

// A profile whose entrypoint is not claude gets the wrapper as a shim on PATH
// instead of a flag on the entrypoint, so a claude launched by hand — from any
// shell, or from a script — still gets its messaging socket path.
func TestPrepareClaudeMessaging_registersShimForShellEntrypoint(t *testing.T) {
	// testbin/claude, not the host's: skipping when claude is absent meant this
	// test never ran on CI, where nothing installs it.
	withTestbin(t)
	rc := &config.RunConfig{
		Entrypoint: config.Entrypoint{Cmd: "/bin/bash", Interactive: true},
	}
	prepareClaudeMessaging(rc)

	if len(rc.Entrypoint.Args) != 0 {
		t.Errorf("the flag must not be handed to the shell, got args %v", rc.Entrypoint.Args)
	}
	script, ok := rc.Shims["claude"]
	if !ok {
		t.Fatalf("expected a claude shim, got shims %v", rc.Shims)
	}
	if !strings.Contains(script, claudeMessagingSocketPath) {
		t.Errorf("shim does not pass the socket path:\n%s", script)
	}
	// The shim shadows "claude" on PATH: exec'ing it by name would recurse.
	if !strings.Contains(script, "exec '/") {
		t.Errorf("shim must exec a quoted absolute path:\n%s", script)
	}
}

// A claude entrypoint takes the flag directly: no shim is registered, so the
// shim directory is not created for it.
func TestPrepareClaudeMessaging_claudeEntrypointGetsNoShim(t *testing.T) {
	withTestbin(t)
	rc := &config.RunConfig{
		Entrypoint: config.Entrypoint{Cmd: "/usr/local/bin/claude"},
	}
	prepareClaudeMessaging(rc)

	if len(rc.Shims) != 0 {
		t.Errorf("expected no shim for a claude entrypoint, got %v", rc.Shims)
	}
	want := []string{"--messaging-socket-path", claudeMessagingSocketPath}
	if len(rc.Entrypoint.Args) < 2 || rc.Entrypoint.Args[0] != want[0] || rc.Entrypoint.Args[1] != want[1] {
		t.Errorf("expected the flag on the entrypoint, got args %v", rc.Entrypoint.Args)
	}
}

// A profile that already redirects or blocks claude through [noop] keeps its
// own shim.
func TestPrepareClaudeMessaging_leavesNoopShimsAlone(t *testing.T) {
	for name, noop := range map[string]config.NoopConfig{
		"rewrite": {Rewrite: map[string]string{"claude": "/usr/bin/true"}},
		"block":   {Block: []string{"claude"}},
	} {
		t.Run(name, func(t *testing.T) {
			rc := &config.RunConfig{
				Noop:       noop,
				Entrypoint: config.Entrypoint{Cmd: "/bin/bash", Interactive: true},
			}
			prepareClaudeMessaging(rc)
			if _, ok := rc.Shims["claude"]; ok {
				t.Errorf("expected no claude shim when [noop] %s covers it", name)
			}
		})
	}
}

// The shim must be a valid shell script: it adds the flag once, leaves an
// explicit one alone, and never recurses into itself.
func TestClaudeShimScript_behaviour(t *testing.T) {
	dir := t.TempDir()
	// The "real" claude the shim execs: it just echoes the args it received.
	real := filepath.Join(dir, "real-claude")
	if err := os.WriteFile(real, []byte("#!/bin/sh\necho \"$@\"\n"), 0o755); err != nil {
		t.Fatalf("writing fake claude: %v", err)
	}
	// The shim, installed under the name it shadows.
	shimPath := filepath.Join(dir, "claude")
	if err := os.WriteFile(shimPath, []byte(claudeShimScript(real)), 0o755); err != nil {
		t.Fatalf("writing shim: %v", err)
	}

	run := func(args ...string) string {
		c := exec.Command(shimPath, args...)
		// The shim's own directory first on PATH: a shim that called "claude"
		// by name would loop instead of reaching the real binary.
		c.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("running shim %v: %v (%s)", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}

	if got, want := run("-p", "hi"), "--messaging-socket-path "+claudeMessagingSocketPath+" -p hi"; got != want {
		t.Errorf("plain invocation: got %q, want %q", got, want)
	}
	if got, want := run("--messaging-socket-path", "/tmp/mine.sock"), "--messaging-socket-path /tmp/mine.sock"; got != want {
		t.Errorf("explicit flag: got %q, want %q", got, want)
	}
	if got, want := run("--messaging-socket-path=/tmp/mine.sock"), "--messaging-socket-path=/tmp/mine.sock"; got != want {
		t.Errorf("explicit flag (= form): got %q, want %q", got, want)
	}
	// The flag name inside an argument's VALUE is not an explicit flag: the
	// prompt below must still get the socket path.
	prompt := "what does --messaging-socket-path do"
	if got, want := run("-p", prompt), "--messaging-socket-path "+claudeMessagingSocketPath+" -p "+prompt; got != want {
		t.Errorf("flag name inside a prompt: got %q, want %q", got, want)
	}
}

// A claude installed under a path with a space (or any other character sh
// would split or expand) must still be reached: the shim quotes it.
func TestClaudeShimScript_quotesTheRealPath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "My Dir")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	real := filepath.Join(dir, "real-claude")
	if err := os.WriteFile(real, []byte("#!/bin/sh\necho \"$@\"\n"), 0o755); err != nil {
		t.Fatalf("writing fake claude: %v", err)
	}
	shimPath := filepath.Join(dir, "claude")
	if err := os.WriteFile(shimPath, []byte(claudeShimScript(real)), 0o755); err != nil {
		t.Fatalf("writing shim: %v", err)
	}
	out, err := exec.Command(shimPath, "-p", "hi").CombinedOutput()
	if err != nil {
		t.Fatalf("running shim: %v (%s)", err, out)
	}
	if got, want := strings.TrimSpace(string(out)), "--messaging-socket-path "+claudeMessagingSocketPath+" -p hi"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestPrepareInteractiveShell_noopForNonInteractive(t *testing.T) {
	rc := &config.RunConfig{
		Entrypoint: config.Entrypoint{Cmd: "/bin/bash", Interactive: false},
	}
	if _, err := prepareInteractiveShell(rc, "(inner) $ "); err != nil {
		t.Fatalf("prepareInteractiveShell: %v", err)
	}
	if len(rc.Entrypoint.Args) != 0 {
		t.Errorf("should be no-op for non-interactive, got args: %v", rc.Entrypoint.Args)
	}
}

func TestPrepareInteractiveShell_noopForNonBash(t *testing.T) {
	rc := &config.RunConfig{
		Entrypoint: config.Entrypoint{Cmd: "claude", Interactive: true},
	}
	if _, err := prepareInteractiveShell(rc, "(inner) $ "); err != nil {
		t.Fatalf("prepareInteractiveShell: %v", err)
	}
	if len(rc.Entrypoint.Args) != 0 {
		t.Errorf("should be no-op for non-bash, got args: %v", rc.Entrypoint.Args)
	}
}

func TestPrepareInteractiveShell_noopIfInitFileAlreadySet(t *testing.T) {
	rc := &config.RunConfig{
		Entrypoint: config.Entrypoint{
			Cmd:         "bash",
			Args:        []string{"--init-file", "/custom/rc"},
			Interactive: true,
		},
	}
	if _, err := prepareInteractiveShell(rc, "(inner) $ "); err != nil {
		t.Fatalf("prepareInteractiveShell: %v", err)
	}
	if rc.Entrypoint.Args[0] != "--init-file" || rc.Entrypoint.Args[1] != "/custom/rc" {
		t.Errorf("should not override existing --init-file, got: %v", rc.Entrypoint.Args)
	}
}

// ── prepareClaudeMessaging ────────────────────────────────────────────────────

func TestPrepareClaudeMessaging_injectsSocketPath(t *testing.T) {
	rc := &config.RunConfig{
		Entrypoint: config.Entrypoint{Cmd: "claude", Args: []string{"--verbose"}},
	}
	prepareClaudeMessaging(rc)
	want := []string{"--messaging-socket-path", claudeMessagingSocketPath, "--verbose"}
	if !slices.Equal(rc.Entrypoint.Args, want) {
		t.Errorf("args = %v, want %v", rc.Entrypoint.Args, want)
	}
}

func TestPrepareClaudeMessaging_prependsBeforePositionalPrompt(t *testing.T) {
	// The prompt is appended to the profile args, so the flag must go first or
	// it would be parsed as part of the prompt.
	rc := &config.RunConfig{
		Entrypoint: config.Entrypoint{Cmd: "/home/me/.local/bin/claude", Args: []string{"-p", "fix the tests"}},
	}
	prepareClaudeMessaging(rc)
	if rc.Entrypoint.Args[0] != "--messaging-socket-path" {
		t.Errorf("expected the flag first, got: %v", rc.Entrypoint.Args)
	}
	if got := rc.Entrypoint.Args[len(rc.Entrypoint.Args)-1]; got != "fix the tests" {
		t.Errorf("prompt should stay last, got: %v", rc.Entrypoint.Args)
	}
}

func TestPrepareClaudeMessaging_noFlagOnNonClaudeEntrypoint(t *testing.T) {
	// A profile that starts a shell and lets the user launch claude by hand
	// must not get the flag handed to bash — it gets a shim instead, see
	// TestPrepareClaudeMessaging_registersShimForShellEntrypoint.
	rc := &config.RunConfig{
		Entrypoint: config.Entrypoint{Cmd: "/bin/bash", Interactive: true},
	}
	prepareClaudeMessaging(rc)
	if len(rc.Entrypoint.Args) != 0 {
		t.Errorf("entrypoint args must be untouched for a non-claude entrypoint, got: %v", rc.Entrypoint.Args)
	}
}

func TestPrepareClaudeMessaging_noopIfSocketPathAlreadySet(t *testing.T) {
	for _, args := range [][]string{
		{"--messaging-socket-path", "/tmp/custom/cc.sock"},
		{"--messaging-socket-path=/tmp/custom/cc.sock"},
	} {
		rc := &config.RunConfig{
			Entrypoint: config.Entrypoint{Cmd: "claude", Args: args},
		}
		prepareClaudeMessaging(rc)
		if !slices.Equal(rc.Entrypoint.Args, args) {
			t.Errorf("should not override an explicit socket path, got: %v", rc.Entrypoint.Args)
		}
	}
}

// ── applyClaude ───────────────────────────────────────────────────────────────

func TestApplyClaude_injectsMount(t *testing.T) {
	fakeHome := makeFakeHome(t)
	claudeDir := filepath.Join(fakeHome, ".claude")
	makeClaudeHome(t, claudeDir, map[string]string{
		".credentials.json": `{}`,
	})

	rc := &config.RunConfig{}
	cleanup, err := applyClaude(rc)
	if err != nil {
		t.Fatalf("applyClaude: %v", err)
	}
	defer cleanup()

	// applyClaude must inject a mount with Dest = claudeHomeDir().
	found := false
	for _, m := range rc.Mounts {
		if m.Dest == claudeDir {
			found = true
			if m.Src == claudeDir {
				t.Error("mount Src should be a sandboxed tmp path, not the real ~/.claude")
			}
			break
		}
	}
	if !found {
		t.Errorf("expected mount with Dest=%s; mounts: %v", claudeDir, rc.Mounts)
	}
}

func TestApplyClaude_claudeJsonMountedAsCopy(t *testing.T) {
	fakeHome := makeFakeHome(t)
	claudeDir := filepath.Join(fakeHome, ".claude")
	makeClaudeHome(t, claudeDir, map[string]string{
		".credentials.json": `{}`,
	})
	// Create ~/.claude.json next to ~/.claude.
	claudeJsonPath := claudeDir + ".json"
	if err := os.WriteFile(claudeJsonPath, []byte(`{"numStartups":5}`), 0o600); err != nil {
		t.Fatalf("writing claude.json: %v", err)
	}

	rc := &config.RunConfig{}
	cleanup, err := applyClaude(rc)
	if err != nil {
		t.Fatalf("applyClaude: %v", err)
	}

	// Find the mount for claude.json.
	var jsonMount *config.Mount
	for i, m := range rc.Mounts {
		if m.Dest == claudeJsonPath {
			jsonMount = &rc.Mounts[i]
			break
		}
	}
	if jsonMount == nil {
		cleanup()
		t.Fatal("expected a mount for .claude.json")
	}
	// Src must be a temp copy, not the original file.
	if jsonMount.Src == claudeJsonPath {
		t.Error("claude.json mount Src should be a temp copy, not the original file")
	}
	// The temp copy must exist and have the same content.
	data, err := os.ReadFile(jsonMount.Src)
	if err != nil {
		cleanup()
		t.Fatalf("reading temp copy: %v", err)
	}
	if string(data) != `{"numStartups":5}` {
		t.Errorf("temp copy content = %q, want {\"numStartups\":5}", data)
	}
	// After cleanup the temp copy must be gone, original untouched.
	cleanup()
	if _, err := os.Stat(jsonMount.Src); err == nil {
		t.Error("temp copy should be removed after cleanup")
	}
	if _, err := os.Stat(claudeJsonPath); err != nil {
		t.Error("original .claude.json should still exist after cleanup")
	}
}

// ── unlockClaudeCredentials ───────────────────────────────────────────────────

// TestUnlockClaudeCredentials_notInPath verifies that when claude is not
// in PATH, a warning is written to w and the function returns immediately.
func TestUnlockClaudeCredentials_notInPath(t *testing.T) {
	t.Setenv("PATH", "") // ensure LookPath finds nothing

	var buf strings.Builder
	unlockClaudeCredentials(&buf, true, "")

	if !strings.Contains(buf.String(), "claude not found in PATH") {
		t.Errorf("expected 'claude not found in PATH' warning, got: %q", buf.String())
	}
}

// TestUnlockClaudeCredentials_autoConfirm_noWarning verifies that when claude
// is in PATH and autoConfirm=true, the function starts the shim and returns
// without writing any warning.
func TestUnlockClaudeCredentials_autoConfirm_noWarning(t *testing.T) {
	withTestbin(t) // prepend testbin/ — shim exits 0

	var buf strings.Builder
	unlockClaudeCredentials(&buf, true, "")

	if buf.Len() != 0 {
		t.Errorf("expected no output in autoConfirm mode, got: %q", buf.String())
	}
}

// TestUnlockClaudeCredentials_autoConfirm_shimFails verifies that a non-zero
// exit from the shim is irrelevant — the function kills the process before it
// exits and must not write any warning (exit code is never observed).
func TestUnlockClaudeCredentials_autoConfirm_shimFails(t *testing.T) {
	withTestbin(t)
	t.Setenv("CLAUDE_SHIM_EXIT", "1")

	var buf strings.Builder
	unlockClaudeCredentials(&buf, true, "")

	if buf.Len() != 0 {
		t.Errorf("expected no output even when shim exits non-zero, got: %q", buf.String())
	}
}

// The unlock runs claude on the HOST, outside the sandbox. In the project
// directory, claude would load that project's .claude/settings.json — which a
// sandboxed session may have written — and run its hooks on the host.
func TestUnlockClaudeCredentials_runsOutsideTheProject(t *testing.T) {
	withTestbin(t)
	project := t.TempDir()
	t.Chdir(project)
	pwdFile := filepath.Join(t.TempDir(), "pwd")
	t.Setenv("CLAUDE_SHIM_PWD", pwdFile)
	// Long enough for the shim to write its directory before it is killed.
	orig := claudeAutoConfirmDelay
	claudeAutoConfirmDelay = 500 * time.Millisecond
	t.Cleanup(func() { claudeAutoConfirmDelay = orig })

	unlockClaudeCredentials(io.Discard, true, "")

	data, err := os.ReadFile(pwdFile)
	if err != nil {
		t.Fatalf("the shim did not record its directory: %v", err)
	}
	dir := strings.TrimSpace(string(data))
	if dir == project || strings.HasPrefix(dir, project+"/") {
		t.Errorf("claude ran in the project directory %q", dir)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the scratch directory %q was not removed: %v", dir, err)
	}
}

// ── formatTokenExpiry ─────────────────────────────────────────────────────────

func TestFormatTokenExpiry_claudeAiOauth(t *testing.T) {
	f, err := os.CreateTemp("", "creds-*.json")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f.Name())
	// Real-world format: expiresAt in ms under "claudeAiOauth" key.
	expMs := int64(1775866433090) // 2026-04-11 02:13:53 UTC
	fmt.Fprintf(f, `{"claudeAiOauth":{"accessToken":"sk-xxx","expiresAt":%d}}`, expMs)
	f.Close()

	got := formatTokenExpiry(f.Name())
	if got == "" {
		t.Fatal("expected non-empty expiry string, got empty")
	}
	if !strings.Contains(got, "2026-04-11") {
		t.Errorf("expected expiry to contain '2026-04-11', got: %q", got)
	}
}

func TestFormatTokenExpiry_missingFile(t *testing.T) {
	got := formatTokenExpiry("/nonexistent/path/.credentials.json")
	if got != "" {
		t.Errorf("expected empty string for missing file, got: %q", got)
	}
}

func TestFormatTokenExpiry_noExpiryField(t *testing.T) {
	f, err := os.CreateTemp("", "creds-*.json")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f.Name())
	fmt.Fprint(f, `{"accessToken":"abc"}`)
	f.Close()

	got := formatTokenExpiry(f.Name())
	if got != "" {
		t.Errorf("expected empty string when no expiry field, got: %q", got)
	}
}

// ── claudeTokenExpiresWithin ──────────────────────────────────────────────────

func TestClaudeTokenExpiresWithin_tokenExpiresSoon_returnsTrue(t *testing.T) {
	f, err := os.CreateTemp("", "creds-*.json")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f.Name())
	// Token expires in 10 minutes from now.
	expiresAt := (time.Now().Add(10 * time.Minute).Unix()) * 1000
	fmt.Fprintf(f, `{"claudeAiOauth":{"expiresAt":%d}}`, expiresAt)
	f.Close()

	if !claudeTokenExpiresWithin(f.Name(), 30*time.Minute) {
		t.Error("expected true: token expires in 10 min, threshold is 30 min")
	}
}

func TestClaudeTokenExpiresWithin_tokenFresh_returnsFalse(t *testing.T) {
	f, err := os.CreateTemp("", "creds-*.json")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f.Name())
	// Token expires in 2 hours from now.
	expiresAt := (time.Now().Add(2 * time.Hour).Unix()) * 1000
	fmt.Fprintf(f, `{"claudeAiOauth":{"expiresAt":%d}}`, expiresAt)
	f.Close()

	if claudeTokenExpiresWithin(f.Name(), 30*time.Minute) {
		t.Error("expected false: token expires in 2h, threshold is 30 min")
	}
}

func TestClaudeTokenExpiresWithin_missingFile_returnsFalse(t *testing.T) {
	if claudeTokenExpiresWithin("/nonexistent/.credentials.json", 30*time.Minute) {
		t.Error("expected false for missing file")
	}
}

func TestClaudeTokenExpiresWithin_noExpiryField_returnsFalse(t *testing.T) {
	f, err := os.CreateTemp("", "creds-*.json")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f.Name())
	fmt.Fprint(f, `{"accessToken":"abc"}`)
	f.Close()

	if claudeTokenExpiresWithin(f.Name(), 30*time.Minute) {
		t.Error("expected false when no expiry field")
	}
}

// ── applyClaude: D-Bus env var passthrough ────────────────────────────────────

func TestApplyClaude_inheritsDBusSessionBusAddress(t *testing.T) {
	fakeHome := makeFakeHome(t)
	claudeDir := filepath.Join(fakeHome, ".claude")
	makeClaudeHome(t, claudeDir, map[string]string{
		".credentials.json": `{}`,
	})
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/run/user/1000/bus")

	// The unfiltered passthrough is the explicit opt-in: without it and without
	// a working xdg-dbus-proxy the sandbox gets no bus (sandbox_dbus_test.go).
	rc := &config.RunConfig{Allow: []string{"session-bus"}}
	cleanup, err := applyClaude(rc)
	if err != nil {
		t.Fatalf("applyClaude: %v", err)
	}
	defer cleanup()

	found := false
	for _, key := range rc.Env.Inherit {
		if key == "DBUS_SESSION_BUS_ADDRESS" {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected DBUS_SESSION_BUS_ADDRESS in rc.Env.Inherit for mid-session token refresh")
	}
}

func TestApplyClaude_noDBusEnvVar_doesNotInherit(t *testing.T) {
	fakeHome := makeFakeHome(t)
	claudeDir := filepath.Join(fakeHome, ".claude")
	makeClaudeHome(t, claudeDir, map[string]string{
		".credentials.json": `{}`,
	})
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "") // explicitly unset

	rc := &config.RunConfig{}
	cleanup, err := applyClaude(rc)
	if err != nil {
		t.Fatalf("applyClaude: %v", err)
	}
	defer cleanup()

	for _, key := range rc.Env.Inherit {
		if key == "DBUS_SESSION_BUS_ADDRESS" {
			t.Error("DBUS_SESSION_BUS_ADDRESS should not be inherited when not set on host")
		}
	}
}

// ── applyClaude: near-expiry warning ─────────────────────────────────────────

func TestApplyClaude_nearExpiryToken_printsWarning(t *testing.T) {
	fakeHome := makeFakeHome(t)
	claudeDir := filepath.Join(fakeHome, ".claude")
	// Token expires in 10 minutes — within the 30-minute near-expiry threshold.
	expiresAt := (time.Now().Add(10 * time.Minute).Unix()) * 1000
	makeClaudeHome(t, claudeDir, map[string]string{
		".credentials.json": fmt.Sprintf(`{"claudeAiOauth":{"accessToken":"tok","expiresAt":%d}}`, expiresAt),
	})

	var buf strings.Builder
	claudeWarningWriter = &buf
	t.Cleanup(func() { claudeWarningWriter = io.Discard })

	rc := &config.RunConfig{}
	cleanup, err := applyClaude(rc)
	if err != nil {
		t.Fatalf("applyClaude: %v", err)
	}
	defer cleanup()

	if !strings.Contains(buf.String(), "soon") {
		t.Errorf("expected near-expiry warning containing 'soon', got: %q", buf.String())
	}
}

// ── extractExpiresAt: claudeAiOauth format ───────────────────────────────────

func TestExtractExpiresAt_claudeAiOauthNested(t *testing.T) {
	expMs := int64(1775866433090)
	raw := map[string]json.RawMessage{
		"claudeAiOauth": json.RawMessage(fmt.Sprintf(`{"accessToken":"x","expiresAt":%d}`, expMs)),
	}
	got := extractExpiresAt(raw)
	want := expMs / 1000 // normalised to seconds
	if got != want {
		t.Errorf("extractExpiresAt = %d, want %d", got, want)
	}
}

// TestExtractExpiresAt_multipleNestedObjects_deterministic reproduces issue
// #6: with more than one nested object carrying an expiry, the result used to
// depend on Go's randomized map iteration order. The earliest of the two
// candidates must be returned every time, regardless of which key the map
// visits first.
func TestExtractExpiresAt_multipleNestedObjects_deterministic(t *testing.T) {
	raw := map[string]json.RawMessage{
		"claudeAiOauth": json.RawMessage(`{"accessToken":"x","expiresAt":2000000000}`),
		"oauth_token":   json.RawMessage(`{"accessToken":"y","expires_at":1000000000}`),
	}
	const want = int64(1000000000) // the earlier of the two
	for i := 0; i < 50; i++ {
		if got := extractExpiresAt(raw); got != want {
			t.Fatalf("run %d: extractExpiresAt = %d, want %d (earliest candidate)", i, got, want)
		}
	}
}

// ── normaliseTimestamp ────────────────────────────────────────────────────────

func TestNormaliseTimestamp(t *testing.T) {
	tests := []struct {
		name string
		in   int64
		want int64
	}{
		{
			name: "already seconds (below threshold)",
			in:   1_775_866_433, // 2026-04-11 in seconds
			want: 1_775_866_433,
		},
		{
			name: "milliseconds (above threshold) converted to seconds",
			in:   1_775_866_433_000,
			want: 1_775_866_433,
		},
		{
			name: "exactly at threshold is treated as seconds",
			in:   msThreshold,
			want: msThreshold,
		},
		{
			name: "one above threshold is treated as milliseconds",
			in:   msThreshold + 1,
			want: (msThreshold + 1) / 1000,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := normaliseTimestamp(tc.in)
			if got != tc.want {
				t.Errorf("normaliseTimestamp(%d) = %d, want %d", tc.in, got, tc.want)
			}
		})
	}
}

// ── dbusSocketPath ────────────────────────────────────────────────────────────

func TestDbusSocketPath(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"plain unix path", "unix:path=/run/user/1000/bus", "/run/user/1000/bus"},
		{"unix path with guid suffix", "unix:path=/run/user/1000/bus,guid=abc123", "/run/user/1000/bus"},
		{"abstract socket", "unix:abstract=/tmp/dbus-abc,guid=def", ""},
		{"tcp address", "tcp:host=localhost,port=1234", ""},
		{"empty", "", ""},
		{"garbage", "not-an-address", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := dbusSocketPath(tc.in); got != tc.want {
				t.Errorf("dbusSocketPath(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestApplyClaude_bindsDbusSocket(t *testing.T) {
	fakeHome := makeFakeHome(t)
	makeClaudeHome(t, filepath.Join(fakeHome, ".claude"), map[string]string{
		".credentials.json": `{}`,
	})

	// A regular file stands in for the bus socket: applyClaude only stats it.
	sock := filepath.Join(t.TempDir(), "bus")
	if err := os.WriteFile(sock, nil, 0o600); err != nil {
		t.Fatalf("creating fake bus socket: %v", err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+sock+",guid=abc123")

	rc := &config.RunConfig{Allow: []string{"session-bus"}}
	cleanup, err := applyClaude(rc)
	if err != nil {
		t.Fatalf("applyClaude: %v", err)
	}
	defer cleanup()

	found := false
	for _, m := range rc.Mounts {
		if m.Src == sock && m.Dest == sock && m.Mode == "rw" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected rw bind of bus socket %s; mounts: %v", sock, rc.Mounts)
	}
	inherited := false
	for _, k := range rc.Env.Inherit {
		if k == "DBUS_SESSION_BUS_ADDRESS" {
			inherited = true
			break
		}
	}
	if !inherited {
		t.Error("expected DBUS_SESSION_BUS_ADDRESS in Env.Inherit")
	}
}

func TestApplyClaude_noDbusBindWhenSocketMissing(t *testing.T) {
	fakeHome := makeFakeHome(t)
	makeClaudeHome(t, filepath.Join(fakeHome, ".claude"), map[string]string{
		".credentials.json": `{}`,
	})

	missing := filepath.Join(t.TempDir(), "no-such-bus")
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+missing)

	rc := &config.RunConfig{}
	cleanup, err := applyClaude(rc)
	if err != nil {
		t.Fatalf("applyClaude: %v", err)
	}
	defer cleanup()

	for _, m := range rc.Mounts {
		if m.Src == missing {
			t.Errorf("unexpected bind of nonexistent socket: %v", m)
		}
	}
}

// ── copyFile / copyDir: symlinks must not be dereferenced (issue #3) ──────────

func TestCopyFile_refusesSymlink(t *testing.T) {
	dir := t.TempDir()
	secret := filepath.Join(dir, "secret")
	if err := os.WriteFile(secret, []byte("top secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(secret, link); err != nil {
		t.Fatal(err)
	}

	dst := filepath.Join(dir, "dst")
	if err := copyFile(link, dst); err == nil {
		t.Fatal("expected copyFile to refuse a symlink source, got nil error")
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Errorf("dst was created despite the symlink refusal: %v", err)
	}
}

func TestCopyDir_recreatesSymlinkWithoutReadingIt(t *testing.T) {
	outside := t.TempDir()
	secret := filepath.Join(outside, "id_rsa")
	if err := os.WriteFile(secret, []byte("private key material"), 0o600); err != nil {
		t.Fatal(err)
	}

	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "regular.txt"), []byte("fine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(src, "evil")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("regular.txt", filepath.Join(src, "relative")); err != nil {
		t.Fatal(err)
	}

	dst := filepath.Join(t.TempDir(), "dst")
	if err := copyDir(src, dst); err != nil {
		t.Fatalf("copyDir: %v", err)
	}

	if data, err := os.ReadFile(filepath.Join(dst, "regular.txt")); err != nil || string(data) != "fine" {
		t.Errorf("regular file was not copied: data=%q err=%v", data, err)
	}
	// The link is recreated as a link — it resolves inside the sandbox, where
	// hidden paths stay hidden — and its target's bytes are never in the copy.
	fi, err := os.Lstat(filepath.Join(dst, "evil"))
	if err != nil {
		t.Fatalf("symlink not recreated: %v", err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("evil is a %s in the copy, want a symlink: the target was dereferenced", fi.Mode().Type())
	}
	if target, _ := os.Readlink(filepath.Join(dst, "evil")); target != secret {
		t.Errorf("link target = %q, want %q", target, secret)
	}
	if target, _ := os.Readlink(filepath.Join(dst, "relative")); target != "regular.txt" {
		t.Errorf("relative link target = %q, want it preserved", target)
	}
}

// ISS-34: ~/.claude/.credentials.json is hidden from every profile by the
// agent-credentials rule; the claude capability, whose copy carries the token
// on purpose, must exempt it or the agent would start logged out.
func TestApplyClaude_exemptsItsTokenFromHiding(t *testing.T) {
	fakeHome := makeFakeHome(t)
	claudeDir := filepath.Join(fakeHome, ".claude")
	makeClaudeHome(t, claudeDir, map[string]string{".credentials.json": `{}`})

	rc := &config.RunConfig{}
	cleanup, err := applyClaude(rc)
	if err != nil {
		t.Fatalf("applyClaude: %v", err)
	}
	defer cleanup()

	cred := filepath.Join(claudeDir, ".credentials.json")
	if !slices.Contains(rc.HideExempt, cred) {
		t.Errorf("HideExempt = %v, want it to contain %s", rc.HideExempt, cred)
	}
	var hidden bool
	for _, r := range config.SensitiveResources(fakeHome, "1000") {
		if r.Path == cred && r.Key == "agent-credentials" {
			hidden = true
		}
	}
	if !hidden {
		t.Errorf("%s is not in the hide table: the exemption has nothing to exempt", cred)
	}
}

// The init file is sourced by bash: a history entry or a profile name must
// land there literally. With double quotes a "$(…)" entry ran when the shell
// started, and was recorded already expanded.
func TestPrepareInteractiveShell_initFileIsLiteral(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not on PATH")
	}
	t.Setenv("TMPDIR", t.TempDir())
	marker := filepath.Join(t.TempDir(), "ran")
	entries := []string{
		"touch " + marker + " $(touch " + marker + ")",
		"echo $HOME `id` \\ 'quoted' \"dq\"",
	}
	rc := &config.RunConfig{
		Name:       "evil$(touch " + marker + ")",
		Entrypoint: config.Entrypoint{Cmd: "bash", Interactive: true, History: entries},
	}
	cleanup, err := prepareInteractiveShell(rc, sandboxPS1(rc.Name))
	if err != nil {
		t.Fatalf("prepareInteractiveShell: %v", err)
	}
	defer cleanup()

	// Source the file, list the history, then expand the prompt the way bash
	// does before showing it.
	script := "set -o history; . " + rc.ShellInitPath + "; history | sed 's/^ *[0-9]* *//'; echo \"${PS1@P}\""
	out, err := exec.Command(bash, "--norc", "--noprofile", "-c", script).CombinedOutput()
	if err != nil {
		t.Fatalf("bash: %v\n%s", err, out)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatalf("sourcing the init file ran a command substitution:\n%s", out)
	}
	for _, e := range entries {
		if !strings.Contains(string(out), e) {
			t.Errorf("history entry %q not recorded literally:\n%s", e, out)
		}
	}
	if !strings.Contains(string(out), "evil_(touch") {
		t.Errorf("profile name not shown, defused, in the prompt:\n%s", out)
	}
}
