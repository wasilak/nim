package picker

import (
	"context"
	"fmt"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/wasilak/nim/pkg/style"
)

// Builtin is a bubbletea list with fuzzy filtering, multi-select and a
// preview pane.
type Builtin struct {
	Preview PreviewFunc
}

// Pick implements Picker.
func (b *Builtin) Pick(ctx context.Context, items []Item) ([]string, error) {
	m := newModel(ctx, items, b.Preview)
	final, err := tea.NewProgram(m, tea.WithContext(ctx), tea.WithOutput(os.Stderr)).Run()
	if err != nil {
		return nil, fmt.Errorf("running picker: %w", err)
	}
	return final.(*model).result()
}

// previewMsg carries a finished preview.
type previewMsg struct {
	id   string
	text string
}

// model is the bubbletea model of the builtin picker.
type model struct {
	ctx       context.Context
	items     []Item
	preview   PreviewFunc
	filter    string
	visible   []int // indexes into items that match filter
	cursor    int   // index into visible
	selected  map[string]bool
	previews  map[string]string
	width     int
	height    int
	done      bool
	cancelled bool
}

func newModel(ctx context.Context, items []Item, preview PreviewFunc) *model {
	m := &model{ctx: ctx, items: items, preview: preview, selected: map[string]bool{}, previews: map[string]string{}, width: 100, height: 20}
	m.applyFilter()
	return m
}

// Init implements tea.Model.
func (m *model) Init() tea.Cmd { return m.previewCmd() }

// Update implements tea.Model.
func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case previewMsg:
		m.previews[msg.id] = msg.text
	case tea.KeyPressMsg:
		key := msg.Key()
		switch {
		case msg.String() == "ctrl+c" || key.Code == tea.KeyEscape:
			m.cancelled = true
			return m, tea.Quit
		case key.Code == tea.KeyEnter:
			m.done = true
			return m, tea.Quit
		case key.Code == tea.KeyUp || msg.String() == "ctrl+p":
			if m.cursor > 0 {
				m.cursor--
			}
			return m, m.previewCmd()
		case key.Code == tea.KeyDown || msg.String() == "ctrl+n":
			if m.cursor < len(m.visible)-1 {
				m.cursor++
			}
			return m, m.previewCmd()
		case key.Code == tea.KeySpace || key.Code == tea.KeyTab:
			if id, ok := m.current(); ok {
				m.selected[id] = !m.selected[id]
			}
			if key.Code == tea.KeyTab && m.cursor < len(m.visible)-1 {
				m.cursor++
			}
			return m, m.previewCmd()
		case key.Code == tea.KeyBackspace:
			if m.filter != "" {
				r := []rune(m.filter)
				m.filter = string(r[:len(r)-1])
				m.applyFilter()
			}
			return m, m.previewCmd()
		case key.Text != "":
			m.filter += key.Text
			m.applyFilter()
			return m, m.previewCmd()
		}
	}
	return m, nil
}

// View implements tea.Model.
func (m *model) View() tea.View {
	listW := m.width * 2 / 5
	if listW < 30 {
		listW = 30
	}
	rows := m.height - 3
	if rows < 5 {
		rows = 5
	}

	var left []string
	start := 0
	if m.cursor >= rows {
		start = m.cursor - rows + 1
	}
	for i := start; i < len(m.visible) && i < start+rows; i++ {
		it := m.items[m.visible[i]]
		mark := "[ ]"
		if m.selected[it.ID] {
			mark = "[x]"
		}
		pointer := "  "
		if i == m.cursor {
			pointer = "> "
		}
		line := truncate(fmt.Sprintf("%s%s %s", pointer, mark, it.ID), listW-12) + " " + statusText(it.Status)
		left = append(left, line)
	}

	var right []string
	if id, ok := m.current(); ok {
		text, ready := m.previews[id]
		if !ready && m.preview != nil {
			text = "loading preview…"
		}
		for line := range strings.SplitSeq(text, "\n") {
			right = append(right, truncate(line, m.width-listW-3))
			if len(right) >= rows {
				break
			}
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "target> %s\n", m.filter)
	for i := 0; i < rows; i++ {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		fmt.Fprintf(&b, "%s │ %s\n", padRight(l, listW), r)
	}
	fmt.Fprintf(&b, "%d/%d · %d selected · SPACE select · ENTER confirm · ESC cancel", len(m.visible), len(m.items), m.countSelected())
	v := tea.NewView(b.String())
	v.AltScreen = true
	return v
}

// result returns the chosen IDs in list order. With nothing marked, Enter
// selects the item under the cursor.
func (m *model) result() ([]string, error) {
	if m.cancelled || !m.done {
		return nil, ErrCancelled
	}
	var ids []string
	for _, it := range m.items {
		if m.selected[it.ID] {
			ids = append(ids, it.ID)
		}
	}
	if len(ids) == 0 {
		if id, ok := m.current(); ok {
			ids = []string{id}
		}
	}
	if len(ids) == 0 {
		return nil, ErrCancelled
	}
	return ids, nil
}

func (m *model) current() (string, bool) {
	if m.cursor < 0 || m.cursor >= len(m.visible) {
		return "", false
	}
	return m.items[m.visible[m.cursor]].ID, true
}

func (m *model) countSelected() int {
	n := 0
	for _, v := range m.selected {
		if v {
			n++
		}
	}
	return n
}

// applyFilter recomputes visible items with a case-insensitive subsequence match.
func (m *model) applyFilter() {
	m.visible = m.visible[:0]
	for i, it := range m.items {
		if fuzzyMatch(it.ID, m.filter) {
			m.visible = append(m.visible, i)
		}
	}
	if m.cursor >= len(m.visible) {
		m.cursor = max(len(m.visible)-1, 0)
	}
}

// previewCmd loads the preview for the current item once.
func (m *model) previewCmd() tea.Cmd {
	id, ok := m.current()
	if !ok || m.preview == nil {
		return nil
	}
	if _, done := m.previews[id]; done {
		return nil
	}
	preview, ctx := m.preview, m.ctx
	return func() tea.Msg {
		text, err := preview(ctx, id)
		if err != nil && text == "" {
			text = err.Error()
		}
		return previewMsg{id: id, text: text}
	}
}

// fuzzyMatch reports whether every rune of pattern appears in s in order.
func fuzzyMatch(s, pattern string) bool {
	s, pattern = strings.ToLower(s), strings.ToLower(pattern)
	for _, r := range pattern {
		i := strings.IndexRune(s, r)
		if i < 0 {
			return false
		}
		s = s[i+len(string(r)):]
	}
	return true
}

func statusText(status string) string {
	switch status {
	case "in-sync":
		return style.Success.Render(status)
	case "drifted", "orphan":
		return style.Warning.Render(status)
	case "pending":
		return style.Info.Render(status)
	default:
		return style.DimStyle.Render(status)
	}
}

func truncate(s string, n int) string {
	r := []rune(s)
	if n <= 1 || len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func padRight(s string, n int) string {
	w := visibleWidth(s)
	if w >= n {
		return s
	}
	return s + strings.Repeat(" ", n-w)
}

// visibleWidth counts runes outside ANSI escape sequences.
func visibleWidth(s string) int {
	w, inEsc := 0, false
	for _, r := range s {
		switch {
		case r == '\x1b':
			inEsc = true
		case inEsc && r == 'm':
			inEsc = false
		case !inEsc:
			w++
		}
	}
	return w
}
