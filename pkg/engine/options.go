package engine

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/wasilak/nim/pkg/resource"
)

// PlanOptions contains options for the Plan operation.
type PlanOptions struct {
	Targets   []string
	ShowDiff  bool   // Show file/package diffs (unified, syntax-highlighted)
	Namespace string // Active namespace for filtering resources (empty = "default")
}

// TargetMatch represents a parsed target expression. A field may be a
// /pattern/ regex; in that case re is non-nil and the literal fields are empty.
type TargetMatch struct {
	// Module is the dot-joined module path of a module target
	// ("certs", "team.git"). Without Group it also selects nested modules.
	Module string
	Kind   string
	Group  string
	Item   string
	// re is set when the raw target was wrapped in /…/ — it is matched
	// case-insensitively against the full address ("Kind/Group[Item]", module.<name>.Kind/Group[Item] in a module).
	re *regexp.Regexp
}

// IsRegex reports whether this target uses regex matching.
func (t TargetMatch) IsRegex() bool { return t.re != nil }

// ParseTargets converts raw target strings into TargetMatch structs.
// Supports:
//   - /pattern/ — case-insensitive regex matched against "Kind/Group[Item]"
//     (module.<name>.Kind/Group[Item] for module resources)
//   - Kind, Kind/Group, Kind/Group[Item] — exact (case-insensitive) literal match
//   - module.<name>, module.<name>.Kind/Group[Item] — resources of a module;
//     without a group, nested modules are included
func ParseTargets(targets []string) ([]TargetMatch, error) {
	var out []TargetMatch
	for _, raw := range targets {
		raw = strings.TrimSpace(raw)

		// /pattern/ syntax: compile as case-insensitive regex.
		if len(raw) >= 2 && raw[0] == '/' && raw[len(raw)-1] == '/' {
			pattern := raw[1 : len(raw)-1]
			re, err := regexp.Compile("(?i)" + pattern)
			if err != nil {
				return nil, fmt.Errorf("invalid regex target %q: %w", raw, err)
			}
			out = append(out, TargetMatch{re: re})
			continue
		}

		t := strings.ReplaceAll(raw, "\\", "/")
		tm := TargetMatch{}
		// module.<name>[.module.<name>...] prefix: strip it, keep the rest.
		if strings.HasPrefix(t, "module.") {
			head := t
			if i := strings.IndexAny(t, "/["); i >= 0 {
				head = t[:i]
			}
			path, rest, err := resource.SplitModuleChain(head)
			if err != nil {
				return nil, fmt.Errorf("invalid target %q: %w", raw, err)
			}
			tm.Module = path
			t = rest + t[len(head):]
		}
		// Handle bracketed item notation: Kind/Group[Item]
		bracketStart := strings.LastIndex(t, "[")
		bracketEnd := strings.LastIndex(t, "]")
		if bracketStart != -1 && bracketEnd != -1 && bracketEnd == len(t)-1 && bracketStart < bracketEnd {
			prefix := t[:bracketStart]
			tm.Item = t[bracketStart+1 : bracketEnd]
			parts := strings.SplitN(prefix, "/", 2)
			if len(parts) >= 1 {
				tm.Kind = parts[0]
			}
			if len(parts) == 2 {
				tm.Group = parts[1]
			}
		} else {
			// No brackets - support legacy Kind/Group/Item or shorter
			parts := strings.SplitN(t, "/", 3)
			if len(parts) >= 1 {
				tm.Kind = parts[0]
			}
			if len(parts) >= 2 {
				tm.Group = parts[1]
			}
			if len(parts) == 3 {
				tm.Item = parts[2]
			}
		}
		out = append(out, tm)
	}
	return out, nil
}

// MatchesGroup reports whether the group (internal group key, so a module
// group is "certs::tools") satisfies the kind, module and group of this
// target. Items are not looked at.
func (t TargetMatch) MatchesGroup(kind, group string) bool {
	if t.re != nil {
		return t.re.MatchString(resource.FormatAddress(kind, group, ""))
	}
	if t.Kind != "" && !strings.EqualFold(t.Kind, kind) {
		return false
	}
	modulePath, name := resource.SplitGroupKey(group)
	switch {
	case t.Module != "" && t.Group == "":
		return modulePath == t.Module || strings.HasPrefix(modulePath, t.Module+".")
	case t.Module != "":
		return modulePath == t.Module && strings.EqualFold(t.Group, name)
	case t.Group != "":
		return strings.EqualFold(t.Group, group)
	}
	return true
}

// Matches returns true if the given kind/group/item satisfies this target.
// For regex targets the check is against the full address, "Kind/Group[Item]"
// ("Kind/Group" when item is empty); module groups use the
// module.<name>.Kind/Group form.
func (t TargetMatch) Matches(kind, group, item string) bool {
	if t.re != nil {
		return t.re.MatchString(resource.FormatAddress(kind, group, item))
	}
	if !t.MatchesGroup(kind, group) {
		return false
	}
	return t.Item == "" || strings.EqualFold(t.Item, item)
}

// Note: no alias normalization is performed. Users must specify canonical
// Kind names (case-insensitive). Aliases like "npm" are not supported.
