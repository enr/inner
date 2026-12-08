package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/enr/inner/internal/config"
	"github.com/enr/inner/internal/testutil"
)

// ── helpers ───────────────────────────────────────────────────────────────────

// buildRCAndApply loads a named profile from app.loader, builds a RunConfig,
// applies all capability transformations, and returns the final RunConfig plus
// a cleanup function. The caller must always call cleanup (typically via defer).
func buildRCAndApply(t *testing.T, app *App, profileName string) (*config.RunConfig, func()) {
	t.Helper()
	rc, err := app.loader.Build(profileName)
	if err != nil {
		t.Fatalf("loader.Build(%q): %v", profileName, err)
	}
	cleanup, err := applyCapabilities(rc)
	if err != nil {
		t.Fatalf("applyCapabilities: %v", err)
	}
	return rc, cleanup
}

// findMount returns the first mount in rc.Mounts whose Dest equals dest, or nil.
func findMount(rc *config.RunConfig, dest string) *config.Mount {
	for i, m := range rc.Mounts {
		if m.Dest == dest {
			return &rc.Mounts[i]
		}
	}
	return nil
}

// profileWithClaudeMount returns a minimal claude-interactive-style profile TOML
// that declares the claude capability (capability-based style).
const profileWithClaudeMount = `
schema_version = "1"
name           = "claude-interactive"
capabilities   = ["claude"]

[entrypoint]
cmd = "claude"
interactive = true
`

// ── 0a integration pipeline tests ─────────────────────────────────────────────

// TestPipeline_claudeProfile_mountDestIsClaudeHome verifies that after the full
// capability pipeline the RunConfig contains a mount whose Dest is ~/.claude and
// whose Src is a sandboxed temporary directory (not the real ~/.claude).
func TestPipeline_claudeProfile_mountDestIsClaudeHome(t *testing.T) {
	fakeHome := testutil.TempHome(t)

	claudeDir := filepath.Join(fakeHome, ".claude")
	makeClaudeHome(t, claudeDir, map[string]string{
		".credentials.json": `{"access_token":"abc"}`,
	})

	app, dir := newTestApp(t)
	testutil.WriteProfile(t, dir, "claude-interactive", profileWithClaudeMount)

	rc, cleanup := buildRCAndApply(t, app, "claude-interactive")
	defer cleanup()

	m := findMount(rc, claudeDir)
	if m == nil {
		t.Fatalf("expected mount with Dest=%s; mounts: %v", claudeDir, rc.Mounts)
	}
	if m.Src == claudeDir {
		t.Error("mount Src should be a sandboxed tmp path, not the real ~/.claude")
	}
}

// TestPipeline_claudeProfile_credentialsCopiedToSandbox verifies that
// .credentials.json is present in the sandboxed directory after the pipeline.
func TestPipeline_claudeProfile_credentialsCopiedToSandbox(t *testing.T) {
	fakeHome := testutil.TempHome(t)

	claudeDir := filepath.Join(fakeHome, ".claude")
	makeClaudeHome(t, claudeDir, map[string]string{
		".credentials.json": `{"access_token":"abc"}`,
	})

	app, dir := newTestApp(t)
	testutil.WriteProfile(t, dir, "claude-interactive", profileWithClaudeMount)

	rc, cleanup := buildRCAndApply(t, app, "claude-interactive")
	defer cleanup()

	m := findMount(rc, claudeDir)
	if m == nil {
		t.Fatalf("expected mount with Dest=%s; mounts: %v", claudeDir, rc.Mounts)
	}
	if _, err := os.Stat(filepath.Join(m.Src, ".credentials.json")); err != nil {
		t.Error(".credentials.json not found in sandboxed directory")
	}
	// sessions/ must exist but be empty — no cross-contamination.
	entries, _ := os.ReadDir(filepath.Join(m.Src, "sessions"))
	if len(entries) != 0 {
		t.Errorf("sessions/ should be empty in sandbox, got %d entries", len(entries))
	}
}

// TestPipeline_claudeProfile_claudeJSONMountInjected verifies that when
// ~/.claude.json exists on the host, the pipeline injects an additional mount
// for it backed by a temporary copy (not the real file).
func TestPipeline_claudeProfile_claudeJSONMountInjected(t *testing.T) {
	fakeHome := testutil.TempHome(t)

	claudeDir := filepath.Join(fakeHome, ".claude")
	makeClaudeHome(t, claudeDir, map[string]string{
		".credentials.json": `{}`,
	})
	// Create ~/.claude.json next to ~/.claude.
	claudeJsonPath := claudeDir + ".json"
	if err := os.WriteFile(claudeJsonPath, []byte(`{"numStartups":3}`), 0o600); err != nil {
		t.Fatalf("writing .claude.json: %v", err)
	}

	app, dir := newTestApp(t)
	testutil.WriteProfile(t, dir, "claude-interactive", profileWithClaudeMount)

	rc, cleanup := buildRCAndApply(t, app, "claude-interactive")
	defer cleanup()

	m := findMount(rc, claudeJsonPath)
	if m == nil {
		t.Fatalf("expected a mount for .claude.json (dest=%s); mounts: %v", claudeJsonPath, rc.Mounts)
	}
	if m.Src == claudeJsonPath {
		t.Error("mount Src should be a temp copy, not the real .claude.json")
	}
	// Content must be copied.
	data, err := os.ReadFile(m.Src)
	if err != nil {
		t.Fatalf("reading temp copy of .claude.json: %v", err)
	}
	if string(data) != `{"numStartups":3}` {
		t.Errorf("temp copy content = %q, want {\"numStartups\":3}", data)
	}
}

// TestPipeline_geminiProfile_mountDestIsGeminiHome verifies that the gemini
// pipeline sandboxes ~/.gemini: the final mount has Dest=~/.gemini and a
// temporary Src that contains the copied settings.json.
func TestPipeline_geminiProfile_mountDestIsGeminiHome(t *testing.T) {
	fakeHome := testutil.TempHome(t)

	geminiDir := filepath.Join(fakeHome, ".gemini")
	if err := os.MkdirAll(geminiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(geminiDir, "settings.json"), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	app, dir := newTestApp(t)
	testutil.WriteProfile(t, dir, "gemini-interactive", `
schema_version = "1"
name           = "gemini-interactive"
capabilities   = ["gemini"]

[entrypoint]
cmd = "gemini"
`)

	rc, cleanup := buildRCAndApply(t, app, "gemini-interactive")
	defer cleanup()

	m := findMount(rc, geminiDir)
	if m == nil {
		t.Fatalf("expected mount with Dest=%s; mounts: %v", geminiDir, rc.Mounts)
	}
	if m.Src == geminiDir {
		t.Error("mount Src should be a sandboxed tmp path, not the real ~/.gemini")
	}
	// settings.json must be in the sandbox.
	if _, err := os.Stat(filepath.Join(m.Src, "settings.json")); err != nil {
		t.Error("settings.json not found in sandboxed gemini directory")
	}
}

// TestPipeline_cursorProfile_hasBothCursorMounts verifies that both ~/.cursor
// and ~/.config/cursor are sandboxed by the pipeline.
func TestPipeline_cursorProfile_hasBothCursorMounts(t *testing.T) {
	fakeHome := testutil.TempHome(t)
	t.Setenv("XDG_CONFIG_HOME", "") // ensure cursorConfigDir() falls back to ~/.config

	cursorDir := filepath.Join(fakeHome, ".cursor")
	if err := os.MkdirAll(cursorDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cursorDir, "cli-config.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}

	cursorCfgDir := filepath.Join(fakeHome, ".config", "cursor")
	if err := os.MkdirAll(cursorCfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cursorCfgDir, "auth.json"), []byte(`{"token":"t"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	app, dir := newTestApp(t)
	testutil.WriteProfile(t, dir, "cursor-interactive", `
schema_version = "1"
name           = "cursor-interactive"
capabilities   = ["cursor"]

[entrypoint]
cmd = "cursor-agent"
`)

	rc, cleanup := buildRCAndApply(t, app, "cursor-interactive")
	defer cleanup()

	mHome := findMount(rc, cursorDir)
	if mHome == nil {
		t.Fatalf("expected mount with Dest=%s; mounts: %v", cursorDir, rc.Mounts)
	}
	if mHome.Src == cursorDir {
		t.Error("~/.cursor mount Src should be a sandboxed tmp path")
	}

	mCfg := findMount(rc, cursorCfgDir)
	if mCfg == nil {
		t.Fatalf("expected mount with Dest=%s; mounts: %v", cursorCfgDir, rc.Mounts)
	}
	if mCfg.Src == cursorCfgDir {
		t.Error("~/.config/cursor mount Src should be a sandboxed tmp path")
	}

	// auth.json must be copied.
	if _, err := os.Stat(filepath.Join(mCfg.Src, "auth.json")); err != nil {
		t.Error("auth.json not found in sandboxed ~/.config/cursor")
	}
}

// TestPipeline_opencodeProfile_hasBothOpencodeMounts verifies that both
// ~/.config/opencode and ~/.local/share/opencode are sandboxed by the pipeline,
// with the user config and auth token copied into throwaway temp dirs.
func TestPipeline_opencodeProfile_hasBothOpencodeMounts(t *testing.T) {
	fakeHome := testutil.TempHome(t)
	t.Setenv("XDG_CONFIG_HOME", "") // fall back to ~/.config
	t.Setenv("XDG_DATA_HOME", "")   // fall back to ~/.local/share

	cfgDir := filepath.Join(fakeHome, ".config", "opencode")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "config.json"), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	dataDir := filepath.Join(fakeHome, ".local", "share", "opencode")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "auth.json"), []byte(`{"anthropic":{"type":"oauth"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// A stale session must NOT leak into the sandbox.
	if err := os.MkdirAll(filepath.Join(dataDir, "storage", "session"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "storage", "session", "old.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}

	app, dir := newTestApp(t)
	testutil.WriteProfile(t, dir, "opencode", `
schema_version = "1"
name           = "opencode"
capabilities   = ["opencode"]

[entrypoint]
cmd = "opencode"
`)

	rc, cleanup := buildRCAndApply(t, app, "opencode")
	defer cleanup()

	mCfg := findMount(rc, cfgDir)
	if mCfg == nil {
		t.Fatalf("expected mount with Dest=%s; mounts: %v", cfgDir, rc.Mounts)
	}
	if mCfg.Src == cfgDir {
		t.Error("~/.config/opencode mount Src should be a sandboxed tmp path")
	}
	if _, err := os.Stat(filepath.Join(mCfg.Src, "config.json")); err != nil {
		t.Error("config.json not found in sandboxed ~/.config/opencode")
	}

	mData := findMount(rc, dataDir)
	if mData == nil {
		t.Fatalf("expected mount with Dest=%s; mounts: %v", dataDir, rc.Mounts)
	}
	if mData.Src == dataDir {
		t.Error("~/.local/share/opencode mount Src should be a sandboxed tmp path")
	}
	// auth.json must be copied.
	if _, err := os.Stat(filepath.Join(mData.Src, "auth.json")); err != nil {
		t.Error("auth.json not found in sandboxed ~/.local/share/opencode")
	}
	// storage/ must exist but be empty — no session cross-contamination.
	entries, _ := os.ReadDir(filepath.Join(mData.Src, "storage"))
	if len(entries) != 0 {
		t.Errorf("storage/ should be empty in sandbox, got %d entries", len(entries))
	}
}

// TestPipeline_opencodeProfile_noAuthStillSucceeds verifies that a missing
// auth.json is not fatal: OpenCode also supports env-var provider keys, so the
// pipeline must still produce both mounts.
func TestPipeline_opencodeProfile_noAuthStillSucceeds(t *testing.T) {
	fakeHome := testutil.TempHome(t)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")

	// Neither dir has any files; data dir doesn't even exist yet.
	cfgDir := filepath.Join(fakeHome, ".config", "opencode")
	dataDir := filepath.Join(fakeHome, ".local", "share", "opencode")

	app, dir := newTestApp(t)
	testutil.WriteProfile(t, dir, "opencode", `
schema_version = "1"
name           = "opencode"
capabilities   = ["opencode"]

[entrypoint]
cmd = "opencode"
`)

	rc, cleanup := buildRCAndApply(t, app, "opencode")
	defer cleanup()

	if findMount(rc, cfgDir) == nil {
		t.Errorf("expected mount with Dest=%s even without auth.json; mounts: %v", cfgDir, rc.Mounts)
	}
	if findMount(rc, dataDir) == nil {
		t.Errorf("expected mount with Dest=%s even without auth.json; mounts: %v", dataDir, rc.Mounts)
	}
}

// ── applyCapabilities direct tests ────────────────────────────────────────────

// TestApplyCapabilities_noopForIrrelevantMounts verifies that a RunConfig
// whose mounts have no paths matching any capability dir passes through
// applyCapabilities unchanged (shell-profile style).
func TestApplyCapabilities_noopForIrrelevantMounts(t *testing.T) {
	rc := &config.RunConfig{
		Mounts: []config.Mount{
			{Src: "/some/host/path", Dest: "/workspace", Mode: "rw"},
		},
	}
	originalSrc := rc.Mounts[0].Src

	cleanup, err := applyCapabilities(rc)
	if err != nil {
		t.Fatalf("applyCapabilities with irrelevant mounts: %v", err)
	}
	cleanup() // must not panic

	if rc.Mounts[0].Src != originalSrc {
		t.Error("non-capability mount Src should not be modified")
	}
}

// TestApplyCapabilities_claudeFails_returnsError verifies that when applyClaude
// fails (missing .credentials.json), applyCapabilities propagates the error.
func TestApplyCapabilities_claudeFails_returnsError(t *testing.T) {
	fakeHome := testutil.TempHome(t)

	// ~/.claude dir exists but has no .credentials.json → prepareClaude fails.
	claudeDir := filepath.Join(fakeHome, ".claude")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}

	rc := &config.RunConfig{
		Capabilities: []string{"claude"},
	}

	_, err := applyCapabilities(rc)
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), `capability "claude"`) {
		t.Fatalf("err = %v, want a not-exist error from capability \"claude\"", err)
	}
}

// countTmpDirsByPrefix returns the number of directories in os.TempDir() whose
// names start with prefix. Used to detect tmp directory leaks after errors.
func countTmpDirsByPrefix(prefix string) int {
	entries, _ := os.ReadDir(os.TempDir())
	count := 0
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), prefix) {
			count++
		}
	}
	return count
}

// TestApplyCapabilities_cursorFails_claudeCleanedUp verifies that when a later
// capability (cursor) fails, the cleanup for an already-succeeded capability
// (claude) is executed — no inner-claude-* tmp dir is left on disk.
func TestApplyCapabilities_cursorFails_claudeCleanedUp(t *testing.T) {
	fakeHome := testutil.TempHome(t)
	t.Setenv("XDG_CONFIG_HOME", "") // pin cursorConfigDir to ~/.config/cursor

	// Valid claude setup: applyClaude will succeed and create a tmp dir.
	claudeDir := filepath.Join(fakeHome, ".claude")
	makeClaudeHome(t, claudeDir, map[string]string{
		".credentials.json": `{"access_token":"abc"}`,
	})

	// cursor config dir exists but has no auth.json → applyCursor will fail.
	cursorCfgDir := cursorConfigDir() // = fakeHome/.config/cursor (HOME=fakeHome, XDG unset)
	if err := os.MkdirAll(cursorCfgDir, 0o755); err != nil {
		t.Fatal(err)
	}

	beforeClaude := countTmpDirsByPrefix("inner-claude-")

	rc := &config.RunConfig{
		Capabilities: []string{"claude", "cursor"},
	}

	_, err := applyCapabilities(rc)
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "auth.json") {
		t.Fatalf("err = %v, want a not-exist error about cursor's auth.json", err)
	}

	afterClaude := countTmpDirsByPrefix("inner-claude-")
	if afterClaude != beforeClaude {
		t.Errorf("inner-claude-* tmp dirs leaked after cursor failure: before=%d after=%d",
			beforeClaude, afterClaude)
	}
}

// TestApplyCapabilities_cleanupRemovesAllTmpDirs verifies that the combined
// cleanup returned on success removes all tmp dirs created by the capabilities.
func TestApplyCapabilities_cleanupRemovesAllTmpDirs(t *testing.T) {
	fakeHome := testutil.TempHome(t)
	t.Setenv("XDG_CONFIG_HOME", "")

	claudeDir := filepath.Join(fakeHome, ".claude")
	makeClaudeHome(t, claudeDir, map[string]string{
		".credentials.json": `{"access_token":"abc"}`,
	})

	rc := &config.RunConfig{
		Capabilities: []string{"claude"},
	}

	beforeClaude := countTmpDirsByPrefix("inner-claude-")

	cleanup, err := applyCapabilities(rc)
	if err != nil {
		t.Fatalf("applyCapabilities: %v", err)
	}

	// Before cleanup: the claude tmp dir should exist.
	if countTmpDirsByPrefix("inner-claude-") != beforeClaude+1 {
		t.Error("expected exactly one new inner-claude-* dir after applyCapabilities success")
	}

	cleanup()

	afterClaude := countTmpDirsByPrefix("inner-claude-")
	if afterClaude != beforeClaude {
		t.Errorf("inner-claude-* tmp dirs leaked after cleanup: before=%d after=%d",
			beforeClaude, afterClaude)
	}
}

// TestPipeline_innerDevProfile_claudeMountIsRaw verifies that a profile that declares
// an explicit ~/.claude mount WITHOUT a "claude" capability leaves the mount
// pointing to the real host directory — not a sandboxed temporary clone.
// This is the inner-dev contract: full ~/.claude access, no sandboxing.
func TestPipeline_innerDevProfile_claudeMountIsRaw(t *testing.T) {
	fakeHome := testutil.TempHome(t)
	claudeDir := filepath.Join(fakeHome, ".claude")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}

	app, dir := newTestApp(t)
	testutil.WriteProfile(t, dir, "inner-dev", `
schema_version = "1"
name = "inner-dev"

[mounts]
"~/.claude" = { dest = "~/.claude", mode = "rw" }

[entrypoint]
cmd = "claude"
`)

	rc, cleanup := buildRCAndApply(t, app, "inner-dev")
	defer cleanup()

	// The explicit mount must not be sandboxed.
	m := findMount(rc, claudeDir)
	if m == nil {
		t.Fatalf("expected mount with Dest=%s; mounts: %v", claudeDir, rc.Mounts)
	}
	if m.Src != claudeDir {
		t.Errorf("inner-dev mount Src should be the real ~/.claude (%s), got sandboxed path %s", claudeDir, m.Src)
	}
}

// TestPipeline_claudeContainersProfile_inheritsClaudeMount verifies that a profile
// extending claude-interactive inherits the claude mount transformation even
// though it does not declare the mount directly.
func TestPipeline_claudeContainersProfile_inheritsClaudeMount(t *testing.T) {
	fakeHome := testutil.TempHome(t)

	claudeDir := filepath.Join(fakeHome, ".claude")
	makeClaudeHome(t, claudeDir, map[string]string{
		".credentials.json": `{"access_token":"abc"}`,
	})

	app, dir := newTestApp(t)
	testutil.WriteProfile(t, dir, "claude-interactive", profileWithClaudeMount)
	testutil.WriteProfile(t, dir, "claude-containers", `
schema_version = "1"
name           = "claude-containers"
extends        = "claude-interactive"
`)

	rc, cleanup := buildRCAndApply(t, app, "claude-containers")
	defer cleanup()

	m := findMount(rc, claudeDir)
	if m == nil {
		t.Fatalf("expected mount with Dest=%s (inherited from claude-interactive); mounts: %v", claudeDir, rc.Mounts)
	}
	if m.Src == claudeDir {
		t.Error("inherited ~/.claude mount Src should be a sandboxed tmp path, not the real dir")
	}
}
