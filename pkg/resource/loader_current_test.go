package resource

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/wasilak/nim/pkg/config"
)

// TestCurrentDuplicateNameSameKind records today's behaviour: two manifest
// files with the same kind and metadata.name both load, without an error.
// The duplicate is caught later, when the plan builds the dependency graph
// (see engine TestCurrentDuplicateNameFailsPlan).
func TestCurrentDuplicateNameSameKind(t *testing.T) {
	root := t.TempDir()
	res := filepath.Join(root, "resources")
	if err := os.MkdirAll(res, 0o755); err != nil {
		t.Fatal(err)
	}
	for file, item := range map[string]string{"a.yaml": "ripgrep", "b.yaml": "fd"} {
		y := "apiVersion: github.com/wasilak/nim/v1\nkind: HomeBrewPackages\nmetadata:\n  name: tools\nspec:\n  formulae:\n    - name: " + item + "\n"
		if err := os.WriteFile(filepath.Join(res, file), []byte(y), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	got, err := NewLoader(root, config.NewTemplateContext()).LoadResources()
	if err != nil {
		t.Fatalf("LoadResources() error = %v, want nil", err)
	}
	if len(got) != 2 {
		t.Fatalf("LoadResources() returned %d resources, want 2", len(got))
	}
	for _, r := range got {
		if r.GetKind() != KindHomeBrewPackages || r.GetMetadata().Name != "tools" {
			t.Errorf("resource = %s/%s, want HomeBrewPackages/tools", r.GetKind(), r.GetMetadata().Name)
		}
	}
}
