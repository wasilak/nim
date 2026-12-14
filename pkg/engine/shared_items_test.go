package engine

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/wasilak/nim/pkg/cmdutil"
	"github.com/wasilak/nim/pkg/config"
	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/providers"
	"github.com/wasilak/nim/pkg/resource"
	"github.com/wasilak/nim/pkg/state"
)

// These tests cover duplicate names and one item declared in two groups or
// resources (modules design, "Findings" and "Conflicts").

// currentEngine builds an Engine with the brew and file providers over a temp
// dotfiles root. brew reports ripgrep and fd as installed. It returns the
// commands run through cmdutil.RunSimpleFn.
func currentEngine(t *testing.T, manifests map[string]string, st *state.State) (*Engine, *[]string) {
	t.Helper()
	root := t.TempDir()
	res := filepath.Join(root, "resources")
	if err := os.MkdirAll(res, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range manifests {
		if err := os.WriteFile(filepath.Join(res, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var calls []string
	orig := cmdutil.RunSimpleFn
	t.Cleanup(func() { cmdutil.RunSimpleFn = orig })
	cmdutil.RunSimpleFn = func(_ context.Context, name string, args ...string) (string, string, error) {
		cmd := strings.Join(append([]string{name}, args...), " ")
		calls = append(calls, cmd)
		if strings.HasPrefix(cmd, "brew info --json=v2") {
			return `{"formulae":[{"name":"ripgrep","installed":[{"version":"14.1.1"}]},{"name":"fd","installed":[{"version":"10.2.0"}]}]}`, "", nil
		}
		return "", "", nil
	}
	brew := providers.NewBrewProvider()
	provider.Register(providerHomebrew, brew, resource.KindHomeBrewPackages, resource.KindHomeBrewCasks, resource.KindHomeBrewTaps)
	files := providers.NewFileProvider(root)
	provider.Register(providerFile, files, resource.KindManagedFile)
	cfg := config.DefaultConfig()
	cfg.DotfilesRoot = root
	if st == nil {
		st = state.NewState()
	}
	e := &Engine{Config: cfg, TemplateContext: config.NewTemplateContext(), StateBackend: &memStateBackend{saved: st},
		Providers: map[string]provider.Provider{providerHomebrew: brew, providerFile: files}}
	// The registry is global and keeps the first registration of a name; other
	// tests map the same kinds to their own names. Serve the kinds under
	// whatever name the registry returns.
	for kind, p := range map[string]provider.Provider{
		resource.KindHomeBrewPackages: brew, resource.KindHomeBrewCasks: brew, resource.KindHomeBrewTaps: brew,
		resource.KindManagedFile: files,
	} {
		if name, ok := provider.ProviderNameForKind(kind); ok {
			e.Providers[name] = p
		}
	}
	return e, &calls
}

func brewManifest(group string, items ...string) string {
	y := "apiVersion: github.com/wasilak/nim/v1\nkind: HomeBrewPackages\nmetadata:\n  name: " + group + "\nspec:\n  formulae:\n"
	for _, it := range items {
		y += "    - name: " + it + "\n"
	}
	return y
}

func fileManifest(name, dest string) string {
	return "apiVersion: github.com/wasilak/nim/v1\nkind: ManagedFile\nmetadata:\n  name: " + name + "\nspec:\n  source: hello\n  destination: " + dest + "\n"
}

// mergedPlan joins the plans of all providers: which provider name serves a
// kind depends on what other tests registered in the global registry.
func mergedPlan(r *PlanResult) provider.GroupPlan {
	var m provider.GroupPlan
	for _, p := range r.ProviderPlans {
		m.Additions = append(m.Additions, p.Additions...)
		m.Removals = append(m.Removals, p.Removals...)
		m.Cleanup = append(m.Cleanup, p.Cleanup...)
		m.InSync = append(m.InSync, p.InSync...)
	}
	return m
}

// planIDs lists the items of a plan section as Kind/Group[item].
func planIDs[T any](groups []T, f func(T) (string, string, []string)) []string {
	var ids []string
	for _, g := range groups {
		kind, group, items := f(g)
		for _, it := range items {
			ids = append(ids, kind+"/"+group+"["+it+"]")
		}
	}
	slices.Sort(ids)
	return ids
}

func removalIDs(p provider.GroupPlan) []string {
	return planIDs(p.Removals, func(r provider.GroupRemoval) (string, string, []string) {
		var n []string
		for _, it := range r.Items {
			n = append(n, it.Name)
		}
		return r.Kind, r.Group, n
	})
}

func additionIDs(p provider.GroupPlan) []string {
	return planIDs(p.Additions, func(a provider.GroupAddition) (string, string, []string) {
		var n []string
		for _, it := range a.Items {
			n = append(n, it.Name)
		}
		return a.Kind, a.Group, n
	})
}

func cleanupIDs(p provider.GroupPlan) []string {
	return planIDs(p.Cleanup, func(c provider.GroupCleanup) (string, string, []string) {
		var n []string
		for _, it := range c.Items {
			n = append(n, it.Name)
		}
		return c.Kind, c.Group, n
	})
}

func inSyncIDs(p provider.GroupPlan) []string {
	return planIDs(p.InSync, func(s provider.GroupState) (string, string, []string) {
		var n []string
		for _, it := range s.Items {
			n = append(n, it.Name)
		}
		return s.Kind, s.Group, n
	})
}

// TestDuplicateNameFailsPlan: two manifests with the same kind and
// metadata.name load fine, but the plan fails on the dependency graph.
func TestDuplicateNameFailsPlan(t *testing.T) {
	e, _ := currentEngine(t, map[string]string{"a.yaml": brewManifest("tools", "fd"), "b.yaml": brewManifest("tools", "ripgrep")}, nil)
	_, err := e.Plan(t.Context(), PlanOptions{Namespace: "default"})
	if err == nil || !strings.Contains(err.Error(), "duplicate node: HomeBrewPackages/tools") {
		t.Fatalf("Plan() error = %v, want duplicate node HomeBrewPackages/tools", err)
	}
}

// TestSharedBrewItem: ripgrep declared in groups a and b, both in state.
// Removing it from a must not uninstall it while b still declares it: the plan
// drops it from a's state only and says so.
func TestSharedBrewItem(t *testing.T) {
	tests := []struct {
		name          string
		a             []string
		wantCleanup   []string
		wantInSync    []string
		wantUninstall bool
	}{
		{
			name:       "declared in both groups",
			a:          []string{"fd", "ripgrep"},
			wantInSync: []string{"HomeBrewPackages/a[fd]", "HomeBrewPackages/a[ripgrep]", "HomeBrewPackages/b[ripgrep]"},
		},
		{
			name:        "removed from one group",
			a:           []string{"fd"},
			wantCleanup: []string{"HomeBrewPackages/a[ripgrep]"},
			wantInSync:  []string{"HomeBrewPackages/b[ripgrep]"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := state.NewState()
			st.SetResourceGroup(provider.ResourceState{Kind: resource.KindHomeBrewPackages, Group: "a", Items: []resource.ItemState{{Name: "ripgrep"}, {Name: "fd"}}})
			st.SetResourceGroup(provider.ResourceState{Kind: resource.KindHomeBrewPackages, Group: "b", Items: []resource.ItemState{{Name: "ripgrep"}}})
			e, calls := currentEngine(t, map[string]string{"a.yaml": brewManifest("a", tt.a...), "b.yaml": brewManifest("b", "ripgrep")}, st)

			result, err := e.Plan(t.Context(), PlanOptions{Namespace: "default"})
			if err != nil {
				t.Fatal(err)
			}
			plan := mergedPlan(result)
			if got := removalIDs(plan); len(got) != 0 {
				t.Errorf("removals = %v, want none", got)
			}
			if got := cleanupIDs(plan); !slices.Equal(got, tt.wantCleanup) {
				t.Errorf("cleanup = %v, want %v", got, tt.wantCleanup)
			}
			if got := inSyncIDs(plan); !slices.Equal(got, tt.wantInSync) {
				t.Errorf("in sync = %v, want %v", got, tt.wantInSync)
			}
			if len(tt.wantCleanup) > 0 && !slices.ContainsFunc(result.Warnings, func(w string) bool {
				return strings.Contains(w, "HomeBrewPackages/a[ripgrep]") && strings.Contains(w, "HomeBrewPackages/b")
			}) {
				t.Errorf("warnings = %v, want a note that b still declares ripgrep", result.Warnings)
			}

			*calls = nil
			if err := e.Apply(t.Context(), result, ApplyOptions{Confirm: true}); err != nil {
				t.Fatal(err)
			}
			if slices.ContainsFunc(*calls, func(c string) bool { return strings.HasPrefix(c, "brew uninstall") }) {
				t.Errorf("apply ran brew uninstall: %v", *calls)
			}
			// The state of a no longer lists ripgrep; b keeps it.
			saved, err := e.StateBackend.Load(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if len(tt.wantCleanup) > 0 {
				for _, g := range saved.Resources {
					if g.Group == "a" && slices.ContainsFunc(g.Items, func(i resource.ItemState) bool { return i.Name == "ripgrep" }) {
						t.Errorf("state of a still lists ripgrep: %+v", g)
					}
				}
			}
		})
	}
}

// TestSharedManagedFile: two active ManagedFile resources with the same
// destination fail the plan. When only one of them is left, the file stays:
// the removed resource is dropped from state without deleting the file.
func TestSharedManagedFile(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "cfg")

	e, _ := currentEngine(t, map[string]string{"one.yaml": fileManifest("one", dest), "two.yaml": fileManifest("two", dest)}, nil)
	_, err := e.Plan(t.Context(), PlanOptions{Namespace: "default"})
	if err == nil || !strings.Contains(err.Error(), "managed by two resources") ||
		!strings.Contains(err.Error(), "ManagedFile/one["+dest+"]") || !strings.Contains(err.Error(), "ManagedFile/two["+dest+"]") ||
		!strings.Contains(err.Error(), "one.yaml") || !strings.Contains(err.Error(), "two.yaml") {
		t.Fatalf("Plan() error = %v, want a conflict naming both resources and files", err)
	}

	// State from an older nim: both groups recorded, one manifest left.
	if err := os.WriteFile(dest, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := state.NewState()
	for _, g := range []string{"one", "two"} {
		st.SetResourceGroup(provider.ResourceState{Kind: resource.KindManagedFile, Group: g, Items: []resource.ItemState{{Name: dest, Checksum: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824", Status: "present"}}})
	}
	e, _ = currentEngine(t, map[string]string{"one.yaml": fileManifest("one", dest)}, st)
	result, err := e.Plan(t.Context(), PlanOptions{Namespace: "default"})
	if err != nil {
		t.Fatal(err)
	}
	plan := mergedPlan(result)
	if got := removalIDs(plan); len(got) != 0 {
		t.Errorf("removals = %v, want none", got)
	}
	if got, want := cleanupIDs(plan), []string{"ManagedFile/two[" + dest + "]"}; !slices.Equal(got, want) {
		t.Errorf("cleanup = %v, want %v", got, want)
	}
	if err := e.Apply(t.Context(), result, ApplyOptions{Confirm: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dest); err != nil {
		t.Errorf("file was deleted: %v", err)
	}
}

// Removing one npx invocation group must not touch the others, and executable
// items are never treated as shared: they are not installed.
func TestSharedItemIndexSkipsExecutableItems(t *testing.T) {
	groups := []resource.ResourceGroup[any]{
		{Kind: resource.KindNpmPackages, Name: "a", Items: []resource.ResourceItem{{Name: "tpl", Metadata: map[string]string{resource.MetaExecutable: "true"}}}},
		{Kind: resource.KindNpmPackages, Name: "b", Items: []resource.ResourceItem{{Name: "tpl", Metadata: map[string]string{resource.MetaExecutable: "true"}}}},
		{Kind: resource.KindNpmPackages, Name: "c", Items: []resource.ResourceItem{{Name: "typescript"}}},
	}
	idx := sharedItemIndex(groups)
	if _, ok := idx[resource.KindNpmPackages+"\x00tpl"]; ok {
		t.Errorf("executable items are in the shared index: %v", idx)
	}
	if got := idx[resource.KindNpmPackages+"\x00typescript"]; len(got) != 1 {
		t.Errorf("installed items must stay indexed: %v", idx)
	}
}
