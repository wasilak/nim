package engine

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
	"github.com/wasilak/nim/pkg/state"
)

func stateWith(groups map[string][]string) *state.State {
	st := state.NewState()
	for g, items := range groups {
		var is []resource.ItemState
		for _, n := range items {
			is = append(is, resource.ItemState{Name: n})
		}
		st.SetResourceGroup(provider.ResourceState{Kind: resource.KindHomeBrewPackages, Group: g, Items: is})
	}
	return st
}

func stateItems(t *testing.T, e *Engine, group string) []string {
	t.Helper()
	st, err := e.StateBackend.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	g, ok := st.GetResourceGroup(resource.KindHomeBrewPackages, group)
	if !ok {
		return nil
	}
	var out []string
	for _, it := range g.Items {
		out = append(out, it.Name)
	}
	slices.Sort(out)
	return out
}

// mvEngine has a root group "tools" and "extra", and module cli with group "tools".
func mvEngine(t *testing.T, st *state.State) *Engine {
	t.Helper()
	e, _ := currentEngine(t, map[string]string{
		"tools.yaml":  brewManifest("tools", "ripgrep", "fd"),
		"extra.yaml":  brewManifest("extra", "bat"),
		"module.yaml": "apiVersion: github.com/wasilak/nim/v1\nkind: Module\nmetadata:\n  name: cli\nspec:\n  source: path:modules/cli\n",
	}, st)
	dir := filepath.Join(e.Config.DotfilesRoot, "modules", "cli", "resources")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tools.yaml"), []byte(brewManifest("tools", "ripgrep", "fd")), 0o644); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestStateMvGroup(t *testing.T) {
	tests := []struct {
		name     string
		state    map[string][]string
		src, dst string
		wantErr  string
		check    func(t *testing.T, e *Engine)
	}{
		{
			name:  "root group into a module",
			state: map[string][]string{"tools": {"ripgrep", "fd"}},
			src:   "HomeBrewPackages/tools", dst: "module.cli.HomeBrewPackages/tools",
			check: func(t *testing.T, e *Engine) {
				if got := stateItems(t, e, "cli::tools"); !slices.Equal(got, []string{"fd", "ripgrep"}) {
					t.Errorf("cli::tools = %v", got)
				}
				if got := stateItems(t, e, "tools"); got != nil {
					t.Errorf("source group still in state: %v", got)
				}
			},
		},
		{
			name:  "internal key form",
			state: map[string][]string{"tools": {"ripgrep"}},
			src:   "HomeBrewPackages/tools", dst: "HomeBrewPackages/cli::tools",
			check: func(t *testing.T, e *Engine) {
				if got := stateItems(t, e, "cli::tools"); !slices.Equal(got, []string{"ripgrep"}) {
					t.Errorf("cli::tools = %v", got)
				}
			},
		},
		{
			name:  "group into an existing group",
			state: map[string][]string{"tools": {"ripgrep"}, "extra": {"bat"}},
			src:   "HomeBrewPackages/tools", dst: "HomeBrewPackages/extra",
			check: func(t *testing.T, e *Engine) {
				if got := stateItems(t, e, "extra"); !slices.Equal(got, []string{"bat", "ripgrep"}) {
					t.Errorf("extra = %v", got)
				}
			},
		},
		{
			name:  "module group back to the root",
			state: map[string][]string{"cli::tools": {"ripgrep"}},
			src:   "module.cli.HomeBrewPackages/tools", dst: "HomeBrewPackages/tools",
			check: func(t *testing.T, e *Engine) {
				if got := stateItems(t, e, "tools"); !slices.Equal(got, []string{"ripgrep"}) {
					t.Errorf("tools = %v", got)
				}
			},
		},
		{
			name:  "item form: destination group lacks the item",
			state: map[string][]string{"tools": {"ripgrep", "fd"}, "extra": {"bat"}},
			src:   "HomeBrewPackages/tools[fd]", dst: "HomeBrewPackages/extra[fd]",
			wantErr: "does not contain item", // extra does not declare fd: unchanged rule
		},
		{
			name:  "item form into a module group",
			state: map[string][]string{"tools": {"ripgrep", "fd"}},
			src:   "HomeBrewPackages/tools[fd]", dst: "module.cli.HomeBrewPackages/tools[fd]",
			check: func(t *testing.T, e *Engine) {
				if got := stateItems(t, e, "cli::tools"); !slices.Equal(got, []string{"fd"}) {
					t.Errorf("cli::tools = %v", got)
				}
				if got := stateItems(t, e, "tools"); !slices.Equal(got, []string{"ripgrep"}) {
					t.Errorf("tools = %v", got)
				}
			},
		},
		{
			name:  "same item in both groups",
			state: map[string][]string{"tools": {"ripgrep"}, "cli::tools": {"ripgrep"}},
			src:   "HomeBrewPackages/tools", dst: "module.cli.HomeBrewPackages/tools",
			wantErr: `item "ripgrep" exists in both`,
		},
		{
			name:  "destination not in the configuration",
			state: map[string][]string{"tools": {"ripgrep"}},
			src:   "HomeBrewPackages/tools", dst: "module.nope.HomeBrewPackages/tools",
			wantErr: "does not exist in desired configuration",
		},
		{
			name:  "different kinds",
			state: map[string][]string{"tools": {"ripgrep"}},
			src:   "HomeBrewPackages/tools", dst: "HomeBrewCasks/tools",
			wantErr: "different kinds",
		},
		{
			name:  "destination with an item",
			state: map[string][]string{"tools": {"ripgrep"}},
			src:   "HomeBrewPackages/tools", dst: "module.cli.HomeBrewPackages/tools[ripgrep]",
			wantErr: "needs a group as destination",
		},
		{
			name:  "source not in state",
			state: map[string][]string{"extra": {"bat"}},
			src:   "HomeBrewPackages/tools", dst: "module.cli.HomeBrewPackages/tools",
			wantErr: "not found in state",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := mvEngine(t, stateWith(tt.state))
			res, err := e.StateMv(t.Context(), StateMvOptions{Source: tt.src, Destination: tt.dst})
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("StateMv() error = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !res.Success {
				t.Errorf("Success = false")
			}
			tt.check(t, e)
		})
	}
}
