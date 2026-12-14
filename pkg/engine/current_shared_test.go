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

// The TestCurrent* tests record today's behaviour for duplicate names and for
// one item declared in two groups (modules design, "Findings"). Later module
// tasks may change their assertions.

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

func inSyncIDs(p provider.GroupPlan) []string {
	return planIDs(p.InSync, func(s provider.GroupState) (string, string, []string) {
		var n []string
		for _, it := range s.Items {
			n = append(n, it.Name)
		}
		return s.Kind, s.Group, n
	})
}

// TestCurrentDuplicateNameFailsPlan: two manifests with the same kind and
// metadata.name load fine, but the plan fails on the dependency graph.
func TestCurrentDuplicateNameFailsPlan(t *testing.T) {
	e, _ := currentEngine(t, map[string]string{"a.yaml": brewManifest("tools", "fd"), "b.yaml": brewManifest("tools", "ripgrep")}, nil)
	_, err := e.Plan(t.Context(), PlanOptions{Namespace: "default"})
	if err == nil || !strings.Contains(err.Error(), "duplicate node: HomeBrewPackages/tools") {
		t.Fatalf("Plan() error = %v, want duplicate node HomeBrewPackages/tools", err)
	}
}

// TestCurrentSharedBrewItem: ripgrep declared in groups a and b, both in
// state. Removing it from a plans an uninstall although b still declares it.
func TestCurrentSharedBrewItem(t *testing.T) {
	tests := []struct {
		name          string
		a             []string
		wantRemoved   []string
		wantInSync    []string
		wantUninstall bool // apply runs brew uninstall ripgrep
	}{
		{
			name:       "declared in both groups",
			a:          []string{"fd", "ripgrep"},
			wantInSync: []string{"HomeBrewPackages/a[fd]", "HomeBrewPackages/a[ripgrep]", "HomeBrewPackages/b[ripgrep]"},
		},
		{
			name:          "removed from one group",
			a:             []string{"fd"},
			wantRemoved:   []string{"HomeBrewPackages/a[ripgrep]"},
			wantInSync:    []string{"HomeBrewPackages/b[ripgrep]"},
			wantUninstall: true,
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
			if got := removalIDs(plan); !slices.Equal(got, tt.wantRemoved) {
				t.Errorf("removals = %v, want %v", got, tt.wantRemoved)
			}
			if got := inSyncIDs(plan); !slices.Equal(got, tt.wantInSync) {
				t.Errorf("in sync = %v, want %v", got, tt.wantInSync)
			}

			*calls = nil
			if err := e.Apply(t.Context(), result, ApplyOptions{Confirm: true}); err != nil {
				t.Fatal(err)
			}
			uninstall := slices.ContainsFunc(*calls, func(c string) bool {
				return strings.HasPrefix(c, "brew uninstall") && strings.Contains(c, "ripgrep")
			})
			if uninstall != tt.wantUninstall {
				t.Errorf("apply ran brew uninstall ripgrep = %v, want %v; calls: %v", uninstall, tt.wantUninstall, *calls)
			}
		})
	}
}

// TestCurrentSharedManagedFile: two ManagedFile resources with the same
// destination. Both are planned and applied without an error, and state
// records the file in both groups. Removing one resource deletes the file
// although the other one still declares it.
func TestCurrentSharedManagedFile(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "cfg")
	e, _ := currentEngine(t, map[string]string{"one.yaml": fileManifest("one", dest), "two.yaml": fileManifest("two", dest)}, nil)

	result, err := e.Plan(t.Context(), PlanOptions{Namespace: "default"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"ManagedFile/one[" + dest + "]", "ManagedFile/two[" + dest + "]"}
	if got := additionIDs(mergedPlan(result)); !slices.Equal(got, want) {
		t.Fatalf("additions = %v, want %v", got, want)
	}
	if err := e.Apply(t.Context(), result, ApplyOptions{Confirm: true}); err != nil {
		t.Fatal(err)
	}
	saved, err := e.StateBackend.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if n := len(saved.Resources); n != 2 {
		t.Fatalf("state groups = %d, want 2 (one, two)", n)
	}

	// Remove resource "two"; "one" still declares the same file.
	e, _ = currentEngine(t, map[string]string{"one.yaml": fileManifest("one", dest)}, saved)
	result, err = e.Plan(t.Context(), PlanOptions{Namespace: "default"})
	if err != nil {
		t.Fatal(err)
	}
	plan := mergedPlan(result)
	if got, want := removalIDs(plan), []string{"ManagedFile/two[" + dest + "]"}; !slices.Equal(got, want) {
		t.Errorf("removals = %v, want %v", got, want)
	}
	if got, want := inSyncIDs(plan), []string{"ManagedFile/one[" + dest + "]"}; !slices.Equal(got, want) {
		t.Errorf("in sync = %v, want %v", got, want)
	}
	if err := e.Apply(t.Context(), result, ApplyOptions{Confirm: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Errorf("after apply: stat %s err = %v, want file deleted", dest, err)
	}
}
