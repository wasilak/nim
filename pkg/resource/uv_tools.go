package resource

import "strings"

// Metadata keys of UvTools items.
const (
	MetaUvWith    = "with"    // comma-separated extra packages
	MetaUvPython  = "python"  // Python version
	MetaUvBackend = "backend" // auto, uv or pipx
)

// UvTools installs Python CLI tools with uv (or pipx as a fallback).
type UvTools struct {
	BaseResource `yaml:",inline"`
	Spec         UvToolsSpec `yaml:"spec" validate:"required"`
}

// UvToolsSpec contains the tools.
type UvToolsSpec struct {
	// Backend is auto (uv when on PATH, else pipx), uv or pipx.
	Backend string `yaml:"backend,omitempty" validate:"omitempty,oneof=auto uv pipx"`
	// Tools are the Python CLI tools to install.
	Tools []UvTool `yaml:"tools" validate:"required,dive"`
}

// UvTool is one tool.
type UvTool struct {
	// Name is the PyPI package that provides the tool.
	Name string `yaml:"name" validate:"required"`
	// Version pins the tool (name==version). Default: latest.
	Version string `yaml:"version,omitempty"`
	// With lists extra packages (uv --with / pipx inject).
	With []string `yaml:"with,omitempty"`
	// Python selects the interpreter (uv --python / pipx --python).
	Python string `yaml:"python,omitempty"`
	// Notify lists Handler names to run when this tool changes.
	Notify []string `yaml:"notify,omitempty"`
}

// Validate implements Resource.Validate.
func (r UvTools) Validate() error {
	if err := ValidateStruct(r); err != nil {
		return err
	}
	return validateDependsOnAddresses(r.Metadata.DependsOn)
}

// ToGroup implements Resource.ToGroup.
func (r UvTools) ToGroup() ResourceGroup[any] {
	backend := r.Spec.Backend
	if backend == "" {
		backend = "auto"
	}
	items := make([]ResourceItem, 0, len(r.Spec.Tools))
	for _, t := range r.Spec.Tools {
		items = append(items, ResourceItem{
			Name:    t.Name,
			Version: t.Version,
			Notify:  t.Notify,
			Metadata: map[string]string{
				MetaUvWith:    strings.Join(t.With, ","),
				MetaUvPython:  t.Python,
				MetaUvBackend: backend,
			},
		})
	}
	return ResourceGroup[any]{Kind: r.Kind, Name: r.Metadata.Name, Items: items, RawSpec: r.Spec}
}
