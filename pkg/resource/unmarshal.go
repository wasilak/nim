package resource

import (
	"fmt"
	"maps"
	"slices"

	"gopkg.in/yaml.v3"
)

// UnmarshalYAML dynamically unmarshals a YAML resource based on its kind.
// It first extracts the apiVersion and kind fields, then creates the appropriate
// resource type and unmarshals the full document into it.
func UnmarshalYAML(data []byte) (Resource, error) {
	// First, extract just the type information
	type yamlTypeInfo struct {
		APIVersion string `yaml:"apiVersion"`
		Kind       string `yaml:"kind"`
	}

	var typeInfo yamlTypeInfo
	if err := yaml.Unmarshal(data, &typeInfo); err != nil {
		return nil, fmt.Errorf("failed to parse resource type info: %w", err)
	}

	// Validate API version
	if !IsSupportedAPIVersion(typeInfo.APIVersion) {
		return nil, fmt.Errorf("unsupported apiVersion: %s (supported: %s)", typeInfo.APIVersion, SupportedAPIVersion)
	}

	resource, err := New(typeInfo.Kind)
	if err != nil {
		return nil, err
	}

	// Unmarshal the full document into the resource
	if err := yaml.Unmarshal(data, resource); err != nil {
		return nil, fmt.Errorf("failed to unmarshal %s resource: %w", typeInfo.Kind, err)
	}

	// Compile namespace regex if the namespace uses /pattern/ syntax
	if err := resource.CompileNamespace(); err != nil {
		return nil, fmt.Errorf("failed to compile namespace for %s resource: %w", typeInfo.Kind, err)
	}

	return resource, nil
}

// ValidResourceKinds returns all valid resource kind strings.
func ValidResourceKinds() []string {
	return []string{
		KindHomeBrewPackages,
		KindHomeBrewCasks,
		KindHomeBrewTaps,
		KindNpmPackages,
		KindGoPackages,
		KindCargoPackages,
		KindManagedFile,
		KindAISkillPackages,
		KindAppStoreApps,
		KindManagedFilePartial,
		KindGitRepositories,
		KindLaunchAgents,
		KindMacOSDefaults,
		KindEditorExtensions,
		KindUvTools,
		KindHerdrPlugins,
		KindHerdrIntegrations,
	}
}

// constructors maps every manifest kind to a constructor of its type.
var constructors = map[string]func() Resource{
	KindHomeBrewPackages:   func() Resource { return &HomeBrewPackages{} },
	KindHomeBrewCasks:      func() Resource { return &HomeBrewCasks{} },
	KindHomeBrewTaps:       func() Resource { return &HomeBrewTaps{} },
	KindNpmPackages:        func() Resource { return &NpmPackages{} },
	KindGoPackages:         func() Resource { return &GoPackages{} },
	KindCargoPackages:      func() Resource { return &CargoPackages{} },
	KindManagedFile:        func() Resource { return &ManagedFile{} },
	KindAISkillPackages:    func() Resource { return &AISkillPackages{} },
	KindAppStoreApps:       func() Resource { return &AppStoreApps{} },
	KindManagedFilePartial: func() Resource { return &ManagedFilePartial{} },
	KindHandler:            func() Resource { return &Handler{} },
	KindModule:             func() Resource { return &Module{} },
	KindLaunchAgents:       func() Resource { return &LaunchAgents{} },
	KindMacOSDefaults:      func() Resource { return &MacOSDefaults{} },
	KindEditorExtensions:   func() Resource { return &EditorExtensions{} },
	KindUvTools:            func() Resource { return &UvTools{} },
	KindGitRepositories:    func() Resource { return &GitRepositories{} },
	KindHerdrPlugins:       func() Resource { return &HerdrPlugins{} },
	KindHerdrIntegrations:  func() Resource { return &HerdrIntegrations{} },
}

// New returns an empty resource of the given kind.
func New(kind string) (Resource, error) {
	c, ok := constructors[kind]
	if !ok {
		return nil, fmt.Errorf("unknown resource kind: %s", kind)
	}
	return c(), nil
}

// Kinds returns every manifest kind, sorted.
func Kinds() []string {
	return slices.Sorted(maps.Keys(constructors))
}
