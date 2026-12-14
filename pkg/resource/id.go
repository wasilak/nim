package resource

import (
	"fmt"
	"strings"
)

// ResourceID represents a parsed resource identifier.
// Expected forms:
//
//	Kind
//	Kind/Group
//	Kind/Group[Item]
//
// Optionally a namespace may be included as namespace/Kind/Group[Item].
// Resources of a module carry a "module.<name>." chain before the kind:
// module.team.module.git.Kind/Group[Item]. The internal form
// Kind/team.git::Group is accepted too.
type ResourceID struct {
	Namespace string
	// Module is the dot-joined module path ("team.git"); empty for the root.
	Module string
	Kind   string
	// Group is the internal group key (see GroupKey), so a module resource
	// has Group "team.git::tools".
	Group string
	Item  string
}

// ParseResourceID parses an ID in the canonical forms described above.
// Returns an error for invalid formats. Parsing is strict and deterministic.
func ParseResourceID(id string) (ResourceID, error) {
	var rid ResourceID
	id = strings.TrimSpace(id)
	if id == "" {
		return rid, fmt.Errorf("empty id")
	}

	// Extract the item part FIRST so that slashes inside [...] (e.g. tap names
	// like "tapowner/homebrew-tap") don't interfere with path splitting.
	if idx := strings.IndexByte(id, '['); idx >= 0 {
		if !strings.HasSuffix(id, "]") {
			return rid, fmt.Errorf("unclosed '[' in id: %s", id)
		}
		rid.Item = id[idx+1 : len(id)-1]
		id = id[:idx]
	}

	// Parse the path prefix: Kind | Kind/Group | namespace/Kind/Group
	parts := strings.SplitN(id, "/", 3)
	switch len(parts) {
	case 1:
		rid.Kind = parts[0]
	case 2:
		rid.Kind, rid.Group = parts[0], parts[1]
	case 3:
		rid.Namespace, rid.Kind, rid.Group = parts[0], parts[1], parts[2]
	}

	modulePath, kind, err := splitModuleChain(rid.Kind)
	if err != nil {
		return rid, err
	}
	if modulePath != "" {
		if strings.Contains(rid.Group, ModuleSep) {
			return rid, fmt.Errorf("id %q: module chain and %q in the group are both set", id, ModuleSep)
		}
		rid.Module, rid.Kind = modulePath, kind
		if rid.Group != "" {
			rid.Group = GroupKey(modulePath, rid.Group)
		}
	} else if rid.Group != "" {
		rid.Module, _ = SplitGroupKey(rid.Group)
	}

	if rid.Kind == "" {
		return rid, fmt.Errorf("empty kind in id")
	}

	return rid, nil
}
