# Docs site design (GitHub Pages)

Status: accepted, decisions below.

## Goals

1. A landing page and guides that show new users how easy nim is.
2. A reference page for every CLI command, with examples.
3. A full "API" reference for every manifest kind: every field, type,
   allowed values, default, and an example.
4. As much as possible generated from the code, so it cannot drift.
5. Versioned: main as "next (unstable)", a snapshot per release minor, a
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

**Docusaurus 3** (MIT), the same setup as `~/git/secan/docs` and
`~/git/loomae/docs`. Starlight was the first pick, but secan moved away from
it because of frequent random build failures (secan commit `78148b37`,
`docs/MIGRATION.md`). Docusaurus also has native versioning.

| Tool | Versioning | Verdict |
|---|---|---|
| **Docusaurus** | native: `docs:version` snapshots into `versioned_docs/` | **chosen** |
| Starlight | plugin `starlight-versions`, pre-1.0 | flaky builds in secan |
| Material for MkDocs + mike | one build per version in `gh-pages` | maintenance mode |
| VitePress, Retype, Rspress | plugin / proprietary / young | no |

## Versioning (native Docusaurus)

```
site/
├── docs/                         → "next (unstable)", built from main
├── versioned_docs/version-0.25/  → snapshot taken at release
├── versioned_sidebars/
├── versions.json                 → ["0.25", "0.24"]
└── static/schema/                → manifest.schema.json (main), v0.25/ (release copy)
```

- One build from `main` contains all versions. It is deployed as a Pages
  artifact (`actions/deploy-pages`), like secan.
- `lastVersion` = `versions.json[0]`, served at `/nim/docs/`. `current`
  (main) is "next (unstable)" at `/nim/docs/next/` with the unreleased
  banner. Before the first snapshot, `current` is served at `/nim/docs/`.
- Release flow, before tagging: `make docs-version V=0.25` runs
  `docusaurus docs:version 0.25` (a patch release first removes the old
  `0.25` snapshot and takes it again) and copies the schema to
  `static/schema/v0.25/`. The snapshot is committed with the release commit,
  so CI never pushes to `main`.
- `static/` is not versioned, so the per-release schema copy is the stable
  URL for editors.

## Generated content (the "API" part)

Swagger/OpenAPI describes HTTP APIs. nim manifests are YAML documents, so
the right format is **JSON Schema**:

```
pkg/resource/*.go ──(go/parser: structs, yaml + validate tags, doc comments)──┐
                                                                             ├─► site/static/schema/manifest.schema.json
                                                                             └─► site/docs/reference/kinds/<kind>.mdx
cmd/*  ──(walk the Cobra command tree: Use, Short, Long, Example, flags)──────► site/docs/reference/cli/<cmd>.mdx
pkg/ui/nochanges.go ──(ui.NoChangesKudos)─────────────────────────────────────► site/src/data/kudos.json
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
  (`# yaml-language-server: $schema=https://wasilak.github.io/nim/schema/manifest.schema.json`).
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

New `AGENTS.md` in the repo root, one source for all agents. The repo has no
`CLAUDE.md` (removed 2026-12-13; agent tool files stay local). Content:

- Stack, layout, build/test/vet gates (`go test ./...`, `go vet ./...`,
  `make docs`, site build).
- Conventions from the removed `CLAUDE.md` (in git history) (errors, context, slog, tests).
- **Definition of done for a feature:** code + test + field/command docs
  (doc comments, `Example:`) + guide or reference page when user-visible +
  example manifest + changelog-worthy commit message.
- Docs workflow: where each page lives, what is generated, how to preview
  (`make site-dev`).
- Release checklist: changelog, tag, CI, tap update, docs version.

## CI jobs

| Trigger | Job |
|---|---|
| push to `main` | test (incl. docgen up-to-date check), build site, deploy to Pages |
| tag `vX.Y.Z` | release binaries, release notes (git-cliff). The docs snapshot is already in the tagged commit; the push to main deploys it. |
| PR (if ever used) | build site only, no deploy |

## Phases

1. `tools/docgen` + JSON Schema + CI gate; fill missing doc comments and
   `Example:` fields.
2. `site/` with Docusaurus, theme, landing, guides migrated from `docs/`.
3. Pages deploy workflow + `make docs-version` in the release flow.
4. git-cliff, `CHANGELOG.md`, release notes in CI.
5. `AGENTS.md` (done). README links to the site (done).

## Decisions (2026-12-13)

1. Versions per minor (`0.25`); a patch release retakes its minor snapshot.
2. Mascot: original pink ASCII unicorn (blink + sparkle), SVG for favicon
   and social card.
3. `docs/*.md` user docs move into `site/` (one source). Dated design notes
   stay in `docs/`. README stays short and links to the site.
4. Release highlights come from the annotated tag message; git-cliff puts
   them on top of the generated section.
5. `/nim/docs/` shows the newest release; main is "next (unstable)".
6. Mascot name: **Glitchy**, a slightly broken unicorn that is declared in
   YAML and has drift (missing legs, wobbly horn, sanity not really found).
   The name lives in `MASCOT` in `site/src/components/Mascot.js`. He appears
   on the landing page and the 404 page only, not in the reference docs.
7. Docusaurus instead of Starlight, native versioning like secan (user,
   2026-12-13).

## Sources

- Docusaurus versioning options (`lastVersion`, `versions`, banners):
  context7 `/meta/docusaurus`, `guides/docs/versioning.mdx`.
- Reference setups: `~/git/secan/docs`, `~/git/loomae/docs`, their
  `.github/workflows/docs.yml`.
- Material for MkDocs maintenance mode / Zensical: https://squidfunk.github.io/mkdocs-material/blog/2025/11/05/zensical/
