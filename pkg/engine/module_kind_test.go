package engine

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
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
