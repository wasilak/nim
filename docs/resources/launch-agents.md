# LaunchAgents

Per-user launchd agents in `~/Library/LaunchAgents`.

```yaml
apiVersion: github.com/wasilak/nim/v1
kind: LaunchAgents
metadata:
  name: backups
spec:
  agents:
    - label: com.piotrek.restic
      program: ["/opt/homebrew/bin/restic", "backup", "~/Documents"]   # ~ expanded
      startInterval: 3600                  # or startCalendarInterval: {Hour: 2, Minute: 0}
      runAtLoad: true
      keepAlive: false
      environment: {RESTIC_REPOSITORY: "/Volumes/backup"}
      stdout: ~/Library/Logs/restic.log
      stderr: ~/Library/Logs/restic.err
      restartOnChange: true                # default; false: reload without kickstart
    - label: com.piotrek.custom
      plist: launchd/custom.plist          # full plist, relative to the manifest, used as-is
```

- **Provider**: `launchd` (macOS). Item = label.
- **Apply**: writes `~/Library/LaunchAgents/<label>.plist` (XML), then
  `launchctl bootout gui/$UID/<label>` (ignored when not loaded) and
  `launchctl bootstrap gui/$UID <plist>`. A changed agent is restarted with
  `launchctl kickstart -k` unless `restartOnChange: false`.
- **Plan**: compares the plist content and whether the agent is loaded
  (`launchctl print`). A missing or unloaded agent is a change; a non-zero
  last exit code is shown as info.
- **Remove**: bootout and delete the plist.
- **Discover**: plists in `~/Library/LaunchAgents` that nim does not manage;
  `--format yaml` rebuilds the agent fields from each plist.
- LaunchDaemons (root) are out of scope.
