// Package capture brings local edits of a managed file back into the
// dotfiles repo (the reverse of apply). It computes the new content of the
// source file or manifest; the caller shows the diff, confirms and writes.
package capture

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/wasilak/nim/pkg/config"
	"github.com/wasilak/nim/pkg/resource"
	"github.com/wasilak/nim/pkg/textregion"
	"gopkg.in/yaml.v3"
)

// Mode says how a source is updated.
type Mode string

// Modes.
const (
	ModePlain    Mode = "sourceFile" // copy the destination over the source file
	ModeInline   Mode = "inline"     // rewrite the source: | block in the manifest
	ModeTemplate Mode = "template"   // patch a template through source mapping
)

// Change is one file the capture would write.
type Change struct {
	Path string
	Old  []byte
	New  []byte
}

// Result is a prepared capture.
type Result struct {
	ID   string
	Mode Mode
	// Changes are the files to write (empty when nothing differs or when
	// the change cannot be written automatically).
	Changes []Change
	// Manual lists parts the user must change by hand (with a hint).
	Manual []string
	// Notes are informational messages.
	Notes []string
}

// ErrNotCapturable is returned (wrapped) for items capture refuses.
var ErrNotCapturable = errors.New("cannot capture")

// Input describes the managed item to capture.
type Input struct {
	ID       string
	Resource resource.Resource
	Item     resource.ResourceItem
	Markers  textregion.Markers
	// Context is the template context, needed for templated sources.
	Context *config.TemplateContext
	// ValuesFile is values.yaml, for "value comes from" hints.
	ValuesFile string
}

// Prepare computes the capture of one ManagedFile item.
func Prepare(in Input) (*Result, error) {
	if in.Resource.GetKind() != resource.KindManagedFile || in.Item.FileExtra == nil {
		return nil, fmt.Errorf("%s: %w: only ManagedFile items can be captured", in.ID, ErrNotCapturable)
	}
	fe := in.Item.FileExtra
	dest, err := os.ReadFile(fe.Destination)
	if err != nil {
		return nil, fmt.Errorf("%s: %w: reading destination: %v", in.ID, ErrNotCapturable, err)
	}
	if textregion.IsBinary(dest) {
		return nil, fmt.Errorf("%s: %w: binary file", in.ID, ErrNotCapturable)
	}
	switch {
	case fe.GeneratorKey != "" || fe.TemplateSource != "":
		return prepareTemplate(in, dest)
	case fe.Source != "" && fe.Source != "(inline)":
		return preparePlain(in, dest)
	default:
		return prepareInline(in, dest)
	}
}

// keepSourceRegions returns dest with the ignored regions and lines taken
// from source: local-only content never flows back into the repo.
func keepSourceRegions(dest, source []byte, m textregion.Markers) ([]byte, []string, error) {
	merged, warnings, err := textregion.Merge(dest, source, m)
	if err != nil {
		return nil, nil, fmt.Errorf("destination markers: %w", err)
	}
	return merged, warnings, nil
}

// preparePlain copies the destination over a non-templated source file.
func preparePlain(in Input, dest []byte) (*Result, error) {
	path := in.Item.FileExtra.Source
	old, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading source %s: %w", path, err)
	}
	updated, warnings, err := keepSourceRegions(dest, old, in.Markers)
	if err != nil {
		return nil, err
	}
	r := &Result{ID: in.ID, Mode: ModePlain, Notes: warnings}
	if !bytes.Equal(old, updated) {
		r.Changes = []Change{{Path: path, Old: old, New: updated}}
	}
	return r, nil
}

// prepareInline rewrites the source: block scalar of the manifest in place.
// When the scalar in the raw manifest differs from the rendered content
// (template expressions inside it), it reports the change as manual.
func prepareInline(in Input, dest []byte) (*Result, error) {
	manifest := in.Resource.GetOrigin().File
	raw, err := os.ReadFile(manifest)
	if err != nil {
		return nil, fmt.Errorf("reading manifest %s: %w", manifest, err)
	}
	fe := in.Item.FileExtra
	updated, warnings, err := keepSourceRegions(dest, []byte(fe.Inline), in.Markers)
	if err != nil {
		return nil, err
	}
	r := &Result{ID: in.ID, Mode: ModeInline, Notes: warnings}
	if string(updated) == fe.Inline {
		return r, nil
	}

	node, err := findSourceScalar(raw, fe.Destination)
	if err != nil {
		r.Manual = append(r.Manual, fmt.Sprintf("%s: %v; update source: by hand", manifest, err))
		return r, nil
	}
	if node.Value != fe.Inline {
		r.Manual = append(r.Manual, fmt.Sprintf("%s:%d: source: is produced by template expressions; update it by hand", manifest, node.Line))
		return r, nil
	}
	newRaw, err := replaceBlockScalar(raw, node, string(updated))
	if err != nil {
		r.Manual = append(r.Manual, fmt.Sprintf("%s:%d: %v; update source: by hand", manifest, node.Line, err))
		return r, nil
	}
	r.Changes = []Change{{Path: manifest, Old: raw, New: newRaw}}
	return r, nil
}

// findSourceScalar locates spec.source (single-file form) or the source of
// the spec.files entry whose destination matches.
func findSourceScalar(raw []byte, destination string) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("manifest is not plain YAML before rendering (%v)", err)
	}
	if len(doc.Content) == 0 {
		return nil, fmt.Errorf("empty manifest")
	}
	spec := mapValue(doc.Content[0], "spec")
	if spec == nil {
		return nil, fmt.Errorf("no spec")
	}
	if src := mapValue(spec, "source"); src != nil {
		return src, nil
	}
	files := mapValue(spec, "files")
	if files == nil {
		return nil, fmt.Errorf("no source: field")
	}
	for _, f := range files.Content {
		d := mapValue(f, "destination")
		if d == nil || !sameDestination(d.Value, destination) {
			continue
		}
		if src := mapValue(f, "source"); src != nil {
			return src, nil
		}
	}
	return nil, fmt.Errorf("no files[] entry with destination %s and inline source", destination)
}

// sameDestination compares a raw destination (maybe ~) with an expanded one.
func sameDestination(raw, expanded string) bool {
	if raw == expanded {
		return true
	}
	if strings.HasPrefix(raw, "~") {
		if home, err := os.UserHomeDir(); err == nil {
			return home+raw[1:] == expanded
		}
	}
	return false
}

// mapValue returns the value node for key in a mapping node.
func mapValue(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// replaceBlockScalar replaces a literal block scalar's content in raw,
// keeping every other byte. node.Line/Column point at the "|" indicator.
func replaceBlockScalar(raw []byte, node *yaml.Node, content string) ([]byte, error) {
	if node.Style&yaml.LiteralStyle == 0 {
		return nil, fmt.Errorf("source: is not a | block")
	}
	if strings.HasPrefix(content, " ") || strings.HasPrefix(content, "\t") {
		return nil, fmt.Errorf("content starts with whitespace (needs an indentation indicator)")
	}
	lines := strings.SplitAfter(string(raw), "\n")
	hdr := node.Line - 1
	if hdr >= len(lines) {
		return nil, fmt.Errorf("scalar position out of range")
	}

	// Body: lines after the header that are blank or indented deeper than the key.
	keyIndent := indentOf(lines[hdr])
	end := hdr + 1
	bodyIndent := -1
	for end < len(lines) {
		l := lines[end]
		if strings.TrimSpace(l) == "" {
			end++
			continue
		}
		ind := indentOf(l)
		if ind <= keyIndent {
			break
		}
		if bodyIndent < 0 {
			bodyIndent = ind
		}
		end++
	}
	// Trailing blank lines belong to the next key unless chomping keeps them.
	for end > hdr+1 && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	if bodyIndent < 0 {
		bodyIndent = keyIndent + 2
	}

	// Header: replace the indicator (| , |-, |+) keeping the key text.
	col := node.Column - 1
	header := lines[hdr]
	if col < 0 || col >= len(header) || header[col] != '|' {
		return nil, fmt.Errorf("unexpected scalar header %q", strings.TrimRight(header, "\n"))
	}
	indicator := "|"
	switch {
	case !strings.HasSuffix(content, "\n"):
		indicator = "|-"
	case strings.HasSuffix(content, "\n\n"):
		indicator = "|+"
	}
	newHeader := header[:col] + indicator + "\n"

	var body strings.Builder
	pad := strings.Repeat(" ", bodyIndent)
	for _, l := range strings.Split(strings.TrimSuffix(content, "\n"), "\n") {
		if l == "" {
			body.WriteString("\n")
			continue
		}
		body.WriteString(pad + l + "\n")
	}

	var out strings.Builder
	for _, l := range lines[:hdr] {
		out.WriteString(l)
	}
	out.WriteString(newHeader)
	out.WriteString(body.String())
	for _, l := range lines[end:] {
		out.WriteString(l)
	}
	return []byte(out.String()), nil
}

func indentOf(line string) int {
	return len(line) - len(strings.TrimLeft(line, " "))
}
