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
nim apply                   # Dry-run apply (default)
nim apply --confirm         # Actually apply changes
nim apply --diff            # Show diffs during apply
nim apply --no-handlers     # Apply without running onChange handlers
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
| `Kind/Group[Item]` | `'HomeBrewTaps/taps[stigoleg/homebrew-tap]'` | one item (brackets, because item names can contain `/`) |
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

With fzf on `PATH`, the picker is fzf with a diff preview of the highlighted
item (`nim plan --diff -t <ID>`). TAB selects several items. Without fzf, a
built-in list opens: type to filter, SPACE to select, ENTER to confirm, ESC to
cancel. ENTER with nothing selected picks the item under the cursor. Set
`ui.picker` or `NIM_PICKER` to `auto`, `fzf` or `builtin`. The picker needs a
terminal; in a pipe or CI, `-i` fails.

### Shell completion

`--target` values and the ID arguments of `state remove` and `state move`
complete with TAB: kinds first, then `Kind/Group`, then items with their status
and manifest location (`drifted · resources/10-shell/zsh.yaml:4`).

```bash
# zsh (add to ~/.zshrc)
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

## Other

```bash
nim version     # Print version
nim stats        # Show resource statistics
nim stats --all  # Include coverage (installed vs tracked)
```