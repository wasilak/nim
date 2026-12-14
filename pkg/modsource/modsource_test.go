package modsource

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wasilak/nim/pkg/versionlock"
)

func TestParseSource(t *testing.T) {
	tests := []struct {
		in      string
		want    Source
		wantErr bool
	}{
		{"git::https://git.example.com/it/m.git//certs", Source{"https://git.example.com/it/m.git", "certs"}, false},
		{"git::https://git.example.com/it/m.git", Source{"https://git.example.com/it/m.git", ""}, false},
		{"git::file:///tmp/repo//a/b", Source{"file:///tmp/repo", "a/b"}, false},
		{"git::git@host:team/m.git//x", Source{"git@host:team/m.git", "x"}, false},
		{"git::https://h/r.git//", Source{"https://h/r.git", ""}, false},
		{"git::https://h/r.git//../escape", Source{}, true},
		{"git::", Source{}, true},
		{"path:x", Source{}, true},
	}
	for _, tt := range tests {
		got, err := ParseSource(tt.in)
		if (err != nil) != tt.wantErr || got != tt.want {
			t.Errorf("ParseSource(%q) = %+v, %v, want %+v (err %v)", tt.in, got, err, tt.want, tt.wantErr)
		}
	}
}

// testRepo is a git repository on disk, used as a file:// remote.
type testRepo struct {
	t   *testing.T
	dir string
}

func newRepo(t *testing.T) *testRepo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	// Ignore the user's git configuration (signing, hooks, templates).
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	r := &testRepo{t: t, dir: t.TempDir()}
	r.git("init", "--quiet", "-b", "main")
	return r
}

func (r *testRepo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", r.dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// commit writes files (path -> content) and commits them; it returns the SHA.
func (r *testRepo) commit(msg string, files map[string]string) string {
	r.t.Helper()
	for p, c := range files {
		full := filepath.Join(r.dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			r.t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
			r.t.Fatal(err)
		}
	}
	r.git("add", "-A")
	r.git("commit", "--quiet", "-m", msg)
	return r.git("rev-parse", "HEAD")
}

func (r *testRepo) source(subdir string) string {
	s := "git::file://" + r.dir
	if subdir != "" {
		s += "//" + subdir
	}
	return s
}

func newResolver(t *testing.T) *Resolver {
	t.Helper()
	return &Resolver{
		Ctx:      t.Context(),
		CacheDir: filepath.Join(t.TempDir(), "modules"),
		LockPath: filepath.Join(t.TempDir(), versionlock.FileName),
		Now:      func() time.Time { return time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC) },
	}
}

func lockOf(t *testing.T, r *Resolver, module string) versionlock.ModuleLock {
	t.Helper()
	f, _, err := versionlock.Load(r.LockPath)
	if err != nil {
		t.Fatal(err)
	}
	return f.Modules[module]
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestResolveGitFirstRunWritesLock(t *testing.T) {
	repo := newRepo(t)
	sha := repo.commit("one", map[string]string{"certs/resources/ca.yaml": "ca", "other/x": "x"})
	r := newResolver(t)

	dir, err := r.ResolveGit("corp-certs", repo.source("certs"), "")
	if err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dir, "resources", "ca.yaml")); got != "ca" {
		t.Errorf("module file = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "..", ".git")); err == nil {
		t.Error("checkout still has .git")
	}
	if !strings.HasSuffix(filepath.Dir(dir), sha) {
		t.Errorf("dir %s is not under the commit %s", dir, sha)
	}
	l := lockOf(t, r, "corp-certs")
	if l.SHA != sha || l.Source != repo.source("certs") || l.Ref != "" || l.LockedAt.IsZero() {
		t.Errorf("lock entry = %+v, want sha %s", l, sha)
	}
	// Files in the cache are read-only.
	if info, err := os.Stat(filepath.Join(dir, "resources", "ca.yaml")); err != nil || info.Mode().Perm()&0o222 != 0 {
		t.Errorf("cached file mode = %v (%v), want read-only", info.Mode(), err)
	}
}

func TestResolveGitSecondRunUsesCacheOffline(t *testing.T) {
	repo := newRepo(t)
	repo.commit("one", map[string]string{"m/a": "a"})
	r := newResolver(t)
	first, err := r.ResolveGit("m", repo.source("m"), "")
	if err != nil {
		t.Fatal(err)
	}
	// The remote disappears: the pinned commit must come from the cache.
	if err := os.RemoveAll(repo.dir); err != nil {
		t.Fatal(err)
	}
	second, err := r.ResolveGit("m", repo.source("m"), "")
	if err != nil || second != first {
		t.Fatalf("second run = %q, %v, want %q", second, err, first)
	}
}

func TestResolveGitBranchMovesOnlyWhenRelocked(t *testing.T) {
	repo := newRepo(t)
	sha1 := repo.commit("one", map[string]string{"a": "1"})
	repo.git("tag", "v1")
	r := newResolver(t)

	if _, err := r.ResolveGit("m", repo.source(""), "main"); err != nil {
		t.Fatal(err)
	}
	if got := lockOf(t, r, "m").SHA; got != sha1 {
		t.Fatalf("locked %s, want %s", got, sha1)
	}

	// The branch moves; the same source and ref still resolve to the pinned commit.
	sha2 := repo.commit("two", map[string]string{"a": "2"})
	dir, err := r.ResolveGit("m", repo.source(""), "main")
	if err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dir, "a")); got != "1" {
		t.Errorf("content = %q, want the pinned commit (1)", got)
	}
	if got := lockOf(t, r, "m").SHA; got != sha1 {
		t.Errorf("lock moved to %s without a refresh", got)
	}

	// A changed ref updates the entry. A tag and a SHA both resolve.
	for _, tc := range []struct{ ref, want, wantSHA string }{{"v1", "1", sha1}, {sha2, "2", sha2}} {
		dir, err := r.ResolveGit("m", repo.source(""), tc.ref)
		if err != nil {
			t.Fatalf("ref %q: %v", tc.ref, err)
		}
		if got := readFile(t, filepath.Join(dir, "a")); got != tc.want {
			t.Errorf("ref %q: content = %q, want %q", tc.ref, got, tc.want)
		}
		if l := lockOf(t, r, "m"); l.SHA != tc.wantSHA || l.Ref != tc.ref {
			t.Errorf("ref %q: lock = %+v, want sha %s", tc.ref, l, tc.wantSHA)
		}
	}
}

func TestResolveGitFetchesPinnedShaWhenCacheIsEmpty(t *testing.T) {
	repo := newRepo(t)
	sha := repo.commit("one", map[string]string{"a": "1"})
	r := newResolver(t)
	if _, err := r.ResolveGit("m", repo.source(""), ""); err != nil {
		t.Fatal(err)
	}
	// A fresh machine: lock present, cache empty.
	if err := os.RemoveAll(r.CacheDir); err != nil {
		t.Fatal(err)
	}
	dir, err := r.ResolveGit("m", repo.source(""), "")
	if err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dir, "a")); got != "1" || !strings.Contains(dir, sha) {
		t.Errorf("dir %s content %q", dir, got)
	}
}

func TestResolveGitFrozenLock(t *testing.T) {
	repo := newRepo(t)
	repo.commit("one", map[string]string{"a": "1"})
	r := newResolver(t)

	r.Frozen = true
	if _, err := r.ResolveGit("m", repo.source(""), ""); err == nil || !strings.Contains(err.Error(), "--frozen-lock") {
		t.Fatalf("unpinned module: error = %v, want a --frozen-lock error", err)
	}
	if _, err := os.Stat(r.LockPath); err == nil {
		t.Error("a frozen run wrote nim.lock")
	}

	r.Frozen = false
	if _, err := r.ResolveGit("m", repo.source(""), ""); err != nil {
		t.Fatal(err)
	}
	r.Frozen = true
	if _, err := r.ResolveGit("m", repo.source(""), ""); err != nil {
		t.Errorf("pinned module under --frozen-lock: %v", err)
	}
	// Another ref would change the entry.
	if _, err := r.ResolveGit("m", repo.source(""), "main"); err == nil || !strings.Contains(err.Error(), "--frozen-lock") {
		t.Errorf("changed ref: error = %v, want a --frozen-lock error", err)
	}
}

func TestResolveGitSubdirErrors(t *testing.T) {
	repo := newRepo(t)
	repo.commit("one", map[string]string{"a": "1"})
	r := newResolver(t)
	if _, err := r.ResolveGit("m", repo.source("missing"), ""); err == nil || !strings.Contains(err.Error(), `directory "missing" not found`) {
		t.Errorf("error = %v", err)
	}
	if _, err := r.ResolveGit("m", "git::file://"+repo.dir+"-nope", ""); err == nil {
		t.Error("expected a fetch error for a missing repository")
	}
}

func TestResolveGitKeepsOtherLockEntries(t *testing.T) {
	repo := newRepo(t)
	repo.commit("one", map[string]string{"a": "1"})
	r := newResolver(t)
	f := &versionlock.File{Version: versionlock.Format, Entries: map[string]versionlock.Entry{"NpmPackages/dev[x]": {Version: "1.0.0"}}}
	if err := f.Save(r.LockPath); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ResolveGit("m", repo.source(""), ""); err != nil {
		t.Fatal(err)
	}
	got, _, err := versionlock.Load(r.LockPath)
	if err != nil || got.Entries["NpmPackages/dev[x]"].Version != "1.0.0" || got.Modules["m"].SHA == "" {
		t.Errorf("lock = %+v, %v", got, err)
	}
}
