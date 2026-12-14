// Package config provides configuration loading and management for nim.
//
// This file contains the TemplateContext for Go template rendering,
// supporting two-pass templating where values.yaml is rendered first
// using Env and OS context, then parsed into .Values for subsequent renders.
package config

import (
	"os"
	"runtime"
	"slices"
	"text/template"

	"github.com/Masterminds/sprig/v3"
	"github.com/wasilak/nim/pkg/facts"
	"github.com/wasilak/nim/pkg/profiles"
)

// OSInfo holds operating system information available in templates.
type OSInfo struct {
	GOOS     string `yaml:"goos"`     // runtime.GOOS (darwin, linux, etc.)
	GOARCH   string `yaml:"goarch"`   // runtime.GOARCH (amd64, arm64, etc.)
	Hostname string `yaml:"hostname"` // Machine hostname
}

// TemplateContext provides the data available during Go template rendering.
// It supports Helm-style templating with values, environment variables, and OS info.
type TemplateContext struct {
	// Values holds the parsed values.yaml content (populated after first-pass render).
	// map[string]any is intentional: values.yaml is user-defined and schema-less at compile time.
	Values map[string]any `yaml:"values"`

	// Env holds environment variables from os.Environ()
	Env map[string]string `yaml:"env"`

	// OS holds operating system information
	OS OSInfo `yaml:"os"`

	// Namespace is the active namespace for this invocation (e.g., "work", "personal").
	// Available in templates as {{ .Namespace }} for conditional content.
	Namespace string `yaml:"namespace"`

	// Facts are machine facts collected once per invocation ({{ .Facts.os.name }}).
	Facts facts.Facts `yaml:"facts"`

	// Profile is the primary active profile ("" without profiles);
	// Profiles is the active set including also-profiles.
	Profile  string   `yaml:"profile"`
	Profiles []string `yaml:"profiles"`

	// ProfileInfo is the full resolution result (source, matching rule).
	ProfileInfo profiles.Result `yaml:"-"`
}

// SetProfile stores the resolved profile in the context.
func (c *TemplateContext) SetProfile(r profiles.Result) {
	c.ProfileInfo = r
	c.Profile = r.Primary
	c.Profiles = r.Active
}

// FuncMap returns the template functions: Sprig, hasProfile and when.
func (c *TemplateContext) FuncMap() template.FuncMap {
	return FuncMapWithFacts(c.Profiles, c.Facts)
}

// FuncMapForProfiles returns Sprig plus hasProfile for the given active profiles.
func FuncMapForProfiles(active []string) template.FuncMap {
	fm := sprig.TxtFuncMap()
	fm["hasProfile"] = func(name string) bool { return slices.Contains(active, name) }
	return fm
}

// FuncMapWithFacts returns FuncMapForProfiles plus when: {{ if when .Item.when }}
// is true when the condition matches the machine facts. The condition uses the
// same syntax as metadata.when. A missing condition (nil) is true, so items
// without one always pass. A malformed condition is a template error.
func FuncMapWithFacts(active []string, f facts.Facts) template.FuncMap {
	fm := FuncMapForProfiles(active)
	fm["when"] = func(cond any) (bool, error) {
		if cond == nil {
			return true, nil
		}
		return profiles.Match(cond, f)
	}
	return fm
}

// NewTemplateContext creates a new TemplateContext with Env and OS pre-populated.
// This is used for the first-pass render of values.yaml.
func NewTemplateContext() *TemplateContext {
	return &TemplateContext{
		Values: make(map[string]any),
		Env:    loadEnv(),
		OS:     loadOSInfo(),
	}
}

// loadEnv converts os.Environ() into a map.
func loadEnv() map[string]string {
	env := make(map[string]string)
	for _, e := range os.Environ() {
		// Split on first '=' only
		for i := 0; i < len(e); i++ {
			if e[i] == '=' {
				key := e[:i]
				value := e[i+1:]
				env[key] = value
				break
			}
		}
	}
	return env
}

// loadOSInfo gathers OS information.
func loadOSInfo() OSInfo {
	hostname, _ := os.Hostname()
	return OSInfo{
		GOOS:     runtime.GOOS,
		GOARCH:   runtime.GOARCH,
		Hostname: hostname,
	}
}
