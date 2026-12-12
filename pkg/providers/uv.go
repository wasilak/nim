package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/wasilak/nim/pkg/cmdutil"
	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
)

// UvProvider manages UvTools with uv, or pipx when uv is missing.
type UvProvider struct {
	// lookPath finds executables (tests replace it).
	lookPath func(string) string
}

// NewUvProvider creates a UvProvider.
func NewUvProvider() *UvProvider { return &UvProvider{lookPath: cmdutil.CheckExecutable} }

// Name returns the provider name.
func (p *UvProvider) Name() string { return "uv" }

// Available reports which backend is usable.
func (p *UvProvider) Available() (bool, string) {
	switch {
	case p.lookPath("uv") != "":
		return true, "uv found"
	case p.lookPath("pipx") != "":
		return true, "uv not found; using pipx"
	}
	return false, "neither uv nor pipx found in PATH; install uv from https://docs.astral.sh/uv/"
}

// backend resolves auto to uv or pipx.
func (p *UvProvider) backend(configured string) string {
	if configured == "uv" || configured == "pipx" {
		return configured
	}
	if p.lookPath("uv") != "" {
		return "uv"
	}
	return "pipx"
}

// installed lists tool → version for a backend.
func (p *UvProvider) installed(ctx context.Context, backend string) (map[string]string, error) {
	out := map[string]string{}
	if backend == "pipx" {
		stdout, _, err := cmdutil.RunSimpleFn(ctx, "pipx", "list", "--json")
		if err != nil {
			return nil, fmt.Errorf("pipx list: %w", err)
		}
		var parsed struct {
			Venvs map[string]struct {
				Metadata struct {
					MainPackage struct {
						Package        string `json:"package"`
						PackageVersion string `json:"package_version"`
					} `json:"main_package"`
				} `json:"metadata"`
			} `json:"venvs"`
		}
		if err := json.Unmarshal([]byte(stdout), &parsed); err != nil {
			return nil, fmt.Errorf("parsing pipx list: %w", err)
		}
		for name, v := range parsed.Venvs {
			out[name] = v.Metadata.MainPackage.PackageVersion
		}
		return out, nil
	}
	stdout, _, err := cmdutil.RunSimpleFn(ctx, "uv", "tool", "list")
	if err != nil {
		return nil, fmt.Errorf("uv tool list: %w", err)
	}
	// "ruff v0.6.9" lines, each followed by "- ruff" executable lines.
	for line := range strings.SplitSeq(stdout, "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && !strings.HasPrefix(line, "-") {
			out[f[0]] = strings.TrimPrefix(f[1], "v")
		}
	}
	return out, nil
}

// InstalledForKind implements provider.CoverageProvider (nim.lock, stats).
func (p *UvProvider) InstalledForKind(ctx context.Context, kind string) (map[string]string, error) {
	if kind != resource.KindUvTools {
		return nil, nil
	}
	return p.installed(ctx, p.backend("auto"))
}

// Reconcile compares desired tools with the installed ones.
func (p *UvProvider) Reconcile(ctx context.Context, desired []resource.ResourceGroup[any], state []provider.ResourceState) provider.GroupPlan {
	var plan provider.GroupPlan
	cache := map[string]map[string]string{}
	for _, g := range desired {
		if g.Kind != resource.KindUvTools {
			continue
		}
		backend := "auto"
		if spec, ok := g.RawSpec.(resource.UvToolsSpec); ok && spec.Backend != "" {
			backend = spec.Backend
		}
		b := p.backend(backend)
		if _, ok := cache[b]; !ok {
			inst, err := p.installed(ctx, b)
			if err != nil {
				plan.Warnings = append(plan.Warnings, provider.PlanWarning{GroupID: g.Kind + "/" + g.Name, Severity: "error", Message: err.Error()})
				continue
			}
			cache[b] = inst
		}
		sub := provider.BaseReconcile(resource.KindUvTools, []resource.ResourceGroup[any]{g}, stateFor(state, g.Name), cache[b], nil)
		mergePlan(&plan, sub)
	}
	// Groups only in state: let BaseReconcile plan their removal.
	mergePlan(&plan, provider.BaseReconcile(resource.KindUvTools, nil, statesNotIn(state, desired, resource.KindUvTools), nil, nil))
	return plan
}

// Apply installs, reinstalls (version change) or uninstalls tools.
func (p *UvProvider) Apply(ctx context.Context, plan provider.GroupPlan) ([]provider.ApplyItemResult, error) {
	var results []provider.ApplyItemResult
	for _, a := range plan.Additions {
		for _, it := range a.Items {
			results = append(results, provider.ApplyItemResult{Kind: a.Kind, Group: a.Group, Item: it.Name, Op: "add", Err: p.install(ctx, it, false)})
		}
	}
	for _, m := range plan.Modifications {
		for _, c := range m.Changes {
			it := resource.ResourceItem{Name: c.ItemName, Version: c.NewState.Version}
			results = append(results, provider.ApplyItemResult{Kind: m.Kind, Group: m.Group, Item: c.ItemName, Op: "modify", Err: p.install(ctx, it, true)})
		}
	}
	for _, r := range plan.Removals {
		for _, it := range r.Items {
			b := p.backend(it.Metadata[resource.MetaUvBackend])
			_, stderr, err := cmdutil.RunSimpleFn(ctx, b, uninstallArgs(b, it.Name)...)
			if err != nil {
				err = fmt.Errorf("uninstall %s: %s: %w", it.Name, strings.TrimSpace(stderr), err)
			}
			results = append(results, provider.ApplyItemResult{Kind: r.Kind, Group: r.Group, Item: it.Name, Op: "remove", Err: err})
		}
	}
	return results, nil
}

func uninstallArgs(backend, name string) []string {
	if backend == "pipx" {
		return []string{"uninstall", name}
	}
	return []string{"tool", "uninstall", name}
}

// install runs uv tool install (or pipx install + inject).
func (p *UvProvider) install(ctx context.Context, it resource.ResourceItem, force bool) error {
	b := p.backend(it.Metadata[resource.MetaUvBackend])
	spec := it.Name
	if it.Version != "" && it.Version != "latest" {
		spec += "==" + it.Version
	}
	var with []string
	if w := it.Metadata[resource.MetaUvWith]; w != "" {
		with = strings.Split(w, ",")
	}
	python := it.Metadata[resource.MetaUvPython]
	runCmd := func(args ...string) error {
		if _, stderr, err := cmdutil.RunSimpleFn(ctx, b, args...); err != nil {
			return fmt.Errorf("%s %s: %s: %w", b, strings.Join(args, " "), strings.TrimSpace(stderr), err)
		}
		return nil
	}
	if b == "pipx" {
		args := []string{"install", spec}
		if force {
			args = append(args, "--force")
		}
		if python != "" {
			args = append(args, "--python", python)
		}
		if err := runCmd(args...); err != nil {
			return err
		}
		if len(with) > 0 {
			return runCmd(append([]string{"inject", it.Name}, with...)...)
		}
		return nil
	}
	args := []string{"tool", "install", spec}
	if force {
		args = append(args, "--force")
	}
	for _, w := range with {
		args = append(args, "--with", w)
	}
	if python != "" {
		args = append(args, "--python", python)
	}
	return runCmd(args...)
}

// Import is not supported; plan imports installed tools as additions.
func (p *UvProvider) Import(_ context.Context, _ string) (provider.ResourceState, error) {
	return provider.ResourceState{}, fmt.Errorf("import not supported for uv")
}

// Discover implements provider.Discoverer.
func (p *UvProvider) Discover(ctx context.Context) ([]provider.DiscoveredItem, error) {
	inst, err := p.installed(ctx, p.backend("auto"))
	if err != nil {
		return nil, err
	}
	return discoverFromInstalled(resource.KindUvTools, inst), nil
}
