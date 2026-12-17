# ADB client

The device list operation is implemented for v0.1.0 in [internal/adb](../../internal/adb/). The other operations are proposed.

The client in `internal/adb/` calls the [executor](executor.md) through a small consumer-defined interface and uses the [configured ADB executable](cli.md#configuration).

| Typed operation | Status | Allowed ADB behavior |
| --- | --- | --- |
| List devices | Implemented | `devices -l`, including transport IDs when provided |
| Dump hierarchy | Proposed | Use fixed `mkdir`, `uiautomator dump`, `cat`, `rm`, and `rmdir` templates for the owned temporary directory and its XML file |
| Capture logs | Proposed | Use `logcat -t 2000 *:V` for a bounded snapshot of the default buffers |
| Capture screenshot | Proposed | Stream PNG bytes using `exec-out screencap -p` |
| Tap a dismissal control | Proposed | Send at most one `input tap` on the pinned transport after [revalidation](anr.md) |

Keep the generic execution helper internal. Use fixed command templates and typed arguments. Pass host arguments directly to the executable. Use non-interactive shell invocations with stdin closed and no pseudo-terminal. Remote shell arguments are interpreted on Android, so build them only from fixed tokens, internally generated safe paths, and validated decimal coordinates. Reject caller-supplied shell fragments, paths, or switches. Reject out-of-bounds coordinates and ambiguous controls.

Pass serials as separate host-side arguments and require an exact match from discovery.

## Managed server

Diagnostics collection, ANR detection, and ANR dismissal will use an isolated local ADB server managed by droidctl.
Use the same server instance for discovery and all later operations, including cleanup.
Select the transport ID from the original discovery on each device service connection and pin the [selected target](device.md).
Use the serial only to select a discovery row and report the target.
Stop device operations if the original server or transport is lost or its identity cannot be confirmed.
Transport IDs are scoped to a server instance. See the [ADB manual](https://android.googlesource.com/platform/packages/modules/adb/+/refs/heads/main/docs/user/adb.1.md).

The [managed server client](../../internal/adb/managed.go) starts a foreground server and supports discovery and transport checks.
It passes a private Unix listener under `/tmp` to the server and keeps it reserved until cleanup.
Startup requires a successful `host:version` response within five seconds or the caller deadline, whichever comes first.
On startup failure, stop the owned child and release the listener and its directory.
Keep the last 16 KiB of stderr for startup failures and unexpected process exits.
Mark the stderr diagnostic as truncated if earlier bytes were dropped.
Run the child in a separate process group so a terminal interrupt reaches the caller while the server stays available for cleanup.
The caller closes the server after cleanup. Concurrent calls to `Close` share the same result.
It accepts transport IDs from 1 through 2⁶⁴ − 1 and checks them on the managed server connection.
A check confirms that the server selected the transport at that point.

The [session tracker](../../internal/adb/session.go) monitors the selected row with `host:track-devices-l`.
The first snapshot and each update must contain exactly one row matching the selected serial.
That row must stay in state `device` with the original transport ID.
The session ends permanently on a mismatch, a failed selection probe, server exit, tracker failure or cancellation.
Later session checks fail without opening another socket, even if the same serial and ID return.
The [host tests](../../internal/adb/session_test.go) use a simulated server. The CLI does not use the tracker yet.

Each future device service must select its transport on the same connection used to send the service request.
TCP auto-reconnect can keep the same transport ID. A matching ID cannot confirm that a device stayed connected.
For v0.1.0, any disconnect or reconnect invalidates the device session permanently, even if the same physical device reconnects.
Before enabling device operations, verify disconnect and reconnect behavior on the supported Platform-Tools version.
If the client cannot establish continuity, it must stop the operation. Device-list monitoring alone cannot close the race between a notification and a service request.
Keep device services disabled until the client can bind discovery and each service to the same transport connection.
On Platform-Tools 37.0.1 and 37.0.3, [synthetic peers](../research/adb-transport-continuity.md#observe-automatic-reconnect-after-emulator-registration) retained the ID after ordinary TCP reconnects and received new IDs after emulator registration and reconnect.
The tested host queries could not [distinguish these registration paths](../research/adb-transport-continuity.md#can-support-start-with-local-emulators).

| Concept | What it establishes |
| --- | --- |
| Server identity | The same ADB server instance owns both requests. |
| Transport identity | Both requests refer to the same server-side transport object. |
| Connection continuity | The underlying transport stayed connected from discovery through the operation. |
| Device identity | Both observations refer to the same target device. |
| Operation continuity | The target and relevant device state still satisfy the operation's preconditions. |

Connection continuity cannot establish that device state stayed the same. Revalidate operation-specific conditions before taking action.

The private listener isolates client requests. The managed server still needs access to the device transport.
An existing server can hold the USB interface and prevent the managed server from acquiring it.
A row from `device list` does not establish availability on the managed server. Select the target from managed discovery.
Before enabling device operations, verify coexistence with a running ADB server for USB devices and emulators.
Document the tested configurations and any access restrictions.

Create a unique temporary directory under a fixed device location such as `/data/local/tmp`. Reserve that directory for this invocation alone. Use only internally generated ASCII alphanumeric suffixes and fixed filenames. Fail closed if the directory cannot be reserved.

Cap hierarchy reads at 4 MiB for all callers. Retrieve only the file produced by that invocation and clean up only the owned file and directory.

On timeout or cancellation, stop subprocesses and attempt bounded cleanup if the original transport is still available. Use that transport for cleanup. A cleanup failure must be reported and must not replace the original error.

droidctl never requests a server restart or reconnect, reboots a device, force-stops an app, installs helper APKs, or offers a generic shell command. Only explicit dismissal can send UI input. Device property and readiness APIs belong to later releases. Pass the context through each operation and never retry a tap, including after an uncertain process result.

Test exact argument vectors, validation of shell inputs, binary output, temporary path collisions, cleanup, and subprocess failures with a fake runner. See [Appium research](../research/appium.md) and the [ADB decision](../adr/0002-wrap-adb-executable.md).

## Polling and retries

The proposed [health wait](health.md) command may repeat read-only probes on the selected transport within its deadline.
Stop on cancellation or loss of target identity. Preserve the first failure even if a later probe succeeds.
A failed probe never authorizes reconnecting or restarting the server.

Do not automatically replay state-changing operations after an error or an uncertain result.
This applies to dismissal input in v0.1.0 and to APK installation in the separate emulator experiments.

## List devices

Resolve the executable, host, and port using the [CLI precedence](cli.md#configuration). Treat empty inherited host and port values as unset. Reject explicitly empty options. Accept ASCII hostnames and IP literals without an embedded port. Pass unscoped IPv6 literals in brackets. Accept only decimal ports from 1 through 65535. Check the effective configuration before invoking the runner.

Pass `-H HOST -P PORT devices -l` as separate arguments. Remove the four ADB environment variables named in the CLI contract from the child environment. Keep other inherited variables. Apply a 1 MiB limit independently to stdout and stderr. Pass the caller context through to the runner. Preserve execution errors in the error chain and do not parse output after an execution failure.

On execution failure, keep captured stderr available to callers separately from the error message.
When the runner returns no error, discard stderr and parse stdout to build the device list.
Stderr can contain startup notices and other warnings. Its contents cannot prevent an ADB server restart or establish server identity.

The listing command requests discovery only. The installed ADB client can still start an absent local server or stop an incompatible server and attempt to start a replacement before querying the list.
Use compatible Platform-Tools with the configured server to reduce the risk of disruption. Review the [remaining transport pinning work](../roadmap.md#notes-for-future-prs) before enabling device operations that rely on discovery.

Parse stdout only. Require the `List of devices attached` header. Accept LF and CRLF and skip blank rows. A header without device rows represents an empty list. Return rows in their original order with their serial and state, including unfamiliar single-token states without a colon and the multiword state `no permissions`. Preserve the ADB placeholder `(no serial number)` as a single display field for a missing serial.
Keep rows with the same serial and distinct transport IDs.
Use ASCII space and tab as the only field separators. With the placeholder exception above, a serial must occupy one token.
Require valid UTF-8 in every row. Reject other Unicode whitespace and control characters before splitting fields or ignoring metadata.
The text format cannot distinguish ASCII spaces or tabs inside a serial from field separators.

Ignore optional metadata other than `transport_id:`. An omitted ID is absent. A present ID must occur once per row and be a positive decimal integer that fits in an unsigned 64-bit value.
Each present ID must be unique within the list. Return a parse error for a missing header, a missing required field, invalid row text, or an invalid or duplicate transport ID. Return no partial list on failure.
