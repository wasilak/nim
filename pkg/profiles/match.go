package profiles

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/wasilak/nim/pkg/facts"
)

// Match evaluates a condition tree against facts.
//
// A condition is a map. The keys all, any and not combine conditions:
//
//	all: [cond, ...]   every condition matches
//	any: [cond, ...]   at least one matches
//	not: cond          the condition does not match
//
// Any other key is a fact path (os.name, mdm.enrolled, custom.team) with a
// value matcher; several fact keys in one map must all match. Value matchers:
//
//	exact value        string, number or bool equality
//	"/regex/"          the fact (as text) matches the regex
//	[a, b, ...]        any of the matchers
//	{exists: true}     the fact is present (false: absent)
//	{not: matcher}     the matcher does not match
//
// A missing fact never equals a value.
func Match(cond any, fs facts.Facts) (bool, error) {
	m, ok := cond.(map[string]any)
	if !ok {
		return false, fmt.Errorf("condition must be a map, got %T", cond)
	}
	if len(m) == 0 {
		return false, fmt.Errorf("empty condition")
	}
	for _, key := range sortedKeys(m) {
		v := m[key]
		var ok bool
		var err error
		switch key {
		case "all", "any":
			list, isList := v.([]any)
			if !isList {
				return false, fmt.Errorf("%s: expected a list", key)
			}
			ok, err = matchList(key, list, fs)
		case "not":
			ok, err = Match(v, fs)
			ok = !ok
		default:
			fact, present := fs.Get(key)
			ok, err = matchValue(v, fact, present)
			if err != nil {
				err = fmt.Errorf("%s: %w", key, err)
			}
		}
		if err != nil {
			return false, err
		}
		if !ok {
			return false, nil
		}
	}
	return true, nil
}

// matchList evaluates all/any. Every element is evaluated so errors (bad
// regex) surface even when the result is already known.
func matchList(op string, list []any, fs facts.Facts) (bool, error) {
	if len(list) == 0 {
		return false, fmt.Errorf("%s: empty list", op)
	}
	matched := 0
	for _, c := range list {
		ok, err := Match(c, fs)
		if err != nil {
			return false, err
		}
		if ok {
			matched++
		}
	}
	if op == "all" {
		return matched == len(list), nil
	}
	return matched > 0, nil
}

// matchValue applies a value matcher to one fact.
func matchValue(matcher, fact any, present bool) (bool, error) {
	switch m := matcher.(type) {
	case []any:
		if len(m) == 0 {
			return false, fmt.Errorf("empty list")
		}
		matched := false
		for _, sub := range m {
			ok, err := matchValue(sub, fact, present)
			if err != nil {
				return false, err
			}
			matched = matched || ok
		}
		return matched, nil
	case map[string]any:
		if len(m) != 1 {
			return false, fmt.Errorf("matcher map must have exactly one key (exists or not)")
		}
		if v, ok := m["exists"]; ok {
			want, isBool := v.(bool)
			if !isBool {
				return false, fmt.Errorf("exists: expected true or false")
			}
			return present == want, nil
		}
		if v, ok := m["not"]; ok {
			got, err := matchValue(v, fact, present)
			return !got, err
		}
		return false, fmt.Errorf("unknown matcher %v (use exists or not)", sortedKeys(m))
	case string:
		if len(m) >= 2 && strings.HasPrefix(m, "/") && strings.HasSuffix(m, "/") {
			re, err := regexp.Compile(m[1 : len(m)-1])
			if err != nil {
				return false, fmt.Errorf("invalid regex %s: %w", m, err)
			}
			return present && re.MatchString(fmt.Sprint(fact)), nil
		}
		return present && fmt.Sprint(fact) == m, nil
	case nil:
		return false, fmt.Errorf("missing value")
	default:
		return present && fmt.Sprint(fact) == fmt.Sprint(m), nil
	}
}

// Describe renders a condition compactly, e.g. `all(mdm.enrolled=true, mdm.server=/corp/)`.
func Describe(cond any) string {
	switch c := cond.(type) {
	case map[string]any:
		var parts []string
		for _, k := range sortedKeys(c) {
			switch k {
			case "all", "any":
				var sub []string
				if list, ok := c[k].([]any); ok {
					for _, e := range list {
						sub = append(sub, Describe(e))
					}
				}
				parts = append(parts, k+"("+strings.Join(sub, ", ")+")")
			case "not":
				parts = append(parts, "not("+Describe(c[k])+")")
			default:
				parts = append(parts, k+"="+describeValue(c[k]))
			}
		}
		return strings.Join(parts, ", ")
	default:
		return fmt.Sprint(cond)
	}
}

// Paths returns the fact paths a condition reads, sorted and without
// duplicates. It returns nothing for a condition that is not a map.
func Paths(cond any) []string {
	set := map[string]bool{}
	collectPaths(cond, set)
	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

func collectPaths(cond any, set map[string]bool) {
	m, ok := cond.(map[string]any)
	if !ok {
		return
	}
	for k, v := range m {
		switch k {
		case "all", "any":
			if list, ok := v.([]any); ok {
				for _, c := range list {
					collectPaths(c, set)
				}
			}
		case "not":
			collectPaths(v, set)
		default:
			set[k] = true
		}
	}
}

func describeValue(v any) string {
	switch m := v.(type) {
	case []any:
		var s []string
		for _, e := range m {
			s = append(s, describeValue(e))
		}
		return "[" + strings.Join(s, "|") + "]"
	case map[string]any:
		for _, k := range sortedKeys(m) {
			return k + ":" + describeValue(m[k])
		}
	}
	return fmt.Sprint(v)
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// Check validates a condition tree completely (Match stops at the first
// false key, so it can miss a bad regex further on).
func Check(cond any) error {
	m, ok := cond.(map[string]any)
	if !ok || len(m) == 0 {
		return fmt.Errorf("condition must be a non-empty map")
	}
	for _, key := range sortedKeys(m) {
		switch key {
		case "all", "any":
			list, ok := m[key].([]any)
			if !ok || len(list) == 0 {
				return fmt.Errorf("%s: expected a non-empty list", key)
			}
			for _, c := range list {
				if err := Check(c); err != nil {
					return err
				}
			}
		case "not":
			if err := Check(m[key]); err != nil {
				return err
			}
		default:
			// Run the matcher on both a present and an absent fact so every
			// branch (regex, exists, not) is parsed.
			if _, err := matchValue(m[key], "", true); err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
			if _, err := matchValue(m[key], nil, false); err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
		}
	}
	return nil
}
