package engine

import (
	"os"
	"os/exec"
	"testing"

	"github.com/wasilak/nim/pkg/config"
)

func TestRootNote(t *testing.T) {
	tests := []struct {
		name        string
		branch, def string
		dirty       bool
		want        string
	}{
		{"default branch, clean", "main", "main", false, ""},
		{"unknown default: main", "main", "", false, ""},
		{"unknown default: master", "master", "", false, ""},
		{"default branch, dirty", "main", "main", true, "branch main, dirty"},
		{"other branch", "feature-x", "main", false, "branch feature-x"},
		{"other branch, dirty", "feature-x", "main", true, "branch feature-x, dirty"},
		{"remote default is not main", "develop", "develop", false, ""},
		{"main when default is develop", "main", "develop", false, "branch main"},
		{"unknown default: other branch", "feature-x", "", false, "branch feature-x"},
		{"detached", "HEAD", "main", false, "detached HEAD"},
		{"no branch", "", "main", true, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := RootNote(tt.branch, tt.def, tt.dirty); got != tt.want {
				t.Errorf("RootNote(%q, %q, %v) = %q, want %q", tt.branch, tt.def, tt.dirty, got, tt.want)
			}
		})
	}
}

// rootNote reads a real repository; any git problem gives "".
func TestEngineRootNote(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir := t.TempDir()
	e := &Engine{Config: &config.Config{DotfilesRoot: dir}}

	if got := e.rootNote(t.Context()); got != "" {
		t.Errorf("not a repository: note = %q, want empty", got)
	}
	git := func(args ...string) {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "--quiet", "-b", "main")
	if got := e.rootNote(t.Context()); got != "" {
		t.Errorf("no commits: note = %q, want empty", got)
	}
	if err := os.WriteFile(dir+"/a", []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "-A")
	git("commit", "--quiet", "-m", "one")
	if got := e.rootNote(t.Context()); got != "" {
		t.Errorf("clean main: note = %q, want empty", got)
	}
	git("checkout", "--quiet", "-b", "feature-x")
	if got := e.rootNote(t.Context()); got != "branch feature-x" {
		t.Errorf("feature branch: note = %q", got)
	}
	if err := os.WriteFile(dir+"/b", []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := e.rootNote(t.Context()); got != "branch feature-x, dirty" {
		t.Errorf("dirty feature branch: note = %q", got)
	}
}
