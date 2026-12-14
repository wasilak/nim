package engine

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
)

// declaration is one item of one active resource.
type declaration struct {
	res   resource.Resource
	group string // internal group key
	item  resource.ResourceItem
}

// address is the user-facing address of the declared item.
func (d declaration) address() string {
	return resource.FormatAddress(d.res.GetKind(), d.group, d.item.Name)
}

// where is the address plus the manifest it comes from.
func (d declaration) where() string {
	if o := d.res.GetOrigin().String(); o != "" {
		return fmt.Sprintf("%s (%s)", d.address(), o)
	}
	return d.address()
}

// isExecutable reports an item that nim runs (npx) instead of installing. One
// package name can then appear in many groups, once per invocation, so such
// items are never "the same item".
func isExecutable(it resource.ResourceItem) bool {
	return it.Metadata[resource.MetaExecutable] == "true"
}

// checkConflicts finds items that more than one active resource declares and
// that may not be shared:
//   - a ManagedFile destination is owned by one resource;
//   - a ManagedFilePartial key of one file is owned by one resource;
//   - any other item (same kind and name) may be declared twice only when
//     both declarations are identical (version, checksum, options); items
//     that nim runs instead of installing (npx) are left out.
//
// It returns one error that lists every conflict with both manifests.
func checkConflicts(resources []resource.Resource) error {
	owners := map[string][]declaration{}
	var order []string
	add := func(key string, d declaration) {
		if _, seen := owners[key]; !seen {
			order = append(order, key)
		}
		owners[key] = append(owners[key], d)
	}
	for _, r := range resources {
		kind := r.GetKind()
		g := r.ToGroup()
		for _, it := range g.Items {
			if isExecutable(it) {
				continue
			}
			d := declaration{res: r, group: g.Name, item: it}
			if p, ok := r.(*resource.ManagedFilePartial); ok {
				add(kind+"\x00"+filepath.Clean(p.Spec.Path)+"\x00"+it.Name, d)
				continue
			}
			add(kind+"\x00"+it.Name, d)
		}
	}

	var errs []error
	for _, key := range order {
		ds := owners[key]
		first := ds[0]
		for _, other := range ds[1:] {
			if other.res == first.res {
				continue // the same resource lists an item twice: not a cross-resource conflict
			}
			if msg := conflictBetween(first, other); msg != "" {
				errs = append(errs, fmt.Errorf("%s: %s and %s", msg, first.where(), other.where()))
			}
		}
	}
	return errors.Join(errs...)
}

// conflictBetween returns why two declarations of one item may not coexist,
// or "" when they may.
func conflictBetween(a, b declaration) string {
	switch a.res.GetKind() {
	case resource.KindManagedFile:
		return fmt.Sprintf("conflict: %s is managed by two resources", a.item.Name)
	case resource.KindManagedFilePartial:
		return fmt.Sprintf("conflict: key %s of the same file is managed by two resources", a.item.Name)
	}
	if a.item.Version != b.item.Version || a.item.Checksum != b.item.Checksum || !reflect.DeepEqual(nilIfEmpty(a.item.Metadata), nilIfEmpty(b.item.Metadata)) {
		return fmt.Sprintf("conflict: %s %s is declared in two groups with different options", a.res.GetKind(), a.item.Name)
	}
	return ""
}

func nilIfEmpty(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	return m
}

// sharedItemIndex maps kind and item name to the groups that declare it.
// ManagedFilePartial is left out: its items are keys inside a file.
func sharedItemIndex(groups []resource.ResourceGroup[any]) map[string][]string {
	idx := map[string][]string{}
	for _, g := range groups {
		if g.Kind == resource.KindManagedFilePartial {
			continue
		}
		for _, it := range g.Items {
			if isExecutable(it) {
				continue
			}
			k := g.Kind + "\x00" + it.Name
			idx[k] = append(idx[k], g.Name)
		}
	}
	return idx
}

// protectShared moves removals of items that another active group of the same
// kind still declares into state-only cleanup, so nothing is uninstalled or
// deleted while a group still wants it. It returns the changed plan and one
// note per protected item.
func protectShared(plan provider.GroupPlan, declared map[string][]string) (provider.GroupPlan, []string) {
	var notes []string
	var removals []provider.GroupRemoval
	for _, rem := range plan.Removals {
		var keep, shared []resource.ResourceItem
		var firstOther string
		for _, it := range rem.Items {
			if other := otherGroup(declared[rem.Kind+"\x00"+it.Name], rem.Group); other != "" {
				shared = append(shared, it)
				if firstOther == "" {
					firstOther = other
				}
				notes = append(notes, fmt.Sprintf("%s is removed from state only: %s still declares it",
					resource.FormatAddress(rem.Kind, rem.Group, it.Name), resource.FormatAddress(rem.Kind, other, "")))
				continue
			}
			keep = append(keep, it)
		}
		if len(shared) > 0 {
			plan.Cleanup = append(plan.Cleanup, provider.GroupCleanup{
				Kind: rem.Kind, Group: rem.Group, Items: shared,
				Reason: "still declared by " + resource.FormatAddress(rem.Kind, firstOther, ""),
			})
		}
		if len(keep) > 0 {
			rem.Items = keep
			removals = append(removals, rem)
		}
	}
	if len(notes) > 0 {
		plan.Removals = removals
	}
	return plan, notes
}

// otherGroup returns a group other than self from groups, or "".
func otherGroup(groups []string, self string) string {
	for _, g := range groups {
		if !strings.EqualFold(g, self) {
			return g
		}
	}
	return ""
}
