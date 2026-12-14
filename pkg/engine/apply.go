package engine

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/wasilak/nim/pkg/graph"
	"github.com/wasilak/nim/pkg/handlers"
	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/providers"
	"github.com/wasilak/nim/pkg/resource"
	"github.com/wasilak/nim/pkg/state"
	"github.com/wasilak/nim/pkg/style"
	"github.com/wasilak/nim/pkg/textregion"
)

// Apply executes the planned changes.
// Note: The plan result only contains resources matching the active namespace,
// as filtering happens during the Plan phase. Non-matching resources are
// not removed from state — they are simply excluded from this operation.
func (e *Engine) Apply(ctx context.Context, result *PlanResult, opts ApplyOptions) error {
	if !result.HasChanges {
		return nil
	}

	if !opts.Confirm {
		return fmt.Errorf("apply not confirmed")
	}
	if opts.FrozenLock && len(result.LockPending) > 0 {
		return fmt.Errorf("--frozen-lock: apply would change nim.lock for %s", strings.Join(result.LockPending, ", "))
	}

	// Load existing state first
	existingState, err := e.StateBackend.Load(ctx)
	if err != nil {
		return fmt.Errorf("failed to load existing state: %w", err)
	}

	stateToSave := existingState
	if stateToSave.Resources == nil {
		stateToSave = state.NewState()
	}

	// STEP 1: Process cleanup items first (state-only, always succeeds)
	// These are items that exist in state but not in config and not installed
	for _, plan := range result.ProviderPlans {
		for _, cleanup := range plan.Cleanup {
			// Find the resource group in state
			for i, res := range stateToSave.Resources {
				if res.Kind == cleanup.Kind && res.Group == cleanup.Group {
					// Remove cleanup items from this resource group
					newItems := make([]resource.ItemState, 0)
					for _, item := range res.Items {
						shouldKeep := true
						for _, cleanupItem := range cleanup.Items {
							if item.Name == cleanupItem.Name {
								shouldKeep = false
								break
							}
						}
						if shouldKeep {
							newItems = append(newItems, item)
						}
					}
					stateToSave.Resources[i].Items = newItems
					break
				}
			}
		}
	}

	// Save state after cleanup processing (cleanup always succeeds)
	if err := e.StateBackend.Save(ctx, stateToSave); err != nil {
		return fmt.Errorf("failed to save state after cleanup: %w", err)
	}

	// STEP 2: Execute provider changes in dependency order.
	type failureEntry struct {
		Resource string
		Err      error
	}
	var failures []failureEntry

	// failedNodes tracks NodeIDs that failed or were skipped; used to propagate
	// skips to dependents.
	failedNodes := make(map[graph.NodeID]bool)

	// succeededItems tracks individual items that applied without error.
	// Keyed by "kind/group/itemName" so that a single failure in a group
	// does not prevent state from being saved for the other items that succeeded.
	type kindGroup struct{ kind, group string }
	succeededItems := make(map[string]bool)

	// changedItemsWithNotes tracks items that were changed (added or modified) and have notes.
	// Keyed by "kind/group/itemName" with the notes value.
	changedItemsWithNotes := make(map[string]string)

	// changed lists items that applied without error, for handler triggers.
	var changed []handlers.Change

	// parseNodeID splits a NodeID of the form "Kind/Group" into its two parts.
	parseNodeID := func(id graph.NodeID) (kind, group string) {
		s := string(id)
		parts := strings.SplitN(s, "/", 2)
		if len(parts) == 2 {
			return parts[0], parts[1]
		}
		return "", ""
	}

	// buildGroupPlan filters the provider plan to a single (kind, group) pair.
	buildGroupPlan := func(plan provider.GroupPlan, kind, group string) provider.GroupPlan {
		var out provider.GroupPlan
		for _, a := range plan.Additions {
			if a.Kind == kind && a.Group == group {
				out.Additions = append(out.Additions, a)
			}
		}
		for _, m := range plan.Modifications {
			if m.Kind == kind && m.Group == group {
				out.Modifications = append(out.Modifications, m)
			}
		}
		for _, r := range plan.Removals {
			if r.Kind == kind && r.Group == group {
				out.Removals = append(out.Removals, r)
			}
		}
		return out
	}

	// collectAllItemNames returns all item names from a group plan, for fatal-error reporting.
	collectAllItemNames := func(gp provider.GroupPlan, kind, group string) []string {
		var names []string
		for _, a := range gp.Additions {
			for _, it := range a.Items {
				names = append(names, it.Name)
			}
		}
		for _, m := range gp.Modifications {
			for _, c := range m.Changes {
				names = append(names, c.ItemName)
			}
		}
		for _, r := range gp.Removals {
			for _, it := range r.Items {
				names = append(names, it.Name)
			}
		}
		return names
	}

	// applyGroup executes all plan entries (adds, modifies, removes) for a single
	// (kind, group) pair in one provider call and returns whether all operations succeeded.
	applyGroup := func(providerName, kind, group string) bool {
		prov, exists := e.Providers[providerName]
		plan := result.ProviderPlans[providerName]
		if !exists {
			dummyErr := fmt.Errorf("provider %s not found", providerName)
			for _, a := range plan.Additions {
				if a.Kind != kind || a.Group != group {
					continue
				}
				for _, it := range a.Items {
					failures = append(failures, failureEntry{Resource: failureID(kind, group, it.Name), Err: dummyErr})
				}
			}
			return false
		}

		groupPlan := buildGroupPlan(plan, kind, group)

		// Announce all items starting
		for _, a := range groupPlan.Additions {
			for _, it := range a.Items {
				if opts.OnItemStart != nil {
					opts.OnItemStart(kind, group, it.Name)
				}
			}
		}
		for _, m := range groupPlan.Modifications {
			for _, c := range m.Changes {
				if opts.OnItemStart != nil {
					opts.OnItemStart(kind, group, c.ItemName)
				}
			}
		}
		for _, r := range groupPlan.Removals {
			for _, it := range r.Items {
				if opts.OnItemStart != nil {
					opts.OnItemStart(kind, group, it.Name)
				}
			}
		}

		itemResults, fatalErr := prov.Apply(ctx, groupPlan)

		if fatalErr != nil {
			allItems := collectAllItemNames(groupPlan, kind, group)
			for _, name := range allItems {
				if opts.OnItemComplete != nil {
					opts.OnItemComplete(kind, group, name, fatalErr)
				}
				failures = append(failures, failureEntry{Resource: failureID(kind, group, name), Err: fatalErr})
			}
			return false
		}

		ok := true
		for _, r := range itemResults {
			if opts.OnItemComplete != nil {
				opts.OnItemComplete(r.Kind, r.Group, r.Item, r.Err)
			}
			if r.Err != nil {
				failures = append(failures, failureEntry{Resource: failureID(r.Kind, r.Group, r.Item), Err: r.Err})
				ok = false
			} else {
				succeededItems[fmt.Sprintf("%s/%s/%s", r.Kind, r.Group, r.Item)] = true
				changed = append(changed, handlers.Change{Kind: r.Kind, Group: r.Group, Item: r.Item})

				// Check if this item was changed (addition or modification) and has notes
				itemKey := fmt.Sprintf("%s/%s/%s", r.Kind, r.Group, r.Item)
				for _, a := range groupPlan.Additions {
					for _, it := range a.Items {
						if it.Name == r.Item && it.Notes != "" {
							changedItemsWithNotes[itemKey] = it.Notes
							break
						}
					}
				}
				for _, m := range groupPlan.Modifications {
					for _, c := range m.Changes {
						if c.ItemName == r.Item && c.NewState.Notes != "" {
							changedItemsWithNotes[itemKey] = c.NewState.Notes
							break
						}
					}
				}
			}
		}
		return ok
	}

	// Pass 1: process groups in topological (dependency) order.
	processedGroups := make(map[kindGroup]bool)
	for _, nodeID := range result.DependencyOrder {
		kind, group := parseNodeID(nodeID)
		if kind == "" {
			continue
		}
		kg := kindGroup{kind, group}
		processedGroups[kg] = true

		// Check if any direct dependency failed; skip this group if so.
		depFailed := false
		if result.DAG != nil {
			for _, dep := range result.DAG.DependenciesOf(nodeID) {
				if failedNodes[dep] {
					depFailed = true
					break
				}
			}
		}

		provName, ok := provider.ProviderNameForKind(kind)
		if !ok {
			continue // no provider — no plan entries for this kind
		}

		if depFailed {
			failedNodes[nodeID] = true
			// Record the skip in the provider plan for visibility.
			plan := result.ProviderPlans[provName]
			plan.Skipped = append(plan.Skipped, provider.GroupSkip{
				Kind:   kind,
				Group:  group,
				Reason: "dependency failed",
			})
			result.ProviderPlans[provName] = plan
			continue
		}

		if !applyGroup(provName, kind, group) {
			failedNodes[nodeID] = true
		}
	}

	// Pass 2: process any groups not covered by DependencyOrder (e.g. synthetic
	// target groups added after DAG building).
	for provName, plan := range result.ProviderPlans {
		allKGs := make(map[kindGroup]bool)
		for _, a := range plan.Additions {
			allKGs[kindGroup{a.Kind, a.Group}] = true
		}
		for _, m := range plan.Modifications {
			allKGs[kindGroup{m.Kind, m.Group}] = true
		}
		for _, r := range plan.Removals {
			allKGs[kindGroup{r.Kind, r.Group}] = true
		}
		for kg := range allKGs {
			if processedGroups[kg] {
				continue
			}
			processedGroups[kg] = true
			applyGroup(provName, kg.kind, kg.group)
		}
	}

	// STEP 3: Update state with successful provider operations
	appliedAt := time.Now().UTC()
	for _, plan := range result.ProviderPlans {
		// InSync groups always update state (they require no apply action).
		for _, inSync := range plan.InSync {
			stateToSave.SetResourceGroup(provider.ResourceState{
				Kind:  inSync.Kind,
				Group: inSync.Group,
				Items: inSync.Items,
			})
		}

		// Additions: persist state for each item that succeeded individually.
		for _, addition := range plan.Additions {
			var items []resource.ItemState
			for _, item := range addition.Items {
				if !succeededItems[fmt.Sprintf("%s/%s/%s", addition.Kind, addition.Group, item.Name)] {
					continue
				}
				checksum := e.fileChecksum(item.FileExtra)
				items = append(items, resource.ItemState{
					Name:      item.Name,
					Version:   item.Version,
					Status:    "present",
					Checksum:  checksum,
					Notes:     item.Notes,
					AppliedAt: appliedAt,
				})
			}
			if len(items) > 0 {
				stateToSave.SetResourceGroup(provider.ResourceState{
					Kind:  addition.Kind,
					Group: addition.Group,
					Items: items,
				})
			}
		}

		// Modifications: persist state for each item that succeeded individually.
		for _, modification := range plan.Modifications {
			for _, change := range modification.Changes {
				if !succeededItems[fmt.Sprintf("%s/%s/%s", modification.Kind, modification.Group, change.ItemName)] {
					continue
				}
				checksum := e.fileChecksum(change.NewState.FileExtra)

				updated := false
				for gi := range stateToSave.Resources {
					r := &stateToSave.Resources[gi]
					if r.Kind != modification.Kind || r.Group != modification.Group {
						continue
					}
					for ii := range r.Items {
						if r.Items[ii].Name == change.ItemName {
							r.Items[ii].Checksum = checksum
							r.Items[ii].Status = "present"
							r.Items[ii].AppliedAt = appliedAt
							updated = true
							break
						}
					}
					break
				}

				if !updated {
					stateToSave.SetResourceGroup(provider.ResourceState{
						Kind:  modification.Kind,
						Group: modification.Group,
						Items: []resource.ItemState{
							{Name: change.ItemName, Version: "", Checksum: checksum, Status: "present", Notes: change.NewState.Notes, AppliedAt: appliedAt},
						},
					})
				}
			}
		}

		// Removals: persist state removal for each item that succeeded individually.
		for _, removal := range plan.Removals {
			for _, it := range removal.Items {
				if !succeededItems[fmt.Sprintf("%s/%s/%s", removal.Kind, removal.Group, it.Name)] {
					continue
				}
				stateToSave.RemoveResourceItem(removal.Kind, removal.Group, it.Name)
			}
		}
	}

	if m := e.machineRecord(); m != nil {
		stateToSave.Machine = m
	}
	if err := e.StateBackend.Save(ctx, stateToSave); err != nil {
		return fmt.Errorf("failed to save state: %w", err)
	}

	// nim.lock: record versions of what changed (only when the lock exists).
	changedIDs := make(map[string]bool, len(changed))
	for _, c := range changed {
		changedIDs[c.ID()] = true
	}
	if err := e.updateLockAfterApply(ctx, result, changedIDs); err != nil {
		fmt.Fprintf(os.Stderr, "%s updating nim.lock: %v\n", style.Warning.Render("Warning:"), err)
	}

	// STEP 4: run handlers notified by items that changed successfully.
	handlerFailures := 0
	if !opts.NoHandlers {
		handlerFailures = e.runHandlers(ctx, result, changed, opts)
	}

	// Collect all skipped groups across provider plans.
	var skippedGroups []provider.GroupSkip
	for _, plan := range result.ProviderPlans {
		skippedGroups = append(skippedGroups, plan.Skipped...)
	}

	// Display results
	fmt.Println()
	if len(failures) > 0 {
		successCount := len(succeededItems)

		// If caller provided OnMessage, publish a concise summary message so
		// the UI can show it via spinner; otherwise fall back to the existing
		// multi-line output behavior.
		if opts.OnMessage != nil {
			if successCount == 0 {
				opts.OnMessage(MessageLevelError, fmt.Sprintf("Apply failed: %d failed", len(failures)))
			} else {
				msg := fmt.Sprintf("Apply completed with %d succeeded, %d failed", successCount, len(failures))
				if len(skippedGroups) > 0 {
					msg = fmt.Sprintf("%s, %d skipped", msg, len(skippedGroups))
				}
				opts.OnMessage(MessageLevelWarning, msg)
			}
		} else {
			fmt.Println()
			if successCount == 0 {
				fmt.Println(style.Error.Render("✖ Apply failed"))
				fmt.Println()
				fmt.Printf("All %d resources failed to apply\n", len(failures))
			} else {
				fmt.Println(style.Warning.Render("⚠ Apply completed with errors"))
				fmt.Println()
				fmt.Println(style.Iconf(style.StyledIconSuccess, style.Success, "%d succeeded", successCount))
				fmt.Println(style.Iconf(style.StyledIconError, style.Error, "%d failed", len(failures)))
				if len(skippedGroups) > 0 {
					fmt.Println(style.Iconf(style.IconWarning, style.Warning, "%d skipped (dependency failed)", len(skippedGroups)))
				}
			}
		}

		fmt.Println()
		fmt.Println(style.Bold.Render("Failed resources:"))
		fmt.Println()
		for _, f := range failures {
			fmt.Printf("  %s %s\n", style.Error.Render("•"), style.DimStyle.Render(f.Resource))
			errLines := strings.Split(f.Err.Error(), "\n")
			for _, line := range errLines {
				fmt.Printf("    %s\n", style.Error.Render(line))
			}
			fmt.Println()
		}
		if len(skippedGroups) > 0 {
			fmt.Println(style.Bold.Render("Skipped resources:"))
			fmt.Println()
			for _, s := range skippedGroups {
				fmt.Printf("  %s %s/%s — %s\n",
					style.Warning.Render("•"),
					style.DimStyle.Render(s.Kind),
					style.DimStyle.Render(s.Group),
					s.Reason,
				)
			}
			fmt.Println()
		}
		// Return simple error indicator - details already shown
		return fmt.Errorf("apply completed with %d error(s)", len(failures)+handlerFailures)
	}

	// Print notes from changed items (Homebrew-style caveats)
	if len(changedItemsWithNotes) > 0 {
		fmt.Println()
		fmt.Println(style.Info.Render("┌─ Notes "))
		for itemKey, notes := range changedItemsWithNotes {
			// itemKey is "kind/group/itemName"
			parts := strings.Split(itemKey, "/")
			if len(parts) == 3 {
				fmt.Printf("│\n│  %s:\n", style.Bold.Render(parts[0]+"/"+parts[1]+"["+parts[2]+"]"))
				// Indent notes properly
				lines := strings.Split(notes, "\n")
				for _, line := range lines {
					fmt.Printf("│    %s\n", line)
				}
			}
		}
		fmt.Println(style.Info.Render("└─────────────────────────────────────────"))
	}

	if handlerFailures > 0 {
		return fmt.Errorf("changes applied, but %d handler(s) failed", handlerFailures)
	}

	// Success path: notify via OnMessage when available for spinner UI.
	if opts.OnMessage != nil {
		// Use OnMessage to surface success to the spinner UI. The spinner
		// run loop will avoid printing duplicate success messages when the
		// last transient message is already a success-level summary.
		opts.OnMessage(MessageLevelSuccess, "Apply complete! All resources synchronized")
		return nil
	}

	// If no OnMessage was provided, print a concise success line once.
	fmt.Println(style.Iconf(style.StyledIconSuccess, style.Success, "Changes applied successfully."))
	return nil
}

// runHandlers runs the handlers triggered by changed items, prints their
// results and returns the number of failures.
func (e *Engine) runHandlers(ctx context.Context, result *PlanResult, changed []handlers.Change, opts ApplyOptions) int {
	triggers := result.Handlers.Triggers(changed)
	if len(triggers) == 0 {
		return 0
	}
	profile := ""
	if e.TemplateContext != nil {
		profile = e.TemplateContext.Profile
	}
	results := result.Handlers.Run(ctx, triggers, handlers.RunOptions{
		Namespace: result.Namespace,
		Profile:   profile,
		OnStart: func(name string) {
			if opts.OnMessage != nil {
				opts.OnMessage(MessageLevelInfo, "Running handler "+name)
			}
		},
	})
	fmt.Println()
	fmt.Println(style.Bold.Render("Handlers:"))
	failed := 0
	for _, r := range results {
		if r.Err == nil {
			fmt.Printf("  %s %s %s\n", style.Success.Render("↻"), r.Name, style.DimStyle.Render(fmt.Sprintf("(%s)", r.Duration.Round(time.Millisecond))))
			continue
		}
		failed++
		fmt.Printf("  %s %s: %s\n", style.Error.Render("✖"), r.Name, style.Error.Render(r.Err.Error()))
		if strings.TrimSpace(r.Exec.Stderr) != "" {
			for _, line := range handlers.LastLines(r.Exec.Stderr, 20) {
				fmt.Printf("      %s\n", style.DimStyle.Render(line))
			}
		}
	}
	return failed
}

// fileChecksum returns the state checksum of a managed file's destination,
// or "" for non-file items and unreadable files.
func (e *Engine) fileChecksum(fe *resource.FileItemExtra) string {
	if fe == nil || fe.Destination == "" {
		return ""
	}
	global := textregion.DefaultMarkers()
	if e.Config != nil {
		global = e.Config.Files.IgnoreMarkers.Markers()
	}
	sum, err := providers.FileChecksum(fe.Destination, providers.ResolveMarkers(fe, global))
	if err != nil {
		return ""
	}
	return sum
}

// failureID names a failed item in the apply report: "Kind/group/item", with
// the module chain in front for a group in a module.
func failureID(kind, group, item string) string {
	return resource.FormatAddress(kind, group, "") + "/" + item
}
