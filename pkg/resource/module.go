package resource

import (
	"fmt"
	"strings"
)

const (
	// ModuleSourcePathPrefix starts a local module source: "path:modules/git".
	ModuleSourcePathPrefix = "path:"
	// ModuleSourceGitPrefix starts a git module source: "git::<url>//<subdir>".
	ModuleSourceGitPrefix = "git::"
)

// Module declares a child module: a directory with the layout of the dotfiles
// root (values.yaml, resources/, files/). The resources of the module apply on
// this machine together with the resources of the declaring module.
type Module struct {
	BaseResource `yaml:",inline"`
	Spec         ModuleSpec `yaml:"spec" validate:"required"`

	// ReplacedBy is the directory that modules.replace in ~/.nim/config.yaml
	// uses instead of the source ("" = not replaced). Set by the loader.
	ReplacedBy string `yaml:"-"`
}

// ModuleSpec contains the Module configuration.
type ModuleSpec struct {
	// Source is where the module comes from. "path:<dir>" is a local
	// directory: relative to the root directory of the declaring module,
	// absolute, or starting with ~. "git::<url>//<subdir>" is a git
	// repository (the subdirectory is optional). nim pins a git module to
	// a commit in nim.lock and keeps a copy in ~/.nim/modules.
	Source string `yaml:"source" validate:"required"`
	// Ref is a tag, branch or commit SHA; empty means the remote HEAD. It is
	// only valid with a git:: source. A branch moves only when nim.lock is
	// refreshed.
	Ref string `yaml:"ref,omitempty"`
	// Values are the values of the module. They override the module's own
	// values.yaml, which overrides the values inherited from the declaring
	// module. Maps merge key by key; lists and scalars are replaced.
	Values map[string]any `yaml:"values,omitempty"`
}

// Validate implements Resource.Validate.
func (m Module) Validate() error {
	if err := ValidateStruct(m); err != nil {
		return err
	}
	if !ModuleNameRe.MatchString(m.Metadata.Name) {
		return fmt.Errorf("Module %q: name must match %s", m.Metadata.Name, ModuleNameRe)
	}
	switch {
	case strings.HasPrefix(m.Spec.Source, ModuleSourcePathPrefix):
		if strings.TrimPrefix(m.Spec.Source, ModuleSourcePathPrefix) == "" {
			return fmt.Errorf("Module %q: spec.source %q has no directory", m.Metadata.Name, m.Spec.Source)
		}
		if m.Spec.Ref != "" {
			return fmt.Errorf("Module %q: spec.ref is only valid with a git:: source", m.Metadata.Name)
		}
	case strings.HasPrefix(m.Spec.Source, ModuleSourceGitPrefix):
		if strings.TrimPrefix(m.Spec.Source, ModuleSourceGitPrefix) == "" {
			return fmt.Errorf("Module %q: spec.source %q has no URL", m.Metadata.Name, m.Spec.Source)
		}
	default:
		return fmt.Errorf("Module %q: spec.source %q must start with %q or %q", m.Metadata.Name, m.Spec.Source, ModuleSourcePathPrefix, ModuleSourceGitPrefix)
	}
	return validateDependsOnAddresses(m.Metadata.DependsOn)
}

// ToGroup implements Resource.ToGroup. A Module has no provider and no items.
func (m Module) ToGroup() ResourceGroup[any] {
	return ResourceGroup[any]{Kind: m.Kind, Name: m.Metadata.Name}
}
