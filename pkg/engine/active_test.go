package engine

import (
	"testing"

	"github.com/wasilak/nim/pkg/config"
	"github.com/wasilak/nim/pkg/facts"
	"github.com/wasilak/nim/pkg/profiles"
	"github.com/wasilak/nim/pkg/resource"
)

func TestIsActiveWithProfilesAndWhen(t *testing.T) {
	mk := func(meta string) resource.Resource {
		r, err := resource.UnmarshalYAML([]byte("apiVersion: github.com/wasilak/nim/v1\nkind: NpmPackages\nmetadata:\n" + meta + "spec:\n  packages:\n    - name: x\n"))
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	tctx := config.NewTemplateContext()
	tctx.Facts = facts.Facts{}
	tctx.Facts.Set("arch", "arm64")
	tctx.SetProfile(profiles.Result{Primary: "private", Active: []string{"private", "base"}, Source: profiles.SourceRule})
	e := &Engine{TemplateContext: tctx}

	ns := e.ActiveNamespace("")
	if ns != "/^(default|private|base)$/" || e.TemplateNamespace("") != "private" {
		t.Fatalf("namespace = %q / %q", ns, e.TemplateNamespace(""))
	}
	if e.ActiveNamespace("work") != "work" || e.TemplateNamespace("work") != "work" {
		t.Fatal("explicit namespace must win over profiles")
	}

	tests := []struct {
		meta string
		want bool
	}{
		{"  name: plain\n", true},
		{"  name: p\n  namespace: private\n", true},
		{"  name: b\n  namespace: base\n", true},
		{"  name: w\n  namespace: work\n", false},
		{"  name: arm\n  when: {arch: arm64}\n", true},
		{"  name: intel\n  when: {arch: amd64}\n", false},
		{"  name: both\n  namespace: work\n  when: {arch: arm64}\n", false},
	}
	for _, tt := range tests {
		r := mk(tt.meta)
		if got := e.isActive(r, ns); got != tt.want {
			t.Errorf("%s: active = %v, want %v", r.GetMetadata().Name, got, tt.want)
		}
	}

	noProfiles := &Engine{TemplateContext: config.NewTemplateContext()}
	if noProfiles.ActiveNamespace("") != "default" {
		t.Fatal("without profiles the namespace stays default")
	}
}
