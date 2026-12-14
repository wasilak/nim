package engine

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
	"github.com/wasilak/nim/pkg/state"
	"github.com/wasilak/nim/pkg/versionlock"
)

// lockPath returns the nim.lock path ("" without config).
func (e *Engine) lockPath() string {
	if e.Config == nil || e.Config.DotfilesRoot == "" {
		return ""
	}
	return versionlock.Path(e.Config.DotfilesRoot)
}

// itemID formats Kind/Group[Item].
func itemID(kind, group, item string) string { return fmt.Sprintf("%s/%s[%s]", kind, group, item) }

// applyLockToGroups fills versions from the lock into enforce-kind items
// that have no version in the manifest. It returns the IDs that got a locked
// version, warnings for record-kind drift, and the IDs whose lock entry an
// apply would create or change (for --frozen-lock).
func applyLockToGroups(lock *versionlock.File, groups []resource.ResourceGroup[any], st *state.State) (locked map[string]bool, warnings, pending []string) {
	locked = map[string]bool{}
	for gi := range groups {
		g := &groups[gi]
		mode := versionlock.ModeFor(g.Kind)
		if mode == "" {
			continue
		}
		for ii := range g.Items {
			it := &g.Items[ii]
			if it.Metadata[resource.MetaNoLock] == "true" {
				continue
			}
			id := itemID(g.Kind, g.Name, it.Name)
			entry, has := lock.Entries[id]
			switch {
			case mode == versionlock.ModeRecord:
				if has && st != nil {
					if sg, ok := st.GetResourceGroup(g.Kind, g.Name); ok {
						for _, s := range sg.Items {
							if s.Name == it.Name && s.Version != "" && s.Version != entry.Version {
								warnings = append(warnings, fmt.Sprintf("%s: installed %s, nim.lock records %s (record only, nothing installed)", id, s.Version, entry.Version))
							}
						}
					}
				}
				if !has {
					pending = append(pending, id)
				}
			case it.Version == "" || it.Version == "latest":
				if has {
					it.Version = entry.Version
					locked[id] = true
				} else {
					pending = append(pending, id)
				}
			case !has || entry.Version != it.Version:
				// An explicit manifest version wins and updates the lock.
				pending = append(pending, id)
			}
		}
	}
	return locked, warnings, pending
}

// annotateLocked marks version changes that come from nim.lock.
func annotateLocked(plans map[string]provider.GroupPlan, locked map[string]bool) {
	for name, p := range plans {
		for mi := range p.Modifications {
			m := &p.Modifications[mi]
			for ci := range m.Changes {
				if locked[itemID(m.Kind, m.Group, m.Changes[ci].ItemName)] {
					m.Changes[ci].Diff += " (nim.lock)"
				}
			}
		}
		plans[name] = p
	}
}

// installedVersions returns item → installed version for kind.
func (e *Engine) installedVersions(ctx context.Context, kind string) (map[string]string, error) {
	name, ok := provider.ProviderNameForKind(kind)
	if !ok {
		return nil, fmt.Errorf("no provider for %s", kind)
	}
	p := e.Providers[name]
	if v, ok := p.(provider.Versioner); ok {
		if m, err := v.InstalledVersions(ctx, kind); m != nil || err != nil {
			return m, err
		}
	}
	if c, ok := p.(provider.CoverageProvider); ok {
		return c.InstalledForKind(ctx, kind)
	}
	return nil, fmt.Errorf("%s cannot report installed versions", kind)
}

// itemVersion returns the installed version of one item, using the
// provider's per-item lookup when it has one and a per-kind cache otherwise.
func (e *Engine) itemVersion(ctx context.Context, kind string, it resource.ResourceItem, cache map[string]map[string]string) (string, error) {
	if name, ok := provider.ProviderNameForKind(kind); ok {
		if iv, ok := e.Providers[name].(provider.ItemVersioner); ok {
			v, _ := iv.InstalledVersion(ctx, it)
			return v, nil
		}
	}
	if _, done := cache[kind]; !done {
		v, err := e.installedVersions(ctx, kind)
		if err != nil {
			return "", err
		}
		cache[kind] = v
	}
	return cache[kind][it.Name], nil
}

// LockRow compares one locked item with the installed version.
type LockRow struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Mode      string `json:"mode"`
	Locked    string `json:"locked,omitempty"`
	Installed string `json:"installed,omitempty"`
}

// Matches reports whether the installed version equals the locked one.
func (r LockRow) Matches() bool { return r.Locked != "" && r.Locked == r.Installed }

// LockStatus lists the lockable items of the active resources with their
// locked and installed versions. targets (optional) filters the items.
func (e *Engine) LockStatus(ctx context.Context, activeNS string, targets []string) ([]LockRow, *versionlock.File, bool, error) {
	lock, exists, err := versionlock.Load(e.lockPath())
	if err != nil {
		return nil, nil, false, err
	}
	resources, err := e.LoadActiveResources(ctx, activeNS)
	if err != nil {
		return nil, nil, false, err
	}
	matches, err := ParseTargets(targets)
	if err != nil {
		return nil, nil, false, err
	}
	installedByKind := map[string]map[string]string{}
	var rows []LockRow
	for _, r := range resources {
		g := r.ToGroup()
		mode := versionlock.ModeFor(g.Kind)
		if mode == "" {
			continue
		}
		for _, it := range g.Items {
			if it.Metadata[resource.MetaNoLock] == "true" {
				continue
			}
			if len(matches) > 0 && !slices.ContainsFunc(matches, func(m TargetMatch) bool { return m.Matches(g.Kind, g.Name, it.Name) }) {
				continue
			}
			installed, err := e.itemVersion(ctx, g.Kind, it, installedByKind)
			if err != nil {
				return nil, nil, false, fmt.Errorf("%s: %w", g.Kind, err)
			}
			id := itemID(g.Kind, g.Name, it.Name)
			rows = append(rows, LockRow{ID: id, Kind: g.Kind, Mode: mode, Locked: lock.Entries[id].Version, Installed: installed})
		}
	}
	slices.SortFunc(rows, func(a, b LockRow) int { return strings.Compare(a.ID, b.ID) })
	return rows, lock, exists, nil
}

// RefreshLock records the installed version of every row in the lock
// (entries of other namespaces and profiles are kept) and saves it. It
// returns the number of changed entries.
func (e *Engine) RefreshLock(rows []LockRow, lock *versionlock.File, generatedBy string) (int, error) {
	hostname, _ := e.machineIdentity()
	now := time.Now()
	changed := 0
	for _, r := range rows {
		if r.Installed == "" {
			continue
		}
		if lock.Set(r.ID, r.Kind, r.Installed, hostname, now) {
			changed++
		}
	}
	lock.GeneratedBy = generatedBy
	if err := lock.Save(e.lockPath()); err != nil {
		return 0, err
	}
	return changed, nil
}

// updateLockAfterApply records versions of successfully changed lockable
// items. It runs only when nim.lock exists (the lock is opt-in).
func (e *Engine) updateLockAfterApply(ctx context.Context, result *PlanResult, changed map[string]bool) error {
	path := e.lockPath()
	if path == "" {
		return nil
	}
	lock, exists, err := versionlock.Load(path)
	if err != nil || !exists {
		return err
	}
	hostname, _ := e.machineIdentity()
	now := time.Now()
	dirty := false
	installed := map[string]map[string]string{}
	record := func(kind, group string, it resource.ResourceItem) {
		if versionlock.ModeFor(kind) == "" || it.Metadata[resource.MetaNoLock] == "true" {
			return
		}
		version := it.Version
		if version == "" || version == "latest" {
			version, _ = e.itemVersion(ctx, kind, it, installed)
		}
		if version != "" && lock.Set(itemID(kind, group, it.Name), kind, version, hostname, now) {
			dirty = true
		}
	}
	for _, p := range result.ProviderPlans {
		for _, a := range p.Additions {
			for _, it := range a.Items {
				if changed[itemID(a.Kind, a.Group, it.Name)] {
					record(a.Kind, a.Group, it)
				}
			}
		}
		for _, m := range p.Modifications {
			for _, c := range m.Changes {
				id := itemID(m.Kind, m.Group, c.ItemName)
				_, locked := lock.Entries[id]
				// Item metadata is not in a change: only update existing
				// entries or pinned versions (never pin an unlocked repo).
				if changed[id] && (locked || c.NewState.Version != "") {
					record(m.Kind, m.Group, resource.ResourceItem{Name: c.ItemName, Version: c.NewState.Version})
				}
			}
		}
		for _, r := range p.Removals {
			for _, it := range r.Items {
				id := itemID(r.Kind, r.Group, it.Name)
				if _, ok := lock.Entries[id]; ok && changed[id] {
					delete(lock.Entries, id)
					dirty = true
				}
			}
		}
	}
	if !dirty {
		return nil
	}
	return lock.Save(path)
}
