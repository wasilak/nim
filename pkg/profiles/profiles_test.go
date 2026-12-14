package profiles

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/wasilak/nim/pkg/facts"
	"gopkg.in/yaml.v3"
)

func cond(t *testing.T, y string) any {
	t.Helper()
	var c any
	if err := yaml.Unmarshal([]byte(y), &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func testFacts() facts.Facts {
	f := facts.Facts{}
	f.Set("hostname", "my-laptop.local")
	f.Set("arch", "arm64")
	f.Set("mdm.enrolled", true)
	f.Set("mdm.server", "https://mdm.corp.example")
	f.Set("custom.cores", 8)
	return f
}

func TestMatch(t *testing.T) {
	tests := []struct {
		name    string
		cond    string
		want    bool
		wantErr bool
	}{
		{"exact string", "arch: arm64", true, false},
		{"exact mismatch", "arch: amd64", false, false},
		{"bool", "mdm.enrolled: true", true, false},
		{"bool false", "mdm.enrolled: false", false, false},
		{"int", "custom.cores: 8", true, false},
		{"regex", `hostname: "/^my-laptop/"`, true, false},
		{"regex no match", `hostname: "/^work-/"`, false, false},
		{"list any-of", "arch: [amd64, arm64]", true, false},
		{"exists true", "mdm.server: {exists: true}", true, false},
		{"exists false", "network.ssid: {exists: false}", true, false},
		{"missing fact never equals", "network.ssid: home", false, false},
		{"value not", "arch: {not: amd64}", true, false},
		{"condition not", "not: {arch: arm64}", false, false},
		{"several keys are all", "arch: arm64\nmdm.enrolled: false", false, false},
		{"all", "all:\n  - mdm.enrolled: true\n  - mdm.server: /corp/", true, false},
		{"any", "any:\n  - hostname: nope\n  - arch: arm64", true, false},
		{"nested", "any:\n  - all:\n      - arch: arm64\n      - not: {mdm.enrolled: true}\n  - hostname: /^my-/", true, false},
		{"bad regex", `hostname: "/(/"`, false, true},
		{"empty all", "all: []", false, true},
		{"bad matcher map", "arch: {equals: x}", false, true},
		{"not a map", "- arch: arm64", false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Match(cond(t, tt.cond), testFacts())
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v", err)
			}
			if got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

const profilesYAML = `
profiles:
  - name: work
    when:
      all:
        - mdm.enrolled: true
        - mdm.server: /corp/
    also: [base]
  - name: private
    when:
      any:
        - hostname: /^my-laptop/
        - mdm.enrolled: false
    also: [base, media]
  - name: base
  - name: media
    also: [base]
default: private
facts:
  custom:
    - name: isPrivate
      command: test -f ~/.private-machine
      type: bool
`

func loadTestFile(t *testing.T, content string) *File {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestResolve(t *testing.T) {
	f := loadTestFile(t, profilesYAML)
	if len(f.Facts.Custom) != 1 {
		t.Fatalf("custom facts = %+v", f.Facts.Custom)
	}
	other := facts.Facts{}
	other.Set("mdm.enrolled", true)
	other.Set("hostname", "x")

	tests := []struct {
		name       string
		file       *File
		facts      facts.Facts
		flag, env  string
		wantActive string
		wantSource Source
		wantErr    bool
	}{
		{"first matching rule wins", f, testFacts(), "", "", "work,base", SourceRule, false},
		{"also closure deduplicated", f, func() facts.Facts { x := testFacts(); x.Set("mdm.server", "other"); return x }(), "", "", "private,base,media", SourceRule, false},
		{"default when nothing matches", f, other, "", "", "private,base,media", SourceDefault, false},
		{"env beats rules", f, testFacts(), "", "private", "private,base,media", SourceEnv, false},
		{"flag beats env", f, testFacts(), "media", "private", "media,base", SourceFlag, false},
		{"unknown flag", f, testFacts(), "nope", "", "", "", true},
		{"no file", nil, testFacts(), "", "", "", SourceNone, false},
		{"no file with env", nil, testFacts(), "", "work", "work", SourceEnv, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := Resolve(tt.file, tt.facts, tt.flag, tt.env)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v", err)
			}
			if tt.wantErr {
				return
			}
			if got := strings.Join(r.Active, ","); got != tt.wantActive || r.Source != tt.wantSource {
				t.Fatalf("got %s (%s), want %s (%s)", got, r.Source, tt.wantActive, tt.wantSource)
			}
		})
	}

	noDefault := loadTestFile(t, "profiles:\n  - name: work\n    when: {arch: s390x}\n")
	if _, err := Resolve(noDefault, testFacts(), "", ""); err == nil || !strings.Contains(err.Error(), "no profile") {
		t.Fatalf("no match without default: %v", err)
	}
	r, _ := Resolve(f, testFacts(), "", "")
	if r.Rule != "all(mdm.enrolled=true, mdm.server=/corp/)" {
		t.Fatalf("rule = %q", r.Rule)
	}
}

func TestLoadValidation(t *testing.T) {
	if f, err := Load(t.TempDir()); f != nil || err != nil {
		t.Fatalf("missing file: %v %v", f, err)
	}
	for _, bad := range []string{
		"profiles:\n  - name: a\n  - name: a\n",
		"profiles:\n  - name: a\n    also: [b]\n",
		"profiles:\n  - name: a\ndefault: b\n",
		"profiles:\n  - name: a\n    when: {hostname: nope, arch: \"/(/\"}\n",
		"profiles:\n  - name: 'a b'\n",
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, FileName), []byte(bad), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(dir); err == nil {
			t.Errorf("must be invalid:\n%s", bad)
		}
	}
}

func TestNamespaceFilter(t *testing.T) {
	if got := (Result{}).NamespaceFilter(); got != "" {
		t.Fatalf("no profile: %q", got)
	}
	if got := (Result{Active: []string{"work", "base"}}).NamespaceFilter(); got != "/^(default|work|base)$/" {
		t.Fatalf("filter = %q", got)
	}
}

func TestPaths(t *testing.T) {
	cond := map[string]any{"all": []any{
		map[string]any{"custom.role": "work"},
		map[string]any{"not": map[string]any{"os.name": "linux"}},
		map[string]any{"any": []any{map[string]any{"custom.role": "private"}, map[string]any{"arch": "arm64"}}},
	}}
	got := Paths(cond)
	want := []string{"arch", "custom.role", "os.name"}
	if !slices.Equal(got, want) {
		t.Errorf("Paths = %v, want %v (sorted, no duplicates)", got, want)
	}
	if got := Paths("not a map"); len(got) != 0 {
		t.Errorf("Paths(non-map) = %v, want none", got)
	}
}
