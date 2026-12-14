# Configuration

## Config file: `~/.nim/config.yaml`

```yaml
# Dotfiles location (default: ~/.config/nim)
dotfiles_root: ~/projects/dotfiles

# State backend (local or S3)
state:
  backend: s3
  s3:
    endpoint: s3.amazonaws.com
    bucket: my-nim-state
    key: state.json
    region: us-east-1
    access_key_id: ${AWS_ACCESS_KEY_ID}
    secret_access_key: ${AWS_SECRET_ACCESS_KEY}

# Log level
log_level: info

# ManagedFile ignore markers (defaults shown); see docs/resources/managedfile.md
files:
  ignoreMarkers:
    start: "nim:ignore-start"
    end: "nim:ignore-end"
    line: "nim:ignore-line"
    disabled: false

# nim discover (see cli-reference.md#discover)
discover:
  ignore:
    HomeBrewPackages: ["python@*"]
  paths: [".config/*/", ".*rc"]
  gitRoots: ["~/git"]

# Private machine facts are opt-in (see "Machine facts" below)
facts:
  collect: [serial, ssid]
  set:                 # static facts for this machine → custom.<name>
    role: homelab

# Use a local directory for a module (see "Develop a module" below)
modules:
  replace:
    corp-certs: ~/git/nim-modules/certs   # key = module path, "team.git" when nested

# UI settings
ui:
  output: plain        # default output format: plain, tree or json
```

### Another dotfiles root: `--root` and `NIM_ROOT`

`--root <dir>` and `NIM_ROOT` set the dotfiles root for one run. Use them to
plan a branch without touching your main checkout, for example a
`git worktree`:

```bash
git -C ~/.config/nim worktree add /tmp/nim-wt my-branch
nim plan --root /tmp/nim-wt
```

The order is: `--root`, then `NIM_ROOT`, then `dotfiles_root` in
`~/.nim/config.yaml`, then `~/.config/nim`. State stays in the state backend of
this machine; `nim.lock`, `values.yaml` and `profiles.yaml` come from the root
you pass.

When the root is a git repository, the plan header shows its branch if that is
not the default branch, and `dirty` when it has uncommitted changes:
`Root: /tmp/nim-wt (branch my-branch, dirty)`. It shows nothing for a clean
root on its default branch. nim never switches branches in the root.

### Develop a module: `modules.replace`

`modules.replace` works like `replace` in `go.mod`. The key is the module path
(`corp-certs`, or `team.git` for the module `git` inside `team`). The value is
a directory with the layout of a module. `~` and `${HOME}` are expanded; the
result must be an absolute path.

```yaml
modules:
  replace:
    corp-certs: ~/git/nim-modules/certs
```

While a replace is active:

- nim loads the module from that directory. It does not fetch the module and
  does not change `nim.lock`. Check out any branch there.
- `nim plan` prints a warning for each replaced module:
  `module.corp-certs replaced by /Users/me/git/nim-modules/certs`.
- `nim module list` shows `yes (<dir>)` in the REPLACED column.
- `--frozen-lock` fails, because the plan does not match what `nim.lock` pins.

The setting belongs to this machine. Keep `~/.nim/config.yaml` out of git.

## Values: `~/.config/nim/values.yaml`

User-defined template variables:

```yaml
user: "{{ .Env.USER }}"
home: "{{ .Env.HOME }}"
hostname: "{{ .OS.Hostname }}"
arch: "{{ .OS.GOARCH }}"
full_name: Piotr
email: piotr@example.com
editor: nvim
```

## Template context

Available variables in resource `source` fields (when `template: true`):

| Variable | Description |
|----------|-------------|
| `{{ .Values }}` | All keys from `values.yaml` |
| `{{ .Env.VAR }}` | Environment variables |
| `{{ .OS.Hostname }}` | System hostname |
| `{{ .OS.GOARCH }}` | Architecture (amd64, arm64) |
| `{{ .OS.GOOS }}` | Operating system (darwin, linux) |
| `{{ .Namespace }}` | Active namespace |
| `{{ .Facts.os.name }}` | Machine facts (see below) |
| `{{ .Profile }}`, `{{ .Profiles }}` | Active profile and active set ([profiles.md](profiles.md)) |
| `{{ if hasProfile "work" }}` | True when the profile is active |

## Machine facts

nim collects facts once per run. Templates read them as `.Facts`; profile rules
(`profiles.yaml`) match on them. `nim whoami --facts` prints them.

| Fact | Source |
|---|---|
| `hostname`, `shortHostname` | `os.Hostname()` |
| `user`, `home`, `uid` | current user |
| `os.name`, `os.version`, `os.build` | `runtime.GOOS`; `sw_vers` on macOS, `/etc/os-release` on Linux |
| `arch` | `runtime.GOARCH` |
| `hardware.model` | `sysctl hw.model` (macOS) |
| `hardware.chassis` | `laptop` when `pmset -g batt` shows an internal battery, else `desktop` (macOS) |
| `hardware.serial` | `ioreg` — only with `facts.collect: [serial]` |
| `mdm.enrolled`, `mdm.server` | `profiles status -type enrollment` (no sudo; macOS) |
| `network.ssid` | `ipconfig getsummary en0` — only with `facts.collect: [ssid]` |
| `brew.prefix` | `brew --prefix` |
| `custom.<name>` | custom facts from `profiles.yaml` and static facts from `facts.set` |

Each collector has a 2 s timeout and runs in parallel. A fact that cannot be
read is left out (run with `--log-level debug` to see why).

```yaml
# ~/.nim/config.yaml: opt in to private facts
facts:
  collect: [serial, ssid]
```

### Static facts (`facts.set`)

Some values differ per machine but cannot be detected: the machine's role,
its location, a team name. Declare them in `~/.nim/config.yaml`. That file is
local to the machine, so the values never go into the shared dotfiles repo.

```yaml
# ~/.nim/config.yaml
facts:
  set:
    role: homelab           # {{ .Facts.custom.role }}
    office:
      city: Warsaw          # {{ .Facts.custom.office.city }}
```

- Static facts live under `custom.<name>`, like custom facts from
  `profiles.yaml`. A fact can move between the two files without template
  changes.
- With the same name in both places, `facts.set` wins. Use it to override a
  computed fact on one machine.
- Names must not contain dots or spaces. Values can be strings, numbers, bools
  or nested maps.

[Sprig template functions](https://masterminds.github.io/sprig/) are available (e.g. `default`, `trim`, `regexMatch`).

## State backends

| Backend | Setting | Description |
|---------|---------|-------------|
| Local | `state.backend: local` | Stores state in `~/.config/nim/state.json` (default; `state.path` changes it) |
| S3 | `state.backend: s3` | Stores state in an S3-compatible bucket |

Manage state with:

```bash
nim state list                   # Show all tracked resources
nim state pull                   # Download from S3
nim state push                   # Upload to S3
nim state import <Kind>/<group>[<item>]  # Import existing item
nim state move <src> <dest>      # Move item between groups
nim state remove <Kind>/<group>[<item>]  # Remove from state
```