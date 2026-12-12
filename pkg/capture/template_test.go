package capture

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wasilak/nim/pkg/config"
	"github.com/wasilak/nim/pkg/profiles"
	"github.com/wasilak/nim/pkg/resource"
	"github.com/wasilak/nim/pkg/textregion"
)

func templateCase(t *testing.T, tmpl, dest string) (Input, string, string) {
	t.Helper()
	dir := t.TempDir()
	tpath := filepath.Join(dir, "zshrc.tmpl")
	dpath := filepath.Join(dir, "zshrc")
	values := filepath.Join(dir, "values.yaml")
	writeFile(t, tpath, tmpl)
	writeFile(t, dpath, dest)
	writeFile(t, values, "shell:\n  editor: nvim\n")
	ctx := config.NewTemplateContext()
	ctx.Values = map[string]any{"editor": "nvim"}
	ctx.SetProfile(resourceProfile("private"))
	item := resource.ResourceItem{Name: dpath, FileExtra: &resource.FileItemExtra{Source: "(inline)", Destination: dpath, Template: true, TemplateSource: tpath}}
	r := load(t, filepath.Join(dir, "m.yaml"), "apiVersion: github.com/wasilak/nim/v1\nkind: ManagedFile\nmetadata:\n  name: z\nspec:\n  destination: "+dpath+"\n  source: x\n")
	return Input{ID: "id", Resource: r, Item: item, Markers: textregion.DefaultMarkers(), Context: ctx, ValuesFile: values}, tpath, dpath
}

const zshTmpl = `{{- $private := hasProfile "private" -}}
export EDITOR={{ .Values.editor }}
{{ if $private }}alias work=false
{{ end }}# nim:ignore-start
# nim:ignore-end
alias ll='ls -la'
`

func TestPrepareTemplate(t *testing.T) {
	rendered := "export EDITOR=nvim\nalias work=false\n# nim:ignore-start\n# nim:ignore-end\nalias ll='ls -la'\n"
	tests := []struct {
		name       string
		dest       string
		wantPatch  string // expected template after capture ("" = no write)
		wantManual string
	}{
		{"literal edit", strings.Replace(rendered, "ls -la", "ls -lah", 1),
			strings.Replace(zshTmpl, "ls -la", "ls -lah", 1), ""},
		{"literal insert in if branch", strings.Replace(rendered, "alias work=false\n", "alias work=false\nalias home=true\n", 1),
			strings.Replace(zshTmpl, "alias work=false\n", "alias work=false\nalias home=true\n", 1), ""},
		{"local region edit is ignored", strings.Replace(rendered, "# nim:ignore-start\n", "# nim:ignore-start\nLOCAL=1\n", 1), "", ""},
		{"value from values.yaml", strings.Replace(rendered, "nvim", "vim", 1), "", "zshrc.tmpl:2: {{ .Values.editor }} (value comes from values.yaml key editor at "},
		{"mixed: literal patched, value reported", strings.Replace(strings.Replace(rendered, "nvim", "vim", 1), "ls -la", "ls -l", 1),
			strings.Replace(zshTmpl, "ls -la", "ls -l", 1), "{{ .Values.editor }}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in, tpath, _ := templateCase(t, zshTmpl, tt.dest)
			res, err := Prepare(in)
			if err != nil {
				t.Fatal(err)
			}
			if tt.wantPatch == "" {
				if len(res.Changes) != 0 {
					t.Fatalf("unexpected change:\n%s", res.Changes[0].New)
				}
			} else {
				if len(res.Changes) != 1 || res.Changes[0].Path != tpath {
					t.Fatalf("result = %+v", res)
				}
				if got := string(res.Changes[0].New); got != tt.wantPatch {
					t.Fatalf("patched =\n%s\nwant\n%s", got, tt.wantPatch)
				}
			}
			joined := strings.Join(res.Manual, "\n")
			if tt.wantManual == "" && joined != "" || !strings.Contains(joined, tt.wantManual) {
				t.Fatalf("manual = %q, want containing %q", joined, tt.wantManual)
			}
		})
	}
}

func TestPrepareGenerator(t *testing.T) {
	dir := t.TempDir()
	manifest := filepath.Join(dir, "skills.yaml")
	raw := `apiVersion: github.com/wasilak/nim/v1
kind: ManagedFile
metadata:
  name: skills
spec:
  generator:
    sourceKey: skills
    template: |
      # skill {{ .Item }}
      enabled: true
    destinationPattern: "` + dir + `/skill-{{ .Index }}"
`
	writeFile(t, manifest, raw)
	dest := filepath.Join(dir, "skill-1")
	writeFile(t, dest, "# skill b\nenabled: false\n")
	ctx := config.NewTemplateContext()
	ctx.Values = map[string]any{"skills": []any{"a", "b"}}
	r, err := resource.UnmarshalYAML([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	r.SetOrigin(resource.Origin{File: manifest})
	item := resource.ResourceItem{Name: dest, FileExtra: &resource.FileItemExtra{Source: "(inline)", Destination: dest, GeneratorKey: "skills", GeneratorIndex: 1}}
	res, err := Prepare(Input{ID: "id", Resource: r, Item: item, Markers: textregion.DefaultMarkers(), Context: ctx})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Changes) != 1 || !strings.Contains(string(res.Changes[0].New), "      # skill {{ .Item }}\n      enabled: false\n    destinationPattern") {
		t.Fatalf("result = %+v\n%s", res, firstNew(res))
	}

	// sourceFilePattern files are copied raw: plain capture to that file.
	from := filepath.Join(dir, "skills", "b.md")
	if err := os.MkdirAll(filepath.Dir(from), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, from, "old\n")
	item.FileExtra.GeneratedFrom = from
	res, err = Prepare(Input{ID: "id", Resource: r, Item: item, Markers: textregion.DefaultMarkers(), Context: ctx})
	if err != nil || len(res.Changes) != 1 || res.Changes[0].Path != from {
		t.Fatalf("pattern capture = %+v %v", res, err)
	}
}

func firstNew(r *Result) string {
	if r == nil || len(r.Changes) == 0 {
		return ""
	}
	return string(r.Changes[0].New)
}

func resourceProfile(name string) profiles.Result {
	return profiles.Result{Primary: name, Active: []string{name}}
}

func TestPrepareTemplateAdjacentLines(t *testing.T) {
	tmpl := "export EDITOR={{ .Values.editor }}\nalias ll=\"ls -la\"\n"
	in, _, _ := templateCase(t, tmpl, "export EDITOR=vim\nalias ll=\"ls -lah\"\n")
	res, err := Prepare(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Changes) != 1 || string(res.Changes[0].New) != "export EDITOR={{ .Values.editor }}\nalias ll=\"ls -lah\"\n" || len(res.Manual) != 1 {
		t.Fatalf("result = %+v\n%s", res, firstNew(res))
	}
}
