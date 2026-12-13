package resource

import (
	"fmt"
	"strings"
)

// LaunchAgents manages per-user launchd agents (~/Library/LaunchAgents).
type LaunchAgents struct {
	BaseResource `yaml:",inline"`
	Spec         LaunchAgentsSpec `yaml:"spec" validate:"required"`
}

// LaunchAgentsSpec lists the agents.
type LaunchAgentsSpec struct {
	// Agents are the per-user launchd agents.
	Agents []LaunchAgent `yaml:"agents" validate:"required,dive"`
}

// LaunchAgent is one agent. Either Program or Plist is required.
type LaunchAgent struct {
	// Label is the launchd label; the plist is
	// ~/Library/LaunchAgents/<label>.plist.
	Label string `yaml:"label" validate:"required"`
	// Program is the command and its arguments (ProgramArguments). ~ is
	// expanded.
	Program []string `yaml:"program,omitempty"`
	// StartInterval runs the agent every N seconds.
	StartInterval int `yaml:"startInterval,omitempty"`
	// StartCalendarInterval runs it at a time, e.g. {Hour: 2, Minute: 0}.
	StartCalendarInterval map[string]int `yaml:"startCalendarInterval,omitempty"`
	// RunAtLoad starts the agent when it is loaded (at login).
	RunAtLoad bool `yaml:"runAtLoad,omitempty"`
	// KeepAlive restarts the agent whenever it exits.
	KeepAlive bool `yaml:"keepAlive,omitempty"`
	// Environment sets environment variables for the program.
	Environment map[string]string `yaml:"environment,omitempty"`
	// Stdout is the file that receives standard output.
	Stdout string `yaml:"stdout,omitempty"`
	// Stderr is the file that receives standard error.
	Stderr string `yaml:"stderr,omitempty"`
	// Plist is a full plist file (relative to the manifest) used as-is
	// instead of the fields above.
	Plist string `yaml:"plist,omitempty"`
	// RestartOnChange restarts a changed agent (launchctl kickstart -k).
	// Default true.
	RestartOnChange *bool `yaml:"restartOnChange,omitempty"`
	// Notify lists Handler names to run when this agent changes.
	Notify []string `yaml:"notify,omitempty"`
}

// Restart reports whether a changed agent is restarted.
func (a LaunchAgent) Restart() bool { return a.RestartOnChange == nil || *a.RestartOnChange }

// Validate implements Resource.Validate.
func (r LaunchAgents) Validate() error {
	if err := ValidateStruct(r); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, a := range r.Spec.Agents {
		if strings.ContainsAny(a.Label, "/ ") {
			return fmt.Errorf("LaunchAgents %q: invalid label %q", r.Metadata.Name, a.Label)
		}
		if seen[a.Label] {
			return fmt.Errorf("LaunchAgents %q: label %q used twice", r.Metadata.Name, a.Label)
		}
		seen[a.Label] = true
		if (len(a.Program) == 0) == (a.Plist == "") {
			return fmt.Errorf("LaunchAgents %q: agent %q needs exactly one of program or plist", r.Metadata.Name, a.Label)
		}
	}
	return validateDependsOnAddresses(r.Metadata.DependsOn)
}

// ToGroup implements Resource.ToGroup: one item per label.
func (r LaunchAgents) ToGroup() ResourceGroup[any] {
	items := make([]ResourceItem, 0, len(r.Spec.Agents))
	for _, a := range r.Spec.Agents {
		items = append(items, ResourceItem{Name: a.Label, Notify: a.Notify})
	}
	return ResourceGroup[any]{Kind: r.Kind, Name: r.Metadata.Name, Items: items, RawSpec: r.Spec}
}
