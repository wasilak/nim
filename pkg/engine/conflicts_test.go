package engine

import (
	"strings"
	"testing"

	"github.com/wasilak/nim/pkg/resource"
)

// mustResource parses a manifest; name may carry a module prefix ("certs::x").
func mustResource(t *testing.T, file, y string) resource.Resource {
	t.Helper()
	r, err := resource.UnmarshalYAML([]byte("apiVersion: github.com/wasilak/nim/v1\n" + y))
	if err != nil {
		t.Fatal(err)
	}
	r.SetOrigin(resource.Origin{File: file})
	return r
}

func brewRes(t *testing.T, file, name, items string) resource.Resource {
	t.Helper()
	return mustResource(t, file, "kind: HomeBrewPackages\nmetadata:\n  name: \""+name+"\"\nspec:\n  formulae:\n"+items)
}

func fileRes(t *testing.T, file, name, dest string) resource.Resource {
	t.Helper()
	return mustResource(t, file, "kind: ManagedFile\nmetadata:\n  name: \""+name+"\"\nspec:\n  source: x\n  destination: "+dest+"\n")
}

func partialRes(t *testing.T, file, name, path string, keys ...string) resource.Resource {
	t.Helper()
	y := "kind: ManagedFilePartial\nmetadata:\n  name: \"" + name + "\"\nspec:\n  path: " + path + "\n  keys:\n"
	for _, k := range keys {
		y += "    - key: " + k + "\n      value: v\n"
	}
	return mustResource(t, file, y)
}

func TestCheckConflicts(t *testing.T) {
	rg := "    - name: ripgrep\n"
	tests := []struct {
		name    string
		res     func(t *testing.T) []resource.Resource
		wantErr []string // substrings; nil = no conflict
	}{
		{
			name: "files: same destination in root",
			res: func(t *testing.T) []resource.Resource {
				return []resource.Resource{fileRes(t, "a.yaml", "a", "/tmp/x"), fileRes(t, "b.yaml", "b", "/tmp/x")}
			},
			wantErr: []string{"managed by two resources", "ManagedFile/a[/tmp/x] (a.yaml)", "ManagedFile/b[/tmp/x] (b.yaml)"},
		},
		{
			name: "files: same destination across modules",
			res: func(t *testing.T) []resource.Resource {
				return []resource.Resource{fileRes(t, "root.yaml", "a", "/tmp/x"), fileRes(t, "mod.yaml", "team.git::a", "/tmp/x")}
			},
			wantErr: []string{"ManagedFile/a[/tmp/x]", "module.team.module.git.ManagedFile/a[/tmp/x] (mod.yaml)"},
		},
		{
			name: "files: different destinations",
			res: func(t *testing.T) []resource.Resource {
				return []resource.Resource{fileRes(t, "a.yaml", "a", "/tmp/x"), fileRes(t, "b.yaml", "b", "/tmp/y")}
			},
		},
		{
			name: "partial: same file, different keys",
			res: func(t *testing.T) []resource.Resource {
				return []resource.Resource{partialRes(t, "a.yaml", "a", "/tmp/gitconfig", "user.name"), partialRes(t, "b.yaml", "certs::b", "/tmp/gitconfig", "http.sslCAInfo")}
			},
		},
		{
			name: "partial: same file and key",
			res: func(t *testing.T) []resource.Resource {
				return []resource.Resource{partialRes(t, "a.yaml", "a", "/tmp/gitconfig", "user.name"), partialRes(t, "b.yaml", "certs::b", "/tmp/gitconfig", "user.name")}
			},
			wantErr: []string{"key user.name of the same file", "ManagedFilePartial/a[user.name]", "module.certs.ManagedFilePartial/b[user.name]"},
		},
		{
			name: "partial: same key in different files",
			res: func(t *testing.T) []resource.Resource {
				return []resource.Resource{partialRes(t, "a.yaml", "a", "/tmp/one", "k"), partialRes(t, "b.yaml", "b", "/tmp/two", "k")}
			},
		},
		{
			name: "package: identical in two groups of the root",
			res: func(t *testing.T) []resource.Resource {
				return []resource.Resource{brewRes(t, "a.yaml", "a", rg), brewRes(t, "b.yaml", "b", rg)}
			},
		},
		{
			name: "package: identical across modules",
			res: func(t *testing.T) []resource.Resource {
				return []resource.Resource{brewRes(t, "a.yaml", "a", rg), brewRes(t, "b.yaml", "team::tools", rg)}
			},
		},
		{
			name: "package: different versions",
			res: func(t *testing.T) []resource.Resource {
				return []resource.Resource{brewRes(t, "a.yaml", "a", rg+"      version: \"14.0\"\n"), brewRes(t, "b.yaml", "team::tools", rg+"      version: \"14.1\"\n")}
			},
			wantErr: []string{"different options", "HomeBrewPackages/a[ripgrep] (a.yaml)", "module.team.HomeBrewPackages/tools[ripgrep] (b.yaml)"},
		},
		{
			name: "package: one pinned, one not",
			res: func(t *testing.T) []resource.Resource {
				return []resource.Resource{brewRes(t, "a.yaml", "a", rg), brewRes(t, "b.yaml", "b", rg+"      version: \"14.0\"\n")}
			},
			wantErr: []string{"different options"},
		},
		{
			name: "package: same name, different kind",
			res: func(t *testing.T) []resource.Resource {
				cask := mustResource(t, "c.yaml", "kind: HomeBrewCasks\nmetadata:\n  name: c\nspec:\n  casks:\n    - name: ripgrep\n")
				return []resource.Resource{brewRes(t, "a.yaml", "a", rg), cask}
			},
		},
		{
			// npx runs: one package name, a different invocation per group.
			name: "package: executable items with different args",
			res: func(t *testing.T) []resource.Resource {
				run := func(group, agent string) resource.Resource {
					return mustResource(t, group+".yaml", "kind: NpmPackages\nmetadata:\n  name: "+group+"\nspec:\n  packages:\n    - name: example-cli\n      executable: true\n      args: [\"--agent\", \""+agent+"\"]\n")
				}
				return []resource.Resource{run("a", "backend"), run("b", "golang")}
			},
		},
		{
			name: "package: twice in one resource is not a cross-resource conflict",
			res: func(t *testing.T) []resource.Resource {
				return []resource.Resource{brewRes(t, "a.yaml", "a", rg+rg)}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := checkConflicts(tt.res(t))
			if tt.wantErr == nil {
				if err != nil {
					t.Fatalf("checkConflicts() = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatal("checkConflicts() = nil, want a conflict")
			}
			for _, s := range tt.wantErr {
				if !strings.Contains(err.Error(), s) {
					t.Errorf("error %q does not contain %q", err, s)
				}
			}
		})
	}
}
