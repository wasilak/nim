package resource

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/wasilak/nim/pkg/config"
)

// writeTree writes files (path relative to root -> content) under root.
func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

const hdr = "apiVersion: github.com/wasilak/nim/v1\n"

func moduleManifest(name, source, extraMeta, extraSpec string) string {
	return hdr + "kind: Module\nmetadata:\n  name: " + name + "\n" + extraMeta + "spec:\n  source: " + source + "\n" + extraSpec
}

func brewManifestT(name, item string, extraMeta string) string {
	return hdr + "kind: HomeBrewPackages\nmetadata:\n  name: " + name + "\n" + extraMeta + "spec:\n  formulae:\n    - name: " + item + "\n"
}

func loadAll(t *testing.T, root string, values map[string]any) ([]Resource, error) {
	t.Helper()
	ctx := config.NewTemplateContext()
	ctx.Values = values
	return NewLoader(root, ctx).LoadResources()
}

func names(rs []Resource) []string {
	var out []string
	for _, r := range rs {
		out = append(out, r.GetKind()+"/"+r.GetMetadata().Name)
	}
	slices.Sort(out)
	return out
}

func find(t *testing.T, rs []Resource, kind, name string) Resource {
	t.Helper()
	for _, r := range rs {
		if r.GetKind() == kind && r.GetMetadata().Name == name {
			return r
		}
	}
	t.Fatalf("%s/%s not found in %v", kind, name, names(rs))
	return nil
}

func TestLoaderModulePrefixesNames(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"resources/tools.yaml":               brewManifestT("tools", "fd", ""),
		"resources/certs.yaml":               moduleManifest("certs", "path:modules/certs", "", ""),
		"modules/certs/resources/tools.yaml": brewManifestT("tools", "openssl", ""),
	})
	got, err := loadAll(t, root, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"HomeBrewPackages/certs::tools", "HomeBrewPackages/tools", "Module/certs"}
	if n := names(got); !slices.Equal(n, want) {
		t.Fatalf("resources = %v, want %v", n, want)
	}
	g := find(t, got, KindHomeBrewPackages, "certs::tools").ToGroup()
	if g.Name != "certs::tools" || g.Items[0].Name != "openssl" {
		t.Errorf("group = %s %v", g.Name, g.Items)
	}
}

func TestLoaderModuleValues(t *testing.T) {
	tests := []struct {
		name       string
		modValues  string // module values.yaml
		specValues string // spec.values
		want       string
	}{
		{"inherited from parent", "", "", "parent"},
		{"module values.yaml overrides parent", "pkg: from-module\n", "", "from-module"},
		{"spec.values overrides module values.yaml", "pkg: from-module\n", "  values:\n    pkg: from-spec\n", "from-spec"},
		{"module values.yaml sees parent values", "pkg: \"{{ .Values.pkg }}-x\"\n", "", "parent-x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			files := map[string]string{
				"resources/m.yaml":     moduleManifest("m", "path:mod", "", tt.specValues),
				"mod/resources/p.yaml": brewManifestT("p", "{{ .Values.pkg }}", ""),
			}
			if tt.modValues != "" {
				files["mod/values.yaml"] = tt.modValues
			}
			writeTree(t, root, files)
			got, err := loadAll(t, root, map[string]any{"pkg": "parent"})
			if err != nil {
				t.Fatal(err)
			}
			g := find(t, got, KindHomeBrewPackages, "m::p").ToGroup()
			if g.Items[0].Name != tt.want {
				t.Errorf("item = %q, want %q", g.Items[0].Name, tt.want)
			}
		})
	}
}

func TestLoaderModuleDoesNotChangeParentValues(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"resources/m.yaml": moduleManifest("m", "path:mod", "", ""),
		"resources/z.yaml": brewManifestT("z", "{{ .Values.pkg }}", ""),
		"mod/values.yaml":  "pkg: child\n",
	})
	got, err := loadAll(t, root, map[string]any{"pkg": "parent"})
	if err != nil {
		t.Fatal(err)
	}
	if n := find(t, got, KindHomeBrewPackages, "z").ToGroup().Items[0].Name; n != "parent" {
		t.Errorf("root item = %q, want parent", n)
	}
}

func TestLoaderModuleInheritsNamespaceAndWhen(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"resources/m.yaml":     moduleManifest("m", "path:mod", "  namespace: work\n  when:\n    os.name: darwin\n", ""),
		"mod/resources/a.yaml": brewManifestT("a", "fd", ""),
		"mod/resources/b.yaml": brewManifestT("b", "rg", "  namespace: other\n  when:\n    os.arch: arm64\n"),
	})
	got, err := loadAll(t, root, nil)
	if err != nil {
		t.Fatal(err)
	}
	a := find(t, got, KindHomeBrewPackages, "m::a").GetMetadata()
	if a.Namespace != "work" {
		t.Errorf("a namespace = %q, want work", a.Namespace)
	}
	if a.When == nil {
		t.Errorf("a: When = %v, want inherited", a.When)
	}
	b := find(t, got, KindHomeBrewPackages, "m::b").GetMetadata()
	if b.Namespace != "other" {
		t.Errorf("b namespace = %q, want other (own value wins)", b.Namespace)
	}
	all, ok := b.When.(map[string]any)["all"].([]any)
	if !ok || len(all) != 2 {
		t.Errorf("b When = %v, want all of module and own condition", b.When)
	}
}

func TestLoaderModuleScopesReferences(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"resources/m.yaml":     moduleManifest("m", "path:mod", "", ""),
		"mod/resources/h.yaml": hdr + "kind: Handler\nmetadata:\n  name: reload\nspec:\n  run: echo hi\n  dependsOn: [other]\n",
		"mod/resources/p.yaml": hdr + "kind: HomeBrewPackages\nmetadata:\n  name: p\n  dependsOn:\n    - HomeBrewTaps/t\n    - work/HomeBrewTaps/t2[x]\n    - HomeBrewTaps/m2::t3\n  notify: [reload]\nspec:\n  formulae:\n    - name: fd\n      notify: [reload]\n",
		"mod/resources/f.yaml": hdr + "kind: ManagedFile\nmetadata:\n  name: f\nspec:\n  files:\n    - source: x\n      destination: /tmp/x\n      notify: [reload]\n",
	})
	got, err := loadAll(t, root, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := find(t, got, KindHomeBrewPackages, "m::p").(*HomeBrewPackages)
	// dependsOn is rewritten to the module form; it must resolve to the
	// module-scoped group, and an entry that names a module stays as it is.
	wantGroups := []string{"m::t", "m::t2", "m2::t3"}
	for i, dep := range p.Metadata.DependsOn {
		rid, err := ParseResourceID(dep)
		if err != nil || rid.Group != wantGroups[i] || rid.Kind != "HomeBrewTaps" {
			t.Errorf("dependsOn[%d] = %q -> %+v (err %v), want group %q", i, dep, rid, err, wantGroups[i])
		}
	}
	if p.Metadata.DependsOn[2] != "HomeBrewTaps/m2::t3" {
		t.Errorf("module-qualified dependsOn changed: %q", p.Metadata.DependsOn[2])
	}
	if !slices.Equal(p.Metadata.Notify, []string{"m::reload"}) {
		t.Errorf("metadata.notify = %v", p.Metadata.Notify)
	}
	if n := p.ToGroup().Items[0].Notify; !slices.Equal(n, []string{"m::reload"}) {
		t.Errorf("item notify = %v", n)
	}
	f := find(t, got, KindManagedFile, "m::f").(*ManagedFile)
	if n := f.Spec.Files[0].Notify; !slices.Equal(n, []string{"m::reload"}) {
		t.Errorf("file notify = %v", n)
	}
	h := find(t, got, KindHandler, "m::reload").(*Handler)
	if !slices.Equal(h.Spec.DependsOn, []string{"m::other"}) {
		t.Errorf("handler dependsOn = %v", h.Spec.DependsOn)
	}
}

func TestLoaderNestedModules(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"resources/team.yaml":           moduleManifest("team", "path:team", "  namespace: work\n", ""),
		"team/resources/git.yaml":       moduleManifest("git", "path:sub/git", "", ""),
		"team/sub/git/resources/x.yaml": brewManifestT("x", "git-lfs", ""),
	})
	got, err := loadAll(t, root, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"HomeBrewPackages/team.git::x", "Module/team", "Module/team::git"}
	if n := names(got); !slices.Equal(n, want) {
		t.Fatalf("resources = %v, want %v", n, want)
	}
	// The relative source of the nested module starts at the team directory,
	// and the namespace flows down through both levels.
	if ns := find(t, got, KindHomeBrewPackages, "team.git::x").GetMetadata().Namespace; ns != "work" {
		t.Errorf("namespace = %q, want work", ns)
	}
}

func TestLoaderModuleErrors(t *testing.T) {
	tests := []struct {
		name    string
		files   map[string]string
		wantErr string
	}{
		{
			"missing path",
			map[string]string{"resources/m.yaml": moduleManifest("m", "path:nope", "", "")},
			"source directory",
		},
		{
			"git source",
			map[string]string{"resources/m.yaml": moduleManifest("m", "git::https://example.com/r.git", "", "  ref: v1\n")},
			"git module sources are not available here",
		},
		{
			"cycle",
			map[string]string{
				"resources/a.yaml":   moduleManifest("a", "path:a", "", ""),
				"a/resources/b.yaml": moduleManifest("b", "path:../b", "", ""),
				"b/resources/a.yaml": moduleManifest("a2", "path:../a", "", ""),
			},
			"module cycle",
		},
		{
			"depth",
			map[string]string{
				"resources/m1.yaml":                  moduleManifest("m1", "path:d1", "", ""),
				"d1/resources/m2.yaml":               moduleManifest("m2", "path:d2", "", ""),
				"d1/d2/resources/m3.yaml":            moduleManifest("m3", "path:d3", "", ""),
				"d1/d2/d3/resources/m4.yaml":         moduleManifest("m4", "path:d4", "", ""),
				"d1/d2/d3/d4/resources/m5.yaml":      moduleManifest("m5", "path:d5", "", ""),
				"d1/d2/d3/d4/d5/resources/m6.yaml":   moduleManifest("m6", "path:d6", "", ""),
				"d1/d2/d3/d4/d5/d6/resources/x.yaml": brewManifestT("x", "fd", ""),
			},
			"deeper than 5",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			writeTree(t, root, tt.files)
			_, err := loadAll(t, root, nil)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestLoaderModuleSourceFileResolvesInModuleDir(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"resources/m.yaml":     moduleManifest("m", "path:mod", "", ""),
		"mod/resources/f.yaml": hdr + "kind: ManagedFile\nmetadata:\n  name: f\nspec:\n  sourceFile: ../files/a.txt\n  destination: /tmp/a\n",
		"mod/files/a.txt":      "hello",
	})
	got, err := loadAll(t, root, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := find(t, got, KindManagedFile, "m::f").(*ManagedFile)
	if want := filepath.Join(root, "mod", "resources", "..", "files", "a.txt"); f.Spec.SourceFile != want {
		t.Errorf("sourceFile = %q, want %q", f.Spec.SourceFile, want)
	}
}

func TestLoaderModuleWithFilesKeysPrefixedNames(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"resources/m.yaml":     moduleManifest("m", "path:mod", "", ""),
		"mod/resources/p.yaml": brewManifestT("p", "fd", ""),
	})
	_, fileFor, errs := NewLoader(root, config.NewTemplateContext()).LoadResourcesWithFiles()
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	if got, want := fileFor["m::p"], filepath.Join(root, "mod", "resources", "p.yaml"); got != want {
		t.Errorf("fileFor[m::p] = %q, want %q", got, want)
	}
}

func TestLoaderWithFilesCollectsModuleErrors(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"resources/m.yaml": moduleManifest("m", "path:nope", "", ""),
		"resources/p.yaml": brewManifestT("p", "fd", ""),
	})
	rs, _, errs := NewLoader(root, config.NewTemplateContext()).LoadResourcesWithFiles()
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), `module "m"`) {
		t.Fatalf("errs = %v", errs)
	}
	if len(rs) != 2 {
		t.Errorf("resources = %v, want the root resources to load anyway", names(rs))
	}
}

type failingResolver struct{ called bool }

func (f *failingResolver) ResolveGit(modulePath, source, ref string) (string, error) {
	f.called = true
	return "", fmt.Errorf("must not be called")
}

func TestLoaderModuleReplace(t *testing.T) {
	root := t.TempDir()
	dev := t.TempDir() // a checkout the user works in
	writeTree(t, root, map[string]string{
		"resources/certs.yaml":      moduleManifest("certs", "git::https://example.com/m.git//certs", "", "  ref: v1\n"),
		"resources/team.yaml":       moduleManifest("team", "path:team", "", ""),
		"team/resources/g.yaml":     moduleManifest("git", "path:sub", "", ""),
		"team/sub/resources/x.yaml": brewManifestT("x", "from-source", ""),
	})
	writeTree(t, dev, map[string]string{"resources/tools.yaml": brewManifestT("tools", "from-dev", "")})
	devNested := t.TempDir()
	writeTree(t, devNested, map[string]string{"resources/x.yaml": brewManifestT("x", "from-nested-dev", "")})

	res := &failingResolver{}
	l := NewLoader(root, config.NewTemplateContext())
	l.SetModuleResolver(res)
	l.SetModuleReplace(map[string]string{"certs": dev, "team.git": devNested})
	got, err := l.LoadResources()
	if err != nil {
		t.Fatal(err)
	}
	if res.called {
		t.Error("the resolver ran for a replaced module")
	}
	if n := find(t, got, KindHomeBrewPackages, "certs::tools").ToGroup().Items[0].Name; n != "from-dev" {
		t.Errorf("certs item = %q, want from-dev", n)
	}
	if n := find(t, got, KindHomeBrewPackages, "team.git::x").ToGroup().Items[0].Name; n != "from-nested-dev" {
		t.Errorf("nested item = %q, want from-nested-dev (replaced by module path)", n)
	}
	if by := find(t, got, KindModule, "certs").(*Module).ReplacedBy; by != dev {
		t.Errorf("ReplacedBy = %q, want %q", by, dev)
	}
	if by := find(t, got, KindModule, "team").(*Module).ReplacedBy; by != "" {
		t.Errorf("team is not replaced, ReplacedBy = %q", by)
	}
}

func TestLoaderModuleReplaceNeedsAbsolutePath(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{"resources/m.yaml": moduleManifest("m", "path:mod", "", "")})
	l := NewLoader(root, config.NewTemplateContext())
	l.SetModuleReplace(map[string]string{"m": "relative/dir"})
	if _, err := l.LoadResources(); err == nil || !strings.Contains(err.Error(), "absolute") {
		t.Fatalf("error = %v, want an absolute-path error", err)
	}
}
