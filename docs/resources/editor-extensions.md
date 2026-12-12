# EditorExtensions

Extensions of VS Code-family editors: VS Code (`code`), Cursor (`cursor`),
VSCodium (`codium`) and others with the same CLI.

```yaml
apiVersion: github.com/wasilak/nim/v1
kind: EditorExtensions
metadata:
  name: vscode
spec:
  editors: [code, cursor]          # CLIs; a missing CLI is skipped with a warning
  extensions:
    - id: golang.go
    - id: redhat.vscode-yaml
      version: 1.18.0
  removeUnmanaged: false           # true: uninstall extensions not listed here
```

- **Provider**: `editor`. Items are per editor: `code:golang.go`, so state and
  plan show where each extension is installed. IDs are compared lower-case.
- **List**: `<cli> --list-extensions --show-versions`.
- **Install**: `<cli> --install-extension id[@version] --force`.
- **Remove**: `<cli> --uninstall-extension id`.
- **Lock**: enforced. **Discover**: supported (code, cursor, codium,
  code-insiders, windsurf when on `PATH`).
