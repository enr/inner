package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Exact-boundary tests: each limit is checked on both sides of the threshold,
// with "now" pinned through clock so nothing races the wall clock.

// withClock pins clock to now for the duration of the test.
func withClock(t *testing.T, now time.Time) {
	t.Helper()
	prev := clock
	clock = func() time.Time { return now }
	t.Cleanup(func() { clock = prev })
}

var fixedNow = time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

func writeCreds(t *testing.T, expiresAtSeconds int64) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), ".credentials.json")
	if err := os.WriteFile(path, fmt.Appendf(nil, `{"expires_at":%d}`, expiresAtSeconds), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestClaudeTokenExpired_boundary(t *testing.T) {
	withClock(t, fixedNow)
	cases := []struct {
		name      string
		expiresAt int64
		want      bool
	}{
		{"expires this very second: expired", fixedNow.Unix(), true},
		{"expired one second ago", fixedNow.Unix() - 1, true},
		{"expires in one second: still valid", fixedNow.Unix() + 1, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := claudeTokenExpired(writeCreds(t, tc.expiresAt))
			if err != nil || got != tc.want {
				t.Errorf("claudeTokenExpired = %v, %v; want %v, nil", got, err, tc.want)
			}
		})
	}
}

func TestClaudeTokenExpiresWithin_boundary(t *testing.T) {
	withClock(t, fixedNow)
	const window = 30 * time.Minute
	cases := []struct {
		name      string
		expiresAt int64
		want      bool
	}{
		{"expiry exactly at the window edge: outside", fixedNow.Add(window).Unix(), false},
		{"expiry one second inside the window", fixedNow.Add(window).Unix() - 1, true},
		{"already expired: inside", fixedNow.Unix() - 1, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := claudeTokenExpiresWithin(writeCreds(t, tc.expiresAt), window); got != tc.want {
				t.Errorf("claudeTokenExpiresWithin = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestLogClean_retentionBoundary(t *testing.T) {
	withClock(t, fixedNow)
	app, dir := newTestApp(t)
	logsDir := filepath.Join(dir, "logs")
	cutoff := fixedNow.AddDate(0, 0, -30)
	writeLogFile(t, logsDir, "at-cutoff", cutoff, "x")
	writeLogFile(t, logsDir, "before-cutoff", cutoff.Add(-time.Second), "x")

	if err := app.logClean(&bytes.Buffer{}, 30, false); err != nil {
		t.Fatalf("logClean: %v", err)
	}

	if _, err := os.Stat(filepath.Join(logsDir, "at-cutoff.log")); err != nil {
		t.Errorf("a log exactly at the cutoff must be kept: %v", err)
	}
	if _, err := os.Stat(filepath.Join(logsDir, "before-cutoff.log")); !os.IsNotExist(err) {
		t.Errorf("a log one second older than the cutoff must be deleted, stat err = %v", err)
	}
}

func writeSizedFile(t *testing.T, size int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "args.md")
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), size), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadArgsFile_maxSizeBoundary(t *testing.T) {
	cases := []struct {
		name    string
		size    int
		wantErr bool
	}{
		{"exactly the limit: accepted", argsFileMaxSize, false},
		{"one byte over: refused", argsFileMaxSize + 1, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := loadArgsFile(&bytes.Buffer{}, writeSizedFile(t, tc.size))
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "too large") {
					t.Fatalf("err = %v, want a too-large error", err)
				}
				return
			}
			if err != nil || len(got) != tc.size {
				t.Fatalf("loadArgsFile = %d bytes, %v; want %d bytes, nil", len(got), err, tc.size)
			}
		})
	}
}

func TestLoadArgsFile_warnSizeBoundary(t *testing.T) {
	cases := []struct {
		name     string
		size     int
		wantWarn bool
	}{
		{"exactly the warning size: silent", argsFileWarnSize, false},
		{"one byte over: warns", argsFileWarnSize + 1, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var w bytes.Buffer
			if _, err := loadArgsFile(&w, writeSizedFile(t, tc.size)); err != nil {
				t.Fatalf("loadArgsFile: %v", err)
			}
			if gotWarn := strings.Contains(w.String(), "is large"); gotWarn != tc.wantWarn {
				t.Errorf("warned = %v, want %v (output %q)", gotWarn, tc.wantWarn, w.String())
			}
		})
	}
}
