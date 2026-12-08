package main

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/enr/inner/internal/version"
)

func TestSplitArgs(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"   ", nil},
		{"run -p claude", []string{"run", "-p", "claude"}},
		{"run   -p   claude", []string{"run", "-p", "claude"}},
		{`run --arg "fix the bug"`, []string{"run", "--arg", "fix the bug"}},
		{`run --arg 'fix the bug'`, []string{"run", "--arg", "fix the bug"}},
		{`echo "a b" c`, []string{"echo", "a b", "c"}},
		{`a\ b`, []string{"a b"}},
		{`--msg "he said \"hi\""`, []string{"--msg", `he said "hi"`}},
		{`'single '"double"`, []string{"single double"}},
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			got := splitArgs(c.in)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("splitArgs(%q) = %#v, want %#v", c.in, got, c.want)
			}
		})
	}
}

func TestAliasArgs(t *testing.T) {
	app, _ := newTestApp(t)
	root := buildRootCmd(app)
	aliases := map[string]string{
		"d":       `run -p dev --arg "fix it"`,
		"version": "run -p shadow", // collides with a built-in
		"blank":   "   ",
	}
	cases := []struct {
		name   string
		args   []string
		want   []string
		wantOK bool
	}{
		{"alias expanded, trailing args kept", []string{"d", "--dry-run"}, []string{"run", "-p", "dev", "--arg", "fix it", "--dry-run"}, true},
		{"alias alone", []string{"d"}, []string{"run", "-p", "dev", "--arg", "fix it"}, true},
		{"built-in never shadowed", []string{"version"}, nil, false},
		{"flag is not an alias name", []string{"-d"}, nil, false},
		{"unknown name", []string{"nope"}, nil, false},
		{"blank expansion ignored", []string{"blank"}, nil, false},
		{"no args", nil, nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := aliasArgs(root, aliases, tc.args)
			if ok != tc.wantOK || !reflect.DeepEqual(got, tc.want) {
				t.Errorf("aliasArgs(%q) = %#v, %v; want %#v, %v", tc.args, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

func TestAliasArgs_noAliasesConfigured_returnsFalse(t *testing.T) {
	app, _ := newTestApp(t)
	if got, ok := aliasArgs(buildRootCmd(app), nil, []string{"d"}); ok {
		t.Errorf("aliasArgs with no aliases = %#v, true; want nil, false", got)
	}
}

func TestVersionCmd_printsBuildMetadata(t *testing.T) {
	prev := [3]string{version.Version, version.GitCommit, version.BuildTime}
	version.Version, version.GitCommit, version.BuildTime = "1.2.3", "abc1234", "2026-01-02T03:04:05Z"
	t.Cleanup(func() { version.Version, version.GitCommit, version.BuildTime = prev[0], prev[1], prev[2] })
	app, _ := newTestApp(t)
	root := buildRootCmd(app)
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs([]string{"version"})

	if err := root.Execute(); err != nil {
		t.Fatalf("version: %v", err)
	}

	if want := "inner 1.2.3 (git: abc1234, built: 2026-01-02T03:04:05Z)\n"; out.String() != want {
		t.Errorf("output = %q, want %q", out.String(), want)
	}
}
