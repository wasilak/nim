package providers

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/wasilak/nim/pkg/cmdutil"
	"github.com/wasilak/nim/pkg/plist"
	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
)

// DefaultsProvider manages MacOSDefaults with the defaults CLI.
type DefaultsProvider struct{}

// NewDefaultsProvider creates a DefaultsProvider.
func NewDefaultsProvider() *DefaultsProvider { return &DefaultsProvider{} }

// Name returns the provider name.
func (p *DefaultsProvider) Name() string { return "defaults" }

// Available checks for the defaults CLI (macOS only).
func (p *DefaultsProvider) Available() (bool, string) {
	if cmdutil.CheckExecutable("defaults") == "" {
		return false, "defaults not found (macOS only)"
	}
	return true, "defaults found"
}

// hostArgs returns the -currentHost flag when needed.
func hostArgs(currentHost bool) []string {
	if currentHost {
		return []string{"-currentHost"}
	}
	return nil
}

// ExportDomain reads a domain as a map (empty when it does not exist).
func ExportDomain(ctx context.Context, domain string, currentHost bool) (map[string]any, error) {
	args := append(hostArgs(currentHost), "export", domain, "-")
	out, _, err := cmdutil.RunSimpleFn(ctx, "defaults", args...)
	if err != nil {
		return nil, fmt.Errorf("defaults export %s: %w", domain, err)
	}
	v, err := plist.Decode([]byte(out))
	if err != nil {
		return nil, fmt.Errorf("defaults export %s: %w", domain, err)
	}
	m, _ := v.(map[string]any)
	if m == nil {
		m = map[string]any{}
	}
	return m, nil
}

// sameDefaults compares two plist values; integers and reals compare by value.
func sameDefaults(a, b any) bool {
	num := func(v any) (float64, bool) {
		switch n := v.(type) {
		case int64:
			return float64(n), true
		case float64:
			return n, true
		}
		return 0, false
	}
	if x, ok := num(a); ok {
		y, ok := num(b)
		return ok && x == y
	}
	return reflect.DeepEqual(a, b)
}

// formatDefaults renders a value for plan output.
func formatDefaults(v any, ok bool) string {
	if !ok {
		return "(unset)"
	}
	switch t := v.(type) {
	case []any:
		return fmt.Sprintf("[%d items]", len(t))
	case map[string]any:
		return fmt.Sprintf("{%d keys}", len(t))
	case plist.Data:
		return fmt.Sprintf("<%d bytes>", len(t))
	case time.Time:
		return t.Format(time.RFC3339)
	}
	return fmt.Sprint(v)
}

// Reconcile compares each listed key with the domain.
func (p *DefaultsProvider) Reconcile(ctx context.Context, desired []resource.ResourceGroup[any], state []provider.ResourceState) provider.GroupPlan {
	var plan provider.GroupPlan
	stateIndex := provider.IndexStateByGroup(state, resource.KindMacOSDefaults)
	for _, g := range desired {
		if g.Kind != resource.KindMacOSDefaults {
			continue
		}
		spec, _ := g.RawSpec.(resource.MacOSDefaultsSpec)
		groupID := g.Kind + "/" + g.Name
		domain := spec.DefaultsDomain()
		current, err := ExportDomain(ctx, domain, spec.CurrentHost)
		if err != nil {
			plan.Warnings = append(plan.Warnings, provider.PlanWarning{GroupID: groupID, Severity: "error", Message: err.Error()})
			continue
		}
		inState := map[string]bool{}
		for _, it := range stateIndex[g.Name].Items {
			inState[it.Name] = true
		}
		var adds []resource.ResourceItem
		var mods []provider.ItemChange
		var sync []resource.ItemState
		for _, it := range g.Items {
			_, _, key := resource.ParseDefaultsItem(it.Name)
			want, err := resource.NormalizeDefaultsValue(spec.Settings[key])
			if err != nil {
				plan.Warnings = append(plan.Warnings, provider.PlanWarning{GroupID: groupID, ItemID: it.Name, Severity: "error", Message: err.Error()})
				continue
			}
			have, present := current[key]
			if present && sameDefaults(have, want) {
				sync = append(sync, resource.ItemState{Name: it.Name, Status: "present"})
				continue
			}
			note := fmt.Sprintf("%s %s: %s → %s", domain, key, formatDefaults(have, present), formatDefaults(want, true))
			if inState[it.Name] {
				mods = append(mods, provider.ItemChange{ItemName: it.Name, NewState: resource.ItemState{Name: it.Name, Status: "present"}, Diff: note})
				continue
			}
			item := it
			item.Metadata = map[string]string{resource.MetaPlanNote: note}
			adds = append(adds, item)
		}
		// Keys nim set earlier but no longer listed are deleted; with
		// removeUnmanaged, every unlisted key of the domain is.
		declared := map[string]bool{}
		for _, it := range g.Items {
			declared[it.Name] = true
		}
		var removals []resource.ResourceItem
		for name := range inState {
			if !declared[name] {
				removals = append(removals, resource.ResourceItem{Name: name})
			}
		}
		if spec.RemoveUnmanaged {
			for key := range current {
				name := resource.DefaultsItemName(domain, spec.CurrentHost, key)
				if !declared[name] && !inState[name] {
					removals = append(removals, resource.ResourceItem{Name: name})
				}
			}
		}
		slices.SortFunc(removals, func(a, b resource.ResourceItem) int { return strings.Compare(a.Name, b.Name) })
		if len(adds) > 0 {
			plan.Additions = append(plan.Additions, provider.GroupAddition{Kind: g.Kind, Group: g.Name, Items: adds, RawSpec: spec})
		}
		if len(mods) > 0 {
			plan.Modifications = append(plan.Modifications, provider.GroupModification{Kind: g.Kind, Group: g.Name, Changes: mods, RawSpec: spec})
		}
		if len(removals) > 0 {
			plan.Removals = append(plan.Removals, provider.GroupRemoval{Kind: g.Kind, Group: g.Name, Items: removals})
		}
		if len(sync) > 0 && len(adds)+len(mods)+len(removals) == 0 {
			plan.InSync = append(plan.InSync, provider.GroupState{Kind: g.Kind, Group: g.Name, Items: sync})
		}
	}
	// A removed resource deletes the keys nim set.
	for _, s := range statesNotIn(state, desired, resource.KindMacOSDefaults) {
		var items []resource.ResourceItem
		for _, it := range s.Items {
			items = append(items, resource.ResourceItem{Name: it.Name})
		}
		plan.Removals = append(plan.Removals, provider.GroupRemoval{Kind: s.Kind, Group: s.Group, Items: items})
	}
	return plan
}

// Apply writes, imports or deletes keys.
func (p *DefaultsProvider) Apply(ctx context.Context, plan provider.GroupPlan) ([]provider.ApplyItemResult, error) {
	var results []provider.ApplyItemResult
	write := func(spec resource.MacOSDefaultsSpec, name string) error {
		domain, currentHost, key := resource.ParseDefaultsItem(name)
		v, err := resource.NormalizeDefaultsValue(spec.Settings[key])
		if err != nil {
			return err
		}
		return writeDefault(ctx, domain, currentHost, key, v)
	}
	for _, a := range plan.Additions {
		spec, _ := a.RawSpec.(resource.MacOSDefaultsSpec)
		for _, it := range a.Items {
			results = append(results, provider.ApplyItemResult{Kind: a.Kind, Group: a.Group, Item: it.Name, Op: "add", Err: write(spec, it.Name)})
		}
	}
	for _, m := range plan.Modifications {
		spec, _ := m.RawSpec.(resource.MacOSDefaultsSpec)
		for _, c := range m.Changes {
			results = append(results, provider.ApplyItemResult{Kind: m.Kind, Group: m.Group, Item: c.ItemName, Op: "modify", Err: write(spec, c.ItemName)})
		}
	}
	for _, r := range plan.Removals {
		for _, it := range r.Items {
			domain, currentHost, key := resource.ParseDefaultsItem(it.Name)
			args := append(hostArgs(currentHost), "delete", domain, key)
			_, stderr, err := cmdutil.RunSimpleFn(ctx, "defaults", args...)
			if err != nil && !strings.Contains(stderr, "does not exist") {
				err = fmt.Errorf("defaults delete %s %s: %s: %w", domain, key, strings.TrimSpace(stderr), err)
			} else {
				err = nil
			}
			results = append(results, provider.ApplyItemResult{Kind: r.Kind, Group: r.Group, Item: it.Name, Op: "remove", Err: err})
		}
	}
	return results, nil
}

// writeDefault sets one key. Scalars use defaults write -<type>; arrays,
// dicts, data and dates go through export → modify → import, which avoids
// shell quoting problems.
func writeDefault(ctx context.Context, domain string, currentHost bool, key string, v any) error {
	var typeArgs []string
	switch t := v.(type) {
	case bool:
		typeArgs = []string{"-bool", strconv.FormatBool(t)}
	case int64:
		typeArgs = []string{"-int", strconv.FormatInt(t, 10)}
	case float64:
		typeArgs = []string{"-float", strconv.FormatFloat(t, 'g', -1, 64)}
	case string:
		typeArgs = []string{"-string", t}
	}
	if typeArgs != nil {
		args := append(hostArgs(currentHost), append([]string{"write", domain, key}, typeArgs...)...)
		if _, stderr, err := cmdutil.RunSimpleFn(ctx, "defaults", args...); err != nil {
			return fmt.Errorf("defaults write %s %s: %s: %w", domain, key, strings.TrimSpace(stderr), err)
		}
		return nil
	}
	current, err := ExportDomain(ctx, domain, currentHost)
	if err != nil {
		return err
	}
	current[key] = v
	data, err := plist.Encode(current)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp("", "nim-defaults-*.plist")
	if err != nil {
		return fmt.Errorf("temp plist: %w", err)
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(data); err != nil {
		f.Close()
		return fmt.Errorf("temp plist: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("temp plist: %w", err)
	}
	args := append(hostArgs(currentHost), "import", domain, f.Name())
	if _, stderr, err := cmdutil.RunSimpleFn(ctx, "defaults", args...); err != nil {
		return fmt.Errorf("defaults import %s: %s: %w", domain, strings.TrimSpace(stderr), err)
	}
	return nil
}

// Import is not supported.
func (p *DefaultsProvider) Import(_ context.Context, _ string) (provider.ResourceState, error) {
	return provider.ResourceState{}, fmt.Errorf("import not supported for macOS defaults")
}

// DefaultsSettings converts a domain export into MacOSDefaults settings
// YAML values (explicit {type, value} where YAML cannot carry the type).
func DefaultsSettings(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = yamlDefaults(v, false)
	}
	return out
}

func yamlDefaults(v any, nested bool) any {
	switch t := v.(type) {
	case []any:
		list := make([]any, len(t))
		for i, e := range t {
			list[i] = yamlDefaults(e, true)
		}
		if nested {
			return list
		}
		return map[string]any{"type": "array", "value": list}
	case map[string]any:
		m := make(map[string]any, len(t))
		for k, e := range t {
			m[k] = yamlDefaults(e, true)
		}
		if nested {
			return m
		}
		return map[string]any{"type": "dict", "value": m}
	case plist.Data:
		return map[string]any{"type": "data", "value": base64Std(t)}
	case time.Time:
		return map[string]any{"type": "date", "value": t.UTC().Format(time.RFC3339)}
	}
	return v
}

func base64Std(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
