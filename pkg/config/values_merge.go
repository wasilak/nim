package config

import "fmt"

// MergeValues returns a new map with override merged into base. Maps merge key
// by key, recursively; lists and scalars from override replace the base value.
// Neither input is modified, and the result shares no maps or lists with them.
func MergeValues(base, override map[string]any) map[string]any {
	out := make(map[string]any, len(base)+len(override))
	for k, v := range base {
		out[k] = deepCopyValue(v)
	}
	for k, v := range override {
		if om, ok := asStringMap(v); ok {
			if bm, ok := asStringMap(out[k]); ok {
				out[k] = MergeValues(bm, om)
				continue
			}
		}
		out[k] = deepCopyValue(v)
	}
	return out
}

// Clone returns a copy of the context for a child module. Values is deep
// copied, so a child cannot change the parent's values. Env, Facts and the
// profile fields are read-only after loading and stay shared.
func (c *TemplateContext) Clone() *TemplateContext {
	cp := *c
	cp.Values = MergeValues(c.Values, nil)
	return &cp
}

// asStringMap returns v as a map[string]any. yaml.v3 gives map[string]any for
// string keys but map[any]any when a key is not a string.
func asStringMap(v any) (map[string]any, bool) {
	switch m := v.(type) {
	case map[string]any:
		return m, true
	case map[any]any:
		out := make(map[string]any, len(m))
		for k, val := range m {
			out[fmt.Sprint(k)] = val
		}
		return out, true
	}
	return nil, false
}

// deepCopyValue copies maps and lists; scalars are returned as they are.
func deepCopyValue(v any) any {
	if m, ok := asStringMap(v); ok {
		out := make(map[string]any, len(m))
		for k, val := range m {
			out[k] = deepCopyValue(val)
		}
		return out
	}
	if l, ok := v.([]any); ok {
		out := make([]any, len(l))
		for i, val := range l {
			out[i] = deepCopyValue(val)
		}
		return out
	}
	return v
}
