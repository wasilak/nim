# Command Reference

## Setup

```bash
nim init              # Initialize configuration directory
nim doctor            # Check system prerequisites
nim doctor --check-env-usage  # List templates that read unset .Env variables
nim whoami            # Active profile and why; --facts prints machine facts
```

Global flag: `--profile NAME` forces a profile (beats `NIM_PROFILE` and
`profiles.yaml`). See [profiles.md](profiles.md).

## Core workflow

```bash
nim plan                    # Show what would change (dry-run)
nim plan --diff             # Show inline file diffs
nim plan --target KIND/name # Limit to a specific resource
nim plan --target /pattern/ # Target with regex (e.g., /Brew.*/)
nim plan --detailed-exitcode  # Exit 0 = no changes, 2 = changes, 1 = error
nim apply                   # Dry-run apply (default)
nim apply --confirm         # Actually apply changes
nim apply --diff            # Show diffs during apply
nim apply --no-handlers     # Apply without running onChange handlers
nim apply --frozen-lock     # Fail if the apply would change nim.lock
```

## Lock

```bash
nim lock                  # Record installed versions in nim.lock
nim lock update [TARGET]  # Re-record some items (after upgrading them)
nim lock verify           # Exit 2 when installed versions differ from nim.lock
```

See [lockfile.md](lockfile.md).

## Capture

`nim capture` is the reverse of apply: it copies local edits of a managed file
back into the dotfiles repo.

```bash
nim capture ~/.zshrc                       # show the diff, ask, write
nim capture 'ManagedFile/git' --dry-run     # every file of a resource, no writes
nim capture ~/.zshrc --yes --git-add --commit -m "zsh: add alias"
```

| Source | What capture writes |
|---|---|
| `sourceFile`, `template: false` | the source file |
| `source: \|` (inline) | the block in the manifest, in place; the rest of the file is byte-identical |
| `template: true`, generators | literal template text; parts from `{{ ... }}` are reported (see below) |

### Templated files

For `template: true` (and `generator.template`), capture renders the template
with source mapping: every output byte is traced to literal template text or
to a `{{ ... }}` action.

- A changed line that comes only from literal text is patched in the template.
- A changed line that comes from an action is not written. Capture prints the
  template line and, for a simple `{{ .Values.x }}`, the `values.yaml` key and
  line, e.g. `zshrc.tmpl:1: {{ .Values.editor }} (value comes from values.yaml key editor at values.yaml:12)`.
- Literal text inside `if`/`with` branches is patched; text inside `range` is
  treated as an action (it repeats).
- `{{ template }}`/`{{ define }}` across files is not followed.
- After patching, the template is rendered again and must produce exactly the
  expected output; otherwise nothing is written.
- Generator files from `sourceFilePattern` are copied raw, so capture writes
  them back like a plain `sourceFile`.

Summary example: `2 hunk(s): 1 patched in zshrc.tmpl, 1 need a manual change`.

- Ignored regions and lines (`nim:ignore-*`) are never copied into the repo;
  the source keeps its own region bodies.
- If an inline block contains template expressions, capture shows the change
  and asks you to edit the manifest by hand.
- After writing, capture runs a plan for the item and warns if it is not in sync.
- `--git-add` stages and `--commit -m` commits the written files in the
  dotfiles repo. Capture never pushes.
- Capture refuses binary files, missing destinations and non-`ManagedFile` items.

## Why

```bash
nim why ~/.zshrc                       # by destination path (~ and symlinks resolved)
nim why ripgrep                        # by name, across every kind
nim why 'HomeBrewPackages/cli[ripgrep]'
nim why ripgrep --output json
```

For each match: whether it is active here (and why not: for a `metadata.when`
condition, `why` prints the condition and the facts of this machine that it
reads), the manifest and line that declare it, the generator values entry, the template or source file,
`dependsOn` and the resources that depend on it, notified handlers, state
(version, checksum, last apply), the lock entry, and the git commit that added
it plus the last commit touching the manifest (skipped outside a git repo).
Items only in state are reported as orphans. An unmanaged path gets the closest
managed directory as a hint.

## Discover

`nim discover` lists what is installed but not managed: not in state and not
declared in any manifest, in any namespace.

```bash
nim discover                                  # every supported kind, as a table
nim discover --kind HomeBrewPackages          # one kind (repeatable)
nim discover --kind ManagedFile --since 30d   # files changed in the last 30 days
nim discover --format yaml                    # ready-to-use manifests on stdout
nim discover --format json
nim discover --write resources/90-discovered  # discovered-<kind>.yaml + copied files
```

| Kind | Source |
|---|---|
| HomeBrewPackages | `brew leaves --installed-on-request` (no dependencies) |
| HomeBrewCasks | `brew list --cask --versions` |
| HomeBrewTaps | `brew tap` |
| NpmPackages | `npm list -g --depth=0 --json` |
| CargoPackages | `cargo install --list` |
| GoPackages | binaries in `go env GOBIN` / `GOPATH/bin` |
| AppStoreApps | `mas list` |
| UvTools | `uv tool list` (or `pipx list --json`) |
| HerdrPlugins | `herdr plugin list --json` (GitHub-installed plugins) |
| HerdrIntegrations | `herdr integration status` (installed integrations) |
| EditorExtensions | `<cli> --list-extensions --show-versions` for code, cursor, codium, … |
| LaunchAgents | plists in `~/Library/LaunchAgents` |
| GitRepositories | repos with an `origin` under `discover.gitRoots` (default `~/git`) |
| ManagedFile | text files ≤ 256 KiB matching `discover.paths` (default `~/.config/*/`, `~/.*rc`, `~/.*profile`, `~/.gitconfig`) |

`AISkillPackages` is not supported: the skills CLI does not report source repos.
`MacOSDefaults` has its own mode: `nim discover --domain com.apple.dock` prints a
manifest with every current key of that domain.

`--write` refuses to overwrite existing files unless `--force`. For files it
copies each one into `DIR/files/<path relative to home>` and writes a
`ManagedFile` with `sourceFile`. Files that look like secrets (names like
`*token*`, `*secret*`, `id_*`, `*.pem`, `.netrc`, `credentials`; content with a
private key, an AWS access key or a token assignment) are listed with a warning
and never copied.

Config (`~/.nim/config.yaml`):

```yaml
discover:
  ignore:
    HomeBrewPackages: ["python@*"]   # name globs per kind
  paths: [".config/*/", ".*rc"]      # file globs relative to home
  gitRoots: ["~/git", "~/work"]      # where GitRepositories discovery looks (default ~/git)
```

## Handlers

```bash
nim handlers list             # Handlers, their command and who notifies them
nim handlers list -o json
nim handlers run reload-skhd  # Run one handler now
```

See [resources/handler.md](resources/handler.md).

## Targets

`--target` (`-t`) takes a resource ID. Repeat the flag to select several.

| Form | Example | Selects |
|---|---|---|
| `Kind` | `HomeBrewPackages` | every group of a kind |
| `Kind/Group` | `ManagedFile/zsh` | one group |
| `Kind/Group[Item]` | `'HomeBrewTaps/taps[tapowner/homebrew-tap]'` | one item (brackets, because item names can contain `/`) |
| `/regex/` | `/Brew.*/` | IDs matching a case-insensitive regex |
| `@changed` | `@drifted`, `@pending`, `@orphan` | items with that status in the last `nim plan` |

`@changed` is `@drifted` + `@pending` + `@orphan`. The status comes from the last
`nim plan` or `nim apply`; run `nim plan` to refresh it. In zsh, quote IDs that
contain `[`.

### Interactive picker

```bash
nim plan -i                 # pick targets, then plan them
nim apply -i                # pick targets, then apply (with the usual confirmation)
nim apply -t '?'            # same as -i
nim apply -t '?' -t Kind    # picked IDs plus explicit targets
```

The picker is [fzf](https://github.com/junegunn/fzf), built into nim (nothing
to install). It opens below the prompt, like fzf's Ctrl-R: type to filter, TAB
to select several items, `?` to show the plan diff of the highlighted item,
ENTER to confirm, ESC to cancel. `FZF_DEFAULT_OPTS` (colors, key bindings)
applies. The picker needs a terminal; in a pipe or CI, `-i` fails.

### Shell completion

In zsh, **every TAB** in a `nim` command opens the same built-in fzf below the
prompt, pre-filled with what you typed:

| Where | What fzf lists | Inserted |
|---|---|---|
| after `-t`/`--target` | every resource ID + `@status` targets, with status and manifest | `'A' -t 'B'` |
| `nim plan|apply|diff <TAB>` or on `-i` | the same | `-t 'A' -t 'B'` |
| arguments of `why`, `capture`, `state remove/move/import`, `lock update` | resource IDs | `'A'` |
| commands, flags, `--namespace` (manifests + profiles), `--profile`, `--output`, `--kind`, `--domain`, `--log-level`, … | cobra's completions with descriptions | the value |

A single match is inserted at once, without a window. File paths (and
`--write`) keep the normal zsh completion. `NIM_FZF_TAB=0` turns fzf off.

The standard completion (bash, fish, and zsh with `NIM_FZF_TAB=0`) completes
kinds first, then `Kind/Group`, then items with their status and manifest
location (`drifted · resources/10-shell/zsh.yaml:4`). It also covers the ID
arguments of `state remove`, `state move`, `why` and `capture`.

Homebrew (`brew install wasilak/tap/nim-cli`) installs the zsh completion
file, so TAB works right away (fzf included, from the first TAB). Otherwise:

```bash
# zsh (add to ~/.zshrc, after compinit)
source <(nim completion zsh)
# bash
source <(nim completion bash)
# fish
nim completion fish | source
```

Completion reads a cache in `$XDG_CACHE_HOME/nim` (default `~/.cache/nim`). The
cache is rebuilt when a file under `resources/`, `values.yaml` or the active
namespace changes. Completion never runs a provider. Environment variables
used by templates are not part of the cache key: run `nim plan` after changing
them.

## State management

```bash
nim state list                                         # Show all managed resources
nim state list --output json                           # JSON output
nim state import 'HomeBrewPackages/core-tools[ripgrep]'  # Import existing into state
nim state move HomeBrewPackages/old[pkg] HomeBrewPackages/new[pkg]  # Move item between groups
nim state remove HomeBrewPackages/core-tools[ripgrep]  # Remove from state
nim state pull                                          # Download state from S3 backend
nim state push                                          # Upload state to S3 backend
```

## Output and exit codes

- Commands that print data accept `--output plain|json` (plan/apply/diff also `tree`).
- `NO_COLOR=1` turns off colors. Spinners only run when stdout is a terminal.
- Exit codes: `0` success, `1` error, `2` for `plan --detailed-exitcode` with
  changes and for `lock verify` with mismatches.
- Manifest errors name the file and the line of `metadata.name`.

## Other

```bash
nim --version    # Print version
nim stats        # Show resource statistics
nim stats --all  # Include coverage (installed vs tracked)
```