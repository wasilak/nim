// Package profiles chooses the active machine profile (for example private
// or work) from machine facts, so manifests no longer depend on a shell
// environment variable.
//
// Rules live in profiles.yaml in the dotfiles root:
//
//	profiles:
//	  - name: work
//	    when:
//	      all:
//	        - mdm.enrolled: true
//	        - mdm.server: "/stepstone/"
//	  - name: private
//	    when: {hostname: "/^piotrek-mbp/"}
//	    also: [base]
//	default: private
//
// Precedence: --profile flag > NIM_PROFILE > rules (first match) > default.
package profiles

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/wasilak/nim/pkg/facts"
	"gopkg.in/yaml.v3"
)

// FileName is the profiles file in the dotfiles root.
const FileName = "profiles.yaml"

// File is the parsed profiles.yaml.
type File struct {
	Profiles []Profile `yaml:"profiles"`
	Default  string    `yaml:"default,omitempty"`
	Facts    struct {
		Custom []facts.Custom `yaml:"custom,omitempty"`
	} `yaml:"facts,omitempty"`
}

// Profile is one named profile with its matching rule.
type Profile struct {
	Name string `yaml:"name"`
	// When is a condition tree (see Match). Empty matches nothing, so a
	// profile without rules is only chosen by flag, env, default or also.
	When any `yaml:"when,omitempty"`
	// Also lists profiles that are active together with this one.
	Also []string `yaml:"also,omitempty"`
}

// Load reads dotfilesRoot/profiles.yaml. It returns nil, nil when the file
// does not exist.
func Load(dotfilesRoot string) (*File, error) {
	path := filepath.Join(dotfilesRoot, FileName)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	var f File
	if err := yaml.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	if err := f.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &f, nil
}

// Validate checks names, references and conditions.
func (f *File) Validate() error {
	names := map[string]bool{}
	for _, p := range f.Profiles {
		if p.Name == "" || strings.ContainsAny(p.Name, " /|") {
			return fmt.Errorf("invalid profile name %q", p.Name)
		}
		if names[p.Name] {
			return fmt.Errorf("profile %q declared twice", p.Name)
		}
		names[p.Name] = true
	}
	for _, p := range f.Profiles {
		for _, a := range p.Also {
			if !names[a] {
				return fmt.Errorf("profile %q: also: unknown profile %q", p.Name, a)
			}
		}
		if p.When != nil {
			if err := Check(p.When); err != nil {
				return fmt.Errorf("profile %q: when: %w", p.Name, err)
			}
		}
	}
	if f.Default != "" && !names[f.Default] {
		return fmt.Errorf("default: unknown profile %q", f.Default)
	}
	for _, c := range f.Facts.Custom {
		if err := c.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// Source says how the profile was chosen.
type Source string

// Source values.
const (
	SourceNone    Source = "none" // no profiles.yaml and no flag/env
	SourceFlag    Source = "flag"
	SourceEnv     Source = "env"
	SourceRule    Source = "rule"
	SourceDefault Source = "default"
)

// Result is the resolved profile.
type Result struct {
	// Primary is the chosen profile ("" when Source is none).
	Primary string `json:"profile"`
	// Active is Primary plus its also closure, in resolution order.
	Active []string `json:"active"`
	Source Source   `json:"source"`
	// Rule explains the matching rule when Source is rule.
	Rule string `json:"rule,omitempty"`
}

// Resolve picks the active profile. f may be nil (no profiles.yaml).
func Resolve(f *File, fs facts.Facts, flag, env string) (Result, error) {
	pick := func(name string, src Source) (Result, error) {
		if f == nil {
			return Result{Primary: name, Active: []string{name}, Source: src}, nil
		}
		if !slices.ContainsFunc(f.Profiles, func(p Profile) bool { return p.Name == name }) {
			return Result{}, fmt.Errorf("unknown profile %q (from %s)", name, src)
		}
		return Result{Primary: name, Active: f.closure(name), Source: src}, nil
	}
	switch {
	case flag != "":
		return pick(flag, SourceFlag)
	case env != "":
		return pick(env, SourceEnv)
	case f == nil:
		return Result{Source: SourceNone}, nil
	}
	for _, p := range f.Profiles {
		if p.When == nil {
			continue
		}
		ok, err := Match(p.When, fs)
		if err != nil {
			return Result{}, fmt.Errorf("profile %q: %w", p.Name, err)
		}
		if ok {
			r, _ := pick(p.Name, SourceRule)
			r.Rule = Describe(p.When)
			return r, nil
		}
	}
	if f.Default != "" {
		return pick(f.Default, SourceDefault)
	}
	return Result{}, fmt.Errorf("no profile in %s matches this machine and no default is set (run 'nim whoami --facts')", FileName)
}

// closure returns name followed by its also profiles, depth first, once each.
func (f *File) closure(name string) []string {
	var out []string
	var visit func(n string)
	visit = func(n string) {
		if slices.Contains(out, n) {
			return
		}
		out = append(out, n)
		for _, p := range f.Profiles {
			if p.Name == n {
				for _, a := range p.Also {
					visit(a)
				}
			}
		}
	}
	visit(name)
	return out
}

// Has reports whether name is an active profile.
func (r Result) Has(name string) bool { return slices.Contains(r.Active, name) }

// NamespaceFilter returns the namespace filter for the active profiles:
// "default" plus every active profile, as a /^(a|b)$/ regex, so resources
// without a namespace keep applying. It returns "" when no profile is active.
func (r Result) NamespaceFilter() string {
	if len(r.Active) == 0 {
		return ""
	}
	parts := []string{"default"}
	for _, p := range r.Active {
		if p != "default" {
			parts = append(parts, regexp.QuoteMeta(p))
		}
	}
	return "/^(" + strings.Join(parts, "|") + ")$/"
}
