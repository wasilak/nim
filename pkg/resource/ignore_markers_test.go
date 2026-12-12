package resource

import (
	"testing"

	"github.com/wasilak/nim/pkg/config"
	"github.com/wasilak/nim/pkg/textregion"
)

func TestIgnoreMarkersPrecedence(t *testing.T) {
	y := `apiVersion: github.com/wasilak/nim/v1
kind: ManagedFile
metadata:
  name: zsh
spec:
  ignoreMarkers:
    start: ">>> local"
    end: "<<< local"
  files:
    - destination: /tmp/a
      source: a
    - destination: /tmp/b
      source: b
      ignoreMarkers:
        start: "BEGIN"
        disabled: true
`
	r, err := UnmarshalYAML([]byte(y))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	items := r.ToGroup().Items
	global := textregion.Markers{Start: "gs", End: "ge", Line: "gl"}
	if got := items[0].FileExtra.IgnoreMarkers.Overlay(global); got != (textregion.Markers{Start: ">>> local", End: "<<< local", Line: "gl"}) {
		t.Errorf("resource-level: %+v", got)
	}
	if got := items[1].FileExtra.IgnoreMarkers.Overlay(global); got != (textregion.Markers{Start: "BEGIN", End: "<<< local", Line: "gl", Disabled: true}) {
		t.Errorf("file-level: %+v", got)
	}
}

func TestIgnoreMarkersGeneratorPrecedence(t *testing.T) {
	mf := &ManagedFile{Spec: ManagedFileSpec{
		IgnoreMarkers: &IgnoreMarkersSpec{End: "R-END"},
		Generator: &GeneratorSpec{
			SourceKey: "items", Template: "x", DestinationPattern: "/tmp/{{ .Index }}",
			IgnoreMarkers: &IgnoreMarkersSpec{Start: "G-START", End: "G-END"},
		},
	}}
	mf.Metadata.Name = "gen"
	ctx := config.NewTemplateContext()
	ctx.Values = map[string]any{"items": []any{"a"}}
	if err := expandGenerator(mf, ctx, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	got := mf.ToGroup().Items[0].FileExtra.IgnoreMarkers.Overlay(textregion.DefaultMarkers())
	want := textregion.Markers{Start: "G-START", End: "R-END", Line: textregion.DefaultLine}
	if got != want {
		t.Fatalf("got %+v, want %+v (resource spec must beat generator spec)", got, want)
	}
}

func TestIgnoreMarkersValidation(t *testing.T) {
	y := `apiVersion: github.com/wasilak/nim/v1
kind: ManagedFile
metadata:
  name: bad
spec:
  destination: /tmp/x
  source: x
  ignoreMarkers:
    start: same
    end: same
`
	r, err := UnmarshalYAML([]byte(y))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Validate(); err == nil {
		t.Fatal("start == end must be rejected")
	}
}
