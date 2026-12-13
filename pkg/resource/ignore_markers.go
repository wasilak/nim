package resource

import (
	"fmt"

	"github.com/wasilak/nim/pkg/textregion"
)

// IgnoreMarkersSpec overrides the ignore marker strings for a ManagedFile
// resource, one file entry or a generator. Empty fields inherit from the
// next level: file entry > resource spec > generator spec > global config >
// defaults.
type IgnoreMarkersSpec struct {
	// Start opens a region that belongs to the destination. Default:
	// nim:ignore-start.
	Start string `yaml:"start,omitempty"`
	// End closes the region. Default: nim:ignore-end.
	End string `yaml:"end,omitempty"`
	// Line marks a single line that belongs to the destination. Default:
	// nim:ignore-line.
	Line string `yaml:"line,omitempty"`
	// Disabled turns markers off: the whole file is managed.
	Disabled *bool `yaml:"disabled,omitempty"`
}

// Overlay returns base with the fields set in s applied. A nil s returns base.
func (s *IgnoreMarkersSpec) Overlay(base textregion.Markers) textregion.Markers {
	if s == nil {
		return base
	}
	if s.Start != "" {
		base.Start = s.Start
	}
	if s.End != "" {
		base.End = s.End
	}
	if s.Line != "" {
		base.Line = s.Line
	}
	if s.Disabled != nil {
		base.Disabled = *s.Disabled
	}
	return base
}

// overlayIgnoreMarkers merges two specs field by field; higher wins.
func overlayIgnoreMarkers(lower, higher *IgnoreMarkersSpec) *IgnoreMarkersSpec {
	if lower == nil {
		return higher
	}
	if higher == nil {
		return lower
	}
	out := *lower
	if higher.Start != "" {
		out.Start = higher.Start
	}
	if higher.End != "" {
		out.End = higher.End
	}
	if higher.Line != "" {
		out.Line = higher.Line
	}
	if higher.Disabled != nil {
		out.Disabled = higher.Disabled
	}
	return &out
}

// validateIgnoreMarkers checks a spec against the defaults.
func validateIgnoreMarkers(where string, s *IgnoreMarkersSpec) error {
	if s == nil {
		return nil
	}
	if err := s.Overlay(textregion.DefaultMarkers()).Validate(); err != nil {
		return fmt.Errorf("%s.ignoreMarkers: %w", where, err)
	}
	return nil
}
