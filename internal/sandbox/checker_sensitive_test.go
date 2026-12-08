package sandbox

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/enr/inner/internal/config"
	"github.com/enr/inner/internal/testutil"
)

// noSuchUID points the /run/user/<uid> entries of the hide list at a runtime
// directory that exists on no host, so the tests do not depend on whether the
// machine running them has a session bus or a gpg-agent.
const noSuchUID = "4294967294"

// TestMain clears the host variables that relocate sensitive resources: with
// them set, SensitiveResources follows the developer's own session — e.g.
// SSH_AUTH_SOCK=/run/user/1000/gcr/ssh from gnome-keyring, a live socket — and
// checks that expect a clean host fail for reasons the test did not plant.
func TestMain(m *testing.M) {
	for _, name := range config.RelocationEnvVars() {
		os.Unsetenv(name) //nolint:errcheck
	}
	os.Exit(m.Run())
}

func resultByID(results []CheckResult, id string) (CheckResult, bool) {
	for _, r := range results {
		if r.ID == id {
			return r, true
		}
	}
	return CheckResult{}, false
}

// A home where nothing was planted looks exactly like a correctly hidden one:
// every derived check passes.
func TestCheckSensitiveResources_passOnEmptyHome(t *testing.T) {
	t.Parallel()
	c := &Checker{HomeDir: t.TempDir(), UID: noSuchUID}
	for _, r := range c.checkSensitiveResources() {
		if !r.Passed {
			t.Errorf("check %q failed on an empty home: %s", r.ID, r.Detail)
		}
	}
}

// The planted-secret case: a readable ~/.config/gh/hosts.yml (a path the old
// hide list did not know about) must be reported.
func TestCheckSensitiveResources_failOnPlantedSecret(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	ghDir := filepath.Join(home, ".config", "gh")
	if err := os.MkdirAll(ghDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ghDir, "hosts.yml"), []byte("oauth_token: ghp_planted\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	c := &Checker{HomeDir: home}
	r, ok := resultByID(c.checkSensitiveResources(), "gh-config")
	if !ok {
		t.Fatal("no gh-config check produced")
	}
	if r.Passed {
		t.Fatal("gh-config passed while ~/.config/gh/hosts.yml is readable")
	}
	if !strings.Contains(r.Detail, "~/.config/gh") {
		t.Errorf("detail %q should name the exposed path relative to home", r.Detail)
	}
	if r.Severity != SeverityHigh {
		t.Errorf("gh-config severity = %v, want HIGH (it is a credential)", r.Severity)
	}
}

// A multi-path key fails on any of its paths, and one key yields one result.
func TestCheckSensitiveResources_multiPathKey(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	chromium := filepath.Join(home, ".config", "chromium", "Default")
	if err := os.MkdirAll(chromium, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chromium, "Cookies"), []byte("planted"), 0o600); err != nil {
		t.Fatal(err)
	}

	results := (&Checker{HomeDir: home}).checkSensitiveResources()
	count := 0
	for _, r := range results {
		if r.ID == "browser-profiles" {
			count++
			if r.Passed {
				t.Error("browser-profiles passed while ~/.config/chromium is populated")
			}
		}
	}
	if count != 1 {
		t.Errorf("browser-profiles produced %d results, want exactly 1", count)
	}
}

// An empty directory is what a tmpfs hide looks like from inside the sandbox:
// it must not be reported as exposed.
func TestCheckSensitiveResources_emptyDirIsHidden(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".terraform.d"), 0o700); err != nil {
		t.Fatal(err)
	}
	// A /dev/null bind shows up as an existing, zero-length file.
	if err := os.WriteFile(filepath.Join(home, ".pgpass"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	results := (&Checker{HomeDir: home}).checkSensitiveResources()
	for _, id := range []string{"terraform-credentials", "pgpass"} {
		r, ok := resultByID(results, id)
		if !ok {
			t.Fatalf("no %s check produced", id)
		}
		if !r.Passed {
			t.Errorf("%s failed on an emptied path: %s", id, r.Detail)
		}
	}
}

// The generic pass must not duplicate the hand-written checks.
func TestCheckSensitiveResources_noOverlapWithDedicatedChecks(t *testing.T) {
	t.Parallel()
	results := (&Checker{HomeDir: t.TempDir()}).checkSensitiveResources()
	for _, r := range results {
		for _, id := range dedicatedResourceKeys {
			if r.ID == id {
				t.Errorf("key %q is checked twice: once by hand, once generically", id)
			}
		}
	}
}

// An explicitly allowed key must be declassified like any other check.
func TestRun_sensitiveResource_declassifiedByAllow(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, ".pgpass"), []byte("host:5432:db:user:pw\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	report := (&Checker{HomeDir: home, Allow: []string{"pgpass"}}).Run()
	r, ok := resultByID(report.Results, "pgpass")
	if !ok {
		t.Fatal("no pgpass check in report")
	}
	if !r.AllowOverride || !r.Passed || r.Severity != SeverityInfo {
		t.Errorf("pgpass = %+v, want passed INFO with AllowOverride", r)
	}
}

// A socket is judged by connect(2), not by size: every socket has size 0, so
// the size test alone would report a live session bus as hidden.
func TestResourceExposed_socket(t *testing.T) {
	t.Parallel()
	dir, err := os.MkdirTemp("", "inner-sock-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "bus")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Skipf("cannot listen on a unix socket here: %v", err)
	}
	c := &Checker{}
	res := config.SensitiveResource{Key: "session-bus", Path: sock}

	if exposed, detail := c.resourceExposed(res); !exposed {
		t.Error("a socket with a live listener must be reported as exposed")
	} else if !strings.Contains(detail, "accepts connections") {
		t.Errorf("detail = %q", detail)
	}

	ln.Close() // Go removes the socket file on Close; recreate a dead one
	if _, err := os.Stat(sock); err == nil {
		if exposed, _ := c.resourceExposed(res); exposed {
			t.Error("a socket nobody listens on must not be reported as exposed")
		}
	}

	// /dev/null is what the isolator binds over a hidden socket.
	if exposed, _ := c.resourceExposed(config.SensitiveResource{Key: "session-bus", Path: os.DevNull}); exposed {
		t.Error("/dev/null (a hidden socket) must not be reported as exposed")
	}
}

func TestCheckSensitiveResources_runtimeKeysAreHighSeverity(t *testing.T) {
	t.Parallel()
	results := (&Checker{HomeDir: t.TempDir(), UID: noSuchUID}).checkSensitiveResources()
	for _, key := range []string{"session-bus", "systemd-user", "ssh-agent", "gpg-agent"} {
		r, ok := resultByID(results, key)
		if !ok {
			t.Errorf("no %s check produced", key)
			continue
		}
		if r.Severity != SeverityHigh {
			t.Errorf("%s severity = %v, want HIGH", key, r.Severity)
		}
	}
}

// ~/.m2/settings.xml is hidden with a <settings/> placeholder, not /dev/null
// (Maven refuses an empty file): verify must read the placeholder as hidden,
// and a real settings file as exposed.
func TestCheckSensitiveResources_mavenPlaceholderIsHidden(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	settings := filepath.Join(home, ".m2", "settings.xml")
	if err := os.MkdirAll(filepath.Dir(settings), 0o700); err != nil {
		t.Fatal(err)
	}

	testutil.WriteFile(t, settings, []byte("<settings/>\n"), 0o444)
	r, _ := resultByID((&Checker{HomeDir: home, UID: noSuchUID}).checkSensitiveResources(), "maven-settings")
	if !r.Passed {
		t.Errorf("the placeholder was reported as exposed: %s", r.Detail)
	}

	if err := os.Chmod(settings, 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.WriteFile(t, settings, []byte("<settings><servers><server><password>x</password></server></servers></settings>"), 0o644)
	r, _ = resultByID((&Checker{HomeDir: home, UID: noSuchUID}).checkSensitiveResources(), "maven-settings")
	if r.Passed {
		t.Error("a real settings.xml was reported as hidden")
	}
}
