// Package tmplmap renders a Go text/template and records, for every byte
// range of the output, which part of the template produced it: a literal
// text node (with its exact source offset) or an action.
//
// Sentinel actions are inserted between nodes of the parse tree, the
// template runs once (so variables such as {{ $x := ... }} keep working), and
// the output is split on the sentinels. Literal text inside if/with branches
// is mapped too; range bodies are mapped as one action, because their text
// can repeat.
//
// Limitation: {{ template "x" }} and {{ block }} output is an action;
// templates defined in other files are not followed.
package tmplmap

import (
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"text/template"
	"text/template/parse"
)

// SegmentKind tells literal text from action output.
type SegmentKind int

// Segment kinds.
const (
	Text SegmentKind = iota
	Action
)

// Segment is one piece of rendered output.
type Segment struct {
	Kind SegmentKind
	// OutStart and OutEnd are byte offsets in the rendered output.
	OutStart, OutEnd int
	// SrcPos is the byte offset in the template source: the literal text for
	// Text, the start of the action for Action.
	SrcPos int
	// Line is the 1-based template line of SrcPos.
	Line int
	// Source is the template text of an action ({{ ... }}), for messages.
	Source string
}

// Rendered is the output with its segments, in output order.
type Rendered struct {
	Output   string
	Segments []Segment
}

const (
	markFunc = "__nimTmplMark"
	sentinel = "\x00nim-mark-"
)

// Render executes src with data and funcs and maps the output.
func Render(name, src string, funcs template.FuncMap, data any) (*Rendered, error) {
	t, err := template.New(name).Funcs(funcs).Funcs(template.FuncMap{markFunc: mark}).Parse(src)
	if err != nil {
		return nil, fmt.Errorf("parsing %s: %w", name, err)
	}
	if t.Tree == nil || t.Tree.Root == nil {
		return &Rendered{}, nil
	}
	if strings.Contains(src, sentinel) {
		return nil, fmt.Errorf("%s contains the internal marker string", name)
	}

	var nodes []parse.Node // index = marker id
	t.Tree.Root = instrument(t.Tree.Root, &nodes)

	var buf bytes.Buffer
	if err := t.Execute(&buf, data); err != nil {
		return nil, fmt.Errorf("executing %s: %w", name, err)
	}
	return split(buf.String(), nodes, src)
}

// mark returns the sentinel for node id.
func mark(id int) string { return fmt.Sprintf("%s%d\x00", sentinel, id) }

// markNode builds {{ __nimTmplMark id }} with a properly linked tree.
func markNode(id int) parse.Node {
	t := template.Must(template.New("m").Funcs(template.FuncMap{markFunc: mark}).Parse(fmt.Sprintf("{{%s %d}}", markFunc, id)))
	return t.Tree.Root.Nodes[0]
}

// instrument puts a sentinel before every node of list, recursing into
// if/with branches. Each node's id indexes nodes.
func instrument(list *parse.ListNode, nodes *[]parse.Node) *parse.ListNode {
	if list == nil {
		return nil
	}
	out := &parse.ListNode{NodeType: parse.NodeList, Pos: list.Pos}
	for _, n := range list.Nodes {
		switch b := n.(type) {
		case *parse.IfNode:
			b.List = instrument(b.List, nodes)
			b.ElseList = instrument(b.ElseList, nodes)
			out.Nodes = append(out.Nodes, b)
			continue
		case *parse.WithNode:
			b.List = instrument(b.List, nodes)
			b.ElseList = instrument(b.ElseList, nodes)
			out.Nodes = append(out.Nodes, b)
			continue
		}
		id := len(*nodes)
		*nodes = append(*nodes, n)
		out.Nodes = append(out.Nodes, markNode(id), n)
	}
	// A trailing sentinel closes the last segment of this list.
	id := len(*nodes)
	*nodes = append(*nodes, nil)
	out.Nodes = append(out.Nodes, markNode(id))
	return out
}

// split cuts output at the sentinels: text after sentinel N was produced by
// node N. Output not attributable to a node becomes an action segment, so
// it is never patched.
func split(raw string, nodes []parse.Node, src string) (*Rendered, error) {
	r := &Rendered{}
	var out strings.Builder
	current := -1
	emit := func(text string) {
		if text == "" {
			return
		}
		start := out.Len()
		out.WriteString(text)
		if current >= 0 && nodes[current] != nil {
			r.Segments = append(r.Segments, segmentFor(nodes[current], start, out.Len(), src))
			return
		}
		r.Segments = append(r.Segments, Segment{Kind: Action, OutStart: start, OutEnd: out.Len(), Source: "(unknown)"})
	}
	for {
		i := strings.Index(raw, sentinel)
		if i < 0 {
			emit(raw)
			break
		}
		emit(raw[:i])
		rest := raw[i+len(sentinel):]
		end := strings.IndexByte(rest, 0)
		if end < 0 {
			return nil, fmt.Errorf("malformed marker in output")
		}
		id, err := strconv.Atoi(rest[:end])
		if err != nil || id < 0 || id >= len(nodes) {
			return nil, fmt.Errorf("malformed marker id %q", rest[:end])
		}
		current = id
		raw = rest[end+1:]
	}
	r.Output = out.String()
	return r, nil
}

// segmentFor describes the output range [start,end) produced by node n.
func segmentFor(n parse.Node, start, end int, src string) Segment {
	pos := int(n.Position())
	seg := Segment{OutStart: start, OutEnd: end, SrcPos: pos, Line: 1 + strings.Count(src[:min(pos, len(src))], "\n")}
	if t, ok := n.(*parse.TextNode); ok {
		// Trimmed literal text is still a contiguous piece of the source.
		if pos+len(t.Text) <= len(src) && src[pos:pos+len(t.Text)] == string(t.Text) {
			seg.Kind = Text
			return seg
		}
	}
	seg.Kind = Action
	seg.Source = actionSource(n, src)
	// Action positions point inside "{{"; report the line of the action start.
	if i := strings.LastIndex(src[:min(pos, len(src))], "{{"); i >= 0 {
		seg.Line = 1 + strings.Count(src[:i], "\n")
	}
	return seg
}

// actionSource returns "{{ ... }}" around position of n.
func actionSource(n parse.Node, src string) string {
	pos := min(int(n.Position()), len(src))
	open := strings.LastIndex(src[:pos], "{{")
	if open < 0 {
		return n.String()
	}
	end := strings.Index(src[open:], "}}")
	if end < 0 {
		return n.String()
	}
	return src[open : open+end+2]
}

// ValuesKey returns the values.yaml key of a simple {{ .Values.a.b }} action
// (with optional trim markers), or "" for anything else.
func ValuesKey(action string) string {
	s := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(action, "{{"), "}}"))
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(s, "-"), "-"))
	if !strings.HasPrefix(s, ".Values.") || strings.ContainsAny(s, " |()$\"") {
		return ""
	}
	return strings.TrimPrefix(s, ".Values.")
}

// SegmentsIn returns the segments overlapping output range [start,end); an
// empty range returns the segments that touch the position.
func (r *Rendered) SegmentsIn(start, end int) []Segment {
	var out []Segment
	for _, s := range r.Segments {
		if (start < end && s.OutStart < end && s.OutEnd > start) || (start == end && s.OutStart <= start && start <= s.OutEnd) {
			out = append(out, s)
		}
	}
	return slices.Clip(out)
}
