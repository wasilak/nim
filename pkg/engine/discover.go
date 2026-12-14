package engine

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wasilak/nim/pkg/discover"
	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
)

// DiscoverOptions controls Engine.Discover.
type DiscoverOptions struct {
	// Kinds limits discovery (empty = every kind).
	Kinds []string
	// Since limits file discovery to recently modified files (0 = any).
	Since time.Duration
}

// DiscoverResult lists installed-but-unmanaged items per kind.
type DiscoverResult struct {
	Items map[string][]provider.DiscoveredItem `json:"items"`
	// Secrets are files that look like secrets: reported, never written.
	Secrets []provider.DiscoveredItem `json:"secrets,omitempty"`
	// Unsupported are kinds whose provider cannot discover.
	Unsupported []string `json:"unsupported,omitempty"`
	// Errors are per-kind discovery failures.
	Errors map[string]string `json:"errors,omitempty"`
}

// Discover lists what is installed but not managed. Managed means present in
// state or declared in any manifest, in any namespace.
func (e *Engine) Discover(ctx context.Context, opts DiscoverOptions) (*DiscoverResult, error) {
	all, err := e.loadResources(ctx)
	if err != nil {
		return nil, fmt.Errorf("loading resources: %w", err)
	}
	st, err := e.StateBackend.Load(ctx)
	if err != nil {
		return nil, fmt.Errorf("loading state: %w", err)
	}
	managed := map[string]bool{}
	for _, r := range all {
		g := r.ToGroup()
		for _, it := range g.Items {
			managed[g.Kind+"\x00"+it.Name] = true
		}
	}
	for _, s := range st.Resources {
		for _, it := range s.Items {
			managed[s.Kind+"\x00"+it.Name] = true
		}
	}

	wanted := func(kind string) bool {
		return len(opts.Kinds) == 0 || slices.ContainsFunc(opts.Kinds, func(k string) bool { return strings.EqualFold(k, kind) })
	}
	res := &DiscoverResult{Items: map[string][]provider.DiscoveredItem{}, Errors: map[string]string{}}
	var mu sync.Mutex
	var wg sync.WaitGroup
	add := func(items []provider.DiscoveredItem) {
		mu.Lock()
		defer mu.Unlock()
		for _, it := range items {
			if !wanted(it.Kind) || isManaged(managed, it) || discover.Ignored(it.Name, e.discoverIgnore(it.Kind)) {
				continue
			}
			res.Items[it.Kind] = append(res.Items[it.Kind], it)
		}
	}
	fail := func(kinds []string, err error) {
		mu.Lock()
		defer mu.Unlock()
		for _, k := range kinds {
			if wanted(k) {
				res.Errors[k] = err.Error()
			}
		}
	}

	for name, p := range e.Providers {
		kinds := provider.KindsForProvider(name)
		if !slices.ContainsFunc(kinds, wanted) || name == providerFile {
			continue
		}
		d, ok := p.(provider.Discoverer)
		if !ok {
			for _, k := range kinds {
				if wanted(k) {
					res.Unsupported = append(res.Unsupported, k)
				}
			}
			continue
		}
		wg.Go(func() {
			items, err := d.Discover(ctx)
			if err != nil {
				fail(kinds, err)
				return
			}
			add(items)
		})
	}

	if wanted(resource.KindManagedFile) {
		wg.Go(func() {
			home, err := os.UserHomeDir()
			if err != nil {
				fail([]string{resource.KindManagedFile}, err)
				return
			}
			files, secrets, err := discover.Files(ctx, discover.FileOptions{
				Home:     home,
				Patterns: e.discoverPaths(),
				Since:    opts.Since,
				Managed:  func(p string) bool { return managed[resource.KindManagedFile+"\x00"+p] },
			})
			if err != nil {
				fail([]string{resource.KindManagedFile}, err)
				return
			}
			add(files)
			mu.Lock()
			res.Secrets = secrets
			mu.Unlock()
		})
	}
	wg.Wait()

	for k := range res.Items {
		slices.SortFunc(res.Items[k], func(a, b provider.DiscoveredItem) int { return strings.Compare(a.Name, b.Name) })
	}
	slices.Sort(res.Unsupported)
	return res, nil
}

// isManaged checks an item against the managed set. Homebrew formulae from
// taps are listed as user/tap/name; manifests may use either form.
func isManaged(managed map[string]bool, it provider.DiscoveredItem) bool {
	if managed[it.Kind+"\x00"+it.Name] {
		return true
	}
	if it.Kind == resource.KindHomeBrewPackages {
		short := it.Name[strings.LastIndex(it.Name, "/")+1:]
		return managed[it.Kind+"\x00"+short]
	}
	return false
}

// discoverIgnore returns the ignore globs configured for kind.
func (e *Engine) discoverIgnore(kind string) []string {
	if e.Config == nil {
		return nil
	}
	return e.Config.Discover.Ignore[kind]
}

// discoverPaths returns the configured file patterns (nil = defaults).
func (e *Engine) discoverPaths() []string {
	if e.Config == nil {
		return nil
	}
	return e.Config.Discover.Paths
}
