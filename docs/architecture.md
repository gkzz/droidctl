# Architecture

droidctl ships as one Go binary. It uses the installed Android Debug Bridge (`adb`) to talk to devices and emulators.

Follow the [design principles](design-principles.md) when designing or reviewing changes.

## Current CLI and planned features

The [CLI](../internal/cli/run.go) currently exposes `droidctl device list`. The [ADB client](../internal/adb/client.go) runs `adb devices -l` through the executor.
The client passes the configured host and port to `adb` with `-H` and `-P`. Use `--adb-host` and `--adb-port` to change the server.
The dotted line shows the devices the server tracks. Listing devices queries the server without sending a command to each device.

Transport experiments start a [private ADB server](../internal/adb/managed.go) and send requests over a Unix socket.
The CLI does not yet use this server for diagnostics or recovery.

```mermaid
flowchart LR
    CLI["droidctl device list"] --> Client["ADB client"]
    Client --> Executor["Process runner"]
    Executor --> Command["adb devices -l"]
    Command --> Configured["Configured ADB server"]
    Configured -. tracks .-> Targets["Android devices and emulators"]

    Research["Transport experiments"] --> Managed["Managed server client"]
    Managed --> Socket["Private Unix socket"]
    Socket --> Server["Managed ADB server"]
```

| Path | Responsibility |
| --- | --- |
| `cmd/droidctl/` | Wire dependencies and exit with the CLI status |
| `internal/cli/` | Parse arguments, call use cases, and render results |
| `internal/executor/` | Run external processes |
| `internal/adb/` | Run discovery, manage private ADB server connections and track transport identity |
| `internal/device/` | Select a target and report connection state |
| `internal/doctor/` | Check host prerequisites |
| `internal/health/` | Check Android readiness and wait for it |
| `internal/diagnostics/` | Collect and save device artifacts |
| `internal/anr/` | Detect supported dialogs and verify explicit recovery |
| `tests/integration/` | Exercise the CLI with a fake ADB executable |

The device list command uses a small process runner interface. Each feature defines the device operations it needs and uses fakes in tests. Pass the command context through each layer so deadlines and cancellation also stop processes and polling.

The CLI owns exit codes and rendering. Diagnostics and recovery manage local evidence. Recovery must publish the pre-action hierarchy before sending input. The ADB client exposes typed operations and keeps generic execution internal. Doctor and health packages belong to v0.2.0.

Core commands work locally and in CI. See the [extension proposals](extensions/README.md) for adapters, plugins, options, and profiles.

## Device identity and delivery

The [managed server](specs/adb.md#managed-server) uses a private Unix socket. Its transport IDs apply only to that server.
The CLI listing cannot prove that another server will route a request to the same device.
The [session tracker](../internal/adb/session.go) permanently rejects new checks after it observes loss, even if the same serial and transport ID return.

An operation already in progress needs separate evidence. In the [socket experiment](research/maestro.md#tcp-reconnect-routing-control), the caller observed `ErrTransportLost` in both cases below.

| Observation | What it establishes |
| --- | --- |
| The simulated server saw EOF before the write resumed | No marker bytes reached that socket. |
| The control kept the socket open and the server received the full marker | The request reached the server. Device routing and execution remain unknown. |

The error alone cannot distinguish these outcomes.
Once the tracker observes transport loss, droidctl must reject new requests on that session and must not select a replacement transport.
An in-flight request may still reach the server. If delivery is uncertain, droidctl must not resend the request.
The marker helpers exist only in tests. Keep device services disabled until discovery and dispatch can bind to the same transport.

## Proposed CI handoff

The test runner owns the first test result. Preserve it before any diagnostic work or recovery decision.
Use the [handoff trial](research/maestro.md#proposed-handoff-trial) to verify routing and guest execution independently on a disposable emulator.
Skip collection when target continuity is unknown. Keep [recovery explicit](adr/0003-opt-in-recovery.md).
The test runner decides whether to start a new test attempt.
