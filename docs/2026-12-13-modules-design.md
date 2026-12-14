# Modules: design (2026-12-13)

Status: phases 1 to 6 are implemented (2026-12-14); Breaking changes are allowed in this release. User guide:
`site/docs/modules.mdx`.

Differences from this text, as built:

- Phase 1 became `nim state mv` for whole groups and module addresses (decision 6).
- `nim.lock` is created when the first git module is pinned. Before, nim never
  created it by itself.
- The load helpers of the engine take a context, because git modules are
  fetched while loading.
- Not built: the check that rejects one source pinned to two different SHAs in
  one tree (section "Nesting"). Cycles and the depth limit are checked.
- Not built: handlers from modules do not stand out in the plan (section
  "Trust"); the plan shows the module address of every change.

## Goal

Split manifests into modules that can be shared and versioned: an organization
module (internal certificates), a team module (git config), and the personal
config. All of them apply on one machine, in one plan.

The model follows Terraform. The dotfiles root becomes the **root module**.
The root declares child modules, and a child can declare its own children.

Not in scope here: shared state, remote locking, the `http` state backend.
State stays per machine. Those topics come after modules (see "Later").

## What a module is

A module is a directory with the same layout as today's dotfiles root:

```
certs/
  values.yaml          # defaults for this module's .Values
  resources/**.yaml    # manifests
  files/...            # source files, relative to the manifest that uses them
```

The root module also keeps `profiles.yaml` and `nim.lock`. Profiles are a
decision about the machine, so only the root has them.

## Declaring a module

A child module is a manifest of a new kind, `Module`, in the parent's
`resources/`:

```yaml
apiVersion: github.com/wasilak/nim/v1
kind: Module
metadata:
  name: corp-certs
  namespace: work                    # namespaces and templates work as for any manifest
spec:
  source: git::https://git.example.com/it/nim-modules.git//certs
  ref: v1.4.0                        # tag, branch or commit SHA
  values:
    caBundleURL: https://pki.example.com/ca.pem
```

`source` forms:

- `path:modules/git`, `path:~/work/nim-modules/certs`: a local directory.
  A relative path starts at the root directory of the declaring module (for
  a top-level module, the dotfiles root). Absolute paths and `~` also work.
  nim never fetches or changes a local module.
- `git::<url>//<subdir>`: a git repository. nim runs the system `git` (as
  `GitRepositories` does), so no new dependency is needed.

Because `Module` is a normal manifest, the existing tools choose where it
applies: `metadata.namespace`, `{{ if hasProfile "work" }}` and generators.

## Values

A module inherits the values of its parent. A key declared again lower down
overrides the inherited one. nim deep-merges in this order, last wins:

1. the parent's effective values (for a top-level module: the root `values.yaml`);
2. the module's own `values.yaml` (optional, the module's defaults);
3. `spec.values` in the `Module` manifest.

Maps merge key by key. Lists and scalars are replaced. Step 3 lets the parent
override a default that the module sets in step 2.

`.Facts`, `.Profile`, `.Env` and `.OS` are global.

Because a module sees all values of its parent, a module from another
organization can read them too. Do not keep secrets in values; use `.Env`.
`nim why` shows where each value of a module comes from (to add in phase 2).

## Addresses

Root resources keep their addresses: `HomeBrewPackages/tools[ripgrep]`.
Module resources get a prefix:

```
module.corp-certs.HomeBrewPackages/tools[openssl]
module.team.module.git.ManagedFile/gitconfig
```

`-t module.corp-certs` targets the whole module. `plan` groups changes by
module and shows the source and ref of each one.

## State

A resource is identified by module + kind + group. The module path is part
of the group key in state: `team.git::gitconfig` (decision 5). Root groups
have no prefix.

The current state needs no migration, because all of it belongs to the root.

Moving a group between modules looks like "remove from root, add to the
module" to the plan. For packages, that means an uninstall and a reinstall.
Two tools prevent this:

- `nim state mv <from> <to>` moves an entry without touching the machine. It
  exists for single items; it gets whole groups and module addresses.
- `moved:` in a manifest does the same in the plan (Terraform `moved` blocks).
  This is optional. `state mv` is enough for the migration.

## Conflicts

These rules apply across modules:

- Two modules manage the same file (`ManagedFile` with the same `path`):
  `plan` fails and lists both manifests.
- `ManagedFilePartial` on the same file with different keys is allowed.
  This is how the layers share one file, for example the organization sets
  `http.sslCAInfo` in `.gitconfig` and you set `user.name`. The same key in
  two modules is an error.
- The same package in two modules (`ripgrep` in a team and a personal
  module) is allowed, with shared ownership, when both declarations are
  identical (same version and same options). A removal from one module does
  not uninstall it while another active module still declares it.
  Any difference, for example two versions, makes `plan` fail and list both
  manifests.
  To check first: how this works today between two groups of the root.

## Lockfile

`nim.lock` in the root gets a `modules:` section with the resolved commit SHA
of every git module in the whole tree. Child modules do not have their own
lock: the root decides, as the main module does in Go.

- `apply` uses the locked SHA. It does not fetch on its own.
- `nim pull` pulls the root repository as today. Then it downloads every git
  module at the SHA in the (now pulled) `nim.lock`. It skips local modules.
- `nim module update [name]` fetches, pins the new SHA and shows the commit
  log since the old one.
- `nim module list` shows the tree: name, source, ref, locked SHA, replaced
  yes or no.

Cache: `~/.nim/modules/<host>/<repo>/<sha>/`.

## Branches

In a module, `ref` can be a branch. The lock still pins a SHA, so a branch
moves only on `nim module update`. Updates stay reproducible and visible.
Tags are the recommended form for organization and team modules.

To develop a module on a branch, use a local override in `~/.nim/config.yaml`,
like `replace` in `go.mod`:

```yaml
modules:
  replace:
    corp-certs: ~/git/nim-modules/certs   # any branch checked out there
```

`plan` marks a replaced module, and `--frozen-lock` fails while a replace is
active.

In the root, nim reads the working tree, so the branch is whatever is checked
out. nim does not switch branches in the root: you can have work in progress
there. Two small additions:

- The `plan` header shows the root branch and a dirty marker when it is not
  the default branch.
- `--root <dir>` (or `NIM_ROOT`) runs nim on another directory, for example a
  `git worktree` of a branch, without touching the main checkout.

## Nesting

A module can declare modules. nim rejects a cycle and the same source pinned
to two different SHAs in one tree. Depth limit: 5.

## Trust

A module runs code on the machine: handlers, `brew install`, scripts. A
compromised module repository means code execution on every machine that uses
it. So:

- Git modules are always pinned to a SHA in `nim.lock`.
- `plan` shows which module each change comes from. Handlers from modules
  stand out.
- `nim module update` shows the commit log before it pins.
- Later: signed tags.

## Phases

1. `nim state mv` for whole groups and module addresses, with tests, so that
   groups can move into modules without reinstalls.
2. `Module` kind with `path:` sources: loader, values scoping, addresses,
   `module` in state, conflict checks, plan grouped by module. Then migrate
   the dotfiles repo into local modules.
3. `git::` sources, `nim.lock` modules section, `nim module update` and
   `nim module list`, `replace`.
4. Nesting.
5. Root branch in the `plan` header, `--root` and `NIM_ROOT`.
6. Docs: a Modules guide on the site. `docgen` documents the `Module` kind by
   itself.

## Later

- State per module, or synced central state per machine
  (`<org>/<host>.json`) for reporting.
- Locking for the S3 backend (a lock object written with `If-None-Match: *`).
- An `http` state backend that speaks the Terraform HTTP backend protocol.

## Decisions (2026-12-13)

1. Addresses use the Terraform style: `module.x.Kind/Group[item]`.
2. Values are inherited from the parent; a key declared again overrides it
   (see "Values").
3. A module can have its own `values.yaml`. It is optional and inherits from
   the parent. No `module.yaml` for now.
4. Shared ownership of a package is allowed only for identical declarations;
   a difference is an error.
5. Implementation: the module path is encoded in the group key, not in a new
   state field. The internal group of `module.team.module.git.ManagedFile/gitconfig`
   is `team.git::gitconfig`. Providers, plan, apply and the state format stay
   unchanged; only the loader, address parsing and display know about modules.
   Module names match `^[a-z0-9][a-z0-9-]*$`, and no `metadata.name` may contain
   `::`. Root groups keep their keys, so the current state needs no migration.
   The group key is used in about 150 places; a new field would touch all of them.
6. `nim state move` already exists for single items. It gets whole-group moves
   and module addresses, and that covers the migration (no new `state mv`).
7. Implementation tasks: Task Master tag `modules` (local, not in git).

## Findings (current behaviour)

Recorded by tests on 2026-12-13, before any module code, and updated when
the conflict rules landed.

- Two manifests with the same kind and `metadata.name` (`HomeBrewPackages/tools`
  in two files): the loader returns both, without an error
  (`pkg/resource` `TestCurrentDuplicateNameSameKind`). `plan` then fails with
  `duplicate node: HomeBrewPackages/tools` when it builds the dependency graph
  (`pkg/engine` `TestDuplicateNameFailsPlan`). The error does not name
  the two files. Unchanged: the graph still rejects it.
- The same package in two groups of one kind (`ripgrep` in groups `a` and `b`):
  while both declare it, both are in sync. When it is removed from `a`, `plan`
  shows a removal of `HomeBrewPackages/a[ripgrep]` and `apply` runs
  `brew uninstall ripgrep`, although `b` still declares it. The next `plan`
  would install it again. No shared ownership existed.
  **Fixed in task 7**: the plan drops the item from `a`'s state only (a
  `cleanup` entry plus a warning) and never uninstalls it while another active
  group of the same kind declares it. Identical declarations may be shared;
  different options fail the plan (`pkg/engine/conflicts.go`,
  `TestSharedBrewItem`, `TestCheckConflicts`).
- Two `ManagedFile` resources with the same `destination`: `plan` shows two
  additions, `apply` writes the file twice without an error, and state records
  the file in both groups. When one resource is removed, `apply` deletes the
  file, although the other still declares it.
  **Fixed in task 7**: two active resources with the same destination fail
  the plan, and the error lists both addresses and manifests. A resource that
  is removed while another one still declares the file is dropped from state
  without deleting the file (`pkg/engine` `TestSharedManagedFile`).
