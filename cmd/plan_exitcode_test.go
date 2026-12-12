package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPlanDetailedExitCode(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	t.Setenv("NIM_NAMESPACE", "")
	t.Setenv("NIM_PROFILE", "")
	t.Setenv("TMPDIR", home) // the process lock lives in $TMPDIR
	res := filepath.Join(home, ".config", "nim", "resources")
	if err := os.MkdirAll(res, 0o755); err != nil {
		t.Fatal(err)
	}
	m := "apiVersion: github.com/wasilak/nim/v1\nkind: ManagedFile\nmetadata:\n  name: f\nspec:\n  destination: ~/out.txt\n  source: hi\n"
	if err := os.WriteFile(filepath.Join(res, "f.yaml"), []byte(m), 0o644); err != nil {
		t.Fatal(err)
	}
	plan := PlanApplyOptions{OutputFormat: "json", DetailedExitCode: true}
	err := runPlanApply(t.Context(), plan)
	var ee *exitError
	if !errors.As(err, &ee) || ee.code != 2 {
		t.Fatalf("pending change must exit 2, got %v", err)
	}
	if err := runPlanApply(t.Context(), PlanApplyOptions{IsApply: true, Confirm: true, OutputFormat: "json"}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if err := runPlanApply(t.Context(), plan); err != nil {
		t.Fatalf("no changes must exit 0, got %v", err)
	}
}
