package targetindex

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
)

func mustResource(t *testing.T, y string, origin resource.Origin) resource.Resource {
	t.Helper()
	r, err := resource.UnmarshalYAML([]byte(y))
	if err != nil {
		t.Fatal(err)
	}
	r.SetOrigin(origin)
	return r
}

const brewYAML = `apiVersion: github.com/wasilak/nim/v1
kind: HomeBrewPackages
metadata:
  name: cli
  namespace: work
spec:
  formulae:
    - name: ripgrep
    - name: fd
`

func TestBuild(t *testing.T) {
	res := mustResource(t, brewYAML, resource.Origin{File: "/d/brew.yaml", Line: 4})
	state := []provider.ResourceState{
		{Kind: "HomeBrewPackages", Group: "cli", Items: []resource.ItemState{{Name: "fd"}}},
		{Kind: "NpmPackages", Group: "old", Items: []resource.ItemState{{Name: "left-pad"}}},
	}
	idx := Build([]resource.Resource{res}, state)

	want := []Entry{
		{ID: "HomeBrewPackages/cli[fd]", Kind: "HomeBrewPackages", Group: "cli", Item: "fd", Namespace: "work", Origin: "/d/brew.yaml:4", Status: StatusUnknown},
		{ID: "HomeBrewPackages/cli[ripgrep]", Kind: "HomeBrewPackages", Group: "cli", Item: "ripgrep", Namespace: "work", Origin: "/d/brew.yaml:4", Status: StatusUnknown},
		{ID: "NpmPackages/old[left-pad]", Kind: "NpmPackages", Group: "old", Item: "left-pad", Status: StatusOrphan},
	}
	if len(idx.Entries) != len(want) {
		t.Fatalf("got %d entries, want %d: %+v", len(idx.Entries), len(want), idx.Entries)
	}
	for i := range want {
		if idx.Entries[i] != want[i] {
			t.Errorf("entry %d = %+v, want %+v", i, idx.Entries[i], want[i])
		}
	}
	if got := idx.Kinds(); len(got) != 2 || got[0] != "HomeBrewPackages" {
		t.Errorf("Kinds = %v", got)
	}
	if got := idx.Groups("homebrewpackages"); len(got) != 1 || got[0] != "cli" {
		t.Errorf("Groups = %v", got)
	}

	idx.ApplyStatus(map[string]Status{
		"HomeBrewPackages/cli[fd]":  StatusDrifted,
		"NpmPackages/old[left-pad]": StatusInSync, // orphans keep their status
	})
	if idx.Entries[0].Status != StatusDrifted || idx.Entries[2].Status != StatusOrphan || idx.Entries[1].Status != StatusUnknown {
		t.Fatalf("statuses after ApplyStatus: %+v", idx.Entries)
	}
	if got := idx.Filter(StatusDrifted, StatusOrphan); len(got) != 2 {
		t.Fatalf("Filter = %+v", got)
	}
}

func TestComputeKeyChangesOnEdit(t *testing.T) {
	root := t.TempDir()
	manifest := filepath.Join(root, "resources", "a.yaml")
	if err := os.MkdirAll(filepath.Dir(manifest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	k1, err := ComputeKey(root, "default", "v1")
	if err != nil {
		t.Fatal(err)
	}
	k2, _ := ComputeKey(root, "default", "v1")
	if k1 != k2 {
		t.Fatal("key not stable")
	}
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(manifest, future, future); err != nil {
		t.Fatal(err)
	}
	k3, _ := ComputeKey(root, "default", "v1")
	if k3 == k1 {
		t.Fatal("key did not change after touching a manifest")
	}
	if k4, _ := ComputeKey(root, "work", "v1"); k4 == k3 {
		t.Fatal("key did not change with namespace")
	}
	if _, err := ComputeKey(t.TempDir(), "default", "v1"); err != nil {
		t.Fatalf("missing resources dir must not fail: %v", err)
	}
}

func TestCacheRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if idx, err := Load(dir, "k"); err != nil || idx != nil {
		t.Fatalf("empty cache: idx=%v err=%v", idx, err)
	}
	in := &Index{Key: "k", Entries: []Entry{{ID: "A/b[c]", Kind: "A", Group: "b", Item: "c", Status: StatusUnknown}}}
	if err := Save(dir, in); err != nil {
		t.Fatal(err)
	}
	out, err := Load(dir, "k")
	if err != nil || out == nil || len(out.Entries) != 1 || out.Entries[0] != in.Entries[0] {
		t.Fatalf("round trip: %+v %v", out, err)
	}
	if out, _ := Load(dir, "other"); out != nil {
		t.Fatal("key mismatch must miss")
	}
	if err := os.WriteFile(filepath.Join(dir, "targets.json"), []byte("{bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := Load(dir, "k"); out != nil || err != nil {
		t.Fatalf("corrupt cache must miss quietly: %v %v", out, err)
	}
}

func TestStatusSnapshot(t *testing.T) {
	dir := t.TempDir()
	if err := SaveStatus(dir, map[string]Status{"a": StatusDrifted, "b": StatusPending}); err != nil {
		t.Fatal(err)
	}
	if err := SaveStatus(dir, map[string]Status{"a": StatusInSync, "b": StatusUnknown}); err != nil {
		t.Fatal(err)
	}
	got, err := LoadStatus(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["a"] != StatusInSync {
		t.Fatalf("snapshot = %v", got)
	}
}

func TestStatusFromPlans(t *testing.T) {
	plans := map[string]provider.GroupPlan{
		"p": {
			InSync:        []provider.GroupState{{Kind: "K", Group: "g", Items: []resource.ItemState{{Name: "ok"}}}},
			Additions:     []provider.GroupAddition{{Kind: "K", Group: "g", Items: []resource.ResourceItem{{Name: "new"}}}},
			Modifications: []provider.GroupModification{{Kind: "K", Group: "g", Changes: []provider.ItemChange{{ItemName: "mod"}}}},
			Removals:      []provider.GroupRemoval{{Kind: "K", Group: "g", Items: []resource.ResourceItem{{Name: "gone"}}}},
		},
	}
	got := StatusFromPlans(plans)
	want := map[string]Status{"K/g[ok]": StatusInSync, "K/g[new]": StatusPending, "K/g[mod]": StatusDrifted, "K/g[gone]": StatusOrphan}
	for id, st := range want {
		if got[id] != st {
			t.Errorf("%s = %q, want %q", id, got[id], st)
		}
	}
	after := StatusAfterApply(plans)
	if after["K/g[new]"] != StatusInSync || after["K/g[mod]"] != StatusInSync || after["K/g[gone]"] != StatusUnknown {
		t.Fatalf("after apply = %v", after)
	}
}

func TestCacheDirXDG(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", "/x")
	if d, _ := CacheDir(); d != "/x/nim" {
		t.Fatalf("CacheDir = %q", d)
	}
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("HOME", "/h")
	if d, _ := CacheDir(); d != "/h/.cache/nim" {
		t.Fatalf("CacheDir = %q", d)
	}
}

func TestItemIDModuleAddress(t *testing.T) {
	if got := ItemID("HomeBrewPackages", "cli", "fd"); got != "HomeBrewPackages/cli[fd]" {
		t.Errorf("root ItemID = %q", got)
	}
	if got := ItemID("HomeBrewPackages", "team.git::tools", "fd"); got != "module.team.module.git.HomeBrewPackages/tools[fd]" {
		t.Errorf("module ItemID = %q", got)
	}
}
