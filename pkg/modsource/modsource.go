// Package modsource fetches git modules into a cache and pins them in nim.lock.
//
// A git module source is "git::<url>//<subdir>". The module is checked out at
// one commit under <cache>/<sha256(url)[:16]>/<sha>/. nim.lock records the
// resolved commit per module path, so a branch or tag moves only when the
// lock is refreshed.
package modsource

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/wasilak/nim/pkg/execx"
	"github.com/wasilak/nim/pkg/versionlock"
)

// Prefix starts a git module source.
const Prefix = "git::"

// ErrNotPinned is returned (wrapped) for a module that nim.lock does not pin
// when the resolver may not write nim.lock.
var ErrNotPinned = errors.New("module is not pinned in nim.lock")

// Source is a parsed git:: source.
type Source struct {
	URL    string // repository URL
	Subdir string // directory inside the repository ("" = the root)
}

// ParseSource splits "git::<url>//<subdir>". The "//" of a URL scheme
// ("https://") is not a separator.
func ParseSource(source string) (Source, error) {
	rest, ok := strings.CutPrefix(source, Prefix)
	if !ok || rest == "" {
		return Source{}, fmt.Errorf("git source %q: expected git::<url>[//<subdir>]", source)
	}
	start := 0
	if i := strings.Index(rest, "://"); i >= 0 {
		start = i + len("://")
	}
	s := Source{URL: rest}
	if j := strings.Index(rest[start:], "//"); j >= 0 {
		s.URL = rest[:start+j]
		s.Subdir = path.Clean(rest[start+j+2:])
		if s.Subdir == "." {
			s.Subdir = ""
		}
	}
	if s.URL == "" {
		return Source{}, fmt.Errorf("git source %q: empty repository URL", source)
	}
	if path.IsAbs(s.Subdir) || s.Subdir == ".." || strings.HasPrefix(s.Subdir, "../") {
		return Source{}, fmt.Errorf("git source %q: subdirectory must stay inside the repository", source)
	}
	return s, nil
}

// Resolver turns git sources into local directories. It implements
// resource.ModuleResolver.
type Resolver struct {
	// Ctx bounds the git commands. It is stored because the manifest loader
	// has no context parameter. shortcut: thread ctx through the loader when
	// its callers can take one.
	Ctx context.Context
	// CacheDir holds the checkouts (~/.nim/modules).
	CacheDir string
	// LockPath is the nim.lock file.
	LockPath string
	// Frozen makes a missing or outdated lock entry an error instead of
	// writing it (--frozen-lock). nim.lock is never written.
	Frozen bool
	// Offline makes a pinned commit that is not in the cache an error instead
	// of fetching it.
	Offline bool
	// Now is the clock; nil = time.Now.
	Now func() time.Time
}

// ResolveGit returns the directory of the module at modulePath ("team.git")
// for source and ref, at the commit pinned in nim.lock. A missing entry, or
// one with another source or ref, is resolved with git and written to nim.lock.
// The cache is used without network when the pinned commit is already there.
func (r *Resolver) ResolveGit(modulePath, source, ref string) (string, error) {
	src, err := ParseSource(source)
	if err != nil {
		return "", err
	}
	lock, _, err := versionlock.Load(r.LockPath)
	if err != nil {
		return "", err
	}

	entry, locked := lock.Modules[modulePath]
	sha := ""
	if locked && entry.Source == source && entry.Ref == ref {
		sha = entry.SHA
	}

	switch {
	case sha == "":
		if r.Frozen {
			return "", fmt.Errorf("module %s (%s, ref %q): %w, and this command does not write nim.lock (--frozen-lock); run nim module update to pin it", modulePath, source, ref, ErrNotPinned)
		}
		if sha, err = r.fetch(src.URL, ref, ""); err != nil {
			return "", err
		}
		now := time.Now
		if r.Now != nil {
			now = r.Now
		}
		lock.Modules[modulePath] = versionlock.ModuleLock{Source: source, Ref: ref, SHA: sha, LockedAt: now().UTC()}
		if err := lock.Save(r.LockPath); err != nil {
			return "", err
		}
	case !r.cached(src.URL, sha):
		if r.Offline {
			return "", fmt.Errorf("module %s: commit %s is not in the module cache; run nim pull", modulePath, sha)
		}
		if _, err := r.fetch(src.URL, sha, sha); err != nil {
			return "", err
		}
	}

	dir := filepath.Join(r.dir(src.URL, sha), filepath.FromSlash(src.Subdir))
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", fmt.Errorf("module %s: directory %q not found in %s at %s", modulePath, src.Subdir, src.URL, sha)
	}
	return dir, nil
}

// Pinned returns the commit that nim.lock pins for modulePath when its source
// and ref match, and whether that commit is in the cache.
func (r *Resolver) Pinned(modulePath, source, ref string) (sha string, cached bool, err error) {
	src, err := ParseSource(source)
	if err != nil {
		return "", false, err
	}
	lock, _, err := versionlock.Load(r.LockPath)
	if err != nil {
		return "", false, err
	}
	entry, ok := lock.Modules[modulePath]
	if !ok || entry.Source != source || entry.Ref != ref {
		return "", false, nil
	}
	return entry.SHA, r.cached(src.URL, entry.SHA), nil
}

// Update is the result of moving a module pin to the tip of its ref.
type Update struct {
	// Old is the commit pinned before ("" when the module was not pinned).
	Old string
	// New is the commit now pinned.
	New string
	// Log lists the commits Old..New, one line each (git log --oneline).
	Log []string
	// LogErr is set when the log could not be built, for example after a
	// force-push removed Old.
	LogErr string
}

// UpdateGit fetches the tip of ref, pins it in nim.lock and returns what
// changed. It fails when the resolver is Frozen.
func (r *Resolver) UpdateGit(modulePath, source, ref string) (Update, error) {
	if r.Frozen {
		return Update{}, fmt.Errorf("module %s: nim.lock is read-only here (--frozen-lock)", modulePath)
	}
	src, err := ParseSource(source)
	if err != nil {
		return Update{}, err
	}
	lock, _, err := versionlock.Load(r.LockPath)
	if err != nil {
		return Update{}, err
	}
	u := Update{Old: lock.Modules[modulePath].SHA}

	// Full history of the ref: needed once, for the log.
	want := ref
	if want == "" {
		want = "HEAD"
	}
	if err := os.MkdirAll(r.CacheDir, 0o755); err != nil {
		return Update{}, fmt.Errorf("creating module cache: %w", err)
	}
	tmp, err := os.MkdirTemp(r.CacheDir, ".tmp-update-")
	if err != nil {
		return Update{}, fmt.Errorf("creating module cache: %w", err)
	}
	defer os.RemoveAll(tmp)
	if _, err := r.git(tmp, "init", "--quiet"); err != nil {
		return Update{}, err
	}
	if _, err := r.git(tmp, "fetch", "--quiet", src.URL, want); err != nil {
		return Update{}, fmt.Errorf("fetching %s at %q: %w", src.URL, want, err)
	}
	out, err := r.git(tmp, "rev-parse", "FETCH_HEAD")
	if err != nil {
		return Update{}, err
	}
	u.New = strings.TrimSpace(out)
	if u.Old != "" && u.Old != u.New {
		if out, err := r.git(tmp, "log", "--oneline", u.Old+".."+u.New); err != nil {
			u.LogErr = err.Error()
		} else {
			for line := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
				if line != "" {
					u.Log = append(u.Log, line)
				}
			}
		}
	}

	if !r.cached(src.URL, u.New) {
		if _, err := r.fetch(src.URL, u.New, u.New); err != nil {
			return Update{}, err
		}
	}
	now := time.Now
	if r.Now != nil {
		now = r.Now
	}
	lock.Modules[modulePath] = versionlock.ModuleLock{Source: source, Ref: ref, SHA: u.New, LockedAt: now().UTC()}
	if err := lock.Save(r.LockPath); err != nil {
		return Update{}, err
	}
	return u, nil
}

// dir is the cache directory of one commit.
func (r *Resolver) dir(url, sha string) string {
	h := sha256.Sum256([]byte(url))
	return filepath.Join(r.CacheDir, hex.EncodeToString(h[:])[:16], sha)
}

func (r *Resolver) cached(url, sha string) bool {
	info, err := os.Stat(r.dir(url, sha))
	return err == nil && info.IsDir()
}

// fetch downloads ref (a tag, branch or commit; "" = the remote HEAD) of url
// into the cache and returns the commit SHA. wantSHA, when set, must match.
func (r *Resolver) fetch(url, ref, wantSHA string) (string, error) {
	if ref == "" {
		ref = "HEAD"
	}
	parent := filepath.Dir(r.dir(url, "x"))
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", fmt.Errorf("creating module cache: %w", err)
	}
	tmp, err := os.MkdirTemp(parent, ".tmp-")
	if err != nil {
		return "", fmt.Errorf("creating module cache: %w", err)
	}
	defer os.RemoveAll(tmp)

	if _, err := r.git(tmp, "init", "--quiet"); err != nil {
		return "", err
	}
	if _, err := r.git(tmp, "fetch", "--quiet", "--depth", "1", url, ref); err != nil {
		return "", fmt.Errorf("fetching %s at %q: %w", url, ref, err)
	}
	out, err := r.git(tmp, "rev-parse", "FETCH_HEAD")
	if err != nil {
		return "", err
	}
	sha := strings.TrimSpace(out)
	if wantSHA != "" && sha != wantSHA {
		return "", fmt.Errorf("fetching %s: got commit %s, want %s", url, sha, wantSHA)
	}
	if _, err := r.git(tmp, "checkout", "--quiet", "--detach", "FETCH_HEAD"); err != nil {
		return "", err
	}
	if err := os.RemoveAll(filepath.Join(tmp, ".git")); err != nil {
		return "", fmt.Errorf("cleaning checkout: %w", err)
	}
	makeReadOnly(tmp)

	final := r.dir(url, sha)
	if err := os.Rename(tmp, final); err != nil {
		if r.cached(url, sha) {
			return sha, nil // another run fetched it first
		}
		return "", fmt.Errorf("storing module in cache: %w", err)
	}
	return sha, nil
}

// git runs git in dir without prompting for credentials.
func (r *Resolver) git(dir string, args ...string) (string, error) {
	res, err := execx.Run(r.Ctx, execx.Spec{
		Argv: append([]string{"git", "-C", dir}, args...),
		Env:  map[string]string{"GIT_TERMINAL_PROMPT": "0"},
	})
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(res.Stderr))
	}
	return res.Stdout, nil
}

// makeReadOnly removes the write bit from the files of a checkout, so a module
// in the cache is not edited by accident. Directories stay writable: the cache
// must still be removable.
func makeReadOnly(root string) {
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				_ = os.Chmod(p, info.Mode().Perm()&^0o222)
			}
		}
		return nil
	})
}
