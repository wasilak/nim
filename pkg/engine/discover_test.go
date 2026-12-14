package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/wasilak/nim/pkg/config"
	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
	"github.com/wasilak/nim/pkg/state"
)

// discoverProvider is a fake provider that also implements Discoverer.
type discoverProvider struct {
	fakeProvider
	items []provider.DiscoveredItem
}

func (d *discoverProvider) Discover(context.Context) ([]provider.DiscoveredItem, error) {
	return d.items, nil
}

func TestDiscover(t *testing.T) {
	root := t.TempDir()
	res := filepath.Join(root, "resources")
	if err := os.MkdirAll(res, 0o755); err != nil {
		t.Fatal(err)
	}
	// Declared in another namespace: still managed.
	manifest := "apiVersion: github.com/wasilak/nim/v1\nkind: HomeBrewPackages\nmetadata:\n  name: cli\n  namespace: work\nspec:\n  formulae:\n    - name: tool\n"
	if err := os.WriteFile(filepath.Join(res, "brew.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	brew := &discoverProvider{fakeProvider: *newFakeProvider("disc-brew"), items: []provider.DiscoveredItem{
		{Kind: "HomeBrewPackages", Name: "ripgrep"},
		{Kind: "HomeBrewPackages", Name: "tapowner/tap/tool"}, // managed by short name
		{Kind: "HomeBrewPackages", Name: "fd"},                // in state
		{Kind: "HomeBrewPackages", Name: "python@3.13"},       // ignored
	}}
	plain := newFakeProvider("disc-plain")
	provider.Register("disc-brew", brew, "HomeBrewPackages")
	provider.Register("disc-plain", plain, "AISkillPackages")

	st := state.NewState()
	st.SetResourceGroup(provider.ResourceState{Kind: "HomeBrewPackages", Group: "old", Items: []resource.ItemState{{Name: "fd"}}})
	cfg := config.DefaultConfig()
	cfg.DotfilesRoot = root
	cfg.Discover.Ignore = map[string][]string{"HomeBrewPackages": {"python@*"}}
	e := &Engine{
		Config:          cfg,
		TemplateContext: config.NewTemplateContext(),
		StateBackend:    &memStateBackend{saved: st},
		Providers:       map[string]provider.Provider{"disc-brew": brew, "disc-plain": plain},
	}
	got, err := e.Discover(t.Context(), DiscoverOptions{Kinds: []string{"homebrewpackages", "AISkillPackages"}})
	if err != nil {
		t.Fatal(err)
	}
	items := got.Items["HomeBrewPackages"]
	if len(items) != 1 || items[0].Name != "ripgrep" {
		t.Fatalf("items = %+v", got.Items)
	}
	if len(got.Unsupported) != 1 || got.Unsupported[0] != "AISkillPackages" {
		t.Fatalf("unsupported = %v", got.Unsupported)
	}
}
