// Package config provides configuration loading and management for nim.
//
// This file provides a high-level loader that orchestrates the two-pass templating:
// 1. Load config.yaml (no templating needed)
// 2. Create TemplateContext with Env/OS
// 3. Load and render ~/.config/nim/values.yaml
// 4. Return fully prepared context ready for resource file rendering
package config

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/wasilak/nim/pkg/facts"
	"github.com/wasilak/nim/pkg/profiles"
)

// profileFlag is the --profile value set by the CLI (see SetProfileFlag).
var profileFlag string

// SetProfileFlag records the --profile flag for the next Load. The CLI calls
// it once at start-up; the flag beats NIM_PROFILE and profiles.yaml rules.
func SetProfileFlag(name string) { profileFlag = name }

// Loader orchestrates the loading of all configuration files and preparation
// of the TemplateContext for resource rendering.
type Loader struct {
	// DotisanConfigPath is the path to ~/.nim/config.yaml
	DotisanConfigPath string

	// DotfilesRoot is the path to the dotfiles directory (e.g., ~/.config/nim)
	DotfilesRoot string
}

// NewLoader creates a new Loader with default paths.
func NewLoader() (*Loader, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get home directory: %w", err)
	}

	return &Loader{
		DotisanConfigPath: filepath.Join(homeDir, ".nim", "config.yaml"),
		DotfilesRoot:      filepath.Join(homeDir, ".config/nim"),
	}, nil
}

// NewLoaderWithPaths creates a new Loader with custom paths.
func NewLoaderWithPaths(nimConfigPath, dotfilesRoot string) *Loader {
	return &Loader{
		DotisanConfigPath: nimConfigPath,
		DotfilesRoot:      dotfilesRoot,
	}
}

// Load performs the complete configuration loading workflow:
// 1. Loads ~/.nim/config.yaml
// 2. Creates TemplateContext with Env/OS
// 3. Loads and renders ~/.config/nim/values.yaml
// 4. Returns the prepared TemplateContext
func (l *Loader) Load(goctx context.Context) (*Config, *TemplateContext, error) {
	// Step 1: Load nim config
	cfg, err := LoadConfig(l.DotisanConfigPath)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to load config: %w", err)
	}

	// Use dotfiles root from config if available, otherwise use loader default
	dotfilesRoot := cfg.DotfilesRoot
	if dotfilesRoot == "" {
		dotfilesRoot = l.DotfilesRoot
	}

	// Step 2: Create initial template context (Env + OS + Facts + Profile).
	// profiles.yaml is read first: it defines custom facts.
	pf, err := profiles.Load(dotfilesRoot)
	if err != nil {
		return nil, nil, err
	}
	var custom []facts.Custom
	if pf != nil {
		custom = pf.Facts.Custom
	}
	if err := facts.ValidateSet(cfg.Facts.Set); err != nil {
		return nil, nil, err
	}
	ctx := NewTemplateContext()
	ctx.Facts = facts.Collect(goctx, facts.Options{Collect: cfg.Facts.Collect, Custom: custom, Set: cfg.Facts.Set})
	profile, err := profiles.Resolve(pf, ctx.Facts, profileFlag, os.Getenv("NIM_PROFILE"))
	if err != nil {
		return nil, nil, fmt.Errorf("resolving profile: %w", err)
	}
	ctx.SetProfile(profile)

	// Step 3: Load and render values.yaml (first pass)
	valuesPath := filepath.Join(dotfilesRoot, "values.yaml")
	engine := NewTemplateEngine(ctx)
	if err := engine.LoadAndRenderValues(valuesPath); err != nil {
		return nil, nil, fmt.Errorf("failed to load values: %w", err)
	}

	// Now ctx has .Values populated along with .Env and .OS
	// This context is ready for rendering resource files (second pass)

	return cfg, ctx, nil
}

// LoadComplete is a convenience function that performs the complete load
// using default paths.
func LoadComplete(ctx context.Context) (*Config, *TemplateContext, error) {
	loader, err := NewLoader()
	if err != nil {
		return nil, nil, err
	}
	return loader.Load(ctx)
}
