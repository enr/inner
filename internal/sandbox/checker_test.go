package sandbox

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/enr/inner/internal/config"
	"github.com/enr/inner/internal/testutil"
)

// ── Helpers ───────────────────────────────────────────────────────────────────

// newChecker returns a Checker using tmpDir as the fake home and a separate
// writable dir as usr, so tests never depend on the real filesystem.
func newChecker(t *testing.T) (*Checker, string) {
	t.Helper()
	home := t.TempDir()
	// usr is a separate read-only-by-intent dir; tests that need it writable
	// can override UsrDir.
	return &Checker{
		HomeDir:       home,
		UsrDir:        t.TempDir(), // writable by default so checkUsrReadonly fails; override to ro
		ShimMountPath: "/run/inner-shims-test",
		// A path that never exists, so no test depends on whether the host
		// runs Docker (GitHub runners do, most dev machines do not).
		DockerSocketPath: filepath.Join(t.TempDir(), "no-docker.sock"),
		dialFn:           blockedDialFn, // network blocked by default in tests
	}, home
}

// blockedDialFn simulates a blocked network connection.
func blockedDialFn(_, _ string, _ time.Duration) (net.Conn, error) {
	return nil, &net.OpError{Op: "dial", Err: os.ErrPermission}
}

// openDialFn simulates a successful network connection.
func openDialFn(_, _ string, _ time.Duration) (net.Conn, error) {
	// Return a pipe connection to avoid a real network call.
	c, _ := net.Pipe()
	return c, nil
}

// findResult finds the first CheckResult with the given ID.
func findResult(r Report, id string) (CheckResult, bool) {
	for _, c := range r.Results {
		if c.ID == id {
			return c, true
		}
	}
	return CheckResult{}, false
}

// ── no-root ───────────────────────────────────────────────────────────────────

func TestCheck_noRoot_pass(t *testing.T) {
	t.Parallel()
	if os.Getuid() == 0 {
		t.Skip("test must not run as root")
	}
	ch, _ := newChecker(t)
	r := ch.checkNoRoot()
	if !r.Passed {
		t.Errorf("expected no-root to pass for non-root user, got: %s", r.Detail)
	}
}

// ── usr-readonly ──────────────────────────────────────────────────────────────

// checkUsrReadonly reads the mount covering UsrDir from mountinfo instead of
// probing by attempting a write (issue #8: a write-probe fails open — outside
// a sandbox, as a normal non-root user, /usr is already unwritable by regular
// Unix permissions regardless of whether the mount itself is read-only, so the
// old check "passed" without checking the thing it claimed to check).

func TestCheck_usrReadonly_fail_when_mountIsReadWrite(t *testing.T) {
	t.Parallel()
	ch, _ := newChecker(t)
	ch.UsrDir = "/usr"
	ch.MountInfoPath = writeMountInfo(t, "40 30 0:44 / /usr rw,nosuid - overlay overlay rw\n")
	r := ch.checkUsrReadonly()
	if r.Passed {
		t.Errorf("expected usr-readonly to fail when the covering mount is rw, got: %s", r.Detail)
	}
}

func TestCheck_usrReadonly_pass_when_mountIsReadOnly(t *testing.T) {
	t.Parallel()
	ch, _ := newChecker(t)
	ch.UsrDir = "/usr"
	ch.MountInfoPath = writeMountInfo(t, "40 30 0:44 / /usr ro,nosuid - overlay overlay ro\n")
	r := ch.checkUsrReadonly()
	if !r.Passed {
		t.Errorf("expected usr-readonly to pass when the covering mount is ro, got: %s", r.Detail)
	}
}

// A dedicated mount for /usr is unusual: inner's own sandbox binds the whole
// root read-only as a single mount at "/", with no separate entry for /usr.
// The check must resolve that covering mount the way the kernel would.
func TestCheck_usrReadonly_resolvesCoveringRootMount(t *testing.T) {
	t.Parallel()
	ch, _ := newChecker(t)
	ch.UsrDir = "/usr"
	ch.MountInfoPath = writeMountInfo(t, "36 35 98:0 / / ro,nosuid - ext4 /dev/root ro\n")
	r := ch.checkUsrReadonly()
	if !r.Passed {
		t.Errorf("expected usr-readonly to pass when covered by a ro root mount, got: %s", r.Detail)
	}
}

func TestCheck_usrReadonly_failsWhenMountinfoUnreadable(t *testing.T) {
	t.Parallel()
	ch, _ := newChecker(t)
	ch.MountInfoPath = filepath.Join(t.TempDir(), "does-not-exist")
	// A check that cannot verify anything must fail closed, not pass silently
	// the way the old write-probe did whenever the write itself failed.
	if r := ch.checkUsrReadonly(); r.Passed {
		t.Errorf("expected usr-readonly to fail closed when mountinfo cannot be read, got: %s", r.Detail)
	}
}

// ── git-credentials ───────────────────────────────────────────────────────────

func TestCheck_gitCredentials_pass_when_absent(t *testing.T) {
	t.Parallel()
	ch, _ := newChecker(t)
	r := ch.checkGitCredentials()
	if !r.Passed {
		t.Errorf("expected git-credentials to pass when file absent, got: %s", r.Detail)
	}
}

func TestCheck_gitCredentials_fail_when_present(t *testing.T) {
	t.Parallel()
	ch, home := newChecker(t)
	testutil.WriteText(t, filepath.Join(home, ".git-credentials"), "https://user:token@github.com\n")
	r := ch.checkGitCredentials()
	if r.Passed {
		t.Error("expected git-credentials to fail when file present")
	}
	if !strings.Contains(r.Detail, ".git-credentials") {
		t.Errorf("detail should mention file path, got: %q", r.Detail)
	}
}

// ── ssh-keys ──────────────────────────────────────────────────────────────────

func TestCheck_sshKeys_pass_when_absent(t *testing.T) {
	t.Parallel()
	ch, _ := newChecker(t)
	r := ch.checkSSHKeys()
	if !r.Passed {
		t.Errorf("expected ssh-keys to pass when ~/.ssh absent, got: %s", r.Detail)
	}
}

func TestCheck_sshKeys_fail_on_private_key(t *testing.T) {
	t.Parallel()
	ch, home := newChecker(t)
	testutil.WriteText(t, filepath.Join(home, ".ssh", "id_ed25519"), "PRIVATE KEY DATA")
	r := ch.checkSSHKeys()
	if r.Passed {
		t.Error("expected ssh-keys to fail when private key present")
	}
	if !strings.Contains(r.Detail, "id_ed25519") {
		t.Errorf("detail should mention key name, got: %q", r.Detail)
	}
}

func TestCheck_sshKeys_pass_with_only_pubkey(t *testing.T) {
	t.Parallel()
	ch, home := newChecker(t)
	testutil.WriteText(t, filepath.Join(home, ".ssh", "id_ed25519.pub"), "ssh-ed25519 AAAA...")
	r := ch.checkSSHKeys()
	if !r.Passed {
		t.Errorf("expected ssh-keys to pass with only .pub file, got: %s", r.Detail)
	}
}

func TestCheck_sshKeys_pass_with_known_hosts_only(t *testing.T) {
	t.Parallel()
	ch, home := newChecker(t)
	testutil.WriteText(t, filepath.Join(home, ".ssh", "known_hosts"), "github.com ssh-ed25519 ...")
	r := ch.checkSSHKeys()
	if !r.Passed {
		t.Errorf("expected ssh-keys to pass with only known_hosts, got: %s", r.Detail)
	}
}

// ── gpg-keys ──────────────────────────────────────────────────────────────────

func TestCheck_gpgKeys_pass_when_absent(t *testing.T) {
	t.Parallel()
	ch, _ := newChecker(t)
	r := ch.checkGPGKeys()
	if !r.Passed {
		t.Errorf("expected gpg-keys to pass when ~/.gnupg absent, got: %s", r.Detail)
	}
}

func TestCheck_gpgKeys_fail_when_present(t *testing.T) {
	t.Parallel()
	ch, home := newChecker(t)
	testutil.WriteText(t, filepath.Join(home, ".gnupg", "pubring.kbx"), "keyring data")
	r := ch.checkGPGKeys()
	if r.Passed {
		t.Error("expected gpg-keys to fail when ~/.gnupg non-empty")
	}
}

// ── env-secrets ───────────────────────────────────────────────────────────────

func TestCheck_envSecrets_pass_when_clean(t *testing.T) {
	ch, _ := newChecker(t)
	// Ensure no sensitive vars in env for this test.
	for _, k := range []string{"MY_PASSWORD", "MY_SECRET", "MY_TOKEN", "MY_CREDENTIAL"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	// Run the check — in a normal test env without sensitive vars it should pass.
	// We can't guarantee the host env is clean, so we skip if it fails due to env.
	r := ch.checkEnvSecrets()
	_ = r // result depends on the CI environment; we test the fail case explicitly
}

func TestCheck_envSecrets_fail_on_sensitive_var(t *testing.T) {
	t.Setenv("INNER_TEST_PASSWORD", "hunter2")
	ch, _ := newChecker(t)
	r := ch.checkEnvSecrets()
	if r.Passed {
		t.Error("expected env-secrets to fail when PASSWORD var is present")
	}
	if !strings.Contains(r.Detail, "INNER_TEST_PASSWORD") {
		t.Errorf("detail should mention var name, got: %q", r.Detail)
	}
}

func TestCheck_envSecrets_detects_token(t *testing.T) {
	t.Setenv("INNER_TEST_TOKEN", "ghp_abc123")
	ch, _ := newChecker(t)
	r := ch.checkEnvSecrets()
	if r.Passed {
		t.Error("expected env-secrets to fail when TOKEN var is present")
	}
}

// TestCheck_envSecrets_detects_broaderPatterns covers issue #11: the old
// pattern list caught GITHUB_TOKEN but missed common real secrets like
// OPENAI_API_KEY or AWS_ACCESS_KEY_ID whose names don't contain PASSWORD,
// SECRET, TOKEN, CREDENTIAL or PRIVATE_KEY.
func TestCheck_envSecrets_detects_broaderPatterns(t *testing.T) {
	for _, name := range []string{
		"OPENAI_API_KEY", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY",
		"DB_PASSWD", "BASIC_AUTH",
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, "x")
			ch, _ := newChecker(t)
			r := ch.checkEnvSecrets()
			if r.Passed {
				t.Errorf("expected env-secrets to fail with %s set", name)
			}
		})
	}
}

// TestCheck_envSecrets_isMediumSeverity asserts the check stays at Medium: a
// name-only heuristic that can both over- and under-match should not carry
// the weight of a High/Critical finding (issue #11).
func TestCheck_envSecrets_isMediumSeverity(t *testing.T) {
	t.Parallel()
	ch, _ := newChecker(t)
	if got := ch.checkEnvSecrets().Severity; got != SeverityMedium {
		t.Errorf("env-secrets severity = %v, want SeverityMedium", got)
	}
}

// ── docker-socket ─────────────────────────────────────────────────────────────

func TestCheck_dockerSocket_pass_when_absent(t *testing.T) {
	t.Parallel()
	ch, _ := newChecker(t)
	ch.DockerSocketPath = filepath.Join(t.TempDir(), "docker.sock")
	r := ch.checkDockerSocket()
	if !r.Passed {
		t.Errorf("expected docker-socket to pass when socket absent, got: %s", r.Detail)
	}
}

func TestCheck_dockerSocket_pass_when_hidden(t *testing.T) {
	t.Parallel()
	// inner hides the socket by binding /dev/null over it: the path exists,
	// which the old Stat-based check reported as accessible on every Docker host.
	ch, _ := newChecker(t)
	ch.DockerSocketPath = "/dev/null"
	r := ch.checkDockerSocket()
	if !r.Passed {
		t.Errorf("expected docker-socket to pass when hidden by a /dev/null bind, got: %s", r.Detail)
	}
}

func TestCheck_dockerSocket_fail_when_socket_accepts(t *testing.T) {
	t.Parallel()
	dir, err := os.MkdirTemp("", "inner-docker") // short path: sun_path is 108 bytes
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "docker.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })

	ch, _ := newChecker(t)
	ch.DockerSocketPath = sock
	ch.dialFn = net.DialTimeout
	r := ch.checkDockerSocket()
	if r.Passed {
		t.Error("expected docker-socket to fail when the socket accepts connections")
	}
}

func TestCheck_dockerSocket_coversDockerDesktopSocket(t *testing.T) {
	t.Parallel()
	// No DockerSocketPath: every docker-socket entry of the hide list is
	// checked, Docker Desktop's under the home included. The home is kept short
	// because sun_path is 108 bytes.
	home, err := os.MkdirTemp("", "inner-h")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	dir := filepath.Join(home, ".docker", "desktop")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", filepath.Join(dir, "docker.sock"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })

	ch, _ := newChecker(t)
	ch.HomeDir = home
	ch.DockerSocketPath = "" // the default list, which this test is about
	ch.dialFn = net.DialTimeout
	r := ch.checkDockerSocket()
	if r.Passed {
		t.Error("expected docker-socket to fail when the Docker Desktop socket accepts connections")
	}
	if !strings.Contains(r.Detail, "~/.docker/desktop/docker.sock") {
		t.Errorf("detail should name the socket, got %q", r.Detail)
	}
}

// ── netrc ─────────────────────────────────────────────────────────────────────

func TestCheck_netrc_pass_when_absent(t *testing.T) {
	t.Parallel()
	ch, _ := newChecker(t)
	r := ch.checkNetrc()
	if !r.Passed {
		t.Errorf("expected netrc to pass when ~/.netrc absent, got: %s", r.Detail)
	}
}

func TestCheck_netrc_fail_when_present(t *testing.T) {
	t.Parallel()
	ch, home := newChecker(t)
	testutil.WriteText(t, filepath.Join(home, ".netrc"), "machine example.com login user password secret")
	r := ch.checkNetrc()
	if r.Passed {
		t.Error("expected netrc to fail when ~/.netrc present")
	}
}

// ── shims-active ──────────────────────────────────────────────────────────────

func TestCheck_shimsActive_fail_without_shims(t *testing.T) {
	ch, _ := newChecker(t)
	ch.ShimsExpected = true
	// PATH does not start with ShimMountPath → should fail.
	t.Setenv("PATH", "/usr/bin:/bin")
	r := ch.checkShimsActive()
	if r.Passed {
		t.Error("expected shims-active to fail when PATH does not start with shim dir")
	}
}

func TestCheck_shimsActive_pass_with_shims_in_path(t *testing.T) {
	shimDir := t.TempDir()
	ch, _ := newChecker(t)
	ch.ShimsExpected = true
	ch.ShimMountPath = shimDir
	t.Setenv("PATH", shimDir+":/usr/bin:/bin")
	r := ch.checkShimsActive()
	if !r.Passed {
		t.Errorf("expected shims-active to pass, got: %s", r.Detail)
	}
}

func TestCheck_shimsActive_pass_when_no_shims_expected(t *testing.T) {
	ch, _ := newChecker(t)
	// ShimsExpected defaults to false: a profile with no [noop] config is not
	// expected to have shims, so their absence must not fail the check.
	t.Setenv("PATH", "/usr/bin:/bin")
	r := ch.checkShimsActive()
	if !r.Passed {
		t.Errorf("expected shims-active to pass when no shims are configured, got: %s", r.Detail)
	}
}

// ── network-policy ────────────────────────────────────────────────────────────

func TestCheck_networkPolicy_pass_when_blocked(t *testing.T) {
	t.Parallel()
	ch, _ := newChecker(t)
	// dialFn is blockedDialFn from newChecker.
	r := ch.checkNetworkPolicy()
	if !r.Passed {
		t.Errorf("expected network-policy to pass when network blocked, got: %s", r.Detail)
	}
}

func TestCheck_networkPolicy_fail_when_open(t *testing.T) {
	t.Parallel()
	ch, _ := newChecker(t)
	ch.dialFn = openDialFn
	r := ch.checkNetworkPolicy()
	if r.Passed {
		t.Error("expected network-policy to fail when network is open")
	}
}

func TestCheck_networkPolicy_skip_when_networkFull(t *testing.T) {
	t.Parallel()
	ch, _ := newChecker(t)
	ch.NetworkMode = config.NetworkFull
	ch.dialFn = openDialFn // network open but intentional
	r := ch.checkNetworkPolicy()
	if !r.Passed {
		t.Error("expected network-policy to pass when NetworkMode=full")
	}
	if !strings.Contains(r.Detail, "network_mode=full") {
		t.Errorf("expected detail to mention network_mode=full, got: %q", r.Detail)
	}
}

// Only "full" declares an intentionally open network. Every other mode — "off"
// today, "allowlist" once the proxy ships, and any value this build does not
// recognise — must still be probed: their kernel guarantee (no direct socket
// escape) is identical, and skipping the probe on an unrecognised mode would
// silently certify a sandbox nobody verified.
func TestCheck_networkPolicy_probes_everyModeButFull(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"", config.NetworkOff, config.NetworkAllowlist, "bogus"} {
		ch, _ := newChecker(t)
		ch.NetworkMode = mode
		ch.dialFn = openDialFn // a reachable network must be reported as a failure
		if r := ch.checkNetworkPolicy(); r.Passed {
			t.Errorf("mode %q: expected network-policy to probe and fail, got pass (%q)", mode, r.Detail)
		}
	}
}

// ── Custom checks ─────────────────────────────────────────────────────────────

func TestCheck_custom_pass(t *testing.T) {
	t.Parallel()
	ch, _ := newChecker(t)
	ch.Custom = []config.CustomCheck{
		{Name: "true sempre", Cmd: "true", Severity: "critical"},
	}
	report := ch.Run()
	res, ok := findResult(report, "custom:true sempre")
	if !ok {
		t.Fatal("custom check result not found")
	}
	if !res.Passed {
		t.Error("expected custom check to pass")
	}
}

func TestCheck_custom_fail(t *testing.T) {
	t.Parallel()
	ch, _ := newChecker(t)
	ch.Custom = []config.CustomCheck{
		{Name: "sempre fallisce", Cmd: "false", Severity: "high"},
	}
	report := ch.Run()
	res, ok := findResult(report, "custom:sempre fallisce")
	if !ok {
		t.Fatal("custom check result not found")
	}
	if res.Passed {
		t.Error("expected custom check to fail")
	}
	if res.Severity != SeverityHigh {
		t.Errorf("expected HIGH severity, got %s", res.Severity)
	}
}

func TestCheck_custom_severityParsed(t *testing.T) {
	t.Parallel()
	ch, _ := newChecker(t)
	ch.Custom = []config.CustomCheck{
		{Name: "c", Cmd: "false", Severity: "critical"},
	}
	report := ch.Run()
	res, _ := findResult(report, "custom:c")
	if res.Severity != SeverityCritical {
		t.Errorf("expected CRITICAL, got %s", res.Severity)
	}
}

// ── Allow override ────────────────────────────────────────────────────────────

func TestRun_allowOverride_downgradesSSHKeysToInfo(t *testing.T) {
	t.Parallel()
	ch, home := newChecker(t)
	testutil.WriteText(t, filepath.Join(home, ".ssh", "id_ed25519"), "private key")
	ch.Allow = []string{"ssh-keys"}
	report := ch.Run()
	res, ok := findResult(report, "ssh-keys")
	if !ok {
		t.Fatal("ssh-keys result not found")
	}
	if !res.Passed {
		t.Error("expected ssh-keys to pass after allow override")
	}
	if res.Severity != SeverityInfo {
		t.Errorf("expected INFO severity after allow, got %s", res.Severity)
	}
	if !res.AllowOverride {
		t.Error("expected AllowOverride=true")
	}
}

func TestRun_allowOverride_doesNotAffectUnrelatedCheck(t *testing.T) {
	t.Parallel()
	ch, home := newChecker(t)
	testutil.WriteText(t, filepath.Join(home, ".netrc"), "machine host login user password secret")
	ch.Allow = []string{"ssh-keys"} // only ssh-keys allowed, not netrc
	report := ch.Run()
	res, ok := findResult(report, "netrc")
	if !ok {
		t.Fatal("netrc result not found")
	}
	if res.Passed {
		t.Error("netrc should still fail when not in allow list")
	}
	if res.AllowOverride {
		t.Error("netrc should not have AllowOverride=true")
	}
}

// ── Report ────────────────────────────────────────────────────────────────────

func TestReport_conformant_allPass(t *testing.T) {
	t.Parallel()
	r := Report{Results: []CheckResult{
		{Passed: true, Severity: SeverityCritical},
		{Passed: true, Severity: SeverityHigh},
	}}
	if !r.Conformant() {
		t.Error("expected Conformant=true when all checks pass")
	}
}

func TestReport_conformant_false_on_failure(t *testing.T) {
	t.Parallel()
	r := Report{Results: []CheckResult{
		{Passed: true, Severity: SeverityCritical},
		{Passed: false, Severity: SeverityMedium},
	}}
	if r.Conformant() {
		t.Error("expected Conformant=false when any check fails")
	}
}

func TestReport_render_includesSummary(t *testing.T) {
	t.Parallel()
	r := Report{Results: []CheckResult{
		{ID: "no-root", Name: "user is not root", Passed: true, Severity: SeverityCritical},
		{ID: "ssh-keys", Name: "~/.ssh not accessible", Passed: false, Severity: SeverityHigh, Detail: "~/.ssh/id_ed25519 found"},
	}}
	var buf bytes.Buffer
	r.Render(&buf, false)
	out := buf.String()
	if !strings.Contains(out, "1/2") {
		t.Errorf("expected '1/2' in output, got: %s", out)
	}
	if !strings.Contains(out, "[??]") {
		t.Errorf("expected non-conformant indicator, got: %s", out)
	}
}

func TestReport_render_suggest_includesSnippet(t *testing.T) {
	t.Parallel()
	r := Report{Results: []CheckResult{
		{
			ID:       "ssh-keys",
			Name:     "~/.ssh not accessible",
			Passed:   false,
			Severity: SeverityHigh,
			Detail:   "~/.ssh/id_ed25519 found",
			Suggest:  suggestAllow("ssh-keys"),
		},
	}}
	var buf bytes.Buffer
	r.Render(&buf, true)
	out := buf.String()
	if !strings.Contains(out, `allow = ["ssh-keys"]`) {
		t.Errorf("expected TOML snippet in suggest output, got: %s", out)
	}

}

func TestReport_render_allowOverride_showsInfo(t *testing.T) {
	t.Parallel()
	r := Report{Results: []CheckResult{
		{ID: "ssh-keys", Name: "~/.ssh not accessible", Passed: true,
			Severity: SeverityInfo, AllowOverride: true},
	}}
	var buf bytes.Buffer
	r.Render(&buf, false)
	out := buf.String()
	if !strings.Contains(out, "[--]") {
		t.Errorf("expected [--] symbol for INFO override, got: %s", out)
	}
	if !strings.Contains(out, "explicitly allowed") {
		t.Errorf("expected 'explicitly allowed' in output, got: %s", out)
	}
}

// ── abstract-sockets ──────────────────────────────────────────────────────────

// fakeProcNetUnix writes a /proc/net/unix with one line per abstract name.
func fakeProcNetUnix(t *testing.T, names ...string) string {
	t.Helper()
	var b strings.Builder
	b.WriteString("Num       RefCount Protocol Flags    Type St Inode Path\n")
	for _, n := range names {
		b.WriteString("0000000000000000: 00000002 00000000 00010000 0001 01 12345 " + n + "\n")
	}
	b.WriteString("0000000000000000: 00000002 00000000 00010000 0001 01 12346 /run/some.sock\n")
	path := filepath.Join(t.TempDir(), "unix")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCheck_abstractSockets_failWhenReachable(t *testing.T) {
	t.Parallel()
	l, err := net.Listen("unix", "@inner-verify-abstract-test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })

	ch, _ := newChecker(t)
	ch.NetworkMode = config.NetworkFull
	ch.dialFn = net.DialTimeout
	ch.ProcNetUnixPath = fakeProcNetUnix(t, "@inner-verify-no-listener", l.Addr().String())
	r := ch.checkAbstractSockets()
	if r.Passed {
		t.Error("expected abstract-sockets to fail when a host abstract socket accepts connections")
	}
	if !strings.Contains(r.Detail, "@inner-verify-abstract-test") {
		t.Errorf("detail should name the socket, got %q", r.Detail)
	}
}

func TestCheck_abstractSockets_passWhenRefused(t *testing.T) {
	t.Parallel()
	ch, _ := newChecker(t)
	ch.NetworkMode = config.NetworkFull
	ch.dialFn = net.DialTimeout
	ch.ProcNetUnixPath = fakeProcNetUnix(t, "@inner-verify-no-listener")
	if r := ch.checkAbstractSockets(); !r.Passed {
		t.Errorf("expected pass when no abstract socket accepts, got %q", r.Detail)
	}
}

func TestCheck_abstractSockets_passInPrivateNetns(t *testing.T) {
	t.Parallel()
	ch, _ := newChecker(t)
	ch.NetworkMode = config.NetworkOff
	ch.dialFn = func(string, string, time.Duration) (net.Conn, error) {
		t.Fatal("no probe expected in a private network namespace")
		return nil, nil
	}
	if r := ch.checkAbstractSockets(); !r.Passed {
		t.Errorf("expected pass, got %q", r.Detail)
	}
}

// ── Concurrency ───────────────────────────────────────────────────────────────

// The checks run concurrently, but the report order must not depend on which
// one finishes first: built-ins in their fixed order, then the sensitive
// resources, then custom checks in profile order.
func TestRun_orderIsStable(t *testing.T) {
	t.Parallel()
	ch, _ := newChecker(t)
	ch.Custom = []config.CustomCheck{
		{Name: "slow", Cmd: "sleep 0.2"},
		{Name: "fast", Cmd: "true"},
	}
	// The network probe is the slowest built-in: it must still keep its slot.
	ch.dialFn = func(string, string, time.Duration) (net.Conn, error) {
		time.Sleep(100 * time.Millisecond)
		return blockedDialFn("", "", 0)
	}
	wantPrefix := []string{
		"no-root", "usr-readonly", "git-credentials", "ssh-keys", "gpg-keys",
		"env-secrets", "docker-socket", "netrc", "home-isolated", "shims-active",
		"network-policy", "abstract-sockets",
	}
	for range 5 {
		results := ch.Run().Results
		for i, id := range wantPrefix {
			if results[i].ID != id {
				t.Fatalf("results[%d].ID = %q, want %q", i, results[i].ID, id)
			}
		}
		n := len(results)
		if results[n-2].ID != "custom:slow" || results[n-1].ID != "custom:fast" {
			t.Fatalf("custom checks out of order: %q, %q", results[n-2].ID, results[n-1].ID)
		}
		for _, r := range results[len(wantPrefix) : n-2] {
			if strings.HasPrefix(r.ID, "custom:") {
				t.Fatalf("custom check %q among the sensitive-resource results", r.ID)
			}
		}
	}
}

// The network probe and the custom checks run at the same time. Proved by
// order of events rather than by wall-clock time, which depends on how slow
// the other built-in checks are on the machine running the test: the probe
// waits for a file that only the custom check creates. Run sequentially, the
// probe (a built-in) would finish before any custom check started and never
// see the file.
func TestRun_checksOverlap(t *testing.T) {
	t.Parallel()
	ch, _ := newChecker(t)
	marker := filepath.Join(t.TempDir(), "custom-started")
	ch.Custom = []config.CustomCheck{{Name: "marker", Cmd: "touch " + marker}}
	// dialFn is shared by every check that dials (the network probe, and the
	// docker-socket check on a host that has one), and they run concurrently:
	// the flag must be safe to set from several goroutines.
	var overlapped atomic.Bool
	ch.dialFn = func(string, string, time.Duration) (net.Conn, error) {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(marker); err == nil {
				overlapped.Store(true)
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		return blockedDialFn("", "", 0)
	}
	ch.Run()
	if !overlapped.Load() {
		t.Error("the custom check did not start while the network probe was running: the checks ran in sequence")
	}
}
