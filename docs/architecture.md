# Architecture

droidctl ships as one Go binary. It uses the installed Android Debug Bridge (`adb`) to talk to devices and emulators.

Follow the [design principles](design-principles.md) when designing or reviewing changes.

```mermaid
flowchart LR
    CLI["CLI"] --> Features["Device checks, diagnostics, and recovery"]
    Features --> Client["ADB client"]
    Client --> Executor["Process runner"]
    Executor --> ADB["adb"]
    ADB --> Android["Android device or emulator"]
```

| Path | Responsibility |
| --- | --- |
| `cmd/droidctl/` | Wire dependencies and exit with the CLI status |
| `internal/cli/` | Parse arguments, call use cases, and render results |
| `internal/executor/` | Run external processes |
| `internal/adb/` | Build ADB commands and decode their results |
| `internal/device/` | Select a target and report connection state |
| `internal/doctor/` | Check host prerequisites |
| `internal/health/` | Check Android readiness and wait for it |
| `internal/diagnostics/` | Collect and save device artifacts |
| `internal/anr/` | Detect supported dialogs and verify explicit recovery |
| `tests/integration/` | Exercise the CLI with a fake ADB executable |

The ADB client calls the process runner through a small interface. Each feature defines the device operations it needs and uses fakes in tests. Pass the command context through each layer so deadlines and cancellation also stop processes and polling.

The CLI owns exit codes and rendering. Diagnostics and recovery manage local evidence. Recovery must publish the pre-action hierarchy before sending input. The ADB client exposes typed operations and keeps generic execution internal. Doctor and health packages belong to v0.2.0.

Core commands work locally and in CI. See the [extension proposals](extensions/README.md) for adapters, plugins, options, and profiles.
