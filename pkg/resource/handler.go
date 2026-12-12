package resource

import (
	"fmt"
	"strings"
	"time"
)

// Handler defines a named onChange command.
type Handler struct {
	BaseResource `yaml:",inline"`
	Spec         HandlerSpec `yaml:"spec" validate:"required"`
}

// HandlerSpec contains the Handler configuration.
type HandlerSpec struct {
	// Run is a shell snippet run with /bin/sh -c. Mutually exclusive with Command.
	Run string `yaml:"run,omitempty"`
	// Command is an argv run without a shell. Mutually exclusive with Run.
	Command []string `yaml:"command,omitempty"`
	// Timeout is a Go duration such as "30s" (default 60s).
	Timeout string `yaml:"timeout,omitempty"`
	// Env is added to the handler's environment.
	Env map[string]string `yaml:"env,omitempty"`
	// When is a guard. Manifests are rendered as templates, so write a
	// template expression; after rendering, "false", "no", "0" or "off"
	// disable the handler. Empty means always.
	When string `yaml:"when,omitempty"`
	// DependsOn lists other handler names that must run first when both run.
	DependsOn []string `yaml:"dependsOn,omitempty"`
}

// Validate implements Resource.Validate.
func (h Handler) Validate() error {
	if err := ValidateStruct(h); err != nil {
		return err
	}
	hasRun, hasCmd := strings.TrimSpace(h.Spec.Run) != "", len(h.Spec.Command) > 0
	if hasRun == hasCmd {
		return fmt.Errorf("Handler %q: exactly one of spec.run or spec.command is required", h.Metadata.Name)
	}
	if _, err := h.TimeoutDuration(); err != nil {
		return err
	}
	if len(h.Metadata.Notify) > 0 || h.Metadata.OnChange != "" {
		return fmt.Errorf("Handler %q: handlers cannot use notify or onChange; use spec.dependsOn", h.Metadata.Name)
	}
	return nil
}

// TimeoutDuration parses Spec.Timeout (0 when empty).
func (h Handler) TimeoutDuration() (time.Duration, error) {
	if h.Spec.Timeout == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(h.Spec.Timeout)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("Handler %q: invalid timeout %q", h.Metadata.Name, h.Spec.Timeout)
	}
	return d, nil
}

// Enabled reports whether the rendered When guard allows the handler to run.
func (h Handler) Enabled() bool {
	switch strings.ToLower(strings.TrimSpace(h.Spec.When)) {
	case "false", "no", "0", "off":
		return false
	}
	return true
}

// ToGroup implements Resource.ToGroup. Handlers have no items.
func (h Handler) ToGroup() ResourceGroup[any] {
	return ResourceGroup[any]{Kind: h.Kind, Name: h.Metadata.Name}
}
