// Package textregion finds ignore markers in text files and merges a source
// file with a destination file so that marked regions and lines keep the
// destination's content. It does no I/O.
//
// Markers are matched as a substring of a line, so any comment syntax works.
// A region is the lines strictly between a start and an end marker line; the
// marker lines themselves are managed. A line containing the line marker is
// owned by the destination as a whole.
package textregion

import (
	"bytes"
	"fmt"
	"strings"
)

// Default marker strings.
const (
	DefaultStart = "nim:ignore-start"
	DefaultEnd   = "nim:ignore-end"
	DefaultLine  = "nim:ignore-line"
)

// Markers holds the marker strings. Disabled turns marker handling off.
type Markers struct {
	Start    string
	End      string
	Line     string
	Disabled bool
}

// DefaultMarkers returns the default, enabled markers.
func DefaultMarkers() Markers {
	return Markers{Start: DefaultStart, End: DefaultEnd, Line: DefaultLine}
}

// Validate checks that the markers are usable.
func (m Markers) Validate() error {
	if m.Disabled {
		return nil
	}
	if m.Start == "" || m.End == "" || m.Line == "" {
		return fmt.Errorf("ignore markers must not be empty (start %q, end %q, line %q)", m.Start, m.End, m.Line)
	}
	if m.Start == m.End || m.Start == m.Line || m.End == m.Line {
		return fmt.Errorf("ignore markers must differ (start %q, end %q, line %q)", m.Start, m.End, m.Line)
	}
	return nil
}

// Region is one ignored region. StartLine and EndLine are 0-based indexes of
// the marker lines; the body is the lines between them.
type Region struct {
	Label     string
	StartLine int
	EndLine   int
}

// Parsed is a file split into lines with its markers located.
type Parsed struct {
	// Lines are split on "\n"; a trailing newline yields a final empty element,
	// so strings.Join(Lines, "\n") restores the content exactly (CRLF included).
	Lines       []string
	Regions     []Region
	IgnoreLines []int
}

// MarkerError reports a marker problem with its 1-based line number.
type MarkerError struct {
	Line int
	Msg  string
}

// Error implements error.
func (e *MarkerError) Error() string {
	return fmt.Sprintf("ignore markers: %s at line %d", e.Msg, e.Line)
}

// IsBinary reports whether content has a NUL byte in its first 8 KiB.
func IsBinary(content []byte) bool {
	n := min(len(content), 8192)
	return bytes.IndexByte(content[:n], 0) >= 0
}

// HasMarkers reports whether content contains any marker string. It is a
// cheap pre-check; Parse still validates the structure.
func HasMarkers(content []byte, m Markers) bool {
	if m.Disabled || IsBinary(content) {
		return false
	}
	return bytes.Contains(content, []byte(m.Start)) || bytes.Contains(content, []byte(m.End)) || bytes.Contains(content, []byte(m.Line))
}

// Parse locates regions and ignore-lines in content.
func Parse(content []byte, m Markers) (*Parsed, error) {
	p := &Parsed{Lines: strings.Split(string(content), "\n")}
	if m.Disabled {
		return p, nil
	}
	open := -1
	label := ""
	for i, line := range p.Lines {
		isStart := strings.Contains(line, m.Start)
		isEnd := strings.Contains(line, m.End)
		isLine := strings.Contains(line, m.Line)
		switch {
		case btoi(isStart)+btoi(isEnd)+btoi(isLine) > 1:
			return nil, &MarkerError{Line: i + 1, Msg: "more than one marker on a line"}
		case isStart:
			if open >= 0 {
				return nil, &MarkerError{Line: i + 1, Msg: fmt.Sprintf("nested %q (region opened at line %d)", m.Start, open+1)}
			}
			open = i
			label = labelAfter(line, m.Start)
		case isEnd:
			if open < 0 {
				return nil, &MarkerError{Line: i + 1, Msg: fmt.Sprintf("%q without %q", m.End, m.Start)}
			}
			p.Regions = append(p.Regions, Region{Label: label, StartLine: open, EndLine: i})
			open = -1
		case isLine:
			if open >= 0 {
				return nil, &MarkerError{Line: i + 1, Msg: fmt.Sprintf("%q inside a region", m.Line)}
			}
			p.IgnoreLines = append(p.IgnoreLines, i)
		}
	}
	if open >= 0 {
		return nil, &MarkerError{Line: open + 1, Msg: fmt.Sprintf("%q without %q", m.Start, m.End)}
	}
	return p, nil
}

// Count returns the number of regions and ignore-lines in content (0, 0 when
// there are none or the markers are invalid).
func Count(content []byte, m Markers) (regions, lines int) {
	if !HasMarkers(content, m) {
		return 0, 0
	}
	p, err := Parse(content, m)
	if err != nil {
		return 0, 0
	}
	return len(p.Regions), len(p.IgnoreLines)
}

// Merge returns source with every region body and ignore-line taken from
// dest. Problems in dest or mismatched regions are returned as warnings and
// the source content is kept for the affected parts. A marker error in
// source is returned as an error.
func Merge(source, dest []byte, m Markers) ([]byte, []string, error) {
	if !HasMarkers(source, m) || IsBinary(dest) {
		return source, nil, nil
	}
	src, err := Parse(source, m)
	if err != nil {
		return nil, nil, fmt.Errorf("source: %w", err)
	}
	if len(src.Regions) == 0 && len(src.IgnoreLines) == 0 {
		return source, nil, nil
	}
	dst, err := Parse(dest, m)
	if err != nil {
		return source, []string{fmt.Sprintf("destination: %v; local regions not kept", err)}, nil
	}

	var warnings []string
	regionBody := make([][]string, len(src.Regions)) // nil = keep source body
	for i, r := range src.Regions {
		d, ok := matchRegion(src.Regions, dst.Regions, i)
		if !ok {
			name := fmt.Sprintf("#%d", i+1)
			if r.Label != "" {
				name = fmt.Sprintf("%q", r.Label)
			}
			warnings = append(warnings, fmt.Sprintf("region %s (line %d) not found in destination; using source content", name, r.StartLine+1))
			continue
		}
		regionBody[i] = dst.Lines[d.StartLine+1 : d.EndLine]
	}
	if len(src.IgnoreLines) != len(dst.IgnoreLines) {
		warnings = append(warnings, fmt.Sprintf("source has %d ignore-line(s), destination has %d; unmatched lines use source content",
			len(src.IgnoreLines), len(dst.IgnoreLines)))
	}

	out := make([]string, 0, len(src.Lines))
	ri, li := 0, 0
	for i := 0; i < len(src.Lines); i++ {
		if ri < len(src.Regions) && i == src.Regions[ri].StartLine {
			r := src.Regions[ri]
			out = append(out, src.Lines[r.StartLine])
			if regionBody[ri] != nil {
				out = append(out, regionBody[ri]...)
			} else {
				out = append(out, src.Lines[r.StartLine+1:r.EndLine]...)
			}
			out = append(out, src.Lines[r.EndLine])
			i = r.EndLine
			ri++
			continue
		}
		if li < len(src.IgnoreLines) && i == src.IgnoreLines[li] {
			if li < len(dst.IgnoreLines) {
				out = append(out, dst.Lines[dst.IgnoreLines[li]])
			} else {
				out = append(out, src.Lines[i])
			}
			li++
			continue
		}
		out = append(out, src.Lines[i])
	}
	return []byte(strings.Join(out, "\n")), warnings, nil
}

// Mask returns content with region bodies removed and ignore-lines reduced to
// the bare marker, so a hash of the result ignores local edits.
func Mask(content []byte, m Markers) ([]byte, error) {
	if !HasMarkers(content, m) {
		return content, nil
	}
	p, err := Parse(content, m)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(p.Lines))
	ri, li := 0, 0
	for i := 0; i < len(p.Lines); i++ {
		if ri < len(p.Regions) && i == p.Regions[ri].StartLine {
			out = append(out, p.Lines[i], p.Lines[p.Regions[ri].EndLine])
			i = p.Regions[ri].EndLine
			ri++
			continue
		}
		if li < len(p.IgnoreLines) && i == p.IgnoreLines[li] {
			out = append(out, m.Line)
			li++
			continue
		}
		out = append(out, p.Lines[i])
	}
	return []byte(strings.Join(out, "\n")), nil
}

// matchRegion finds the destination region for source region i: by label
// when it has one, otherwise by position among unlabeled regions.
func matchRegion(src, dst []Region, i int) (Region, bool) {
	if label := src[i].Label; label != "" {
		for _, d := range dst {
			if d.Label == label {
				return d, true
			}
		}
		return Region{}, false
	}
	n := 0
	for _, r := range src[:i] {
		if r.Label == "" {
			n++
		}
	}
	for _, d := range dst {
		if d.Label != "" {
			continue
		}
		if n == 0 {
			return d, true
		}
		n--
	}
	return Region{}, false
}

// labelAfter returns the first word after marker when it looks like a label
// (starts with a letter or digit), so comment closers like "-->" are skipped.
func labelAfter(line, marker string) string {
	_, rest, _ := strings.Cut(line, marker)
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return ""
	}
	w := fields[0]
	c := w[0]
	if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
		return strings.TrimRight(w, "\r")
	}
	return ""
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}
