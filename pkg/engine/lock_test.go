package engine

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/wasilak/nim/pkg/cmdutil"
	"github.com/wasilak/nim/pkg/config"
	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/providers"
	"github.com/wasilak/nim/pkg/resource"
	"github.com/wasilak/nim/pkg/state"
	"github.com/wasilak/nim/pkg/versionlock"
)

func lockEngine(t *testing.T, manifests map[string]string, lock map[string]string) (*Engine, *[]string, string) {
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
	if lock != nil {
		f := &versionlock.File{Version: versionlock.Format, Entries: map[string]versionlock.Entry{}}
		for id, v := range lock {
			f.Set(id, id[:strings.Index(id, "/")], v, "old", time.Now())
		}
		if err := f.Save(versionlock.Path(root)); err != nil {
			t.Fatal(err)
		}
	}
	var calls []string
	orig := cmdutil.RunSimpleFn
	t.Cleanup(func() { cmdutil.RunSimpleFn = orig })
	cmdutil.RunSimpleFn = func(_ context.Context, name string, args ...string) (string, string, error) {
		cmd := strings.Join(append([]string{name}, args...), " ")
		calls = append(calls, cmd)
		if strings.HasPrefix(cmd, "npm list -g") {
			return `{"dependencies":{"typescript":{"version":"5.9.4"}}}`, "", nil
		}
		return "", "", nil
	}
	npm := providers.NewNpmProvider()
	provider.Register("npm", npm, resource.KindNpmPackages)
	cfg := config.DefaultConfig()
	cfg.DotfilesRoot = root
	e := &Engine{Config: cfg, TemplateContext: config.NewTemplateContext(), StateBackend: &memStateBackend{saved: state.NewState()},
		Providers: map[string]provider.Provider{"npm": npm}}
	return e, &calls, root
}

const npmManifest = "apiVersion: github.com/wasilak/nim/v1\nkind: NpmPackages\nmetadata:\n  name: dev\nspec:\n  packages:\n    - name: typescript\n    - name: eslint\n"

func TestLockEnforcedOnFreshMachine(t *testing.T) {
	e, calls, _ := lockEngine(t, map[string]string{"npm.yaml": npmManifest}, map[string]string{"NpmPackages/dev[typescript]": "5.9.3"})
	cmdutil.RunSimpleFn = func(_ context.Context, name string, args ...string) (string, string, error) {
		cmd := strings.Join(append([]string{name}, args...), " ")
		*calls = append(*calls, cmd)
		if strings.HasPrefix(cmd, "npm list -g") {
			return `{"dependencies":{}}`, "", nil // nothing installed yet
		}
		return "", "", nil
	}
	result, err := e.Plan(t.Context(), PlanOptions{Namespace: "default"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(result.LockPending, ",") != "NpmPackages/dev[eslint]" {
		t.Fatalf("pending = %v", result.LockPending)
	}
	if err := e.Apply(t.Context(), result, ApplyOptions{Confirm: true, FrozenLock: true}); err == nil || !strings.Contains(err.Error(), "frozen-lock") {
		t.Fatalf("frozen lock must refuse: %v", err)
	}
	if err := e.Apply(t.Context(), result, ApplyOptions{Confirm: true}); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(*calls, func(c string) bool {
		return strings.HasPrefix(c, "npm install -g") && strings.Contains(c, "typescript@5.9.3")
	}) {
		t.Fatalf("locked version not installed: %v", *calls)
	}
}

func TestLockDriftAnnotatedAndRefresh(t *testing.T) {
	other := "apiVersion: github.com/wasilak/nim/v1\nkind: NpmPackages\nmetadata:\n  name: work\n  namespace: work\nspec:\n  packages:\n    - name: corp-cli\n"
	e, _, root := lockEngine(t, map[string]string{"npm.yaml": npmManifest, "work.yaml": other},
		map[string]string{"NpmPackages/dev[typescript]": "5.9.3", "NpmPackages/work[corp-cli]": "1.0.0"})
	st := state.NewState()
	st.SetResourceGroup(provider.ResourceState{Kind: "NpmPackages", Group: "dev", Items: []resource.ItemState{{Name: "typescript", Version: "5.9.4"}, {Name: "eslint"}}})
	e.StateBackend = &memStateBackend{saved: st}

	result, err := e.Plan(t.Context(), PlanOptions{Namespace: "default"})
	if err != nil {
		t.Fatal(err)
	}
	var diffs []string
	for _, m := range result.ProviderPlans["npm"].Modifications {
		for _, c := range m.Changes {
			diffs = append(diffs, c.Diff)
		}
	}
	if strings.Join(diffs, "|") != "version: 5.9.4 -> 5.9.3 (nim.lock)" {
		t.Fatalf("diffs = %v", diffs)
	}

	rows, lock, exists, err := e.LockStatus(t.Context(), "default", nil)
	if err != nil || !exists || len(rows) != 2 {
		t.Fatalf("rows = %+v %v", rows, err)
	}
	if rows[1].ID != "NpmPackages/dev[typescript]" || rows[1].Matches() || rows[1].Installed != "5.9.4" {
		t.Fatalf("typescript row = %+v", rows[1])
	}
	if _, err := e.RefreshLock(rows, lock, "test"); err != nil {
		t.Fatal(err)
	}
	f, _, _ := versionlock.Load(versionlock.Path(root))
	if f.Entries["NpmPackages/dev[typescript]"].Version != "5.9.4" || f.Entries["NpmPackages/work[corp-cli]"].Version != "1.0.0" {
		t.Fatalf("refresh must update active and keep inactive entries: %+v", f.Entries)
	}
}

func TestApplyLockToGroupsRecordMode(t *testing.T) {
	lock := &versionlock.File{Entries: map[string]versionlock.Entry{"HomeBrewPackages/cli[ripgrep]": {Version: "15.0.0"}}}
	groups := []resource.ResourceGroup[any]{{Kind: "HomeBrewPackages", Name: "cli", Items: []resource.ResourceItem{{Name: "ripgrep"}}}}
	st := state.NewState()
	st.SetResourceGroup(provider.ResourceState{Kind: "HomeBrewPackages", Group: "cli", Items: []resource.ItemState{{Name: "ripgrep", Version: "15.1.0"}}})
	locked, warnings, _ := applyLockToGroups(lock, groups, st)
	if len(locked) != 0 || groups[0].Items[0].Version != "" {
		t.Fatal("record mode must never set a version")
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "record only") {
		t.Fatalf("warnings = %v", warnings)
	}
}

func TestPlanItemTargetNotInStateMatches(t *testing.T) {
	e, _, _ := lockEngine(t, map[string]string{"npm.yaml": npmManifest}, nil)
	result, err := e.Plan(t.Context(), PlanOptions{Namespace: "default", Targets: []string{"NpmPackages/dev[eslint]", "NpmPackages/dev[nope]"}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(result.UnmatchedTargets, ",") != "NpmPackages/dev[nope]" {
		t.Fatalf("unmatched = %v", result.UnmatchedTargets)
	}
}

func TestPlanRemovalsWithProfileNamespaces(t *testing.T) {
	work := "apiVersion: github.com/wasilak/nim/v1\nkind: NpmPackages\nmetadata:\n  name: work\n  namespace: work\nspec:\n  packages:\n    - name: corp-cli\n"
	for _, ns := range []string{"default", "/^(default|private)$/", "private"} {
		t.Run(ns, func(t *testing.T) {
			e, _, _ := lockEngine(t, map[string]string{"npm.yaml": npmManifest, "work.yaml": work}, nil)
			st := state.NewState()
			for g, item := range map[string]string{"dev": "typescript", "work": "corp-cli", "gone": "left-pad"} {
				st.SetResourceGroup(provider.ResourceState{Kind: "NpmPackages", Group: g, Items: []resource.ItemState{{Name: item}}})
			}
			e.StateBackend = &memStateBackend{saved: st}
			result, err := e.Plan(t.Context(), PlanOptions{Namespace: ns})
			if err != nil {
				t.Fatal(err)
			}
			removed := map[string]bool{}
			for _, r := range result.ProviderPlans["npm"].Removals {
				removed[r.Group] = true
			}
			if !removed["gone"] {
				t.Errorf("a group no manifest declares must be removed: %+v", result.ProviderPlans["npm"].Removals)
			}
			if removed["work"] {
				t.Error("a group of an inactive namespace must never be removed")
			}
		})
	}
}
