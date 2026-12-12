package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/wasilak/nim/pkg/targetindex"
)

func testIndex() *targetindex.Index {
	return &targetindex.Index{Entries: []targetindex.Entry{
		{ID: "HomeBrewPackages/cli[fd]", Kind: "HomeBrewPackages", Group: "cli", Item: "fd", Status: targetindex.StatusInSync, Origin: "/d/brew.yaml:4"},
		{ID: "HomeBrewPackages/cli[ripgrep]", Kind: "HomeBrewPackages", Group: "cli", Item: "ripgrep", Status: targetindex.StatusDrifted, Origin: "/d/brew.yaml:4"},
		{ID: "HomeBrewTaps/taps[stigoleg/homebrew-tap]", Kind: "HomeBrewTaps", Group: "taps", Item: "stigoleg/homebrew-tap", Status: targetindex.StatusPending},
		{ID: "ManagedFile/zsh[/Users/me/.zshrc]", Kind: "ManagedFile", Group: "zsh", Item: "/Users/me/.zshrc", Status: targetindex.StatusDrifted, Origin: "/d/zsh.yaml:4"},
		{ID: "NpmPackages/old[left-pad]", Kind: "NpmPackages", Group: "old", Item: "left-pad", Status: targetindex.StatusOrphan},
	}}
}

func TestExpandVirtualTargets(t *testing.T) {
	tests := []struct {
		name    string
		in      []string
		want    []string
		wantErr bool
	}{
		{"drifted", []string{"@drifted"}, []string{"HomeBrewPackages/cli[ripgrep]", "ManagedFile/zsh[/Users/me/.zshrc]"}, false},
		{"pending", []string{"@pending"}, []string{"HomeBrewTaps/taps[stigoleg/homebrew-tap]"}, false},
		{"orphan", []string{"@orphan"}, []string{"NpmPackages/old[left-pad]"}, false},
		{"changed", []string{"@CHANGED"}, []string{"HomeBrewPackages/cli[ripgrep]", "HomeBrewTaps/taps[stigoleg/homebrew-tap]", "ManagedFile/zsh[/Users/me/.zshrc]", "NpmPackages/old[left-pad]"}, false},
		{"mixed and dedup", []string{"HomeBrewPackages/cli[ripgrep]", "@drifted"}, []string{"HomeBrewPackages/cli[ripgrep]", "ManagedFile/zsh[/Users/me/.zshrc]"}, false},
		{"unknown", []string{"@nope"}, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := expandVirtualTargets(tt.in, testIndex())
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v", err)
			}
			if strings.Join(got, "|") != strings.Join(tt.want, "|") {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestTargetCompletions(t *testing.T) {
	tests := []struct {
		name        string
		toComplete  string
		withVirtual bool
		want        []string
		noSpace     bool
	}{
		{"empty lists virtual then kinds", "", true, []string{
			"@changed\t4 items (from last plan)", "@drifted\t2 items (from last plan)", "@pending\t1 items (from last plan)", "@orphan\t1 items (from last plan)",
			"HomeBrewPackages/\t2 items", "HomeBrewTaps/\t1 items", "ManagedFile/\t1 items", "NpmPackages/\t1 items",
		}, true},
		{"virtual prefix", "@d", true, []string{"@drifted\t2 items (from last plan)"}, false},
		{"no virtual for ids", "", false, []string{"HomeBrewPackages/\t2 items", "HomeBrewTaps/\t1 items", "ManagedFile/\t1 items", "NpmPackages/\t1 items"}, true},
		{"kind prefix case-insensitive", "homebrewp", true, []string{"HomeBrewPackages/\t2 items"}, true},
		{"groups", "HomeBrewPackages/", true, []string{"HomeBrewPackages/cli\t2 items"}, true},
		{"complete group lists items", "homebrewpackages/cli", true, []string{
			"HomeBrewPackages/cli[fd]\tin-sync · /d/brew.yaml:4", "HomeBrewPackages/cli[ripgrep]\tdrifted · /d/brew.yaml:4",
		}, false},
		{"items", "HomeBrewPackages/cli[r", true, []string{"HomeBrewPackages/cli[ripgrep]\tdrifted · /d/brew.yaml:4"}, false},
		{"item with slash", "HomeBrewTaps/taps[", true, []string{"HomeBrewTaps/taps[stigoleg/homebrew-tap]\tpending"}, false},
		{"path item", "ManagedFile/zsh[", true, []string{"ManagedFile/zsh[/Users/me/.zshrc]\tdrifted · /d/zsh.yaml:4"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, dir := targetCompletions(testIndex(), tt.toComplete, tt.withVirtual)
			if strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
				t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
			if gotNoSpace := dir&cobra.ShellCompDirectiveNoSpace != 0; gotNoSpace != tt.noSpace {
				t.Fatalf("NoSpace = %v, want %v", gotNoSpace, tt.noSpace)
			}
		})
	}
}

// TestCompleteCommand runs the hidden __complete command end to end against a
// temporary dotfiles tree, including a cold and a warm cache.
func TestCompleteCommand(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	t.Setenv("NIM_NAMESPACE", "")
	res := filepath.Join(home, ".config", "nim", "resources")
	if err := os.MkdirAll(res, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(res, "brew.yaml")
	if err := os.WriteFile(manifest, []byte("apiVersion: github.com/wasilak/nim/v1\nkind: HomeBrewPackages\nmetadata:\n  name: cli\nspec:\n  formulae:\n    - name: ripgrep\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	run := func(args ...string) string {
		t.Helper()
		var buf bytes.Buffer
		rootCmd.SetOut(&buf)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs(append([]string{cobra.ShellCompRequestCmd}, args...))
		defer rootCmd.SetArgs(nil)
		if err := rootCmd.Execute(); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}

	for range 2 { // cold, then warm cache
		out := run("apply", "-t", "HomeBrewPackages/cli[")
		if !strings.Contains(out, "HomeBrewPackages/cli[ripgrep]\tunknown · "+manifest+":4") {
			t.Fatalf("completion output:\n%s", out)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "cache", "nim", "targets.json")); err != nil {
		t.Fatalf("cache not written: %v", err)
	}
	out := run("state", "remove", "")
	if !strings.Contains(out, "HomeBrewPackages/") || strings.Contains(out, "@changed") {
		t.Fatalf("state remove completion:\n%s", out)
	}
}

func TestPickTargets(t *testing.T) {
	got, err := pickTargets(t.Context(), []string{"A/b"}, false, "default")
	if err != nil || len(got) != 1 || got[0] != "A/b" {
		t.Fatalf("no picker requested: %v %v", got, err)
	}
	if !pickRequested([]string{"?"}, false) || pickRequested([]string{"A"}, false) || !pickRequested(nil, true) {
		t.Fatal("pickRequested")
	}
	// go test runs without a terminal on stdin.
	if _, err := pickTargets(t.Context(), []string{"?"}, false, "default"); err == nil || !strings.Contains(err.Error(), "needs a terminal") {
		t.Fatalf("want terminal error, got %v", err)
	}
}
