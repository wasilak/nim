package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/wasilak/nim/pkg/cmdutil"
	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
)

// HerdrProvider manages HerdrPlugins with the herdr CLI. The installed plugins
// come from `herdr plugin list --json`, so a plugin removed outside nim is
// installed again, and one installed by hand is adopted without a reinstall.
type HerdrProvider struct {
	// lookPath finds executables (tests replace it).
	lookPath func(string) string
}

// NewHerdrProvider creates a HerdrProvider.
func NewHerdrProvider() *HerdrProvider { return &HerdrProvider{lookPath: cmdutil.CheckExecutable} }

// Name returns the provider name.
func (p *HerdrProvider) Name() string { return "herdr" }

// Available reports whether the herdr CLI is on PATH.
func (p *HerdrProvider) Available() (bool, string) {
	if p.lookPath("herdr") == "" {
		return false, "herdr not found in PATH; install it from https://herdr.dev"
	}
	return true, "herdr found"
}

// herdrPlugin is one GitHub-installed plugin as herdr reports it.
type herdrPlugin struct {
	ID     string // plugin_id, needed by uninstall
	Source string // owner/repo[/subdir]
	Ref    string // requested ref, "" for the default branch
	Commit string // resolved commit
}

// herdrKey is the lookup key of a source: GitHub names are case-insensitive.
func herdrKey(source string) string { return strings.ToLower(strings.Trim(source, "/")) }

// installed lists GitHub-installed plugins by herdrKey. Locally linked
// plugins are left out: nim does not manage them.
func (p *HerdrProvider) installed(ctx context.Context) (map[string]herdrPlugin, error) {
	stdout, stderr, err := cmdutil.RunSimpleFn(ctx, "herdr", "plugin", "list", "--json")
	if err != nil {
		return nil, fmt.Errorf("herdr plugin list: %s: %w", strings.TrimSpace(stderr), err)
	}
	var parsed struct {
		Result struct {
			Plugins []struct {
				PluginID string `json:"plugin_id"`
				Source   struct {
					Kind           string `json:"kind"`
					Owner          string `json:"owner"`
					Repo           string `json:"repo"`
					Subdir         string `json:"subdir"`
					RequestedRef   string `json:"requested_ref"`
					ResolvedCommit string `json:"resolved_commit"`
				} `json:"source"`
			} `json:"plugins"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(stdout), &parsed); err != nil {
		return nil, fmt.Errorf("parsing herdr plugin list: %w", err)
	}
	out := map[string]herdrPlugin{}
	for _, pl := range parsed.Result.Plugins {
		s := pl.Source
		if s.Kind != "github" || s.Owner == "" || s.Repo == "" {
			continue
		}
		src := s.Owner + "/" + s.Repo
		if s.Subdir != "" {
			src += "/" + strings.Trim(s.Subdir, "/")
		}
		out[herdrKey(src)] = herdrPlugin{ID: pl.PluginID, Source: src, Ref: s.RequestedRef, Commit: s.ResolvedCommit}
	}
	return out, nil
}

// Reconcile compares the desired plugins with the installed ones.
func (p *HerdrProvider) Reconcile(ctx context.Context, desired []resource.ResourceGroup[any], state []provider.ResourceState) provider.GroupPlan {
	var plan provider.GroupPlan
	stateIndex := provider.IndexStateByGroup(state, resource.KindHerdrPlugins)
	var inst map[string]herdrPlugin
	var instErr error
	loaded := false
	for _, g := range desired {
		if g.Kind != resource.KindHerdrPlugins {
			continue
		}
		groupID := g.Kind + "/" + g.Name
		if !loaded {
			inst, instErr = p.installed(ctx)
			loaded = true
		}
		if instErr != nil {
			plan.Warnings = append(plan.Warnings, provider.PlanWarning{GroupID: groupID, Severity: "error", Message: instErr.Error()})
			continue
		}
		inState := map[string]resource.ItemState{}
		for _, it := range stateIndex[g.Name].Items {
			inState[it.Name] = it
		}
		var adds []resource.ResourceItem
		var mods []provider.ItemChange
		var sync []resource.ItemState
		desiredItems := map[string]bool{}
		for _, it := range g.Items {
			desiredItems[it.Name] = true
			cur, isInstalled := inst[herdrKey(it.Name)]
			_, tracked := inState[it.Name]
			ref := it.Metadata[resource.MetaHerdrRef]
			switch {
			case !isInstalled, !tracked:
				// Missing: install. Installed but untracked: Apply adopts it.
				adds = append(adds, it)
			case cur.Ref != ref:
				mods = append(mods, provider.ItemChange{ItemName: it.Name, OldState: inState[it.Name],
					NewState: resource.ItemState{Name: it.Name, Status: "present"},
					Diff:     fmt.Sprintf("ref: %s -> %s", refOrDefault(cur.Ref), refOrDefault(ref))})
			default:
				sync = append(sync, resource.ItemState{Name: it.Name, Version: short(cur.Commit), Status: "present"})
			}
		}
		var removals []resource.ResourceItem
		for name := range inState {
			if !desiredItems[name] {
				removals = append(removals, resource.ResourceItem{Name: name})
			}
		}
		if len(adds) > 0 {
			plan.Additions = append(plan.Additions, provider.GroupAddition{Kind: g.Kind, Group: g.Name, Items: adds})
		}
		if len(mods) > 0 {
			plan.Modifications = append(plan.Modifications, provider.GroupModification{Kind: g.Kind, Group: g.Name, Changes: mods, RawSpec: g.RawSpec})
		}
		if len(removals) > 0 {
			plan.Removals = append(plan.Removals, provider.GroupRemoval{Kind: g.Kind, Group: g.Name, Items: removals})
		}
		if len(sync) > 0 && len(adds)+len(mods)+len(removals) == 0 {
			plan.InSync = append(plan.InSync, provider.GroupState{Kind: g.Kind, Group: g.Name, Items: sync})
		}
	}
	// Groups only in state: uninstall their plugins.
	mergePlan(&plan, provider.BaseReconcile(resource.KindHerdrPlugins, nil, statesNotIn(state, desired, resource.KindHerdrPlugins), nil, nil))
	return plan
}

func refOrDefault(ref string) string {
	if ref == "" {
		return "(default branch)"
	}
	return ref
}

// Apply installs, reinstalls (ref change), adopts or uninstalls plugins.
func (p *HerdrProvider) Apply(ctx context.Context, plan provider.GroupPlan) ([]provider.ApplyItemResult, error) {
	var results []provider.ApplyItemResult
	if len(plan.Additions)+len(plan.Modifications)+len(plan.Removals) == 0 {
		return results, nil
	}
	inst, err := p.installed(ctx)
	if err != nil {
		return nil, err
	}
	for _, a := range plan.Additions {
		for _, it := range a.Items {
			var err error
			ref := it.Metadata[resource.MetaHerdrRef]
			if cur, ok := inst[herdrKey(it.Name)]; !ok || cur.Ref != ref {
				err = p.install(ctx, it.Name, ref)
			}
			results = append(results, provider.ApplyItemResult{Kind: a.Kind, Group: a.Group, Item: it.Name, Op: "add", Err: err})
		}
	}
	for _, m := range plan.Modifications {
		for _, c := range m.Changes {
			ref := herdrRef(m.RawSpec, c.ItemName)
			results = append(results, provider.ApplyItemResult{Kind: m.Kind, Group: m.Group, Item: c.ItemName, Op: "modify", Err: p.install(ctx, c.ItemName, ref)})
		}
	}
	for _, r := range plan.Removals {
		for _, it := range r.Items {
			var err error
			if cur, ok := inst[herdrKey(it.Name)]; ok {
				if _, stderr, runErr := cmdutil.RunSimpleFn(ctx, "herdr", "plugin", "uninstall", cur.ID); runErr != nil {
					err = fmt.Errorf("herdr plugin uninstall %s: %s: %w", cur.ID, strings.TrimSpace(stderr), runErr)
				}
			}
			results = append(results, provider.ApplyItemResult{Kind: r.Kind, Group: r.Group, Item: it.Name, Op: "remove", Err: err})
		}
	}
	return results, nil
}

// herdrRef returns the ref a spec gives for source ("" when absent).
func herdrRef(rawSpec any, source string) string {
	spec, _ := rawSpec.(resource.HerdrPluginsSpec)
	for _, pl := range spec.Plugins {
		if pl.Source == source {
			return pl.Ref
		}
	}
	return ""
}

// install runs herdr plugin install. On an installed GitHub plugin herdr
// replaces it, which is how a ref change is applied.
func (p *HerdrProvider) install(ctx context.Context, source, ref string) error {
	args := []string{"plugin", "install"}
	if ref != "" {
		args = append(args, "--ref", ref)
	}
	args = append(args, "--yes", source)
	if _, stderr, err := cmdutil.RunSimpleFn(ctx, "herdr", args...); err != nil {
		return fmt.Errorf("herdr %s: %s: %w", strings.Join(args, " "), strings.TrimSpace(stderr), err)
	}
	return nil
}

// Import is not supported; plan adopts installed plugins as additions.
func (p *HerdrProvider) Import(_ context.Context, _ string) (provider.ResourceState, error) {
	return provider.ResourceState{}, fmt.Errorf("import not supported for herdr")
}

// Discover implements provider.Discoverer.
func (p *HerdrProvider) Discover(ctx context.Context) ([]provider.DiscoveredItem, error) {
	inst, err := p.installed(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]provider.DiscoveredItem, 0, len(inst))
	for _, pl := range inst {
		out = append(out, provider.DiscoveredItem{Kind: resource.KindHerdrPlugins, Name: pl.Source, Version: short(pl.Commit)})
	}
	return out, nil
}
