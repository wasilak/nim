// Package diff provides diff generation and formatting for nim.
//
// This package integrates multiple diff libraries:
//   - github.com/martinohmann/go-difflib: Line-level unified diffs
//   - github.com/sergi/go-diff: Character-level intra-line diffs
//   - Previously used github.com/charmbracelet/lipgloss: colored terminal output, now migrated to pterm
//
// The DiffEngine provides a unified interface for generating and formatting
// diffs suitable for the plan command output.
package diff

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/martinohmann/go-difflib/difflib"
)

// Engine provides diff generation capabilities.
type Engine struct {
	// unified context lines for diff output
	context int
}

// NewEngine creates a new DiffEngine with default settings.
func NewEngine() *Engine {
	return &Engine{
		context: 3, // Default 3 lines of context
	}
}

// GenerateUnifiedDiff creates a unified diff between two strings.
// Returns the diff in standard unified diff format.
func (e *Engine) GenerateUnifiedDiff(oldName, newName, oldContent, newContent string) (string, error) {
	// Ensure inputs end with a single newline so unified diff context and
	// hunk boundaries are rendered predictably. If content doesn't end
	// with a newline, the diff library can produce inline \n sequences
	// in the output which are harder to read.
	oldContent = ensureTrailingNewline(oldContent)
	newContent = ensureTrailingNewline(newContent)

	// difflib.SplitLines keeps the trailing newline on each element,
	// which is what WriteUnifiedDiff expects to produce proper line breaks.
	oldLines := difflib.SplitLines(oldContent)
	newLines := difflib.SplitLines(newContent)

	diff := difflib.UnifiedDiff{
		A:        oldLines,
		B:        newLines,
		FromFile: oldName,
		ToFile:   newName,
		Context:  e.context,
	}

	var buf bytes.Buffer
	if err := difflib.WriteUnifiedDiff(&buf, diff); err != nil {
		return "", fmt.Errorf("failed to generate diff: %w", err)
	}

	return buf.String(), nil
}

// ensureTrailingNewline returns s with exactly one trailing newline.
// If s is empty it returns an empty string (no newline) to avoid
// creating artificial diffs for empty files.
func ensureTrailingNewline(s string) string {
	if s == "" {
		return s
	}
	// Strip any carriage returns for normalization
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.TrimRight(s, "\n")
	return s + "\n"
}

// GenerateDiff creates a simple line-by-line diff from unified diff output.
// Returns a list of changes with type (addition, deletion, unchanged).
func (e *Engine) GenerateDiff(oldContent, newContent string) []LineChange {
	// Fallback simple line-by-line diff algorithm (more robust across diff output variations)
	oldLines := strings.Split(oldContent, "\n")
	newLines := strings.Split(newContent, "\n")

	var changes []LineChange
	i, j := 0, 0
	for i < len(oldLines) || j < len(newLines) {
		if i < len(oldLines) && j < len(newLines) && oldLines[i] == newLines[j] {
			changes = append(changes, LineChange{Type: LineUnchanged, Content: oldLines[i]})
			i++
			j++
			continue
		}

		// Lookahead: if old line equals next new line -> an addition in new
		if i < len(oldLines) && j+1 < len(newLines) && oldLines[i] == newLines[j+1] {
			changes = append(changes, LineChange{Type: LineAdded, Content: newLines[j]})
			j++
			continue
		}

		// Lookahead: if next old line equals current new -> a deletion from old
		if i+1 < len(oldLines) && j < len(newLines) && oldLines[i+1] == newLines[j] {
			changes = append(changes, LineChange{Type: LineDeleted, Content: oldLines[i]})
			i++
			continue
		}

		// Fallback: if there is an old line, mark deletion
		if i < len(oldLines) {
			changes = append(changes, LineChange{Type: LineDeleted, Content: oldLines[i]})
			i++
			continue
		}

		// Otherwise mark addition
		if j < len(newLines) {
			changes = append(changes, LineChange{Type: LineAdded, Content: newLines[j]})
			j++
			continue
		}
	}

	return changes
}

// LineChange represents a single line change in a diff.
type LineChange struct {
	Type    ChangeType
	Content string
}

// ChangeType indicates the type of line change.
type ChangeType int

const (
	LineUnchanged ChangeType = iota
	LineAdded
	LineDeleted
	LineModified
)

// String returns a string representation of the change type.
func (t ChangeType) String() string {
	switch t {
	case LineUnchanged:
		return " "
	case LineAdded:
		return "+"
	case LineDeleted:
		return "-"
	case LineModified:
		return "~"
	default:
		return "?"
	}
}
