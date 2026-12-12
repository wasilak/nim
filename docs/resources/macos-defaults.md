# MacOSDefaults

Keys of one macOS `defaults` domain.

```yaml
apiVersion: github.com/wasilak/nim/v1
kind: MacOSDefaults
metadata:
  name: dock
  onChange: killall Dock          # restart the app after a change (see Handler)
spec:
  domain: com.apple.dock          # or NSGlobalDomain, or a plist path
  currentHost: false              # true: defaults -currentHost
  settings:
    autohide: true                # bool
    tilesize: 48                  # int
    orientation: left             # string
    autohide-delay: 0.0           # float
    persistent-others: [a, b]     # a plain list is an array
    persistent-apps: {type: array, value: []}
    wvous-tl: {type: dict, value: {corner: 2}}
    blob: {type: data, value: aGVsbG8=}          # base64
    since: {type: date, value: "2026-12-12T10:00:00Z"}
  removeUnmanaged: false          # true deletes every key that is not listed
```

- **Provider**: `defaults` (macOS). Item = `domain:key`
  (`domain@currentHost:key` for `currentHost: true`).
- **Read**: `defaults export <domain> -`, parsed as an XML plist; values are
  compared by type (an `int` 48 equals a `real` 48).
- **Write**: bool/int/float/string with `defaults write <domain> <key> -<type> <value>`.
  Arrays, dicts, data and dates go through `defaults export` → change →
  `defaults import`, which avoids shell quoting problems.
- **Remove**: a key removed from `settings` (that nim set before) is deleted
  with `defaults delete`. Keys nim never set are never touched, unless
  `removeUnmanaged: true`.
- Plan shows `com.apple.dock autohide: false → true`.
- Many apps read their defaults only at start: add `onChange` (for example
  `killall Dock`, `killall Finder`, `killall SystemUIServer`).
- Sandboxed apps keep their defaults in their container. Use the plist path as
  the domain: `~/Library/Containers/<id>/Data/Library/Preferences/<id>`.
- **Discover**: defaults cannot be compared with factory values. Instead,
  `nim discover --domain com.apple.dock` prints a manifest with every current
  key of the domain; keep the keys you want to manage.
