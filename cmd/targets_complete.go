package cmd

import (
	"context"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/wasilak/nim/pkg/config"
	"github.com/wasilak/nim/pkg/resource"
	"github.com/wasilak/nim/pkg/style"
	"github.com/wasilak/nim/pkg/targetindex"
)

// virtualTargets maps @name targets to the statuses they select.
var virtualTargets = map[string][]targetindex.Status{
	"@drifted": {targetindex.StatusDrifted},
	"@pending": {targetindex.StatusPending},
	"@orphan":  {targetindex.StatusOrphan},
	"@changed": {targetindex.StatusDrifted, targetindex.StatusPending, targetindex.StatusOrphan},
}

// virtualTargetOrder fixes the order completion offers virtual targets in.
var virtualTargetOrder = []string{"@changed", "@drifted", "@pending", "@orphan"}

// hasVirtualTargets reports whether any target uses the @status syntax.
func hasVirtualTargets(targets []string) bool {
	for _, t := range targets {
		if strings.HasPrefix(strings.TrimSpace(t), "@") {
			return true
		}
	}
	return false
}

// expandVirtualTargets replaces @status targets with the matching item IDs
// from idx. Other targets pass through unchanged. An unknown @name is an error.
func expandVirtualTargets(targets []string, idx *targetindex.Index) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	add := func(t string) {
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	for _, raw := range targets {
		t := strings.TrimSpace(raw)
		if !strings.HasPrefix(t, "@") {
			add(raw)
			continue
		}
		statuses, ok := virtualTargets[strings.ToLower(t)]
		if !ok {
			return nil, fmt.Errorf("unknown virtual target %q (use one of %s)", t, strings.Join(virtualTargetOrder, ", "))
		}
		for _, e := range idx.Filter(statuses...) {
			add(e.ID)
		}
	}
	return out, nil
}

// resolveTargets expands @status targets using the target index. ok is false
// when the user asked only for virtual targets and none matched; the caller
// must then stop instead of planning everything.
func resolveTargets(ctx context.Context, targets []string, namespace string) (resolved []string, ok bool, err error) {
	if !hasVirtualTargets(targets) {
		return targets, true, nil
	}
	idx, err := loadTargetIndex(ctx, namespace)
	if err != nil {
		return nil, false, fmt.Errorf("loading target index: %w", err)
	}
	resolved, err = expandVirtualTargets(targets, idx)
	if err != nil {
		return nil, false, err
	}
	if len(resolved) == 0 {
		fmt.Fprintf(os.Stderr, "%s no items match %s (status comes from the last plan; run 'nim plan' to refresh)\n",
			style.Warning.Render("Note:"), strings.Join(targets, ", "))
		return nil, false, nil
	}
	return resolved, true, nil
}

// completionNamespace returns the namespace completion should use for cmd.
func completionNamespace(cmd *cobra.Command) string {
	flag := ""
	if f := cmd.Flags().Lookup("namespace"); f != nil {
		flag = f.Value.String()
	}
	return config.ExplicitNamespace(flag)
}

// completeTargetFlag is a cobra completion function for --target values and
// resource ID arguments.
func completeTargetFlag(cmd *cobra.Command, _ []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
	idx, err := loadTargetIndex(cmd.Context(), completionNamespace(cmd))
	if err != nil {
		cobra.CompDebugln("target index: "+err.Error(), false)
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return targetCompletions(idx, toComplete, true)
}

// completeResourceID completes resource ID positional arguments (no @status).
func completeResourceID(cmd *cobra.Command, _ []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
	idx, err := loadTargetIndex(cmd.Context(), completionNamespace(cmd))
	if err != nil {
		cobra.CompDebugln("target index: "+err.Error(), false)
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return targetCompletions(idx, toComplete, false)
}

// targetCompletions computes progressive completions: kinds, then groups
// after "Kind/", then items after "Kind/Group[". Matching is a
// case-insensitive prefix match.
func targetCompletions(idx *targetindex.Index, toComplete string, withVirtual bool) ([]cobra.Completion, cobra.ShellCompDirective) {
	var out []cobra.Completion
	lower := strings.ToLower(toComplete)
	hasPrefix := func(s string) bool { return strings.HasPrefix(strings.ToLower(s), lower) }

	if withVirtual && (toComplete == "" || strings.HasPrefix(toComplete, "@")) {
		for _, v := range virtualTargetOrder {
			if hasPrefix(v) {
				n := len(idx.Filter(virtualTargets[v]...))
				out = append(out, cobra.CompletionWithDesc(v, fmt.Sprintf("%d items (from last plan)", n)))
			}
		}
		if strings.HasPrefix(toComplete, "@") {
			return out, cobra.ShellCompDirectiveNoFileComp
		}
	}

	slash := strings.Index(toComplete, "/")
	bracket := strings.Index(toComplete, "[")
	switch {
	case slash < 0:
		counts := map[string]int{}
		modKinds := map[string]int{} // "certs\x00Kind" -> items
		modules := map[string]int{}  // "certs" -> items, nested modules included
		for _, e := range idx.Entries {
			mp, _ := resource.SplitGroupKey(e.Group)
			if mp == "" {
				counts[e.Kind]++
				continue
			}
			modKinds[mp+"\x00"+e.Kind]++
			for p := mp; p != ""; {
				modules["module."+strings.ReplaceAll(p, ".", ".module.")]++
				i := strings.LastIndex(p, ".")
				if i < 0 {
					break
				}
				p = p[:i]
			}
		}
		for _, k := range idx.Kinds() {
			if counts[k] > 0 && hasPrefix(k) {
				out = append(out, cobra.CompletionWithDesc(k+"/", fmt.Sprintf("%d items", counts[k])))
			}
		}
		for _, m := range slices.Sorted(maps.Keys(modules)) {
			if hasPrefix(m) {
				out = append(out, cobra.CompletionWithDesc(m, fmt.Sprintf("%d items", modules[m])))
			}
		}
		for _, mk := range slices.Sorted(maps.Keys(modKinds)) {
			mp, kind, _ := strings.Cut(mk, "\x00")
			if addr := resource.FormatAddress(kind, resource.GroupKey(mp, ""), "") + "/"; hasPrefix(addr) {
				out = append(out, cobra.CompletionWithDesc(addr, fmt.Sprintf("%d items", modKinds[mk])))
			}
		}
		return out, cobra.ShellCompDirectiveNoSpace | cobra.ShellCompDirectiveNoFileComp
	case bracket < 0:
		modulePath, kind, err := resource.SplitModuleChain(toComplete[:slash])
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		counts := map[string]int{}
		var realKind string
		for _, e := range idx.Entries {
			if mp, _ := resource.SplitGroupKey(e.Group); strings.EqualFold(e.Kind, kind) && mp == modulePath {
				counts[e.Group]++
				realKind = e.Kind
			}
		}
		for _, g := range idx.Groups(kind) {
			if counts[g] == 0 {
				continue
			}
			id := resource.FormatAddress(realKind, g, "")
			if strings.EqualFold(id, toComplete) {
				// The group is already complete: offer its items next.
				return targetCompletions(idx, id+"[", false)
			}
			if hasPrefix(id) {
				out = append(out, cobra.CompletionWithDesc(id, fmt.Sprintf("%d items", counts[g])))
			}
		}
		return out, cobra.ShellCompDirectiveNoSpace | cobra.ShellCompDirectiveNoFileComp
	default:
		for _, e := range idx.Entries {
			if hasPrefix(e.ID) {
				out = append(out, cobra.CompletionWithDesc(e.ID, entryDescription(e)))
			}
		}
		return out, cobra.ShellCompDirectiveNoFileComp
	}
}

// entryDescription is the completion hint for an item: status and origin.
func entryDescription(e targetindex.Entry) string {
	if e.Origin == "" {
		return string(e.Status)
	}
	return string(e.Status) + " · " + e.Origin
}

// registerTargetCompletion wires completion for the --target flag of cmd.
func registerTargetCompletion(cmd *cobra.Command) {
	if err := cmd.RegisterFlagCompletionFunc("target", completeTargetFlag); err != nil {
		panic(fmt.Sprintf("registering target completion for %s: %v", cmd.Name(), err))
	}
}
