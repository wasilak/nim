package engine

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
	"github.com/wasilak/nim/pkg/state"
	"github.com/wasilak/nim/pkg/versionlock"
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

// A git module is fetched, pinned in nim.lock and planned like a local one.
func TestPlanWithGitModule(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	remote := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", remote, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "--quiet", "-b", "main")
	if err := os.MkdirAll(filepath.Join(remote, "certs", "resources"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(remote, "certs", "resources", "tools.yaml"), []byte(brewManifest("tools", "openssl")), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "-A")
	git("commit", "--quiet", "-m", "one")

	manifest := "apiVersion: github.com/wasilak/nim/v1\nkind: Module\nmetadata:\n  name: corp\nspec:\n  source: git::file://" + remote + "//certs\n"
	e, _ := currentEngine(t, map[string]string{"module.yaml": manifest}, nil)
	e.ModulesDir = filepath.Join(t.TempDir(), "modules")

	// --frozen-lock: nothing pins the module yet.
	e.FrozenLock = true
	if _, err := e.Plan(t.Context(), PlanOptions{Namespace: "default"}); err == nil || !strings.Contains(err.Error(), "--frozen-lock") {
		t.Fatalf("frozen plan error = %v, want a --frozen-lock error", err)
	}

	e.FrozenLock = false
	result, err := e.Plan(t.Context(), PlanOptions{Namespace: "default"})
	if err != nil {
		t.Fatal(err)
	}
	if got := additionIDs(mergedPlan(result)); !slices.Equal(got, []string{"HomeBrewPackages/corp::tools[openssl]"}) {
		t.Errorf("additions = %v", got)
	}
	lock, exists, err := versionlock.Load(versionlock.Path(e.Config.DotfilesRoot))
	if err != nil || !exists || lock.Modules["corp"].SHA == "" {
		t.Fatalf("nim.lock = %+v exists=%v err=%v, want a pinned module", lock, exists, err)
	}

	// Pinned: a frozen plan works, and the remote is not needed.
	if err := os.RemoveAll(remote); err != nil {
		t.Fatal(err)
	}
	e.FrozenLock = true
	if _, err := e.Plan(t.Context(), PlanOptions{Namespace: "default"}); err != nil {
		t.Fatalf("frozen plan with a pinned module: %v", err)
	}
}

// modules.replace: the plan warns about a replaced module, and --frozen-lock
// refuses to plan while one is active.
func TestPlanWithReplacedModule(t *testing.T) {
	dev := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dev, "resources"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dev, "resources", "tools.yaml"), []byte(brewManifest("tools", "from-dev")), 0o644); err != nil {
		t.Fatal(err)
	}
	// A git source that would need the network: the replace must bypass it.
	manifest := "apiVersion: github.com/wasilak/nim/v1\nkind: Module\nmetadata:\n  name: corp\nspec:\n  source: git::https://example.invalid/m.git//certs\n"
	e, _ := currentEngine(t, map[string]string{"module.yaml": manifest}, nil)
	e.Config.Modules.Replace = map[string]string{"corp": dev}

	result, err := e.Plan(t.Context(), PlanOptions{Namespace: "default"})
	if err != nil {
		t.Fatal(err)
	}
	if got := additionIDs(mergedPlan(result)); !slices.Equal(got, []string{"HomeBrewPackages/corp::tools[from-dev]"}) {
		t.Errorf("additions = %v", got)
	}
	if want := "module.corp replaced by " + dev; !slices.Contains(result.Warnings, want) {
		t.Errorf("warnings = %v, want %q", result.Warnings, want)
	}
	if _, statErr := os.Stat(versionlock.Path(e.Config.DotfilesRoot)); statErr == nil {
		t.Error("a replaced module must not change nim.lock")
	}

	e.FrozenLock = true
	if _, err := e.Plan(t.Context(), PlanOptions{Namespace: "default"}); err == nil || !strings.Contains(err.Error(), "--frozen-lock") || !strings.Contains(err.Error(), "module.corp replaced by") {
		t.Errorf("frozen plan error = %v", err)
	}
}
