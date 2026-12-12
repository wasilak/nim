package capture

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wasilak/nim/pkg/resource"
	"github.com/wasilak/nim/pkg/textregion"
	"gopkg.in/yaml.v3"
)

func load(t *testing.T, manifest string, raw string) resource.Resource {
	t.Helper()
	if err := os.WriteFile(manifest, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := resource.UnmarshalYAML([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	r.SetOrigin(resource.Origin{File: manifest, Line: 4})
	return r
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPreparePlainKeepsSourceRegions(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "zshrc")
	dest := filepath.Join(dir, "dest")
	writeFile(t, src, "export EDITOR=nvim\n# nim:ignore-start\n# seed\n# nim:ignore-end\nTOKEN=x # nim:ignore-line\n")
	writeFile(t, dest, "export EDITOR=vim\nalias g=git\n# nim:ignore-start\nLOCAL=1\n# nim:ignore-end\nTOKEN=secret # nim:ignore-line\n")
	r := load(t, filepath.Join(dir, "m.yaml"), "apiVersion: github.com/wasilak/nim/v1\nkind: ManagedFile\nmetadata:\n  name: z\nspec:\n  sourceFile: "+src+"\n  destination: "+dest+"\n")

	res, err := Prepare(Input{ID: "ManagedFile/z[x]", Resource: r, Item: r.ToGroup().Items[0], Markers: textregion.DefaultMarkers()})
	if err != nil {
		t.Fatal(err)
	}
	if res.Mode != ModePlain || len(res.Changes) != 1 || res.Changes[0].Path != src {
		t.Fatalf("result = %+v", res)
	}
	want := "export EDITOR=vim\nalias g=git\n# nim:ignore-start\n# seed\n# nim:ignore-end\nTOKEN=x # nim:ignore-line\n"
	if string(res.Changes[0].New) != want {
		t.Fatalf("new source =\n%s\nwant\n%s", res.Changes[0].New, want)
	}

	// After writing, merging source with dest gives dest: plan is in sync.
	merged, _, _ := textregion.Merge(res.Changes[0].New, []byte(mustRead(t, dest)), textregion.DefaultMarkers())
	if string(merged) != mustRead(t, dest) {
		t.Fatal("captured source would not be in sync")
	}
}

func mustRead(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestPrepareInlineGolden(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "gitconfig")
	manifest := filepath.Join(dir, "git.yaml")
	raw := `apiVersion: github.com/wasilak/nim/v1
kind: ManagedFile
metadata:
  name: git   # keep this comment
spec:
  files:
    - destination: ` + dest + `
      mode: "0644"
      source: |
        [user]
          name = Old

        [core]
          pager = less
    - destination: /tmp/other
      source: |
        untouched
notes: trailing
`
	r := load(t, manifest, raw)
	tests := []struct {
		name, dest string
	}{
		{"edit with blank line", "[user]\n  name = New\n\n[core]\n  pager = delta\n"},
		{"no trailing newline", "[user]\n  name = New"},
		{"extra trailing newlines", "[user]\n  name = New\n\n\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			writeFile(t, dest, tt.dest)
			res, err := Prepare(Input{ID: "id", Resource: r, Item: r.ToGroup().Items[0], Markers: textregion.DefaultMarkers()})
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Changes) != 1 || len(res.Manual) != 0 {
				t.Fatalf("result = %+v", res)
			}
			out := string(res.Changes[0].New)
			// The scalar holds exactly the destination content.
			got, err := findSourceScalar([]byte(out), dest)
			if err != nil {
				t.Fatal(err)
			}
			if got.Value != tt.dest {
				t.Fatalf("scalar = %q, want %q\n%s", got.Value, tt.dest, out)
			}
			// Everything outside the scalar is byte-identical.
			before := strings.SplitN(raw, "      source: |\n", 2)[0]
			if !strings.HasPrefix(out, before) {
				t.Fatalf("prefix changed:\n%s", out)
			}
			after := "    - destination: /tmp/other\n      source: |\n        untouched\nnotes: trailing\n"
			if !strings.HasSuffix(out, after) {
				t.Fatalf("suffix changed:\n%s", out)
			}
			var anyDoc any
			if err := yaml.Unmarshal([]byte(out), &anyDoc); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPrepareInlineTemplatedFallsBack(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "d")
	writeFile(t, dest, "editor=vim\n")
	manifest := filepath.Join(dir, "m.yaml")
	raw := "apiVersion: github.com/wasilak/nim/v1\nkind: ManagedFile\nmetadata:\n  name: m\nspec:\n  destination: " + dest + "\n  source: |\n    editor={{ .Values.editor }}\n"
	if err := os.WriteFile(manifest, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	// The loader would render the scalar; simulate the rendered resource.
	r, err := resource.UnmarshalYAML([]byte(strings.Replace(raw, "{{ .Values.editor }}", "nvim", 1)))
	if err != nil {
		t.Fatal(err)
	}
	r.SetOrigin(resource.Origin{File: manifest})
	res, err := Prepare(Input{ID: "id", Resource: r, Item: r.ToGroup().Items[0], Markers: textregion.DefaultMarkers()})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Changes) != 0 || len(res.Manual) != 1 || !strings.Contains(res.Manual[0], "template expressions") {
		t.Fatalf("result = %+v", res)
	}
}

func TestPrepareRefuses(t *testing.T) {
	dir := t.TempDir()
	m := filepath.Join(dir, "m.yaml")
	missing := load(t, m, "apiVersion: github.com/wasilak/nim/v1\nkind: ManagedFile\nmetadata:\n  name: m\nspec:\n  destination: "+filepath.Join(dir, "nope")+"\n  source: x\n")
	bin := filepath.Join(dir, "bin")
	writeFile(t, bin, "\x00\x01")
	binary := load(t, m, "apiVersion: github.com/wasilak/nim/v1\nkind: ManagedFile\nmetadata:\n  name: m\nspec:\n  destination: "+bin+"\n  source: x\n")
	brew := load(t, m, "apiVersion: github.com/wasilak/nim/v1\nkind: HomeBrewPackages\nmetadata:\n  name: b\nspec:\n  formulae:\n    - name: fd\n")
	for _, r := range []resource.Resource{missing, binary, brew} {
		_, err := Prepare(Input{ID: "id", Resource: r, Item: r.ToGroup().Items[0], Markers: textregion.DefaultMarkers()})
		if !errors.Is(err, ErrNotCapturable) {
			t.Errorf("%s: err = %v", r.GetMetadata().Name, err)
		}
	}
}
