# ManagedFile

Manage individual files with templating support — the core resource for dotfiles.

```yaml
apiVersion: github.com/wasilak/nim/v1
kind: ManagedFile
metadata:
  name: zshrc
spec:
  source: |
    # {{ .Values.shell }} config
    export EDITOR={{ .Values.editor }}

  destination: ~/.zshrc
  mode: "0644"
  template: true
```

## Spec fields

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `source` | string | yes* | Inline file content (use `\|` for multi-line) |
| `sourceFile` | string | yes* | Path to external file (relative to dotfiles root) |
| `destination` | string | yes | Absolute path where the file will be rendered |
| `mode` | string | no | Unix file permissions (e.g. `"0644"`, `"0755"`). Default: `"0644"` |
| `template` | bool | no | Enable Go templating with Sprig functions. Default: `false` |
| `ignoreMarkers` | object | no | Override or disable ignore markers (see below). Also allowed on each `files[]` entry and on `generator` |

> *One of `source` or `sourceFile` is required.

## Ignore markers

Some lines of a managed file belong to the machine: a token an app writes, a
work-only `PATH` entry. Mark them, and nim does not compare, diff or overwrite
them.

```sh
export EDITOR=nvim
# nim:ignore-start
# machine-local lines go here; nim keeps whatever the destination has
# nim:ignore-end
export GITHUB_TOKEN=xxx  # nim:ignore-line
alias ll='ls -la'
```

- A marker is found anywhere in a line, so any comment style works:
  `# nim:ignore-start`, `// nim:ignore-start`, `<!-- nim:ignore-start -->`.
- The lines between `nim:ignore-start` and `nim:ignore-end` belong to the
  destination. The marker lines themselves are managed.
- A line that contains `nim:ignore-line` belongs to the destination as a whole.
- Regions match by position (first with first). Add a label to match by name
  instead, so you can reorder them: `# nim:ignore-start gpg`.
- When the destination does not exist, nim writes the source as-is (the region
  body in the source is the seed content).
- `nim plan` shows `(1 ignored region, 1 ignored line)` next to a changed item.
- Markers work on rendered content when `template: true` is set.
- Binary files (a NUL byte in the first 8 KiB) are never merged.

Markers are on by default. A file without marker lines behaves exactly as
before. Errors:

| Problem | Result |
|---|---|
| Unbalanced or nested markers in the source | Plan error for that item, with the line number; the item is skipped |
| The same problem in the destination | Plan warning; the destination regions are not kept |
| A source region has no match in the destination | Plan warning; that region gets the source content |

Override the marker strings, or turn markers off for one file (for example a
file that documents the markers). Precedence: `files[]` entry > resource spec >
generator spec > global `files.ignoreMarkers` in `~/.nim/config.yaml` > defaults.

```yaml
spec:
  ignoreMarkers:          # whole resource
    start: ">>> local"
    end: "<<< local"
  files:
    - destination: ~/.zshrc
      sourceFile: shell/zshrc
    - destination: ~/notes/markers.md
      sourceFile: notes/markers.md
      ignoreMarkers:
        disabled: true    # this file only
```

## Provider details

- **Provider name**: `file`
- **No external CLI dependency**

## Notes

- Templates have access to `{{ .Values }}` (from `values.yaml`), `{{ .Env }}`, `{{ .OS }}`, and `{{ .Namespace }}`.
- `sourceFile` is resolved relative to the dotfiles root (`~/.config/nim` by default).
- When `template: false`, the source is written verbatim without any processing.
- File diffs are shown in plan output when using `--diff`.
- For partial file management (injecting blocks into existing files), see [ManagedFilePartial](managedfile-partial.md).