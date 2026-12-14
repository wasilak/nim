package capture

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"text/template"

	"github.com/martinohmann/go-difflib/difflib"
	"github.com/wasilak/nim/pkg/config"
	"github.com/wasilak/nim/pkg/tmplmap"
	"gopkg.in/yaml.v3"
)

// prepareTemplate captures templated and generator-produced files.
func prepareTemplate(in Input, dest []byte) (*Result, error) {
	fe := in.Item.FileExtra
	if in.Context == nil {
		return nil, fmt.Errorf("%s: %w: no template context", in.ID, ErrNotCapturable)
	}
	switch {
	case fe.GeneratedFrom != "":
		// sourceFilePattern copies the file raw: a plain capture.
		in2 := in
		item := in.Item
		extra := *fe
		extra.Source = fe.GeneratedFrom
		item.FileExtra = &extra
		in2.Item = item
		return preparePlain(in2, dest)
	case fe.TemplateSource != "":
		src, err := os.ReadFile(fe.TemplateSource)
		if err != nil {
			return nil, fmt.Errorf("reading template %s: %w", fe.TemplateSource, err)
		}
		data := templateData(in.Context, fe.Vars)
		r, patched, err := patchTemplate(in, fe.TemplateSource, string(src), config.FuncMapWithFacts(in.Context.Profiles, in.Context.Facts), data, dest)
		if err != nil || patched == "" {
			return r, err
		}
		r.Changes = []Change{{Path: fe.TemplateSource, Old: src, New: []byte(patched)}}
		return r, nil
	default:
		return prepareGeneratorTemplate(in, dest)
	}
}

// prepareGeneratorTemplate patches spec.generator.template in the manifest.
func prepareGeneratorTemplate(in Input, dest []byte) (*Result, error) {
	fe := in.Item.FileExtra
	manifest := in.Resource.GetOrigin().File
	raw, err := os.ReadFile(manifest)
	if err != nil {
		return nil, fmt.Errorf("reading manifest %s: %w", manifest, err)
	}
	r := &Result{ID: in.ID, Mode: ModeTemplate}
	node, err := generatorTemplateNode(raw)
	if err != nil {
		r.Manual = append(r.Manual, fmt.Sprintf("%s: %v; update the generator template by hand", manifest, err))
		return r, nil
	}
	items, err := listAt(in.Context.Values, fe.GeneratorKey)
	if err != nil || fe.GeneratorIndex >= len(items) {
		return nil, fmt.Errorf("%s: generator values %s[%d] not found", in.ID, fe.GeneratorKey, fe.GeneratorIndex)
	}
	data := map[string]any{
		"Item": items[fe.GeneratorIndex], "Index": fe.GeneratorIndex,
		"Values": in.Context.Values, "Env": in.Context.Env, "OS": in.Context.OS,
		"Facts": in.Context.Facts, "Profile": in.Context.Profile, "Profiles": in.Context.Profiles,
	}
	dir := filepath.Dir(manifest)
	funcs := config.FuncMapWithFacts(in.Context.Profiles, in.Context.Facts)
	funcs["readFile"] = func(p string) (string, error) {
		if !filepath.IsAbs(p) {
			p = filepath.Join(dir, p)
		}
		b, err := os.ReadFile(p)
		return string(b), err
	}
	name := fmt.Sprintf("%s (generator.template)", manifest)
	res, patched, err := patchTemplate(in, name, node.Value, funcs, data, dest)
	if err != nil || patched == "" {
		return res, err
	}
	newRaw, err := replaceBlockScalar(raw, node, patched)
	if err != nil {
		res.Manual = append(res.Manual, fmt.Sprintf("%s:%d: %v; update the generator template by hand", manifest, node.Line, err))
		return res, nil
	}
	res.Changes = []Change{{Path: manifest, Old: raw, New: newRaw}}
	return res, nil
}

// patchTemplate maps the rendered output back to src and patches the hunks
// that only touch literal text. It returns the patched template ("" when
// nothing can be written) and reports the other hunks as manual changes.
func patchTemplate(in Input, name, src string, funcs template.FuncMap, data any, dest []byte) (*Result, string, error) {
	r := &Result{ID: in.ID, Mode: ModeTemplate}
	rendered, err := tmplmap.Render(name, src, funcs, data)
	if err != nil {
		return nil, "", err
	}
	desired, warnings, err := keepSourceRegions(dest, []byte(rendered.Output), in.Markers)
	if err != nil {
		return nil, "", err
	}
	r.Notes = warnings
	if string(desired) == rendered.Output {
		return r, "", nil
	}

	a := strings.SplitAfter(rendered.Output, "\n")
	b := strings.SplitAfter(string(desired), "\n")
	offsets := make([]int, len(a)+1)
	for i, l := range a {
		offsets[i+1] = offsets[i] + len(l)
	}
	type patch struct {
		start, end int
		text       string
	}
	var patches []patch
	var autoOps []difflib.OpCode
	hunks := 0
	for _, op := range splitReplaces(difflib.NewMatcherWithJunk(a, b, false, nil).GetOpCodes()) {
		if op.Tag == 'e' {
			continue
		}
		hunks++
		x, y := offsets[op.I1], offsets[op.I2]
		text := strings.Join(b[op.J1:op.J2], "")
		if seg, ok := textSegmentFor(rendered, x, y); ok {
			patches = append(patches, patch{seg.SrcPos + x - seg.OutStart, seg.SrcPos + y - seg.OutStart, text})
			autoOps = append(autoOps, op)
			continue
		}
		r.Manual = append(r.Manual, manualHint(in, name, rendered, x, y))
	}

	if len(patches) == 0 {
		r.Notes = append(r.Notes, fmt.Sprintf("%d hunk(s): 0 patched, %d need a manual change", hunks, len(r.Manual)))
		return r, "", nil
	}
	slices.SortFunc(patches, func(p, q patch) int { return q.start - p.start })
	patched := src
	for _, p := range patches {
		patched = patched[:p.start] + p.text + patched[p.end:]
	}

	// Safety net: the patched template must render the old output with
	// exactly the auto hunks applied.
	expected := applyOps(a, b, autoOps)
	t, err := template.New(name).Funcs(funcs).Parse(patched)
	var out strings.Builder
	if err == nil {
		err = t.Execute(&out, data)
	}
	if err != nil || out.String() != expected {
		r.Manual = append(r.Manual, fmt.Sprintf("%s: the automatic patch did not render as expected; change it by hand", name))
		return r, "", nil
	}
	summary := fmt.Sprintf("%d hunk(s): %d patched in %s", hunks, len(patches), name)
	if len(r.Manual) > 0 {
		summary += fmt.Sprintf(", %d need a manual change", len(r.Manual))
	}
	r.Notes = append(r.Notes, summary)
	return r, patched, nil
}

// textSegmentFor returns the literal text segment that fully contains the
// output range [x,y) (or the insertion point when x == y).
func textSegmentFor(r *tmplmap.Rendered, x, y int) (tmplmap.Segment, bool) {
	segs := r.SegmentsIn(x, y)
	if x == y {
		for _, s := range segs {
			if s.Kind == tmplmap.Text {
				return s, true
			}
		}
		// Insertion at the very end of output after an action, or into
		// empty output: not mappable.
		return tmplmap.Segment{}, false
	}
	if len(segs) == 1 && segs[0].Kind == tmplmap.Text && x >= segs[0].OutStart && y <= segs[0].OutEnd {
		return segs[0], true
	}
	return tmplmap.Segment{}, false
}

// manualHint describes a hunk produced by template actions.
func manualHint(in Input, name string, r *tmplmap.Rendered, x, y int) string {
	var parts []string
	for _, s := range r.SegmentsIn(x, max(y, x+1)) {
		if s.Kind != tmplmap.Action {
			continue
		}
		msg := fmt.Sprintf("%s:%d: %s", name, s.Line, s.Source)
		if key := tmplmap.ValuesKey(s.Source); key != "" {
			msg += fmt.Sprintf(" (value comes from values.yaml key %s%s)", key, valuesLine(in.ValuesFile, key))
		}
		parts = append(parts, msg)
	}
	if len(parts) == 0 {
		return fmt.Sprintf("%s: a change spans several template parts; change it by hand", name)
	}
	return strings.Join(parts, "; ")
}

// valuesLine returns " at file:line" for the last segment of a dotted key.
func valuesLine(file, key string) string {
	if file == "" {
		return ""
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	last := key[strings.LastIndex(key, ".")+1:]
	re := regexp.MustCompile(`^\s*` + regexp.QuoteMeta(last) + `\s*:`)
	for i, l := range strings.Split(string(data), "\n") {
		if re.MatchString(l) {
			return fmt.Sprintf(" at %s:%d", file, i+1)
		}
	}
	return ""
}

// splitReplaces turns a replace of n lines by n lines into n one-line
// replaces, so a literal line next to a changed value is still patched.
func splitReplaces(ops []difflib.OpCode) []difflib.OpCode {
	var out []difflib.OpCode
	for _, op := range ops {
		if op.Tag != 'r' || op.I2-op.I1 != op.J2-op.J1 {
			out = append(out, op)
			continue
		}
		for k := 0; k < op.I2-op.I1; k++ {
			out = append(out, difflib.OpCode{Tag: 'r', I1: op.I1 + k, I2: op.I1 + k + 1, J1: op.J1 + k, J2: op.J1 + k + 1})
		}
	}
	return out
}

// applyOps applies the chosen opcodes of a→b to a.
func applyOps(a, b []string, ops []difflib.OpCode) string {
	var out strings.Builder
	i := 0
	for _, op := range ops {
		out.WriteString(strings.Join(a[i:op.I1], ""))
		out.WriteString(strings.Join(b[op.J1:op.J2], ""))
		i = op.I2
	}
	out.WriteString(strings.Join(a[i:], ""))
	return out.String()
}

// templateData mirrors the data the loader renders sourceFile templates with.
func templateData(ctx *config.TemplateContext, vars map[string]any) map[string]any {
	d := map[string]any{
		"Values": ctx.Values, "Env": ctx.Env, "OS": ctx.OS, "Namespace": ctx.Namespace,
		"Facts": ctx.Facts, "Profile": ctx.Profile, "Profiles": ctx.Profiles,
	}
	if len(vars) > 0 {
		d["Vars"] = vars
	}
	return d
}

// generatorTemplateNode finds spec.generator.template in the raw manifest.
func generatorTemplateNode(raw []byte) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil || len(doc.Content) == 0 {
		return nil, fmt.Errorf("manifest is not plain YAML before rendering")
	}
	n := mapValue(mapValue(mapValue(doc.Content[0], "spec"), "generator"), "template")
	if n == nil {
		return nil, fmt.Errorf("no spec.generator.template")
	}
	return n, nil
}

// listAt resolves a dotted key in values to a list.
func listAt(values map[string]any, key string) ([]any, error) {
	var cur any = values
	for part := range strings.SplitSeq(key, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s: not a map", key)
		}
		cur = m[part]
	}
	list, ok := cur.([]any)
	if !ok {
		return nil, fmt.Errorf("%s: not a list", key)
	}
	return list, nil
}
