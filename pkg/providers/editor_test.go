package providers

import (
	"strings"
	"testing"

	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
)

func editorGroup(t *testing.T, removeUnmanaged bool) resource.ResourceGroup[any] {
	t.Helper()
	y := "apiVersion: github.com/wasilak/nim/v1\nkind: EditorExtensions\nmetadata:\n  name: vscode\nspec:\n  editors: [code, cursor]\n  extensions:\n    - id: golang.Go\n    - id: redhat.vscode-yaml\n      version: 1.18.0\n"
	if removeUnmanaged {
		y += "  removeUnmanaged: true\n"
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

func TestEditorProvider(t *testing.T) {
	calls := recordCommands(t, map[string]string{
		"code --list-extensions --show-versions": "golang.go@0.48.0\nms-python.python@2026.1.0\n",
	})
	p := &EditorProvider{lookPath: func(n string) string {
		if n == "code" {
			return "/bin/code"
		}
		return ""
	}}
	state := []provider.ResourceState{{Kind: "EditorExtensions", Group: "vscode", Items: []resource.ItemState{{Name: "code:golang.go"}}}}
	plan := p.Reconcile(t.Context(), []resource.ResourceGroup[any]{editorGroup(t, true)}, state)

	if len(plan.Warnings) != 1 || !strings.Contains(plan.Warnings[0].Message, `"cursor" not found`) {
		t.Fatalf("warnings = %+v", plan.Warnings)
	}
	if len(plan.Additions) != 1 || plan.Additions[0].Items[0].Name != "code:redhat.vscode-yaml" {
		t.Fatalf("additions = %+v", plan.Additions)
	}
	if len(plan.Removals) != 1 || plan.Removals[0].Items[0].Name != "code:ms-python.python" {
		t.Fatalf("removals = %+v", plan.Removals)
	}
	if _, err := p.Apply(t.Context(), plan); err != nil {
		t.Fatal(err)
	}
	got := strings.Join((*calls)[1:], "\n")
	want := "code --install-extension redhat.vscode-yaml@1.18.0 --force\ncode --uninstall-extension ms-python.python"
	if got != want {
		t.Fatalf("calls:\n%s\nwant:\n%s", got, want)
	}

	// Without removeUnmanaged, extra extensions stay.
	if plan := p.Reconcile(t.Context(), []resource.ResourceGroup[any]{editorGroup(t, false)}, state); len(plan.Removals) != 0 {
		t.Fatalf("removals without removeUnmanaged = %+v", plan.Removals)
	}
}
