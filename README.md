# Nim 🏠⚡

> **Declarative dotfiles management for developers who treat their environment like infrastructure.**

[![Go Version](https://img.shields.io/badge/go-1.27+-00ADD8?style=flat&logo=go)](https://golang.org/)
[![License](https://img.shields.io/badge/license-GPL--3.0-blue.svg)](LICENSE)
[![Docs](https://img.shields.io/badge/docs-wasilak.github.io%2Fnim-ff4fd8?style=flat)](https://wasilak.github.io/nim/)

📖 **Docs: [wasilak.github.io/nim](https://wasilak.github.io/nim/)**: getting started, every manifest field and every command.

<p align="center">
  <a href="#glitchy"><img src="site/static/img/glitchy.svg" alt="Glitchy, the nim unicorn: nim plan wants to give him legs and a straight horn, nim apply says leave him" width="760"></a>
</p>

Nim brings Terraform-inspired workflows to your dotfiles. Declare your desired state in YAML, compute diffs, and apply changes — including **clean removals** when you stop using a tool.

```bash
$ nim plan          # See what would change
$ nim apply --confirm  # Apply with confidence
```

## Why Nim?

| Feature | Chezmoi | Nim |
|---------|---------|-----|
| Forward sync | ✅ | ✅ |
| **Clean removals** | ❌ | ✅ |
| **Package management** | ❌ | ✅ |
| **Namespace support** | ❌ | ✅ |
| Drift detection | ❌ | ✅ |
| State tracking | ❌ | ✅ |

Traditional dotfile managers (chezmoi, stow) apply changes forward but never clean up. Nim tracks every managed resource — when you remove it from config, Nim removes it from your system.

## Highlights

- **Targets with completion** — `nim apply -t <TAB>`, `-t @drifted`, or pick interactively with `-i`; fzf is built in (also on TAB in zsh), nothing to install.
- **Ignore markers** — `nim:ignore-start` / `nim:ignore-end` / `nim:ignore-line` keep machine-local lines out of diffs and apply.
- **Handlers** — `notify` / `onChange` run `skhd --reload`, `killall Dock` and friends once, only when something changed.
- **Profiles from machine facts** — `profiles.yaml` picks `private` or `work` from hostname, MDM enrollment and your own checks; `nim whoami` explains it.
- **`nim discover`** — find installed-but-unmanaged packages, files and repos, and write manifests for them.
- **`nim capture`** — copy local edits back into the repo, including templated files (literal text is patched; values are pointed out).
- **`nim why`** — where a file or package is declared, why it is (not) active, its dependencies, state and git history.
- **`nim.lock`** — record package versions and reinstall the same ones on a new machine.

## Quick start

```bash
# Install
brew install wasilak/tap/nim-cli
# or: go install github.com/wasilak/nim@latest

# Initialize
nim init

# Define resources in ~/.config/nim/resources/
# ...

# Preview & apply
nim plan
nim apply --confirm
```

## Modules

Split your manifests into modules: local directories or git repositories pinned
in `nim.lock`, shared between machines and teams. See the
[Modules guide](https://wasilak.github.io/nim/docs/modules).

## Supported resources

| Kind | Description | Docs |
|------|-------------|------|
| `AppStoreApps` | Mac App Store apps (via `mas`) | [→](https://wasilak.github.io/nim/docs/reference/kinds/appstoreapps) |
| `AISkillPackages` | AI skill packages | [→](https://wasilak.github.io/nim/docs/reference/kinds/aiskillpackages) |
| `CargoPackages` | Rust CLI tools | [→](https://wasilak.github.io/nim/docs/reference/kinds/cargopackages) |
| `EditorExtensions` | VS Code / Cursor extensions | [→](https://wasilak.github.io/nim/docs/reference/kinds/editorextensions) |
| `GitRepositories` | Git checkouts | [→](https://wasilak.github.io/nim/docs/reference/kinds/gitrepositories) |
| `GoPackages` | Go CLI tools | [→](https://wasilak.github.io/nim/docs/reference/kinds/gopackages) |
| `Handler` | Command run after apply when a notifying resource changed | [→](https://wasilak.github.io/nim/docs/reference/kinds/handler) |
| `HerdrIntegrations` | Herdr agent integrations | [→](https://wasilak.github.io/nim/docs/reference/kinds/herdrintegrations) |
| `HerdrPlugins` | Herdr plugins from GitHub | [→](https://wasilak.github.io/nim/docs/reference/kinds/herdrplugins) |
| `HomeBrewCasks` | Homebrew casks | [→](https://wasilak.github.io/nim/docs/reference/kinds/homebrewcasks) |
| `HomeBrewPackages` | Homebrew formulae | [→](https://wasilak.github.io/nim/docs/reference/kinds/homebrewpackages) |
| `HomeBrewTaps` | Homebrew taps | [→](https://wasilak.github.io/nim/docs/reference/kinds/homebrewtaps) |
| `LaunchAgents` | launchd agents | [→](https://wasilak.github.io/nim/docs/reference/kinds/launchagents) |
| `MacOSDefaults` | macOS defaults (Dock, Finder, …) | [→](https://wasilak.github.io/nim/docs/reference/kinds/macosdefaults) |
| `ManagedFile` | Files with templating | [→](https://wasilak.github.io/nim/docs/reference/kinds/managedfile) |
| `ManagedFilePartial` | Key-level file management | [→](https://wasilak.github.io/nim/docs/reference/kinds/managedfilepartial) |
| `NpmPackages` | Global npm packages | [→](https://wasilak.github.io/nim/docs/reference/kinds/npmpackages) |
| `UvTools` | Python CLI tools (uv / pipx) | [→](https://wasilak.github.io/nim/docs/reference/kinds/uvtools) |

Every field of every kind, generated from the code: [manifest reference](https://wasilak.github.io/nim/docs/reference/kinds). Add this line to a manifest for completion and validation in editors that use yaml-language-server:

```yaml
# yaml-language-server: $schema=https://wasilak.github.io/nim/schema/manifest.schema.json
```

## Example

```yaml
# ~/.config/nim/resources/dev-tools.yaml
apiVersion: github.com/wasilak/nim/v1
kind: HomeBrewPackages
metadata:
  name: core-tools
spec:
  formulae:
    - name: git
    - name: ripgrep
    - name: neovim
---
apiVersion: github.com/wasilak/nim/v1
kind: HomeBrewCasks
metadata:
  name: apps
spec:
  casks:
    - name: raycast
    - name: rectangle
---
apiVersion: github.com/wasilak/nim/v1
kind: ManagedFile
metadata:
  name: gitconfig
spec:
  source: |
    [user]
        name = {{ .Values.full_name }}
        email = {{ .Values.email }}
  destination: ~/.gitconfig
  mode: "0644"
  template: true
```

## Documentation

- **[Docs site](https://wasilak.github.io/nim/)**: getting started, [manifest reference](https://wasilak.github.io/nim/docs/reference/kinds), [CLI reference](https://wasilak.github.io/nim/docs/reference/cli)

- **[Resources](docs/resources.md)** — all resource kinds with YAML examples
- **[Architecture](docs/architecture.md)** — how Nim works (Mermaid diagrams)
- **[Configuration](docs/configuration.md)** — config.yaml, values.yaml, state backends
- **[Namespaces](docs/namespaces.md)** — per-machine resource sets
- **[Profiles](docs/profiles.md)** — machine facts, `profiles.yaml`, migrating from env vars
- **[Lockfile](docs/lockfile.md)** — `nim.lock`, enforced and recorded versions
- **[CLI guide](docs/cli-reference.md)** — targets, completion, discover, capture, why

## Development

```bash
git clone https://github.com/wasilak/nim.git
cd nim
go build -o nim .
go test ./...
make docs        # regenerate the reference pages and the JSON Schema from the code
make site-dev    # preview the docs site (needs Node; run make site-install once)
```

## Glitchy

That unicorn at the top is **Glitchy**, the nim mascot, declared in YAML. His
`.Values.legs` was undefined, his horn is wobbly and his sanity is not really
found. `nim plan` wants to fix him. He's fine. Leave him. 🦄
He lives on the [docs site](https://wasilak.github.io/nim/) and its 404 page, and turns
up in some of the "no changes" cards.

## License

[GPL-3.0](LICENSE) — free to use, change and share; changes you distribute must stay under GPL-3.0. Provided without any warranty or liability (sections 15–16).