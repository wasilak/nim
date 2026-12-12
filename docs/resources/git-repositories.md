# GitRepositories

Clone git repositories and, optionally, keep them up to date.

```yaml
apiVersion: github.com/wasilak/nim/v1
kind: GitRepositories
metadata:
  name: code
spec:
  root: ~/git                     # base for relative paths
  prune: false                    # see "Removal"
  repos:
    - url: git@github.com:wasilak/nim.git
      path: nim                   # relative to root, or absolute; default: repo name
      branch: main                # checked out on clone; ff-only updates this branch
      update: ff-only             # never (default) | fetch | ff-only
      lock: false                 # pin to the commit in nim.lock
      submodules: true            # clone with --recurse-submodules
      notify: [reindex]           # handlers (optional)
```

- **Provider**: `git` (needs the `git` CLI). Item = checkout path.
- **Add**: `git clone [--branch b] [--recurse-submodules] url path`. An existing
  checkout with the same `origin` is adopted without changes.
- **Different origin**: plan error for that item; nim never touches it.
- **Update policy**:
  - `never`: plan is offline; it reports ahead/behind/dirty as info.
  - `fetch`: plan runs `git fetch`; nothing else changes.
  - `ff-only`: plan runs `git fetch`; apply runs `git merge --ff-only` only when
    the worktree is clean, the repo is on `branch` and has not diverged.
    Otherwise plan warns and skips it.
- **Lock** (`lock: true`): `nim lock` records `HEAD`; apply checks out the
  recorded commit when it differs and the worktree is clean.
- **Removal**: a repo removed from the list is only forgotten (state), never
  deleted. With `spec.prune: true` it is deleted, but only when the worktree is
  clean and there are no unpushed commits. Removing the whole resource never
  deletes anything.
- **Discover**: `nim discover --kind GitRepositories` lists repos with an
  `origin` up to two levels under `discover.gitRoots` (default `~/git`).
