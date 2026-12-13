package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// TestEverythingDocumented fails when a manifest field, a kind or a command
// has no description or example. Fix it in the Go source, not in site/.
func TestEverythingDocumented(t *testing.T) {
	if err := run("", "../../pkg/resource", true); err != nil {
		t.Fatal(err)
	}
}

// TestGeneratedUpToDate fails when site/ is older than the code.
// Fix: make docs (go run ./tools/docgen) and commit the result.
func TestGeneratedUpToDate(t *testing.T) {
	tmp := t.TempDir()
	if err := run(tmp, "../../pkg/resource", false); err != nil {
		t.Fatal(err)
	}
	dirs := append([]string{"static/schema", "src/data"}, generatedDirs...)
	for _, d := range dirs {
		want := map[string][]byte{}
		readDir(t, filepath.Join(tmp, d), want)
		got := map[string][]byte{}
		readDir(t, filepath.Join("../../site", d), got)
		for name, w := range want {
			if g, ok := got[name]; !ok || !bytes.Equal(g, w) {
				t.Errorf("site/%s/%s is stale: run make docs", d, name)
			}
		}
		for name := range got {
			if _, ok := want[name]; !ok {
				t.Errorf("site/%s/%s is no longer generated: run make docs", d, name)
			}
		}
	}
}

func readDir(t *testing.T, dir string, out map[string][]byte) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("reading %s: %v", dir, err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue // per-release schema copies (static/schema/vX.Y) are not generated
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = data
	}
}
