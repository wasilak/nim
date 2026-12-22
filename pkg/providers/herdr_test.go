package providers

import (
	"slices"
	"strings"
	"testing"

	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
)

// herdrListJSON is trimmed `herdr plugin list --json` output (herdr 0.9.5).
const herdrListJSON = `{"id":"cli:plugin","result":{"type":"plugin_list","plugins":[
 {"plugin_id":"herdr-bar","source":{"kind":"github","owner":"jeffarese","repo":"herdr-bar","resolved_commit":"a10d06386838438b"}},
 {"plugin_id":"herdr.pane-name","source":{"kind":"github","owner":"go-min","repo":"herdr-pane-name","requested_ref":"v0.1.0","resolved_commit":"02ab7a62026008"}},
 {"plugin_id":"adopted","source":{"kind":"github","owner":"me","repo":"mono","subdir":"plugins/adopted","resolved_commit":"bbbbbbbbbbbb"}},
 {"plugin_id":"old.plugin","source":{"kind":"github","owner":"me","repo":"old","resolved_commit":"cccccccccccc"}},
 {"plugin_id":"local.dev","source":{"kind":"local"}}
]}}`

func herdrGroup(t *testing.T) resource.ResourceGroup[any] {
	t.Helper()
	y := `apiVersion: github.com/wasilak/nim/v1
kind: HerdrPlugins
metadata:
  name: herdr
spec:
  plugins:
    - source: JeffArese/herdr-bar
    - source: go-min/herdr-pane-name
      ref: v0.1.1
    - source: fabiogaliano/herdr-command-palette
    - source: me/mono/plugins/adopted
    - source: rjyo/herdr-window-title-sync
`
	r, err := resource.UnmarshalYAML([]byte(y))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	return r.ToGroup()
}

func TestHerdrProvider(t *testing.T) {
	calls := recordCommands(t, map[string]string{"herdr plugin list --json": herdrListJSON})
	p := &HerdrProvider{lookPath: func(n string) string { return "/bin/" + n }}
	state := []provider.ResourceState{{Kind: resource.KindHerdrPlugins, Group: "herdr", Items: []resource.ItemState{
		{Name: "JeffArese/herdr-bar"},          // installed, same ref: in sync (name case differs)
		{Name: "go-min/herdr-pane-name"},       // installed with another ref: modify
		{Name: "rjyo/herdr-window-title-sync"}, // tracked but uninstalled outside nim: add again
		{Name: "me/old"},                       // dropped from the manifest: remove
	}}}

	plan := p.Reconcile(t.Context(), []resource.ResourceGroup[any]{herdrGroup(t)}, state)

	var adds []string
	for _, a := range plan.Additions {
		for _, it := range a.Items {
			adds = append(adds, it.Name)
		}
	}
	wantAdds := []string{"fabiogaliano/herdr-command-palette", "me/mono/plugins/adopted", "rjyo/herdr-window-title-sync"}
	if !slices.Equal(adds, wantAdds) {
		t.Fatalf("additions = %v, want %v", adds, wantAdds)
	}
	if len(plan.Modifications) != 1 || plan.Modifications[0].Changes[0].Diff != "ref: v0.1.0 -> v0.1.1" {
		t.Fatalf("modifications = %+v", plan.Modifications)
	}
	if len(plan.Removals) != 1 || plan.Removals[0].Items[0].Name != "me/old" {
		t.Fatalf("removals = %+v", plan.Removals)
	}

	results, err := p.Apply(t.Context(), plan)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if r.Err != nil {
			t.Fatalf("%s %s: %v", r.Op, r.Item, r.Err)
		}
	}
	var applied []string
	for _, c := range *calls {
		if c != "herdr plugin list --json" {
			applied = append(applied, c)
		}
	}
	// The adopted plugin is installed with the same ref: no command for it.
	want := strings.Join([]string{
		"herdr plugin install --yes fabiogaliano/herdr-command-palette",
		"herdr plugin install --yes rjyo/herdr-window-title-sync",
		"herdr plugin install --ref v0.1.1 --yes go-min/herdr-pane-name",
		"herdr plugin uninstall old.plugin",
	}, "\n")
	if got := strings.Join(applied, "\n"); got != want {
		t.Fatalf("commands:\n%s\nwant:\n%s", got, want)
	}
}

func TestHerdrProviderRemovedGroupAndDiscover(t *testing.T) {
	calls := recordCommands(t, map[string]string{"herdr plugin list --json": herdrListJSON})
	p := &HerdrProvider{lookPath: func(string) string { return "" }}
	if ok, _ := p.Available(); ok {
		t.Fatal("Available without herdr on PATH")
	}

	// A whole group gone from the manifests: uninstall its plugins; a plugin
	// already gone from herdr needs no command.
	state := []provider.ResourceState{{Kind: resource.KindHerdrPlugins, Group: "gone", Items: []resource.ItemState{{Name: "me/old"}, {Name: "me/vanished"}}}}
	plan := p.Reconcile(t.Context(), nil, state)
	if _, err := p.Apply(t.Context(), plan); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(*calls, "herdr plugin uninstall old.plugin") || slices.ContainsFunc(*calls, func(c string) bool { return strings.Contains(c, "vanished") }) {
		t.Fatalf("calls = %v", *calls)
	}

	items, err := p.Discover(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, it := range items {
		names = append(names, it.Name)
	}
	slices.Sort(names)
	want := []string{"go-min/herdr-pane-name", "jeffarese/herdr-bar", "me/mono/plugins/adopted", "me/old"}
	if !slices.Equal(names, want) {
		t.Fatalf("discover = %v, want %v (local plugins are left out)", names, want)
	}
}
