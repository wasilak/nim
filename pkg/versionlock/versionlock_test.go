package versionlock

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadSaveSet(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	f, exists, err := Load(path)
	if err != nil || exists || len(f.Entries) != 0 {
		t.Fatalf("missing lock: %+v %v %v", f, exists, err)
	}
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	if !f.Set("NpmPackages/dev[typescript]", "NpmPackages", "5.9.3", "mbp", now) {
		t.Fatal("new entry must report a change")
	}
	if f.Set("NpmPackages/dev[typescript]", "NpmPackages", "5.9.3", "mbp", now) {
		t.Fatal("same version must not change")
	}
	f.Set("HomeBrewPackages/cli[ripgrep]", "HomeBrewPackages", "15.1.0", "mbp", now)
	f.GeneratedBy = "nim test"
	if err := f.Save(path); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	s := string(data)
	if strings.Index(s, "HomeBrewPackages") > strings.Index(s, "NpmPackages") || !strings.Contains(s, `"mode": "record"`) {
		t.Fatalf("lock not sorted or mode missing:\n%s", s)
	}
	g, exists, err := Load(path)
	if err != nil || !exists || g.Entries["NpmPackages/dev[typescript]"].Version != "5.9.3" {
		t.Fatalf("reload: %+v %v", g, err)
	}
	if err := os.WriteFile(path, []byte(`{"version": 9, "entries": {}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(path); err == nil {
		t.Fatal("unknown format must fail")
	}
	if ModeFor("NpmPackages") != ModeEnforce || ModeFor("HomeBrewCasks") != ModeRecord || ModeFor("ManagedFile") != "" {
		t.Fatal("modes")
	}
}
