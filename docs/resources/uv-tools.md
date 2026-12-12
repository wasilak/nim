# UvTools

Python CLI tools installed with [uv](https://docs.astral.sh/uv/) (`uv tool`),
or with pipx when uv is not installed.

```yaml
apiVersion: github.com/wasilak/nim/v1
kind: UvTools
metadata:
  name: python-cli
spec:
  backend: auto                    # auto (uv if on PATH, else pipx) | uv | pipx
  tools:
    - name: ruff
    - name: llm
      version: "0.19"
      with: [llm-anthropic]        # uv --with / pipx inject
      python: "3.13"               # uv --python / pipx --python
```

- **Provider**: `uv`. Item = tool name.
- **List**: `uv tool list` / `pipx list --json`.
- **Install**: `uv tool install name[==version] [--with x] [--python p]`;
  pipx: `pipx install name[==version] [--python p]` then `pipx inject name x`.
- **Version change**: the same command with `--force`.
- **Remove**: `uv tool uninstall name` / `pipx uninstall name`.
- **Lock**: enforced (`nim lock` records versions; apply installs them).
- **Discover**: supported.
