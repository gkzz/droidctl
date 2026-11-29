# CLI

Status: Proposed for v0.1.0

Parse arguments and format output in `internal/cli/`. Call it from `cmd/droidctl/main.go`.

| Command | Purpose | Side effect |
| --- | --- | --- |
| `version` | Report the build version | None |
| `device list` | List devices and connection states | None intended |
| `diagnostics collect --dir DIR` | Capture diagnostic artifacts | Writes local files |
| `anr detect` | Inspect the UI for ANR dialogs | None intended |
| `anr dismiss` | Dismiss a supported ANR dialog on the explicitly selected device and verify the outcome | Changes device UI state |

`doctor`, `device info`, `health check`, and `health wait` are planned for v0.2.0.

## Common flags

| Flag | Purpose |
| --- | --- |
| `--serial` | Choose a device |
| `--adb-path`, `--adb-host`, `--adb-port` | Set the ADB executable and server address |
| `--timeout` | Limit how long the command can run |
| `--output` | Choose `text` or `json` |
| `--verbose` | Show extra logs |

Support Android environment variables without a config file. Define defaults and which settings take priority before coding. Document when commands start the ADB server or create temporary UI dump files.

Keep machine-readable output on stdout and verbose logs on stderr. Document stable JSON fields for diagnostic results. Document numeric exit codes for success, negative check results, invalid usage, and runtime failures before exposing the interface to CI callers.

Test help, version, flag errors, stdout and stderr separation, exit statuses, and propagation of cancellations through the CLI. See [kubectl research](../research/kubectl.md) for command layout references.
