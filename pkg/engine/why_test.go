package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wasilak/nim/pkg/config"
	"github.com/wasilak/nim/pkg/facts"
	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
	"github.com/wasilak/nim/pkg/state"
)

func TestWhy(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := filepath.Join(home, "dotfiles")
	res := filepath.Join(root, "resources")
	if err := os.MkdirAll(res, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(res, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	zshrc := filepath.Join(home, ".config", "zsh", "zshrc")
	write("zsh.yaml", `apiVersion: github.com/wasilak/nim/v1
kind: ManagedFile
metadata:
  name: zsh
  notify: [reload]
spec:
  files:
    - destination: ~/.config/zsh/zshrc
      source: x
`)
	write("brew.yaml", "apiVersion: github.com/wasilak/nim/v1\nkind: HomeBrewPackages\nmetadata:\n  name: cli\n  dependsOn: [ManagedFile/zsh]\nspec:\n  formulae:\n    - name: ripgrep\n")
	write("work.yaml", "apiVersion: github.com/wasilak/nim/v1\nkind: CargoPackages\nmetadata:\n  name: work\n  namespace: work\nspec:\n  packages:\n    - name: ripgrep\n")
	write("h.yaml", "apiVersion: github.com/wasilak/nim/v1\nkind: Handler\nmetadata:\n  name: reload\nspec:\n  run: 'true'\n")

	// A symlink to the managed file resolves to it.
	if err := os.MkdirAll(filepath.Dir(zshrc), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(zshrc, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(home, ".zshrc")
	if err := os.Symlink(zshrc, link); err != nil {
		t.Fatal(err)
	}

	st := state.NewState()
	st.SetResourceGroup(provider.ResourceState{Kind: "HomeBrewPackages", Group: "cli", Items: []resource.ItemState{{Name: "ripgrep", Version: "15.1.0"}}})
	st.SetResourceGroup(provider.ResourceState{Kind: "NpmPackages", Group: "old", Items: []resource.ItemState{{Name: "left-pad"}}})
	cfg := config.DefaultConfig()
	cfg.DotfilesRoot = root
	e := &Engine{Config: cfg, TemplateContext: config.NewTemplateContext(), StateBackend: &memStateBackend{saved: st}}

	tests := []struct {
		query string
		want  string // comma-separated IDs
		hint  string
	}{
		{"~/.config/zsh/zshrc", "ManagedFile/zsh[" + zshrc + "]", ""},
		{link, "ManagedFile/zsh[" + zshrc + "]", ""},
		{"ripgrep", "CargoPackages/work[ripgrep],HomeBrewPackages/cli[ripgrep]", ""},
		{"HomeBrewPackages/cli[ripgrep]", "HomeBrewPackages/cli[ripgrep]", ""},
		{"left-pad", "NpmPackages/old[left-pad]", ""},
		{"~/.config/zsh/other", "", "closest managed directory"},
		{"nope", "", "nim discover"},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			r, err := e.Why(t.Context(), tt.query, "default")
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, m := range r.Matches {
				ids = append(ids, m.ID)
			}
			if strings.Join(ids, ",") != tt.want {
				t.Fatalf("ids = %v, want %s", ids, tt.want)
			}
			if tt.hint != "" && !strings.Contains(r.Hint, tt.hint) {
				t.Fatalf("hint = %q", r.Hint)
			}
		})
	}

	r, _ := e.Why(t.Context(), "ripgrep", "default")
	cargo, brew := r.Matches[0], r.Matches[1]
	if cargo.Active || !strings.Contains(cargo.Inactive, "namespace work") {
		t.Fatalf("cargo = %+v", cargo)
	}
	if !brew.Active || !brew.InState || brew.Version != "15.1.0" || !strings.HasSuffix(brew.DeclaredIn, "brew.yaml:4") ||
		strings.Join(brew.DependsOn, ",") != "ManagedFile/zsh" {
		t.Fatalf("brew = %+v", brew)
	}
	r, _ = e.Why(t.Context(), link, "default")
	if z := r.Matches[0]; strings.Join(z.Dependents, ",") != "HomeBrewPackages/cli" || strings.Join(z.Notifies, ",") != "reload" || z.GitAdded != "" {
		t.Fatalf("zsh = %+v", z)
	}
	r, _ = e.Why(t.Context(), "left-pad", "default")
	if !r.Matches[0].OrphanOnly {
		t.Fatal("state-only item must be reported as orphan")
	}
}

func TestWhyShowsConditionAndMachineFacts(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := filepath.Join(home, "dotfiles")
	res := filepath.Join(root, "resources")
	if err := os.MkdirAll(res, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "apiVersion: github.com/wasilak/nim/v1\nkind: HomeBrewPackages\nmetadata:\n  name: %s\n  when:\n    custom.role: %s\nspec:\n  formulae:\n    - name: ripgrep\n"
	for name, role := range map[string]string{"private-tools": "private", "work-tools": "work"} {
		if err := os.WriteFile(filepath.Join(res, name+".yaml"), []byte(fmt.Sprintf(manifest, name, role)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config.DefaultConfig()
	cfg.DotfilesRoot = root

	why := func(role string) map[string]WhyMatch {
		tc := config.NewTemplateContext()
		tc.Facts = facts.Facts{}
		if role != "" {
			tc.Facts.Set("custom.role", role)
		}
		e := &Engine{Config: cfg, TemplateContext: tc, StateBackend: &memStateBackend{saved: state.NewState()}}
		r, err := e.Why(t.Context(), "ripgrep", "default")
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]WhyMatch{}
		for _, m := range r.Matches {
			out[m.Group] = m
		}
		return out
	}

	got := why("work")
	priv, work := got["private-tools"], got["work-tools"]
	if priv.Active || !work.Active {
		t.Fatalf("active: private=%v work=%v, want false/true", priv.Active, work.Active)
	}
	if priv.When != "custom.role=private" || work.When != "custom.role=work" {
		t.Errorf("when = %q / %q", priv.When, work.When)
	}
	if priv.MachineFacts["custom.role"] != "work" {
		t.Errorf("machine facts = %v, want custom.role=work", priv.MachineFacts)
	}
	if !strings.Contains(priv.Inactive, "custom.role=private") || !strings.Contains(priv.Inactive, "custom.role=work") {
		t.Errorf("inactive reason should say what is needed and what the machine has: %q", priv.Inactive)
	}

	none := why("")["private-tools"]
	if none.MachineFacts["custom.role"] != NotSet {
		t.Errorf("a missing fact is reported as %q, got %v", NotSet, none.MachineFacts)
	}
	if !strings.Contains(none.Inactive, "not set") {
		t.Errorf("inactive reason = %q, want a hint that the fact is not set", none.Inactive)
	}
}
