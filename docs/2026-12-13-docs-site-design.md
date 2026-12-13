# Docs site design (GitHub Pages)

Status: accepted, decisions below.

## Goals

1. A landing page and guides that show new users how easy nim is.
2. A reference page for every CLI command, with examples.
3. A full "API" reference for every manifest kind: every field, type,
   allowed values, default, and an example.
4. As much as possible generated from the code, so it cannot drift.
5. Versioned: `latest` built from `main`, one build per release tag, a
   version switcher.
6. A changelog page, plus generated release notes for every tag.
7. `AGENTS.md`: how to develop in this repo, including how to document
   every new feature.

## Current state (checked 2026-12-13)

- Docs: `README.md`, `docs/*.md`, `docs/resources/*.md` (~2500 lines).
- Repo is public. GitHub Pages is not enabled.
- Release: `.github/workflows/ci.yml` on `v*` tags,
  `softprops/action-gh-release` with `generate_release_notes: true`
  (GitHub's PR-based notes; nim pushes to main without PRs, so the notes are
  close to empty). No `CHANGELOG.md`.
- Commits follow Conventional Commits (`feat(scope):`, `fix(scope):`).
- Look of the CLI: rainbow per-character titles and rotating witty
  "nothing to do" kudos cards (`pkg/ui/nochanges.go`), purple box border,
  embedded fzf picker. No mascot, logo or image exists in the repo.
- Manifest structs (`pkg/resource/*.go`) have `yaml` tags, `validate` tags
  (`required`, `oneof=...`) and doc comments on most fields. Some fields have
  no comment (e.g. `GitRepo.Lock`, `Submodules`, `Notify`).
- 10 of 34 command files set Cobra `Example:`.

## Tool choice

| Tool | Versioning | Fit | Verdict |
|---|---|---|---|
| **Starlight** (Astro, MIT) | none built in; plugin `starlight-versions` archives old docs as folders in the source tree, pre-1.0 | component overrides (Header, Footer, ...), MDX, Expressive Code, search (Pagefind) built in; you have shipped it to Pages before | **recommended** |
| Docusaurus (MIT) | built in, also folder snapshots | React, heavier, more config | ok, no gain for us |
| Material for MkDocs + mike | mike = one build per version in `gh-pages` subfolders | in maintenance mode since Nov 2025, successor Zensical is young | no |
| VitePress | none | lighter than Starlight, fewer docs features | no |

Both built-in versioning approaches (Docusaurus, `starlight-versions`) copy
old docs into the source tree. We want the opposite: **build each tag from
its own commit**. That is the "mike" model and it does not need a plugin:

```
gh-pages branch
├── index.html          → redirect to /latest/ (or the newest release)
├── versions.json       → [{"id":"latest","ref":"main"},{"id":"v0.25","ref":"v0.25.1"}, ...]
├── latest/             → built from main on every push
├── v0.25/              → built from the newest v0.25.x tag
└── v0.24/
```

- Each build sets Astro `base: '/nim/<version>/'`.
- A small override of Starlight's `Header` (or `SiteTitle`) adds the
  version dropdown. It fetches `/nim/versions.json` at runtime, so old
  builds also see newer versions without a rebuild.
- A CI job checks out `gh-pages`, replaces one folder, updates
  `versions.json`, and pushes. Pages is served from the `gh-pages` branch
  (not the Actions artifact mode, which replaces the whole site on each
  deploy).

## Generated content (the "API" part)

Swagger/OpenAPI describes HTTP APIs. nim manifests are YAML documents, so
the right format is **JSON Schema**:

```
pkg/resource/*.go ──(go/parser: structs, yaml + validate tags, doc comments)──┐
                                                                             ├─► schema/<kind>.json   (JSON Schema)
                                                                             └─► site/src/content/docs/reference/kinds/<kind>.mdx
cmd/*  ──(walk the Cobra command tree: Use, Short, Long, Example, flags)──────► site/src/content/docs/reference/cli/<cmd>.mdx
```

- `tools/docgen` (Go, stdlib `go/parser` + `go/doc` + `reflect`, no new
  dependency): one program, run by `make docs` and in CI.
- From each field: name, type, required, allowed values (`oneof`), default
  (from the comment, `Default: ...`), description (doc comment).
- **CI gate:** docgen fails when an exported manifest field or a command has
  no description or no example. That is how "every new feature is
  documented" is enforced, not only written down.
- CI also fails when the generated files differ from the committed ones
  (`git diff --exit-code`), so the docs PR always contains them.
- Bonus from JSON Schema: editor autocomplete and validation in manifests
  with one line at the top of the file
  (`# yaml-language-server: $schema=https://wasilak.github.io/nim/latest/schema/git-repositories.json`).
  `nim init` can write that line.
- Examples on kind pages come from real, tested manifests
  (`docs/examples/*.yaml`), which a Go test loads and validates. Examples
  never rot.

## Site structure

```
/                       landing: hero, 30-second demo (asciinema or a typed-out
                        terminal), "why nim", plan → apply in 3 steps
/start/                 install, first manifest, first apply
/guides/                how-tos: profiles & facts, templates & generators,
                        capture, fzf picker & completion, lockfile,
                        handlers, migrating from stow/chezmoi
/concepts/              plan/apply, state, targets, namespaces, ignore markers
/reference/cli/         one page per command (generated)
/reference/kinds/       one page per manifest kind (generated)
/reference/config/      config.yaml, profiles.yaml, values.yaml, facts
/changelog/             CHANGELOG.md rendered
```

Hard-to-grasp features get a "what problem does it solve" box first, then a
before/after terminal session. Example for `capture`: "You changed a file by
hand. capture copies the change back into your dotfiles, into the right
template, so the next apply does not undo it."

## Look and feel

Terminal-first, but colourful:

- Dark theme by default, monospace headings, box-drawing borders
  (`╭─╮`) around callouts, a blinking block cursor after the hero title.
- The same rainbow per-character effect as the CLI titles, as a CSS
  gradient on the hero and section titles.
- The kudos cards from `pkg/ui/nochanges.go` rotate on the landing page and
  on the 404 page ("Nothing here. Absolute zero. Scientists are baffled.").
  docgen exports them to JSON, so the site and the CLI share one list.
- Mascot: none exists today. Proposal: an original pink ASCII unicorn that
  blinks and sparkles (CSS animation on a `<pre>`). Optional SVG version
  for the favicon and social card.

## Changelog and release notes

- **git-cliff** (MIT, single binary) reads Conventional Commits and writes
  `CHANGELOG.md` with grouped sections (Features, Fixes, Docs, ...).
- Release flow: `git cliff --tag vX.Y.Z -o CHANGELOG.md` → commit
  `chore(release): vX.Y.Z` → tag → CI. CI runs
  `git cliff --latest --strip header` and uses the output as the GitHub
  Release body (replaces `generate_release_notes`).
- A short hand-written "Highlights" block per release goes into the
  changelog through the tag message or a `docs/releases/vX.Y.md` file
  (decision below).

## AGENTS.md

New `AGENTS.md` in the repo root, `CLAUDE.md` imports it (`@AGENTS.md`), so
there is one source for all agents. Content:

- Stack, layout, build/test/vet gates (`go test ./...`, `go vet ./...`,
  `make docs`, site build).
- Conventions from the current `CLAUDE.md` (errors, context, slog, tests).
- **Definition of done for a feature:** code + test + field/command docs
  (doc comments, `Example:`) + guide or reference page when user-visible +
  example manifest + changelog-worthy commit message.
- Docs workflow: where each page lives, what is generated, how to preview
  (`npm run dev` in `site/`).
- Release checklist: changelog, tag, CI, tap update, docs version.

## CI jobs

| Trigger | Job |
|---|---|
| push to `main` | test, docgen check, build site → `gh-pages:/latest/` |
| tag `vX.Y.Z` | release binaries, release notes (git-cliff), build site → `gh-pages:/vX.Y/`, update `versions.json` |
| PR (if ever used) | build site only, no deploy |

## Phases

1. `tools/docgen` + JSON Schema + CI gate; fill missing doc comments and
   `Example:` fields.
2. `site/` with Starlight, theme, landing, guides migrated from `docs/`.
3. Versioned deploy to `gh-pages` + version switcher.
4. git-cliff, `CHANGELOG.md`, release notes in CI.
5. `AGENTS.md`, slim `CLAUDE.md`, README links to the site.

## Decisions (2026-12-13)

1. Versions per minor: `v0.24/`; a patch tag rebuilds its minor folder.
2. Mascot: original pink ASCII unicorn (blink + sparkle), SVG for favicon
   and social card.
3. `docs/*.md` user docs move into `site/` (one source). Dated design notes
   stay in `docs/`. README stays short and links to the site.
4. Release highlights come from the annotated tag message; git-cliff puts
   them on top of the generated section.
5. Root URL redirects to the newest release; `latest` (main) is labelled
   unstable in the switcher. (Default chosen, not asked.)

## Sources

- Starlight component overrides and `base` handling: context7 `/withastro/starlight`.
- `starlight-versions` (folder-based, pre-1.0): https://starlight-versions.vercel.app/guides/about-versioning
- Material for MkDocs maintenance mode / Zensical: https://squidfunk.github.io/mkdocs-material/blog/2025/11/05/zensical/
