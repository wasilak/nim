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
        - mdm.server: "/corp/"
    also: [base]
  - name: private
    when:
      any:
        - hostname: "/^my-laptop/"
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

## A simple way to split by machine: a role fact

You do not need `profiles.yaml` to tell a work laptop from a private one. Give
each machine a fact and filter on it.

On each machine, in `~/.nim/config.yaml` (this file stays on the machine):

```yaml
facts:
  set:
    role: work        # or: private
```

Now `custom.role` is a fact. Use it in manifests and templates:

```yaml
kind: HomeBrewCasks
metadata:
  name: private-apps
  when: {custom.role: private}      # only on private machines
spec:
  casks:
    - name: vlc
```

```
{{ if eq $.Facts.custom.role "work" }} ... {{ end }}
```

A machine without a role gets only the resources that have no condition. Run
`nim whoami --facts` to see what a machine has.

## One list, many machines: `when` inside a generator

A generator makes one file per list item. An item can carry its own `when`, so
one list can hold the items of every machine. Each machine generates only its own:

```yaml
# values.yaml
skills:
  - name: shell-tips                          # every machine
  - name: team-reports
    when: {custom.role: work}                 # work machines only
  - name: home-lab
    when: {custom.role: private}              # private machines only
```

```yaml
kind: ManagedFile
metadata:
  name: skills
spec:
  generator:
    sourceKey: skills
    template: "# {{ .Item.name }}"
    destinationPattern: "~/.skills/{{ .Item.name }}.md"
```

The condition has the same syntax as `metadata.when`. An item that is not a
map, or has no `when`, always applies. A missing fact never matches. A wrong
condition stops the plan with the resource name and the item number.

`.Index` keeps the position of the item in `values.yaml`, also when earlier
items are skipped.

## The `when` function in templates

Inside any template, `when` answers a condition. Use it to filter a list that
you write into one file (for example a JSON file with a list of servers):

```
{{- range .Values.servers }}
{{- if when .only }}
  "{{ .name }}": {...},
{{- end }}
{{- end }}
```

A nil condition is true, so items without `only` stay. Use any key name; `when`
is only the function.

## Why is this item here (or not)?

```bash
nim why ~/.private-note
```

```
ManagedFile/private-note[/Users/me/.private-note]
  status:        not active: metadata.when needs custom.role=private, this machine has custom.role=work
  needs:         custom.role=private
  this machine:  custom.role=work
  declared in:   /Users/me/.config/nim/resources/apps.yaml:4
```

`nim why` prints the condition and the facts of this machine that it reads. If a
fact is missing you see `(not set)`, and for a `custom.` fact nim reminds you of
`facts.set`. Items that a generator skipped with an item-level `when` are not
declared at all, so `nim why` does not list them. Check the `when` in `values.yaml`.

## State check

`nim apply` records the hostname and profile in the state file. `nim plan`
warns when the state was last applied by another hostname or profile: a copied
state file, a shared S3 key, or a run with the wrong profile.

## Migrating from `WORK_MACHINE`

Before, templates read an environment variable loaded from `~/.env`. A shell
without it silently rendered the work variant:

```
{{- $private := eq (default "false" .Env.WORK_MACHINE) "true" -}}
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
3. Replace each `.Env.WORK_MACHINE` with `hasProfile "private"`.
4. From a clean shell (no `~/.env`), run `nim plan`: it must show no changes.
