package cmd

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestRunStateImport_DoesNotOverwriteUnreadableState guards against data loss:
// when the state file cannot be parsed, import must fail and leave the file as-is
// instead of saving a fresh state over it.
func TestRunStateImport_DoesNotOverwriteUnreadableState(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	statePath := filepath.Join(home, "custom-state.json")
	cfgDir := filepath.Join(home, ".nim")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "state:\n  backend: local\n  path: " + statePath + "\n"
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	corrupt := []byte("{not json")
	if err := os.WriteFile(statePath, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	managed := filepath.Join(home, "zshrc")
	if err := os.WriteFile(managed, []byte("export A=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := runStateImport(context.Background(), "ManagedFile/dots["+managed+"]", managed)
	if err == nil {
		t.Fatal("expected error for unreadable state, got nil")
	}
	got, readErr := os.ReadFile(statePath)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != string(corrupt) {
		t.Fatalf("state file was overwritten: %q", got)
	}
}
