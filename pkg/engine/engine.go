// Package engine provides the core orchestration logic for nim.
package engine

import (
	"context"
	"fmt"
	"github.com/wasilak/nim/pkg/config"
	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/providers"
	"github.com/wasilak/nim/pkg/resource"
	"github.com/wasilak/nim/pkg/state"
)

// Engine orchestrates the plan and apply operations.
type Engine struct {
	Config          *config.Config
	TemplateContext *config.TemplateContext
	StateBackend    state.StateBackend
	Providers       map[string]provider.Provider
	// FrozenLock makes a git module that nim.lock does not pin an error
	// (--frozen-lock) instead of pinning it.
	FrozenLock bool
	// ModulesDir is the cache of git modules ("" = ~/.nim/modules).
	ModulesDir string
}

// NewEngine creates a new Engine with default configuration.
func NewEngine(ctx context.Context) (*Engine, error) {
	cfg, tctx, err := config.LoadComplete(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to load configuration: %w", err)
	}

	backend, err := state.NewBackend(cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create state backend: %w", err)
	}

	providerMap := make(map[string]provider.Provider)

	// FileProvider
	fileProvider := providers.NewFileProvider(cfg.DotfilesRoot)
	fileProvider.SetIgnoreMarkers(cfg.Files.IgnoreMarkers.Markers())
	providerMap[providerFile] = fileProvider
	provider.Register(providerFile, fileProvider, resource.KindManagedFile)

	// BrewProvider
	brewProvider := providers.NewBrewProvider()
	providerMap[providerHomebrew] = brewProvider
	provider.Register(providerHomebrew, brewProvider,
		resource.KindHomeBrewPackages,
		resource.KindHomeBrewCasks,
		resource.KindHomeBrewTaps,
	)

	// NpmProvider
	npmProvider := providers.NewNpmProvider()
	providerMap[providerNpm] = npmProvider
	provider.Register(providerNpm, npmProvider, resource.KindNpmPackages)

	// GoProvider
	goProvider := providers.NewGoProvider()
	providerMap[providerGo] = goProvider
	provider.Register(providerGo, goProvider, resource.KindGoPackages)

	// CargoProvider
	cargoProvider := providers.NewCargoProvider()
	providerMap[providerCargo] = cargoProvider
	provider.Register(providerCargo, cargoProvider, resource.KindCargoPackages)

	// AISkillProvider
	aiSkillProvider := providers.NewAISkillProvider()
	providerMap[providerAISkill] = aiSkillProvider
	provider.Register(providerAISkill, aiSkillProvider, resource.KindAISkillPackages)

	// PartialFileProvider
	partialFileProvider := providers.NewPartialFileProvider()
	providerMap[providerPartialFile] = partialFileProvider
	provider.Register(providerPartialFile, partialFileProvider, resource.KindManagedFilePartial)

	// AppStoreProvider
	appStoreProvider := providers.NewAppStoreProvider()
	providerMap[providerAppStore] = appStoreProvider
	provider.Register(providerAppStore, appStoreProvider, resource.KindAppStoreApps)

	// GitProvider
	gitProvider := providers.NewGitProvider()
	gitProvider.DiscoverRoots = cfg.Discover.GitRoots
	providerMap[providerGit] = gitProvider
	provider.Register(providerGit, gitProvider, resource.KindGitRepositories)

	uvProvider := providers.NewUvProvider()
	providerMap[providerUv] = uvProvider
	provider.Register(providerUv, uvProvider, resource.KindUvTools)

	herdrProvider := providers.NewHerdrProvider()
	providerMap[providerHerdr] = herdrProvider
	provider.Register(providerHerdr, herdrProvider, resource.KindHerdrPlugins)

	herdrIntProvider := providers.NewHerdrIntegrationProvider()
	providerMap[providerHerdrInt] = herdrIntProvider
	provider.Register(providerHerdrInt, herdrIntProvider, resource.KindHerdrIntegrations)

	editorProvider := providers.NewEditorProvider()
	providerMap[providerEditor] = editorProvider
	provider.Register(providerEditor, editorProvider, resource.KindEditorExtensions)

	defaultsProvider := providers.NewDefaultsProvider()
	providerMap[providerDefaults] = defaultsProvider
	provider.Register(providerDefaults, defaultsProvider, resource.KindMacOSDefaults)

	launchdProvider := providers.NewLaunchdProvider()
	providerMap[providerLaunchd] = launchdProvider
	provider.Register(providerLaunchd, launchdProvider, resource.KindLaunchAgents)

	return &Engine{
		Config:          cfg,
		TemplateContext: tctx,
		StateBackend:    backend,
		Providers:       providerMap,
	}, nil
}
