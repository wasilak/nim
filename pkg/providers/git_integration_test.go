//go:build integration

package providers

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
)

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func gitEnv(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@t")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@t")
}

func gitGroup(path, url string, meta map[string]string, prune bool) resource.ResourceGroup[any] {
	m := map[string]string{resource.MetaGitURL: url, resource.MetaGitUpdate: "never", resource.MetaNoLock: "true"}
	for k, v := range meta {
		m[k] = v
	}
	items := []resource.ResourceItem{}
	if path != "" {
		items = append(items, resource.ResourceItem{Name: path, Metadata: m})
	}
	return resource.ResourceGroup[any]{Kind: resource.KindGitRepositories, Name: "code", Items: items,
		RawSpec: resource.GitRepositoriesSpec{Prune: prune}}
}

func TestGitProviderLifecycle(t *testing.T) {
	gitEnv(t)
	tmp := t.TempDir()
	bare := filepath.Join(tmp, "origin.git")
	work := filepath.Join(tmp, "seed")
	run(t, tmp, "init", "--quiet", "--bare", "-b", "main", bare)
	run(t, tmp, "clone", "--quiet", bare, work)
	if err := os.WriteFile(filepath.Join(work, "a"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, work, "add", ".")
	run(t, work, "commit", "--quiet", "-m", "one")
	run(t, work, "push", "--quiet", "origin", "HEAD:main")

	p := NewGitProvider()
	ctx := t.Context()
	dest := filepath.Join(tmp, "code", "repo")
	meta := map[string]string{resource.MetaGitBranch: "main", resource.MetaGitUpdate: "ff-only"}
	apply := func(plan provider.GroupPlan) {
		t.Helper()
		res, err := p.Apply(ctx, plan)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range res {
			if r.Err != nil {
				t.Fatal(r.Err)
			}
		}
	}
	state := func() []provider.ResourceState {
		return []provider.ResourceState{{Kind: resource.KindGitRepositories, Group: "code", Items: []resource.ItemState{{Name: dest}}}}
	}

	// Clone.
	plan := p.Reconcile(ctx, []resource.ResourceGroup[any]{gitGroup(dest, bare, meta, false)}, nil)
	if len(plan.Additions) != 1 {
		t.Fatalf("plan = %+v", plan)
	}
	apply(plan)
	if _, err := os.Stat(filepath.Join(dest, "a")); err != nil {
		t.Fatal("clone missing")
	}

	// In sync once in state.
	if plan := p.Reconcile(ctx, []resource.ResourceGroup[any]{gitGroup(dest, bare, meta, false)}, state()); len(plan.InSync) != 1 {
		t.Fatalf("in sync plan = %+v", plan)
	}

	// Upstream moves: ff-only fast-forwards.
	if err := os.WriteFile(filepath.Join(work, "b"), []byte("2"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, work, "add", ".")
	run(t, work, "commit", "--quiet", "-m", "two")
	run(t, work, "push", "--quiet", "origin", "HEAD:main")
	plan = p.Reconcile(ctx, []resource.ResourceGroup[any]{gitGroup(dest, bare, meta, false)}, state())
	if len(plan.Modifications) != 1 || !strings.Contains(plan.Modifications[0].Changes[0].Diff, "fast-forward 1") {
		t.Fatalf("ff plan = %+v", plan)
	}
	apply(plan)
	if _, err := os.Stat(filepath.Join(dest, "b")); err != nil {
		t.Fatal("fast-forward missing")
	}

	// A dirty worktree is never deleted, even with prune.
	if err := os.WriteFile(filepath.Join(dest, "local"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	plan = p.Reconcile(ctx, []resource.ResourceGroup[any]{gitGroup("", bare, nil, true)}, state())
	if len(plan.Removals) != 1 {
		t.Fatalf("prune plan = %+v", plan)
	}
	res, _ := p.Apply(ctx, plan)
	if res[0].Err == nil || !strings.Contains(res[0].Err.Error(), "worktree has changes") {
		t.Fatalf("dirty prune must fail: %+v", res)
	}
	if err := os.Remove(filepath.Join(dest, "local")); err != nil {
		t.Fatal(err)
	}
	apply(plan)
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatal("clean pushed repo must be deleted with prune")
	}

	// Without prune a removed repo is only forgotten.
	apply(p.Reconcile(ctx, []resource.ResourceGroup[any]{gitGroup(dest, bare, meta, false)}, nil))
	plan = p.Reconcile(ctx, []resource.ResourceGroup[any]{gitGroup("", bare, nil, false)}, state())
	if len(plan.Removals) != 0 || len(plan.Cleanup) != 1 {
		t.Fatalf("no-prune plan = %+v", plan)
	}

	// A different origin is never touched.
	plan = p.Reconcile(ctx, []resource.ResourceGroup[any]{gitGroup(dest, "git@example.com:other.git", nil, false)}, state())
	if len(plan.Additions)+len(plan.Modifications) != 0 || len(plan.Warnings) != 1 || plan.Warnings[0].Severity != "error" {
		t.Fatalf("origin mismatch plan = %+v", plan)
	}

	// Discover finds the clone under a root; versions come from HEAD.
	p.DiscoverRoots = []string{filepath.Join(tmp, "code")}
	found, err := p.Discover(ctx)
	if err != nil || len(found) != 1 || found[0].Name != dest || found[0].Detail != bare {
		t.Fatalf("discover = %+v %v", found, err)
	}
	head, ok := p.InstalledVersion(ctx, resource.ResourceItem{Name: dest})
	if !ok || head != run(t, dest, "rev-parse", "HEAD") {
		t.Fatalf("version = %q", head)
	}
}
