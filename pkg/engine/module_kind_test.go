package engine

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
	"github.com/wasilak/nim/pkg/state"
)

// A Module manifest has no provider and no state: on its own it plans nothing.
func TestPlanWithOnlyModuleManifest(t *testing.T) {
	y := "apiVersion: github.com/wasilak/nim/v1\nkind: Module\nmetadata:\n  name: git\nspec:\n  source: path:modules/git\n"
	e, _ := currentEngine(t, map[string]string{"module.yaml": y}, nil)
	if err := os.MkdirAll(filepath.Join(e.Config.DotfilesRoot, "modules", "git"), 0o755); err != nil {
		t.Fatal(err)
	}

	result, err := e.Plan(t.Context(), PlanOptions{Namespace: "default"})
	if err != nil {
		t.Fatal(err)
	}
	if result.HasChanges {
		t.Errorf("HasChanges = true, want false")
	}
	if len(result.ProviderPlans) != 0 {
		t.Errorf("ProviderPlans = %v, want none", result.ProviderPlans)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("Warnings = %v, want none", result.Warnings)
	}
}

// A module's resources plan under the prefixed group, and module-local
// notify and dependsOn references resolve inside the module.
func TestPlanWithLocalModule(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	hdr := "apiVersion: github.com/wasilak/nim/v1\n"
	write("resources/tools.yaml", brewManifest("tools", "fd"))
	write("resources/certs.yaml", hdr+"kind: Module\nmetadata:\n  name: certs\nspec:\n  source: path:modules/certs\n")
	write("modules/certs/resources/tools.yaml", hdr+"kind: HomeBrewPackages\nmetadata:\n  name: tools\n  notify: [reload]\n  dependsOn: [HomeBrewTaps/corp]\nspec:\n  formulae:\n    - name: ripgrep\n")
	write("modules/certs/resources/tap.yaml", hdr+"kind: HomeBrewTaps\nmetadata:\n  name: corp\nspec:\n  taps:\n    - name: corp/tap\n")
	write("modules/certs/resources/reload.yaml", hdr+"kind: Handler\nmetadata:\n  name: reload\nspec:\n  run: echo reload\n")

	e, _ := currentEngine(t, nil, nil)
	e.Config.DotfilesRoot = root

	result, err := e.Plan(t.Context(), PlanOptions{Namespace: "default"})
	if err != nil {
		t.Fatal(err)
	}
	plan := mergedPlan(result)
	var got []string
	for _, a := range plan.Additions {
		got = append(got, a.Kind+"/"+a.Group)
	}
	slices.Sort(got)
	want := []string{"HomeBrewPackages/certs::tools", "HomeBrewTaps/certs::corp"}
	for _, w := range want {
		if !slices.Contains(got, w) {
			t.Errorf("additions = %v, missing %s", got, w)
		}
	}
	if !slices.Contains(result.DependencyOrder, "HomeBrewTaps/certs::corp") {
		t.Errorf("dependency order = %v", result.DependencyOrder)
	}
}

// An item removed from a root group is not uninstalled while a module group
// still declares it.
func TestSharedItemAcrossModuleBoundary(t *testing.T) {
	hdr := "apiVersion: github.com/wasilak/nim/v1\n"
	st := state.NewState()
	st.SetResourceGroup(provider.ResourceState{Kind: resource.KindHomeBrewPackages, Group: "tools", Items: []resource.ItemState{{Name: "ripgrep"}}})
	st.SetResourceGroup(provider.ResourceState{Kind: resource.KindHomeBrewPackages, Group: "team::tools", Items: []resource.ItemState{{Name: "ripgrep"}}})
	e, calls := currentEngine(t, map[string]string{
		"tools.yaml":  brewManifest("tools", "fd"),
		"module.yaml": hdr + "kind: Module\nmetadata:\n  name: team\nspec:\n  source: path:modules/team\n",
	}, st)
	mod := filepath.Join(e.Config.DotfilesRoot, "modules", "team", "resources")
	if err := os.MkdirAll(mod, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod, "tools.yaml"), []byte(brewManifest("tools", "ripgrep")), 0o644); err != nil {
		t.Fatal(err)
	}

	result, err := e.Plan(t.Context(), PlanOptions{Namespace: "default"})
	if err != nil {
		t.Fatal(err)
	}
	plan := mergedPlan(result)
	if got := removalIDs(plan); len(got) != 0 {
		t.Errorf("removals = %v, want none", got)
	}
	if got, want := cleanupIDs(plan), []string{"HomeBrewPackages/tools[ripgrep]"}; !slices.Equal(got, want) {
		t.Errorf("cleanup = %v, want %v", got, want)
	}
	if !slices.ContainsFunc(result.Warnings, func(w string) bool { return strings.Contains(w, "module.team.HomeBrewPackages/tools") }) {
		t.Errorf("warnings = %v, want a note naming module.team.HomeBrewPackages/tools", result.Warnings)
	}
	*calls = nil
	if err := e.Apply(t.Context(), result, ApplyOptions{Confirm: true}); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(*calls, func(c string) bool { return strings.HasPrefix(c, "brew uninstall") }) {
		t.Errorf("apply ran brew uninstall: %v", *calls)
	}
}

func TestFailureID(t *testing.T) {
	if got := failureID("HomeBrewPackages", "tools", "fd"); got != "HomeBrewPackages/tools/fd" {
		t.Errorf("root = %q", got)
	}
	if got := failureID("HomeBrewPackages", "team.git::tools", "fd"); got != "module.team.module.git.HomeBrewPackages/tools/fd" {
		t.Errorf("module = %q", got)
	}
}
