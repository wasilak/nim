// Package config provides configuration loading and management for nim.
//
// This file contains the template engine for two-pass rendering.
// First pass: render values.yaml using Env/OS context.
// Second pass: render resource files using full context including .Values.
package config

import (
	"bytes"
	"fmt"
	"log/slog"
	"os"
	"text/template"

	"github.com/wasilak/nim/pkg/facts"
	"gopkg.in/yaml.v3"
)

// TemplateEngine provides Go template rendering with Sprig functions.
type TemplateEngine struct {
	ctx *TemplateContext
}

// NewTemplateEngine creates a new template engine with the given context.
func NewTemplateEngine(ctx *TemplateContext) *TemplateEngine {
	return &TemplateEngine{ctx: ctx}
}

// Context returns the template context used by this engine.
func (e *TemplateEngine) Context() *TemplateContext {
	return e.ctx
}

// RenderTemplate renders a template string using the engine's context.
func (e *TemplateEngine) RenderTemplate(name, content string) (string, error) {
	// Create template with Sprig functions
	tmpl, err := template.New(name).
		Funcs(e.ctx.FuncMap()).
		Parse(content)
	if err != nil {
		return "", fmt.Errorf("failed to parse template %s: %w", name, err)
	}

	// Execute template with context
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, e.ctx); err != nil {
		return "", fmt.Errorf("failed to execute template %s: %w", name, err)
	}

	return buf.String(), nil
}

// templateContextWithVars extends TemplateContext with manifest-level variables
// accessible as .Vars.* in templates. Used only during per-file rendering.
type templateContextWithVars struct {
	Values    map[string]any
	Env       map[string]string
	OS        OSInfo
	Namespace string
	Facts     facts.Facts
	Profile   string
	Profiles  []string
	Vars      map[string]any
}

// RenderTemplateWithVars renders a template with the engine's context extended by
// manifest-level vars accessible as .Vars.*. Use this when a ManagedFile spec
// defines vars: to override or augment the global template context.
func (e *TemplateEngine) RenderTemplateWithVars(name, content string, vars map[string]any) (string, error) {
	ctx := templateContextWithVars{
		Values:    e.ctx.Values,
		Env:       e.ctx.Env,
		OS:        e.ctx.OS,
		Namespace: e.ctx.Namespace,
		Facts:     e.ctx.Facts,
		Profile:   e.ctx.Profile,
		Profiles:  e.ctx.Profiles,
		Vars:      vars,
	}

	tmpl, err := template.New(name).
		Funcs(e.ctx.FuncMap()).
		Parse(content)
	if err != nil {
		return "", fmt.Errorf("failed to parse template %s: %w", name, err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, ctx); err != nil {
		return "", fmt.Errorf("failed to execute template %s: %w", name, err)
	}

	return buf.String(), nil
}

// LoadAndRenderValues loads values.yaml from the given path, renders it as a template
// using the current context (Env and OS), and parses the result into ctx.Values.
// This is the first-pass templating step.
func (e *TemplateEngine) LoadAndRenderValues(valuesPath string) error {
	rendered, exists, err := e.renderValuesFile(valuesPath)
	if err != nil {
		return err
	}
	if !exists {
		slog.Warn("values.yaml not found — .Values will be empty in templates", "path", valuesPath)
		return nil
	}

	// Parse rendered YAML into Values
	if err := yaml.Unmarshal([]byte(rendered), &e.ctx.Values); err != nil {
		return fmt.Errorf("failed to parse rendered values.yaml: %w", err)
	}

	return nil
}

// RenderValuesFile renders the values file at path as a template with the
// engine's context (so it can use .Values of a parent module) and returns the
// parsed map. It returns nil, nil when the file does not exist. Unlike
// LoadAndRenderValues it does not change the context.
func (e *TemplateEngine) RenderValuesFile(path string) (map[string]any, error) {
	rendered, exists, err := e.renderValuesFile(path)
	if err != nil || !exists {
		return nil, err
	}
	var values map[string]any
	if err := yaml.Unmarshal([]byte(rendered), &values); err != nil {
		return nil, fmt.Errorf("failed to parse rendered values file %s: %w", path, err)
	}
	return values, nil
}

// renderValuesFile reads path and renders it as a template. exists is false
// when the file is missing.
func (e *TemplateEngine) renderValuesFile(path string) (rendered string, exists bool, err error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("failed to read values file %s: %w", path, err)
	}
	rendered, err = e.RenderTemplate("values.yaml", string(data))
	if err != nil {
		return "", false, fmt.Errorf("failed to render values template: %w", err)
	}
	return rendered, true, nil
}
