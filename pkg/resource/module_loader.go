package resource

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/wasilak/nim/pkg/config"
)

// maxModuleDepth is the longest chain of nested modules.
const maxModuleDepth = 5

// ModuleResolver turns a git module source into a local directory.
type ModuleResolver interface {
	// ResolveGit returns the directory of the module at modulePath ("team.git")
	// for source ("git::<url>//<subdir>") and ref.
	ResolveGit(modulePath, source, ref string) (dir string, err error)
}

// SetModuleResolver sets how git:: module sources are fetched. Without one,
// a git module is an error.
func (l *Loader) SetModuleResolver(r ModuleResolver) { l.resolver = r }

// SetModuleReplace sets local directories that replace modules, by module
// path ("corp-certs", "team.git"). A replaced module is loaded from its
// directory: its source is not read, fetched or pinned.
func (l *Loader) SetModuleReplace(replace map[string]string) { l.replace = replace }

// expandState collects the result of a module expansion.
type expandState struct {
	errs    []error
	fileFor map[string]string // resource name -> file; nil when not wanted
}

// moduleLevel describes the module whose resources are being scoped.
type moduleLevel struct {
	path string   // dot-joined module path; "" for the root
	dirs []string // absolute directories on the current chain, root first
	ns   string   // metadata.namespace of the declaring Module resource
	when any      // metadata.when of the declaring Module resource
}

// rootLevel is the level of the loader's own directory.
func (l *Loader) rootLevel() moduleLevel {
	abs, err := filepath.Abs(l.dotfilesPath)
	if err != nil {
		abs = l.dotfilesPath
	}
	return moduleLevel{dirs: []string{abs}}
}

// expand scopes the resources of one module to lv and appends the resources
// of every Module they declare, recursively. Module resources stay in the
// result; they have no provider.
func (l *Loader) expand(own []Resource, lv moduleLevel, st *expandState) []Resource {
	var out []Resource
	for _, r := range own {
		rawName := r.GetMetadata().Name
		if lv.path != "" {
			scopeToModule(r, lv)
			if st.fileFor != nil {
				st.fileFor[r.GetMetadata().Name] = r.GetOrigin().File
			}
		}
		out = append(out, r)

		mod, ok := r.(*Module)
		if !ok {
			continue
		}
		children, err := l.loadChild(mod, rawName, lv, st)
		if err != nil {
			st.errs = append(st.errs, fmt.Errorf("module %q (%s): %w", rawName, mod.GetOrigin(), err))
			continue
		}
		out = append(out, children...)
	}
	return out
}

// loadChild loads the resources of the module declared by mod. rawName is the
// module's own name, before scoping.
func (l *Loader) loadChild(mod *Module, rawName string, lv moduleLevel, st *expandState) ([]Resource, error) {
	childPath := rawName
	if lv.path != "" {
		childPath = lv.path + "." + rawName
	}
	if depth := strings.Count(childPath, ".") + 1; depth > maxModuleDepth {
		return nil, fmt.Errorf("nesting is deeper than %d modules (%s)", maxModuleDepth, childPath)
	}

	var dir string
	if replacement, ok := l.replace[childPath]; ok {
		if !filepath.IsAbs(replacement) {
			return nil, fmt.Errorf("modules.replace %q: %q must be an absolute path", childPath, replacement)
		}
		dir, mod.ReplacedBy = filepath.Clean(replacement), filepath.Clean(replacement)
	} else {
		var err error
		if dir, err = l.moduleDir(mod.Spec.Source, mod.Spec.Ref, childPath); err != nil {
			return nil, err
		}
	}
	if slices.Contains(lv.dirs, dir) {
		return nil, fmt.Errorf("module cycle: %s", strings.Join(append(slices.Clone(lv.dirs), dir), " -> "))
	}
	if info, err := os.Stat(dir); err != nil {
		return nil, fmt.Errorf("source directory: %w", err)
	} else if !info.IsDir() {
		return nil, fmt.Errorf("source %s is not a directory", dir)
	}

	// Values: parent < module values.yaml (rendered with the parent context)
	// < spec.values of the Module manifest.
	parentCtx := l.engine.Context()
	own, err := l.engine.RenderValuesFile(filepath.Join(dir, "values.yaml"))
	if err != nil {
		return nil, err
	}
	childCtx := parentCtx.Clone()
	childCtx.Values = config.MergeValues(config.MergeValues(parentCtx.Values, own), mod.Spec.Values)

	child := &Loader{dotfilesPath: dir, engine: config.NewTemplateEngine(childCtx), resolver: l.resolver, replace: l.replace}
	loaded, _, errs := child.loadOwnWithFiles()
	st.errs = append(st.errs, errs...)

	meta := mod.GetMetadata() // already scoped when the Module itself is nested
	return child.expand(loaded, moduleLevel{
		path: childPath,
		dirs: append(slices.Clone(lv.dirs), dir),
		ns:   meta.Namespace,
		when: meta.When,
	}, st), nil
}

// moduleDir resolves a module source to an absolute directory. A relative
// path starts at the root directory of the declaring module. A git source
// goes through the module resolver.
func (l *Loader) moduleDir(source, ref, modulePath string) (string, error) {
	switch {
	case strings.HasPrefix(source, ModuleSourcePathPrefix):
		dir := absPath(expandTilde(strings.TrimPrefix(source, ModuleSourcePathPrefix)), l.dotfilesPath)
		abs, err := filepath.Abs(dir)
		if err != nil {
			return "", fmt.Errorf("source %q: %w", source, err)
		}
		return abs, nil
	case strings.HasPrefix(source, ModuleSourceGitPrefix):
		if l.resolver == nil {
			return "", fmt.Errorf("git module sources are not available here (source %q)", source)
		}
		dir, err := l.resolver.ResolveGit(modulePath, source, ref)
		if err != nil {
			return "", err
		}
		return filepath.Abs(dir)
	}
	return "", fmt.Errorf("unknown module source %q", source)
}

// scopeToModule renames a resource of a module and fixes what refers to
// module-local names: the name becomes "<path>::<name>", dependsOn and notify
// entries get the same prefix, and namespace and when are inherited from the
// Module that declared the module.
func scopeToModule(r Resource, lv moduleLevel) {
	holder, ok := r.(interface{ metadataPtr() *Metadata })
	if !ok {
		return
	}
	m := holder.metadataPtr()
	m.Name = GroupKey(lv.path, m.Name)

	if m.Namespace == "" && lv.ns != "" {
		m.Namespace = lv.ns
		_ = r.CompileNamespace() // lv.ns compiled when the Module loaded
	}
	switch {
	case lv.when == nil:
	case m.When == nil:
		m.When = lv.when
	default:
		m.When = map[string]any{"all": []any{lv.when, m.When}}
	}

	for i, dep := range m.DependsOn {
		m.DependsOn[i] = scopeAddress(dep, lv.path)
	}
	prefix := lv.path + ModuleSep
	if h, ok := r.(*Handler); ok {
		prefixNames(h.Spec.DependsOn, prefix)
	}
	prefixNotify(reflect.ValueOf(r), prefix)
}

// scopeAddress adds the module path to the group of a dependsOn address.
// Addresses that already name a module, and bare kinds, stay as they are.
func scopeAddress(addr, modulePath string) string {
	rid, err := ParseResourceID(addr)
	if err != nil || rid.Module != "" || rid.Group == "" {
		return addr
	}
	return FormatAddress(rid.Kind, GroupKey(modulePath, rid.Group), rid.Item)
}

// prefixNames prefixes handler names that do not name a module yet.
func prefixNames(names []string, prefix string) {
	for i, n := range names {
		if !strings.Contains(n, ModuleSep) {
			names[i] = prefix + n
		}
	}
}

// prefixNotify prefixes every exported Notify []string field below v: the
// metadata and each item-level notify list, whatever the kind.
func prefixNotify(v reflect.Value, prefix string) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			prefixNotify(v.Elem(), prefix)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			prefixNotify(v.Index(i), prefix)
		}
	case reflect.Struct:
		t := v.Type()
		for i := 0; i < v.NumField(); i++ {
			f := t.Field(i)
			if !f.IsExported() {
				continue
			}
			fv := v.Field(i)
			if f.Name == "Notify" {
				if names, ok := fv.Interface().([]string); ok {
					prefixNames(names, prefix)
				}
				continue
			}
			if k := fv.Kind(); k == reflect.Struct || k == reflect.Pointer || k == reflect.Slice {
				prefixNotify(fv, prefix)
			}
		}
	}
}
