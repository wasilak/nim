package ui

import (
	"encoding/json"
	"fmt"
	"github.com/wasilak/nim/pkg/diff"
	"github.com/wasilak/nim/pkg/engine"
	"github.com/wasilak/nim/pkg/output"
	"github.com/wasilak/nim/pkg/resource"
	"github.com/wasilak/nim/pkg/style"
	"os"
	"strings"
)

// DisplayPlanResult handles displaying a PlanResult in plain, tree, or JSON modes.
func DisplayPlanResult(result *engine.PlanResult, outputFormat output.Format, showDiff bool) error {
	switch outputFormat {
	case output.FormatJSON:
		out := PlanOutput{
			Summary: SummaryStats{
				Additions:     result.TotalAdditions,
				Modifications: result.TotalModifications,
				Removals:      result.TotalRemovals,
				Cleanup:       result.TotalCleanup,
				InSync:        result.TotalInSync,
				Drifted:       result.TotalDrifted,
			},
			HasChanges: result.HasChanges,
			Providers:  make(map[string]ProviderPlan),
			Handlers:   result.PendingHandlers,
		}
		for _, w := range handlerWarnings(result) {
			out.Warnings = append(out.Warnings, AggregatedWarning{GroupID: "nim", Severity: "warning", Message: w})
		}
		for name, plan := range result.ProviderPlans {
			prov := ProviderPlan{
				Additions:     plan.Additions,
				Modifications: plan.Modifications,
				Removals:      plan.Removals,
				Cleanup:       plan.Cleanup,
				InSync:        plan.InSync,
				Drifted:       plan.Drifted,
			}
			// include per-provider warnings in the provider object and the top-level list.
			for _, w := range plan.Warnings {
				prov.Warnings = append(prov.Warnings, Warning{
					GroupID:    w.GroupID,
					ItemID:     w.ItemID,
					Severity:   w.Severity,
					Message:    w.Message,
					Suggestion: w.Suggestion,
				})
				out.Warnings = append(out.Warnings, AggregatedWarning{
					Provider:   name,
					GroupID:    w.GroupID,
					ItemID:     w.ItemID,
					Severity:   w.Severity,
					Message:    w.Message,
					Suggestion: w.Suggestion,
				})
			}
			out.Providers[name] = prov
		}
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(out)
	case output.FormatTree:
		treeFormatter := diff.NewTreeFormatter()
		// Render provider warnings first so they are visible in tree output as well.
		for pname, plan := range result.ProviderPlans {
			if len(plan.Warnings) > 0 {
				// Header uses the palette's header style so it's consistent with plain output.
				fmt.Println()
				fmt.Println(style.Header.Render(pname + " warnings"))
				for _, w := range plan.Warnings {
					id := warningID(w.GroupID, w.ItemID)
					icon := style.Warning.Render("⚠")
					// id bolded, message in warning colour
					fmt.Printf("  %s %s: %s\n", icon, style.Bold.Render(id), style.Warning.Render(w.Message))
					if w.Suggestion != "" {
						fmt.Printf("    %s %s\n", style.Info.Render("Suggestion:"), style.DimStyle.Render(w.Suggestion))
					}
				}
			}
		}
		for providerName, plan := range result.ProviderPlans {
			if len(plan.Additions) > 0 || len(plan.Removals) > 0 || len(plan.Modifications) > 0 {
				fmt.Printf("\n%s:\n", providerName)
				if err := treeFormatter.FormatGroupPlanAsTree(diff.GroupPlanInfo{Plan: plan}); err != nil {
					fmt.Fprintf(os.Stderr, "tree render error: %v\n", err)
				}
			}
		}
		printPendingHandlers(result)
		return nil
	default:
		// helper type for rendering warnings
		type providerWarning struct {
			GroupID    string
			ItemID     string
			Severity   string
			Message    string
			Suggestion string
		}

		// Collect any provider-generated warnings early so they can be shown even
		// when there are no actionable changes. Warnings are advisory and useful
		// independently of the plan counts.
		allWarnings := []providerWarning{}
		for _, w := range handlerWarnings(result) {
			allWarnings = append(allWarnings, providerWarning{GroupID: "nim", Severity: "warning", Message: w})
		}
		for _, plan := range result.ProviderPlans {
			for _, w := range plan.Warnings {
				allWarnings = append(allWarnings, providerWarning{
					GroupID:    w.GroupID,
					ItemID:     w.ItemID,
					Severity:   w.Severity,
					Message:    w.Message,
					Suggestion: w.Suggestion,
				})
			}
		}

		// If there are no changes and no warnings, render the no-changes banner.
		if !result.HasChanges && len(allWarnings) == 0 {
			RenderNoChanges()
			return nil
		}

		fmt.Println(style.Header.Render("Plan Summary"))
		if result.RootNote != "" {
			fmt.Printf("%s\n", style.DimStyle.Render(fmt.Sprintf("Root: %s (%s)", result.Root, result.RootNote)))
		}
		fmt.Println()

		if len(allWarnings) > 0 {
			fmt.Println(style.Header.Render("Warnings"))
			for _, w := range allWarnings {
				icon := style.Warning.Render("⚠")
				id := warningID(w.GroupID, w.ItemID)
				fmt.Printf("  %s %s: %s\n", icon, style.Bold.Render(id), style.Warning.Render(w.Message))
				if w.Suggestion != "" {
					fmt.Printf("    %s %s\n", style.Info.Render("Suggestion:"), style.DimStyle.Render(w.Suggestion))
				}
			}
			fmt.Println()
		}
		type PlanItem struct {
			Action      string
			Name        string
			DisplayName string // human-readable label from item metadata, may be empty
			Kind        string
			Region      string
			Explanation string
			Details     string
		}
		var flatItems []PlanItem

		// (providerWarning already declared above)
		for _, groupPlan := range result.ProviderPlans {
			for _, add := range groupPlan.Additions {
				for _, item := range add.Items {
					flatItems = append(flatItems, PlanItem{
						Action:      "add",
						Name:        item.Name,
						DisplayName: item.Metadata["display_name"],
						Kind:        add.Kind,
						Region:      add.Group,
						Details:     item.Version,
						Explanation: item.Metadata[resource.MetaPlanNote],
					})
				}
			}
			for _, rem := range groupPlan.Removals {
				for _, item := range rem.Items {
					flatItems = append(flatItems, PlanItem{
						Action:      "remove",
						Name:        item.Name,
						DisplayName: item.Metadata["display_name"],
						Kind:        rem.Kind,
						Region:      rem.Group,
						Details:     item.Version,
						Explanation: "",
					})
				}
			}
			for _, cl := range groupPlan.Cleanup {
				for _, item := range cl.Items {
					flatItems = append(flatItems, PlanItem{
						Action:      "cleanup",
						Name:        item.Name,
						Kind:        cl.Kind,
						Region:      cl.Group,
						Details:     item.Version,
						Explanation: "will be removed from state",
					})
				}
			}
			for _, mod := range groupPlan.Modifications {
				for _, ch := range mod.Changes {
					flatItems = append(flatItems, PlanItem{
						Action:      "update",
						Name:        ch.ItemName,
						Kind:        mod.Kind,
						Region:      mod.Group,
						Details:     ch.NewState.Version,
						Explanation: ch.Diff,
					})
				}
			}
			for _, drift := range groupPlan.Drifted {
				flatItems = append(flatItems, PlanItem{
					Action:      "drift",
					Name:        drift.Item,
					Kind:        "",
					Region:      "",
					Details:     "",
					Explanation: "actual vs expected drift",
				})
			}
		}
		rows := make([]ResourceRow, 0, len(flatItems))
		for _, it := range flatItems {
			var id string
			if it.Kind != "" && it.Region != "" && it.Name != "" {
				id = resource.FormatAddress(it.Kind, it.Region, it.Name)
			} else if it.Kind != "" && it.Region != "" {
				id = resource.FormatAddress(it.Kind, it.Region, "")
			} else {
				id = it.Name
			}
			info := it.Explanation
			if info == "" {
				info = it.Details
			}
			displayName := it.Name
			if it.DisplayName != "" {
				displayName = it.DisplayName
			}
			rows = append(rows, ResourceRow{
				Status: it.Action,
				ID:     id,
				Kind:   it.Kind,
				Group:  resource.DisplayGroup(it.Region),
				Name:   displayName,
				Info:   info,
			})
		}
		if err := RenderResourceTable(rows, true); err != nil {
			fmt.Fprintf(os.Stderr, "resource table error: %v\n", err)
		}
		fmt.Println()
		printPendingHandlers(result)

		// --- Unified (inline) diffs ---
		if showDiff {
			// Use the styled diff engine which can generate and format unified diffs
			styled := diff.NewStyledEngine()

			for providerName, plan := range result.ProviderPlans {
				// MODIFICATIONS
				for _, mod := range plan.Modifications {
					for _, ch := range mod.Changes {
						filePath := ch.ItemName
						if mod.Kind != "" && mod.Group != "" {
							filePath = resource.FormatAddress(mod.Kind, mod.Group, ch.ItemName)
						}

						if ch.Diff == "mode changed" {
							// Mode-only change: render annotation in header, no content diff needed.
							oldMode, newMode := "", ""
							if ch.OldState.FileExtra != nil {
								oldMode = ch.OldState.FileExtra.Mode
							}
							if ch.NewState.FileExtra != nil {
								newMode = ch.NewState.FileExtra.Mode
							}
							if oldMode == "" {
								oldMode = "0644" // implicit default when no mode was previously set
							}
							modeAnnotation := style.DiffBadgeRemove.Render(oldMode) +
								style.DiffProvider.Render(" → ") +
								style.DiffBadgeAdd.Render(newMode)
							printDiffHeader("update", filePath, providerName, modeAnnotation)
						} else if ch.OldContent != "" || ch.NewContent != "" {
							printDiffHeader("update", filePath, providerName)
							diffText, err := styled.GenerateUnifiedDiff("before", "after", ensureTrailingNewline(ch.OldContent), ensureTrailingNewline(ch.NewContent))
							if err != nil {
								// Fallback to raw ch.Diff or simple content print
								if ch.Diff != "" {
									fmt.Print(ch.Diff)
								} else {
									fmt.Printf("- %s\n+ %s\n", ch.OldContent, ch.NewContent)
								}
								continue
							}
							fmt.Print(styled.FormatUnifiedDiff(diffText))
						} else if ch.Diff != "" {
							printDiffHeader("update", filePath, providerName)
							fmt.Print(ch.Diff)
						}
					}
				}

				// ADDITIONS
				for _, add := range plan.Additions {
					for _, item := range add.Items {
						if add.Contents != nil && add.Contents[item.Name] != "" {
							filePath := resource.FormatAddress(add.Kind, add.Group, item.Name)
							printDiffHeader("add", filePath, providerName)
							diffText, err := styled.GenerateUnifiedDiff("/dev/null", filePath, "", ensureTrailingNewline(add.Contents[item.Name]))
							if err != nil {
								fmt.Print(ensureTrailingNewline(add.Contents[item.Name]))
								continue
							}
							fmt.Print(styled.FormatUnifiedDiff(diffText))
						}
					}
				}

				// REMOVALS
				for _, rem := range plan.Removals {
					for _, item := range rem.Items {
						if rem.Contents != nil && rem.Contents[item.Name] != "" {
							filePath := resource.FormatAddress(rem.Kind, rem.Group, item.Name)
							printDiffHeader("remove", filePath, providerName)
							diffText, err := styled.GenerateUnifiedDiff(filePath, "/dev/null", ensureTrailingNewline(rem.Contents[item.Name]), "")
							if err != nil {
								fmt.Print(ensureTrailingNewline(rem.Contents[item.Name]))
								continue
							}
							fmt.Print(styled.FormatUnifiedDiff(diffText))
						}
					}
				}
			}
			fmt.Println()
		}

		planParts := []string{
			fmt.Sprintf("%s to add", style.TableStatusAdd.Render(fmt.Sprintf("%d", result.TotalAdditions))),
			fmt.Sprintf("%s to change", style.TableStatusUpdate.Render(fmt.Sprintf("%d", result.TotalModifications))),
			fmt.Sprintf("%s to destroy", style.TableStatusRemove.Render(fmt.Sprintf("%d", result.TotalRemovals))),
		}

		if result.TotalCleanup > 0 {
			planParts = append(planParts, fmt.Sprintf("%s cleanup (will be removed from state)", style.TableStatusCleanup.Render(fmt.Sprintf("%d", result.TotalCleanup))))
		}
		fmt.Printf("Plan: %s\n", strings.Join(planParts, ", "))
		return nil
	}
}

// printDiffHeader renders a visual divider and a colour-coded action label
// with the file path before each diff block. An optional annotation (e.g. a
// coloured permissions transition) is appended to the header line when provided.
func printDiffHeader(action, filePath, providerName string, annotation ...string) {
	// TODO: migrate to os terminal or use default width
	width := 80
	if width < 20 {
		width = 72
	}
	rule := strings.Repeat("─", width) // removed pterm, replace with palette later

	var badge string
	switch action {
	case "add":
		badge = style.DiffBadgeAdd.Render("+ add   ")
	case "remove":
		badge = style.DiffBadgeRemove.Render("- remove")
	default:
		badge = style.DiffBadgeUpdate.Render("~ update")
	}

	path := style.DiffPath.Render(filePath)
	prov := style.DiffProvider.Render("(" + providerName + ")")

	line := fmt.Sprintf("  %s  %s  %s", badge, path, prov)
	if len(annotation) > 0 && annotation[0] != "" {
		line += "   " + annotation[0]
	}

	fmt.Println()
	fmt.Println(rule)
	fmt.Println(line)
	fmt.Println(rule)
	// (All pterm styles stubbed, now using color palette)
}

// ensureTrailingNewline mirrors the behavior in pkg/diff to guarantee
// the UI uses normalized content when generating diffs.
func ensureTrailingNewline(s string) string {
	if s == "" {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.TrimRight(s, "\n")
	return s + "\n"
}

// handlerWarnings returns the run-level warnings of a plan (handlers,
// machine/profile mismatch).
func handlerWarnings(result *engine.PlanResult) []string {
	return result.Warnings
}

// printPendingHandlers lists the handlers the plan would run and their triggers.
func printPendingHandlers(result *engine.PlanResult) {
	if len(result.PendingHandlers) == 0 {
		return
	}
	fmt.Println(style.Header.Render("Handlers to run after apply"))
	for _, t := range result.PendingHandlers {
		fmt.Printf("  %s %s  %s\n", style.Info.Render("↻"), style.Bold.Render(t.Name), style.DimStyle.Render("("+strings.Join(t.IDs, ", ")+")"))
	}
	fmt.Println()
}

// warningID shows a warning's "Kind/group" id with the module chain in front
// for a group in a module, then the item.
func warningID(groupID, itemID string) string {
	id := groupID
	if kind, group, ok := strings.Cut(groupID, "/"); ok {
		id = resource.FormatAddress(kind, group, "")
	}
	if itemID != "" {
		id += "/" + itemID
	}
	return id
}
