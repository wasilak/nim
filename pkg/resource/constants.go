package resource

const (
	// Homebrew resource kinds (greenfield)
	KindHomeBrewPackages   = "HomeBrewPackages"
	KindHomeBrewCasks      = "HomeBrewCasks"
	KindHomeBrewTaps       = "HomeBrewTaps"
	KindNpmPackages        = "NpmPackages"
	KindGoPackages         = "GoPackages"
	KindCargoPackages      = "CargoPackages"
	KindManagedFile        = "ManagedFile"
	KindAISkillPackages    = "AISkillPackages"
	KindAppStoreApps       = "AppStoreApps"
	KindManagedFilePartial = "ManagedFilePartial"
	KindGitRepositories    = "GitRepositories"
	KindUvTools            = "UvTools"
	KindEditorExtensions   = "EditorExtensions"
	KindMacOSDefaults      = "MacOSDefaults"
	KindLaunchAgents       = "LaunchAgents"
	KindHerdrPlugins       = "HerdrPlugins"
	KindHerdrIntegrations  = "HerdrIntegrations"
	// KindHandler is a command that runs once after an apply when a resource
	// that notifies it changed. It has no provider and no state.
	KindHandler = "Handler"
	// KindModule declares a child module (a directory or a git repository
	// with the layout of the dotfiles root). It has no provider and no state.
	KindModule = "Module"
)

// IsBrewKind reports whether the provided kind corresponds to the
// Brew/Homebrew package resource types (legacy or new name).
func IsBrewKind(k string) bool {
	return k == KindHomeBrewPackages || k == KindHomeBrewCasks || k == KindHomeBrewTaps
}
