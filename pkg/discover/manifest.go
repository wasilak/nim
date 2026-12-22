package discover

import (
	"bytes"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
	"gopkg.in/yaml.v3"
)

// specBuilders turn discovered items into the spec of a manifest, per kind.
// A kind without a builder cannot be written as YAML.
var specBuilders = map[string]func(items []provider.DiscoveredItem, home string) map[string]any{
	resource.KindHomeBrewPackages:  listSpec("formulae", "name"),
	resource.KindHomeBrewCasks:     listSpec("casks", "name"),
	resource.KindHomeBrewTaps:      listSpec("taps", "name"),
	resource.KindNpmPackages:       listSpec("packages", "name"),
	resource.KindCargoPackages:     listSpec("packages", "name"),
	resource.KindGoPackages:        listSpec("packages", "module"),
	resource.KindUvTools:           listSpec("tools", "name"),
	resource.KindHerdrPlugins:      listSpec("plugins", "source"),
	resource.KindHerdrIntegrations: listSpec("integrations", "target"),
	resource.KindAppStoreApps: func(items []provider.DiscoveredItem, _ string) map[string]any {
		var apps []map[string]any
		for _, it := range items {
			id, err := strconv.Atoi(it.Name)
			if err != nil {
				continue
			}
			app := map[string]any{"id": id}
			if it.Detail != "" {
				app["name"] = it.Detail
			}
			apps = append(apps, app)
		}
		return map[string]any{"apps": apps}
	},
	resource.KindGitRepositories: func(items []provider.DiscoveredItem, home string) map[string]any {
		var repos []map[string]any
		for _, it := range items {
			repos = append(repos, map[string]any{"url": it.Detail, "path": TildePath(it.Name, home)})
		}
		return map[string]any{"repos": repos}
	},
	resource.KindEditorExtensions: func(items []provider.DiscoveredItem, _ string) map[string]any {
		var editors []string
		var exts []map[string]any
		seen := map[string]bool{}
		for _, it := range items {
			ed, id, _ := strings.Cut(it.Name, ":")
			if !slices.Contains(editors, ed) {
				editors = append(editors, ed)
			}
			if !seen[id] {
				seen[id] = true
				exts = append(exts, map[string]any{"id": id})
			}
		}
		return map[string]any{"editors": editors, "extensions": exts}
	},
	resource.KindManagedFile: func(items []provider.DiscoveredItem, home string) map[string]any {
		var files []map[string]any
		for _, it := range items {
			files = append(files, map[string]any{
				"destination": TildePath(it.Name, home),
				"sourceFile":  "files/" + RelativeToHome(it.Name, home),
			})
		}
		return map[string]any{"files": files}
	},
}

// RegisterSpecBuilder adds YAML support for a kind (used by new kinds).
func RegisterSpecBuilder(kind string, fn func(items []provider.DiscoveredItem, home string) map[string]any) {
	specBuilders[kind] = fn
}

// listSpec builds {field: [{key: name}, ...]}.
func listSpec(field, key string) func([]provider.DiscoveredItem, string) map[string]any {
	return func(items []provider.DiscoveredItem, _ string) map[string]any {
		list := make([]map[string]any, 0, len(items))
		for _, it := range items {
			list = append(list, map[string]any{key: it.Name})
		}
		return map[string]any{field: list}
	}
}

// CanWrite reports whether kind has a YAML builder.
func CanWrite(kind string) bool {
	_, ok := specBuilders[kind]
	return ok
}

// ManifestName is the metadata.name used for discovered resources.
func ManifestName(kind string) string { return "discovered-" + strings.ToLower(kind) }

// Header describes where and when a manifest was discovered.
type Header struct {
	Hostname string
	Profile  string
	Time     time.Time
}

// Manifest renders one resource of kind holding items, sorted by name.
func Manifest(kind string, items []provider.DiscoveredItem, home string, h Header) ([]byte, error) {
	build, ok := specBuilders[kind]
	if !ok {
		return nil, fmt.Errorf("%s: writing manifests is not supported", kind)
	}
	sorted := slices.Clone(items)
	slices.SortFunc(sorted, func(a, b provider.DiscoveredItem) int { return strings.Compare(a.Name, b.Name) })

	doc := map[string]any{
		"apiVersion": resource.SupportedAPIVersion,
		"kind":       kind,
		"metadata":   map[string]any{"name": ManifestName(kind)},
		"spec":       build(sorted, home),
	}
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "# Discovered by nim discover on %s at %s", h.Hostname, h.Time.Format(time.RFC3339))
	if h.Profile != "" {
		fmt.Fprintf(&buf, " (profile: %s)", h.Profile)
	}
	buf.WriteString("\n")
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(orderedDoc(doc)); err != nil {
		return nil, fmt.Errorf("encoding %s manifest: %w", kind, err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("encoding %s manifest: %w", kind, err)
	}
	return buf.Bytes(), nil
}

// orderedDoc keeps apiVersion, kind, metadata, spec in that order.
func orderedDoc(doc map[string]any) *yaml.Node {
	n := &yaml.Node{Kind: yaml.MappingNode}
	for _, k := range []string{"apiVersion", "kind", "metadata", "spec"} {
		var v yaml.Node
		if err := v.Encode(doc[k]); err != nil {
			continue
		}
		n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: k}, &v)
	}
	return n
}

// RelativeToHome returns path relative to home (or the path without its
// leading slash when outside home).
func RelativeToHome(path, home string) string {
	if rel, err := filepath.Rel(home, path); err == nil && !strings.HasPrefix(rel, "..") {
		return rel
	}
	return strings.TrimPrefix(path, "/")
}

// TildePath replaces the home prefix with ~.
func TildePath(path, home string) string {
	if home != "" && strings.HasPrefix(path, home+"/") {
		return "~" + strings.TrimPrefix(path, home)
	}
	return path
}
