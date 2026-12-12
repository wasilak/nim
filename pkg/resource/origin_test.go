package resource

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/wasilak/nim/pkg/config"
)

func TestFindNameLine(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want int
	}{
		{"block", "apiVersion: x\nkind: K\nmetadata:\n  name: zsh\nspec: {}\n", 4},
		{"quoted", "metadata:\n  labels: {a: b}\n  name: \"zsh\"\n", 3},
		{"comment", "# head\nmetadata:\n  name: zsh # main\n", 3},
		{"spec name ignored", "kind: K\nspec:\n  name: zsh\nmetadata:\n  name: zsh\n", 5},
		{"flow mapping", "metadata: {name: zsh, namespace: work}\n", 1},
		{"templated", "metadata:\n  name: {{ .Values.n }}\n", 0},
		{"other name", "metadata:\n  name: bash\n", 0},
		{"after metadata ends", "metadata:\n  labels: {}\nspec:\n  name: zsh\n", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := findNameLine([]byte(tt.raw), "zsh"); got != tt.want {
				t.Fatalf("findNameLine = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestLoaderSetsOrigin(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "resources", "shell")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, content string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("zshrc.tmpl", "editor={{ .Values.editor }}\n")
	manifest := write("zsh.yaml", `apiVersion: github.com/wasilak/nim/v1
kind: ManagedFile
metadata:
  name: zsh
spec:
  files:
    - sourceFile: zshrc.tmpl
      template: true
      destination: /tmp/nim-test-zshrc
`)
	genManifest := write("skills.yaml", `apiVersion: github.com/wasilak/nim/v1
kind: ManagedFile
metadata:
  name: skills
spec:
  generator:
    sourceKey: skills
    template: "skill {{ .Item }}"
    destinationPattern: "/tmp/nim-skill-{{ .Index }}"
`)

	ctx := config.NewTemplateContext()
	ctx.Values = map[string]any{"editor": "nvim", "skills": []any{"a", "b"}}
	resources, err := NewLoader(root, ctx).LoadResources()
	if err != nil {
		t.Fatal(err)
	}

	byName := map[string]Resource{}
	for _, r := range resources {
		byName[r.GetMetadata().Name] = r
	}

	zsh := byName["zsh"]
	if got := zsh.GetOrigin(); got.File != manifest || got.Line != 4 {
		t.Fatalf("zsh origin = %+v, want %s:4", got, manifest)
	}
	item := zsh.ToGroup().Items[0]
	if want := filepath.Join(dir, "zshrc.tmpl"); item.FileExtra.TemplateSource != want {
		t.Fatalf("TemplateSource = %q, want %q", item.FileExtra.TemplateSource, want)
	}
	if item.FileExtra.Inline != "editor=nvim\n" {
		t.Fatalf("rendered inline = %q", item.FileExtra.Inline)
	}

	skills := byName["skills"]
	if got := skills.GetOrigin(); got.File != genManifest || got.Line != 4 {
		t.Fatalf("skills origin = %+v", got)
	}
	items := skills.ToGroup().Items
	if len(items) != 2 {
		t.Fatalf("got %d generated items, want 2", len(items))
	}
	for i, it := range items {
		if it.FileExtra.GeneratorKey != "skills" || it.FileExtra.GeneratorIndex != i {
			t.Fatalf("item %d generator origin = %q[%d]", i, it.FileExtra.GeneratorKey, it.FileExtra.GeneratorIndex)
		}
	}
}

func TestOriginString(t *testing.T) {
	tests := []struct {
		o    Origin
		want string
	}{
		{Origin{}, ""},
		{Origin{File: "a.yaml"}, "a.yaml"},
		{Origin{File: "a.yaml", Line: 3}, "a.yaml:3"},
	}
	for _, tt := range tests {
		if got := tt.o.String(); got != tt.want {
			t.Errorf("%+v.String() = %q, want %q", tt.o, got, tt.want)
		}
	}
}
