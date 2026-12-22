package resource

// MetaHerdrRef is the metadata key of the git ref a HerdrPlugins item installs.
const MetaHerdrRef = "ref"

// HerdrPlugins installs Herdr plugins from GitHub with `herdr plugin install`.
// Removing a plugin from the list uninstalls it.
type HerdrPlugins struct {
	BaseResource `yaml:",inline"`
	Spec         HerdrPluginsSpec `yaml:"spec" validate:"required"`
}

// HerdrPluginsSpec contains the plugins.
type HerdrPluginsSpec struct {
	// Plugins are the Herdr plugins to install from GitHub.
	Plugins []HerdrPlugin `yaml:"plugins" validate:"required,dive"`
}

// HerdrPlugin is one plugin.
type HerdrPlugin struct {
	// Source is the GitHub repository: owner/repo, or owner/repo/subdir for a
	// plugin in a subdirectory.
	Source string `yaml:"source" validate:"required"`
	// Ref is the branch, tag or commit to install (herdr plugin install --ref).
	// Default: the repository's default branch. Changing it reinstalls the plugin.
	Ref string `yaml:"ref,omitempty"`
	// Notify lists Handler names to run when this plugin changes.
	Notify []string `yaml:"notify,omitempty"`
}

// Validate implements Resource.Validate.
func (r HerdrPlugins) Validate() error {
	if err := ValidateStruct(r); err != nil {
		return err
	}
	return validateDependsOnAddresses(r.Metadata.DependsOn)
}

// ToGroup implements Resource.ToGroup.
func (r HerdrPlugins) ToGroup() ResourceGroup[any] {
	items := make([]ResourceItem, 0, len(r.Spec.Plugins))
	for _, p := range r.Spec.Plugins {
		items = append(items, ResourceItem{
			Name:     p.Source,
			Notify:   p.Notify,
			Metadata: map[string]string{MetaHerdrRef: p.Ref},
		})
	}
	return ResourceGroup[any]{Kind: r.Kind, Name: r.Metadata.Name, Items: items, RawSpec: r.Spec}
}
