package diff

import (
	"strings"

	"github.com/wasilak/nim/pkg/style"
)

// Styles holds styles for diff output.
// Uses style.Style (pterm-based) for compatibility with the rest of the codebase.
type Styles struct {
	// Addition style for new lines
	Addition style.Style

	// Deletion style for removed lines
	Deletion style.Style

	// Modification style for changed lines
	Modification style.Style

	// Unchanged style for context lines
	Unchanged style.Style

	// Header style for diff headers
	Header style.Style
}

// DefaultStyles returns the default color scheme for diffs.
// Uses color constants from pkg/style for consistency.
func DefaultStyles() Styles {
	return Styles{
		// Use style wrappers defined in pkg/style/styles.go for consistency.
		Addition:     style.DiffBadgeAdd,
		Deletion:     style.DiffBadgeRemove,
		Modification: style.DiffBadgeUpdate,
		Unchanged:    style.DiffProvider,
		Header:       style.DiffPath,
	}
}

// StyledDiffEngine extends Engine with styling capabilities.
type StyledDiffEngine struct {
	*Engine
	styles Styles
}

// NewStyledEngine creates a new StyledDiffEngine with default styles.
func NewStyledEngine() *StyledDiffEngine {
	return &StyledDiffEngine{
		Engine: NewEngine(),
		styles: DefaultStyles(),
	}
}

// FormatUnifiedDiff applies styling to a unified diff.
func (e *StyledDiffEngine) FormatUnifiedDiff(diff string) string {
	lines := strings.Split(diff, "\n")
	var result strings.Builder

	for _, line := range lines {
		if len(line) == 0 {
			result.WriteString("\n")
			continue
		}

		// Check prefix
		prefix := line[0]
		content := line[1:]

		switch prefix {
		case '+':
			if strings.HasPrefix(content, "+++") {
				// File header
				result.WriteString(e.styles.Header.Render(line))
			} else {
				result.WriteString(e.styles.Addition.Render(line))
			}
		case '-':
			if strings.HasPrefix(content, "---") {
				// File header
				result.WriteString(e.styles.Header.Render(line))
			} else {
				result.WriteString(e.styles.Deletion.Render(line))
			}
		case '@':
			// Chunk header
			result.WriteString(e.styles.Modification.Render(line))
		default:
			result.WriteString(e.styles.Unchanged.Render(line))
		}
		result.WriteString("\n")
	}

	return result.String()
}
