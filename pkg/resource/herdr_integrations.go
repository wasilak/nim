package resource

// HerdrIntegrations installs Herdr's built-in agent integrations with
// `herdr integration install`. An outdated integration (after a Herdr
// upgrade) is installed again; removing one from the list uninstalls it.
type HerdrIntegrations struct {
	BaseResource `yaml:",inline"`
	Spec         HerdrIntegrationsSpec `yaml:"spec" validate:"required"`
}

// HerdrIntegrationsSpec contains the integrations.
type HerdrIntegrationsSpec struct {
	// Integrations are the agent targets of `herdr integration install`, such
	// as claude, codex or opencode. `herdr integration install --help` lists
	// the targets of the installed Herdr.
	Integrations []HerdrIntegration `yaml:"integrations" validate:"required,dive"`
}

// HerdrIntegration is one integration.
type HerdrIntegration struct {
	// Target is the agent name, e.g. claude.
	Target string `yaml:"target" validate:"required"`
	// Notify lists Handler names to run when this integration changes.
	Notify []string `yaml:"notify,omitempty"`
}

// Validate implements Resource.Validate.
func (r HerdrIntegrations) Validate() error {
	if err := ValidateStruct(r); err != nil {
		return err
	}
	return validateDependsOnAddresses(r.Metadata.DependsOn)
}

// ToGroup implements Resource.ToGroup.
func (r HerdrIntegrations) ToGroup() ResourceGroup[any] {
	items := make([]ResourceItem, 0, len(r.Spec.Integrations))
	for _, it := range r.Spec.Integrations {
		items = append(items, ResourceItem{Name: it.Target, Notify: it.Notify})
	}
	return ResourceGroup[any]{Kind: r.Kind, Name: r.Metadata.Name, Items: items, RawSpec: r.Spec}
}
