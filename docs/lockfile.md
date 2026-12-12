# nim.lock

`nim.lock` records the installed version of every managed package. Commit it
with your dotfiles to rebuild a machine with the same versions.

```bash
nim lock                  # create or refresh nim.lock from installed versions
nim lock update [TARGET]  # re-record some items (all without targets)
nim lock verify           # exit 0 when installed = locked, exit 2 otherwise
nim apply --frozen-lock   # fail when the apply would change nim.lock
```

nim never creates `nim.lock` by itself. Once it exists, `nim apply` keeps it
up to date for the items it changes.

## Modes

| Kind | Mode | Behaviour |
|---|---|---|
| NpmPackages | enforce | installs `name@version` |
| CargoPackages | enforce | `cargo install name@version` |
| EditorExtensions | enforce | `--install-extension id@version` |
| UvTools | enforce | `uv tool install name==version` |
| GoPackages | enforce | `go install path@version` (versions from `go version -m`) |
| HomeBrewPackages, HomeBrewCasks | record | records the version; plan warns on a mismatch; never downgrades |
| AppStoreApps | record | records only |
| GitRepositories | enforce | checks out the recorded commit, only for repos with `lock: true` |

Precedence: an explicit `version` in the manifest > the lock > latest. A
manifest version that differs from the lock updates the lock on apply.

`nim plan` marks changes that come from the lock:
`version: 5.9.4 -> 5.9.3 (nim.lock)`.

## Format

```json
{
  "version": 1,
  "generatedBy": "nim v2.0.0",
  "entries": {
    "HomeBrewPackages/cli[ripgrep]": {"version": "15.1.0", "source": "HomeBrewPackages", "mode": "record", "lockedAt": "2026-12-12T10:00:00Z", "machine": "piotrek-mbp"},
    "NpmPackages/dev[typescript]": {"version": "5.9.3", "source": "NpmPackages", "lockedAt": "2026-12-12T10:00:00Z", "machine": "piotrek-mbp"}
  }
}
```

Keys are sorted and writes are atomic, so git diffs stay small. Entries of
items in other namespaces or profiles are kept untouched.

## Upgrading

nim does not run upgrades. Upgrade with the package manager, then record:

```bash
npm update -g typescript
nim lock update 'NpmPackages/dev[typescript]'
```
