package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/wasilak/nim/pkg/modsource"
	"github.com/wasilak/nim/pkg/resource"
)

// ModuleInfo describes one declared module.
type ModuleInfo struct {
	// Address is the user-facing address: module.team.module.git.
	Address string `json:"address"`
	// Path is the dot-joined module path used in nim.lock: team.git.
	Path   string `json:"path"`
	Depth  int    `json:"depth"`
	Source string `json:"source"`
	Ref    string `json:"ref,omitempty"`
	// Local is true for a path: source. nim never fetches or pins those.
	Local bool `json:"local"`
	// SHA is the commit pinned in nim.lock (git modules).
	SHA string `json:"sha,omitempty"`
	// Cached tells whether the pinned commit is in ~/.nim/modules.
	Cached bool `json:"cached"`
	// Replaced is true when a local override replaces the module.
	Replaced bool `json:"replaced"`
	// ReplacedBy is the directory that replaces the module.
	ReplacedBy string `json:"replaced_by,omitempty"`
	Origin     string `json:"origin,omitempty"`
}

// ModuleUpdate is the result of `nim module update` for one module.
type ModuleUpdate struct {
	Address string `json:"address"`
	// Skipped is set for a module that nim does not pin (a local one).
	Skipped string   `json:"skipped,omitempty"`
	Old     string   `json:"old,omitempty"`
	New     string   `json:"new,omitempty"`
	Log     []string `json:"log,omitempty"`
	LogErr  string   `json:"log_error,omitempty"`
}

// modulePathOf returns the module path of a Module resource. Its scoped name
// is "<parent path>::<name>".
func modulePathOf(m *resource.Module) string {
	parent, name := resource.SplitGroupKey(m.Metadata.Name)
	if parent == "" {
		return name
	}
	return parent + "." + name
}

// loadModules loads the module tree with res and returns every declared
// module plus the load errors. A module that cannot be loaded (not pinned,
// not cached) is still listed when its manifest was read.
func (e *Engine) loadModules(res *modsource.Resolver) ([]*resource.Module, []error) {
	loader := resource.NewLoader(e.Config.DotfilesRoot, e.TemplateContext)
	loader.SetModuleResolver(res)
	loader.SetModuleReplace(e.Config.Modules.Replace)
	all, _, errs := loader.LoadResourcesWithFiles()
	var mods []*resource.Module
	for _, r := range all {
		if m, ok := r.(*resource.Module); ok {
			mods = append(mods, m)
		}
	}
	slices.SortFunc(mods, func(a, b *resource.Module) int { return strings.Compare(modulePathOf(a), modulePathOf(b)) })
	return mods, errs
}

// ListModules returns the declared modules. It reads nim.lock and the cache
// and never fetches or writes.
func (e *Engine) ListModules(ctx context.Context) ([]ModuleInfo, []error) {
	res := e.moduleResolver(ctx)
	res.Frozen, res.Offline = true, true
	mods, errs := e.loadModules(res)
	return e.moduleInfos(res, mods), errs
}

// FetchModules downloads every pinned git module that is not in the cache
// (nim pull). It does not change nim.lock: a module that is not pinned is
// reported as an error.
func (e *Engine) FetchModules(ctx context.Context) ([]ModuleInfo, []error) {
	res := e.moduleResolver(ctx)
	res.Frozen = true
	mods, errs := e.loadModules(res)
	return e.moduleInfos(res, mods), errs
}

func (e *Engine) moduleInfos(res *modsource.Resolver, mods []*resource.Module) []ModuleInfo {
	infos := make([]ModuleInfo, 0, len(mods))
	for _, m := range mods {
		path := modulePathOf(m)
		info := ModuleInfo{
			Address: moduleAddress(path),
			Path:    path,
			Depth:   strings.Count(path, "."),
			Source:  m.Spec.Source,
			Ref:     m.Spec.Ref,
			Local:   strings.HasPrefix(m.Spec.Source, resource.ModuleSourcePathPrefix),
			Origin:  m.GetOrigin().String(),

			Replaced:   m.ReplacedBy != "",
			ReplacedBy: m.ReplacedBy,
		}
		if !info.Local && !info.Replaced {
			if sha, cached, err := res.Pinned(path, m.Spec.Source, m.Spec.Ref); err == nil {
				info.SHA, info.Cached = sha, cached
			}
		}
		infos = append(infos, info)
	}
	return infos
}

// moduleAddress turns a module path ("team.git") into module.team.module.git.
func moduleAddress(path string) string {
	return "module." + strings.ReplaceAll(path, ".", ".module.")
}

// UpdateModules moves the pin of git modules to the tip of their ref. names
// are module addresses or paths ("module.corp-certs", "team.git"); none means
// all of them.
func (e *Engine) UpdateModules(ctx context.Context, names []string) ([]ModuleUpdate, error) {
	want := map[string]bool{}
	for _, n := range names {
		path, err := parseModuleName(n)
		if err != nil {
			return nil, err
		}
		want[path] = true
	}

	// Discovery must not pin anything: the update below reports what changed.
	// A module that is not pinned yet is found through its manifest and pinned
	// by UpdateGit; modules nested inside it appear after that.
	res := e.moduleResolver(ctx)
	res.Frozen = true
	mods, errs := e.loadModules(res)
	for _, err := range errs {
		if !errors.Is(err, modsource.ErrNotPinned) {
			return nil, fmt.Errorf("loading modules: %w", err)
		}
	}
	res.Frozen = false

	var out []ModuleUpdate
	found := map[string]bool{}
	for _, m := range mods {
		path := modulePathOf(m)
		if len(want) > 0 && !want[path] {
			continue
		}
		found[path] = true
		u := ModuleUpdate{Address: moduleAddress(path)}
		if strings.HasPrefix(m.Spec.Source, resource.ModuleSourcePathPrefix) {
			u.Skipped = "local"
			out = append(out, u)
			continue
		}
		up, err := res.UpdateGit(path, m.Spec.Source, m.Spec.Ref)
		if err != nil {
			return out, fmt.Errorf("%s: %w", u.Address, err)
		}
		u.Old, u.New, u.Log, u.LogErr = up.Old, up.New, up.Log, up.LogErr
		out = append(out, u)
	}
	for n := range want {
		if !found[n] {
			return out, fmt.Errorf("no module %q is declared (see nim module list)", n)
		}
	}
	return out, nil
}

// parseModuleName reads a module address (module.team.module.git) or a module
// path (team.git) and returns the path.
func parseModuleName(n string) (string, error) {
	if strings.HasPrefix(n, "module.") {
		path, rest, err := resource.SplitModuleChain(n)
		if err != nil || rest != "" {
			if err == nil {
				err = fmt.Errorf("expected module.<name>")
			}
			return "", fmt.Errorf("module %q: %w", n, err)
		}
		return path, nil
	}
	for name := range strings.SplitSeq(n, ".") {
		if !resource.ModuleNameRe.MatchString(name) {
			return "", fmt.Errorf("module %q: invalid name %q (want %s)", n, name, resource.ModuleNameRe)
		}
	}
	return n, nil
}

// replacedModules returns one warning per module that modules.replace
// replaces. With frozen (--frozen-lock) a replaced module is an error: the
// plan would not match what nim.lock pins.
func replacedModules(resources []resource.Resource, frozen bool) ([]string, error) {
	var warnings []string
	for _, r := range resources {
		m, ok := r.(*resource.Module)
		if !ok || m.ReplacedBy == "" {
			continue
		}
		msg := fmt.Sprintf("%s replaced by %s", moduleAddress(modulePathOf(m)), m.ReplacedBy)
		if frozen {
			return nil, fmt.Errorf("--frozen-lock: %s (modules.replace in ~/.nim/config.yaml)", msg)
		}
		warnings = append(warnings, msg)
	}
	return warnings, nil
}
