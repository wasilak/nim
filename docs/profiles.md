# Profiles and machine facts

A profile names the kind of machine nim runs on: `private`, `work`, `server`.
nim picks it from **machine facts** (hostname, MDM enrollment, hardware, your
own checks), so the result does not depend on which shell you start nim from.

## profiles.yaml

Put `profiles.yaml` in the dotfiles root (next to `values.yaml`), so it is
versioned with the rest of your config.

```yaml
profiles:
  - name: work
    when:
      all:
        - mdm.enrolled: true
        - mdm.server: "/stepstone/"
    also: [base]
  - name: private
    when:
      any:
        - hostname: "/^piotrek-mbp/"
        - mdm.enrolled: false
    also: [base]
  - name: base          # no rule: only active through `also`, a flag or env
default: private        # optional; without it, no matching rule is an error

facts:
  custom:
    - name: isPrivate
      command: test -f ~/.private-machine   # bool: true when it exits 0
      type: bool
    - name: team
      file: ~/.nim-team                     # string: the file content
```

- Static per-machine facts (no command) go to `facts.set` in
  `~/.nim/config.yaml`, see
  [configuration.md](configuration.md#static-facts-factsset).
- Rules are checked in order. The first matching profile wins.
- `also` adds profiles to the active set (the closure is followed).
- Without `profiles.yaml` nothing changes: no profile, namespace `default`.

### Matchers

| Form | Meaning |
|---|---|
| `fact: value` | equal (string, number or bool) |
| `fact: "/regex/"` | the fact as text matches the regex |
| `fact: [a, b]` | any of the values |
| `fact: {exists: true}` | the fact is present (`false`: absent) |
| `fact: {not: value}` | not equal / not matching |
| `all: [...]`, `any: [...]`, `not: {...}` | combine conditions; they nest |
| several facts in one map | all must match |

A missing fact never equals a value. Fact names are listed in
[configuration.md](configuration.md#machine-facts); `nim whoami --facts` prints
the values on this machine.

## Precedence

`--profile` flag > `NIM_PROFILE` > rules in `profiles.yaml` > `default`.

```bash
nim whoami                 # profile, how it was chosen, namespace filter
nim whoami --facts         # plus every fact
nim --profile work plan    # force a profile for one run
```

## Profiles and namespaces

The active profiles become the namespace filter: `default` plus every active
profile. A resource with `metadata.namespace: work` applies when `work` is
active; resources without a namespace always apply.

`--namespace` and `NIM_NAMESPACE` still work and override profiles (legacy).

## Templates

| Variable / function | Value |
|---|---|
| `.Profile` | the primary profile (`""` without profiles) |
| `.Profiles` | the active set, including `also` profiles |
| `hasProfile "work"` | true when `work` is active |
| `.Facts.mdm.enrolled` | any fact |
| `.Namespace` | the explicit namespace, else the primary profile, else `default` |

## Resource-level `when`

For conditions that are not profiles, add `metadata.when` with the same
matcher syntax. The resource is skipped when it does not match:

```yaml
kind: HomeBrewPackages
metadata:
  name: apple-silicon-tools
  when: {arch: arm64}
spec:
  formulae:
    - name: asitop
```

## State check

`nim apply` records the hostname and profile in the state file. `nim plan`
warns when the state was last applied by another hostname or profile: a copied
state file, a shared S3 key, or a run with the wrong profile.

## Migrating from `PRIVATE_COMPUTER`

Before, templates read an environment variable loaded from `~/.env`. A shell
without it silently rendered the work variant:

```
{{- $private := eq (default "false" .Env.PRIVATE_COMPUTER) "true" -}}
```

After:

```
{{- $private := hasProfile "private" -}}
```

Steps:

1. Write `profiles.yaml` with rules that tell your machines apart. Check them
   with `nim whoami` on each machine.
2. List the templates that depend on the shell:
   `nim doctor --check-env-usage` (run it from a shell without `~/.env`).
3. Replace each `.Env.PRIVATE_COMPUTER` with `hasProfile "private"`.
4. From a clean shell (no `~/.env`), run `nim plan`: it must show no changes.
