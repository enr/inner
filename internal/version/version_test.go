package version

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// semver matches MAJOR.MINOR.PATCH with an optional pre-release suffix
// (e.g. 0.17.0-SNAPSHOT), the format .sdlc/build injects from VERSION.
var semver = regexp.MustCompile(`^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$`)

func TestVersionFile_isSemver(t *testing.T) {
	data, err := os.ReadFile("../../VERSION")
	if err != nil {
		t.Fatalf("reading VERSION: %v", err)
	}
	if v := strings.TrimSpace(string(data)); !semver.MatchString(v) {
		t.Errorf("VERSION = %q, want MAJOR.MINOR.PATCH[-PRERELEASE]", v)
	}
}

// Without -ldflags the variables keep recognisable placeholders, so a binary
// built with plain `go build` is never mistaken for a release.
func TestDefaults_withoutLdflags_arePlaceholders(t *testing.T) {
	if Version != "dev" || BuildTime != "unknown" || GitCommit != "unknown" {
		t.Errorf("defaults = (%q, %q, %q), want (dev, unknown, unknown)", Version, BuildTime, GitCommit)
	}
}
