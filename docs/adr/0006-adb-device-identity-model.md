# Set ADB identity requirements by operation

**Status** — Proposed for review. The [managed server contract](../specs/adb.md#managed-server) remains in force for every device service.

## Context

[Issue #15](https://github.com/gkzz/droidctl/issues/15) asks whether a request can reach a different connection after discovery.
In the [TCP experiment](../research/adb-transport-continuity.md#disconnect-during-dispatch), a replacement peer received a pending request under the original transport ID.
The [registration experiment](https://github.com/gkzz/droidctl/pull/56) also found that a lone ordinary TCP peer passed the local selector check.
A serial prefix cannot prove how a transport registered.

The [tool comparison](../research/adb-tooling-comparison.md) separates target selection, session management and connection continuity.
The cost of a mistake depends on what the request can expose or change.

## Decision

Propose a narrow exception to strict connection continuity for two diagnostic reads on a disposable, isolated CI runner.
Require continuity for all other device operations. Review the exception before changing any specification or enabling a command.

| Operation | Proposed release condition | Cost of a replacement during dispatch |
| --- | --- | --- |
| Bounded logcat snapshot and streamed screenshot | Allow session isolation under the conditions below | Private data may enter the wrong report or describe a different test |
| UI hierarchy capture and ANR detection that uses it | Require connection continuity through cleanup | The current design creates and deletes files on the device |
| ANR dismissal | Require connection continuity and [explicit recovery](0003-opt-in-recovery.md) | A stale tap can affect another app or device |

### Conditions for the two reads

The CI operator must control the runner for the whole job, from emulator startup through teardown.
Run one disposable emulator with synthetic data for one job. Exclude USB devices, remote targets, other jobs, replacement emulators and automatic restarts.
Restrict artifact access to that job's authorized readers. These are deployment assumptions. A device list cannot verify them.
If the operator cannot establish them, the exception does not apply.

The proposed client would require explicit opt-in and an exact serial match on the managed server.
Require exactly one row, online with a valid transport ID. Count offline rows too.
Use the original server and select the original ID on each service socket. Track changes through capture.
Stop permanently on server exit, a changed or ambiguous listing, disconnect, monitoring failure or uncertain selection.
Never fall back, reconnect or retry at the client level. ADB itself can reconnect before the client notices.

Discard an interrupted capture, preserve completed evidence and report the failure separately from the original test result.
A late notification cannot retract a request or establish the provenance of published bytes.
Even a successful capture could contain data from a replacement. The exception accepts that risk only within the same disposable job.

## Alternatives

- Require continuity for every operation. This remains the default and avoids accepting uncertain evidence, but blocks even bounded reads on the tested setup.
- Select by serial alone. Repeated lookup can silently select a replacement. A private listener protects the server endpoint only.
- Add a server check that binds dispatch to the original connection. This could support stronger guarantees but adds distribution and maintenance work for a custom ADB build.

## Consequences

Acceptance would require a separate change to the [ADB](../specs/adb.md), [device](../specs/device.md), [diagnostics](../specs/diagnostics.md) and [CLI](../specs/cli.md) contracts.
Define how callers opt in, how the manifest identifies the reduced capture set and how it reports uncertain provenance.
The current three-artifact command cannot silently omit the hierarchy.

Before release, test the supported ADB build on an isolated real emulator and repeat the synthetic replacement trials.
Check rejection of extra rows, server replacement and tracker loss. Confirm that observed loss stops later requests and preserves the original test failure.
Record whether an in-flight read reached a replacement. A passing tracker test cannot prove continuity.

Keep dismissal blocked until dispatch binds to the original connection.
Even then, revalidate the dialog and foreground context, publish pre-action evidence, attempt at most one tap and verify the outcome.
