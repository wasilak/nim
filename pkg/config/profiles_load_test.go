package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/wasilak/nim/pkg/profiles"
)

func TestLoaderResolvesProfile(t *testing.T) {
	root := t.TempDir()
	dotfiles := filepath.Join(root, "dotfiles")
	if err := os.MkdirAll(dotfiles, 0o755); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(root, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("dotfiles_root: "+dotfiles+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// custom fact decides the profile; values.yaml uses hasProfile.
	prof := `profiles:
  - name: work
    when: {custom.isWork: true}
  - name: private
    when: {custom.isWork: false}
    also: [base]
  - name: base
facts:
  custom:
    - name: isWork
      file: ` + filepath.Join(root, "work-marker") + `
      type: bool
`
	if err := os.WriteFile(filepath.Join(dotfiles, "profiles.yaml"), []byte(prof), 0o644); err != nil {
		t.Fatal(err)
	}
	values := "private: {{ hasProfile \"private\" }}\nprofile: {{ .Profile }}\n"
	if err := os.WriteFile(filepath.Join(dotfiles, "values.yaml"), []byte(values), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("NIM_PROFILE", "")
	_, ctx, err := NewLoaderWithPaths(cfgPath, dotfiles).Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if ctx.Profile != "private" || ctx.ProfileInfo.Source != profiles.SourceRule || len(ctx.Profiles) != 2 {
		t.Fatalf("profile = %+v", ctx.ProfileInfo)
	}
	if ctx.Values["private"] != true || ctx.Values["profile"] != "private" {
		t.Fatalf("values = %v", ctx.Values)
	}

	// The marker file flips the custom fact and the profile.
	if err := os.WriteFile(filepath.Join(root, "work-marker"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	_, ctx, err = NewLoaderWithPaths(cfgPath, dotfiles).Load(t.Context())
	if err != nil || ctx.Profile != "work" {
		t.Fatalf("profile = %q, err %v", ctx.Profile, err)
	}

	SetProfileFlag("private")
	t.Cleanup(func() { SetProfileFlag("") })
	t.Setenv("NIM_PROFILE", "work")
	_, ctx, err = NewLoaderWithPaths(cfgPath, dotfiles).Load(t.Context())
	if err != nil || ctx.Profile != "private" || ctx.ProfileInfo.Source != profiles.SourceFlag {
		t.Fatalf("flag must beat env: %+v %v", ctx.ProfileInfo, err)
	}
}

func TestLoaderWithoutProfiles(t *testing.T) {
	root := t.TempDir()
	cfgPath := filepath.Join(root, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("dotfiles_root: "+root+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "values.yaml"), []byte("x: {{ hasProfile \"work\" }}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NIM_PROFILE", "")
	_, ctx, err := NewLoaderWithPaths(cfgPath, root).Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if ctx.ProfileInfo.Source != profiles.SourceNone || ctx.Values["x"] != false {
		t.Fatalf("no profiles.yaml: %+v %v", ctx.ProfileInfo, ctx.Values)
	}
}
