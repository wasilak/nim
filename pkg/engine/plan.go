// Package engine: Plan logic extracted from engine.go
package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wasilak/nim/pkg/facts"
	"github.com/wasilak/nim/pkg/graph"
	"github.com/wasilak/nim/pkg/handlers"
	"github.com/wasilak/nim/pkg/modsource"
	"github.com/wasilak/nim/pkg/planctx"
	"github.com/wasilak/nim/pkg/profiles"
	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
	"github.com/wasilak/nim/pkg/state"
	"github.com/wasilak/nim/pkg/versionlock"
)

// PlanResult contains the result of a plan operation.
type PlanResult struct {
	CurrentState       *state.State
	ProviderPlans      map[string]provider.GroupPlan
	TotalAdditions     int
	TotalModifications int
	TotalRemovals      int
	TotalCleanup       int
	TotalInSync        int
	TotalDrifted       int
	HasChanges         bool
	// UnmatchedTargets are targets provided by the user that didn't match any resource
	UnmatchedTargets []string
	// DependencyOrder is the topological order of resources by NodeID.
	// Resources earlier in the slice must be applied before those later.
	DependencyOrder []graph.NodeID

	// DAG is the validated dependency graph built during planning.
	// Used by Apply to check per-node dependencies for skip propagation.
	DAG *graph.DAG

	// Namespace is the active namespace the plan was computed for.
	Namespace string

	// Handlers is the handler configuration; PendingHandlers are the
	// handlers this plan would trigger if every change succeeds.
	Handlers        *handlers.Set
	PendingHandlers []handlers.Trigger

	// Warnings are run-level warnings (handler configuration, state written
	// by another machine or profile).
	Warnings []string

	// Root is the dotfiles root the plan was computed from. RootNote says
	// when it is not on its default branch or has uncommitted changes
	// ("" otherwise, and for a root that is not a git repository).
	Root     string
	RootNote string

	// LockPending lists items whose nim.lock entry an apply would create or
	// change (used by --frozen-lock). Empty when there is no nim.lock.
	LockPending []string
}

// Plan loads state, parses resources, and generates plans from all providers.
// It accepts PlanOptions which can be used to target specific resources.
// Note: Plan show-diff context key lives in pkg/planctx to avoid
// import cycles between engine and providers.
func (e *Engine) Plan(ctx context.Context, opts PlanOptions) (*PlanResult, error) {
	// Load current state
	currentState, err := e.StateBackend.Load(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to load state: %w", err)
	}

	// Parse all resources from dotfiles
	resources, err := e.loadResources(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to load resources: %w", err)
	}

	// Filter resources by namespace BEFORE building DAG.
	// activeNS may itself be a /pattern/ regex when the user passes e.g.
	// NIM_NAMESPACE="/(default|work)/"; MatchesNamespaceFilter handles both cases.
	activeNS := opts.Namespace
	var filtered []resource.Resource
	var inactive []resource.ResourceGroup[any]
	for _, res := range resources {
		if e.isActive(res, activeNS) {
			filtered = append(filtered, res)
		} else {
			inactive = append(inactive, res.ToGroup())
		}
	}
	if len(filtered) != len(resources) {
		slog.Debug("filtered resources by namespace",
			"activeNamespace", activeNS,
			"total", len(resources),
			"included", len(filtered),
			"excluded", len(resources)-len(filtered))
	}

	replaceWarnings, err := replacedModules(resources, e.FrozenLock)
	if err != nil {
		return nil, err
	}
	if err := checkConflicts(filtered); err != nil {
		return nil, err
	}

	handlerSet, err := handlers.Build(resources, filtered)
	if err != nil {
		return nil, fmt.Errorf("handlers: %w", err)
	}
	// Handlers have no provider and no state; keep them out of the graph.
	resources = withoutHandlers(filtered)

	// Convert resources to groups
	resourceGroups := e.resourcesToGroups(resources)
	declared := sharedItemIndex(resourceGroups)

	// nim.lock: fill locked versions into enforce-kind items.
	var lockedIDs map[string]bool
	var lockWarnings, lockPending []string
	if path := e.lockPath(); path != "" {
		lock, exists, err := versionlock.Load(path)
		if err != nil {
			return nil, err
		}
		if exists {
			lockedIDs, lockWarnings, lockPending = applyLockToGroups(lock, resourceGroups, currentState)
		}
	}

	// Build dependency graph and validate it before proceeding.
	dag, err := graph.Build(resources)
	if err != nil {
		return nil, fmt.Errorf("failed to build dependency graph: %w", err)
	}
	dependencyOrder, err := dag.TopologicalOrder()
	if err != nil {
		return nil, fmt.Errorf("dependency error: %w", err)
	}

	// If targets provided, parse them. We'll not filter out resourceGroups here
	// (desired) because targets may refer to state-only groups. Instead we will
	// augment resourceGroups with synthetic groups based on state when needed
	// and detect unmatched targets against both desired resources and state.
	var targetMatches []TargetMatch
	var unmatched []string
	if len(opts.Targets) > 0 {
		var parseErr error
		targetMatches, parseErr = ParseTargets(opts.Targets)
		if parseErr != nil {
			return nil, parseErr
		}

		// For each parsed target, check if it matches any desired group/item.
		// If it doesn't but exists in state, add a synthetic empty desired group
		// so providers will produce plans for removals, and mark as matched.
		for i, raw := range opts.Targets {
			t := targetMatches[i]

			// Regex targets: skip unmatched detection (we can't know statically
			// which resources will match; filterPlanByTargets handles it).
			if t.IsRegex() {
				continue
			}

			found := false

			// Check desired groups (kind and group first; the item below)
			for _, g := range resourceGroups {
				if t.MatchesGroup(g.Kind, g.Name) {
					if t.Item == "" {
						found = true
						break
					}
					for _, it := range g.Items {
						if t.Matches(g.Kind, g.Name, it.Name) {
							found = true
							break
						}
					}
					if found {
						break
					}
				}
			}

			if found {
				continue
			}

			// Check state resources
			for _, s := range currentState.Resources {
				if t.MatchesGroup(s.Kind, s.Group) {
					if t.Item == "" {
						found = true
					} else {
						for _, it := range s.Items {
							if t.Matches(s.Kind, s.Group, it.Name) {
								found = true
								break
							}
						}
					}
				}

				if found {
					// If desired didn't contain this group, add a synthetic empty
					// group so provider.Reconcile will compute removals for items
					// present in state but not desired.
					existsInDesired := false
					for _, g := range resourceGroups {
						if strings.EqualFold(g.Kind, s.Kind) && strings.EqualFold(g.Name, s.Group) {
							existsInDesired = true
							break
						}
					}
					if !existsInDesired {
						resourceGroups = append(resourceGroups, resource.ResourceGroup[any]{
							Kind:  s.Kind,
							Name:  s.Group,
							Items: []resource.ResourceItem{},
						})
					}
					break
				}
			}

			if !found {
				unmatched = append(unmatched, raw)
			}
		}
	}

	// Filter resource groups to only targeted ones before reconciliation so
	// providers don't run expensive operations (e.g. brew info) for every group.
	if len(targetMatches) > 0 {
		resourceGroups = filterResourceGroupsByTargets(resourceGroups, targetMatches)
	}

	// Group resources by provider
	groupsByProvider := e.groupResourcesByProvider(resourceGroups)

	// Generate plans for each provider
	providerPlans := make(map[string]provider.GroupPlan)
	result := &PlanResult{
		CurrentState:    currentState,
		ProviderPlans:   providerPlans,
		DependencyOrder: dependencyOrder,
		DAG:             dag,
		Namespace:       activeNS,
		Root:            e.Config.DotfilesRoot,
		RootNote:        e.rootNote(ctx),
		Handlers:        handlerSet,
		Warnings:        append(slices.Clone(handlerSet.Warnings), currentState.Machine.MismatchWarnings(e.machineIdentity())...),
	}
	result.Warnings = append(result.Warnings, lockWarnings...)
	result.Warnings = append(result.Warnings, replaceWarnings...)

	if len(unmatched) > 0 {
		result.UnmatchedTargets = unmatched
	}

	// Leave out state of resources that are declared but not active here
	// (another namespace or profile, or metadata.when): they belong to other
	// machines and must not be removed. Groups that no manifest declares any
	// more stay in scope, so their removal is planned.
	scopedState := withoutInactiveGroups(currentState.Resources, inactive, resourceGroups)

	var (
		mu sync.Mutex
		wg sync.WaitGroup
	)
	ctxWithDiff := context.WithValue(ctx, planctx.PlanShowDiffKey, opts.ShowDiff)
	for providerName, prov := range e.Providers {
		providerGroups := groupsByProvider[providerName]
		providerState := e.filterStateForProvider(scopedState, providerName)
		// A provider with state but no active groups must still run: its
		// state-only groups are removals (the last manifest of a kind deleted).
		if len(providerGroups) == 0 && len(providerState) == 0 {
			continue
		}

		wg.Go(func() {
			plan := prov.Reconcile(ctxWithDiff, providerGroups, providerState)
			plan, notes := protectShared(plan, declared)
			if len(targetMatches) > 0 {
				plan = filterPlanByTargets(plan, targetMatches)
			}
			mu.Lock()
			result.Warnings = append(result.Warnings, notes...)
			providerPlans[providerName] = plan
			for _, add := range plan.Additions {
				result.TotalAdditions += len(add.Items)
			}
			for _, mod := range plan.Modifications {
				result.TotalModifications += len(mod.Changes)
			}
			for _, rem := range plan.Removals {
				result.TotalRemovals += len(rem.Items)
			}
			for _, cleanup := range plan.Cleanup {
				result.TotalCleanup += len(cleanup.Items)
			}
			for _, s := range plan.InSync {
				result.TotalInSync += len(s.Items)
			}
			result.TotalDrifted += len(plan.Drifted)
			mu.Unlock()
		})
	}
	wg.Wait()

	result.HasChanges = result.TotalAdditions > 0 || result.TotalModifications > 0 ||
		result.TotalRemovals > 0 || result.TotalCleanup > 0 || result.TotalDrifted > 0
	result.PendingHandlers = handlerSet.Triggers(plannedChanges(providerPlans))
	annotateLocked(providerPlans, lockedIDs)
	result.LockPending = pendingInPlan(lockPending, providerPlans)

	return result, nil
}

// machineIdentity returns the current hostname and primary profile.
func (e *Engine) machineIdentity() (hostname, profile string) {
	if e.TemplateContext == nil {
		return "", ""
	}
	if h, ok := e.TemplateContext.Facts.Get("hostname"); ok {
		hostname = fmt.Sprint(h)
	}
	return hostname, e.TemplateContext.Profile
}

// machineRecord is stored in state on apply.
func (e *Engine) machineRecord() *state.Machine {
	hostname, profile := e.machineIdentity()
	if hostname == "" {
		return nil
	}
	m := &state.Machine{Hostname: hostname, Profile: profile, AppliedAt: time.Now().UTC()}
	h := sha256.New()
	flat := e.TemplateContext.Facts.Flatten()
	for _, k := range e.TemplateContext.Facts.Keys() {
		fmt.Fprintf(h, "%s=%v\n", k, flat[k])
	}
	m.FactsHash = hex.EncodeToString(h.Sum(nil))
	return m
}

// pendingInPlan keeps the lock-pending IDs that the plan actually changes.
func pendingInPlan(pending []string, plans map[string]provider.GroupPlan) []string {
	if len(pending) == 0 {
		return nil
	}
	changing := map[string]bool{}
	for _, c := range plannedChanges(plans) {
		changing[c.ID()] = true
	}
	var out []string
	for _, id := range pending {
		if changing[id] {
			out = append(out, id)
		}
	}
	return out
}

// withoutHandlers drops Handler resources.
func withoutHandlers(resources []resource.Resource) []resource.Resource {
	out := make([]resource.Resource, 0, len(resources))
	for _, r := range resources {
		if r.GetKind() != resource.KindHandler {
			out = append(out, r)
		}
	}
	return out
}

// plannedChanges lists every item a plan would add, modify, remove or fix.
func plannedChanges(plans map[string]provider.GroupPlan) []handlers.Change {
	var out []handlers.Change
	for _, p := range plans {
		for _, a := range p.Additions {
			for _, it := range a.Items {
				out = append(out, handlers.Change{Kind: a.Kind, Group: a.Group, Item: it.Name})
			}
		}
		for _, m := range p.Modifications {
			for _, c := range m.Changes {
				out = append(out, handlers.Change{Kind: m.Kind, Group: m.Group, Item: c.ItemName})
			}
		}
		for _, r := range p.Removals {
			for _, it := range r.Items {
				out = append(out, handlers.Change{Kind: r.Kind, Group: r.Group, Item: it.Name})
			}
		}
		for _, d := range p.Drifted {
			out = append(out, handlers.Change{Kind: d.Kind, Group: d.Group, Item: d.Item})
		}
	}
	return out
}

// LoadActiveResources parses all manifests and returns the resources that
// match the active namespace. It runs no provider.
func (e *Engine) LoadActiveResources(ctx context.Context, activeNS string) ([]resource.Resource, error) {
	resources, err := e.loadResources(ctx)
	if err != nil {
		return nil, err
	}
	var out []resource.Resource
	for _, res := range resources {
		if e.isActive(res, activeNS) {
			out = append(out, res)
		}
	}
	return out, nil
}

// isActive reports whether res matches the namespace filter and its
// metadata.when condition (evaluated against machine facts).
func (e *Engine) isActive(res resource.Resource, activeNS string) bool {
	if !resource.MatchesNamespaceFilter(res, activeNS) {
		return false
	}
	when := res.GetMetadata().When
	if when == nil {
		return true
	}
	var fs facts.Facts
	if e.TemplateContext != nil {
		fs = e.TemplateContext.Facts
	}
	ok, err := profiles.Match(when, fs)
	if err != nil { // validated at load; treat a late error as "not active"
		slog.Warn("metadata.when failed", "resource", res.GetKind()+"/"+res.GetMetadata().Name, "err", err)
		return false
	}
	return ok
}

// ActiveNamespace returns the namespace filter for this run: an explicit
// --namespace/NIM_NAMESPACE wins, then the active profiles (plus "default"),
// then "default".
func (e *Engine) ActiveNamespace(explicit string) string {
	if explicit != "" {
		return explicit
	}
	if e.TemplateContext != nil {
		if f := e.TemplateContext.ProfileInfo.NamespaceFilter(); f != "" {
			return f
		}
	}
	return "default"
}

// TemplateNamespace is the value templates see as .Namespace: the explicit
// namespace, else the primary profile, else "default".
func (e *Engine) TemplateNamespace(explicit string) string {
	if explicit != "" {
		return explicit
	}
	if e.TemplateContext != nil && e.TemplateContext.Profile != "" {
		return e.TemplateContext.Profile
	}
	return "default"
}

// LoadHandlers returns the handler set for the active namespace.
func (e *Engine) LoadHandlers(ctx context.Context, activeNS string) (*handlers.Set, error) {
	all, err := e.loadResources(ctx)
	if err != nil {
		return nil, err
	}
	var active []resource.Resource
	for _, res := range all {
		if e.isActive(res, activeNS) {
			active = append(active, res)
		}
	}
	return handlers.Build(all, active)
}

// loadResources parses all resource files from the dotfiles directory and the
// modules they declare. Git modules are fetched and pinned through ctx.
func (e *Engine) loadResources(ctx context.Context) ([]resource.Resource, error) {
	loader := resource.NewLoader(e.Config.DotfilesRoot, e.TemplateContext)
	loader.SetModuleResolver(e.moduleResolver(ctx))
	loader.SetModuleReplace(e.Config.Modules.Replace)
	return loader.LoadResources()
}

// moduleResolver fetches git modules into ~/.nim/modules and pins them in
// nim.lock.
func (e *Engine) moduleResolver(ctx context.Context) *modsource.Resolver {
	cache := e.ModulesDir
	if cache == "" {
		if home, err := os.UserHomeDir(); err == nil {
			cache = filepath.Join(home, ".nim", "modules")
		}
	}
	return &modsource.Resolver{Ctx: ctx, CacheDir: cache, LockPath: e.lockPath(), Frozen: e.FrozenLock}
}

// resourcesToGroups converts Resources to ResourceGroups
func (e *Engine) resourcesToGroups(resources []resource.Resource) []resource.ResourceGroup[any] {
	var groups []resource.ResourceGroup[any]
	for _, res := range resources {
		groups = append(groups, res.ToGroup())
	}
	return groups
}

// groupResourcesByProvider groups resource groups by their provider type.
func (e *Engine) groupResourcesByProvider(groups []resource.ResourceGroup[any]) map[string][]resource.ResourceGroup[any] {
	grouped := make(map[string][]resource.ResourceGroup[any])

	for _, group := range groups {
		// Look up provider by kind from the registry. If not registered, skip.
		if provName, ok := provider.ProviderNameForKind(group.Kind); ok {
			grouped[provName] = append(grouped[provName], group)
		}
	}

	return grouped
}

// withoutInactiveGroups drops state entries whose {Kind, Group} belongs to a
// declared but inactive resource (and to no active one).
func withoutInactiveGroups(state []provider.ResourceState, inactive, active []resource.ResourceGroup[any]) []provider.ResourceState {
	type key struct{ kind, group string }
	activeKeys := make(map[key]bool, len(active))
	for _, g := range active {
		activeKeys[key{g.Kind, g.Name}] = true
	}
	skip := make(map[key]bool, len(inactive))
	for _, g := range inactive {
		if k := (key{g.Kind, g.Name}); !activeKeys[k] {
			skip[k] = true
		}
	}
	out := make([]provider.ResourceState, 0, len(state))
	for _, s := range state {
		if !skip[key{s.Kind, s.Group}] {
			out = append(out, s)
		}
	}
	return out
}

// filterStateForProvider filters state entries for a specific provider.
func (e *Engine) filterStateForProvider(stateResources []provider.ResourceState, providerName string) []provider.ResourceState {
	var filtered []provider.ResourceState

	// Build a reverse mapping: kind -> providerName is in registry. Filter
	// stateResources by asking the registry which provider handles each kind.
	for _, s := range stateResources {
		if provName, ok := provider.ProviderNameForKind(s.Kind); ok && provName == providerName {
			filtered = append(filtered, s)
		}
	}

	return filtered
}
