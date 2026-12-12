package resource

// GoPackages defines Go modules to install via `go install`.
type GoPackages struct {
	BaseResource `yaml:",inline"`
	Spec         GoPackagesSpec `yaml:"spec" validate:"required"`
}

// GoPackagesSpec contains the GoPackages configuration.
type GoPackagesSpec struct {
	// Packages to install
	Packages []GoPackage `yaml:"packages" validate:"required,dive"`
}

// GoPackage represents a Go module to install.
type GoPackage struct {
	// Module is the full module path (e.g., "golang.org/x/tools/gopls")
	Module string `yaml:"module" validate:"required"`

	// Version is the version to install (e.g., "latest", "v0.15.0")
	Version string `yaml:"version,omitempty"`

	// DependsOn lists resource names this package depends on.
	DependsOn []string `yaml:"dependsOn,omitempty"`

	// Notify lists Handler names to run when this package changes.
	Notify []string `yaml:"notify,omitempty"`
}

// Validate implements Resource.Validate.
func (r GoPackages) Validate() error {
	if err := ValidateStruct(r); err != nil {
		return err
	}
	return validateDependsOnAddresses(r.Metadata.DependsOn)
}

// ToGroup implements Resource.ToGroup.
func (r GoPackages) ToGroup() ResourceGroup[any] {
	items := make([]ResourceItem, 0, len(r.Spec.Packages))

	for _, p := range r.Spec.Packages {
		items = append(items, ResourceItem{
			Name:    p.Module,
			Version: p.Version,
			Notify:  p.Notify,
		})
	}

	return ResourceGroup[any]{
		Kind:    r.Kind,
		Name:    r.Metadata.Name,
		Items:   items,
		RawSpec: r.Spec,
	}
}
