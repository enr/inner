package main

import (
	"io"
	"os"
	"os/exec"
	"testing"
)

// TestMain sets package-wide test defaults. They apply to EVERY test in
// cmd/inner, so they live here rather than next to one feature's tests:
//
//   - claudeWarningWriter = io.Discard: expected applyClaude warnings
//     (e.g. "claude not found in PATH") do not pollute test output.
//   - claudeAutoConfirmDelay = 0: the auto-confirm path does not sleep.
//   - dbusProxyLookPath reports xdg-dbus-proxy as absent: tests of the
//     unfiltered session-bus passthrough behave the same whether or not the
//     machine has it installed. The proxy path has its own tests, which
//     install a fake proxy explicitly.
//   - landlockABI = 0: every test that prepares a network_mode = "full"
//     sandbox sees the same entrypoint on any kernel. cmd_scope_test.go sets
//     it explicitly where Landlock is the subject.
//
// The test binary also doubles as the fake xdg-dbus-proxy (see
// sandbox_dbus_test.go): when fakeDBusProxyEnv is set it runs that instead of
// the tests.
func TestMain(m *testing.M) {
	claudeWarningWriter = io.Discard
	claudeAutoConfirmDelay = 0
	dbusProxyLookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	landlockABI = func() int { return 0 }
	if os.Getenv(fakeDBusProxyEnv) != "" {
		os.Exit(fakeDBusProxyMain())
	}
	os.Exit(m.Run())
}
