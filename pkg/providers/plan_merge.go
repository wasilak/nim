package providers

import (
	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
)

// mergePlan appends every section of sub to plan.
func mergePlan(plan *provider.GroupPlan, sub provider.GroupPlan) {
	plan.Additions = append(plan.Additions, sub.Additions...)
	plan.Modifications = append(plan.Modifications, sub.Modifications...)
	plan.Removals = append(plan.Removals, sub.Removals...)
	plan.Cleanup = append(plan.Cleanup, sub.Cleanup...)
	plan.InSync = append(plan.InSync, sub.InSync...)
	plan.Drifted = append(plan.Drifted, sub.Drifted...)
	plan.Warnings = append(plan.Warnings, sub.Warnings...)
	plan.Errors = append(plan.Errors, sub.Errors...)
}

// stateFor returns the state entries of one group.
func stateFor(state []provider.ResourceState, group string) []provider.ResourceState {
	var out []provider.ResourceState
	for _, s := range state {
		if s.Group == group {
			out = append(out, s)
		}
	}
	return out
}

// statesNotIn returns state groups of kind that no desired group declares.
func statesNotIn(state []provider.ResourceState, desired []resource.ResourceGroup[any], kind string) []provider.ResourceState {
	names := map[string]bool{}
	for _, g := range desired {
		names[g.Name] = true
	}
	var out []provider.ResourceState
	for _, s := range state {
		if s.Kind == kind && !names[s.Group] {
			out = append(out, s)
		}
	}
	return out
}
