package resource

import (
	"fmt"
	"strings"
)

// MetaEditor is the editor CLI of an EditorExtensions item.
const MetaEditor = "editor"

// EditorExtensions manages VS Code-family editor extensions.
type EditorExtensions struct {
	BaseResource `yaml:",inline"`
	Spec         EditorExtensionsSpec `yaml:"spec" validate:"required"`
}

// EditorExtensionsSpec lists editors and extensions.
type EditorExtensionsSpec struct {
	// Editors are CLIs: code, cursor, codium, ... Missing CLIs are skipped
	// with a warning.
	Editors []string `yaml:"editors" validate:"required,min=1"`
	// Extensions are installed in every editor listed in Editors.
	Extensions []EditorExtension `yaml:"extensions" validate:"required,dive"`
	// RemoveUnmanaged uninstalls extensions of these editors that are not
	// listed. Default false.
	RemoveUnmanaged bool `yaml:"removeUnmanaged,omitempty"`
}

// EditorExtension is one extension.
type EditorExtension struct {
	// ID is the marketplace ID, publisher.name (golang.go). Compared
	// lower-case.
	ID string `yaml:"id" validate:"required"`
	// Version pins the extension (installed as id@version). Default: latest.
	Version string `yaml:"version,omitempty"`
	// Notify lists Handler names to run when this extension changes.
	Notify []string `yaml:"notify,omitempty"`
}

// Validate implements Resource.Validate.
func (r EditorExtensions) Validate() error {
	if err := ValidateStruct(r); err != nil {
		return err
	}
	for _, e := range r.Spec.Editors {
		if strings.ContainsAny(e, ": /") {
			return fmt.Errorf("EditorExtensions %q: editor %q must be a CLI name such as code or cursor", r.Metadata.Name, e)
		}
	}
	return validateDependsOnAddresses(r.Metadata.DependsOn)
}

// EditorItemName returns the item name "editor:id" (id lower-cased).
func EditorItemName(editor, id string) string {
	return editor + ":" + strings.ToLower(id)
}

// ToGroup implements Resource.ToGroup: one item per editor and extension.
func (r EditorExtensions) ToGroup() ResourceGroup[any] {
	var items []ResourceItem
	for _, ed := range r.Spec.Editors {
		for _, ext := range r.Spec.Extensions {
			items = append(items, ResourceItem{
				Name:     EditorItemName(ed, ext.ID),
				Version:  ext.Version,
				Notify:   ext.Notify,
				Metadata: map[string]string{MetaEditor: ed},
			})
		}
	}
	return ResourceGroup[any]{Kind: r.Kind, Name: r.Metadata.Name, Items: items, RawSpec: r.Spec}
}
