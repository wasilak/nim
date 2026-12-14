package resource

import (
	"fmt"
	"regexp"
	"strings"
)

// ModuleSep separates the module path from the group name in an internal
// group key: "team.git::gitconfig". Root groups have no prefix.
const ModuleSep = "::"

// modulePrefix starts every module hop in a user-facing address:
// module.team.module.git.Kind/group[item].
const modulePrefix = "module"

// ModuleNameRe is the pattern a module name (metadata.name of a Module) must match.
var ModuleNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// GroupKey returns the internal group key for a group in a module.
// modulePath is dot-joined ("team.git"); an empty path means the root
// module and returns group unchanged.
func GroupKey(modulePath, group string) string {
	if modulePath == "" {
		return group
	}
	return modulePath + ModuleSep + group
}

// SplitGroupKey is the inverse of GroupKey. A key without "::" belongs to the
// root module (empty modulePath).
func SplitGroupKey(key string) (modulePath, group string) {
	if i := strings.Index(key, ModuleSep); i >= 0 {
		return key[:i], key[i+len(ModuleSep):]
	}
	return "", key
}

// DisplayGroup returns a group key for a table column: the group name, then
// the module in parentheses for a group in a module ("gitconfig (module.team)").
// The internal "<module>::<group>" key stays out of the output.
func DisplayGroup(groupKey string) string {
	modulePath, group := SplitGroupKey(groupKey)
	if modulePath == "" {
		return group
	}
	return group + " (module." + strings.ReplaceAll(modulePath, ".", ".module.") + ")"
}

// FormatAddress returns the user-facing address of a group or item.
// groupKey is the internal key (see GroupKey); item is optional.
// Root: "Kind/group[item]". Module: "module.team.module.git.Kind/group[item]".
func FormatAddress(kind, groupKey, item string) string {
	modulePath, group := SplitGroupKey(groupKey)
	var b strings.Builder
	if modulePath != "" {
		for _, name := range strings.Split(modulePath, ".") {
			b.WriteString(modulePrefix + "." + name + ".")
		}
	}
	b.WriteString(kind)
	if group != "" {
		b.WriteString("/" + group)
	}
	if item != "" {
		b.WriteString("[" + item + "]")
	}
	return b.String()
}

// SplitModuleChain strips a leading "module.<name>" chain from s. It returns
// the dot-joined module path and what follows the chain ("" when s is only a
// chain, as in the target "module.certs"). s without the prefix is returned
// unchanged with an empty path.
func SplitModuleChain(s string) (modulePath, rest string, err error) {
	if !strings.HasPrefix(s, modulePrefix+".") {
		return "", s, nil
	}
	tokens := strings.Split(s, ".")
	var names []string
	for len(tokens) > 0 && tokens[0] == modulePrefix {
		if len(tokens) < 2 {
			return "", "", fmt.Errorf("module address %q: expected module.<name>", s)
		}
		if !ModuleNameRe.MatchString(tokens[1]) {
			return "", "", fmt.Errorf("module address %q: invalid module name %q (want %s)", s, tokens[1], ModuleNameRe)
		}
		names = append(names, tokens[1])
		tokens = tokens[2:]
	}
	if len(tokens) > 1 {
		return "", "", fmt.Errorf("module address %q: expected a single kind after the module chain", s)
	}
	return strings.Join(names, "."), strings.Join(tokens, "."), nil
}

// splitModuleChain strips a leading "module.<name>." chain from the kind
// part of an address and requires a kind after it.
func splitModuleChain(kindPart string) (modulePath, kind string, err error) {
	modulePath, kind, err = SplitModuleChain(kindPart)
	if err == nil && modulePath != "" && kind == "" {
		err = fmt.Errorf("module address %q: expected module.<name>.<Kind>", kindPart)
	}
	return modulePath, kind, err
}
