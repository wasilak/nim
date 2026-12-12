package engine

import (
	"testing"

	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
)

func TestParseTargets(t *testing.T) {
	inputs := []string{resource.KindHomeBrewPackages, resource.KindHomeBrewPackages + "/core-tools", resource.KindHomeBrewPackages + "/core-tools/ripgrep"}
	parsed, err := ParseTargets(inputs)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(parsed) != 3 {
		t.Fatalf("expected 3 parsed targets, got %d", len(parsed))
	}
	if parsed[0].Kind != resource.KindHomeBrewPackages {
		t.Fatalf("expected kind %s, got %s", resource.KindHomeBrewPackages, parsed[0].Kind)
	}
	if parsed[1].Group != "core-tools" {
		t.Fatalf("expected group core-tools, got %s", parsed[1].Group)
	}
	if parsed[2].Item != "ripgrep" {
		t.Fatalf("expected item ripgrep, got %s", parsed[2].Item)
	}
}

func TestParseTargets_BracketedFormat(t *testing.T) {
	inputs := []string{resource.KindHomeBrewPackages, resource.KindHomeBrewPackages + "/homebrew-packages", resource.KindHomeBrewPackages + "/homebrew-packages[eza]"}
	parsed, err := ParseTargets(inputs)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(parsed) != 3 {
		t.Fatalf("expected 3 parsed targets, got %d", len(parsed))
	}
	if parsed[0].Kind != resource.KindHomeBrewPackages || parsed[0].Group != "" || parsed[0].Item != "" {
		t.Fatalf("expected kind only")
	}
	if parsed[1].Kind != resource.KindHomeBrewPackages || parsed[1].Group != "homebrew-packages" || parsed[1].Item != "" {
		t.Fatalf("expected kind and group")
	}
	if parsed[2].Kind != resource.KindHomeBrewPackages || parsed[2].Group != "homebrew-packages" || parsed[2].Item != "eza" {
		t.Fatalf("expected kind, group, item from bracketed format")
	}
}

func TestTargetMatch_Matches(t *testing.T) {
	tm := TargetMatch{Kind: resource.KindHomeBrewPackages, Group: "core-tools", Item: "ripgrep"}
	if !tm.Matches(resource.KindHomeBrewPackages, "core-tools", "ripgrep") {
		t.Fatalf("expected match to be true")
	}
	if tm.Matches(resource.KindHomeBrewPackages, "other", "ripgrep") {
		t.Fatalf("expected group mismatch to be false")
	}
}

func TestParseTargets_Regex(t *testing.T) {
	parsed, err := ParseTargets([]string{"/rip.*/", "/ManagedFile/", "/invalid[/"})
	if err == nil {
		t.Fatal("expected error for invalid regex")
	}
	_ = parsed

	parsed, err = ParseTargets([]string{"/rip.*/", "/ManagedFile/"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(parsed) != 2 {
		t.Fatalf("expected 2 targets, got %d", len(parsed))
	}
	if !parsed[0].IsRegex() || !parsed[1].IsRegex() {
		t.Fatal("expected both targets to be regex")
	}

	// /rip.*/ matches item-level identifier
	if !parsed[0].Matches(resource.KindHomeBrewPackages, "core-tools", "ripgrep") {
		t.Fatal("regex /rip.*/ should match ripgrep item")
	}
	if parsed[0].Matches(resource.KindHomeBrewPackages, "core-tools", "neovim") {
		t.Fatal("regex /rip.*/ should not match neovim")
	}
	// case-insensitive
	if !parsed[0].Matches(resource.KindHomeBrewPackages, "core-tools", "Ripgrep") {
		t.Fatal("regex match should be case-insensitive")
	}

	// /ManagedFile/ matches kind-level
	if !parsed[1].Matches("ManagedFile", "dotfiles", "") {
		t.Fatal("regex /ManagedFile/ should match ManagedFile kind")
	}
	if parsed[1].Matches(resource.KindHomeBrewPackages, "core-tools", "") {
		t.Fatal("regex /ManagedFile/ should not match HomeBrewPackages")
	}
}

func TestFilterPlanByTargetsKeepsContents(t *testing.T) {
	plan := provider.GroupPlan{
		Additions: []provider.GroupAddition{{Kind: "ManagedFile", Group: "g", Items: []resource.ResourceItem{{Name: "a"}, {Name: "b"}},
			Contents: map[string]string{"a": "A"}, RawSpec: "spec"}},
		Removals: []provider.GroupRemoval{{Kind: "ManagedFile", Group: "g", Items: []resource.ResourceItem{{Name: "c"}}, Contents: map[string]string{"c": "C"}}},
	}
	targets, err := ParseTargets([]string{"ManagedFile/g[a]", "ManagedFile/g[c]"})
	if err != nil {
		t.Fatal(err)
	}
	out := filterPlanByTargets(plan, targets)
	if len(out.Additions) != 1 || out.Additions[0].Contents["a"] != "A" || out.Additions[0].RawSpec != "spec" {
		t.Fatalf("additions = %+v", out.Additions)
	}
	if len(out.Removals) != 1 || out.Removals[0].Contents["c"] != "C" {
		t.Fatalf("removals = %+v", out.Removals)
	}
}
