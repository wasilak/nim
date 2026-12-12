package providers

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/wasilak/nim/pkg/resource"
	"github.com/wasilak/nim/pkg/textregion"
)

func TestFileChecksum(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	m := textregion.DefaultMarkers()
	a := write("a", "x\n# nim:ignore-start\none\n# nim:ignore-end\n")
	b := write("b", "x\n# nim:ignore-start\ntwo\n# nim:ignore-end\n")
	c := write("c", "y\n# nim:ignore-start\none\n# nim:ignore-end\n")
	sum := func(p string, m textregion.Markers) string {
		s, err := FileChecksum(p, m)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	if sum(a, m) != sum(b, m) {
		t.Fatal("edit inside region changed the checksum")
	}
	if sum(a, m) == sum(c, m) {
		t.Fatal("edit outside region did not change the checksum")
	}
	if sum(a, textregion.Markers{Disabled: true}) == sum(b, textregion.Markers{Disabled: true}) {
		t.Fatal("disabled markers must hash raw content")
	}
	plain := write("plain", "hello\n")
	if got := sum(plain, m); got != "5891b5b522d5df086d0ff0b110fbd9d21bb4fc7163af34d08286a2e846f6be03" {
		t.Fatalf("plain file checksum = %s, want raw sha256", got)
	}
	if _, err := FileChecksum(filepath.Join(dir, "missing"), m); err == nil {
		t.Fatal("missing file must fail")
	}
}

func TestResolveMarkers(t *testing.T) {
	disabled := true
	global := textregion.Markers{Start: "gs", End: "ge", Line: "gl"}
	tests := []struct {
		name string
		fe   *resource.FileItemExtra
		want textregion.Markers
	}{
		{"nil extra", nil, global},
		{"no override", &resource.FileItemExtra{}, global},
		{"partial override", &resource.FileItemExtra{IgnoreMarkers: &resource.IgnoreMarkersSpec{Start: "s"}}, textregion.Markers{Start: "s", End: "ge", Line: "gl"}},
		{"disable", &resource.FileItemExtra{IgnoreMarkers: &resource.IgnoreMarkersSpec{Disabled: &disabled}}, textregion.Markers{Start: "gs", End: "ge", Line: "gl", Disabled: true}},
	}
	for _, tt := range tests {
		if got := ResolveMarkers(tt.fe, global); got != tt.want {
			t.Errorf("%s: got %+v, want %+v", tt.name, got, tt.want)
		}
	}
}
