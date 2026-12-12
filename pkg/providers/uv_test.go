package providers

import (
	"context"
	"strings"
	"testing"

	"github.com/wasilak/nim/pkg/cmdutil"
	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
)

func recordCommands(t *testing.T, outputs map[string]string) *[]string {
	t.Helper()
	var calls []string
	orig := cmdutil.RunSimpleFn
	t.Cleanup(func() { cmdutil.RunSimpleFn = orig })
	cmdutil.RunSimpleFn = func(_ context.Context, name string, args ...string) (string, string, error) {
		cmd := strings.Join(append([]string{name}, args...), " ")
		calls = append(calls, cmd)
		return outputs[cmd], "", nil
	}
	return &calls
}

func uvGroup(t *testing.T, backend string) resource.ResourceGroup[any] {
	t.Helper()
	y := "apiVersion: github.com/wasilak/nim/v1\nkind: UvTools\nmetadata:\n  name: py\nspec:\n"
	if backend != "" {
		y += "  backend: " + backend + "\n"
	}
	y += "  tools:\n    - name: ruff\n    - name: llm\n      version: \"0.19\"\n      with: [llm-anthropic]\n      python: \"3.13\"\n"
	r, err := resource.UnmarshalYAML([]byte(y))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	return r.ToGroup()
}

func TestUvProvider(t *testing.T) {
	calls := recordCommands(t, map[string]string{"uv tool list": "ruff v0.6.9\n- ruff\n"})
	p := &UvProvider{lookPath: func(n string) string { return "/bin/" + n }}
	state := []provider.ResourceState{{Kind: "UvTools", Group: "py", Items: []resource.ItemState{{Name: "ruff"}, {Name: "old"}}}}
	plan := p.Reconcile(t.Context(), []resource.ResourceGroup[any]{uvGroup(t, "")}, state)
	if len(plan.Additions) != 1 || plan.Additions[0].Items[0].Name != "llm" || len(plan.Removals) != 1 {
		t.Fatalf("plan = %+v", plan)
	}
	plan.Modifications = []provider.GroupModification{{Kind: "UvTools", Group: "py", Changes: []provider.ItemChange{{ItemName: "ruff", NewState: resource.ItemState{Version: "0.7.0"}}}}}
	if _, err := p.Apply(t.Context(), plan); err != nil {
		t.Fatal(err)
	}
	got := strings.Join((*calls)[1:], "\n")
	want := "uv tool install llm==0.19 --with llm-anthropic --python 3.13\nuv tool install ruff==0.7.0 --force\nuv tool uninstall old"
	if got != want {
		t.Fatalf("calls:\n%s\nwant:\n%s", got, want)
	}
}

func TestUvProviderPipxFallback(t *testing.T) {
	calls := recordCommands(t, map[string]string{
		"pipx list --json": `{"venvs":{"ruff":{"metadata":{"main_package":{"package":"ruff","package_version":"0.6.9"}}}}}`,
	})
	p := &UvProvider{lookPath: func(n string) string {
		if n == "pipx" {
			return "/bin/pipx"
		}
		return ""
	}}
	if ok, msg := p.Available(); !ok || !strings.Contains(msg, "pipx") {
		t.Fatalf("Available = %v %s", ok, msg)
	}
	plan := p.Reconcile(t.Context(), []resource.ResourceGroup[any]{uvGroup(t, "auto")}, nil)
	if _, err := p.Apply(t.Context(), plan); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(*calls, "\n")
	if !strings.Contains(joined, "pipx install llm==0.19 --python 3.13\npipx inject llm llm-anthropic") {
		t.Fatalf("calls:\n%s", joined)
	}
	inst, _ := p.InstalledForKind(t.Context(), resource.KindUvTools)
	if inst["ruff"] != "0.6.9" {
		t.Fatalf("installed = %v", inst)
	}
}
