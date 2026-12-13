# AGENTS.md

nim is a declarative dotfiles and machine setup manager. It reads YAML
manifests, compares them with saved state and applies the difference through
typed providers: Terraform-style `plan` and `apply`, including removals.

User docs: https://wasilak.github.io/nim/ (source in `site/`).

## Layout

| Path | What |
|------|------|
| `main.go`, `cmd/` | Cobra CLI. `cmd/root.go` has the root, `--version` and `plan`. Every other command registers itself in the `init()` of its own file. |
| `pkg/resource/` | Manifest kinds. The kind registry is `constructors` in `unmarshal.go` (`resource.New`, `resource.Kinds`). |
| `pkg/providers/` | One provider per kind (files, brew, npm, go, cargo, git, launchd, defaults, ...). |
| `pkg/engine/`, `pkg/graph/` | Plan and apply, dependency graph. |
| `pkg/state/` | State backends: local JSON and S3. |
| `pkg/config/` | Machine config `~/.nim/config.yaml`, template rendering (Go templates + Sprig). |
| `pkg/profiles/`, `pkg/facts/` | Profiles chosen from facts (`nim whoami`). |
| `tools/docgen/` | Generates the reference docs, the JSON Schema and the kudos cards from the code. |
| `tools/check_context_usage_test.go` | Fails on `context.Background()` in `pkg/`. |
| `ci/` | Dagger pipeline (separate Go module), used by `make` and GitHub Actions. |
| `site/` | Docusaurus docs site, deployed to GitHub Pages by `.github/workflows/docs.yml`. |
| `docs/` | Guides not yet moved to the site, and design notes (`YYYY-MM-DD-*.md`). |

## Gates

Run these before you push:

```bash
gofmt -l . ; go vet ./... ; go test ./...
make site-build            # when you change site/ or anything docgen reads
```

- `go test ./...` includes `tools/docgen`. It fails when a manifest field, a
  kind or a command has no docs, and when the generated files in `site/` are
  out of date. Fix: write the docs, then run `make docs`.
- Integration tests: `go test -tags integration ./...` (files named
  `*_integration_test.go`, build tag `integration`).
- CI (`.github/workflows/ci.yml`) runs the Dagger pipeline: vet, test, build.
- The site build fails on broken links (`onBrokenLinks: 'throw'`).

## Conventions

- Go version from `go.mod`. CGO is off; binaries are static.
- Prefer no new dependencies. Tests use the stdlib `testing` package only,
  table-driven, fakes named `fake<Type>`, `mock<Type>` or `noop<Type>`.
- Errors: wrap with `fmt.Errorf("context: %w", err)`. No panics in `pkg/`.
  Sentinel errors are package-level `var` for `errors.Is`.
- Context: `context.Context` is the first parameter of any function that does
  I/O. No `context.Background()` in `pkg/`.
- Logging: `log/slog` with key-value pairs. No logging in `pkg/graph/` and
  `pkg/state/`; the caller logs.
- Docs comments: exported symbols have godoc. New packages open with
  `// Package x ...`.
- Files `snake_case.go`; constructors `New<Type>(ctx, ...) (*T, error)`.
- A resource without `metadata.namespace` must keep working as before.

## Definition of done

A user-visible change is done when all of these are true:

1. Code and tests are in, and the gates pass.
2. Every new manifest field has a doc comment on the struct field. Every new
   kind has a doc comment on its type and an entry in `constructors`.
3. Every new command has `Short` and `Example`; every flag has a usage text.
4. `make docs` ran and its output is committed.
5. A guide or `site/docs/intro.mdx` explains it, when a reference page alone
   is not enough.

## Generated files: do not edit by hand

- `site/docs/reference/**` (kinds, CLI), `site/static/schema/manifest.schema.json`,
  `site/src/data/kudos.json`: from `make docs`.
- `site/versioned_docs/`, `site/versioned_sidebars/`, `site/versions.json`,
  `site/static/schema/vX.Y/`: from `make docs-version`.
- `CHANGELOG.md`: from `make changelog` (git-cliff, `cliff.toml`).

## Commits

Use Conventional Commits (`feat:`, `fix:`, `docs:`, `refactor:`, `test:`,
`chore(deps):`, `ci:` ...). git-cliff builds the changelog and the release
notes from them and drops commits that do not follow the format.
`chore(release):` commits are skipped.

## Release

1. Write the release highlights to a file outside the repo (`notes.txt`).
2. `make docs-version V=X.Y` (a patch release retakes the snapshot of its minor).
3. `make changelog TAG=vX.Y.Z MSG_FILE=notes.txt`
4. Commit `chore(release): vX.Y.Z`. Fetch and rebase first: Renovate merges
   to `main` on its own. Push and wait for CI and Docs to pass.
5. `git tag -a vX.Y.Z -F notes.txt && git push origin vX.Y.Z`. CI builds four
   zips and writes the release body with git-cliff; the highlights come from
   the tag message.
6. Update the Homebrew formula `nim-cli` in `wasilak/homebrew-tap`
   (`./update-tap --formula nim-cli` in that repo).
