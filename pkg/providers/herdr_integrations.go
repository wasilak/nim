package providers

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/wasilak/nim/pkg/cmdutil"
	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
)

// HerdrIntegrationProvider manages HerdrIntegrations with the herdr CLI.
// Status comes from `herdr integration status`, which has no JSON output.
type HerdrIntegrationProvider struct {
	// lookPath finds executables (tests replace it).
	lookPath func(string) string
}

// NewHerdrIntegrationProvider creates a HerdrIntegrationProvider.
func NewHerdrIntegrationProvider() *HerdrIntegrationProvider {
	return &HerdrIntegrationProvider{lookPath: cmdutil.CheckExecutable}
}

// Name returns the provider name.
func (p *HerdrIntegrationProvider) Name() string { return "herdr-integration" }

// Available reports whether the herdr CLI is on PATH.
func (p *HerdrIntegrationProvider) Available() (bool, string) {
	if p.lookPath("herdr") == "" {
		return false, "herdr not found in PATH; install it from https://herdr.dev"
	}
	return true, "herdr found"
}

// herdrIntegration is one line of `herdr integration status`.
type herdrIntegration struct {
	State   string // "current", "outdated", "needs repair" or "not installed"
	Version string // installed version ("v11", "legacy"), "" when not installed
	Detail  string // the whole state text, e.g. "outdated (v9 < v11)"
}

// herdrStatusLine matches "claude: current (v11) (/path)" and
// "letta (experimental): not installed (/path)" (herdr 0.9.5).
var herdrStatusLine = regexp.MustCompile(`^([a-z0-9-]+)(?: \([^)]*\))?: (current|outdated|needs repair|not installed)(?: \((\S+)[^)]*\))? \(`)

// integrations parses `herdr integration status` into target → status.
func (p *HerdrIntegrationProvider) integrations(ctx context.Context) (map[string]herdrIntegration, error) {
	stdout, stderr, err := cmdutil.RunSimpleFn(ctx, "herdr", "integration", "status")
	if err != nil {
		return nil, fmt.Errorf("herdr integration status: %s: %w", strings.TrimSpace(stderr), err)
	}
	out := map[string]herdrIntegration{}
	for line := range strings.SplitSeq(stdout, "\n") {
		m := herdrStatusLine.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		// The state text without the trailing " (/path)".
		_, rest, _ := strings.Cut(strings.TrimSpace(line), ": ")
		out[m[1]] = herdrIntegration{State: m[2], Version: m[3], Detail: rest[:strings.LastIndex(rest, " (")]}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("herdr integration status: no integrations in the output")
	}
	return out, nil
}

// Reconcile compares the desired integrations with `herdr integration status`.
func (p *HerdrIntegrationProvider) Reconcile(ctx context.Context, desired []resource.ResourceGroup[any], state []provider.ResourceState) provider.GroupPlan {
	var plan provider.GroupPlan
	stateIndex := provider.IndexStateByGroup(state, resource.KindHerdrIntegrations)
	var status map[string]herdrIntegration
	var statusErr error
	loaded := false
	for _, g := range desired {
		if g.Kind != resource.KindHerdrIntegrations {
			continue
		}
		groupID := g.Kind + "/" + g.Name
		if !loaded {
			status, statusErr = p.integrations(ctx)
			loaded = true
		}
		if statusErr != nil {
			plan.Warnings = append(plan.Warnings, provider.PlanWarning{GroupID: groupID, Severity: "error", Message: statusErr.Error()})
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
			cur, known := status[it.Name]
			_, tracked := inState[it.Name]
			switch {
			case !known:
				plan.Warnings = append(plan.Warnings, provider.PlanWarning{GroupID: groupID, ItemID: it.Name, Severity: "error",
					Message: "unknown integration target; see `herdr integration install --help`"})
			case cur.State == "not installed", !tracked:
				// Missing: install. Installed but untracked: Apply adopts a current one.
				adds = append(adds, it)
			case cur.State != "current":
				mods = append(mods, provider.ItemChange{ItemName: it.Name, OldState: inState[it.Name],
					NewState: resource.ItemState{Name: it.Name, Status: "present"}, Diff: cur.Detail})
			default:
				sync = append(sync, resource.ItemState{Name: it.Name, Version: cur.Version, Status: "present"})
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
			plan.Modifications = append(plan.Modifications, provider.GroupModification{Kind: g.Kind, Group: g.Name, Changes: mods})
		}
		if len(removals) > 0 {
			plan.Removals = append(plan.Removals, provider.GroupRemoval{Kind: g.Kind, Group: g.Name, Items: removals})
		}
		if len(sync) > 0 && len(adds)+len(mods)+len(removals) == 0 {
			plan.InSync = append(plan.InSync, provider.GroupState{Kind: g.Kind, Group: g.Name, Items: sync})
		}
	}
	// Groups only in state: uninstall their integrations.
	mergePlan(&plan, provider.BaseReconcile(resource.KindHerdrIntegrations, nil, statesNotIn(state, desired, resource.KindHerdrIntegrations), nil, nil))
	return plan
}

// Apply installs, reinstalls (outdated), adopts or uninstalls integrations.
func (p *HerdrIntegrationProvider) Apply(ctx context.Context, plan provider.GroupPlan) ([]provider.ApplyItemResult, error) {
	var results []provider.ApplyItemResult
	if len(plan.Additions)+len(plan.Modifications)+len(plan.Removals) == 0 {
		return results, nil
	}
	status, err := p.integrations(ctx)
	if err != nil {
		return nil, err
	}
	run := func(op, target string) error {
		if _, stderr, err := cmdutil.RunSimpleFn(ctx, "herdr", "integration", op, target); err != nil {
			return fmt.Errorf("herdr integration %s %s: %s: %w", op, target, strings.TrimSpace(stderr), err)
		}
		return nil
	}
	for _, a := range plan.Additions {
		for _, it := range a.Items {
			var err error
			if status[it.Name].State != "current" {
				err = run("install", it.Name)
			}
			results = append(results, provider.ApplyItemResult{Kind: a.Kind, Group: a.Group, Item: it.Name, Op: "add", Err: err})
		}
	}
	for _, m := range plan.Modifications {
		for _, c := range m.Changes {
			results = append(results, provider.ApplyItemResult{Kind: m.Kind, Group: m.Group, Item: c.ItemName, Op: "modify", Err: run("install", c.ItemName)})
		}
	}
	for _, r := range plan.Removals {
		for _, it := range r.Items {
			var err error
			if s, ok := status[it.Name]; ok && s.State != "not installed" {
				err = run("uninstall", it.Name)
			}
			results = append(results, provider.ApplyItemResult{Kind: r.Kind, Group: r.Group, Item: it.Name, Op: "remove", Err: err})
		}
	}
	return results, nil
}

// Import is not supported; plan adopts installed integrations as additions.
func (p *HerdrIntegrationProvider) Import(_ context.Context, _ string) (provider.ResourceState, error) {
	return provider.ResourceState{}, fmt.Errorf("import not supported for herdr-integration")
}

// Discover implements provider.Discoverer.
func (p *HerdrIntegrationProvider) Discover(ctx context.Context) ([]provider.DiscoveredItem, error) {
	status, err := p.integrations(ctx)
	if err != nil {
		return nil, err
	}
	var out []provider.DiscoveredItem
	for target, s := range status {
		if s.State != "not installed" {
			out = append(out, provider.DiscoveredItem{Kind: resource.KindHerdrIntegrations, Name: target, Version: s.Version})
		}
	}
	return out, nil
}
