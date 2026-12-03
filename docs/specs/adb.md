# ADB client

The device list operation is implemented for v0.1.0 in [internal/adb](../../internal/adb/). The other operations are proposed.

The client in `internal/adb/` calls the [executor](executor.md) through a small consumer-defined interface. Use the [configured binary and server](cli.md) and pin the [selected target](device.md).

| Typed operation | Status | Allowed ADB behavior |
| --- | --- | --- |
| List devices | Implemented | `devices -l`, including transport IDs when provided |
| Dump hierarchy | Proposed | Use fixed `mkdir`, `uiautomator dump`, `cat`, `rm`, and `rmdir` templates for the owned temporary directory and its XML file |
| Capture logs | Proposed | Use `logcat -t 2000 *:V` for a bounded snapshot of the default buffers |
| Capture screenshot | Proposed | Stream PNG bytes using `exec-out screencap -p` |
| Tap a dismissal control | Proposed | Send at most one `input tap` on the pinned transport after [revalidation](anr.md) |

Keep the generic execution helper internal. Use fixed command templates and typed arguments. Pass host arguments directly to the executable. Use non-interactive shell invocations with stdin closed and no pseudo-terminal. Remote shell arguments are interpreted on Android, so build them only from fixed tokens, internally generated safe paths, and validated decimal coordinates. Reject caller-supplied shell fragments, paths, or switches. Reject out-of-bounds coordinates and ambiguous controls.

Pass serials as separate host-side arguments and require an exact match from discovery.

For diagnostics collection and dismissal, address every device operation, including hierarchy retrieval and cleanup, with `-t TRANSPORT_ID` from the original discovery. Stop if the original ADB server is lost or replaced, since transport IDs are scoped to a server instance. Use the serial only for discovery and reporting in these commands. See the [ADB manual](https://android.googlesource.com/platform/packages/modules/adb/+/refs/heads/main/docs/user/adb.1.md).

Create a unique temporary directory under a fixed device location such as `/data/local/tmp`. Reserve that directory for this invocation alone. Use only internally generated ASCII alphanumeric suffixes and fixed filenames. Fail closed if the directory cannot be reserved.

Cap hierarchy reads at 4 MiB for all callers. Retrieve only the file produced by that invocation and clean up only the owned file and directory.

On timeout or cancellation, stop subprocesses and attempt bounded cleanup if the original transport is still available. Use that transport for cleanup. A cleanup failure must be reported and must not replace the original error.

droidctl never requests a server restart or reconnect, reboots a device, force-stops an app, installs helper APKs, or offers a generic shell command. Only explicit dismissal can send UI input. Device property and readiness APIs belong to later releases. Pass the context through each operation and never retry a tap, including after an uncertain process result.

Test exact argument vectors, validation of shell inputs, binary output, temporary path collisions, cleanup, and subprocess failures with a fake runner. See [Appium research](../research/appium.md) and the [ADB decision](../adr/0002-wrap-adb-executable.md).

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
