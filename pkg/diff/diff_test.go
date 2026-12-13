package diff

import (
	"strings"
	"testing"
)

func TestNewEngine(t *testing.T) {
	e := NewEngine()
	if e == nil {
		t.Fatal("NewEngine() returned nil")
	}
	if e.context != 3 {
		t.Errorf("default context = %d, want 3", e.context)
	}
}

func TestEngine_GenerateUnifiedDiff(t *testing.T) {
	e := NewEngine()

	oldContent := "line1\nline2\nline3"
	newContent := "line1\nmodified\nline3"

	diff, err := e.GenerateUnifiedDiff("old.txt", "new.txt", oldContent, newContent)
	if err != nil {
		t.Fatalf("GenerateUnifiedDiff() failed: %v", err)
	}

	if diff == "" {
		t.Error("GenerateUnifiedDiff() returned empty diff")
	}

	// Should contain file headers
	if !strings.Contains(diff, "--- old.txt") {
		t.Error("diff should contain old file header")
	}
	if !strings.Contains(diff, "+++ new.txt") {
		t.Error("diff should contain new file header")
	}
}

func TestEngine_GenerateDiff(t *testing.T) {
	e := NewEngine()

	oldContent := "line1\nline2\nline3"
	newContent := "line1\nmodified\nline3"

	changes := e.GenerateDiff(oldContent, newContent)

	if len(changes) == 0 {
		t.Error("GenerateDiff() returned no changes")
	}

	// Find the modified line (content in unified diff has leading space)
	foundDeleted := false
	foundAdded := false
	for _, change := range changes {
		if change.Type == LineDeleted {
			foundDeleted = true
		}
		if change.Type == LineAdded {
			foundAdded = true
		}
	}
	if !foundDeleted {
		t.Error("should have detected deleted line")
	}
	if !foundAdded {
		t.Error("should have detected added line")
	}
}

func TestChangeType_String(t *testing.T) {
	tests := []struct {
		changeType ChangeType
		want       string
	}{
		{LineUnchanged, " "},
		{LineAdded, "+"},
		{LineDeleted, "-"},
		{LineModified, "~"},
		{ChangeType(99), "?"},
	}

	for _, tt := range tests {
		got := tt.changeType.String()
		if got != tt.want {
			t.Errorf("ChangeType(%d).String() = %q, want %q", tt.changeType, got, tt.want)
		}
	}
}

func TestDefaultStyles(t *testing.T) {
	styles := DefaultStyles()

	// Check that styles can render (was used to verify lipgloss styles, now verifies pterm styles)
	_ = styles.Addition.Render("test")
	_ = styles.Deletion.Render("test")
	_ = styles.Modification.Render("test")
	_ = styles.Unchanged.Render("test")
	_ = styles.Header.Render("test")
	// If we get here without panic, styles are valid
}

func TestNewStyledEngine(t *testing.T) {
	e := NewStyledEngine()
	if e == nil {
		t.Fatal("NewStyledEngine() returned nil")
	}
	if e.Engine == nil {
		t.Error("Engine is nil")
	}
}
