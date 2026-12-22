# HerdrIntegrations

[Herdr](https://herdr.dev) built-in agent integrations, installed with
`herdr integration install`. An integration reports agent state (working,
blocked, idle) to Herdr.

```yaml
apiVersion: github.com/wasilak/nim/v1
kind: HerdrIntegrations
metadata:
  name: herdr
spec:
  integrations:
    - target: claude
    - target: opencode
    - target: pi
      notify: [some-handler]       # handlers (optional)
```

- **Provider**: `herdr-integration` (needs the `herdr` CLI). Item = target.
  `herdr integration install --help` lists the targets of the installed Herdr.
- **Status**: `herdr integration status` (text; it has no JSON output). Herdr
  decides the state from the version line in the installed hook script.
- **Install**: `herdr integration install <target>`. A current integration that
  is not in state yet is adopted without a command.
- **Outdated** (`outdated` or `needs repair`, usually after a Herdr upgrade):
  plan shows a change; apply runs the install again.
- **Remove**: `herdr integration uninstall <target>`.
- **Unknown target**: plan error for that item.
- **Discover**: supported (installed integrations).

## Agent config files

`herdr integration install` writes the hook script and also edits the agent's
own config, for example `~/.claude/settings.json`, `~/.codex/hooks.json` and
`~/.codex/config.toml`. When nim manages that config file with `ManagedFile`,
the next plan shows the edit as drift. Two ways to keep them in step:

- Register the Herdr hook in your managed config yourself and accept that nim
  removes Herdr's copy of the entry. The status stays `current`, because Herdr
  reads only the script.
- Or leave that config file out of nim.
