# Implementation recommendations

Ship inventory first. The spike verifies that Go can supervise the direct ADB child and that a typed client can list and parse devices. Keep recovery gated on evidence that the original server and target are still bound to the operation.

## Architecture and API

| Package | API direction | Responsibility |
| --- | --- | --- |
| `cmd/droidctl` | Construct dependencies and pass the signal context to the CLI. | Wiring and process exit. |
| `internal/cli` | `Run(ctx, args, stdout, stderr, list)` or an equivalent small command constructor. | Scoped flags, help, version, rendering, and exit codes. |
| `internal/executor` | `Run(ctx, Request) (Result, error)`. | Argument vectors, bounded output, direct-child reaping, and inspectable failure causes. |
| `internal/adb` | Construct a client with a resolved executable and endpoint. Expose a typed `List(ctx)` call and inject the runner here. | ADB commands, decoded transport rows, and subprocess diagnostics. |
| `internal/device` | `Select(snapshot, serial, requireSerial) (Device, error)` with stable selection errors. | Pure selection. Add target binding only after deciding how to establish server identity. |

Keep dependencies pointed from the entry point toward these functions. Add consumer-defined interfaces when a feature needs more than a function. Share the device snapshot type without importing Appium or Maestro types. Emulator and AVD commands can reuse the process runner with their own executable configuration. Diagnostics can reuse bounded streaming. Test execution and adapters can build on typed core operations.

Use the standard library for v0.1.0. Review Cobra if the command tree grows, users need persistent flag inheritance, or help and completion maintenance becomes repetitive. Core should work with no adapter or plugin. If PATH plugins enter scope, add explicit dispatch rules and preserve built-in priority. Handle installation and updates separately.

## Proposed specification changes

- [Executor](../../specs/executor.md) should define the writer's obligation to return promptly. Specify budgets per stream, error priority, partial bytes, and the limit of direct-child supervision.
- [ADB](../../specs/adb.md) should distinguish droidctl's typed commands from ADB's independent lifecycle actions. Define supported endpoints, supported Platform-Tools releases, and how a caller supplies a dedicated server when required.
- [Device](../../specs/device.md) should distinguish selection from proof of continuity. Matching endpoint, serial, and transport ID can miss replacement. Record a policy for missing IDs, unusable states, and unknown continuity.
- [CLI](../../specs/cli.md) should define flag positions, JSON negotiation after argument failures, and classification of invalid configuration. Preserve stderr for warnings and keep empty lists successful. Decide whether transport IDs are internal before freezing the schema.
- [Diagnostics](../../specs/diagnostics.md) and [ANR](../../specs/anr.md) should use the chosen continuity policy. Preserve existing artifacts and the original test failure when identity becomes unknown. Suppress cleanup and recovery actions when the original target cannot be established.

Update or supersede [ADR 0002](../../adr/0002-wrap-adb-executable.md) after choosing a server lifecycle and target binding model. Keep [ADR 0003](../../adr/0003-opt-in-recovery.md) as the explicit recovery policy. A separate CLI ADR is warranted only if the project adopts a framework or formalizes a plugin compatibility contract.

## PR sequence and acceptance criteria

1. **Executor and contract.** Keep the project CI setup. Verify exact argument boundaries, bounded independent streams, binary data, and partial output. Distinguish launch, process, timeout, cancel, and writer errors. Confirm direct-child cleanup and inherited descriptor behavior on Linux and macOS.
2. **ADB inventory and selection.** Freeze the effective endpoint per command. Test each environment override with fakes and source-derived fixtures. Keep unusable rows and classify empty, ambiguous, missing, malformed, and execution outcomes. Check the supported local and remote ADB versions in an isolated setting when available.
3. **CLI inventory.** Wire help, version, and `device list`. Verify stable JSON and exit codes with a fake executable, including usage errors, output failures, warnings, and Ctrl-C. Document the flag positions. PRs 2 and 3 can be combined if the CLI provides the clearest review boundary.
4. **Target continuity feasibility.** Exercise disconnect, same-serial reconnect, and server replacement in an isolated setup. Include replacement with the same endpoint and reused ID. Verify the boundary between revalidation and dispatch. Record accepted assumptions and failure behavior before enabling target-scoped diagnostics or recovery.

## Remaining risks

Process results can race with cancellation. An arbitrary writer and a detached subprocess can outlive a deadline. Test each supported operating system before expanding the executor guarantee.

ADB startup and restart are outside the wrapper's direct control. Runtime environment precedence and output drift still need verification on supported Platform-Tools. The text listing grammar can be ambiguous if a device supplies an unexpected serial format. Include real sanitized fixtures when available.

Repeated listing and version checks provide evidence of change. They do not establish server identity. A long-lived binding or controlled server is a separate design question. Keep any fallback to a different transport outside the release.

## Handoff prompt

> Start a new branch from current main. Read the architecture, relevant specifications, and the Spike's recommendations and feature notes. Use the Spike branch as a reference without merging it or cherry-picking its commits in bulk.
>
> Implement the executor contract first, then a typed ADB inventory client, pure selection, and the standard-library device list CLI. Update specifications as behavior is accepted. Preserve build and CI conventions and use real process, fake runner, and fake executable tests.
>
> Keep recovery and retries out of these PRs. Before adding target-scoped actions, document the server continuity model and validate same-endpoint replacement in isolation. Preserve available evidence and stop when the original target cannot be established.
