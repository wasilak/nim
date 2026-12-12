package handlers

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/wasilak/nim/pkg/execx"
	"github.com/wasilak/nim/pkg/resource"
)

func parse(t *testing.T, docs ...string) []resource.Resource {
	t.Helper()
	var out []resource.Resource
	for _, d := range docs {
		r, err := resource.UnmarshalYAML([]byte("apiVersion: github.com/wasilak/nim/v1\n" + d))
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Validate(); err != nil {
			t.Fatal(err)
		}
		r.SetOrigin(resource.Origin{File: "/d/" + r.GetMetadata().Name + ".yaml", Line: 3})
		out = append(out, r)
	}
	return out
}

const (
	hReload = "kind: Handler\nmetadata:\n  name: reload\nspec:\n  run: echo reload\n"
	hCache  = "kind: Handler\nmetadata:\n  name: cache\nspec:\n  command: [bat, cache, --build]\n  dependsOn: [reload]\n"
	hOff    = "kind: Handler\nmetadata:\n  name: off\nspec:\n  run: echo off\n  when: \"false\"\n"
	hWork   = "kind: Handler\nmetadata:\n  name: work-only\n  namespace: work\nspec:\n  run: echo work\n"
	fileRes = `kind: ManagedFile
metadata:
  name: skhd
  notify: [reload]
  onChange: echo changed
spec:
  files:
    - destination: /tmp/a
      source: a
    - destination: /tmp/b
      source: b
      notify: [cache]
`
	brewRes = `kind: HomeBrewPackages
metadata:
  name: cli
spec:
  formulae:
    - name: bat
      notify: [cache, off]
`
)

func TestBuildAndTriggers(t *testing.T) {
	res := parse(t, hReload, hCache, hOff, fileRes, brewRes)
	s, err := Build(res, res)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		changes []Change
		want    string
	}{
		{"no changes", nil, ""},
		{"two items of one group run the handler once",
			[]Change{{"ManagedFile", "skhd", "/tmp/a"}, {"ManagedFile", "skhd", "/tmp/b"}},
			"ManagedFile/skhd#onChange(ManagedFile/skhd[/tmp/a],ManagedFile/skhd[/tmp/b]) reload(ManagedFile/skhd[/tmp/a],ManagedFile/skhd[/tmp/b]) cache(ManagedFile/skhd[/tmp/b])"},
		{"item-level only, disabled handler skipped", []Change{{"HomeBrewPackages", "cli", "bat"}}, "cache(HomeBrewPackages/cli[bat])"},
		{"unrelated change", []Change{{"NpmPackages", "x", "y"}}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var parts []string
			for _, tr := range s.Triggers(tt.changes) {
				parts = append(parts, tr.Name+"("+strings.Join(tr.IDs, ",")+")")
			}
			if got := strings.Join(parts, " "); got != tt.want {
				t.Fatalf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

func TestBuildErrorsAndWarnings(t *testing.T) {
	unknown := "kind: NpmPackages\nmetadata:\n  name: n\n  notify: [nope]\nspec:\n  packages:\n    - name: x\n"
	if _, err := Build(parse(t, unknown), parse(t, unknown)); err == nil || !strings.Contains(err.Error(), `unknown handler "nope"`) || !strings.Contains(err.Error(), "/d/n.yaml:3") {
		t.Fatalf("unknown handler: %v", err)
	}

	itemUnknown := "kind: NpmPackages\nmetadata:\n  name: n\nspec:\n  packages:\n    - name: x\n      notify: [nope]\n"
	if _, err := Build(parse(t, itemUnknown), parse(t, itemUnknown)); err == nil {
		t.Fatal("item-level unknown handler must fail")
	}

	cycA := "kind: Handler\nmetadata:\n  name: a\nspec:\n  run: x\n  dependsOn: [b]\n"
	cycB := "kind: Handler\nmetadata:\n  name: b\nspec:\n  run: x\n  dependsOn: [a]\n"
	if _, err := Build(parse(t, cycA, cycB), parse(t, cycA, cycB)); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("cycle: %v", err)
	}

	notifiesWork := "kind: NpmPackages\nmetadata:\n  name: n\n  notify: [work-only]\nspec:\n  packages:\n    - name: x\n"
	all := parse(t, hWork, notifiesWork)
	s, err := Build(all, all[1:]) // work-only filtered out by namespace
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Warnings) != 1 || len(s.Triggers([]Change{{"NpmPackages", "n", "x"}})) != 0 {
		t.Fatalf("filtered handler: warnings=%v", s.Warnings)
	}
}

func TestOrder(t *testing.T) {
	s := &Set{Handlers: map[string]Handler{
		"a": {Name: "a", DependsOn: []string{"c"}},
		"b": {Name: "b"},
		"c": {Name: "c"},
		"d": {Name: "d", DependsOn: []string{"x-not-running"}},
	}}
	if got := strings.Join(s.Order([]string{"a", "b", "c", "d"}), ","); got != "b,c,a,d" {
		t.Fatalf("order = %s", got)
	}
}

func TestRunEnvAndFailures(t *testing.T) {
	var seen []execx.Spec
	orig := execx.RunFn
	t.Cleanup(func() { execx.RunFn = orig })
	execx.RunFn = func(_ context.Context, spec execx.Spec) (execx.Result, error) {
		seen = append(seen, spec)
		if spec.Shell == "fail" {
			return execx.Result{Stderr: "boom\n", ExitCode: 1}, errors.New("exit status 1")
		}
		return execx.Result{}, nil
	}
	s := &Set{Handlers: map[string]Handler{
		"ok":   {Name: "ok", Exec: execx.Spec{Shell: "true", Env: map[string]string{"FOO": "bar"}}},
		"fail": {Name: "fail", Exec: execx.Spec{Shell: "fail"}},
	}}
	results := s.Run(t.Context(), []Trigger{{Name: "fail", IDs: []string{"A/b[c]"}}, {Name: "ok", IDs: []string{"A/b[c]", "A/b[d]"}}}, RunOptions{Namespace: "work", Profile: "private"})
	if len(results) != 2 || results[0].Err == nil || results[1].Err != nil {
		t.Fatalf("results = %+v", results)
	}
	env := seen[1].Env
	if env["NIM_HANDLER"] != "ok" || env["NIM_CHANGED_IDS"] != "A/b[c]\nA/b[d]" || env["NIM_NAMESPACE"] != "work" || env["NIM_PROFILE"] != "private" || env["FOO"] != "bar" {
		t.Fatalf("env = %v", env)
	}
	if got := LastLines("1\n2\n3\n", 2); strings.Join(got, ",") != "2,3" {
		t.Fatalf("LastLines = %v", got)
	}
}

func TestHandlerValidation(t *testing.T) {
	for _, bad := range []string{
		"kind: Handler\nmetadata:\n  name: x\nspec: {}\n",
		"kind: Handler\nmetadata:\n  name: x\nspec:\n  run: a\n  command: [b]\n",
		"kind: Handler\nmetadata:\n  name: x\nspec:\n  run: a\n  timeout: soon\n",
		"kind: Handler\nmetadata:\n  name: x\n  notify: [y]\nspec:\n  run: a\n",
	} {
		r, err := resource.UnmarshalYAML([]byte("apiVersion: github.com/wasilak/nim/v1\n" + bad))
		if err != nil {
			t.Fatal(err)
		}
		if r.Validate() == nil {
			t.Errorf("must be invalid:\n%s", bad)
		}
	}
}
