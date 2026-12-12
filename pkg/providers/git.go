package providers

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/wasilak/nim/pkg/cmdutil"
	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
)

// GitProvider manages GitRepositories: clone, fetch, fast-forward and
// (opt-in) safe deletion. It never touches a path whose origin differs.
type GitProvider struct {
	// DiscoverRoots are directories scanned by Discover (~ expanded).
	DiscoverRoots []string
}

// NewGitProvider creates a GitProvider.
func NewGitProvider() *GitProvider { return &GitProvider{} }

// Name returns the provider name.
func (p *GitProvider) Name() string { return "git" }

// Available checks for the git CLI.
func (p *GitProvider) Available() (bool, string) {
	if cmdutil.CheckExecutable("git") == "" {
		return false, "git not found in PATH"
	}
	return true, "git found"
}

// git runs git -C dir args and returns trimmed stdout.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	out, stderr, err := cmdutil.RunSimpleFn(ctx, "git", append([]string{"-C", dir}, args...)...)
	if err != nil {
		return "", fmt.Errorf("git %s: %s: %w", strings.Join(args, " "), strings.TrimSpace(stderr), err)
	}
	return strings.TrimSpace(out), nil
}

// repoInfo is what plan learns about a checkout.
type repoInfo struct {
	exists, isRepo bool
	origin, branch string
	head           string
	dirty          bool
	ahead, behind  int
	hasUpstream    bool
}

// inspect reads the state of path. fetch refreshes remote refs first.
func inspect(ctx context.Context, path string, fetch bool) (repoInfo, error) {
	var info repoInfo
	if _, err := os.Stat(path); err != nil {
		return info, nil
	}
	info.exists = true
	if _, err := os.Stat(filepath.Join(path, ".git")); err != nil {
		return info, nil
	}
	info.isRepo = true
	var err error
	if info.origin, err = git(ctx, path, "remote", "get-url", "origin"); err != nil {
		return info, err
	}
	if fetch {
		if _, err := git(ctx, path, "fetch", "--quiet"); err != nil {
			return info, err
		}
	}
	info.branch, _ = git(ctx, path, "rev-parse", "--abbrev-ref", "HEAD")
	info.head, _ = git(ctx, path, "rev-parse", "HEAD")
	status, err := git(ctx, path, "status", "--porcelain")
	if err != nil {
		return info, err
	}
	info.dirty = status != ""
	if counts, err := git(ctx, path, "rev-list", "--left-right", "--count", "HEAD...@{u}"); err == nil {
		f := strings.Fields(counts)
		if len(f) == 2 {
			info.hasUpstream = true
			info.ahead, _ = strconv.Atoi(f[0])
			info.behind, _ = strconv.Atoi(f[1])
		}
	}
	return info, nil
}

// sameRemote compares two remote URLs, ignoring a trailing ".git" and "/".
func sameRemote(a, b string) bool {
	norm := func(s string) string {
		return strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(s), "/"), ".git")
	}
	return norm(a) == norm(b)
}

// Reconcile compares the desired repositories with disk and state.
func (p *GitProvider) Reconcile(ctx context.Context, desired []resource.ResourceGroup[any], state []provider.ResourceState) provider.GroupPlan {
	var plan provider.GroupPlan
	stateIndex := provider.IndexStateByGroup(state, resource.KindGitRepositories)
	desiredGroups := map[string]bool{}
	for _, g := range desired {
		if g.Kind != resource.KindGitRepositories {
			continue
		}
		desiredGroups[g.Name] = true
		groupID := g.Kind + "/" + g.Name
		inState := map[string]resource.ItemState{}
		for _, it := range stateIndex[g.Name].Items {
			inState[it.Name] = it
		}
		var adds []resource.ResourceItem
		var mods []provider.ItemChange
		var sync []resource.ItemState
		warn := func(item, severity, msg string) {
			plan.Warnings = append(plan.Warnings, provider.PlanWarning{GroupID: groupID, ItemID: item, Severity: severity, Message: msg})
		}
		for _, it := range g.Items {
			update := it.Metadata[resource.MetaGitUpdate]
			info, err := inspect(ctx, it.Name, update == resource.GitUpdateFetch || update == resource.GitUpdateFFOnly)
			if err != nil {
				warn(it.Name, "error", fmt.Sprintf("skipped: %v", err))
				continue
			}
			switch {
			case !info.exists:
				adds = append(adds, it)
				continue
			case !info.isRepo:
				warn(it.Name, "error", "skipped: path exists and is not a git repository")
				continue
			case !sameRemote(info.origin, it.Metadata[resource.MetaGitURL]):
				warn(it.Name, "error", fmt.Sprintf("skipped: origin is %s, manifest says %s (nim never touches it)", info.origin, it.Metadata[resource.MetaGitURL]))
				continue
			}
			current := resource.ItemState{Name: it.Name, Version: info.head, Status: "present"}
			if _, ok := inState[it.Name]; !ok {
				adds = append(adds, it) // existing checkout: adopt into state
				continue
			}
			switch {
			case it.Version != "" && it.Metadata[resource.MetaNoLock] != "true" && !strings.HasPrefix(info.head, it.Version):
				if info.dirty {
					warn(it.Name, "warning", "locked commit differs but the worktree is dirty; not checking out")
					sync = append(sync, current)
					continue
				}
				mods = append(mods, provider.ItemChange{ItemName: it.Name, OldState: current,
					NewState: resource.ItemState{Name: it.Name, Version: it.Version, Status: "present"},
					Diff:     fmt.Sprintf("checkout %s (was %s)", short(it.Version), short(info.head))})
			case update == resource.GitUpdateFFOnly && info.behind > 0:
				branch := it.Metadata[resource.MetaGitBranch]
				switch {
				case info.dirty:
					warn(it.Name, "warning", fmt.Sprintf("%d commit(s) behind but the worktree is dirty; skipped", info.behind))
					sync = append(sync, current)
				case info.ahead > 0:
					warn(it.Name, "warning", fmt.Sprintf("diverged (%d ahead, %d behind); skipped", info.ahead, info.behind))
					sync = append(sync, current)
				case branch != "" && info.branch != branch:
					warn(it.Name, "warning", fmt.Sprintf("on branch %s, not %s; skipped", info.branch, branch))
					sync = append(sync, current)
				default:
					mods = append(mods, provider.ItemChange{ItemName: it.Name, OldState: current,
						NewState: resource.ItemState{Name: it.Name, Status: "present"},
						Diff:     fmt.Sprintf("fast-forward %d commit(s)", info.behind)})
				}
			default:
				if info.dirty || info.ahead > 0 || info.behind > 0 {
					warn(it.Name, "info", fmt.Sprintf("%d ahead, %d behind, dirty: %v", info.ahead, info.behind, info.dirty))
				}
				sync = append(sync, current)
			}
		}

		// Items removed from the manifest: delete only with spec.prune.
		desiredItems := map[string]bool{}
		for _, it := range g.Items {
			desiredItems[it.Name] = true
		}
		prune := false
		if spec, ok := g.RawSpec.(resource.GitRepositoriesSpec); ok {
			prune = spec.Prune
		}
		var removals, cleanup []resource.ResourceItem
		for name := range inState {
			if desiredItems[name] {
				continue
			}
			if prune {
				removals = append(removals, resource.ResourceItem{Name: name})
			} else {
				cleanup = append(cleanup, resource.ResourceItem{Name: name})
			}
		}
		if len(adds) > 0 {
			plan.Additions = append(plan.Additions, provider.GroupAddition{Kind: g.Kind, Group: g.Name, Items: adds})
		}
		if len(mods) > 0 {
			plan.Modifications = append(plan.Modifications, provider.GroupModification{Kind: g.Kind, Group: g.Name, Changes: mods})
		}
		if len(removals) > 0 {
			plan.Removals = append(plan.Removals, provider.GroupRemoval{Kind: g.Kind, Group: g.Name, Items: removals})
		}
		if len(cleanup) > 0 {
			plan.Cleanup = append(plan.Cleanup, provider.GroupCleanup{Kind: g.Kind, Group: g.Name, Items: cleanup, Reason: "removed from manifest; left on disk (set spec.prune to delete)"})
		}
		if len(sync) > 0 && len(adds)+len(mods)+len(removals)+len(cleanup) == 0 {
			plan.InSync = append(plan.InSync, provider.GroupState{Kind: g.Kind, Group: g.Name, Items: sync})
		}
	}
	// Whole resource removed: stop managing, never delete.
	for name, s := range stateIndex {
		if desiredGroups[name] {
			continue
		}
		var items []resource.ResourceItem
		for _, it := range s.Items {
			items = append(items, resource.ResourceItem{Name: it.Name})
		}
		plan.Cleanup = append(plan.Cleanup, provider.GroupCleanup{Kind: resource.KindGitRepositories, Group: name, Items: items, Reason: "resource removed; repositories left on disk"})
	}
	return plan
}

func short(sha string) string { return sha[:min(len(sha), 8)] }

// Apply clones, checks out, fast-forwards or (with prune) deletes.
func (p *GitProvider) Apply(ctx context.Context, plan provider.GroupPlan) ([]provider.ApplyItemResult, error) {
	var results []provider.ApplyItemResult
	for _, a := range plan.Additions {
		for _, it := range a.Items {
			results = append(results, provider.ApplyItemResult{Kind: a.Kind, Group: a.Group, Item: it.Name, Op: "add", Err: p.clone(ctx, it)})
		}
	}
	for _, m := range plan.Modifications {
		for _, c := range m.Changes {
			var err error
			if c.NewState.Version != "" {
				_, err = git(ctx, c.ItemName, "checkout", "--quiet", c.NewState.Version)
			} else {
				_, err = git(ctx, c.ItemName, "merge", "--ff-only", "--quiet", "@{u}")
			}
			results = append(results, provider.ApplyItemResult{Kind: m.Kind, Group: m.Group, Item: c.ItemName, Op: "modify", Err: err})
		}
	}
	for _, r := range plan.Removals {
		for _, it := range r.Items {
			results = append(results, provider.ApplyItemResult{Kind: r.Kind, Group: r.Group, Item: it.Name, Op: "remove", Err: p.prune(ctx, it.Name)})
		}
	}
	return results, nil
}

// clone clones a repository; an existing checkout with the same origin is adopted.
func (p *GitProvider) clone(ctx context.Context, it resource.ResourceItem) error {
	if info, err := inspect(ctx, it.Name, false); err != nil {
		return err
	} else if info.isRepo && sameRemote(info.origin, it.Metadata[resource.MetaGitURL]) {
		return nil
	} else if info.exists {
		return fmt.Errorf("%s exists and is not a clone of %s", it.Name, it.Metadata[resource.MetaGitURL])
	}
	if err := os.MkdirAll(filepath.Dir(it.Name), 0o755); err != nil {
		return fmt.Errorf("creating %s: %w", filepath.Dir(it.Name), err)
	}
	args := []string{"clone", "--quiet"}
	if b := it.Metadata[resource.MetaGitBranch]; b != "" {
		args = append(args, "--branch", b)
	}
	if it.Metadata[resource.MetaGitSubmodules] == "true" {
		args = append(args, "--recurse-submodules")
	}
	args = append(args, it.Metadata[resource.MetaGitURL], it.Name)
	if _, stderr, err := cmdutil.RunSimpleFn(ctx, "git", args...); err != nil {
		return fmt.Errorf("git clone: %s: %w", strings.TrimSpace(stderr), err)
	}
	if v := it.Version; v != "" && it.Metadata[resource.MetaNoLock] != "true" {
		if _, err := git(ctx, it.Name, "checkout", "--quiet", v); err != nil {
			return err
		}
	}
	return nil
}

// prune deletes a checkout only when it is clean and fully pushed.
func (p *GitProvider) prune(ctx context.Context, path string) error {
	info, err := inspect(ctx, path, false)
	if err != nil {
		return err
	}
	if !info.isRepo {
		return nil // already gone
	}
	if info.dirty {
		return fmt.Errorf("not deleting %s: the worktree has changes", path)
	}
	unpushed, err := git(ctx, path, "rev-list", "--count", "--branches", "--not", "--remotes")
	if err != nil {
		return err
	}
	if unpushed != "0" {
		return fmt.Errorf("not deleting %s: %s unpushed commit(s)", path, unpushed)
	}
	if err := os.RemoveAll(path); err != nil {
		return fmt.Errorf("deleting %s: %w", path, err)
	}
	return nil
}

// Import is not supported; plan adopts existing checkouts.
func (p *GitProvider) Import(_ context.Context, _ string) (provider.ResourceState, error) {
	return provider.ResourceState{}, fmt.Errorf("import not supported for git; existing checkouts are adopted by apply")
}

// InstalledVersion implements provider.ItemVersioner: the HEAD commit of
// the checkout. nim.lock uses it.
func (p *GitProvider) InstalledVersion(ctx context.Context, item resource.ResourceItem) (string, bool) {
	head, err := git(ctx, item.Name, "rev-parse", "HEAD")
	return head, err == nil
}

// Discover implements provider.Discoverer: repositories under the roots.
func (p *GitProvider) Discover(ctx context.Context) ([]provider.DiscoveredItem, error) {
	var out []provider.DiscoveredItem
	for _, root := range p.roots() {
		for _, repo := range findRepos(root) {
			origin, err := git(ctx, repo, "remote", "get-url", "origin")
			if err != nil {
				continue // no origin: nothing to clone it from
			}
			out = append(out, provider.DiscoveredItem{Kind: resource.KindGitRepositories, Name: repo, Detail: origin})
		}
	}
	return out, nil
}

// roots returns the discover roots, default ~/git.
func (p *GitProvider) roots() []string {
	roots := p.DiscoverRoots
	if len(roots) == 0 {
		roots = []string{"~/git"}
	}
	out := make([]string, 0, len(roots))
	for _, r := range roots {
		out = append(out, expandPath(r))
	}
	return out
}

// findRepos returns directories up to two levels under root that contain .git.
func findRepos(root string) []string {
	var out []string
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			p := filepath.Join(dir, e.Name())
			if _, err := os.Stat(filepath.Join(p, ".git")); err == nil {
				out = append(out, p)
				continue
			}
			if depth < 2 {
				walk(p, depth+1)
			}
		}
	}
	walk(root, 1)
	return out
}
