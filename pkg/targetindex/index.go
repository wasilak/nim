// Package targetindex keeps a cached list of every resource ID nim knows
// about, with its origin and last known status. Shell completion, the
// interactive picker, virtual @status targets and `nim why` read it.
//
// The index has two parts on disk under the cache directory:
//   - targets.json: entries built from state and manifests, keyed by a hash of
//     the inputs (manifest paths, mtimes, sizes, values.yaml, namespace, version).
//   - status.json: a snapshot of item statuses written by plan and apply.
//
// Completion never runs a plan; it reads these files.
package targetindex

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
)

// Status is the last known status of an item.
type Status string

// Status values.
const (
	StatusInSync  Status = "in-sync"
	StatusDrifted Status = "drifted"
	StatusPending Status = "pending"
	StatusOrphan  Status = "orphan"
	StatusUnknown Status = "unknown"
)

// Entry is one item nim knows about.
type Entry struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Group     string `json:"group"`
	Item      string `json:"item"`
	Namespace string `json:"namespace,omitempty"`
	// Origin is "file:line" of the declaring manifest (empty for state-only items).
	Origin string `json:"origin,omitempty"`
	Status Status `json:"status"`
}

// Index is the cached set of entries.
type Index struct {
	Key     string  `json:"key"`
	Entries []Entry `json:"entries"`
}

// ItemID returns the user-facing address: "Kind/Group[Item]", or
// "module.<name>.Kind/Group[Item]" for a group in a module (group is the
// internal key, "<module>::<name>").
func ItemID(kind, group, item string) string {
	return resource.FormatAddress(kind, group, item)
}

// Build merges manifest resources (already filtered to the active namespace)
// and state into an index. Items only in state get StatusOrphan; others get
// StatusUnknown until ApplyStatus fills them from a snapshot.
func Build(resources []resource.Resource, stateResources []provider.ResourceState) *Index {
	byID := make(map[string]Entry)
	for _, res := range resources {
		meta := res.GetMetadata()
		g := res.ToGroup()
		for _, it := range g.Items {
			id := ItemID(g.Kind, g.Name, it.Name)
			byID[id] = Entry{
				ID:        id,
				Kind:      g.Kind,
				Group:     g.Name,
				Item:      it.Name,
				Namespace: meta.Namespace,
				Origin:    res.GetOrigin().String(),
				Status:    StatusUnknown,
			}
		}
	}
	for _, s := range stateResources {
		for _, it := range s.Items {
			id := ItemID(s.Kind, s.Group, it.Name)
			if _, ok := byID[id]; ok {
				continue
			}
			byID[id] = Entry{ID: id, Kind: s.Kind, Group: s.Group, Item: it.Name, Status: StatusOrphan}
		}
	}
	idx := &Index{Entries: make([]Entry, 0, len(byID))}
	for _, e := range byID {
		idx.Entries = append(idx.Entries, e)
	}
	slices.SortFunc(idx.Entries, func(a, b Entry) int { return cmp.Compare(a.ID, b.ID) })
	return idx
}

// ApplyStatus copies statuses from snapshot into entries. Orphans keep their
// status; entries missing from the snapshot stay unknown.
func (idx *Index) ApplyStatus(snapshot map[string]Status) {
	for i := range idx.Entries {
		if idx.Entries[i].Status == StatusOrphan {
			continue
		}
		if st, ok := snapshot[idx.Entries[i].ID]; ok {
			idx.Entries[i].Status = st
		}
	}
}

// Filter returns the entries whose status is one of statuses.
func (idx *Index) Filter(statuses ...Status) []Entry {
	var out []Entry
	for _, e := range idx.Entries {
		if slices.Contains(statuses, e.Status) {
			out = append(out, e)
		}
	}
	return out
}

// CacheDir returns $XDG_CACHE_HOME/nim, or ~/.cache/nim.
func CacheDir() (string, error) {
	if x := os.Getenv("XDG_CACHE_HOME"); x != "" {
		return filepath.Join(x, "nim"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolving home directory: %w", err)
	}
	return filepath.Join(home, ".cache", "nim"), nil
}

// ComputeKey hashes everything that changes the rendered resource set: the
// dotfiles root, every manifest's path, mtime and size, values.yaml, the
// active namespace and the nim version.
func ComputeKey(dotfilesRoot, namespace, version string) (string, error) {
	h := sha256.New()
	fmt.Fprintf(h, "root=%s\nns=%s\nversion=%s\n", dotfilesRoot, namespace, version)
	stamp := func(path string) error {
		info, err := os.Stat(path)
		if os.IsNotExist(err) {
			fmt.Fprintf(h, "%s missing\n", path)
			return nil
		}
		if err != nil {
			return fmt.Errorf("stat %s: %w", path, err)
		}
		fmt.Fprintf(h, "%s %d %d\n", path, info.ModTime().UnixNano(), info.Size())
		return nil
	}
	if err := stamp(filepath.Join(dotfilesRoot, "values.yaml")); err != nil {
		return "", err
	}
	if err := stamp(filepath.Join(dotfilesRoot, "profiles.yaml")); err != nil {
		return "", err
	}
	var files []string
	root := filepath.Join(dotfilesRoot, "resources")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) && path == root {
				return filepath.SkipDir
			}
			return err
		}
		if !d.IsDir() {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("walking %s: %w", root, err)
	}
	// Every file counts, not only YAML: templates and sourceFile content change
	// rendered items too (for example generator sourceFilePattern lists).
	slices.Sort(files)
	for _, f := range files {
		if err := stamp(f); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Load reads the cached index from dir. It returns nil (and no error) when the
// cache is missing or was built for a different key.
func Load(dir, key string) (*Index, error) {
	data, err := os.ReadFile(filepath.Join(dir, "targets.json"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading target cache: %w", err)
	}
	var idx Index
	if err := json.Unmarshal(data, &idx); err != nil {
		// A corrupt cache is rebuilt, never fatal.
		return nil, nil
	}
	if idx.Key != key {
		return nil, nil
	}
	return &idx, nil
}

// Save writes idx to dir atomically.
func Save(dir string, idx *Index) error {
	return writeJSON(dir, "targets.json", idx)
}

// LoadStatus reads the status snapshot from dir (empty map when missing).
func LoadStatus(dir string) (map[string]Status, error) {
	out := make(map[string]Status)
	data, err := os.ReadFile(filepath.Join(dir, "status.json"))
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading status snapshot: %w", err)
	}
	var snap struct {
		Items map[string]Status `json:"items"`
	}
	if err := json.Unmarshal(data, &snap); err != nil || snap.Items == nil {
		return out, nil
	}
	return snap.Items, nil
}

// SaveStatus merges updates into the snapshot in dir. A StatusUnknown value
// removes the ID.
func SaveStatus(dir string, updates map[string]Status) error {
	current, err := LoadStatus(dir)
	if err != nil {
		return err
	}
	for id, st := range updates {
		if st == StatusUnknown {
			delete(current, id)
			continue
		}
		current[id] = st
	}
	return writeJSON(dir, "status.json", struct {
		UpdatedAt time.Time         `json:"updated_at"`
		Items     map[string]Status `json:"items"`
	}{time.Now().UTC(), current})
}

// StatusFromPlans derives item statuses from provider plans.
func StatusFromPlans(plans map[string]provider.GroupPlan) map[string]Status {
	out := make(map[string]Status)
	for _, p := range plans {
		for _, s := range p.InSync {
			for _, it := range s.Items {
				out[ItemID(s.Kind, s.Group, it.Name)] = StatusInSync
			}
		}
		for _, a := range p.Additions {
			for _, it := range a.Items {
				out[ItemID(a.Kind, a.Group, it.Name)] = StatusPending
			}
		}
		for _, m := range p.Modifications {
			for _, c := range m.Changes {
				out[ItemID(m.Kind, m.Group, c.ItemName)] = StatusDrifted
			}
		}
		for _, d := range p.Drifted {
			out[ItemID(d.Kind, d.Group, d.Item)] = StatusDrifted
		}
		for _, r := range p.Removals {
			for _, it := range r.Items {
				out[ItemID(r.Kind, r.Group, it.Name)] = StatusOrphan
			}
		}
		for _, c := range p.Cleanup {
			for _, it := range c.Items {
				out[ItemID(c.Kind, c.Group, it.Name)] = StatusOrphan
			}
		}
	}
	return out
}

// StatusAfterApply returns the snapshot update after a successful apply:
// added and modified items are in sync, removed items are gone.
func StatusAfterApply(plans map[string]provider.GroupPlan) map[string]Status {
	out := make(map[string]Status)
	for id, st := range StatusFromPlans(plans) {
		if st == StatusOrphan {
			out[id] = StatusUnknown
			continue
		}
		out[id] = StatusInSync
	}
	return out
}

// writeJSON writes v as JSON to dir/name via a temp file and rename.
func writeJSON(dir, name string, v any) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("creating cache dir: %w", err)
	}
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encoding %s: %w", name, err)
	}
	tmp, err := os.CreateTemp(dir, name+".*.tmp")
	if err != nil {
		return fmt.Errorf("creating temp file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return fmt.Errorf("writing %s: %w", name, err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("closing %s: %w", name, err)
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, name)); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("renaming %s: %w", name, err)
	}
	return nil
}

// Kinds returns the distinct kinds in the index, sorted.
func (idx *Index) Kinds() []string {
	seen := map[string]bool{}
	var out []string
	for _, e := range idx.Entries {
		if !seen[e.Kind] {
			seen[e.Kind] = true
			out = append(out, e.Kind)
		}
	}
	slices.Sort(out)
	return out
}

// Groups returns the distinct groups of kind (case-insensitive), sorted.
func (idx *Index) Groups(kind string) []string {
	seen := map[string]bool{}
	var out []string
	for _, e := range idx.Entries {
		if strings.EqualFold(e.Kind, kind) && !seen[e.Group] {
			seen[e.Group] = true
			out = append(out, e.Group)
		}
	}
	slices.Sort(out)
	return out
}
