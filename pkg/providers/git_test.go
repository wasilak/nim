package providers

import (
	"testing"

	"github.com/wasilak/nim/pkg/resource"
)

func TestSameRemote(t *testing.T) {
	if !sameRemote("git@github.com:a/b.git", "git@github.com:a/b") || !sameRemote("https://x/a/b/", "https://x/a/b.git") || sameRemote("a/b", "a/c") {
		t.Fatal("sameRemote")
	}
}

func TestGitRepositoriesToGroup(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	r, err := resource.UnmarshalYAML([]byte(`apiVersion: github.com/wasilak/nim/v1
kind: GitRepositories
metadata:
  name: code
spec:
  root: ~/git
  repos:
    - url: git@github.com:wasilak/nim.git
    - url: https://example.com/x/tools.git
      path: /opt/tools
      branch: main
      update: ff-only
      lock: true
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	items := r.ToGroup().Items
	if items[0].Name != "/home/me/git/nim" || items[0].Metadata[resource.MetaNoLock] != "true" || items[0].Metadata[resource.MetaGitUpdate] != "never" {
		t.Fatalf("item 0 = %+v", items[0])
	}
	if items[1].Name != "/opt/tools" || items[1].Metadata[resource.MetaNoLock] != "" || items[1].Metadata[resource.MetaGitUpdate] != "ff-only" {
		t.Fatalf("item 1 = %+v", items[1])
	}

	bad, _ := resource.UnmarshalYAML([]byte("apiVersion: github.com/wasilak/nim/v1\nkind: GitRepositories\nmetadata:\n  name: x\nspec:\n  repos:\n    - url: a/b.git\n"))
	if bad.Validate() == nil {
		t.Fatal("relative path without root must be rejected")
	}
	badUpdate, _ := resource.UnmarshalYAML([]byte("apiVersion: github.com/wasilak/nim/v1\nkind: GitRepositories\nmetadata:\n  name: x\nspec:\n  root: /r\n  repos:\n    - url: a/b.git\n      update: always\n"))
	if badUpdate.Validate() == nil {
		t.Fatal("unknown update policy must be rejected")
	}
}
