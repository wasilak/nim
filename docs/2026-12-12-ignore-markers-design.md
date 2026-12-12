# Ignore markers for ManagedFile — design

Status: accepted (2026-12-12). Decisions: on by default; single-line marker included.

## Problem

Some managed files hold sections that another program or the user changes on the machine.
Examples: an app writes a token or "last opened" path into its config; a work laptop adds a
local `PATH` line to `.zshrc`. Today any byte change makes `nim plan` report `content changed`,
show a diff and overwrite the local edit on `apply`.

Goal: mark regions in a text file that nim does not compare, does not show in the diff and
does not overwrite.

## User-facing behaviour

Source file (in the dotfiles repo):

```sh
export EDITOR=nvim
# nim:ignore-start
# (machine-local lines go here; nim keeps whatever the destination has)
# nim:ignore-end
alias ll='ls -la'
```

- Markers are matched as a substring of a line, so any comment syntax works:
  `# nim:ignore-start`, `// nim:ignore-start`, `<!-- nim:ignore-start -->`, `; nim:ignore-start`.
- The marker lines themselves are managed (they must exist in both files).
- Single-line form: a line containing `nim:ignore-line` is ignored as a whole. Example:
  `export GITHUB_TOKEN=xxx  # nim:ignore-line`. The destination's version of that line is kept.
  Lines match by position among ignore-line lines (1st with 1st), like regions.
- Lines between a start and end marker belong to the destination. nim never changes them.
- When the destination does not exist yet, nim writes the source block as the seed content.

### Configuration (precedence: file entry > resource spec > global config > default)

```yaml
# ~/.nim/config.yaml
files:
  ignoreMarkers:
    start: "nim:ignore-start"   # default
    end: "nim:ignore-end"       # default
    line: "nim:ignore-line"     # default
```

```yaml
kind: ManagedFile
spec:
  ignoreMarkers:                # optional, whole resource
    start: ">>> local"
    end: "<<< local"
  files:
    - destination: ~/.zshrc
      sourceFile: shell/zshrc
      ignoreMarkers:            # optional, one file
        disabled: true          # opt out, e.g. a file that documents the markers
```

Default is on: a file without marker lines behaves exactly as today (zero breaking change).
Only files that contain the literal `nim:ignore-start` change behaviour.

## Core algorithm: merge, then compare

One pure function drives plan, diff, apply and state:

```go
// pkg/textregion (new package, no I/O)
type Markers struct{ Start, End, Line string }
func Regions(content []byte, m Markers) ([]Region, error)       // validates pairs
func Merge(source, dest []byte, m Markers) ([]byte, error)      // source with dest's region bodies
func Mask(content []byte, m Markers) ([]byte, error)            // region bodies removed, for hashing
```

- `Merge(source, dest)` = source, with each region body replaced by the matching region
  body from dest. Regions match by position (1st with 1st). An optional label after the
  marker (`nim:ignore-start gpg`) matches by label instead, so reordering is safe.
- Plan: `desired := Merge(source, dest)`; compare `sha256(desired)` with `sha256(dest)`.
  An edit only inside a region gives `desired == dest`, so the item is in sync.
- Diff (`--diff`): `OldContent = dest`, `NewContent = desired`. The diff shows only managed lines.
- Apply: re-read dest at apply time, run `Merge` again (the file can change between plan and
  apply), write the result.
- State checksum: `sha256(Mask(dest))`. The fallback drift check in `compareGroupItems`
  (state checksum vs disk) then also ignores region edits.

### Errors and edge cases

| Case | Behaviour |
|---|---|
| Unbalanced or nested markers in source | Plan error for that item (`ignore markers unbalanced at line N`) |
| Same in destination | Plan warning; treat destination regions as empty; diff shows full file |
| Region count/labels differ between source and dest | Unmatched source regions use the source body; plan warning |
| Destination missing | Write source as-is (seed) |
| Binary file (NUL byte in first 8 KiB) | Skip region handling |
| CRLF line endings | Split on `\n`, keep `\r` as part of the line; markers still match |
| `template: true` | Merge runs on the rendered content |
| Generator-produced files | Same path; generator gets an optional `ignoreMarkers` field |

## Code changes

| File | Change |
|---|---|
| `pkg/textregion/region.go` (new) | `Markers`, `Regions`, `Merge`, `Mask`, table-driven tests |
| `pkg/resource/file.go` | `IgnoreMarkers *IgnoreMarkersSpec` on `ManagedFileSpec`, `FileSpec`, `GeneratorSpec`; copy into `FileItemExtra` in `ToGroup`; validation (start != end, both non-empty) |
| `pkg/config/config.go` | `Files.IgnoreMarkers` global default |
| `pkg/providers/file.go` | `desiredContent(fe)` helper; `compareGroupItems`, the `showDiff` block and `applyGroupAddition` use `Merge`; `hashFile` → masked hash |
| `pkg/engine/apply.go`, `cmd/state.go` | Replace the 3 copies of inline `sha256` with one `providers.FileChecksum(path, markers)` |
| `docs/resources.md`, `docs/configuration.md`, `pb-nim` skill | Document the markers |

## Tasks

1. `pkg/textregion` with tests: balanced, nested, unbalanced, labels, CRLF, empty region, region at EOF without trailing newline, ignore-line (alone, inside a region = error, count mismatch).
2. Spec + config fields, resolution of precedence, validation tests.
3. File provider: merge in plan / diff / apply; tests in `file_test.go` (edit inside region → in sync; edit outside → modification; diff excludes region).
4. Unified checksum helper; update apply and `state import`.
5. Plan display: show `(N ignored regions)` next to the item, so the user sees why a known edit is not reported.
6. Docs and an e2e scenario in `docs/e2e-test-guide.md`.

## Decisions

1. On by default. Markers are specific enough to not appear by accident; opt out per file with `ignoreMarkers.disabled: true`.
2. Single-line marker `nim:ignore-line` is part of the first version.
3. Open: should `ManagedFilePartial` (JSON/YAML) get an `ignoreKeys` list for the same use case?
