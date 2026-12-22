package providers

import (
	"slices"
	"strings"
	"testing"

	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
)

// herdrStatusOut is `herdr integration status` output (herdr 0.9.5), with
// the outdated, needs-repair and legacy forms from its source added.
const herdrStatusOut = `pi: current (v9) (/Users/me/.pi/agent/extensions/herdr-agent-state.ts)
claude: current (v11) (/Users/me/.claude/hooks/herdr-agent-state.sh)
codex: not installed (/Users/me/.codex/herdr-agent-state.sh)
opencode: outdated (v12 < v13) (/Users/me/.config/opencode/plugins/herdr-agent-state.js)
hermes: needs repair (v5) (/Users/me/.hermes/plugins/herdr-agent-state/__init__.py)
grok: outdated (legacy < v3) (/Users/me/.grok/hooks/herdr-agent-state.sh)
kimi: current (v2) (/Users/me/.kimi-code/hooks/herdr-agent-state.sh)
letta (experimental): not installed (/Users/me/.letta/hooks/herdr-agent-session.sh)
`

func herdrIntGroup(t *testing.T, targets ...string) resource.ResourceGroup[any] {
	t.Helper()
	y := "apiVersion: github.com/wasilak/nim/v1\nkind: HerdrIntegrations\nmetadata:\n  name: herdr\nspec:\n  integrations:\n"
	for _, tg := range targets {
		y += "    - target: " + tg + "\n"
	}
	r, err := resource.UnmarshalYAML([]byte(y))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	return r.ToGroup()
}

func TestHerdrIntegrationStatusParse(t *testing.T) {
	recordCommands(t, map[string]string{"herdr integration status": herdrStatusOut})
	got, err := (&HerdrIntegrationProvider{}).integrations(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]herdrIntegration{
		"pi":       {State: "current", Version: "v9", Detail: "current (v9)"},
		"claude":   {State: "current", Version: "v11", Detail: "current (v11)"},
		"codex":    {State: "not installed", Detail: "not installed"},
		"opencode": {State: "outdated", Version: "v12", Detail: "outdated (v12 < v13)"},
		"hermes":   {State: "needs repair", Version: "v5", Detail: "needs repair (v5)"},
		"grok":     {State: "outdated", Version: "legacy", Detail: "outdated (legacy < v3)"},
		"kimi":     {State: "current", Version: "v2", Detail: "current (v2)"},
		"letta":    {State: "not installed", Detail: "not installed"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d integrations: %+v", len(got), got)
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s = %+v, want %+v", k, got[k], w)
		}
	}
}

func TestHerdrIntegrationProvider(t *testing.T) {
	calls := recordCommands(t, map[string]string{"herdr integration status": herdrStatusOut})
	p := &HerdrIntegrationProvider{lookPath: func(n string) string { return "/bin/" + n }}
	state := []provider.ResourceState{{Kind: resource.KindHerdrIntegrations, Group: "herdr", Items: []resource.ItemState{
		{Name: "claude"},   // current: in sync
		{Name: "opencode"}, // outdated: reinstall
		{Name: "hermes"},   // needs repair: reinstall
		{Name: "kimi"},     // dropped from the manifest: uninstall
		{Name: "letta"},    // dropped, already not installed: no command
	}}}
	// pi is current but untracked: adopted without a command. codex is missing.
	plan := p.Reconcile(t.Context(), []resource.ResourceGroup[any]{herdrIntGroup(t, "claude", "opencode", "hermes", "pi", "codex", "nosuch")}, state)

	var adds []string
	for _, a := range plan.Additions {
		for _, it := range a.Items {
			adds = append(adds, it.Name)
		}
	}
	if !slices.Equal(adds, []string{"pi", "codex"}) {
		t.Fatalf("additions = %v", adds)
	}
	if len(plan.Modifications) != 1 || len(plan.Modifications[0].Changes) != 2 || plan.Modifications[0].Changes[0].Diff != "outdated (v12 < v13)" {
		t.Fatalf("modifications = %+v", plan.Modifications)
	}
	var removed []string
	for _, r := range plan.Removals {
		for _, it := range r.Items {
			removed = append(removed, it.Name)
		}
	}
	slices.Sort(removed)
	if !slices.Equal(removed, []string{"kimi", "letta"}) {
		t.Fatalf("removals = %v", removed)
	}
	if len(plan.Warnings) != 1 || plan.Warnings[0].ItemID != "nosuch" {
		t.Fatalf("warnings = %+v", plan.Warnings)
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
		if c != "herdr integration status" {
			applied = append(applied, c)
		}
	}
	want := strings.Join([]string{
		"herdr integration install codex",
		"herdr integration install opencode",
		"herdr integration install hermes",
		"herdr integration uninstall kimi",
	}, "\n")
	if got := strings.Join(applied, "\n"); got != want {
		t.Fatalf("commands:\n%s\nwant:\n%s", got, want)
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
	if !slices.Equal(names, []string{"claude", "grok", "hermes", "kimi", "opencode", "pi"}) {
		t.Fatalf("discover = %v", names)
	}
}
