package state

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
)

func TestNewState(t *testing.T) {
	s := NewState()

	if s.Version != StateVersion {
		t.Errorf("Version = %q, want %q", s.Version, StateVersion)
	}

	if s.CreatedAt.IsZero() {
		t.Error("CreatedAt is zero")
	}

	if s.UpdatedAt.IsZero() {
		t.Error("UpdatedAt is zero")
	}

	if s.Resources == nil {
		t.Error("Resources is nil, should be empty slice")
	}
}

func TestState_GetResourceGroup(t *testing.T) {
	s := NewState()
	s.Resources = []provider.ResourceState{
		{Kind: resource.KindHomeBrewPackages, Group: "core-tools", Items: []resource.ItemState{{Name: "ripgrep"}}},
		{Kind: resource.KindHomeBrewPackages, Group: "dev-tools", Items: []resource.ItemState{{Name: "jq"}}},
	}

	// Get existing resource
	r, found := s.GetResourceGroup(resource.KindHomeBrewPackages, "core-tools")
	if !found {
		t.Error("GetResourceGroup() should find existing resource")
	}
	if len(r.Items) != 1 || r.Items[0].Name != "ripgrep" {
		t.Errorf("GetResourceGroup() items = %v, want [ripgrep]", r.Items)
	}

	// Get non-existent resource
	_, found = s.GetResourceGroup(resource.KindHomeBrewPackages, "nonexistent")
	if found {
		t.Error("GetResourceGroup() should not find non-existent resource")
	}
}

func TestState_SetResourceGroup_New(t *testing.T) {
	s := NewState()

	s.SetResourceGroup(provider.ResourceState{
		Kind:  resource.KindHomeBrewPackages,
		Group: "core-tools",
		Items: []resource.ItemState{{Name: "ripgrep"}},
	})

	if len(s.Resources) != 1 {
		t.Errorf("len(Resources) = %d, want 1", len(s.Resources))
	}

	if s.UpdatedAt.IsZero() {
		t.Error("UpdatedAt should be set")
	}
}

func TestState_SetResourceGroup_Update(t *testing.T) {
	s := NewState()
	s.SetResourceGroup(provider.ResourceState{
		Kind:  resource.KindHomeBrewPackages,
		Group: "core-tools",
		Items: []resource.ItemState{{Name: "ripgrep"}},
	})

	s.SetResourceGroup(provider.ResourceState{
		Kind:  resource.KindHomeBrewPackages,
		Group: "core-tools",
		Items: []resource.ItemState{{Name: "ripgrep"}, {Name: "jq"}},
	})

	if len(s.Resources) != 1 {
		t.Errorf("len(Resources) = %d, want 1", len(s.Resources))
	}

	// Should merge items
	if len(s.Resources[0].Items) != 2 {
		t.Errorf("Resource items = %d, want 2", len(s.Resources[0].Items))
	}
}

func TestState_RemoveResourceGroup(t *testing.T) {
	s := NewState()
	s.SetResourceGroup(provider.ResourceState{
		Kind:  resource.KindHomeBrewPackages,
		Group: "core-tools",
		Items: []resource.ItemState{{Name: "ripgrep"}},
	})
	s.SetResourceGroup(provider.ResourceState{
		Kind:  resource.KindHomeBrewPackages,
		Group: "dev-tools",
		Items: []resource.ItemState{{Name: "jq"}},
	})

	removed := s.RemoveResourceGroup(resource.KindHomeBrewPackages, "core-tools")
	if !removed {
		t.Error("RemoveResourceGroup() should return true for existing resource")
	}

	if len(s.Resources) != 1 {
		t.Errorf("len(Resources) = %d, want 1", len(s.Resources))
	}

	// Remove non-existent
	removed = s.RemoveResourceGroup(resource.KindHomeBrewPackages, "nonexistent")
	if removed {
		t.Error("RemoveResourceGroup() should return false for non-existent resource")
	}
}

func TestLocalBackend_SaveAndLoad(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "state.json")

	backend := NewLocalBackend(path)

	// Create and save state
	state := NewState()
	state.SetResourceGroup(provider.ResourceState{
		Kind:  resource.KindHomeBrewPackages,
		Group: "core-tools",

		Items: []resource.ItemState{
			{Name: "ripgrep", Version: "15.0.0"},
		},
	})

	ctx := context.Background()
	err := backend.Save(ctx, state)
	if err != nil {
		t.Fatalf("Save() failed: %v", err)
	}

	// Verify file was created
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Fatal("State file was not created")
	}

	// Load state back
	loaded, err := backend.Load(ctx)
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}

	if loaded.Version != StateVersion {
		t.Errorf("Version = %q, want %q", loaded.Version, StateVersion)
	}

	if len(loaded.Resources) != 1 {
		t.Fatalf("len(Resources) = %d, want 1", len(loaded.Resources))
	}

	if loaded.Resources[0].Group != "core-tools" {
		t.Errorf("Resource Group = %q, want %q", loaded.Resources[0].Group, "core-tools")
	}
}

func TestLocalBackend_Load_FileNotExists(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "nonexistent", "state.json")

	backend := NewLocalBackend(path)

	ctx := context.Background()
	state, err := backend.Load(ctx)
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}

	// Should return empty state, not error
	if state.Version != StateVersion {
		t.Errorf("Version = %q, want %q", state.Version, StateVersion)
	}

	if len(state.Resources) != 0 {
		t.Errorf("len(Resources) = %d, want 0", len(state.Resources))
	}
}

func TestLocalBackend_Load_InvalidJSON(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "state.json")

	// Write invalid JSON
	if err := os.WriteFile(path, []byte("not valid json"), 0644); err != nil {
		t.Fatalf("Failed to write invalid JSON: %v", err)
	}

	backend := NewLocalBackend(path)

	ctx := context.Background()
	_, err := backend.Load(ctx)
	if err == nil {
		t.Error("Load() should fail with invalid JSON")
	}
}

func TestLocalBackendWithDefaultPath(t *testing.T) {
	backend, err := NewLocalBackendWithDefaultPath()
	if err != nil {
		t.Fatalf("NewLocalBackendWithDefaultPath() failed: %v", err)
	}

	path := backend.Path()
	if path == "" {
		t.Error("Path() returned empty string")
	}

	// Should contain .config/nim/state.json
	if !contains(path, ".config/nim") || !contains(path, "state.json") {
		t.Errorf("Path() = %q, should contain .config/nim and state.json", path)
	}
}

func TestState_MoveItem(t *testing.T) {
	s := NewState()

	// Set up initial state with two groups
	s.SetResourceGroup(provider.ResourceState{
		Kind:  resource.KindHomeBrewPackages,
		Group: "core-tools",

		Items: []resource.ItemState{
			{Name: "ripgrep", Version: "14.0.0"},
			{Name: "podman", Version: "4.9.0"},
		},
	})
	s.SetResourceGroup(provider.ResourceState{
		Kind:  resource.KindHomeBrewPackages,
		Group: "homebrew-packages",

		Items: []resource.ItemState{
			{Name: "zsh", Version: "5.9"},
		},
	})

	// Move podman from core-tools to homebrew-packages
	moved, ok := s.MoveItem(resource.KindHomeBrewPackages, "core-tools", "podman", resource.KindHomeBrewPackages, "homebrew-packages", "podman")
	if !ok {
		t.Fatal("MoveItem() should return true for valid move")
	}
	if moved.Items[0].Name != "podman" {
		t.Errorf("Moved item name = %q, want %q", moved.Items[0].Name, "podman")
	}

	// Verify podman was removed from source group
	srcGroup, exists := s.GetResourceGroup(resource.KindHomeBrewPackages, "core-tools")
	if !exists {
		t.Fatal("Source group should still exist")
	}
	for _, item := range srcGroup.Items {
		if item.Name == "podman" {
			t.Error("podman should be removed from core-tools group")
		}
	}
	if len(srcGroup.Items) != 1 || srcGroup.Items[0].Name != "ripgrep" {
		t.Errorf("core-tools items = %v, want [ripgrep]", srcGroup.Items)
	}

	// Verify podman was added to destination group
	dstGroup, exists := s.GetResourceGroup(resource.KindHomeBrewPackages, "homebrew-packages")
	if !exists {
		t.Fatal("Destination group should exist")
	}
	found := false
	for _, item := range dstGroup.Items {
		if item.Name == "podman" {
			found = true
			break
		}
	}
	if !found {
		t.Error("podman should be in homebrew-packages group")
	}
}

func TestState_MoveItem_ToNewGroup(t *testing.T) {
	s := NewState()

	// Set up initial state with one group
	s.SetResourceGroup(provider.ResourceState{
		Kind:  resource.KindHomeBrewPackages,
		Group: "core-tools",

		Items: []resource.ItemState{
			{Name: "podman", Version: "4.9.0"},
		},
	})

	// Move podman to a new group that doesn't exist yet
	_, ok := s.MoveItem(resource.KindHomeBrewPackages, "core-tools", "podman", resource.KindHomeBrewPackages, "new-group", "podman")
	if !ok {
		t.Fatal("MoveItem() should return true for valid move to new group")
	}

	// Verify source group was removed (empty after move)
	_, exists := s.GetResourceGroup(resource.KindHomeBrewPackages, "core-tools")
	if exists {
		t.Error("core-tools group should be removed since it's now empty")
	}

	// Verify destination group was created
	dstGroup, exists := s.GetResourceGroup(resource.KindHomeBrewPackages, "new-group")
	if !exists {
		t.Fatal("new-group should exist")
	}
	if len(dstGroup.Items) != 1 || dstGroup.Items[0].Name != "podman" {
		t.Errorf("new-group items = %v, want [podman]", dstGroup.Items)
	}
}

func TestState_MoveItem_NotFound(t *testing.T) {
	s := NewState()

	// Set up initial state
	s.SetResourceGroup(provider.ResourceState{
		Kind:  resource.KindHomeBrewPackages,
		Group: "core-tools",

		Items: []resource.ItemState{
			{Name: "ripgrep", Version: "14.0.0"},
		},
	})

	// Try to move non-existent item
	_, ok := s.MoveItem(resource.KindHomeBrewPackages, "core-tools", "nonexistent", resource.KindHomeBrewPackages, "other-group", "nonexistent")
	if ok {
		t.Error("MoveItem() should return false for non-existent item")
	}

	// Try to move from non-existent group
	_, ok = s.MoveItem(resource.KindHomeBrewPackages, "nonexistent", "ripgrep", resource.KindHomeBrewPackages, "other-group", "ripgrep")
	if ok {
		t.Error("MoveItem() should return false for non-existent group")
	}
}

func contains(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

func TestMachineMismatchWarnings(t *testing.T) {
	var nilMachine *Machine
	if w := nilMachine.MismatchWarnings("a", "p"); w != nil {
		t.Fatalf("nil machine: %v", w)
	}
	m := &Machine{Hostname: "mbp", Profile: "private"}
	tests := []struct {
		host, profile string
		want          int
	}{
		{"mbp", "private", 0},
		{"work-laptop", "private", 1},
		{"mbp", "work", 1},
		{"work-laptop", "", 2},
	}
	for _, tt := range tests {
		if got := m.MismatchWarnings(tt.host, tt.profile); len(got) != tt.want {
			t.Errorf("%s/%s: %v", tt.host, tt.profile, got)
		}
	}
}

func TestState_MoveGroup(t *testing.T) {
	kind := resource.KindHomeBrewPackages
	group := func(name string, items ...string) provider.ResourceState {
		var is []resource.ItemState
		for _, n := range items {
			is = append(is, resource.ItemState{Name: n, Version: "1"})
		}
		return provider.ResourceState{Kind: kind, Group: name, Items: is}
	}
	itemNames := func(s *State, grp string) []string {
		g, ok := s.GetResourceGroup(kind, grp)
		if !ok {
			return nil
		}
		var out []string
		for _, it := range g.Items {
			out = append(out, it.Name)
		}
		return out
	}

	tests := []struct {
		name      string
		groups    []provider.ResourceState
		src, dst  string
		wantMoved int
		wantErr   string
		wantDst   []string // items of dst afterwards
		wantSrc   bool     // source group still present
	}{
		{"rename to a new group", []provider.ResourceState{group("tools", "rg", "fd")}, "tools", "cli::tools", 2, "", []string{"rg", "fd"}, false},
		{"merge into an existing group", []provider.ResourceState{group("tools", "rg"), group("cli::tools", "fd")}, "tools", "cli::tools", 1, "", []string{"fd", "rg"}, false},
		{"item in both groups", []provider.ResourceState{group("tools", "rg", "fd"), group("cli::tools", "fd")}, "tools", "cli::tools", 0, `item "fd" exists in both`, []string{"fd"}, true},
		{"source missing", []provider.ResourceState{group("other", "rg")}, "tools", "cli::tools", 0, "not found in state", nil, false},
		{"same group", []provider.ResourceState{group("tools", "rg")}, "tools", "tools", 0, "same group", []string{"rg"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := NewState()
			for _, g := range tt.groups {
				s.SetResourceGroup(g)
			}
			n, err := s.MoveGroup(kind, tt.src, tt.dst)
			if tt.wantErr != "" {
				if err == nil || !contains(err.Error(), tt.wantErr) {
					t.Fatalf("MoveGroup() error = %v, want containing %q", err, tt.wantErr)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if n != tt.wantMoved {
				t.Errorf("moved = %d, want %d", n, tt.wantMoved)
			}
			if got := itemNames(s, tt.dst); !equalStrings(got, tt.wantDst) {
				t.Errorf("destination items = %v, want %v", got, tt.wantDst)
			}
			if _, present := s.GetResourceGroup(kind, tt.src); present != tt.wantSrc {
				t.Errorf("source present = %v, want %v", present, tt.wantSrc)
			}
		})
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
