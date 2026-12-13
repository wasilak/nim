package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestMergeValues(t *testing.T) {
	tests := []struct {
		name           string
		base, override map[string]any
		want           map[string]any
	}{
		{"nil both", nil, nil, map[string]any{}},
		{"nil base", nil, map[string]any{"a": 1}, map[string]any{"a": 1}},
		{"nil override", map[string]any{"a": 1}, nil, map[string]any{"a": 1}},
		{"scalar replaced", map[string]any{"a": 1, "b": 2}, map[string]any{"a": 9}, map[string]any{"a": 9, "b": 2}},
		{"nested maps merge", map[string]any{"git": map[string]any{"name": "a", "email": "e"}}, map[string]any{"git": map[string]any{"name": "b"}},
			map[string]any{"git": map[string]any{"name": "b", "email": "e"}}},
		{"list replaced", map[string]any{"l": []any{1, 2, 3}}, map[string]any{"l": []any{4}}, map[string]any{"l": []any{4}}},
		{"map replaced by scalar", map[string]any{"a": map[string]any{"x": 1}}, map[string]any{"a": "s"}, map[string]any{"a": "s"}},
		{"scalar replaced by map", map[string]any{"a": "s"}, map[string]any{"a": map[string]any{"x": 1}}, map[string]any{"a": map[string]any{"x": 1}}},
		{"any-keyed map merges", map[string]any{"m": map[any]any{"x": 1, "y": 2}}, map[string]any{"m": map[string]any{"y": 3}},
			map[string]any{"m": map[string]any{"x": 1, "y": 3}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := MergeValues(tt.base, tt.override); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("MergeValues() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestMergeValuesDoesNotModifyInputs(t *testing.T) {
	base := map[string]any{"git": map[string]any{"name": "a"}, "l": []any{1}}
	override := map[string]any{"git": map[string]any{"email": "e"}}
	got := MergeValues(base, override)

	got["git"].(map[string]any)["name"] = "changed"
	got["l"].([]any)[0] = 99
	if base["git"].(map[string]any)["name"] != "a" || base["l"].([]any)[0] != 1 {
		t.Errorf("base changed: %#v", base)
	}
	if _, ok := base["git"].(map[string]any)["email"]; ok {
		t.Errorf("base got a key from override: %#v", base)
	}
	if len(override["git"].(map[string]any)) != 1 {
		t.Errorf("override changed: %#v", override)
	}
}

func TestTemplateContextCloneIsolatesValues(t *testing.T) {
	parent := NewTemplateContext()
	parent.Values = map[string]any{"git": map[string]any{"name": "a"}}
	parent.Profile = "work"

	child := parent.Clone()
	child.Values["git"].(map[string]any)["name"] = "child"
	child.Values["new"] = true

	if parent.Values["git"].(map[string]any)["name"] != "a" {
		t.Errorf("parent values changed: %#v", parent.Values)
	}
	if _, ok := parent.Values["new"]; ok {
		t.Errorf("parent values got a key: %#v", parent.Values)
	}
	if child.Profile != "work" {
		t.Errorf("child.Profile = %q, want work", child.Profile)
	}
}

func TestRenderValuesFile(t *testing.T) {
	dir := t.TempDir()

	t.Run("missing file", func(t *testing.T) {
		got, err := NewTemplateEngine(NewTemplateContext()).RenderValuesFile(filepath.Join(dir, "none.yaml"))
		if err != nil || got != nil {
			t.Fatalf("RenderValuesFile() = %v, %v, want nil, nil", got, err)
		}
	})

	t.Run("uses parent values", func(t *testing.T) {
		path := filepath.Join(dir, "values.yaml")
		if err := os.WriteFile(path, []byte("greeting: hello {{ .Values.name }}\nlist: [1, 2]\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		ctx := NewTemplateContext()
		ctx.Values = map[string]any{"name": "world"}
		got, err := NewTemplateEngine(ctx).RenderValuesFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got["greeting"] != "hello world" {
			t.Errorf("greeting = %v, want hello world", got["greeting"])
		}
		if ctx.Values["name"] != "world" || len(ctx.Values) != 1 {
			t.Errorf("context values changed: %#v", ctx.Values)
		}
	})

	t.Run("invalid yaml", func(t *testing.T) {
		path := filepath.Join(dir, "bad.yaml")
		if err := os.WriteFile(path, []byte("a: [unclosed\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := NewTemplateEngine(NewTemplateContext()).RenderValuesFile(path); err == nil {
			t.Fatal("expected error")
		}
	})
}
