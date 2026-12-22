# Handler

A handler is a command that runs **once** after `nim apply`, when at least one
resource that notifies it changed. Use it to reload or restart an app after its
config changed: `skhd --reload`, `killall Dock`, `bat cache --build`.

A handler has no provider and no state. It never runs during `nim plan`.

```yaml
apiVersion: github.com/wasilak/nim/v1
kind: Handler
metadata:
  name: reload-skhd
spec:
  run: skhd --reload            # shell snippet, run with /bin/sh -c
  # command: ["skhd", "--reload"]  # or an argv list, run without a shell
  timeout: 30s                  # default 60s
  env:
    FOO: bar
  when: '{{ eq .OS.GOOS "darwin" }}'   # optional guard; "false" disables the handler
  dependsOn: [other-handler]    # run after other-handler when both run
```

## Notify a handler

Any resource can notify handlers. The handler runs if at least one notifying
item was added, modified or removed **without error** in this apply.

```yaml
kind: ManagedFile
metadata:
  name: skhd-config
  notify: [reload-skhd]          # any item of this resource
spec:
  files:
    - destination: ~/.config/skhd/skhdrc
      sourceFile: skhd/skhdrc
      notify: [reload-skhd]      # this file only (optional)
```

Item-level `notify` works on `ManagedFile` `files[]` entries, on `generator`,
and on package items of `HomeBrewPackages`, `HomeBrewCasks`, `NpmPackages`,
`GoPackages`, `CargoPackages`, `HerdrPlugins` and `HerdrIntegrations`.

Shorthand: `metadata.onChange` creates an anonymous handler named
`<Kind>/<name>#onChange`.

```yaml
kind: HomeBrewPackages
metadata:
  name: sketchybar
  onChange: brew services restart sketchybar
spec:
  formulae:
    - name: sketchybar
```

## Rules

- Each handler runs once per apply, however many items notified it.
- Order: a handler runs after the handlers in its `dependsOn` (when both run);
  ties are broken by name.
- A failed handler does not roll back changes. `nim apply` exits non-zero and
  prints the last 20 lines of the handler's stderr.
- An unknown handler name in `notify` is an error, with the manifest file and
  line. A handler that exists but is filtered out by namespace gives a warning.
- `dependsOn` cycles between handlers are an error.
- Handlers follow `metadata.namespace` like other resources.

Environment of the handler process:

| Variable | Value |
|---|---|
| `NIM_HANDLER` | handler name |
| `NIM_CHANGED_IDS` | IDs that triggered it, one per line (`Kind/Group[Item]`) |
| `NIM_NAMESPACE` | active namespace |
| `NIM_PROFILE` | active profile (empty without profiles) |

## Plan and commands

`nim plan` lists the handlers an apply would run:

```
Handlers to run after apply
  ↻ reload-skhd  (ManagedFile/skhd-config[/Users/me/.config/skhd/skhdrc])
```

`nim plan --output json` includes them under `handlers`.

```bash
nim apply --no-handlers     # apply without running handlers
nim handlers list           # handlers and who notifies them
nim handlers run reload-skhd  # run one handler now
```

## Examples

```yaml
# Dock settings changed → restart the Dock
kind: Handler
metadata: {name: restart-dock}
spec: {run: killall Dock}
---
# bat themes changed → rebuild the cache
kind: Handler
metadata: {name: bat-cache}
spec: {command: [bat, cache, --build]}
---
# launchd agent plist changed → reload it
kind: Handler
metadata: {name: reload-restic-agent}
spec:
  run: launchctl kickstart -k gui/$(id -u)/com.example.restic
```

(One resource per file: the `---` above only separates examples.)
