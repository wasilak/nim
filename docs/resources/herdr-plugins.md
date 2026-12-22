# HerdrPlugins

[Herdr](https://herdr.dev) plugins installed from GitHub with `herdr plugin install`.

```yaml
apiVersion: github.com/wasilak/nim/v1
kind: HerdrPlugins
metadata:
  name: herdr
spec:
  plugins:
    - source: fabiogaliano/herdr-command-palette
    - source: go-min/herdr-pane-name
      ref: v0.1.1                  # branch, tag or commit; default: the default branch
    - source: owner/repo/plugins/x # plugin in a subdirectory
      notify: [reload-herdr]       # handlers (optional)
```

- **Provider**: `herdr` (needs the `herdr` CLI). Item = `source`, matched
  case-insensitively.
- **List**: `herdr plugin list --json`. Only plugins installed from GitHub
  count; plugins linked from a local path (`herdr plugin link`) are ignored.
- **Install**: `herdr plugin install [--ref r] --yes source`. Herdr runs the
  plugin's build steps itself.
- **Adopt**: a plugin that is already installed with the same `ref` is taken
  into state without a reinstall.
- **Drift**: a tracked plugin that was uninstalled outside nim is installed again.
- **Ref change**: the same install command; Herdr replaces the plugin.
- **Remove**: `herdr plugin uninstall <plugin_id>`, with the id read from the list.
- **Updates**: nim does not move a plugin to newer commits. Run
  `herdr plugin update`, or pin `ref`.
- **Plugin settings and key bindings**: manage `~/.config/herdr/config.toml` and
  `~/.config/herdr/plugins/config/<plugin_id>/` with `ManagedFile`.
- **Discover**: supported.
