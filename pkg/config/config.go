// Package config provides configuration loading and management for nim.
// It handles loading of ~/.nim/config.yaml which contains tool-level configuration
// such as state backend settings and dotfiles root path.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/wasilak/nim/pkg/textregion"
	"gopkg.in/yaml.v3"
)

// S3Config holds S3-compatible backend configuration.
type S3Config struct {
	Endpoint        string `yaml:"endpoint"`
	Bucket          string `yaml:"bucket"`
	Key             string `yaml:"key"`
	Region          string `yaml:"region"`
	AccessKeyID     string `yaml:"access_key_id"`
	SecretAccessKey string `yaml:"secret_access_key"`
}

// StateConfig holds state backend configuration.
type StateConfig struct {
	Backend string   `yaml:"backend"`        // "local" or "s3"
	Path    string   `yaml:"path,omitempty"` // for local backend
	S3      S3Config `yaml:"s3,omitempty"`   // for s3 backend
}

// UIConfig holds UI/display configuration.
type UIConfig struct {
	// Output determines the default output format (plain, tree, json)
	Output string `yaml:"output,omitempty"`
}

// IgnoreMarkersConfig sets the global ignore marker strings for ManagedFile.
// Empty fields keep the defaults.
type IgnoreMarkersConfig struct {
	Start    string `yaml:"start,omitempty"`
	End      string `yaml:"end,omitempty"`
	Line     string `yaml:"line,omitempty"`
	Disabled bool   `yaml:"disabled,omitempty"`
}

// Markers returns the configured markers on top of the defaults.
func (c IgnoreMarkersConfig) Markers() textregion.Markers {
	m := textregion.DefaultMarkers()
	if c.Start != "" {
		m.Start = c.Start
	}
	if c.End != "" {
		m.End = c.End
	}
	if c.Line != "" {
		m.Line = c.Line
	}
	m.Disabled = c.Disabled
	return m
}

// FilesConfig holds ManagedFile-wide settings.
type FilesConfig struct {
	IgnoreMarkers IgnoreMarkersConfig `yaml:"ignoreMarkers,omitempty"`
}

// Config holds the complete nim tool configuration from ~/.nim/config.yaml
type Config struct {
	// DotfilesRoot is the path to the dotfiles directory (default: ~/.config/nim)
	DotfilesRoot string `yaml:"dotfiles_root"`

	// State holds state backend configuration
	State StateConfig `yaml:"state"`

	// UI holds UI/display configuration
	UI UIConfig `yaml:"ui,omitempty"`

	// LogLevel sets the global logging level (debug, info, warn, error)
	LogLevel string `yaml:"log_level,omitempty"`

	// Files holds ManagedFile-wide settings such as ignore markers.
	Files FilesConfig `yaml:"files,omitempty"`

	// Facts controls machine fact collection.
	Facts FactsConfig `yaml:"facts,omitempty"`

	// Discover controls `nim discover`.
	Discover DiscoverConfig `yaml:"discover,omitempty"`

	// Modules controls how this machine resolves modules.
	Modules ModulesConfig `yaml:"modules,omitempty"`
}

// ModulesConfig controls how this machine resolves modules.
type ModulesConfig struct {
	// Replace maps a module path ("corp-certs", or "team.git" for a nested
	// module) to a local directory that is used instead of the module's
	// source, like replace in go.mod. nim does not fetch it and does not
	// change nim.lock. Paths may start with ~ or use ${HOME}. Use it to
	// develop a module on a branch; plan warns about it, and --frozen-lock
	// fails while a replace is active.
	Replace map[string]string `yaml:"replace,omitempty"`
}

// DiscoverConfig controls `nim discover`.
type DiscoverConfig struct {
	// Ignore lists name globs per kind that discover never reports,
	// e.g. {HomeBrewPackages: ["python@*"]}.
	Ignore map[string][]string `yaml:"ignore,omitempty"`
	// Paths are file globs relative to home scanned for unmanaged files; a
	// trailing "/" scans a directory two levels deep. Empty = defaults.
	Paths []string `yaml:"paths,omitempty"`
	// GitRoots are directories scanned for git repositories (default ~/git).
	GitRoots []string `yaml:"gitRoots,omitempty"`
}

// FactsConfig controls machine fact collection.
type FactsConfig struct {
	// Collect enables private facts: "serial" (hardware.serial) and "ssid"
	// (network.ssid). They are off by default.
	Collect []string `yaml:"collect,omitempty"`
	// Set declares static facts for this machine, stored under custom.<name>.
	// They override custom facts with the same name from profiles.yaml.
	Set map[string]any `yaml:"set,omitempty"`
}

// DefaultConfig returns a Config with default values.
func DefaultConfig() *Config {
	homeDir, _ := os.UserHomeDir()
	return &Config{
		DotfilesRoot: filepath.Join(homeDir, ".config/nim"),
		State: StateConfig{
			Backend: "local",
			Path:    filepath.Join(homeDir, ".config", "nim", "state.json"),
		},
	}
}

// rootFlag is the --root value set by the CLI (see SetRootFlag).
var rootFlag string

// SetRootFlag records the --root flag. The CLI calls it before any config load.
func SetRootFlag(dir string) { rootFlag = dir }

// overrideRoot applies the dotfiles root precedence: --root, then NIM_ROOT,
// then the configured value (dotfiles_root, or the default). ~ and ${VAR} are
// expanded and an override is made absolute, so a relative worktree path works.
func overrideRoot(configured string) string {
	dir := rootFlag
	if dir == "" {
		dir = os.Getenv("NIM_ROOT")
	}
	if dir == "" {
		return configured
	}
	dir = expandHome(os.ExpandEnv(dir))
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}

// LoadConfig loads the nim configuration from the specified path.
// If the file doesn't exist, it returns a default configuration.
// The dotfiles root can be overridden by --root and NIM_ROOT.
func LoadConfig(path string) (*Config, error) {
	cfg, err := loadConfigFile(path)
	if err != nil {
		return nil, err
	}
	cfg.DotfilesRoot = overrideRoot(cfg.DotfilesRoot)
	return cfg, nil
}

// loadConfigFile reads the config file at path without the root override.
func loadConfigFile(path string) (*Config, error) {
	// Start with defaults
	cfg := DefaultConfig()

	// Check if file exists
	if _, err := os.Stat(path); os.IsNotExist(err) {
		// No config file, return defaults
		return cfg, nil
	}

	// Read config file
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file %s: %w", path, err)
	}

	// Parse YAML
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("failed to parse config file %s: %w", path, err)
	}

	// Expand environment variables in paths
	cfg.DotfilesRoot = os.ExpandEnv(cfg.DotfilesRoot)
	cfg.State.Path = os.ExpandEnv(cfg.State.Path)
	for module, dir := range cfg.Modules.Replace {
		cfg.Modules.Replace[module] = expandHome(os.ExpandEnv(dir))
	}

	return cfg, nil
}

// expandHome replaces a leading ~ with the home directory.
func expandHome(path string) string {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	return home + path[1:]
}

// LoadConfigFromDefaultPath loads configuration from the default location (~/.nim/config.yaml).
func LoadConfigFromDefaultPath() (*Config, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get home directory: %w", err)
	}

	configPath := filepath.Join(homeDir, ".nim", "config.yaml")
	return LoadConfig(configPath)
}

// GetActiveNamespace resolves the active namespace from the CLI flag value,
// the NIM_NAMESPACE environment variable, or "default" (in that precedence order).
// flagValue is the value of the --namespace flag; pass an empty string if the flag was not provided.
func GetActiveNamespace(flagValue string) string {
	if flagValue != "" {
		return flagValue
	}
	if env := os.Getenv("NIM_NAMESPACE"); env != "" {
		return env
	}
	return "default"
}

// ExplicitNamespace returns the namespace set with --namespace or
// NIM_NAMESPACE, or "" when neither is set (profiles may then decide).
func ExplicitNamespace(flagValue string) string {
	if flagValue != "" {
		return flagValue
	}
	return os.Getenv("NIM_NAMESPACE")
}

// LoadValues loads values from a YAML file (like ~/.config/nim/values.yaml).
// It returns the parsed values as a map[string]any.
func LoadValues(path string) (map[string]any, error) {
	// Check if file exists
	if _, err := os.Stat(path); os.IsNotExist(err) {
		// No values file, return empty map
		return make(map[string]any), nil
	}

	// Read values file
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read values file %s: %w", path, err)
	}

	// Parse YAML
	var values map[string]any
	if err := yaml.Unmarshal(data, &values); err != nil {
		return nil, fmt.Errorf("failed to parse values file %s: %w", path, err)
	}

	return values, nil
}
