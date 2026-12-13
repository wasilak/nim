package resource

import (
	"strings"
	"testing"
)

func TestModuleValidate(t *testing.T) {
	tests := []struct {
		name    string
		modName string
		spec    string
		wantErr string // substring; "" = valid
	}{
		{"local path", "git", "source: path:modules/git", ""},
		{"home path", "git", "source: path:~/work/nim-modules/certs", ""},
		{"git with ref", "corp-certs", "source: git::https://git.example.com/it/m.git//certs\n  ref: v1.4.0", ""},
		{"git without ref", "corp-certs", "source: git::https://git.example.com/it/m.git", ""},
		{"values", "git", "source: path:modules/git\n  values:\n    a:\n      b: 1", ""},
		{"ref with path", "git", "source: path:modules/git\n  ref: main", "only valid with a git::"},
		{"bad prefix", "git", "source: modules/git", "must start with"},
		{"empty path", "git", "source: \"path:\"", "no directory"},
		{"empty git url", "git", "source: \"git::\"", "no URL"},
		{"missing source", "git", "ref: v1", "validation failed"},
		{"uppercase name", "Git", "source: path:modules/git", "name must match"},
		{"underscore name", "my_mod", "source: path:modules/git", "name must match"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			y := "apiVersion: github.com/wasilak/nim/v1\nkind: Module\nmetadata:\n  name: " + tt.modName + "\nspec:\n  " + tt.spec + "\n"
			r, err := UnmarshalYAML([]byte(y))
			if err != nil {
				t.Fatal(err)
			}
			err = r.Validate()
			switch {
			case tt.wantErr == "" && err != nil:
				t.Fatalf("Validate() = %v, want nil", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Fatalf("Validate() = %v, want error containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestModuleToGroupHasNoItems(t *testing.T) {
	r, err := New(KindModule)
	if err != nil {
		t.Fatal(err)
	}
	g := r.ToGroup()
	if len(g.Items) != 0 {
		t.Fatalf("ToGroup() items = %v, want none", g.Items)
	}
}
