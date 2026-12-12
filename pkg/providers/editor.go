package providers

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/wasilak/nim/pkg/cmdutil"
	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
)

// knownEditors are tried by Discover.
var knownEditors = []string{"code", "cursor", "codium", "code-insiders", "windsurf"}

// EditorProvider manages EditorExtensions through each editor's CLI.
type EditorProvider struct {
	lookPath func(string) string
}

// NewEditorProvider creates an EditorProvider.
func NewEditorProvider() *EditorProvider { return &EditorProvider{lookPath: cmdutil.CheckExecutable} }

// Name returns the provider name.
func (p *EditorProvider) Name() string { return "editor" }

// Available reports whether any known editor CLI exists.
func (p *EditorProvider) Available() (bool, string) {
	for _, e := range knownEditors {
		if p.lookPath(e) != "" {
			return true, e + " found"
		}
	}
	return false, "no editor CLI (code, cursor, codium) found in PATH"
}

// listExtensions returns editor:id → version for one editor CLI.
func listExtensions(ctx context.Context, editor string) (map[string]string, error) {
	out, _, err := cmdutil.RunSimpleFn(ctx, editor, "--list-extensions", "--show-versions")
	if err != nil {
		return nil, fmt.Errorf("%s --list-extensions: %w", editor, err)
	}
	res := map[string]string{}
	for line := range strings.SplitSeq(out, "\n") {
		id, version, _ := strings.Cut(strings.TrimSpace(line), "@")
		if id != "" {
			res[resource.EditorItemName(editor, id)] = version
		}
	}
	return res, nil
}

// Reconcile compares desired extensions with each editor.
func (p *EditorProvider) Reconcile(ctx context.Context, desired []resource.ResourceGroup[any], state []provider.ResourceState) provider.GroupPlan {
	var plan provider.GroupPlan
	cache := map[string]map[string]string{}
	for _, g := range desired {
		if g.Kind != resource.KindEditorExtensions {
			continue
		}
		spec, _ := g.RawSpec.(resource.EditorExtensionsSpec)
		installed := map[string]string{}
		var missing []string
		for _, ed := range spec.Editors {
			if p.lookPath(ed) == "" {
				missing = append(missing, ed)
				continue
			}
			if _, ok := cache[ed]; !ok {
				list, err := listExtensions(ctx, ed)
				if err != nil {
					plan.Warnings = append(plan.Warnings, provider.PlanWarning{GroupID: g.Kind + "/" + g.Name, Severity: "error", Message: err.Error()})
					list = nil
				}
				cache[ed] = list
			}
			for k, v := range cache[ed] {
				installed[k] = v
			}
		}
		// Items of missing editors are skipped with a warning.
		kept := g
		kept.Items = slices.DeleteFunc(slices.Clone(g.Items), func(it resource.ResourceItem) bool {
			return slices.Contains(missing, it.Metadata[resource.MetaEditor])
		})
		for _, ed := range missing {
			plan.Warnings = append(plan.Warnings, provider.PlanWarning{GroupID: g.Kind + "/" + g.Name, Severity: "warning",
				Message: fmt.Sprintf("editor CLI %q not found; its extensions are skipped", ed)})
		}
		sub := provider.BaseReconcile(resource.KindEditorExtensions, []resource.ResourceGroup[any]{kept}, stateFor(state, g.Name), installed, nil)
		if spec.RemoveUnmanaged {
			declared := map[string]bool{}
			for _, it := range g.Items {
				declared[it.Name] = true
			}
			var extra []resource.ResourceItem
			for name := range installed {
				if !declared[name] {
					ed, _, _ := strings.Cut(name, ":")
					extra = append(extra, resource.ResourceItem{Name: name, Metadata: map[string]string{resource.MetaEditor: ed}})
				}
			}
			slices.SortFunc(extra, func(a, b resource.ResourceItem) int { return strings.Compare(a.Name, b.Name) })
			if len(extra) > 0 {
				sub.Removals = append(sub.Removals, provider.GroupRemoval{Kind: g.Kind, Group: g.Name, Items: extra})
			}
		}
		mergePlan(&plan, sub)
	}
	mergePlan(&plan, provider.BaseReconcile(resource.KindEditorExtensions, nil, statesNotIn(state, desired, resource.KindEditorExtensions), nil, nil))
	return plan
}

// splitItem returns the editor and extension id of an item name.
func splitItem(name string) (editor, id string) {
	editor, id, _ = strings.Cut(name, ":")
	return editor, id
}

// Apply installs or uninstalls extensions.
func (p *EditorProvider) Apply(ctx context.Context, plan provider.GroupPlan) ([]provider.ApplyItemResult, error) {
	var results []provider.ApplyItemResult
	install := func(name, version string) error {
		ed, id := splitItem(name)
		if version != "" && version != "latest" {
			id += "@" + version
		}
		if _, stderr, err := cmdutil.RunSimpleFn(ctx, ed, "--install-extension", id, "--force"); err != nil {
			return fmt.Errorf("%s --install-extension %s: %s: %w", ed, id, strings.TrimSpace(stderr), err)
		}
		return nil
	}
	for _, a := range plan.Additions {
		for _, it := range a.Items {
			results = append(results, provider.ApplyItemResult{Kind: a.Kind, Group: a.Group, Item: it.Name, Op: "add", Err: install(it.Name, it.Version)})
		}
	}
	for _, m := range plan.Modifications {
		for _, c := range m.Changes {
			results = append(results, provider.ApplyItemResult{Kind: m.Kind, Group: m.Group, Item: c.ItemName, Op: "modify", Err: install(c.ItemName, c.NewState.Version)})
		}
	}
	for _, r := range plan.Removals {
		for _, it := range r.Items {
			ed, id := splitItem(it.Name)
			_, stderr, err := cmdutil.RunSimpleFn(ctx, ed, "--uninstall-extension", id)
			if err != nil {
				err = fmt.Errorf("%s --uninstall-extension %s: %s: %w", ed, id, strings.TrimSpace(stderr), err)
			}
			results = append(results, provider.ApplyItemResult{Kind: r.Kind, Group: r.Group, Item: it.Name, Op: "remove", Err: err})
		}
	}
	return results, nil
}

// Import is not supported; plan imports installed extensions as additions.
func (p *EditorProvider) Import(_ context.Context, _ string) (provider.ResourceState, error) {
	return provider.ResourceState{}, fmt.Errorf("import not supported for editor extensions")
}

// InstalledForKind implements provider.CoverageProvider (nim.lock, stats).
func (p *EditorProvider) InstalledForKind(ctx context.Context, kind string) (map[string]string, error) {
	if kind != resource.KindEditorExtensions {
		return nil, nil
	}
	out := map[string]string{}
	for _, ed := range knownEditors {
		if p.lookPath(ed) == "" {
			continue
		}
		list, err := listExtensions(ctx, ed)
		if err != nil {
			return nil, err
		}
		for k, v := range list {
			out[k] = v
		}
	}
	return out, nil
}

// Discover implements provider.Discoverer.
func (p *EditorProvider) Discover(ctx context.Context) ([]provider.DiscoveredItem, error) {
	inst, err := p.InstalledForKind(ctx, resource.KindEditorExtensions)
	if err != nil {
		return nil, err
	}
	return discoverFromInstalled(resource.KindEditorExtensions, inst), nil
}
