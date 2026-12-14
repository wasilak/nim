package resource

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/wasilak/nim/pkg/config"
	"github.com/wasilak/nim/pkg/profiles"
)

// Loader handles loading resources from YAML files in the dotfiles directory.
type Loader struct {
	dotfilesPath string
	engine       *config.TemplateEngine
	resolver     ModuleResolver
	replace      map[string]string
}

// NewLoader creates a new resource loader.
func NewLoader(dotfilesPath string, ctx *config.TemplateContext) *Loader {
	return &Loader{
		dotfilesPath: dotfilesPath,
		engine:       config.NewTemplateEngine(ctx),
	}
}

// LoadResources recursively scans the dotfiles directory for YAML resource files
// and loads them into Resource objects. Modules declared by Module resources
// are loaded too (see module_loader.go); the first error stops the load.
func (l *Loader) LoadResources() ([]Resource, error) {
	own, err := l.loadOwn()
	if err != nil {
		return nil, err
	}
	st := &expandState{}
	out := l.expand(own, l.rootLevel(), st)
	if len(st.errs) > 0 {
		return nil, st.errs[0]
	}
	return out, nil
}

// loadOwn loads the resources of this directory only, without modules.
func (l *Loader) loadOwn() ([]Resource, error) {
	var resources []Resource

	// Only scan the 'resources' subdirectory inside the dotfilesPath. This
	// ensures generated files at the dotfiles root are ignored.
	resourcesRoot := filepath.Join(l.dotfilesPath, "resources")
	if _, err := os.Stat(resourcesRoot); os.IsNotExist(err) {
		// No resources directory -> nothing to load
		return resources, nil
	} else if err != nil {
		return nil, fmt.Errorf("failed to access resources directory: %w", err)
	}

	err := filepath.Walk(resourcesRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		// Skip directories
		if info.IsDir() {
			return nil
		}

		// Only process YAML files
		if !isYAMLFile(path) {
			return nil
		}

		// Skip values.yaml and config.yaml (tool-level configs)
		base := filepath.Base(path)
		if base == "values.yaml" || base == "config.yaml" {
			return nil
		}

		// Skip sample/example files
		if strings.HasPrefix(base, "sample") || strings.HasPrefix(base, "test-") {
			return nil
		}

		// Load and parse the resource file
		resource, err := l.loadResourceFile(path)
		if err != nil {
			return fmt.Errorf("failed to load %s: %w", path, err)
		}

		if resource != nil {
			resources = append(resources, resource)
		}

		return nil
	})

	if err != nil {
		return nil, fmt.Errorf("failed to walk resources directory: %w", err)
	}

	return resources, nil
}

// LoadResourcesWithFiles behaves like LoadResources but returns a map of resource
// name -> source file path and a slice of errors encountered while loading
// individual files. It attempts to continue loading other files even if some
// files fail to parse or validate. Modules declared by Module resources are
// loaded too; their resources are keyed by the prefixed name ("certs::tools").
func (l *Loader) LoadResourcesWithFiles() ([]Resource, map[string]string, []error) {
	own, fileFor, errs := l.loadOwnWithFiles()
	st := &expandState{errs: errs, fileFor: fileFor}
	out := l.expand(own, l.rootLevel(), st)
	return out, fileFor, st.errs
}

// loadOwnWithFiles is LoadResourcesWithFiles for this directory only.
func (l *Loader) loadOwnWithFiles() ([]Resource, map[string]string, []error) {
	var resources []Resource
	fileFor := make(map[string]string)
	var errs []error

	resourcesRoot := filepath.Join(l.dotfilesPath, "resources")
	if _, err := os.Stat(resourcesRoot); os.IsNotExist(err) {
		return resources, fileFor, nil
	} else if err != nil {
		return nil, fileFor, []error{fmt.Errorf("failed to access resources directory: %w", err)}
	}

	_ = filepath.Walk(resourcesRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			// record and continue
			errs = append(errs, err)
			return nil
		}
		if info.IsDir() {
			return nil
		}
		if !isYAMLFile(path) {
			return nil
		}

		// Skip values/config files
		base := filepath.Base(path)
		if base == "values.yaml" || base == "config.yaml" {
			return nil
		}

		resource, err := l.loadResourceFile(path)
		if err != nil {
			// capture error (includes parse/validation errors) and continue
			errs = append(errs, fmt.Errorf("%s: %w", path, err))
			return nil
		}
		if resource != nil {
			resources = append(resources, resource)
			fileFor[resource.GetMetadata().Name] = path
		}
		return nil
	})

	return resources, fileFor, errs
}

// loadResourceFile loads a single YAML resource file.
func (l *Loader) loadResourceFile(path string) (Resource, error) {
	// Read file
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read file: %w", err)
	}

	// Shield generator template fields from the first-pass resource-file render:
	// replace {{ .Item }}/{{ .Index }} expressions with placeholders so they survive
	// TemplateContext rendering, then restore originals after parsing.
	shielded, rawGenTmpls, err := shieldGeneratorTemplates(data)
	if err != nil {
		return nil, fmt.Errorf("failed to shield generator templates: %w", err)
	}

	// Render as template (second pass - uses full context including .Values)
	rendered, err := l.engine.RenderTemplate(path, string(shielded))
	if err != nil {
		return nil, fmt.Errorf("failed to render template: %w", err)
	}

	slog.Debug("rendered resource",
		"path", path,
		"content", rendered,
	)

	// Parse into resource
	resource, err := UnmarshalYAML([]byte(rendered))
	if err != nil {
		return nil, fmt.Errorf("failed to parse resource: %w", err)
	}

	// Restore raw generator template strings (first-pass render may have corrupted them).
	if mf, ok := resource.(*ManagedFile); ok {
		restoreRawGeneratorTemplates(mf, rawGenTmpls)
	}

	resource.SetOrigin(Origin{File: path, Line: findNameLine(data, resource.GetMetadata().Name)})

	if when := resource.GetMetadata().When; when != nil {
		if err := profiles.Check(when); err != nil {
			return nil, fmt.Errorf("metadata.when: %w", err)
		}
	}

	// Validate the resource
	if err := resource.Validate(); err != nil {
		if line := resource.GetOrigin().Line; line > 0 {
			return nil, fmt.Errorf("line %d: validation failed: %w", line, err)
		}
		return nil, fmt.Errorf("validation failed: %w", err)
	}

	// Expand generator specs into concrete FileSpec entries before resolving source files.
	if mf, ok := resource.(*ManagedFile); ok {
		if err := expandGenerator(mf, l.engine.Context(), filepath.Dir(path)); err != nil {
			return nil, fmt.Errorf("generator expansion failed: %w", err)
		}
	}

	// Resolve relative sourceFile paths and render templates where requested.
	if err := l.resolveSourceFiles(resource, filepath.Dir(path)); err != nil {
		return nil, err
	}

	return resource, nil
}

// resolveSourceFiles handles sourceFile fields on ManagedFile resources:
//   - Relative paths are made absolute relative to the resource file's directory.
//   - When template: true the file content is rendered through the template engine
//     and stored as inline Source, so downstream code sees pre-rendered content.
func (l *Loader) resolveSourceFiles(res Resource, dir string) error {
	if la, ok := res.(*LaunchAgents); ok {
		for i, a := range la.Spec.Agents {
			if a.Plist != "" {
				la.Spec.Agents[i].Plist = absPath(expandTilde(a.Plist), dir)
			}
		}
		return nil
	}
	mf, ok := res.(*ManagedFile)
	if !ok {
		return nil
	}

	rendered, err := l.renderSourceFile(mf.Spec.SourceFile, mf.Spec.Template, dir, mf.Spec.Vars)
	if err != nil {
		return err
	}
	if rendered != nil {
		mf.Spec.Source = *rendered
		mf.Spec.TemplateSource = absPath(mf.Spec.SourceFile, dir)
		mf.Spec.SourceFile = ""
	} else if mf.Spec.SourceFile != "" && !filepath.IsAbs(mf.Spec.SourceFile) {
		mf.Spec.SourceFile = filepath.Join(dir, mf.Spec.SourceFile)
	}

	for i, f := range mf.Spec.Files {
		rendered, err := l.renderSourceFile(f.SourceFile, f.Template, dir, f.Vars)
		if err != nil {
			return err
		}
		if rendered != nil {
			mf.Spec.Files[i].Source = *rendered
			mf.Spec.Files[i].TemplateSource = absPath(f.SourceFile, dir)
			mf.Spec.Files[i].SourceFile = ""
		} else if f.SourceFile != "" && !filepath.IsAbs(f.SourceFile) {
			mf.Spec.Files[i].SourceFile = filepath.Join(dir, f.SourceFile)
		}
	}

	return nil
}

// renderSourceFile reads and optionally renders a sourceFile as a template.
// Returns nil when sourceFile is empty or template is false (no rendering needed).
// Returns a pointer to the rendered string when template rendering was performed.
// When vars is non-empty, templates can access manifest-level variables as .Vars.*.
func (l *Loader) renderSourceFile(sourceFile string, isTemplate bool, dir string, vars map[string]any) (*string, error) {
	if sourceFile == "" || !isTemplate {
		return nil, nil
	}

	path := absPath(sourceFile, dir)

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read source file %s: %w", path, err)
	}

	var result string
	if len(vars) > 0 {
		result, err = l.engine.RenderTemplateWithVars(path, string(data), vars)
	} else {
		result, err = l.engine.RenderTemplate(path, string(data))
	}
	if err != nil {
		return nil, fmt.Errorf("failed to render template %s: %w", path, err)
	}

	return &result, nil
}

// absPath joins a relative path with dir; absolute paths are returned as-is.
func absPath(path, dir string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(dir, path)
}

// nameLineRe matches a "name:" key line, capturing indentation and value.
var nameLineRe = regexp.MustCompile(`^(\s*)name:\s*["']?([^"'#]*?)["']?\s*(#.*)?$`)

// findNameLine returns the 1-based line of metadata.name in the raw manifest,
// or 0 when it cannot be found (for example when the name is templated).
// Manifests are rendered as templates before parsing, so the parsed YAML has no
// usable positions; the raw file is searched instead.
func findNameLine(raw []byte, name string) int {
	inMetadata := false
	metaIndent := -1
	for i, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if strings.HasPrefix(trimmed, "metadata:") {
			inMetadata = true
			metaIndent = indent
			if rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "metadata:")); strings.HasPrefix(rest, "{") {
				// Flow mapping: metadata: {name: x, ...}
				if strings.Contains(rest, "name: "+name) {
					return i + 1
				}
				inMetadata = false
			}
			continue
		}
		if inMetadata && indent <= metaIndent {
			inMetadata = false
		}
		if !inMetadata {
			continue
		}
		if m := nameLineRe.FindStringSubmatch(line); m != nil && strings.TrimSpace(m[2]) == name {
			return i + 1
		}
	}
	return 0
}

// isYAMLFile checks if a path has a YAML extension.
func isYAMLFile(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".yaml" || ext == ".yml"
}
