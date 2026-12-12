package providers

import (
	"context"
	"fmt"
	"strings"

	"github.com/wasilak/nim/pkg/cmdutil"
	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
)

// discoverFromInstalled converts an InstalledForKind map to discovered items.
func discoverFromInstalled(kind string, installed map[string]string) []provider.DiscoveredItem {
	out := make([]provider.DiscoveredItem, 0, len(installed))
	for name, version := range installed {
		out = append(out, provider.DiscoveredItem{Kind: kind, Name: name, Version: version})
	}
	return out
}

// Discover implements provider.Discoverer. Formulae come from
// `brew leaves --installed-on-request`, so dependencies are not reported.
func (p *BrewProvider) Discover(ctx context.Context) ([]provider.DiscoveredItem, error) {
	var out []provider.DiscoveredItem

	leaves, _, err := cmdutil.RunSimpleFn(ctx, "brew", "leaves", "--installed-on-request")
	if err != nil {
		return nil, fmt.Errorf("brew leaves: %w", err)
	}
	versions, err := p.InstalledForKind(ctx, resource.KindHomeBrewPackages)
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(leaves, "\n") {
		name := strings.TrimSpace(line)
		if name == "" {
			continue
		}
		// leaves prints tap-qualified names for tap formulae (user/tap/name);
		// brew list --versions prints the short name.
		short := name[strings.LastIndex(name, "/")+1:]
		out = append(out, provider.DiscoveredItem{Kind: resource.KindHomeBrewPackages, Name: name, Version: versions[short]})
	}

	casks, _, err := cmdutil.RunSimpleFn(ctx, "brew", "list", "--cask", "--versions")
	if err != nil {
		return nil, fmt.Errorf("brew list --cask: %w", err)
	}
	for _, line := range strings.Split(casks, "\n") {
		if f := strings.Fields(line); len(f) > 0 {
			item := provider.DiscoveredItem{Kind: resource.KindHomeBrewCasks, Name: f[0]}
			if len(f) > 1 {
				item.Version = f[len(f)-1]
			}
			out = append(out, item)
		}
	}

	taps, err := p.InstalledForKind(ctx, resource.KindHomeBrewTaps)
	if err != nil {
		return nil, err
	}
	return append(out, discoverFromInstalled(resource.KindHomeBrewTaps, taps)...), nil
}

// Discover implements provider.Discoverer.
func (p *NpmProvider) Discover(ctx context.Context) ([]provider.DiscoveredItem, error) {
	return discoverFromInstalled(resource.KindNpmPackages, p.getInstalledPackages(ctx)), nil
}

// Discover implements provider.Discoverer.
func (p *CargoProvider) Discover(ctx context.Context) ([]provider.DiscoveredItem, error) {
	return discoverFromInstalled(resource.KindCargoPackages, p.getInstalledPackages(ctx)), nil
}

// Discover implements provider.Discoverer: package paths and versions from
// `go version -m`.
func (p *GoProvider) Discover(ctx context.Context) ([]provider.DiscoveredItem, error) {
	versions, err := p.InstalledVersions(ctx, resource.KindGoPackages)
	if err != nil {
		return nil, err
	}
	return discoverFromInstalled(resource.KindGoPackages, versions), nil
}

// Discover implements provider.Discoverer. Detail carries the app name.
func (p *AppStoreProvider) Discover(ctx context.Context) ([]provider.DiscoveredItem, error) {
	stdout, _, err := cmdutil.RunSimpleFn(ctx, "mas", "list")
	if err != nil {
		return nil, fmt.Errorf("mas list: %w", err)
	}
	var out []provider.DiscoveredItem
	for _, line := range strings.Split(stdout, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		e := parseMasListLine(line)
		if e.id != "" {
			out = append(out, provider.DiscoveredItem{Kind: resource.KindAppStoreApps, Name: e.id, Version: e.version, Detail: e.name})
		}
	}
	return out, nil
}
